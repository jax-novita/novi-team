package auth

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func TestBrowserOAuth(t *testing.T) {
	store, mock := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var lastPath string
	browser := BrowserOAuthStrategy{Open: func(target string) error {
		u, err := url.Parse(target)
		if err != nil || !strings.HasPrefix(target, mock.URL+"/oauth/authorize?") || strings.Contains(target, "CANARY") {
			t.Fatal("unsafe authorization URL")
		}
		q := u.Query()
		if q.Get("client_id") != browserClientID || q.Get("redirect_uri") != mock.URL+"/oauth/sandbox/token" || q.Has("client_secret") || q.Has("code_challenge") {
			t.Fatal("incorrect browser flow")
		}
		cb, err := url.Parse(q.Get("state"))
		if err != nil || cb.Hostname() != "127.0.0.1" || cb.Port() == "" || cb.Port() == "0" || cb.RawQuery != "us-phx-01" || !strings.HasPrefix(cb.Path, "/cb/") || len(cb.Path) != 47 || lastPath == cb.Path {
			t.Fatal("invalid or reused callback")
		}
		lastPath = cb.Path
		get := func(link string, status int) {
			t.Helper()
			resp, err := http.Get(link)
			if err != nil {
				t.Fatal("loopback navigation failed")
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != status || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" || strings.Contains(string(body), "CANARY") || strings.Contains(string(body), "accessToken") {
				t.Fatalf("unexpected or unsafe response: HTTP %d", resp.StatusCode)
			}
			if status == 200 && !strings.Contains(string(body), "已登录 Novita") {
				t.Fatal("missing confirmation")
			}
		}
		base := "http://" + cb.Host
		get(base+"/favicon.ico", 204)
		get(base+"/cb/wrong?accessToken="+m.Access, 400)
		get(base+"/?accessToken="+m.Access, 400)
		get(target, 200)
		get(base+cb.Path+"?accessToken="+m.Access, 409)
		return nil
	}}
	if _, err := store.Login(ctx, browser, "wrong"); !errors.Is(err, b.ErrIdentity) || !strings.Contains(err.Error(), "novi-team login --team wrong") {
		t.Fatal("wrong team accepted or unclear hint")
	}
	if _, err := os.Stat(store.path()); !os.IsNotExist(err) {
		t.Fatal("incorrect team persisted")
	}
	// The callback's defaultTeamId is not a substitute for verified userinfo.
	mock.Fail("/openapi/v1/auth/userinfo", 2, m.Fault{Status: 200, Body: `{"teamId":"other","memberId":"m","role":"developer"}`})
	if _, err := store.Login(ctx, browser, m.Team); !errors.Is(err, b.ErrIdentity) {
		t.Fatal("trusted callback team")
	}
	if _, err := store.Login(ctx, browser, m.Team); err != nil {
		t.Fatal(err)
	}
	c, err := store.Current(ctx)
	if err != nil || c.Method != BrowserMethod || c.Access != m.Access || c.Refresh != "" || c.Identity.Member != m.Member || c.Identity.Team != m.Team {
		t.Fatal("incorrect saved credential")
	}
	info, err := os.Stat(store.path())
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("unsafe credential permissions")
	}
	if _, err := store.Refresh(ctx, c); !errors.Is(err, ErrBrowserLogin) {
		t.Fatal("missing browser renewal guidance")
	}
	if mock.Count("/oauth/token") != 0 || mock.Count("/oauth/sandbox/token") != 3 || mock.Count("/v2/user/key") != 0 {
		t.Fatal("wrong token endpoint")
	}
	mock.Revoke(true)
	if _, err := store.Login(ctx, browser, m.Team); !errors.Is(err, ErrBrowserLogin) {
		t.Fatal("invalid token accepted")
	}
	mock.Deny(true)
	browser.Open = func(link string) error {
		resp, err := http.Get(link)
		if err != nil {
			t.Fatal("denial navigation failed")
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatal("denial not handled")
		}
		return nil
	}
	if _, err = store.Login(ctx, browser, m.Team); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatal("consent rejection ignored")
	}
	if got, err := store.Read(); err != nil || got != c {
		t.Fatal("saved credentials changed on failure")
	}
}

func TestBrowserCallbackValidation(t *testing.T) {
	const host = "127.0.0.1:1234"
	const path = "/cb/once"
	for _, query := range []string{"", "accessToken=", "accessToken=oauth_", "accessToken=wrong", "accessToken=oauth_x%0A", "error=&accessToken=oauth_x", "accessToken=oauth_x&accessToken=oauth_y", "accessToken=oauth_x&bad=%ZZ"} {
		result := make(chan string, 1)
		handler := browserCallback(host, path, result)
		req := httptest.NewRequest("GET", "http://"+host+path+"?"+query, nil)
		for _, invalid := range []struct {
			method, host string
			want         int
		}{{"POST", host, 405}, {"GET", "different", 400}, {"GET", host, 400}, {"GET", host, 409}} {
			req.Method, req.Host = invalid.method, invalid.host
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != invalid.want || strings.Contains(w.Body.String(), "oauth_") {
				t.Fatal("callback validation failed")
			}
		}
		if len(result) != 1 || <-result != "" {
			t.Fatal("bad token accepted")
		}
	}
}

func TestBrowserEndpointAndCancellation(t *testing.T) {
	client, err := v1.New(v1.Default)
	if err != nil || client.AuthorizeURL() != "https://novita.ai/oauth/authorize" || client.BrowserRedirectURL() != "https://api-server.novita.ai/oauth/sandbox/token" {
		t.Fatal("wrong default routes")
	}
	store, _ := fixture(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	browser := BrowserOAuthStrategy{Port: listener.Addr().(*net.TCPAddr).Port, Open: func(string) error { return errors.New(m.Access) }}
	if _, err := browser.obtain(context.Background(), store, ""); err == nil || !strings.Contains(err.Error(), "port") {
		t.Fatal("occupied port accepted")
	}
	browser.Port = 0
	if _, err := browser.obtain(context.Background(), store, ""); err == nil || strings.Contains(err.Error(), "CANARY") {
		t.Fatal("unsafe opener error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	browser.Open = func(string) error { cancel(); return nil }
	defer cancel()
	if _, err := browser.obtain(ctx, store, ""); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatal("cancellation ignored")
	}
}
