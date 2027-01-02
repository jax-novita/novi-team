package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jax-novita/novi-team/internal/auth"
	b "github.com/jax-novita/novi-team/internal/backend"
	"github.com/jax-novita/novi-team/internal/local"
	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func env(t *testing.T) *m.Server {
	t.Helper()
	s := m.New()
	t.Cleanup(s.Close)
	dir := t.TempDir()
	for k, v := range map[string]string{"HOME": dir, "USERPROFILE": dir, "NVI_TEAM_ID": m.Team, "NVI_GATEWAY": s.URL, "NVI_CLIENT_ID": "", "NVI_BROWSER_CLIENT_ID": "", "NVI_CLIENT_SECRET": m.Secret, "NVI_SESSION_TOKEN": "", "NVI_API_KEY": ""} {
		t.Setenv(k, v)
	}
	return s
}

func invoke(t *testing.T, want int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	got := Execute(context.Background(), args, &stdout, &stderr, "test")
	for _, canary := range []string{m.Key, m.Admin, m.Secret, m.Access, m.Refresh, m.Code, m.Session, m.Issued, "CANARYENV"} {
		if strings.Contains(stdout.String()+stderr.String(), canary) {
			t.Fatal("secret reached a terminal")
		}
	}
	if got != want {
		t.Fatalf("%s: code %d want %d: %s %s", args[0], got, want, stdout.String(), stderr.String())
	}
	return stdout.String() + stderr.String()
}

func TestPublicCommandName(t *testing.T) {
	env(t)
	if got := invoke(t, 0, "--version"); got != "novi-team version test\n" {
		t.Fatal(got)
	}
	if got := invoke(t, 0, "--help"); !strings.Contains(got, "novi-team [command]") {
		t.Fatal(got)
	}
	if got := invoke(t, 3, "--bad-flag"); !strings.Contains(got, "novi-team: invalid option; see novi-team --help") {
		t.Fatal(got)
	}
}

func TestEmployee(t *testing.T) {
	s := env(t)
	invoke(t, 2, "whoami")
	invoke(t, 3, "login", "--token", m.Session, "--api-key", m.Key)
	invoke(t, 3, "login", "--method", "invalid")
	invoke(t, 3, "login", "--no-browser", "--timeout", "20ms")
	invoke(t, 3, "login", "--method", "key", "--token", m.Session)
	t.Setenv("NVI_SESSION_TOKEN", m.Session)
	invoke(t, 0, "login", "--debug", "--json")
	if s.Count("/v2/user/key") != 1 {
		t.Fatal("no provisioning")
	}
	invoke(t, 0, "whoami")
	invoke(t, 0, "whoami", "--json")
	invoke(t, 0, "refresh")
	invoke(t, 3, "whoami", "--gateway", "http://127.0.0.1:1")
	invoke(t, 2, "whoami", "--team", "bad")
	invoke(t, 0, "models")
	invoke(t, 0, "models", "--json")
	invoke(t, 0, "quota")
	invoke(t, 0, "quota", "--json")
	for _, window := range []string{"today", "7d", "30d"} {
		for _, format := range []string{"--json", "--csv"} {
			got := invoke(t, 0, "usage", window, format)
			if !strings.Contains(got, "0.0300") || strings.Contains(got, "private-other") {
				t.Fatal("wrong attribution")
			}
		}
	}
	invoke(t, 0, "usage", "--by", "key")
	invoke(t, 3, "usage", "2d")
	invoke(t, 3, "usage", "--csv", "--json")
	invoke(t, 1, "member", "ls")
	invoke(t, 3, "setup", "claude", "--model", "missing")
	for _, tool := range []string{"codex", "claude"} {
		invoke(t, 0, "setup", tool)
		invoke(t, 0, "setup", tool)
		invoke(t, 0, "setup", tool, "--uninstall")
	}
	t.Setenv("NVI_TEST_CHILD", "yes")
	invoke(t, 0, "run", "--", os.Args[0], "-test.run=TestChild$")
	invoke(t, 3, "run", "--", "missing-command-nvi-test")
	invoke(t, 0, "logout")
	invoke(t, 2, "doctor")
	if !json.Valid([]byte(invoke(t, 2, "doctor", "--json"))) {
		t.Fatal("missing structured failure")
	}
	invoke(t, 0, "setup", "codex", "--uninstall")
	invoke(t, 3, "login", "--not-an-option")
}

func TestChild(t *testing.T) {
	if os.Getenv("NVI_TEST_CHILD") != "yes" {
		return
	}
	if os.Getenv("OPENAI_API_KEY") != m.Key || os.Getenv("ANTHROPIC_AUTH_TOKEN") != m.Key || os.Getenv("NVI_SESSION_TOKEN") != "" {
		os.Exit(7)
	}
	fmt.Println(m.Key)
	fmt.Fprintln(os.Stderr, m.Key)
}

func TestDoctorMatrix(t *testing.T) {
	s := env(t)
	invoke(t, 0, "login", "--api-key", m.Key)
	t.Setenv("OPENAI_API_KEY", "CANARYENV")
	path := "/openai/v1/chat/completions"
	if got := invoke(t, 0, "doctor"); !strings.Contains(got, "OPENAI_API_KEY") || s.Count(path) != 2 {
		t.Fatal("defaults")
	}
	invoke(t, 3, "doctor", "--model", "foo", "--all")
	for _, tc := range []struct {
		status, code int
		category     string
	}{{400, 0, "probe_incompatible"}, {401, 2, "auth"}, {402, 1, "budget"}, {403, 1, "forbidden"}, {429, 1, "rate_limit"}, {502, 1, "upstream_unavailable"}, {503, 1, "upstream_unavailable"}, {200, 1, "bad_response"}} {
		s.Model("alpha", m.Fault{Status: tc.status, Body: "<html>Bearer " + m.Key + "</html>"})
		got := invoke(t, tc.code, "doctor", "--model", "alpha", "--json")
		if !strings.Contains(got, tc.category) || !json.Valid([]byte(got)) {
			t.Errorf("bad doctor output %s", got)
		}
	}
	s.Model("alpha", m.Fault{Status: 429})
	before := s.Count(path)
	got := invoke(t, 1, "doctor", "--all")
	if s.Count(path)-before != 4 || !strings.Contains(got, "4s") {
		t.Fatal("probe cap or retry")
	}
	s.Revoke(true)
	invoke(t, 2, "whoami")
}

func TestAdmin(t *testing.T) {
	s := env(t)
	t.Setenv("NVI_API_KEY", m.Admin)
	invoke(t, 0, "login", "--method", "key")
	invoke(t, 0, "member", "ls")
	invoke(t, 0, "member", "ls", "--json")
	set := func(code int, extra ...string) string {
		return invoke(t, code, append([]string{"member", "set", "MEMBER@example.invalid"}, extra...)...)
	}
	for _, v := range []string{"0", "0.01", "-2", "1.234", "NaN", "1e3", "922337203685478"} {
		set(3, "--budget-usd", v)
	}
	path := "/openapi/v1/user/team/member-budget"
	if s.Count(path) != 0 {
		t.Fatal("invalid budget written")
	}
	set(0, "--budget-usd", "1.01")
	if !strings.Contains(invoke(t, 0, "member", "ls", "--json"), "10100") {
		t.Fatal("wrong units")
	}
	set(0, "--cycle", "unlimited")
	set(0, "--budget-usd", "10", "--cycle", "one-time", "--json")
	set(3, "--budget-usd", "2", "--cycle", "unlimited")
	set(3, "--cycle", "daily")
	set(3, "--models", "bad,")
	set(3, "--models", "a", "--budget-usd", "1")
	invoke(t, 3, "member", "set", "unknown", "--budget-usd", "2")
	invoke(t, 0, "member", "set", "key-1", "--models", "alpha,beta")
	s.Fail(path, s.Count(path)+1, m.Fault{Status: 200})
	set(1, "--budget-usd", "2")
	s.Fail(path, s.Count(path)+1, m.Fault{Status: 503})
	set(1, "--budget-usd", "2")
	invoke(t, 3, "member", "add", "bad")
	for _, op := range []string{"add", "remove"} {
		if !strings.Contains(invoke(t, 1, "member", op, "member@example.invalid"), "/settings/team") {
			t.Fatal("console link missing")
		}
	}
	s.Console(true)
	invoke(t, 0, "member", "add", "other@example.invalid")
	invoke(t, 0, "member", "remove", m.Member)
	invoke(t, 2, "quota")
}

func TestConcurrentProcesses(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	file := filepath.Join(home, ".nvi", "credentials.json")
	cred := auth.Credentials{Token: b.Token{Access: m.Access, Refresh: m.Refresh, Expires: time.Now()}, Method: "oauth", ClientID: "nvi", Gateway: s.URL, Identity: b.Identity{Team: m.Team, Member: m.Member, Role: "developer"}}
	raw, _ := json.Marshal(cred)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := local.Write(file, raw); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NVI_TEST_REFRESH", "yes")
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=TestRefreshHelper$")
			if data, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("child failure: %v %s", err, data)
			}
		}()
	}
	wg.Wait()
	if s.Count("/oauth/token") != 1 {
		t.Fatalf("refresh count %d", s.Count("/oauth/token"))
	}
	invoke(t, 0, "refresh")
	s.Fail("/openapi/v1/auth/userinfo", s.Count("/openapi/v1/auth/userinfo")+1, m.Fault{Status: 401})
	invoke(t, 0, "whoami")
	s.Fail("/openai/v1/chat/completions", 1, m.Fault{Status: 401})
	invoke(t, 0, "doctor", "--model", "alpha")
}

func TestRefreshHelper(t *testing.T) {
	if os.Getenv("NVI_TEST_REFRESH") == "yes" {
		invoke(t, 0, "whoami", "--json")
	}
}

func TestHeadlessOAuth(t *testing.T) {
	s := env(t)
	t.Setenv("NVI_CLIENT_ID", "nvi")
	reader, writer, _ := os.Pipe()
	defer reader.Close()
	done := make(chan int, 1)
	var stdout bytes.Buffer
	go func() {
		done <- Execute(context.Background(), []string{"login", "--no-browser", "--port", "0", "--timeout", "5s"}, &stdout, writer, "test")
		writer.Close()
	}()
	buf := make([]byte, 4096)
	n, err := reader.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Fields(string(buf[:n]))
	resp, err := http.Get(parts[len(parts)-1])
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if <-done != 0 {
		t.Fatal("loopback")
	}
	s.Fail("/openapi/v1/auth/userinfo", s.Count("/openapi/v1/auth/userinfo")+1, m.Fault{Status: 200, Body: `{"team_id":"team-test","member_id":"member-test","role":"admin"}`})
	invoke(t, 1, "member", "set", "key-1", "--models", "alpha")
}

func TestMoneyAndSelection(t *testing.T) {
	if money(-100) != "-0.0100" {
		t.Fatal("negative amount")
	}
	if _, err := member([]b.Budget{{Email: "A"}, {Email: "a"}}, "a"); err == nil {
		t.Fatal("ambiguous")
	}
	if len(choose([]b.Model{{ID: "deepseek/deepseek-v4.1-flash"}, {ID: "x"}, {ID: "y"}}, false)) != 2 {
		t.Fatal("selection")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { panic(m.Key) }

func TestPanicDoesNotPrintCredential(t *testing.T) {
	env(t)
	var stderr bytes.Buffer
	if code := Execute(context.Background(), []string{"--version"}, brokenWriter{}, &stderr, "test"); code != 3 || strings.Contains(stderr.String(), m.Key) {
		t.Fatal("unsanitized panic")
	}
}
