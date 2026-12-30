package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jax-novita/novi-team/internal/auth"
	b "github.com/jax-novita/novi-team/internal/backend"
	"github.com/jax-novita/novi-team/internal/redact"
	"github.com/jax-novita/novi-team/internal/setup"
)

func (a *app) models(ctx context.Context) error {
	items, err := a.api.Models(ctx, a.cred.Access)
	if err != nil {
		return err
	}
	if a.json {
		return a.show(items)
	}
	a.print("MODEL\tCONTEXT\tINPUT_PRICE_PER_M\tOUTPUT_PRICE_PER_M (gateway units)\n")
	for _, m := range items {
		a.print("%s\t%d\t%d\t%d\n", m.ID, m.Context, m.Input, m.Output)
	}
	return nil
}

func choose(items []b.Model, all bool) []string {
	var ids []string
	for _, m := range items {
		ids = append(ids, m.ID)
	}
	if all || len(ids) <= 2 {
		return ids
	}
	selected := []string{}
	for _, preferred := range []string{"deepseek/deepseek-v4.1-flash", "moonshotai/kimi-k3", "zai-org/glm-5.3"} {
		for _, id := range ids {
			if id == preferred {
				selected = append(selected, id)
			}
		}
	}
	for _, id := range ids {
		if len(selected) >= 2 {
			break
		}
		if len(selected) == 0 || selected[0] != id {
			selected = append(selected, id)
		}
	}
	return selected
}

func (a *app) probe(ctx context.Context, model string) b.Result {
	result := a.api.Probe(ctx, a.cred.Access, model)
	if result.HTTP == 401 && a.cred.Method == auth.BrowserMethod {
		result.Hint = auth.ErrBrowserLogin.Error()
	}
	return result
}

func (a *app) doctorCmd() *cobra.Command {
	var all bool
	var model string
	cmd := simple("doctor", "Probe two or three representative models (billable)", func(ctx context.Context) error {
		if all && model != "" {
			return errors.New("choose --all or --model")
		}
		warnings := []string{}
		for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "OPENAI_BASE_URL", "HTTPS_PROXY"} {
			if os.Getenv(name) != "" {
				warnings = append(warnings, name)
			}
		}
		clients, err := setup.Targets(a.home, false)
		if err != nil {
			return err
		}
		for _, client := range clients {
			if err := (setup.Config{Home: a.home, Client: client}).Check(); err != nil {
				warnings = append(warnings, client+": invalid configuration")
			}
		}
		if !a.json {
			for _, name := range warnings {
				a.print("[WARN] %s\n", name)
			}
		}
		ids := []string{model}
		if model == "" {
			items, err := a.api.Models(ctx, a.cred.Access)
			if err != nil {
				return err
			}
			ids = choose(items, all)
		}
		var results []b.Result
		code := 0
		retried := false
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return err
			}
			r := a.probe(ctx, id)
			if r.HTTP == 401 && !retried && a.cred.Method == "oauth" {
				retried = true
				next, err := a.store.Refresh(ctx, a.cred)
				if err != nil {
					return err
				}
				a.cred = next
				r = a.api.Probe(ctx, next.Access, id)
			}
			if r.Status == "fail" && code == 0 {
				code = 1
			}
			if r.HTTP == 401 {
				code = 2
			}
			results = append(results, r)
			if !a.json {
				a.print("[%s] %s  HTTP %d  %dms  %s  %s", strings.ToUpper(r.Status), id, r.HTTP, r.Latency, r.Category, r.Hint)
				if r.RetryAfter > 0 {
					a.print(" retry after %ds", r.RetryAfter)
				}
				a.print("\n")
			}
		}
		if a.json {
			if err := a.show(map[string]any{"warnings": warnings, "results": results, "exit_code": code}); err != nil {
				return err
			}
		}
		if code != 0 {
			return exit{code, ""}
		}
		return nil
	})
	cmd.Flags().BoolVar(&all, "all", false, "probe every model (billable)")
	cmd.Flags().StringVar(&model, "model", "", "probe one model")
	return cmd
}

func (a *app) runCmd() *cobra.Command {
	return &cobra.Command{Use: "run -- <command> [args...]", Short: "Inject credentials into one child process", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		child := exec.CommandContext(cmd.Context(), args[0], args[1:]...)
		child.Stdin = os.Stdin
		for _, v := range os.Environ() {
			k, _, _ := strings.Cut(v, "=")
			switch strings.ToUpper(k) {
			case "NVI_SESSION_TOKEN", "NVI_API_KEY", "NVI_CLIENT_SECRET", "ANTHROPIC_API_KEY":
				continue
			}
			child.Env = append(child.Env, v)
		}
		child.Env = append(child.Env, "OPENAI_API_KEY="+a.cred.Access, "OPENAI_BASE_URL="+a.gateway+"/openai/v1", "ANTHROPIC_BASE_URL="+a.gateway+"/anthropic", "ANTHROPIC_AUTH_TOKEN="+a.cred.Access)
		secrets := []string{a.cred.Access, a.cred.Refresh, a.store.Secret}
		stdout := &redact.LineWriter{Out: a.out, Secrets: secrets}
		stderr := &redact.LineWriter{Out: a.stderr, Secrets: secrets}
		child.Stdout = stdout
		child.Stderr = stderr
		defer stdout.Flush()
		defer stderr.Flush()
		err := child.Run()
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			return exit{failed.ExitCode(), ""}
		}
		if err != nil {
			return errors.New("cannot start child process")
		}
		return nil
	}}
}
