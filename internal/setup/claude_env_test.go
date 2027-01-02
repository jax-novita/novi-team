package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// T59 (item #197; Q27 e9.7 FAIL · Claude Code 2.1.358): Claude Code asks the
// Messages API for max_tokens=32000 by default. The gateway's compiled routes
// carry maxOutput 16384 and answer the old host's 400 `max_tokens: 32000
// exceeds maximum 16384` instead of clamping (faas-llm-api
// filterProviderGroupsByMaxOutputToken), so setup claude pins the client's
// CLAUDE_CODE_MAX_OUTPUT_TOKENS to the route limit.
func TestClaudeSetupCapsMaxOutputTokens(t *testing.T) {
	c := fixture(t, "claude")
	apply(t, c, false)

	var doc struct {
		Env map[string]string `json:"env"`
	}
	raw := read(t, filepath.Join(c.Home, ".claude", "settings.json"))
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("settings.json: %v", err)
	}
	if got := doc.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"]; got != "16384" {
		t.Fatalf("CLAUDE_CODE_MAX_OUTPUT_TOKENS = %q, want 16384 (the route's maxOutput)", got)
	}
	// The rest of the managed environment is unchanged.
	if got := doc.Env["ANTHROPIC_MODEL"]; got != c.Model {
		t.Fatalf("ANTHROPIC_MODEL = %q, want %q", got, c.Model)
	}
	if got := doc.Env["ANTHROPIC_BASE_URL"]; got != c.Gateway+"/anthropic" {
		t.Fatalf("ANTHROPIC_BASE_URL = %q, want %q", got, c.Gateway+"/anthropic")
	}

	// Uninstall takes the managed key back out with the rest: on a fresh home
	// the whole file goes.
	apply(t, c, true)
	path := filepath.Join(c.Home, ".claude", "settings.json")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return
	}
	var after struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(read(t, path), &after); err != nil {
		t.Fatalf("settings.json after uninstall: %v", err)
	}
	if _, present := after.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"]; present {
		t.Fatalf("CLAUDE_CODE_MAX_OUTPUT_TOKENS survived uninstall: %v", after.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
	}
}
