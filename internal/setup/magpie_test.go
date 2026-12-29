package setup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(tests *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "provider" && os.Getenv("NVI_STUB_PROVIDER") != "" {
		os.Exit(fakeProvider(os.Args[2:]))
	}
	os.Exit(tests.Run())
}

func fakeProvider(args []string) int {
	path := os.Getenv("NVI_STUB_PROVIDER")
	argsText := strings.Join(args, " ")
	if strings.Contains(argsText, "CANARY") || os.Getenv("NVI_SESSION_TOKEN") != "" {
		return 12
	}
	data, _ := os.ReadFile(path)
	state := string(data)
	if state == "broken" {
		fmt.Fprint(os.Stderr, "invalid config CANARY")
		return 13
	}
	if args[0] == "add" || args[0] == "key" {
		raw, _ := io.ReadAll(os.Stdin)
		if !strings.Contains(string(raw), "CANARY") {
			return 14
		}
		fmt.Fprint(os.Stderr, string(raw))
	}
	switch args[0] {
	case "add":
		if !strings.Contains(argsText, "id=nvi") || !strings.Contains(argsText, "/openai/v1") || !strings.Contains(argsText, "/anthropic") {
			return 15
		}
		if strings.Contains(state, "[nvi]") {
			fmt.Fprint(os.Stderr, `there is a provider "nvi" already`)
			return 1
		}
		state += "[nvi]"
	case "key":
		if argsText != "key nvi -" || !strings.Contains(state, "[nvi]") {
			return 16
		}
	case "set":
		if !strings.HasPrefix(argsText, "set nvi url=") || !strings.Contains(state, "[nvi]") {
			return 17
		}
	case "rm":
		if argsText != "rm nvi" {
			return 18
		}
		state = strings.Replace(state, "[nvi]", "", 1)
	default:
		return 19
	}
	if err := os.WriteFile(path, []byte(state), 0600); err != nil {
		return 20
	}
	return 0
}
func TestMagpie(t *testing.T) {
	ctx := context.Background()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("NVI_MAGPIE_BIN", os.Args[0])
	t.Setenv("NVI_SESSION_TOKEN", "CANARY")
	for _, scenario := range []string{"new", "existing", "broken", "journal"} {
		t.Run(scenario, func(t *testing.T) {
			c := fixture(t, "magpie")
			path := filepath.Join(c.Home, "fake-provider")
			t.Setenv("NVI_STUB_PROVIDER", path)
			initial := map[string]string{"new": "[other]", "existing": "[other][nvi]", "broken": "broken", "journal": "[other]"}[scenario]
			write(t, path, []byte(initial))
			if err := c.Check(); err != nil {
				t.Fatal(err)
			}
			if scenario == "broken" {
				if err := c.Apply(ctx, false); err == nil || strings.Contains(err.Error(), "CANARY") || string(read(t, path)) != initial {
					t.Fatal("provider failure not isolated")
				}
				return
			}
			apply(t, c, false)
			apply(t, c, false)
			if string(read(t, path)) != "[other][nvi]" {
				t.Fatal("changed unrelated Magpie providers")
			}
			journal := filepath.Join(c.Home, ".nvi", "magpie.json")
			if scenario == "journal" {
				write(t, journal, []byte("bad"))
				if c.Apply(ctx, true) == nil {
					t.Fatal("accepted corrupt journal")
				}
				return
			}
			write(t, path, []byte("[other][nvi][new-user-provider]"))
			apply(t, c, true)
			apply(t, c, true)
			if string(read(t, path)) != "[other][new-user-provider]" {
				t.Fatal("lost other providers")
			}
		})
	}
}
