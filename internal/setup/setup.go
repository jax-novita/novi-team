// Package setup plans all files for one client before applying any change.
// Journals contain only hashes; original bytes live in private backups.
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
	"slices"
	"strings"

	"github.com/jax-novita/novi-team/internal/local"
)

type journal struct {
	Path                string
	Original, Installed string
	Existed, Merged     bool
	Managed             map[string]string
	Pending             map[string]string `json:",omitempty"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func hash(v any) string         { raw, _ := json.Marshal(v); return digest(raw) }

type fileState struct {
	data   []byte
	exists bool
}

func readState(path string) (fileState, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return fileState{}, nil
	}
	if err != nil {
		return fileState{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0200 == 0 {
		return fileState{}, errors.New("configuration is read-only or not a regular file")
	}
	raw, err := os.ReadFile(path)
	return fileState{raw, true}, err
}
func (f fileState) equal(g fileState) bool {
	return f.exists == g.exists && bytes.Equal(f.data, g.data)
}

type mutation struct {
	path          string
	before, after fileState
}

func (m mutation) write() error {
	live, err := readState(m.path)
	if err != nil {
		return err
	}
	if !live.equal(m.before) {
		return errors.New("configuration changed during setup; retry")
	}
	if m.after.equal(m.before) {
		return nil
	}
	if !m.after.exists {
		return os.Remove(m.path)
	}
	return local.Write(m.path, m.after.data)
}

// Roll back only our own writes. Do not overwrite a user's intervening edit.
func commit(changes []mutation) error {
	for i, change := range changes {
		if err := change.write(); err != nil {
			for k := i - 1; k >= 0; k-- {
				prev := changes[k]
				if undoErr := (mutation{prev.path, prev.after, prev.before}).write(); undoErr != nil {
					return errors.Join(err, fmt.Errorf("rollback incomplete; check backups: %w", undoErr))
				}
			}
			return err
		}
	}
	return nil
}

type plan struct {
	changes   []mutation
	conflicts []string
}

func (p *plan) add(path string, old, new fileState) {
	if !old.equal(new) {
		p.changes = append(p.changes, mutation{path, old, new})
	}
}
func metadata(j journal) fileState { raw, _ := json.Marshal(j); return fileState{raw, true} }

func (c Config) Apply(ctx context.Context, uninstall bool) error {
	if !slices.Contains(Clients(), c.Client) {
		return errors.New("unsupported client")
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
	if c.Client == "magpie" {
		return c.applyMagpie(ctx, uninstall)
	}
	var p plan
	for _, spec := range c.files() {
		if err := p.prepare(c, spec, uninstall); err != nil {
			return err
		}
	}
	if err = commit(p.changes); err != nil {
		return err
	}
	if len(p.conflicts) > 0 {
		return fmt.Errorf("kept user edits to %s; original backup retained", strings.Join(p.conflicts, ", "))
	}
	return nil
}

func (p *plan) prepare(c Config, spec fileSpec, uninstall bool) error {
	state := filepath.Join(c.Home, ".nvi")
	meta := filepath.Join(state, spec.id+".json")
	record, err := readState(meta)
	if err != nil {
		return err
	}
	if uninstall && !record.exists {
		return nil
	} // Includes pre-v0.2 Claude installs.
	path := filepath.Join(c.Home, spec.relative)
	if stat, e := os.Lstat(path); e == nil && stat.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
	}
	current, err := readState(path)
	if err != nil {
		return err
	}
	doc, err := parse(c.Client, current.data)
	if err != nil {
		return err
	}
	j := journal{Path: path, Original: digest(current.data), Existed: current.exists}
	if record.exists {
		if json.Unmarshal(record.data, &j) != nil || j.Path != path || len(j.Original) != 64 || strings.ContainsAny(j.Original, "/\\") || len(j.Managed)+len(j.Pending) == 0 {
			return errors.New("invalid journal or changed config path")
		}
	} else {
		if spec.provider != "" && get(doc, spec.provider) != nil {
			return errors.New("existing nvi provider is not managed by this installation")
		}
		if spec.id == "pi-settings" && !c.SetDefault && (hasDefault(doc["defaultProvider"]) || hasDefault(doc["defaultModel"])) {
			return nil
		}
	}
	backupPath := filepath.Join(state, "backups", spec.id+"-"+j.Original+".bak")
	backup, err := readState(backupPath)
	if err != nil {
		return err
	}
	if (record.exists && !backup.exists) || (backup.exists && digest(backup.data) != j.Original) {
		return errors.New("original backup missing or corrupt; configuration untouched")
	}
	original := current
	if record.exists {
		original = fileState{backup.data, j.Existed}
		if j.Managed == nil {
			j.Managed = map[string]string{}
		}
		for key, value := range j.Pending {
			if hash(get(doc, key)) == value {
				j.Managed[key] = value
			}
		}
		// A re-install after a user edit must never enable full rollback again.
		if digest(current.data) != j.Installed {
			j.Merged = true
		}
	}
	if uninstall && !j.Merged {
		p.add(path, current, original)
		p.add(meta, record, fileState{})
		return nil
	}
	before, err := parse(c.Client, original.data)
	if err != nil {
		return err
	}
	changes := map[string]any{}
	next := map[string]string{}
	for key, value := range spec.values {
		live, prior := get(doc, key), get(before, key)
		if uninstall && j.Managed[key] == "" {
			continue
		}
		unchanged := reflect.DeepEqual(live, prior) && (uninstall || j.Managed[key] == "")
		if record.exists && hash(live) != j.Managed[key] && !unchanged {
			if !uninstall {
				return errors.New("managed settings edited by user; uninstall before reconfiguring")
			}
			p.conflicts = append(p.conflicts, key)
			continue
		}
		if uninstall {
			changes[key] = prior
		} else {
			changes[key] = value
			next[key] = hash(value)
		}
	}
	edited, err := patch(c.Client, current.data, changes, before)
	if err != nil {
		return err
	}
	if uninstall {
		if current.exists {
			p.add(path, current, fileState{edited, true})
		}
		p.add(meta, record, fileState{})
		return nil
	}
	if record.exists && j.Pending == nil && j.Installed == digest(edited) && bytes.Equal(edited, current.data) && reflect.DeepEqual(next, j.Managed) {
		return nil
	}
	if !backup.exists {
		p.add(backupPath, backup, fileState{current.data, true})
	}
	j.Installed = digest(edited)
	j.Pending = next
	pending := metadata(j)
	p.add(meta, record, pending)
	p.add(path, current, fileState{edited, true})
	j.Managed = next
	j.Pending = nil
	p.add(meta, pending, metadata(j))
	return nil
}
