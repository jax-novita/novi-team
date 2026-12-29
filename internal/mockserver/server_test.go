package mockserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	b "github.com/jax-novita/nvi/internal/backend"
	v1 "github.com/jax-novita/nvi/internal/backend/novita_v1"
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
