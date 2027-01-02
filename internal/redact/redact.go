package redact

import (
	"bytes"
	"io"
	"regexp"
	"strings"
)

// Remove the whole loopback callback, including the nonce and identity fields.
var callback = regexp.MustCompile(`(?i)https?://(?:127\.0\.0\.1|localhost)(?::[0-9]+)?/[^\s"'<>]*[?&]accessToken=[^\s"'<>]*`)
var token = regexp.MustCompile(`(?i)\b(?:sk[-_]|oauth_|session_)[a-z0-9._~+/-]+=*`)
var header = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?(?:bearer\s+)?)[^\s,"'}]+`)
var field = regexp.MustCompile(`(?i)((?:bearer\s+|(?:api[_-]?key|client_secret|refresh_token|access_?token|code_verifier|\bcode|anthropic_auth_token)\b["']?\s*[:=]\s*["']?))[^&\s,"'}]+`)

// Aegis long-lived keys ("nvi_live_" + 48 hex). Only a full key is masked; a
// short displayed prefix such as "nvi_live_ab1..." stays readable.
var liveKey = regexp.MustCompile(`(?i)\bnvi_live_[a-z0-9_-]{20,}=*`)

func Clean(s string, secrets ...string) string {
	s = callback.ReplaceAllString(s, "[REDACTED]")
	for _, secret := range secrets {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
	}
	s = header.ReplaceAllString(s, "${1}[REDACTED]")
	return liveKey.ReplaceAllString(token.ReplaceAllString(field.ReplaceAllString(s, "${1}[REDACTED]"), "[REDACTED]"), "[REDACTED]")
}

// LineWriter handles split writes from child processes without leaking partial credentials.
type LineWriter struct {
	Out     io.Writer
	Secrets []string
	pending bytes.Buffer
}

func (w *LineWriter) Write(p []byte) (int, error) {
	size := len(p)
	for len(p) > 0 {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			w.pending.Write(p)
			break
		}
		w.pending.Write(p[:end+1])
		p = p[end+1:]
		if err := w.Flush(); err != nil {
			return 0, err
		}
	}
	return size, nil
}

func (w *LineWriter) Flush() error {
	if w.pending.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(w.Out, Clean(w.pending.String(), w.Secrets...))
	w.pending.Reset()
	return err
}
