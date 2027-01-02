package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// maskKey mirrors the gateway's api_key_prefix: the first 12 characters.
func maskKey(key string) string {
	if len(key) > 12 {
		return key[:12] + "..."
	}
	return ""
}

func printableName(name string) bool {
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// printSecret writes an explicitly requested plaintext credential without the
// redactor. Only `key issue --show-secret` calls it: the gateway returns a key
// once and cannot show it again, so the opt-in output must be verbatim.
func (a *app) printSecret(format string, args ...any) {
	fmt.Fprintf(a.out, format, args...)
}

func (a *app) keyCmd() *cobra.Command {
	parent := &cobra.Command{Use: "key", Short: "Manage long-lived gateway API keys"}
	var name string
	var show bool
	issue := &cobra.Command{Use: "issue", Short: "Issue a long-lived nvi_live_ API key for the signed-in member", Args: cobra.NoArgs}
	issue.RunE = func(cmd *cobra.Command, _ []string) error {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "novi-team"
		}
		if len(name) > 64 || !printableName(name) {
			return errors.New("invalid key name; use 1-64 printable characters")
		}
		key, id, err := a.api.IssueKey(cmd.Context(), a.cred.Access, name)
		if err != nil {
			return err
		}
		prefix := maskKey(key)
		data := map[string]any{"id": id, "api_key_prefix": prefix, "name": name}
		if show {
			data["api_key"] = key
		}
		if a.json {
			raw, err := json.MarshalIndent(data, "", "  ")
			if err != nil {
				return err
			}
			if show {
				a.printSecret("%s\n", raw)
				return nil
			}
			a.print("%s\n", raw)
			return nil
		}
		if show {
			// The plaintext goes last, on its own line, so it can be piped out.
			a.printSecret("issued %s  prefix=%s  name=%s\n", id, prefix, name)
			a.printSecret("%s\n", key)
			return nil
		}
		a.print("issued %s  prefix=%s  name=%s\n", id, prefix, name)
		a.print("secret not shown: the gateway returns it once. Re-run with --show-secret to print a new key's secret.\n")
		return nil
	}
	issue.Flags().StringVar(&name, "name", "", "label for the key (default novi-team)")
	issue.Flags().BoolVar(&show, "show-secret", false, "print the plaintext key once (never stored)")
	parent.AddCommand(issue)
	return parent
}
