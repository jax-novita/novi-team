package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/tidwall/sjson"
)

func TestProviderProfiles(t *testing.T) {
	fixtures := map[string]string{
		"claude":            `{"env":{"OTHER":"keep"},"theme":"light"}`,
		"claude-onboarding": `{"hasCompletedOnboarding":false,"projects":{"existing":{}}}`,
		"opencode":          `{"provider":{"personal":{"name":"keep"}},"model":"personal/original"}`,
		"pi":                `{"providers":{"personal":{"name":"keep"}}}`,
		"pi-settings":       `{"theme":"light"}`,
		"dsh":               "# existing settings\r\nllm-pi-ai:\r\n  providers:\r\n    personal:\r\n      displayName: keep\r\n",
	}
	for _, client := range []string{"opencode", "pi", "dsh", "claude"} {
		for _, scenario := range []string{"empty", "restore", "edited", "rotate", "corrupt"} {
			t.Run(client+"/"+scenario, func(t *testing.T) {
				c := fixture(t, client)
				c.Model = "vendor/model.3.2"
				specs := c.files()
				path := func(spec fileSpec) string { return filepath.Join(c.Home, spec.relative) }
				if scenario != "empty" {
					for _, spec := range specs {
						write(t, path(spec), []byte(fixtures[spec.id]))
					}
				}
				if scenario == "corrupt" {
					broken := path(specs[len(specs)-1])
					write(t, broken, []byte("[invalid"))
					if c.Apply(context.Background(), false) == nil || c.Check() == nil {
						t.Fatal("accepted broken config")
					}
					if string(read(t, broken)) != "[invalid" {
						t.Fatal("modified corrupt file")
					}
					if len(specs) > 1 && string(read(t, c.path())) != fixtures[client] {
						t.Fatal("partial multi-file update")
					}
					return
				}
				apply(t, c, false)
				first := read(t, c.path())
				apply(t, c, false)
				if !bytes.Equal(first, read(t, c.path())) {
					t.Fatal("reinstall changed primary")
				}
				if err := c.Check(); err != nil {
					t.Fatal(err)
				}
				if scenario == "rotate" {
					c.Model = "vendor/next"
					c.Token = "ROTATED-CANARY"
					apply(t, c, false)
					specs = c.files()
				}
				for _, spec := range specs {
					data := read(t, path(spec))
					doc, err := parse(client, data)
					if err != nil {
						t.Fatal(err)
					}
					for key, want := range spec.values {
						if !reflect.DeepEqual(get(doc, key), want) {
							t.Errorf("unexpected field %s", key)
						}
					}
					if spec.id == "claude-onboarding" && doc["hasCompletedOnboarding"] != true {
						t.Fatal("onboarding not completed")
					}
					if spec.id == "claude" {
						for _, k := range []string{"DEFAULT_SONNET_MODEL", "DEFAULT_OPUS_MODEL", "DEFAULT_HAIKU_MODEL", "SMALL_FAST_MODEL"} {
							if get(doc, "env.ANTHROPIC_"+k) != c.Model {
								t.Fatal(k)
							}
						}
					}
					if spec.id == "opencode" {
						models := get(doc, "provider.nvi.models").(map[string]any)
						if models[c.Model] == nil || doc["model"] != "nvi/"+c.Model {
							t.Fatal("model path was split")
						}
					}
					if spec.id == "dsh" && scenario != "empty" && (!bytes.Contains(data, []byte("# existing settings")) || !bytes.Contains(data, []byte("\r\n"))) {
						t.Fatal("YAML comments or line endings lost")
					}
					metadata := read(t, filepath.Join(c.Home, ".nvi", spec.id+".json"))
					if bytes.Contains(metadata, []byte("CANARY")) {
						t.Fatal("journal exposes credential")
					}
					if scenario == "edited" {
						if client == "dsh" {
							data = append(data, []byte("later: user-edit\r\n")...)
						} else {
							data, err = sjson.SetBytes(data, "later", "user-edit")
							if err != nil {
								t.Fatal(err)
							}
						}
						write(t, path(spec), data)
					}
				}
				apply(t, c, true)
				apply(t, c, true)
				for _, spec := range specs {
					if scenario == "empty" {
						if _, err := os.Stat(path(spec)); !errors.Is(err, os.ErrNotExist) {
							t.Fatal("generated file not removed")
						}
						continue
					}
					after := read(t, path(spec))
					if scenario != "edited" {
						if string(after) != fixtures[spec.id] {
							t.Fatal("not byte identical")
						}
						continue
					}
					got, err := parse(client, after)
					if err != nil {
						t.Fatal(err)
					}
					want, err := parse(client, []byte(fixtures[spec.id]))
					if err != nil {
						t.Fatal(err)
					}
					want["later"] = "user-edit"
					if !reflect.DeepEqual(got, want) || bytes.Contains(after, []byte("CANARY")) {
						t.Fatal("changed unrelated settings or retained secret", spec.id)
					}
				}
			})
		}
	}
}

func TestPiPreservesDefault(t *testing.T) {
	c := fixture(t, "pi")
	settings := filepath.Join(c.Home, ".pi/agent/settings.json")
	raw := []byte(`{"defaultProvider":"mine","defaultModel":"personal"}`)
	write(t, settings, raw)
	apply(t, c, false)
	if !bytes.Equal(read(t, settings), raw) {
		t.Fatal("replaced personal Pi default")
	}
	c.SetDefault = true
	apply(t, c, false)
	if !bytes.Contains(read(t, settings), []byte("nvi")) {
		t.Fatal("explicit default ignored")
	}
	apply(t, c, true)
	if !bytes.Equal(read(t, settings), raw) {
		t.Fatal("lost original defaults")
	}
}

func TestOwnershipAndRollback(t *testing.T) {
	ctx := context.Background()
	for _, client := range []string{"pi", "dsh", "opencode"} {
		c := fixture(t, client)
		raw, err := sjson.Set("{}", c.files()[0].provider+".name", "not ours")
		if err != nil {
			t.Fatal(err)
		}
		write(t, c.path(), []byte(raw))
		if c.Apply(ctx, false) == nil || string(read(t, c.path())) != raw {
			t.Fatal("adopted an unmanaged provider")
		}
	}
	c := fixture(t, "claude")
	dir := c.Home
	apply(t, c, false)
	journalPath := filepath.Join(dir, ".nvi", "claude-onboarding.json")
	write(t, journalPath, []byte("[broken"))
	if c.Apply(ctx, true) == nil || !bytes.Contains(read(t, c.path()), []byte(c.Token)) {
		t.Fatal("corrupt second journal caused partial rollback")
	}
	first := filepath.Join(dir, "one")
	second := filepath.Join(dir, "two")
	write(t, first, []byte("a"))
	write(t, second, []byte("user"))
	if err := commit([]mutation{{first, fileState{[]byte("a"), true}, fileState{[]byte("b"), true}}, {second, fileState{}, fileState{[]byte("bad"), true}}}); err == nil {
		t.Fatal("missed concurrent change")
	}
	if string(read(t, first)) != "a" || string(read(t, second)) != "user" {
		t.Fatal("failed to restore after write error")
	}
}

func TestLegacyClaude(t *testing.T) {
	c := fixture(t, "claude")
	old := []byte(`{"env":{"ANTHROPIC_MODEL":"personal"}}`)
	live := []byte(`{"env":{"ANTHROPIC_MODEL":"alpha","ANTHROPIC_AUTH_TOKEN":"CANARY-SETUP-SECRET"},"user":1}`)
	write(t, c.path(), live)
	onboarding := filepath.Join(c.Home, ".claude.json")
	write(t, onboarding, []byte(`{"unrelated":true}`))
	j := journal{Path: c.path(), Original: digest(old), Installed: digest([]byte("prior")), Existed: true, Managed: map[string]string{"env.ANTHROPIC_MODEL": hash("alpha"), "env.ANTHROPIC_AUTH_TOKEN": hash(c.Token)}}
	raw, _ := json.Marshal(j)
	write(t, filepath.Join(c.Home, ".nvi", "claude.json"), raw)
	write(t, filepath.Join(c.Home, ".nvi", "backups", "claude-"+digest(old)+".bak"), old)
	apply(t, c, true)
	if string(read(t, onboarding)) != `{"unrelated":true}` || bytes.Contains(read(t, c.path()), []byte(c.Token)) {
		t.Fatal("legacy uninstall failed")
	}
}

func TestDiscovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("NVI_MAGPIE_BIN", "")
	for i, folder := range []string{".local/bin", ".npm-global/bin", ".pi/agent/bin"} {
		client := Clients()[i]
		name := client
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		path := filepath.Join(home, folder, name)
		write(t, path, nil)
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
		if (Config{Home: home, Client: client}).executable() != path {
			t.Fatalf("failed to detect %s in %s", client, folder)
		}
	}
	for _, dir := range []string{".dsh", ".config/magpie"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	found, err := Targets(home, false)
	if err != nil || !slices.Equal(found, Clients()) {
		t.Fatal(found, err)
	}
	if managed, err := Targets(home, true); err != nil || len(managed) != 0 {
		t.Fatal("unmanaged targets included")
	}
}

func TestYAMLDocuments(t *testing.T) {
	c := fixture(t, "dsh")
	comment := []byte("# my settings\n")
	write(t, c.path(), comment)
	apply(t, c, false)
	if !bytes.Contains(read(t, c.path()), comment) {
		t.Fatal("lost comment")
	}
	apply(t, c, true)
	for _, raw := range []string{"llm-pi-ai: not-a-map\n", "one: 1\n---\ntwo: 2\n", "duplicate: x\nduplicate: y\n"} {
		write(t, c.path(), []byte(raw))
		if c.Apply(context.Background(), false) == nil || string(read(t, c.path())) != raw {
			t.Fatal("invalid YAML not preserved")
		}
	}
}
