package novita_v1

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
	m "github.com/jax-novita/novi-team/internal/mockserver"
)

func TestContract(t *testing.T) {
	for _, bad := range []string{"http://invalid.example", "https://u:p@example.com", "http://", "::::"} {
		if _, err := New(bad); err == nil {
			t.Fatal("unsafe origin")
		}
	}
	real, err := New(Default)
	if err != nil || real.api == real.console || real.site == real.api {
		t.Fatal("origins")
	}
	ctx := context.Background()
	s := m.New()
	defer s.Close()
	c, _ := New(s.URL)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key, who, err := c.CreateKey(ctx, m.Session, m.Team)
	check(err)
	if key != m.Key || who.Member != m.Member {
		t.Fatal("session mapping")
	}
	if _, _, err = c.CreateKey(ctx, m.Session, "wrong"); err == nil {
		t.Fatal("wrong team")
	}
	if _, _, err = c.CreateKey(ctx, "invalid", m.Team); err == nil {
		t.Fatal("bad session")
	}
	_, err = c.Who(ctx, key)
	check(err)
	_, err = c.Models(ctx, key)
	check(err)
	rows, err := c.Budgets(ctx, key)
	check(err)
	check(c.SetBudget(ctx, m.Admin, rows[0]))
	_, err = c.Balance(ctx, key)
	check(err)
	_, err = c.Bills(ctx, key, time.Now().Add(-time.Hour), time.Now())
	check(err)
	check(c.SetModels(ctx, m.Admin, "key-1", []string{"alpha"}))
	if c.SetModels(ctx, m.Admin, "../bad", nil) == nil {
		t.Fatal("unsafe path")
	}
	s.Console(true)
	_, err = c.Invite(ctx, m.Admin, "test@example.invalid")
	check(err)
	redirect := "http://127.0.0.1:4567/callback"
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(c.AuthorizeURL() + "?client_id=nvi&redirect_uri=" + url.QueryEscape(redirect))
	check(err)
	resp.Body.Close()
	location, _ := resp.Location()
	token, err := c.Exchange(ctx, "nvi", m.Secret, location.Query().Get("code"), redirect, "")
	check(err)
	_, err = c.Renew(ctx, "nvi", m.Secret, token.Refresh)
	check(err)
	_, err = c.Renew(ctx, "nvi", m.Secret, token.Refresh)
	if !errors.Is(err, b.ErrInvalidGrant) {
		t.Fatal("rotation")
	}
	_, err = c.Exchange(ctx, "nvi", "", "wrong", redirect, "bad")
	if err == nil {
		t.Fatal("bad verifier")
	}
	for _, status := range []int{400, 401, 402, 403, 429, 500, 502, 503, 504, 200} {
		s.Model("test", m.Fault{Status: status, Body: "bad"})
		if result := c.Probe(ctx, key, "test"); result.HTTP != status || result.Status == "pass" {
			t.Fatal(status)
		}
	}
	s.Model("test", m.Fault{Status: 403, Body: "NOT_ENOUGH_MEMBER_BUDGET"})
	if c.Probe(ctx, key, "test").Category != "budget" {
		t.Fatal("budget")
	}
	if c.Probe(ctx, key, "other").Status != "pass" {
		t.Fatal("probe")
	}
	s.Model("slow", m.Fault{Delay: 100 * time.Millisecond})
	timeout, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if c.Probe(timeout, key, "slow").Category != "network" {
		t.Fatal("timeout")
	}
	check(c.Remove(ctx, m.Admin, m.Member))
	if _, e := c.Budgets(ctx, key); e == nil {
		t.Fatal("revoked")
	}
}

func TestBadResponses(t *testing.T) {
	ctx := context.Background()
	s := m.New()
	defer s.Close()
	c, _ := New(s.URL)
	s.Fail("/openapi/v1/auth/userinfo", 1, m.Fault{Status: 200, Body: `{"teamId":"t","memberId":"m","keyId":"k"}`})
	id, err := c.Who(ctx, m.Key)
	if err != nil || id.Team != "t" || id.KeyID != "k" {
		t.Fatal("camel case")
	}
	for _, p := range []string{"/openai/v1/models", "/oauth/token", "/v2/user/key", "/openapi/v1/billing/balance/total"} {
		s.Fail(p, 1, m.Fault{Status: 200, Body: "{}"})
	}
	if _, err = c.Models(ctx, m.Key); err == nil {
		t.Fatal("empty models")
	}
	if _, err = c.Balance(ctx, m.Key); err == nil {
		t.Fatal("missing balance")
	}
	if _, err = c.Renew(ctx, "nvi", "", m.Refresh); err == nil {
		t.Fatal("missing refresh")
	}
	if _, _, err = c.CreateKey(ctx, m.Session, m.Team); err == nil {
		t.Fatal("missing key")
	}
	s.Fail("/openapi/v1/user/team/budget-list", 1, m.Fault{Status: 200, Body: `{"budgets":[{"used":"bad"}]}`})
	if _, err = c.Budgets(ctx, m.Key); err == nil {
		t.Fatal("invalid budget")
	}
}
