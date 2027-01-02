// Package backend defines the gateway contract. Transport, routes and response
// envelopes are private to each implementation.
package backend

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Identity struct {
	Team   string `json:"team_id"`
	Member string `json:"member_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	KeyID  string `json:"key_id,omitempty"`
}

type Token struct {
	Access  string    `json:"access_token"`
	Refresh string    `json:"refresh_token,omitempty"`
	Scope   string    `json:"scope,omitempty"`
	Expires time.Time `json:"expires_at"`
}

type Model struct {
	Endpoints []string `json:"endpoints,omitempty"`
	ID        string   `json:"id"`
	Context   int      `json:"context_size"`
	Input     int64    `json:"input_token_price_per_m"`
	Output    int64    `json:"output_token_price_per_m"`
}

type Budget struct {
	Member    string `json:"member_id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	Type      string `json:"budget_type"`
	Cycle     string `json:"cycle"`
	Limit     int64  `json:"budget_limit"`
	Used      int64  `json:"used"`
	Remaining int64  `json:"remaining"`
}

type Bill struct {
	Member, Key, Model  string
	Input, Output, Cost int64
}

// Key is a long-lived gateway API key as listed by the control plane. It never
// carries the plaintext: Prefix is the masked form (first 12 characters + "...").
// Status is "current" for the key the request was authenticated with and
// "active" for the caller's other keys.
type Key struct {
	ID     string `json:"id"`
	Prefix string `json:"api_key_prefix"`
	Status string `json:"status"`
}

type Result struct {
	Model      string `json:"model"`
	Status     string `json:"status"`
	HTTP       int    `json:"http_status"`
	Category   string `json:"category"`
	Hint       string `json:"hint"`
	RetryAfter int    `json:"retry_after_s,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
	Latency    int64  `json:"latency_ms"`
}

type Failure struct {
	Status     int
	Reason     string
	RetryAfter int
	RequestID  string
}

func (e *Failure) Error() string { return fmt.Sprintf("gateway: HTTP %d (%s)", e.Status, e.Reason) }

func Status(err error) int {
	var f *Failure
	if errors.As(err, &f) {
		return f.Status
	}
	return 0
}

var ErrInvalidGrant = errors.New("refresh grant expired; run novi-team login")
var ErrIdentity = errors.New("unexpected or missing team/member identity; select the company team and run novi-team login")

type AuthProvider interface {
	AuthorizeURL() string
	BrowserRedirectURL() string
	Exchange(ctx context.Context, clientID, secret, code, redirect, verifier string) (Token, error)
	Renew(ctx context.Context, clientID, secret, refresh string) (Token, error)
	CreateKey(ctx context.Context, session, team string) (string, Identity, error)
	Who(ctx context.Context, access string) (Identity, error)
}

type GatewayBackend interface {
	AuthProvider
	Models(context.Context, string) ([]Model, error)
	Probe(ctx context.Context, access, model string) Result
	Budgets(context.Context, string) ([]Budget, error)
	Balance(context.Context, string) (int64, error)
	Bills(ctx context.Context, access string, start, end time.Time) ([]Bill, error)
	SetBudget(context.Context, string, Budget) error
	SetModels(ctx context.Context, access, keyID string, models []string) error
	SessionIdentity(ctx context.Context, session string) (Identity, error)
	SessionBudgets(ctx context.Context, session string) ([]Budget, error)
	Invite(ctx context.Context, access, email string) (string, error)
	Remove(ctx context.Context, access, member string) error
	// IssueKey creates a long-lived nvi_live_ API key for the caller and returns
	// its plaintext (shown once by the gateway) and its key ID.
	IssueKey(ctx context.Context, access, name string) (apiKey, keyID string, err error)
	// ListKeys lists the caller's gateway keys, masked. RevokeKey revokes one
	// key by its string ID; the gateway drops it from the next snapshot.
	ListKeys(ctx context.Context, access string) ([]Key, error)
	RevokeKey(ctx context.Context, access, id string) error
}
