package setup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
)

type Config struct {
	Home, Client, Gateway, Token, Model string
	SetDefault                          bool
}

type fileSpec struct {
	id       string // Stable first-install journal and backup prefix.
	relative string
	values   map[string]any
	provider string
}

func Clients() []string { return []string{"codex", "claude", "opencode", "pi", "dsh", "magpie"} }

func (c Config) files() []fileSpec {
	openai := c.Gateway + "/openai/v1"
	anthropic := c.Gateway + "/anthropic"
	const name = "Novita Enterprise"
	switch c.Client {
	case "codex":
		return []fileSpec{{id: "codex", relative: ".codex/config.toml", provider: "model_providers.nvi", values: map[string]any{
			"model_provider": "nvi", "model": c.Model,
			"model_providers.nvi.name": name, "model_providers.nvi.base_url": openai,
			"model_providers.nvi.wire_api": "responses", "model_providers.nvi.experimental_bearer_token": c.Token,
		}}}
	case "claude":
		env := map[string]any{"env.ANTHROPIC_BASE_URL": anthropic, "env.ANTHROPIC_AUTH_TOKEN": c.Token}
		for _, key := range []string{"MODEL", "DEFAULT_SONNET_MODEL", "DEFAULT_OPUS_MODEL", "DEFAULT_HAIKU_MODEL", "SMALL_FAST_MODEL"} {
			env["env.ANTHROPIC_"+key] = c.Model
		}
		// Claude Code asks for max_tokens=32000 by default. The gateway's
		// compiled routes carry maxOutput 16384 and reject a larger max_tokens
		// with the old host's 400 `max_tokens: N exceeds maximum 16384`
		// instead of clamping it (faas-llm-api filterProviderGroupsByMaxOutputToken),
		// so the client has to stay under the route limit.
		env["env.CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "16384"
		return []fileSpec{
			{id: "claude", relative: ".claude/settings.json", values: env},
			{id: "claude-onboarding", relative: ".claude.json", values: map[string]any{"hasCompletedOnboarding": true}},
		}
	case "opencode":
		return []fileSpec{{id: "opencode", relative: ".config/opencode/opencode.json", provider: "provider.nvi", values: map[string]any{
			"model": "nvi/" + c.Model, "provider.nvi.name": name, "provider.nvi.npm": "@ai-sdk/openai-compatible",
			"provider.nvi.options.baseURL": openai, "provider.nvi.options.apiKey": c.Token,
			"provider.nvi.models": map[string]any{c.Model: map[string]any{"name": c.Model}},
		}}}
	case "pi":
		return []fileSpec{
			{id: "pi", relative: ".pi/agent/models.json", provider: "providers.nvi", values: map[string]any{
				"providers.nvi.api": "openai-completions", "providers.nvi.apiKey": c.Token, "providers.nvi.baseUrl": openai,
				"providers.nvi.models": []any{map[string]any{"id": c.Model, "name": c.Model}},
			}},
			{id: "pi-settings", relative: ".pi/agent/settings.json", values: map[string]any{"defaultProvider": "nvi", "defaultModel": c.Model}},
		}
	case "dsh":
		return []fileSpec{{id: "dsh", relative: ".dsh/settings.yaml", provider: "llm-pi-ai.providers.nvi", values: map[string]any{
			"llm-pi-ai.providers.nvi.displayName": name, "llm-pi-ai.providers.nvi.api": "openai-responses",
			"llm-pi-ai.providers.nvi.baseURL": openai, "llm-pi-ai.providers.nvi.apiKey": c.Token,
			"llm-pi-ai.providers.nvi.models": []any{map[string]any{"id": c.Model, "name": c.Model}},
		}}}
	}
	return nil
}

func hasDefault(value any) bool { return value != nil && value != "" }

func (c Config) path() string { return filepath.Join(c.Home, c.files()[0].relative) }

// Discovery only inspects metadata. Never start an installed client to detect it.
func Targets(home string, uninstall bool) ([]string, error) {
	var names []string
	for _, name := range Clients() {
		c := Config{Home: home, Client: name}
		found, err := c.detect(uninstall)
		if err != nil {
			return nil, err
		}
		if found {
			names = append(names, name)
		}
	}
	return names, nil
}

func (c Config) detect(uninstall bool) (bool, error) {
	if uninstall {
		ids := []string{c.Client}
		for _, file := range c.files() {
			if file.id != c.Client {
				ids = append(ids, file.id)
			}
		}
		for _, id := range ids {
			_, err := os.Lstat(filepath.Join(c.Home, ".nvi", id+".json"))
			if err == nil {
				return true, nil
			}
			if !os.IsNotExist(err) {
				return false, err
			}
		}
		return false, nil
	}
	dir := filepath.Join(c.Home, ".config", "magpie")
	if c.Client != "magpie" {
		dir = filepath.Dir(c.path())
	}
	if stat, err := os.Stat(dir); err == nil && stat.IsDir() {
		return true, nil
	} else if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if c.executable() != "" {
		return true, nil
	}
	if runtime.GOOS == "darwin" {
		apps := map[string]string{"claude": "Claude.app", "codex": "Codex.app", "opencode": "OpenCode.app", "dsh": "DeepSeek Harness.app", "magpie": "magpie.app"}
		if app := apps[c.Client]; app != "" {
			for _, root := range []string{"/Applications", filepath.Join(c.Home, "Applications")} {
				if stat, err := os.Stat(filepath.Join(root, app)); err == nil && stat.IsDir() {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func (c Config) executable() string {
	if c.Client == "magpie" {
		if override := os.Getenv("NVI_MAGPIE_BIN"); override != "" {
			return override
		}
	}
	if bin, err := exec.LookPath(c.Client); err == nil {
		return bin
	}
	dirs := []string{filepath.Join(c.Home, ".local/bin"), filepath.Join(c.Home, ".npm-global/bin"), filepath.Join(c.Home, ".pi/agent/bin")}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	} else {
		dirs = append(dirs, filepath.Join(c.Home, "AppData/Roaming/npm"), filepath.Join(c.Home, "scoop/shims"))
	}
	if runtime.GOOS == "darwin" && c.Client == "magpie" {
		dirs = append(dirs, "/Applications/magpie.app/Contents/MacOS", filepath.Join(c.Home, "Applications/magpie.app/Contents/MacOS"))
	}
	for _, dir := range dirs {
		if bin, err := exec.LookPath(filepath.Join(dir, c.Client)); err == nil {
			return bin
		}
	}
	return ""
}

func (c Config) Check() error {
	if !slices.Contains(Clients(), c.Client) {
		return errors.New("unsupported client")
	}
	if c.Client == "magpie" {
		if c.executable() == "" {
			return errors.New("Magpie CLI not found; install its command-line tool or set NVI_MAGPIE_BIN")
		}
		return nil
	}
	for _, spec := range c.files() {
		raw, err := os.ReadFile(filepath.Join(c.Home, spec.relative))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err = parse(c.Client, raw); err != nil {
			return err
		}
	}
	return nil
}
