package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	m "github.com/jax-novita/novi-team/internal/mockserver"
)

const probePath = "/openai/v1/chat/completions"

func TestAutomaticSetup(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	guidance := invoke(t, 3, "setup")
	if !strings.Contains(guidance, "@openai/codex") || !strings.Contains(guidance, "@anthropic-ai/claude-code") || len(s.Requests()) != 0 {
		t.Fatal("expected local install instructions without network access")
	}
	invoke(t, 0, "setup", "--uninstall")
	invoke(t, 0, "login", "--api-key", m.Key)
	for _, client := range []string{"codex", "claude"} {
		name := client
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("not executed"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	detected, err := setupTargets(home, false)
	if err != nil || !slices.Equal(detected, []string{"codex", "claude"}) {
		t.Fatal("PATH detection failed", err)
	}
	invoke(t, 3, "setup", "--model", "not-in-catalog")
	invoke(t, 3, "setup", "unsupported")
	if s.Count(probePath) != 0 {
		t.Fatal("probed invalid input")
	}
	for _, test := range []struct{ status, code int }{{401, 2}, {403, 1}, {400, 1}, {503, 1}} {
		s.Model("alpha", m.Fault{Status: test.status, Body: m.Key})
		before := s.Count(probePath)
		invoke(t, test.code, "setup")
		if s.Count(probePath) != before+1 {
			t.Fatal("expected one probe")
		}
		if _, err = os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
			t.Fatal("configuration written after rejected probe")
		}
	}
	s.Model("alpha", m.Fault{})
	invoke(t, 0, "setup", "--model", "beta")
	if s.Count(probePath) != 5 {
		t.Fatal("expected one probe for both clients")
	}
	for _, path := range []string{".codex/config.toml", ".claude/settings.json"} {
		data, e := os.ReadFile(filepath.Join(home, path))
		if e != nil || !strings.Contains(string(data), "beta") {
			t.Fatalf("missing model in %s", path)
		}
	}
	t.Setenv("PATH", t.TempDir())
	invoke(t, 0, "logout")
	invoke(t, 0, "setup", "--uninstall")
	for _, path := range []string{".codex/config.toml", ".claude/settings.json"} {
		if _, err = os.Stat(filepath.Join(home, path)); !os.IsNotExist(err) {
			t.Fatal("generated file left behind")
		}
	}
	invoke(t, 0, "setup", "--uninstall")
}

func TestProfileDiscoveryAndUninstall(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	invoke(t, 0, "login", "--api-key", m.Key)
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0700); err != nil {
		t.Fatal(err)
	}
	invoke(t, 0, "setup")
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatal("touched undetected client")
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.WriteFile(path, []byte("bad = ["), 0600); err != nil {
		t.Fatal(err)
	}
	invoke(t, 3, "setup")
	if s.Count(probePath) != 1 {
		t.Fatal("charged probe on corrupt config")
	}
	invoke(t, 0, "setup", "--uninstall")
	if data, err := os.ReadFile(path); err != nil || string(data) != "bad = [" {
		t.Fatal("changed unmanaged settings")
	}
}

func TestHandoff(t *testing.T) {
	s := env(t)
	invoke(t, 2, "handoff")
	invoke(t, 0, "login", "--api-key", m.Key)
	invoke(t, 1, "handoff")
	t.Setenv("NVI_API_KEY", m.Admin)
	t.Setenv("NVI_SESSION_TOKEN", m.Session)
	invoke(t, 0, "login", "--method", "key")
	notice := invoke(t, 0, "handoff", "--debug")
	if !strings.Contains(notice, "https://github.com/jax-novita/novi-team/releases/latest/download/install.sh") || !strings.Contains(notice, "novi-team login --team "+m.Team+" --gateway "+s.URL) || strings.Contains(notice, "--client-id") || strings.Contains(notice, "@") {
		t.Fatal("unexpected default handoff")
	}
	t.Setenv("NVI_CLIENT_ID", "public-id")
	var h handoff
	raw := invoke(t, 0, "handoff", "--json", "--release-url", "https://downloads.example.org/novi-team/")
	if json.Unmarshal([]byte(raw), &h) != nil || h.Team != m.Team || h.Gateway != s.URL || h.ClientID != "public-id" || !strings.Contains(h.Login, "--client-id public-id") || h.Setup != "novi-team setup" {
		t.Fatal("incomplete JSON handoff")
	}
	if !strings.Contains(h.InstallPS, "/novi-team/install.ps1") || !strings.Contains(h.InstallSH, "/novi-team/install.sh") || strings.Contains(raw, "CANARY") {
		t.Fatal("unsafe handoff")
	}
	for _, bad := range []string{"http://external.invalid", "https://example.org/a?sig=" + m.Secret, "https://test:password@example.org", "https://example.org/x';echo bad", "https://example.org/" + m.Key, "https://example.org/" + m.Session, "https://example.org/" + m.Refresh + "#a"} {
		invoke(t, 3, "handoff", "--release-url", bad)
	}
	t.Setenv("NVI_CLIENT_ID", "injected;bad")
	invoke(t, 3, "handoff")
}

func TestAdminRoleAndBudgetReadback(t *testing.T) {
	s := env(t)
	invoke(t, 0, "login", "--api-key", m.Admin)
	who := "/openapi/v1/auth/userinfo"
	for _, role := range []string{"OWNER", "Admin", "aDmIn"} {
		s.Fail(who, s.Count(who)+1, m.Fault{Status: 200, Body: `{"team_id":"team-test","member_id":"admin","role":"` + role + `"}`})
		invoke(t, 0, "member", "ls")
	}
	list := "/openapi/v1/user/team/budget-list"
	s.Fail(list, s.Count(list)+1, m.Fault{Status: 200, Body: `{"budgets":[{"member_id":"member-test","role":"Owner"}]}`})
	invoke(t, 3, "member", "remove", m.Member)
	if s.Count("/v1/user/team/remove-member") != 0 {
		t.Fatal("attempted owner removal")
	}
	for _, tc := range []struct {
		cycle, kind, period string
		code                int
	}{
		{"one-time", "One-time", "Monthly", 0}, {"monthly", "Recurring", "Yearly", 1}, {"one-time", "Recurring", "", 1},
	} {
		body := `{"budgets":[{"member_id":"member-test","budget_type":"` + tc.kind + `","budget_limit":"10000","cycle":"` + tc.period + `"}]}`
		s.Fail(list, s.Count(list)+2, m.Fault{Status: 200, Body: body})
		invoke(t, tc.code, "member", "set", m.Member, "--budget-usd", "1.00", "--cycle", tc.cycle)
	}
}

func TestAutomaticModelProtocols(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	for _, dir := range []string{".codex", ".claude"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	invoke(t, 0, "login", "--api-key", m.Key)
	const catalog = "/openai/v1/models"
	s.Fail(catalog, 1, m.Fault{Status: 200, Body: `{"data":[{"id":"chat","endpoints":["chat/completions"]},{"id":"codex-only","endpoints":["responses"]}]}`})
	invoke(t, 3, "setup")
	if s.Count(probePath) != 0 {
		t.Fatal("billed unsupported client protocol")
	}
	s.Fail(catalog, 2, m.Fault{Status: 200, Body: `{"data":[{"id":"chat","endpoints":["chat/completions"]},{"id":"shared","endpoints":["responses","anthropic","chat/completions"]}]}`})
	got := invoke(t, 0, "setup")
	if strings.Count(got, "configured shared") != 2 || s.Count(probePath) != 1 {
		t.Fatal("did not select a single compatible model")
	}
	path := filepath.Join(home, ".claude", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "shared", "personal", 1)
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	invoke(t, 3, "setup", "--uninstall")
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatal("unrelated client left configured")
	}
	data, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "personal") || strings.Contains(string(data), m.Key) {
		t.Fatal("lost edit or left credential behind")
	}
}
