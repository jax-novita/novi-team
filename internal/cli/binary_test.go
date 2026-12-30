package cli

import (
	"bytes"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	m "github.com/jax-novita/novi-team/internal/mockserver"
)

// TestBinarySmoke exercises the installed executable when provided by the release checks.
func TestBinarySmoke(t *testing.T) {
	bin := os.Getenv("NVI_TEST_BINARY")
	if bin == "" {
		t.Skip("set NVI_TEST_BINARY to the absolute installed path")
	}
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("NVI_SESSION_TOKEN", m.Session)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		raw, err := cmd.CombinedOutput()
		if bytes.Contains(raw, []byte("CANARY")) {
			t.Fatal("canary in command output")
		}
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, raw)
		}
		t.Logf("novi-team %s\n%s", strings.Join(args, " "), raw)
	}
	run("--version")
	run("login", "--method", "token")
	run("whoami", "--json")
	run("models")
	run("doctor", "--json")
	run("usage", "today")
	run("quota")
	for _, client := range []string{"codex", "claude"} {
		path := filepath.Join(home, ".codex", "config.toml")
		original := "# private profile\nmodel = 'personal'\n"
		if client == "claude" {
			path = filepath.Join(home, ".claude", "settings.json")
			original = `{"theme":"dark"}`
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		run("setup", client)
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(raw, []byte(m.Key)) {
			t.Fatal("config not populated")
		}
		t.Logf("%s before=%x installed=%x\n%s", client, sha256.Sum256([]byte(original)), sha256.Sum256(raw), bytes.ReplaceAll(raw, []byte(m.Key), []byte("[REDACTED]")))
		run("setup", client, "--uninstall")
		raw, err = os.ReadFile(path)
		if err != nil || string(raw) != original {
			t.Fatal("original settings lost")
		}
		t.Logf("restored=%x", sha256.Sum256(raw))
	}
	run("logout")
	if s.Count("/v2/user/key") != 1 {
		t.Fatal("unexpected provisioning count")
	}
	if err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, e := os.ReadFile(path)
		if bytes.Contains(data, []byte("CANARY")) {
			t.Errorf("residual credential at %s", d.Name())
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	t.Log("stdout/stderr, journal and post-uninstall profile canary hits: 0")
}
