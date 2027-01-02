package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func TestKeyIssue(t *testing.T) {
	s := env(t)
	invoke(t, 2, "key", "issue")

	invoke(t, 0, "login", "--api-key", m.Key)
	got := invoke(t, 0, "key", "issue")
	if !strings.Contains(got, "key-issued-1") || !strings.Contains(got, "nvi_live_CAN...") || !strings.Contains(got, "secret not shown") {
		t.Fatalf("unexpected output: %q", got)
	}
	if names := s.KeyNames(); len(names) != 1 || names[0] != "novi-team" {
		t.Fatalf("unexpected key name: %q", names)
	}
	requests := s.Requests()
	last := requests[len(requests)-1]
	if last.Path != "/api/v1/keys" || last.Method != "POST" || last.Authorization != "Bearer "+m.Key {
		t.Fatalf("unexpected request: %+v", last)
	}

	// --json never carries the plaintext unless --show-secret is given.
	got = invoke(t, 0, "key", "issue", "--name", "laptop", "--json")
	var view map[string]any
	if json.Unmarshal([]byte(got), &view) != nil || view["name"] != "laptop" || view["id"] != "key-issued-2" || view["api_key_prefix"] != "nvi_live_CAN..." {
		t.Fatalf("unexpected json: %q", got)
	}
	if _, ok := view["api_key"]; ok || strings.Contains(got, m.Issued) {
		t.Fatal("json leaked the plaintext")
	}
	if names := s.KeyNames(); names[len(names)-1] != "laptop" {
		t.Fatal("name flag ignored")
	}

	// An empty name falls back to the default label.
	invoke(t, 0, "key", "issue", "--name", "  ")
	if names := s.KeyNames(); names[len(names)-1] != "novi-team" {
		t.Fatal("blank name accepted")
	}

	// --show-secret prints the plaintext once, in text and in JSON.
	for _, jsonOut := range []bool{false, true} {
		n := s.Count("/api/v1/keys") + 1
		args := []string{"key", "issue", "--show-secret"}
		if jsonOut {
			args = append(args, "--json")
		}
		var stdout, stderr bytes.Buffer
		if code := Execute(context.Background(), args, &stdout, &stderr, "test"); code != 0 {
			t.Fatalf("show-secret failed: %d %s", code, stderr.String())
		}
		want := m.Issued + strconv.Itoa(n)
		if jsonOut {
			var out map[string]any
			if json.Unmarshal(stdout.Bytes(), &out) != nil || out["api_key"] != want {
				t.Fatalf("json show-secret: %q", stdout.String())
			}
		} else if lines := strings.Split(strings.TrimSpace(stdout.String()), "\n"); len(lines) != 2 || lines[1] != want || !strings.Contains(lines[0], "nvi_live_CAN...") {
			t.Fatalf("text show-secret: %q", stdout.String())
		}
	}

	// Bad input is rejected before any request.
	before := s.Count("/api/v1/keys")
	invoke(t, 3, "key", "issue", "--name", "line\nbreak")
	invoke(t, 3, "key", "issue", "--name", strings.Repeat("a", 65))
	invoke(t, 3, "key", "issue", "extra")
	invoke(t, 3, "key", "issue", "--not-an-option")
	if s.Count("/api/v1/keys") != before {
		t.Fatal("issued a key for invalid input")
	}

	// Gateway failures are reported without the credential or a key.
	s.Fail("/api/v1/keys", before+1, m.Fault{Status: 403, Body: `{"code":"FORBIDDEN"}`})
	if got := invoke(t, 1, "key", "issue"); !strings.Contains(got, "HTTP 403") {
		t.Fatalf("unexpected failure text: %q", got)
	}
	// A 200 without api_key_once is not a key.
	s.Fail("/api/v1/keys", before+2, m.Fault{Status: 200, Body: `{"ok":true,"id":"key-issued-x"}`})
	if got := invoke(t, 3, "key", "issue"); !strings.Contains(got, "failed or uncertain") {
		t.Fatalf("unexpected failure text: %q", got)
	}
	// A response that echoes the caller's token in api_key_once is not a key.
	s.Fail("/api/v1/keys", before+3, m.Fault{Status: 200, Body: `{"ok":true,"id":"key-issued-x","api_key_once":"` + m.Key + `"}`})
	if got := invoke(t, 3, "key", "issue"); !strings.Contains(got, "failed or uncertain") || strings.Contains(got, "CANARYMEMBER") {
		t.Fatalf("unexpected failure text: %q", got)
	}
}

// The browser login leaves an oauth_ token in credentials; key issue must use
// it as the Bearer for POST /api/v1/keys.
func TestKeyIssueWithBrowserToken(t *testing.T) {
	s := env(t)
	t.Setenv("NVI_TEAM_ID", "")
	t.Setenv("NVI_BROWSER_CLIENT_ID", "test-browser")
	var out bytes.Buffer
	browser := &mockBrowser{t: t, gateway: s.URL}
	if code := Execute(context.Background(), []string{"login", "--no-browser", "--debug", "--timeout", "5s"}, &out, browser, "test"); code != 0 {
		t.Fatalf("browser login failed: %d", code)
	}
	got := invoke(t, 0, "key", "issue")
	if !strings.Contains(got, "key-issued-") || !strings.Contains(got, "nvi_live_CAN...") {
		t.Fatalf("unexpected output: %q", got)
	}
	var auth string
	for _, r := range s.Requests() {
		if r.Path == "/api/v1/keys" {
			auth = r.Authorization
		}
	}
	if auth != "Bearer "+m.Access {
		t.Fatalf("key issue did not use the login token: %q", auth)
	}
}

// key ls lists the caller's keys with masked prefixes only, and key revoke
// deletes one by ID through DELETE /api/v1/keys/{id}.
func TestKeyListAndRevoke(t *testing.T) {
	s := env(t)
	invoke(t, 2, "key", "ls")
	invoke(t, 2, "key", "revoke", "key-issued-1")

	invoke(t, 0, "login", "--api-key", m.Key)
	if got := invoke(t, 0, "key", "ls"); !strings.Contains(got, "no active keys") {
		t.Fatalf("unexpected empty list: %q", got)
	}

	first := invoke(t, 0, "key", "issue")
	second := invoke(t, 0, "key", "issue")
	if !strings.Contains(first, "key-issued-") || !strings.Contains(second, "key-issued-") {
		t.Fatal("issue failed")
	}
	requests := s.Requests()
	var listed string
	for _, r := range requests {
		if r.Path == "/api/v1/keys" && r.Method == "GET" {
			listed = r.Authorization
		}
	}
	if listed != "Bearer "+m.Key {
		t.Fatalf("key ls did not use the login token: %q", listed)
	}

	got := invoke(t, 0, "key", "ls")
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 3 || lines[0] != "ID\tPREFIX\tSTATUS" {
		t.Fatalf("unexpected table: %q", got)
	}
	// The most recently issued key is the mock's current key; older ones are active.
	if !strings.HasPrefix(lines[1], "key-issued-") || !strings.Contains(lines[1], "\tnvi_live_CAN...\tactive") {
		t.Fatalf("unexpected first row: %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "key-issued-") || !strings.Contains(lines[2], "\tnvi_live_CAN...\tcurrent") {
		t.Fatalf("unexpected second row: %q", lines[2])
	}
	lastID := strings.SplitN(lines[2], "\t", 2)[0]
	firstID := strings.SplitN(lines[1], "\t", 2)[0]

	got = invoke(t, 0, "key", "ls", "--json")
	var rows []map[string]any
	if json.Unmarshal([]byte(got), &rows) != nil || len(rows) != 2 || rows[0]["id"] != firstID || rows[0]["api_key_prefix"] != "nvi_live_CAN..." || rows[0]["status"] != "active" || rows[1]["status"] != "current" {
		t.Fatalf("unexpected json: %q", got)
	}
	if strings.Contains(got, m.Issued) {
		t.Fatal("json leaked a plaintext key")
	}

	// Revoke the older key; the request is DELETE /api/v1/keys/{id}.
	got = invoke(t, 0, "key", "revoke", firstID)
	if !strings.Contains(got, "revoked "+firstID) {
		t.Fatalf("unexpected revoke output: %q", got)
	}
	requests = s.Requests()
	last := requests[len(requests)-1]
	if last.Method != "DELETE" || last.Path != "/api/v1/keys/"+firstID || last.Authorization != "Bearer "+m.Key {
		t.Fatalf("unexpected revoke request: %+v", last)
	}
	got = invoke(t, 0, "key", "ls")
	if strings.Contains(got, firstID) || !strings.Contains(got, lastID) {
		t.Fatalf("revoked key still listed: %q", got)
	}

	// Revoking a key that is gone is reported, not ignored.
	if got = invoke(t, 1, "key", "revoke", firstID); !strings.Contains(got, "key not found") {
		t.Fatalf("unexpected missing-key output: %q", got)
	}

	// Bad IDs are rejected before any key request.
	before := s.Count("/api/v1/keys")
	invoke(t, 3, "key", "revoke", "key with spaces")
	invoke(t, 3, "key", "revoke", "key/../../x")
	invoke(t, 3, "key", "revoke", m.Issued)
	invoke(t, 3, "key", "revoke", "key-issued-1", "extra")
	invoke(t, 3, "key", "ls", "extra")
	if s.Count("/api/v1/keys") != before {
		t.Fatal("sent a key request for invalid input")
	}

	// Gateway errors map to the usual codes; an unconfirmed 200 is not success.
	s.Fail("/api/v1/keys/"+lastID, 1, m.Fault{Status: 403, Body: `{"ok":false,"code":"FORBIDDEN_NOT_YOUR_KEY"}`})
	if got = invoke(t, 1, "key", "revoke", lastID); !strings.Contains(got, "not your key") {
		t.Fatalf("unexpected forbidden output: %q", got)
	}
	s.Fail("/api/v1/keys/"+lastID, 2, m.Fault{Status: 200, Body: `{"ok":true,"id":"` + lastID + `"}`})
	if got = invoke(t, 3, "key", "revoke", lastID); !strings.Contains(got, "not confirmed") {
		t.Fatalf("unexpected unconfirmed output: %q", got)
	}
	if got = invoke(t, 0, "key", "revoke", lastID); !strings.Contains(got, "revoked "+lastID) {
		t.Fatalf("unexpected revoke output: %q", got)
	}
	if got = invoke(t, 0, "key", "ls"); !strings.Contains(got, "no active keys") {
		t.Fatalf("unexpected list after revoking all keys: %q", got)
	}
}

// key revoke rejects a plaintext API key as the ID without echoing it.
func TestKeyRevokeRejectsPlaintextKey(t *testing.T) {
	env(t)
	invoke(t, 0, "login", "--api-key", m.Key)
	got := invoke(t, 3, "key", "revoke", m.Issued)
	if !strings.Contains(got, "expected key string ID") {
		t.Fatalf("unexpected output: %q", got)
	}
}
