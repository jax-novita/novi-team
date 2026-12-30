package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func fixture(t *testing.T) (Store, *m.Server) {
	t.Helper()
	server := m.New()
	t.Cleanup(server.Close)
	client, err := v1.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return Store{Dir: t.TempDir(), Backend: client, Gateway: server.URL, Secret: m.Secret}, server
}

func authorize(t *testing.T, pkce bool) OAuth2Strategy {
	return OAuth2Strategy{ClientID: "nvi", PKCE: pkce, Open: func(target string) error {
		u, _ := url.Parse(target)
		q := u.Query()
		if q.Get("state") == "" || pkce && (len(q.Get("code_challenge")) != 43 || q.Get("code_challenge_method") != "S256") {
			t.Fatal("bad authorization")
		}
		redirect, _ := url.Parse(q.Get("redirect_uri"))
		if redirect.Hostname() != "127.0.0.1" {
			t.Fatal("not loopback")
		}
		resp, err := http.Get(redirect.String() + "?state=invalid&code=no")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatal("bad state accepted")
		}
		resp, err = http.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return nil
	}}
}

func TestOAuthRotateAndRevoke(t *testing.T) {
	ctx := context.Background()
	store, server := fixture(t)
	c, err := store.Login(ctx, authorize(t, true), m.Team)
	if err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(store.path())
	if err != nil || runtime.GOOS != "windows" && stat.Mode().Perm() != 0600 {
		t.Fatal("unsafe permission")
	}
	c.Expires = time.Now()
	if err = store.save(c); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := store.Current(ctx)
			if e != nil || v.Refresh == c.Refresh {
				t.Errorf("refresh: %v", e)
			}
		}()
	}
	wg.Wait()
	if server.Count("/oauth/token") != 2 {
		t.Fatal("rotation was not serialized")
	}
	next, err := store.Refresh(ctx, c)
	if err != nil || next.Refresh == c.Refresh {
		t.Fatal("stale refresh")
	}
	if _, err = store.Backend.Renew(ctx, "nvi", "", c.Refresh); !errors.Is(err, b.ErrInvalidGrant) {
		t.Fatal("old token survived")
	}
	server.Revoke(true)
	if _, err = store.Refresh(ctx, next); b.Status(err) != 401 {
		t.Fatal("revoked identity accepted")
	}
	if err = store.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Logout(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAuthFailures(t *testing.T) {
	store, server := fixture(t)
	ctx := context.Background()
	if _, err := store.Read(); !errors.Is(err, ErrLogin) {
		t.Fatal(err)
	}
	for _, strategy := range []Strategy{DirectKeyStrategy{""}, DirectKeyStrategy{m.Access}, DirectKeyStrategy{m.Key}, SessionKeyStrategy{""}, SessionKeyStrategy{m.Session}, OAuth2Strategy{}} {
		if _, err := store.Login(ctx, strategy, "wrong"); err == nil {
			t.Fatal("bad login")
		}
	}
	if server.Count("/v2/user/key") != 0 {
		t.Fatal("provisioned in wrong team")
	}
	initial, err := store.Login(ctx, SessionKeyStrategy{m.Session}, m.Team)
	if err != nil {
		t.Fatal(err)
	}
	server.Deny(true)
	if _, err = store.Login(ctx, authorize(t, true), m.Team); err == nil {
		t.Fatal("denied")
	}
	if got, e := store.Current(ctx); e != nil || got.Access != initial.Access {
		t.Fatal("replaced good credentials")
	}
	server.Deny(false)
	c, err := store.Login(ctx, authorize(t, false), m.Team)
	if err != nil {
		t.Fatal(err)
	}
	c.Refresh = "invalid"
	_ = store.save(c)
	if _, err = store.Refresh(ctx, c); !errors.Is(err, b.ErrInvalidGrant) {
		t.Fatal(err)
	}
	store.Gateway = "different"
	if _, err = store.Read(); err == nil {
		t.Fatal("gateway leak")
	}
	if err = os.WriteFile(store.path(), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Read(); err == nil {
		t.Fatal("corrupt")
	}
	timed, cancel := context.WithTimeout(ctx, 15*time.Millisecond)
	defer cancel()
	o := authorize(t, true)
	o.Open = func(string) error { return nil }
	if _, err = o.obtain(timed, store, ""); err == nil {
		t.Fatal("timeout")
	}
	o.Open = func(string) error { return errors.New("failed") }
	if _, err = o.obtain(ctx, store, ""); err == nil {
		t.Fatal("failed opener")
	}
}

type racing struct {
	b.AuthProvider
	write func()
}

func (r racing) Renew(context.Context, string, string, string) (b.Token, error) {
	r.write()
	return b.Token{}, b.ErrInvalidGrant
}

func TestInvalidGrantReread(t *testing.T) {
	store, _ := fixture(t)
	ctx := context.Background()
	c, err := store.Login(ctx, authorize(t, true), m.Team)
	if err != nil {
		t.Fatal(err)
	}
	store.Backend = racing{store.Backend, func() {
		newer := c
		newer.Refresh = "rotated"
		if err := store.save(newer); err != nil {
			t.Fatal(err)
		}
	}}
	if got, e := store.Refresh(ctx, c); e != nil || got.Refresh != "rotated" {
		t.Fatal("missed replacement")
	}
}
