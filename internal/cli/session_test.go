package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	m "github.com/jax-novita/novi-team/internal/mockserver"
	"github.com/jax-novita/novi-team/internal/setup"
)

// The installed binary starts this test executable instead of touching a real
// Magpie instance. Deliberately echo the synthetic key to test child isolation.
func TestMain(tests *testing.M) {
	if events := os.Getenv("NVI_TEST_MAGPIE"); events != "" && len(os.Args) > 2 && os.Args[1] == "provider" {
		if strings.Contains(strings.Join(os.Args, " "), "CANARY") || os.Getenv("NVI_SESSION_TOKEN") != "" {
			os.Exit(10)
		}
		if os.Args[2] == "add" || os.Args[2] == "key" {
			input, _ := io.ReadAll(os.Stdin)
			token := strings.TrimSpace(string(input))
			if token != m.Key && token != m.Access {
				os.Exit(11)
			}
			fmt.Fprint(os.Stderr, token)
		}
		f, err := os.OpenFile(events, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(12)
		}
		fmt.Fprint(f, os.Args[2]+" ")
		f.Close()
		os.Exit(0)
	}
	os.Exit(tests.Run())
}

func TestMemberSession(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	const email = "teammate@example.invalid"
	t.Setenv("NVI_SESSION_TOKEN", m.Session)
	invoke(t, 1, "member", "add", email)
	invoke(t, 2, "member", "add", email, "--session", m.AdminSession, "--team", "different")
	const path = "/v1/user/team/batch-invite-by-email"
	if s.Count(path) != 0 {
		t.Fatal("unauthorized invite")
	}
	raw := invoke(t, 0, "member", "add", email, "--session", m.AdminSession, "--json")
	var answer struct {
		Email string
		Link  string `json:"invite_url"`
	}
	if json.Unmarshal([]byte(raw), &answer) != nil || answer.Email != email || answer.Link != "https://example.invalid/team-invite?token=mock-invitation" {
		t.Fatal("missing invite URL")
	}
	if _, err := os.Stat(filepath.Join(home, ".nvi", "credentials.json")); !os.IsNotExist(err) {
		t.Fatal("session saved")
	}
	t.Setenv("NVI_SESSION_TOKEN", m.AdminSession)
	invoke(t, 0, "login", "--api-key", m.Admin)
	got := invoke(t, 0, "member", "add", email, "--debug")
	if !strings.Contains(got, answer.Link) || strings.Contains(got, "CANARY") {
		t.Fatal("expected private invitation URL only")
	}
	s.Fail(path, s.Count(path)+1, m.Fault{Status: 200, Body: `{"urls":[{"invite_url":"https://example.invalid/not-yours","email":"another@example.invalid"}]}`})
	if strings.Contains(invoke(t, 3, "member", "add", email), "not-yours") {
		t.Fatal("another recipient's URL leaked")
	}
	invoke(t, 2, "member", "add", email, "--session", m.Session)
	invoke(t, 2, "member", "add", email, "--session", "invalid-session")
	invoke(t, 0, "member", "remove", m.Member, "--json")
	for _, r := range s.Requests() {
		if (r.Path == path || r.Path == "/v1/user/team/remove-member") && r.Authorization != "Bearer "+m.AdminSession {
			t.Fatal("wrong authorization")
		}
	}
}

func TestUsageDenied(t *testing.T) {
	s := env(t)
	path := "/openapi/v1/billing/apikey/bill/list"
	for _, key := range []string{m.Key, m.Admin} {
		invoke(t, 0, "login", "--api-key", key)
		s.Fail(path, s.Count(path)+1, m.Fault{Status: 403, Body: m.Secret})
		got := invoke(t, 1, "usage")
		if (strings.Contains(got, "novi-team quota") && strings.Contains(got, "novi-team usage")) != (key == m.Key) {
			t.Fatal("wrong billing permissions guidance")
		}
	}
}

func TestBinarySession(t *testing.T) {
	bin := os.Getenv("NVI_TEST_BINARY")
	if bin == "" {
		t.Skip("set NVI_TEST_BINARY")
	}
	s := env(t)
	for _, action := range []string{"add", "remove"} {
		cmd := exec.Command(bin, "member", action, "member@example.invalid", "--session", "-", "--json", "--debug")
		cmd.Stdin = strings.NewReader(m.AdminSession + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "CANARY") {
			t.Fatal("unsafe session command or credential input error", action)
		}
		if action == "add" && !strings.Contains(string(out), "invite_url") {
			t.Fatal("missing invitation")
		}
	}
	if s.Count("/v1/user/team/batch-invite-by-email") != 1 || s.Count("/v1/user/team/remove-member") != 1 {
		t.Fatal("unexpected mutation count")
	}
	t.Log("admin stdin session: one add, private invitation returned, one remove, 0 canary hits")
}

func TestAdditionalClients(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	invoke(t, 0, "login", "--api-key", m.Key)
	for client, name := range map[string]string{"opencode": ".config/opencode/opencode.json", "pi": ".pi/agent/models.json", "dsh": ".dsh/settings.yaml"} {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("[broken"), 0600); err != nil {
			t.Fatal(err)
		}
		invoke(t, 3, "setup", client)
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		invoke(t, 0, "setup", client)
		invoke(t, 0, "setup", client)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal("not configured", client)
		}
		// T73 (item #216): dsh's pi-ai provider profile takes only a credential
		// reference (apiKeyEnv), never the key itself, so its file carries the
		// reference and must not contain the credential.
		if client == "dsh" {
			if !strings.Contains(string(data), "apiKeyEnv: "+setup.DshAPIKeyEnv) || strings.Contains(string(data), m.Key) {
				t.Fatal("not configured", client)
			}
		} else if !strings.Contains(string(data), m.Key) {
			t.Fatal("not configured", client)
		}
		if client == "dsh" {
			data = append(data, []byte("later: keep\n")...)
		} else {
			data = []byte(strings.Replace(string(data), "{", `{"later":"keep",`, 1))
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		invoke(t, 0, "setup", client, "--uninstall")
		restored, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(restored), "keep") || strings.Contains(string(restored), "CANARY") {
			t.Fatal("unsafe restore", client)
		}
	}
	if s.Count(probePath) != 0 {
		t.Fatal("explicit setup triggered a billable probe")
	}
}

// S8: `member ls --session` uses the Console session on the same route as
// `member remove --session`, while a plain `member ls` keeps using the signed-in
// credential.
func TestMemberListSession(t *testing.T) {
	s := env(t)
	got := invoke(t, 0, "member", "ls", "--session", m.AdminSession)
	if !strings.Contains(got, "member@example.invalid") || !strings.Contains(got, "EMAIL\tMEMBER\tROLE") {
		t.Fatalf("unexpected roster: %q", got)
	}
	if s.Count("/v1/user/team/budget-list") != 1 || s.Count("/openapi/v1/user/team/budget-list") != 0 {
		t.Fatal("member ls --session did not use the Console route")
	}
	for _, r := range s.Requests() {
		if r.Path == "/v1/user/team/budget-list" && r.Authorization != "Bearer "+m.AdminSession {
			t.Fatal("wrong authorization")
		}
	}
	// A non-admin session is refused before any roster is read.
	before := s.Count("/v1/user/team/budget-list")
	invoke(t, 1, "member", "ls", "--session", m.Session)
	if s.Count("/v1/user/team/budget-list") != before {
		t.Fatal("listed members for a non-admin session")
	}
	invoke(t, 2, "member", "ls", "--session", "invalid-session")
	invoke(t, 3, "member", "ls", "extra")
	// NVI_SESSION_TOKEN selects the same path when no flag is given.
	t.Setenv("NVI_SESSION_TOKEN", m.AdminSession)
	invoke(t, 0, "member", "ls")
	if s.Count("/v1/user/team/budget-list") != before+1 {
		t.Fatal("session from the environment was ignored")
	}
	t.Setenv("NVI_SESSION_TOKEN", "")
	// Without a session the signed-in credential and route are unchanged.
	invoke(t, 0, "login", "--api-key", m.Admin)
	before = s.Count("/openapi/v1/user/team/budget-list")
	invoke(t, 0, "member", "ls")
	if s.Count("/openapi/v1/user/team/budget-list") != before+1 {
		t.Fatal("plain member ls changed route")
	}
	raw := invoke(t, 0, "member", "ls", "--session", m.AdminSession, "--json")
	var rows []map[string]any
	if json.Unmarshal([]byte(raw), &rows) != nil || len(rows) == 0 || rows[0]["email"] != "member@example.invalid" {
		t.Fatalf("unexpected json: %q", raw)
	}
}

// S8: `whoami` reports the current key ID from the verified identity and omits
// the field when a gateway does not return one.
func TestWhoamiKeyID(t *testing.T) {
	s := env(t)
	invoke(t, 0, "login", "--api-key", m.Key)
	got := invoke(t, 0, "whoami")
	if !strings.Contains(got, "key_id=key-1") {
		t.Fatalf("missing key_id: %q", got)
	}
	got = invoke(t, 0, "whoami", "--json")
	var view map[string]any
	if json.Unmarshal([]byte(got), &view) != nil || view["key_id"] != "key-1" {
		t.Fatalf("missing key_id in json: %q", got)
	}
	missing := s.Count("/openapi/v1/auth/userinfo")
	for n := missing + 1; n <= missing+2; n++ {
		s.Fail("/openapi/v1/auth/userinfo", n, m.Fault{Status: 200, Body: `{"team_id":"team-test","member_id":"member-test","role":"developer","email":"member@example.invalid"}`})
	}
	got = invoke(t, 0, "whoami")
	if strings.Contains(got, "key_id") || !strings.Contains(got, "member@example.invalid") {
		t.Fatalf("key_id printed without an identity field: %q", got)
	}
	got = invoke(t, 0, "whoami", "--json")
	view = nil
	if json.Unmarshal([]byte(got), &view) != nil {
		t.Fatalf("invalid json: %q", got)
	}
	if _, ok := view["key_id"]; ok {
		t.Fatalf("key_id present in json: %q", got)
	}
}
