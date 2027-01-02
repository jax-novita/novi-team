package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T73 (item #216): OpenCode 2.7.0 asked the gateway for
// max_completion_tokens 32000 (its default when the model declares no output
// limit) and the anthropic route's maxOutput is 16384, so the old host's 400
// `max_tokens: 32000 exceeds maximum 16384` came back instead of an answer.
// `limit.output` on the model entry is OpenCode's own output cap: it becomes
// the request's max_completion_tokens (verified against opencode 2.7.0:
// limit.output 16384 → max_completion_tokens 16384; unset → 32000).
func TestOpenCodeSetupCapsModelOutputLimit(t *testing.T) {
	c := fixture(t, "opencode")
	apply(t, c, false)

	var doc struct {
		Model    string `json:"model"`
		Provider map[string]struct {
			Options map[string]any `json:"options"`
			Models  map[string]struct {
				Name  string `json:"name"`
				Limit struct {
					Output *int `json:"output"`
				} `json:"limit"`
			} `json:"models"`
		} `json:"provider"`
	}
	raw := read(t, filepath.Join(c.Home, ".config", "opencode", "opencode.json"))
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("opencode.json: %v", err)
	}
	nvi, ok := doc.Provider["nvi"]
	if !ok {
		t.Fatalf("provider.nvi missing: %s", raw)
	}
	model, ok := nvi.Models[c.Model]
	if !ok {
		t.Fatalf("provider.nvi.models[%q] missing: %s", c.Model, raw)
	}
	if model.Limit.Output == nil || *model.Limit.Output != maxOutputTokens {
		t.Fatalf("provider.nvi.models[%q].limit.output = %v, want %d (the route's maxOutput)", c.Model, model.Limit.Output, maxOutputTokens)
	}
	if model.Name != c.Model || doc.Model != "nvi/"+c.Model {
		t.Fatalf("model name/selection changed: name=%q model=%q", model.Name, doc.Model)
	}
	// The credential stays where it was: the SDK's own apiKey option.
	if got, _ := nvi.Options["apiKey"].(string); got != c.Token {
		t.Fatalf("provider.nvi.options.apiKey = %q, want the setup token", got)
	}

	apply(t, c, true)
	if _, err := os.Stat(filepath.Join(c.Home, ".config", "opencode", "opencode.json")); !os.IsNotExist(err) {
		t.Fatalf("opencode.json survived uninstall: %v", err)
	}
}

// T73 (item #216): dsh 0.3.0-rc.1 headless reported "No API key for provider
// nvi" because the pi-ai provider profile has no `apiKey` field — it takes
// `apiKeyEnv`, the NAME of an environment variable resolved per request. The
// file must therefore carry the reference and never the key.
func TestDshSetupUsesAPIKeyEnvNotTheKey(t *testing.T) {
	c := fixture(t, "dsh")
	apply(t, c, false)

	raw := string(read(t, filepath.Join(c.Home, ".dsh", "settings.yaml")))
	if strings.Contains(raw, c.Token) {
		t.Fatalf("settings.yaml carries the API key: %s", raw)
	}
	doc, err := parse("dsh", []byte(raw))
	if err != nil {
		t.Fatalf("settings.yaml: %v", err)
	}
	if _, present := get(doc, "llm-pi-ai.providers.nvi").(map[string]any)["apiKey"]; present {
		t.Fatalf("settings.yaml still writes the unsupported apiKey field: %s", raw)
	}
	if !strings.Contains(raw, "apiKeyEnv: "+DshAPIKeyEnv) {
		t.Fatalf("settings.yaml missing apiKeyEnv: %s", raw)
	}
	if got := get(doc, "llm-pi-ai.providers.nvi.apiKeyEnv"); got != DshAPIKeyEnv {
		t.Fatalf("apiKeyEnv = %v want %q", got, DshAPIKeyEnv)
	}

	apply(t, c, true)
	if _, err := os.Stat(filepath.Join(c.Home, ".dsh", "settings.yaml")); !os.IsNotExist(err) {
		t.Fatalf("settings.yaml survived uninstall: %v", err)
	}
}

// T73 (item #216): dsh's openai-responses route posted /v1/responses, which the
// anthropic-protocol adapter refuses (400 "unsupported request endpoint:
// /v1/responses"). pi-ai's openai-completions protocol posts /chat/completions,
// the endpoint every provider protocol serves; and the model entry's maxTokens
// is what stops dsh from asking for its 128000 default.
func TestDshSetupUsesCompletionsProtocolAndMaxTokens(t *testing.T) {
	c := fixture(t, "dsh")
	apply(t, c, false)

	doc, err := parse("dsh", read(t, filepath.Join(c.Home, ".dsh", "settings.yaml")))
	if err != nil {
		t.Fatalf("settings.yaml: %v", err)
	}
	if got := get(doc, "llm-pi-ai.providers.nvi.api"); got != "openai-completions" {
		t.Fatalf("provider api = %v want openai-completions", got)
	}
	if got := get(doc, "llm-pi-ai.providers.nvi.baseURL"); got != c.Gateway+"/openai/v1" {
		t.Fatalf("provider baseURL = %v want %q", got, c.Gateway+"/openai/v1")
	}
	models, _ := get(doc, "llm-pi-ai.providers.nvi.models").([]any)
	if len(models) != 1 {
		t.Fatalf("provider models = %v want one entry", get(doc, "llm-pi-ai.providers.nvi.models"))
	}
	entry, _ := models[0].(map[string]any)
	if entry["id"] != c.Model {
		t.Fatalf("model id = %v want %q", entry["id"], c.Model)
	}
	if got, ok := entry["maxTokens"].(int); !ok || got != maxOutputTokens {
		t.Fatalf("model maxTokens = %v (%T) want %d", entry["maxTokens"], entry["maxTokens"], maxOutputTokens)
	}
}
