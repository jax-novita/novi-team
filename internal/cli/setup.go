package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	b "github.com/jax-novita/nvi/internal/backend"
	"github.com/jax-novita/nvi/internal/setup"
)

const installHelp = "No supported clients detected. Install Codex (npm install -g @openai/codex) or Claude Code (npm install -g @anthropic-ai/claude-code), then run nvi setup again."

// Discovery never runs a program found in PATH. Uninstall uses only our own
// journals, even if the user has removed a client from PATH in the meantime.
func setupTargets(home string, uninstall bool) ([]string, error) {
	var targets []string
	for _, name := range []string{"codex", "claude"} {
		if uninstall {
			_, err := os.Lstat(filepath.Join(home, ".nvi", name+".json"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
		} else {
			dir, err := os.Stat(filepath.Join(home, "."+name))
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			if dir == nil || !dir.IsDir() {
				if _, err := exec.LookPath(name); err != nil {
					continue
				}
			}
		}
		targets = append(targets, name)
	}
	return targets, nil
}

func (a *app) setupCmd() *cobra.Command {
	var uninstall bool
	var model string
	var targets []string
	cmd := &cobra.Command{
		Use:       "setup [codex|claude]",
		Short:     "Configure detected clients with one billable check, or target a single client",
		ValidArgs: []string{"codex", "claude"},
		Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
	}
	cmd.Flags().BoolVar(&uninstall, "uninstall", false, "restore managed settings, including clients no longer installed")
	cmd.Flags().StringVar(&model, "model", "", "preferred catalog model")
	cmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		targets = args
		if len(args) == 0 {
			var err error
			targets, err = setupTargets(a.home, uninstall)
			if err != nil {
				return err
			}
			if len(targets) == 0 && !uninstall {
				return errors.New(installHelp)
			}
		}
		return a.prepare(cmd, args)
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(targets) == 0 {
			a.print("No nvi-managed clients to uninstall.\n")
			return nil
		}
		ctx := cmd.Context()
		config := setup.Config{Home: a.home, Gateway: a.gateway, Token: a.cred.Access}
		if !uninstall {
			for _, client := range targets {
				config.Client = client
				if err := config.Check(); err != nil {
					return fmt.Errorf("%s: %w", client, err)
				}
			}
			selected, err := a.setupModel(ctx, model, targets, len(args) == 0)
			if err != nil {
				return err
			}
			config.Model = selected
		}
		// Each client's journal is independent. A conflict in one must not strand
		// the other's credentials during uninstall. Report any partial result.
		var failures []error
		for _, client := range targets {
			config.Client = client
			if err := config.Apply(ctx, uninstall); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", client, err))
				continue
			}
			if uninstall {
				a.print("%s: nvi settings removed\n", client)
			} else {
				a.print("%s: configured %s; restart the client. Re-run setup after credential changes.\n", client, config.Model)
			}
		}
		return errors.Join(failures...)
	}
	return cmd
}

func (a *app) setupModel(ctx context.Context, model string, targets []string, automatic bool) (string, error) {
	items, err := a.api.Models(ctx, a.cred.Access)
	if err != nil {
		return "", err
	}
	if automatic {
		items = compatibleModels(items, targets)
		if len(items) == 0 {
			return "", errors.New("no shared model for the detected clients; configure each separately with nvi setup <client> --model <id>")
		}
	}
	if model == "" && len(items) > 0 {
		model = choose(items, false)[0]
	}
	if model == "" || !slices.ContainsFunc(items, func(m b.Model) bool { return m.ID == model }) {
		return "", errors.New("model unavailable for the selected clients")
	}
	if automatic {
		// One shared probe before modifying any client. A skipped doctor probe
		// (e.g. unsupported token limit) is not proof of connectivity.
		check := a.api.Probe(ctx, a.cred.Access, model)
		if check.Status != "pass" {
			code := 1
			if check.HTTP == 401 {
				code = 2
			}
			return "", exit{code, fmt.Sprintf("%s: %s (HTTP %d); %s. No client settings changed.", model, check.Category, check.HTTP, check.Hint)}
		}
		a.print("[PASS] %s: gateway connected (%d ms)\n", model, check.Latency)
	}
	return model, nil
}

// Some legacy catalogs omit endpoints. Prefer explicit protocol support when
// available, rather than treating a chat-only model as a working Codex model.
func compatibleModels(items []b.Model, targets []string) []b.Model {
	var compatible, unspecified []b.Model
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		if len(item.Endpoints) == 0 {
			unspecified = append(unspecified, item)
			continue
		}
		if slices.Contains(targets, "codex") && !slices.Contains(item.Endpoints, "responses") {
			continue
		}
		if slices.Contains(targets, "claude") && !slices.Contains(item.Endpoints, "anthropic") {
			continue
		}
		compatible = append(compatible, item)
	}
	if len(compatible) > 0 {
		return compatible
	}
	return unspecified
}
