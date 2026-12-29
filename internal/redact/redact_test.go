package redact

import (
	"bytes"
	"strings"
	"testing"
)

func TestSecrets(t *testing.T) {
	for _, line := range []string{"sk_CANARY123", "sk-CANARY123", "oauth_CANARY123", "Bearer CANARY123", "Authorization: Bearer CANARY123", "client_secret=CANARY123", "?code=CANARY123&state=z", "code_verifier=CANARY123", "{\"refresh_token\":\n \"CANARY123\"}", "session_CANARY123"} {
		if strings.Contains(Clean(line), "CANARY") {
			t.Fatal("redaction failed")
		}
	}
	var out bytes.Buffer
	w := LineWriter{Out: &out, Secrets: []string{"CANARY", ""}}
	for _, chunk := range []string{"aCA", "NARY\nline two\nCA", "NARY"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	_ = w.Flush()
	_ = w.Flush()
	if strings.Contains(out.String(), "CANARY") || !strings.Contains(out.String(), "line two") {
		t.Fatal("split write")
	}
}

func FuzzRedact(f *testing.F) {
	f.Add("prefix: ")
	f.Fuzz(func(t *testing.T, s string) {
		if strings.Contains(Clean(s+"NEVER_PRINT_THIS", "NEVER_PRINT_THIS"), "NEVER_PRINT_THIS") {
			t.Fatal("leak")
		}
	})
}
