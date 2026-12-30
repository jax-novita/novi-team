package auth

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync/atomic"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
)

const BrowserMethod = "browser_oauth"
const browserClientID = "481bde767e2c4a1f933ab36c"

var ErrBrowserLogin = errors.New("登录凭证已过期，请重新运行 novi-team login 在浏览器点一下 Authorize 续期")

// BrowserOAuthStrategy delegates code exchange to the Console. Only the
// browser visits the Console redirect; the CLI never needs a client secret.
type BrowserOAuthStrategy struct {
	ClientID string
	Port     int
	Open     func(string) error
}

func (o BrowserOAuthStrategy) obtain(ctx context.Context, s Store, _ string) (Credentials, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(o.Port))
	if err != nil {
		return Credentials{}, errors.New("loopback port unavailable; omit --port or choose another port")
	}
	host := listener.Addr().String()
	path := "/cb/" + nonce()
	if o.ClientID == "" {
		o.ClientID = browserClientID
	}
	params := url.Values{
		"client_id":     {o.ClientID},
		"scope":         {"openid profile api sandbox"},
		"response_type": {"code"},
		"redirect_uri":  {s.Backend.BrowserRedirectURL()},
		"state":         {"http://" + host + path + "?us-phx-01"},
	}
	result := make(chan string, 1)
	server := http.Server{
		Handler:           browserCallback(host, path, result),
		ReadHeaderTimeout: 5 * time.Second,
		// Never log request lines or the callback URL, even on HTTP errors.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	if err := o.Open(s.Backend.AuthorizeURL() + "?" + params.Encode()); err != nil {
		return Credentials{}, errors.New("browser unavailable; retry with --no-browser")
	}
	select {
	case <-ctx.Done():
		return Credentials{}, errors.New("authorization cancelled or timed out; retry novi-team login")
	case token := <-result:
		// Let the browser finish reading the static page before closing sockets.
		drain, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_ = server.Shutdown(drain)
		if token == "" {
			return Credentials{}, errors.New("authorization denied or incomplete; retry novi-team login")
		}
		return Credentials{Token: b.Token{Access: token}, Method: BrowserMethod}, nil
	}
}

var browserToken = regexp.MustCompile(`^oauth_[a-zA-Z0-9._~+/-]+=*$`)

func browserCallback(host, path string, result chan<- string) http.Handler {
	// The Console replaces the query entirely, so the path is the CSRF nonce.
	var received atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		switch {
		case r.Method != http.MethodGet:
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		case r.URL.Path == "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Host != host || r.URL.EscapedPath() != path:
			http.Error(w, "invalid callback", http.StatusBadRequest)
			return
		case !received.CompareAndSwap(false, true):
			http.Error(w, "already received", http.StatusConflict)
			return
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		token := query.Get("accessToken")
		if err != nil || query.Has("error") || len(query["accessToken"]) != 1 || !browserToken.MatchString(token) {
			http.Error(w, "Authorization denied or incomplete. Return to your terminal.", http.StatusBadRequest)
			result <- ""
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>Novita</title><p>已登录 Novita，请回到终端继续，确认团队验证结果。</p>`)
		result <- token
	})
}
