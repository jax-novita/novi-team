package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	m "github.com/jax-novita/novi-team/internal/mockserver"
)

// T73 (item #216): `novi-team setup codex` (an explicit target, no --model) used
// to skip the protocol filter and take the first catalog entry — the Anthropic
// one — and Codex 0.180, which refuses `wire_api = "chat"` and posts only
// /v1/responses, got the old host's 400 "unsupported request endpoint:
// /v1/responses". With the gateway now reporting each model's `endpoints`, the
// unpinned selection keeps only models the client can speak.
func TestExplicitSetupPicksProtocolCompatibleModel(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	for _, dir := range []string{".codex", ".dsh"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	invoke(t, 0, "login", "--api-key", m.Key)
	const catalog = "/openai/v1/models"
	// Anthropic-protocol entry sorts first; only "oai" can serve /v1/responses.
	const body = `{"data":[{"id":"anth","endpoints":["anthropic","chat/completions"]},{"id":"oai","endpoints":["chat/completions","responses"]}]}`

	s.Fail(catalog, 1, m.Fault{Status: 200, Body: body})
	got := invoke(t, 0, "setup", "codex")
	if !strings.Contains(got, "configured oai") {
		t.Fatalf("setup codex did not pick the responses-capable model: %s", got)
	}
	toml, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(toml), `model = "oai"`) {
		t.Fatalf("config.toml model = %q (%v)", string(toml), err)
	}

	// dsh speaks pi-ai's openai-completions protocol, which both models serve;
	// the unpinned choice is still the first compatible entry.
	s.Fail(catalog, 2, m.Fault{Status: 200, Body: body})
	got = invoke(t, 0, "setup", "dsh")
	if !strings.Contains(got, "configured anth") {
		t.Fatalf("setup dsh did not pick the first chat/completions model: %s", got)
	}
	yaml, err := os.ReadFile(filepath.Join(home, ".dsh", "settings.yaml"))
	if err != nil || !strings.Contains(string(yaml), "api: openai-completions") || !strings.Contains(string(yaml), "id: anth") {
		t.Fatalf("settings.yaml = %q (%v)", string(yaml), err)
	}
	if s.Count(probePath) != 0 {
		t.Fatal("explicit setup triggered a billable probe")
	}
}

// A catalog that names no endpoints (a legacy host) keeps the old behaviour:
// every model is a candidate and the first one wins.
func TestExplicitSetupWithoutEndpointsKeepsFirstModel(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	invoke(t, 0, "login", "--api-key", m.Key)
	s.Fail("/openai/v1/models", 1, m.Fault{Status: 200, Body: `{"data":[{"id":"alpha"},{"id":"beta"}]}`})
	got := invoke(t, 0, "setup", "codex")
	if !strings.Contains(got, "configured alpha") {
		t.Fatalf("legacy catalog changed selection: %s", got)
	}
}

// When no catalog model speaks the protocol a client needs, the explicit
// setup says so instead of writing a configuration that cannot work.
func TestExplicitSetupReportsNoCompatibleModel(t *testing.T) {
	s := env(t)
	home, _ := os.UserHomeDir()
	t.Setenv("PATH", t.TempDir())
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	invoke(t, 0, "login", "--api-key", m.Key)
	s.Fail("/openai/v1/models", 1, m.Fault{Status: 200, Body: `{"data":[{"id":"anth","endpoints":["anthropic","chat/completions"]}]}`})
	got := invoke(t, 3, "setup", "codex")
	if !strings.Contains(got, "protocol") || !strings.Contains(got, "--model") {
		t.Fatalf("missing guidance: %s", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatal("wrote a configuration for an unusable model")
	}
}
