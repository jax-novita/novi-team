// Package setup manages a single native configuration file per client. The
// journal stores hashes only. Original bytes are kept in a private backup.
package setup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/jax-novita/nvi/internal/local"
)

type Config struct{ Home, Client, Gateway, Token, Model string }

type journal struct {
	Path                string
	Original, Installed string
	Existed             bool
	Merged              bool
	Managed             map[string]string
	Pending             map[string]string `json:",omitempty"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func hash(v any) string { raw, _ := json.Marshal(v); return digest(raw) }

func (c Config) path() string {
	if c.Client == "codex" {
		return filepath.Join(c.Home, ".codex", "config.toml")
	}
	return filepath.Join(c.Home, ".claude", "settings.json")
}

func (c Config) values() map[string]string {
	if c.Client == "claude" {
		return map[string]string{"env.ANTHROPIC_BASE_URL": c.Gateway + "/anthropic", "env.ANTHROPIC_AUTH_TOKEN": c.Token, "env.ANTHROPIC_MODEL": c.Model}
	}
	return map[string]string{"model_provider": "nvi", "model": c.Model, "model_providers.nvi.name": "Novita Enterprise", "model_providers.nvi.base_url": c.Gateway + "/openai/v1", "model_providers.nvi.wire_api": "responses", "model_providers.nvi.experimental_bearer_token": c.Token}
}

func (c Config) Apply(ctx context.Context, uninstall bool) error {
	if c.Client != "codex" && c.Client != "claude" {
		return errors.New("expected codex or claude")
	}
	if !uninstall && (c.Model == "" || c.Token == "" || c.Gateway == "") {
		return errors.New("incomplete setup parameters")
	}
	state := filepath.Join(c.Home, ".nvi")
	unlock, err := local.Lock(ctx, state, "setup")
	if err != nil {
		return err
	}
	defer unlock()
	path := c.path()
	if stat, e := os.Lstat(path); e == nil && stat.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
	}
	stat, err := os.Stat(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if exists && (!stat.Mode().IsRegular() || stat.Mode().Perm()&0200 == 0) {
		return errors.New("configuration is read-only or not a regular file")
	}
	current, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	doc, err := parse(c.Client, current)
	if err != nil {
		return err
	}
	meta := filepath.Join(state, c.Client+".json")
	raw, err := os.ReadFile(meta)
	fresh := os.IsNotExist(err)
	if err != nil && !fresh {
		return err
	}
	j := journal{Path: path, Original: digest(current), Existed: exists}
	original := current
	if fresh {
		if uninstall {
			return nil
		}
		if c.Client == "codex" && get(doc, "model_providers.nvi") != nil {
			return errors.New("existing nvi provider is not managed by this installation")
		}
	} else {
		if json.Unmarshal(raw, &j) != nil || j.Path != path || len(j.Original) != 64 || strings.ContainsAny(j.Original, "/\\") {
			return errors.New("invalid journal or changed config path")
		}
	}
	backup := filepath.Join(state, "backups", c.Client+"-"+j.Original+".bak")
	if !fresh {
		original, err = os.ReadFile(backup)
		if err != nil || digest(original) != j.Original {
			return errors.New("original backup missing or corrupt; configuration untouched")
		}
		if j.Pending != nil {
			for key, value := range j.Pending {
				if hash(get(doc, key)) == value {
					if j.Managed == nil {
						j.Managed = map[string]string{}
					}
					j.Managed[key] = value
				}
			}
		}
	}
	before, err := parse(c.Client, original)
	if err != nil {
		return err
	}
	// Once there has been a user edit, a later re-install must not turn the
	// edited file into a candidate for full rollback.
	if !fresh && digest(current) != j.Installed {
		j.Merged = true
	}
	if uninstall && !j.Merged {
		live, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(live, current) {
			return errors.New("configuration changed during uninstall; retry")
		}
		if j.Existed {
			err = local.Write(path, original)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			return err
		}
		return os.Remove(meta)
	}
	changes := map[string]any{}
	next := map[string]string{}
	conflicts := []string{}
	for key, value := range c.values() {
		live := get(doc, key)
		prior := get(before, key)
		unchanged := reflect.DeepEqual(live, prior) && (uninstall || j.Managed[key] == "")
		if !fresh && hash(live) != j.Managed[key] && !unchanged {
			conflicts = append(conflicts, key)
			continue
		}
		if uninstall {
			changes[key] = prior
		} else {
			changes[key] = value
			next[key] = hash(value)
		}
	}
	if !uninstall && len(conflicts) > 0 {
		return errors.New("managed settings edited by user; uninstall before reconfiguring")
	}
	edited, err := patch(c.Client, current, changes, before)
	if err != nil {
		return err
	}
	if fresh {
		if err = local.Write(backup, current); err != nil {
			return err
		}
	}
	// Check for an editor save between parsing and committing the replacement.
	live, err := os.ReadFile(path)
	if (err != nil && !os.IsNotExist(err)) || exists != (err == nil) || !bytes.Equal(live, current) {
		return errors.New("configuration changed during setup; retry")
	}
	if !uninstall {
		if !fresh && j.Installed == digest(edited) && bytes.Equal(current, edited) {
			return nil
		}
		j.Installed = digest(edited)
		j.Pending = next
		encoded, _ := json.Marshal(j)
		if err = local.Write(meta, encoded); err != nil {
			return err
		}
	}
	if !bytes.Equal(current, edited) {
		if err = local.Write(path, edited); err != nil {
			return err
		}
	}
	if !uninstall {
		j.Managed = next
		j.Pending = nil
		encoded, _ := json.Marshal(j)
		return local.Write(meta, encoded)
	}
	if err = os.Remove(meta); err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("kept user edits to %s; original backup retained", strings.Join(conflicts, ", "))
	}
	return nil
}

func (c Config) Check() error {
	raw, err := os.ReadFile(c.path())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = parse(c.Client, raw)
	return err
}
