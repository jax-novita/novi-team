package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jax-novita/novi-team/internal/auth"
	b "github.com/jax-novita/novi-team/internal/backend"
	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func visitAuthorization(t *testing.T, target, gateway string) {
	t.Helper()
	if !strings.HasPrefix(target, gateway+"/oauth/authorize?") || !strings.HasPrefix(gateway, "http://127.0.0.1:") {
		t.Fatal("unexpected authorization origin")
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 2 || req.URL.Hostname() != "127.0.0.1" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Get(target)
	if err != nil {
		t.Fatal("mock navigation failed")
	}
	defer resp.Body.Close()
	page, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(page), "Novita") || bytes.Contains(page, []byte("CANARY")) || bytes.Contains(page, []byte("accessToken")) {
		t.Fatal("unsafe or missing confirmation")
	}
}

type mockBrowser struct {
	t       *testing.T
	gateway string
	stderr  bytes.Buffer
}

func (w *mockBrowser) Write(data []byte) (int, error) {
	n, err := w.stderr.Write(data)
	if _, target, ok := strings.Cut(strings.TrimSpace(string(data)), ": http://"); ok {
		visitAuthorization(w.t, "http://"+target, w.gateway)
	}
	return n, err
}

func TestBrowserCLI(t *testing.T) {
	s := env(t)
	t.Setenv("NVI_TEAM_ID", "")
	t.Setenv("NVI_BROWSER_CLIENT_ID", "test-browser")
	login := func(want int, flags ...string) string {
		t.Helper()
		var out bytes.Buffer
		browser := &mockBrowser{t: t, gateway: s.URL}
		args := append([]string{"login", "--no-browser", "--debug", "--timeout", "5s"}, flags...)
		code := Execute(context.Background(), args, &out, browser, "test")
		raw := out.String() + browser.stderr.String()
		if code != want || strings.Contains(raw, "CANARY") || strings.Contains(raw, "accessToken") {
			t.Fatalf("unexpected browser outcome: %d", code)
		}
		return raw
	}
	if !strings.Contains(login(0), "method=browser_oauth") || s.Requests()[0].Query.Get("client_id") != "test-browser" {
		t.Fatal("browser defaults ignored")
	}
	path := filepath.Join(os.Getenv("HOME"), ".nvi", "credentials.json")
	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte("refresh_token")) {
		t.Fatal("unwanted refresh credential")
	}
	if !strings.Contains(login(2, "--team", "wrong", "--method", "browser"), "novi-team login --team wrong") {
		t.Fatal("no team recovery hint")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("credentials overwritten by wrong team")
	}
	login(0, "--team", m.Team, "--method", "oauth")
	if !strings.Contains(invoke(t, 1, "member", "set", "key-1", "--models", "alpha"), "unsupported") {
		t.Fatal("unsupported policy not flagged")
	}
	checkRenew := func(args ...string) {
		t.Helper()
		notice := invoke(t, 2, args...)
		if !strings.Contains(notice, "novi-team login") || !strings.Contains(notice, "Authorize") {
			t.Fatal("no renewal guidance")
		}
	}
	checkRenew("refresh")
	s.Model("alpha", m.Fault{Status: 401, Body: m.Access})
	checkRenew("doctor", "--json", "--model", "alpha")
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	checkRenew("setup")
	s.Fail("/openai/v1/models", s.Count("/openai/v1/models")+1, m.Fault{Status: 401, Body: m.Access})
	checkRenew("models")
	s.Revoke(true)
	checkRenew("whoami", "--debug")
	checkRenew("doctor", "--json")
	if s.Count("/oauth/token") != 0 || s.Count("/v2/user/key") != 0 {
		t.Fatal("unexpected exchange, refresh or key creation")
	}
}

func TestDefaultKeyFromEnvironment(t *testing.T) {
	s := env(t)
	t.Setenv("NVI_API_KEY", m.Key)
	if !strings.Contains(invoke(t, 0, "login", "--no-browser", "--timeout", "2s"), "method=key") || s.Count("/oauth/authorize") != 0 {
		t.Fatal("ignored existing key")
	}
}

func TestDefaultBrowserHandoff(t *testing.T) {
	t.Setenv("NVI_CLIENT_ID", "")
	var out bytes.Buffer
	a := app{out: &out, json: true, cred: auth.Credentials{Gateway: v1.Default, Method: auth.BrowserMethod, Token: b.Token{Access: m.Access}, Identity: b.Identity{Team: m.Team, Role: "owner"}}}
	cmd := a.handoffCmd()
	cmd.SetArgs([]string{})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	var h handoff
	if json.Unmarshal(out.Bytes(), &h) != nil || h.Login != "novi-team login --team "+m.Team || h.ClientID != "" || strings.Contains(out.String(), "CANARY") {
		t.Fatal("unsafe production handoff")
	}
	for _, term := range []string{"company Google", "Join Team", "terms", "Authorize", "No API key"} {
		if !strings.Contains(h.Note, term) {
			t.Fatal("incomplete onboarding note")
		}
	}
}
