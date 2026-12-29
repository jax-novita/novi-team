package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	m "github.com/jax-novita/nvi/internal/mockserver"
)

// Serve only this test's executable, its checksum and the checked-in scripts.
func localRelease(t *testing.T, bin string) string {
	t.Helper()
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	asset := "nvi-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	sum := fmt.Sprintf("%x  %s\n", sha256.Sum256(data), asset)
	mux := http.NewServeMux()
	mux.HandleFunc("/download/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sum) })
	mux.HandleFunc("/download/"+asset, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) })
	for _, name := range []string{"install.sh", "install.ps1"} {
		script, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		mux.HandleFunc("/download/"+name, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write(script)
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL + "/download"
}

func TestBinaryOnboarding(t *testing.T) {
	bin := os.Getenv("NVI_TEST_BINARY")
	if bin == "" {
		t.Skip("set NVI_TEST_BINARY to the absolute installed path")
	}
	s := env(t)
	release := localRelease(t, bin)
	run := func(executable string, args ...string) []byte {
		t.Helper()
		raw, err := exec.Command(executable, args...).CombinedOutput()
		if bytes.Contains(raw, []byte("CANARY")) {
			t.Fatal("credential in onboarding output")
		}
		if err != nil {
			t.Fatalf("%s failed: %v %s", filepath.Base(executable), err, raw)
		}
		t.Log(strings.TrimSpace(string(raw)))
		return raw
	}
	t.Setenv("NVI_API_KEY", m.Admin)
	run(bin, "login", "--method", "key")
	run(bin, "handoff", "--release-url", release, "--debug")
	var h handoff
	if err := json.Unmarshal(run(bin, "handoff", "--release-url", release, "--json"), &h); err != nil {
		t.Fatal(err)
	}
	if h.Login != "nvi login --team "+m.Team+" --gateway "+s.URL || h.Setup != "nvi setup" {
		t.Fatal("unexpected handoff commands")
	}
	// A different profile signs in with its own session, not the admin's key.
	home := t.TempDir()
	dest := filepath.Join(home, ".local", "bin")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("NVI_INSTALL_DIR", dest)
	t.Setenv("NVI_GATEWAY", "")
	t.Setenv("NVI_TEAM_ID", "")
	t.Setenv("NVI_API_KEY", "")
	t.Setenv("NVI_SESSION_TOKEN", m.Session)
	t.Setenv("NVI_RELEASE_URL", "")
	installed := filepath.Join(dest, "nvi")
	if runtime.GOOS == "windows" {
		installed += ".exe"
		if shell := os.Getenv("NVI_TEST_GIT_BASH"); shell != "" {
			run(shell, "-ec", h.InstallSH)
		}
		for _, shell := range []string{"powershell.exe", "pwsh.exe"} {
			if shell == "pwsh.exe" {
				if _, err := exec.LookPath(shell); err != nil {
					t.Log("pwsh not installed; PowerShell 7 not exercised")
					continue
				}
			}
			t.Log("installer:", shell)
			run(shell, "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; function Get-FileHash { throw 'unexpected hash cmdlet dependency' }; "+h.InstallPS)
		}
	} else {
		run("sh", "-ec", h.InstallSH)
	}
	run(installed, strings.Fields(h.Login)[1:]...)
	originals := map[string]string{
		".codex/config.toml":             "model = 'personal'\n",
		".claude/settings.json":          `{"theme":"dark"}`,
		".claude.json":                   `{"projects":{},"hasCompletedOnboarding":false}`,
		".config/opencode/opencode.json": `{"provider":{"mine":{}}}`,
		".pi/agent/models.json":          `{"providers":{"mine":{}}}`,
		".pi/agent/settings.json":        `{"theme":"light"}`,
		".dsh/settings.yaml":             "# Existing provider\nllm-pi-ai:\n  providers:\n    mine: {}\n",
	}
	t.Setenv("NVI_MAGPIE_BIN", os.Args[0])
	t.Setenv("NVI_TEST_MAGPIE", filepath.Join(home, "magpie-events"))
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	for name, contents := range originals {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run(installed, strings.Fields(h.Setup)[1:]...)
	if s.Count(probePath) != 1 || s.Count("/v2/user/key") != 1 {
		t.Fatal("expected exactly one member key and one model probe")
	}
	for name := range originals {
		data, err := os.ReadFile(filepath.Join(home, name))
		if name == ".claude.json" || name == ".pi/agent/settings.json" {
			if err != nil || bytes.Contains(data, []byte("CANARY")) || bytes.Equal(data, []byte(originals[name])) {
				t.Fatal("secondary settings missing or unsafe", name)
			}
			continue
		}
		if err != nil || !bytes.Contains(data, []byte(m.Key)) || bytes.Contains(data, []byte(m.Admin)) {
			t.Fatal("unexpected client credentials")
		}
	}
	for _, name := range []string{"codex.json", "claude.json", "claude-onboarding.json", "opencode.json", "pi.json", "pi-settings.json", "dsh.json", "magpie.json"} {
		journal, err := os.ReadFile(filepath.Join(home, ".nvi", name))
		if err != nil || bytes.Contains(journal, []byte("CANARY")) {
			t.Fatal("missing or unsafe journal")
		}
	}
	run(installed, "logout")
	run(installed, "setup", "--uninstall")
	for name, original := range originals {
		restored, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(restored) != original {
			t.Fatal("client not restored")
		}
	}
	events, err := os.ReadFile(os.Getenv("NVI_TEST_MAGPIE"))
	if err != nil || string(events) != "add key rm " {
		t.Fatal("unexpected Magpie event sequence")
	}
	t.Log("handoff -> install -> login -> setup: 6 clients, 1 probe, 0 canary hits; all originals restored offline")
}
