package mockserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
)

func TestScenarios(t *testing.T) {
	s := New()
	defer s.Close()
	c, err := v1.New(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, deny := range []bool{true, false} {
		s.Deny(deny)
		client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		uri := "http://127.0.0.1:47891/callback"
		resp, e := client.Get(c.AuthorizeURL() + "?client_id=nvi&state=xyz&redirect_uri=" + url.QueryEscape(uri))
		check(e)
		resp.Body.Close()
		loc, e := resp.Location()
		check(e)
		if deny {
			if loc.Query().Get("error") == "" {
				t.Fatal("consent rejection")
			}
			continue
		}
		token, e := c.Exchange(ctx, "nvi", Secret, loc.Query().Get("code"), uri, "")
		check(e)
		_, e = c.Renew(ctx, "nvi", Secret, token.Refresh)
		check(e)
		_, e = c.Renew(ctx, "nvi", Secret, token.Refresh)
		if !errors.Is(e, b.ErrInvalidGrant) {
			t.Fatal("refresh replay")
		}
	}
	key, _, e := c.CreateKey(ctx, Session, Team)
	check(e)
	_, e = c.Who(ctx, key)
	check(e)
	_, e = c.Models(ctx, key)
	check(e)
	_, e = c.Balance(ctx, key)
	check(e)
	_, e = c.Bills(ctx, key, time.Now().Add(-time.Hour), time.Now())
	check(e)
	for i := 0; i < 100; i++ {
		if c.Probe(ctx, key, "a").Status != "pass" {
			t.Fatal("premature denial")
		}
	}
	if c.Probe(ctx, key, "a").Category != "budget" {
		t.Fatal("budget exhausted")
	}
	rows, e := c.Budgets(ctx, Admin)
	check(e)
	budget := rows[0]
	budget.Limit *= 2
	check(c.SetBudget(ctx, Admin, budget))
	if c.Probe(ctx, key, "a").Status != "pass" {
		t.Fatal("increase failed")
	}
	s.Model("limited", Fault{Status: 429})
	if c.Probe(ctx, key, "limited").RetryAfter != 4 {
		t.Fatal("retry after")
	}
	s.Fail("/openai/v1/models", 2, Fault{Status: 502, Body: "<html>"})
	if _, e = c.Models(ctx, key); b.Status(e) != 502 {
		t.Fatal("sequence fault")
	}
	s.Model("timeout", Fault{Delay: time.Millisecond, Disconnect: true})
	if c.Probe(ctx, key, "timeout").Category != "network" {
		t.Fatal("disconnect")
	}
	check(c.SetModels(ctx, Admin, "key-1", []string{"alpha"}))
	if _, err := c.Invite(ctx, Admin, "x@example.invalid"); err == nil {
		t.Fatal("console disabled")
	}
	s.Console(true)
	_, err = c.Invite(ctx, Admin, "x@example.invalid")
	check(err)
	check(c.Remove(ctx, Admin, Member))
	if _, e = c.Who(ctx, key); b.Status(e) != 401 {
		t.Fatal("revoke")
	}
	s.Revoke(false)
	if s.Count("/oauth/token") != 3 || s.Requests()[0].Method != "GET" {
		t.Fatal("request recording")
	}
}

func TestSandboxRedirect(t *testing.T) {
	s := New()
	defer s.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(target string, want int) string {
		t.Helper()
		resp, err := client.Get(target)
		if err != nil {
			t.Fatal("local mock request failed")
		}
		resp.Body.Close()
		if resp.StatusCode != want || (want == 400 && resp.Header.Get("Location") != "") {
			t.Fatalf("unexpected response: %d", resp.StatusCode)
		}
		return resp.Header.Get("Location")
	}
	authorize := func(state string) string {
		q := url.Values{"client_id": {"mock"}, "redirect_uri": {s.URL + "/oauth/sandbox/token"}, "response_type": {"code"}, "scope": {"openid profile api sandbox"}, "state": {state}}
		return get(s.URL+"/oauth/authorize?"+q.Encode(), 302)
	}
	for _, bad := range []string{"http://external.invalid:80", "http://user@localhost:80", "http://127.0.0.1.evil.invalid:80", "file:///test", "http://127.0.0.1:80/#fragment"} {
		get(authorize(bad+"?us-phx-01"), 400)
	}
	target := authorize("http://127.0.0.1:4321/cb/once?us-phx-01")
	get(target+"&code=invalid", 400)
	callback, err := url.Parse(get(target, 302))
	if err != nil || callback.Path != "/cb/once" || callback.Query().Get("accessToken") != Access || callback.Query().Has("refresh_token") {
		t.Fatal("incorrect sandbox redirect")
	}
	get(target, 400)
	s.Deny(true)
	callback, err = url.Parse(get(authorize("http://localhost:4321/cb/again?us-phx-01"), 302))
	if err != nil || callback.Query().Get("error") != "access_denied" || callback.Query().Has("accessToken") {
		t.Fatal("consent denial lost")
	}
}
