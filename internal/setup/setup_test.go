package setup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, client string) Config {
	return Config{Home: t.TempDir(), Client: client, Token: "CANARY-SETUP-SECRET", Gateway: "http://127.0.0.1:9999", Model: "alpha"}
}

func apply(t *testing.T, c Config, remove bool) {
	t.Helper()
	if err := c.Apply(context.Background(), remove); err != nil {
		t.Fatal(err)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, client := range []string{"codex", "claude"} {
		for _, scenario := range []string{"new", "existing", "edited", "conflict", "corrupt", "lost-backup", "rotate", "empty"} {
			t.Run(client+"/"+scenario, func(t *testing.T) {
				c := fixture(t, client)
				path := c.path()
				ctx := context.Background()
				initial := []byte("# user\r\nmodel = 'personal' # keep\r\nmodel_provider = 'mine'\r\n[mcp_servers.mytool]\r\ncommand = 'mytool'\r\n")
				if client == "claude" {
					initial = []byte("{\r\n  \"theme\":\"dark\",\r\n  \"env\":{\"OTHER\":\"mine\",\"ANTHROPIC_MODEL\":\"personal\"}\r\n}\r\n")
				}
				initial = append(bytes.Clone(bom), initial...)
				if scenario == "empty" || scenario == "new" {
					initial = nil
				}
				if scenario == "corrupt" {
					bad := []byte("[[invalid")
					write(t, path, bad)
					if c.Apply(ctx, false) == nil || c.Check() == nil || !bytes.Equal(read(t, path), bad) {
						t.Fatal("corrupt config overwritten")
					}
					return
				}
				if scenario != "new" {
					write(t, path, initial)
				}
				apply(t, c, false)
				installed := read(t, path)
				if !bytes.Contains(installed, []byte(c.Token)) || c.Check() != nil {
					t.Fatal("credential not installed")
				}
				if len(initial) > 0 && (!bytes.HasPrefix(installed, bom) || !bytes.Contains(installed, []byte("\r\n"))) {
					t.Fatal("encoding changed")
				}
				meta := filepath.Join(c.Home, ".nvi", client+".json")
				if bytes.Contains(read(t, meta), []byte(c.Token)) {
					t.Fatal("secret in journal")
				}
				apply(t, c, false)
				if !bytes.Equal(installed, read(t, path)) {
					t.Fatal("not idempotent")
				}
				t.Logf("initial=%s installed=%s", digest(initial), digest(installed))
				if scenario == "lost-backup" {
					if err := os.Rename(filepath.Join(c.Home, ".nvi", "backups"), filepath.Join(c.Home, "saved")); err != nil {
						t.Fatal(err)
					}
					if c.Apply(ctx, true) == nil || !bytes.Equal(installed, read(t, path)) {
						t.Fatal("unsafe uninstall")
					}
					return
				}
				if scenario == "rotate" {
					c.Token = "rotated-canary"
					apply(t, c, false)
					if !bytes.Contains(read(t, path), []byte(c.Token)) {
						t.Fatal("rotation failed")
					}
				}
				if scenario == "edited" || scenario == "conflict" {
					changed := bytes.Replace(installed, []byte("dark"), []byte("solarized"), 1)
					if client == "codex" {
						changed = append(changed, []byte("\r\n[mcp_servers.after]\r\ncommand = 'solarized'\r\n")...)
					}
					if scenario == "conflict" {
						changed = bytes.Replace(changed, []byte("alpha"), []byte("mine-later"), 1)
					}
					write(t, path, changed)
					if scenario == "edited" {
						c.Token = "refreshed-value"
						apply(t, c, false)
					}
					err := c.Apply(ctx, true)
					if (err != nil) != (scenario == "conflict") {
						t.Fatalf("conflict handling: %v", err)
					}
					result := string(read(t, path))
					if !strings.Contains(result, "solarized") || strings.Contains(result, c.Token) || c.Check() != nil {
						t.Fatal("did not preserve later edits")
					}
					if scenario == "edited" && !strings.Contains(result, "personal") || scenario == "conflict" && !strings.Contains(result, "mine-later") {
						t.Fatal("model conflict")
					}
					t.Logf("edited: retained solarized, credential removed, sha256=%s", digest([]byte(result)))
					return
				}
				apply(t, c, true)
				apply(t, c, true)
				if scenario == "new" {
					if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("generated file still present")
					}
				} else if restored := read(t, path); !bytes.Equal(restored, initial) {
					t.Fatal("not restored")
				} else {
					t.Logf("restored=%s", digest(restored))
				}
			})
		}
	}
}

func TestReadOnlyConfig(t *testing.T) {
	c := fixture(t, "codex")
	write(t, c.path(), []byte("# original"))
	if err := os.Chmod(c.path(), 0400); err != nil {
		t.Fatal(err)
	}
	if c.Apply(context.Background(), false) == nil {
		t.Fatal("overwrote read-only config")
	}
	_ = os.Chmod(c.path(), 0600)
}

func TestSymlink(t *testing.T) {
	c := fixture(t, "codex")
	write(t, c.path(), []byte("# original"))
	target := filepath.Join(c.Home, "target")
	if err := os.Rename(c.path(), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, c.path()); err != nil {
		const privilegeNotHeld = syscall.Errno(1314) // Windows ERROR_PRIVILEGE_NOT_HELD
		if runtime.GOOS == "windows" && (errors.Is(err, privilegeNotHeld) || errors.Is(err, os.ErrPermission)) {
			t.Skipf("Windows symlink privilege unavailable: %v", err)
		}
		t.Fatal(err)
	}
	apply(t, c, false)
	apply(t, c, true)
	stat, _ := os.Lstat(c.path())
	if stat.Mode()&os.ModeSymlink == 0 || string(read(t, target)) != "# original" {
		t.Fatal("link lost")
	}
}

func TestAvoidUnrelatedTOMLChange(t *testing.T) {
	c := fixture(t, "codex")
	raw := []byte("description = '''\nmodel = 'not a setting'\n'''\nmodel = 'real-model'\n")
	write(t, c.path(), raw)
	if c.Apply(context.Background(), false) == nil || !bytes.Equal(read(t, c.path()), raw) {
		t.Fatal("changed multiline string")
	}
}
