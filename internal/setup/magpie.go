package setup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jax-novita/novi-team/internal/local"
)

const magpieMarker = `{"provider":"nvi"}`

func (c Config) applyMagpie(ctx context.Context, uninstall bool) error {
	path := filepath.Join(c.Home, ".nvi", "magpie.json")
	state, err := readState(path)
	if err != nil {
		return err
	}
	if state.exists && string(state.data) != magpieMarker {
		return errors.New("invalid Magpie journal; no changes made")
	}
	if uninstall && !state.exists {
		return nil
	}
	bin := c.executable()
	if bin == "" {
		return errors.New("Magpie CLI not found; set NVI_MAGPIE_BIN")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Do not attach the child to our terminal: even failure output from another
	// CLI may contain credentials. The only credential channel is stdin.
	run := func(input string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, append([]string{"provider"}, args...)...)
		for _, entry := range os.Environ() {
			name, _, _ := strings.Cut(entry, "=")
			switch strings.ToUpper(name) {
			case "NVI_API_KEY", "NVI_CLIENT_SECRET", "NVI_SESSION_TOKEN":
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		if input != "" {
			cmd.Stdin = strings.NewReader(input + "\n")
		}
		return cmd.CombinedOutput()
	}
	if uninstall {
		if _, err := run("", "rm", "nvi"); err != nil {
			return errors.New("Magpie could not remove provider nvi; check the local application and retry")
		}
		return os.Remove(path)
	}
	openai := "url=" + c.Gateway + "/openai/v1"
	anthropic := "anthropic=" + c.Gateway + "/anthropic"
	// New providers take key=- on stdin. Use the explicit key subcommand as
	// well: some versions interpret custom provider fields as literal strings.
	existing := state.exists
	if !existing {
		reply, err := run(c.Token, "add", "Novita Enterprise", "id=nvi", openai, anthropic, "key=-")
		if err != nil {
			lower := bytes.ToLower(reply)
			existing = bytes.Contains(lower, []byte("there is a provider \"nvi\" already")) || bytes.Contains(lower, []byte("already exists")) || bytes.Contains(lower, []byte("already in use")) || bytes.Contains(lower, []byte("duplicate")) || bytes.Contains(lower, []byte("已存在"))
			if !existing {
				return errors.New("Magpie could not add provider nvi; check the local application")
			}
		}
	}
	if existing {
		if _, err = run("", "set", "nvi", openai, anthropic); err != nil {
			return errors.New("Magpie could not update provider nvi")
		}
	}
	if !state.exists {
		if err = local.Write(path, []byte(magpieMarker)); err != nil {
			return errors.New("Magpie provider configured but local journal not saved; check provider nvi")
		}
	}
	if _, err = run(c.Token, "key", "nvi", "-"); err != nil {
		return errors.New("Magpie key update failed; retry novi-team setup magpie")
	}
	return nil
}
