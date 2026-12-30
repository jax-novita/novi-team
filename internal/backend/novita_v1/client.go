package novita_v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
)

const Default = "https://api.novita.ai"

type Client struct {
	api, console, site string
	http               *http.Client
}

var _ b.GatewayBackend = (*Client)(nil)

// A custom endpoint owns every route, including browser and token endpoints.
// Never fall back to production when testing against a local gateway.
func New(base string) (*Client, error) {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"))) {
		return nil, errors.New("gateway must be HTTPS or local loopback HTTP")
	}
	c := &Client{api: base, console: base, site: base, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if base == Default {
		c.console = "https://api-server.novita.ai"
		c.site = "https://novita.ai"
	}
	return c, nil
}

var safeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func (c *Client) request(ctx context.Context, method, endpoint, access string, payload, output any) (string, error) {
	var body []byte
	contentType := "application/json"
	if form, ok := payload.(url.Values); ok {
		body = []byte(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return "", err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("invalid request URL")
	}
	req.Header.Set("Content-Type", contentType)
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var dns *net.DNSError
		var n net.Error
		switch {
		case errors.As(err, &dns):
			return "", errors.New("network: DNS failure")
		case errors.As(err, &n) && n.Timeout():
			return "", errors.New("network: request timed out")
		case strings.Contains(err.Error(), "tls:"):
			return "", errors.New("network: TLS validation failed")
		}
		return "", errors.New("network: connection failed")
	}
	defer resp.Body.Close()
	id := resp.Header.Get("X-Request-Id")
	if !safeID.MatchString(id) {
		id = ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return id, errors.New("network: incomplete response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var oauth struct{ Error string }
		if endpoint == c.console+"/oauth/token" && json.Unmarshal(raw, &oauth) == nil && oauth.Error == "invalid_grant" {
			return id, b.ErrInvalidGrant
		}
		retry, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		reason := "request rejected"
		// Only report known categories. Upstream messages can echo secrets.
		source := strings.ToLower(strings.ReplaceAll(string(raw), "_", " "))
		for _, known := range []string{"member budget", "key budget", "balance", "access denied", "already invited", "already a member"} {
			if strings.Contains(source, known) {
				reason = known
				break
			}
		}
		return id, &b.Failure{Status: resp.StatusCode, Reason: reason, RetryAfter: retry, RequestID: id}
	}
	if output != nil && json.Unmarshal(raw, output) != nil {
		return id, errors.New("malformed gateway response")
	}
	return id, nil
}

func (c *Client) get(ctx context.Context, path, access string, out any) error {
	_, err := c.request(ctx, "GET", c.api+path, access, nil, out)
	return err
}

func (c *Client) AuthorizeURL() string { return c.site + "/oauth/authorize" }

func (c *Client) BrowserRedirectURL() string { return c.console + "/oauth/sandbox/token" }

func (c *Client) token(ctx context.Context, clientID, secret string, form url.Values) (b.Token, error) {
	form.Set("client_id", clientID)
	if secret != "" {
		form.Set("client_secret", secret)
	}
	var reply struct {
		b.Token
		Seconds int64 `json:"expires_in"`
	}
	_, err := c.request(ctx, "POST", c.console+"/oauth/token", "", form, &reply)
	if err != nil {
		return b.Token{}, err
	}
	if reply.Access == "" || reply.Refresh == "" || reply.Seconds <= 0 {
		return b.Token{}, errors.New("incomplete OAuth token response")
	}
	reply.Expires = time.Now().Add(time.Duration(reply.Seconds) * time.Second)
	return reply.Token, nil
}

func (c *Client) Exchange(ctx context.Context, id, secret, code, redirect, verifier string) (b.Token, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}}
	if verifier != "" {
		form.Set("code_verifier", verifier)
	}
	return c.token(ctx, id, secret, form)
}

func (c *Client) Renew(ctx context.Context, id, secret, refresh string) (b.Token, error) {
	return c.token(ctx, id, secret, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

func (c *Client) SessionIdentity(ctx context.Context, session string) (b.Identity, error) {
	var current b.Identity
	_, err := c.request(ctx, "GET", c.console+"/v1/user/team/info", session, nil, &current)
	return current, err
}

func (c *Client) CreateKey(ctx context.Context, session, team string) (string, b.Identity, error) {
	current, err := c.SessionIdentity(ctx, session)
	if err != nil {
		return "", current, err
	}
	if current.Team == "" || current.Member == "" || (team != "" && team != current.Team) {
		return "", current, b.ErrIdentity
	}
	var created struct {
		Key string `json:"apiKey"`
		ID  string
	}
	_, err = c.request(ctx, "POST", c.console+"/v2/user/key", session, map[string]string{"name": "novi-team", "expireTime": ""}, &created)
	if err != nil || created.Key == "" {
		return "", current, errors.New("key provisioning failed or uncertain; check Key Management before retrying")
	}
	current.KeyID = created.ID
	return created.Key, current, nil
}

func (c *Client) Who(ctx context.Context, access string) (b.Identity, error) {
	var raw struct {
		b.Identity
		TeamID   string
		MemberID string
		KeyID    string
	}
	err := c.get(ctx, "/openapi/v1/auth/userinfo", access, &raw)
	if raw.Team == "" {
		raw.Team = raw.TeamID
	}
	if raw.Member == "" {
		raw.Member = raw.MemberID
	}
	if raw.Identity.KeyID == "" {
		raw.Identity.KeyID = raw.KeyID
	}
	return raw.Identity, err
}

func (c *Client) Models(ctx context.Context, access string) ([]b.Model, error) {
	var reply struct{ Data []b.Model }
	err := c.get(ctx, "/openai/v1/models", access, &reply)
	if err == nil && len(reply.Data) == 0 {
		err = errors.New("empty model catalog")
	}
	return reply.Data, err
}

func (c *Client) Probe(ctx context.Context, access, model string) b.Result {
	start := time.Now()
	payload := map[string]any{"model": model, "max_tokens": 1, "messages": []map[string]string{{"role": "user", "content": "Hi"}}}
	var reply struct{ Choices []json.RawMessage }
	id, err := c.request(ctx, "POST", c.api+"/openai/v1/chat/completions", access, payload, &reply)
	r := b.Result{Model: model, Status: "fail", HTTP: b.Status(err), RequestID: id, Latency: time.Since(start).Milliseconds()}
	var fail *b.Failure
	if errors.As(err, &fail) {
		r.RetryAfter = fail.RetryAfter
	}
	switch r.HTTP {
	case 0:
		if err != nil && strings.HasPrefix(err.Error(), "network:") {
			r.Category = "network"
			r.Hint = err.Error()
			break
		}
		r.HTTP = 200
		if err != nil || len(reply.Choices) == 0 {
			r.Category = "bad_response"
			r.Hint = "invalid chat response"
			break
		}
		r.Status = "pass"
		r.Category = "ok"
	case 400:
		r.Status = "skip"
		r.Category = "probe_incompatible"
		r.Hint = "check model and max_tokens=1 support"
	case 401:
		r.Category = "auth"
		r.Hint = "run novi-team login"
	case 402, 403:
		r.Category = "forbidden"
		r.Hint = "check membership, role and model policy"
		if r.HTTP == 402 || strings.Contains(fail.Reason, "budget") || fail.Reason == "balance" {
			r.Category = "budget"
			r.Hint = "ask an administrator to check the team balance and member budget"
			if fail.Reason != "request rejected" {
				r.Hint = "ask an administrator to check " + fail.Reason
			}
		}
	case 429:
		r.Category = "rate_limit"
		r.Hint = "wait before retrying"
	case 502, 503, 504:
		r.Category = "upstream_unavailable"
		r.Hint = "retry later"
	default:
		r.Category = "gateway"
		r.Hint = fmt.Sprintf("check HTTP %d", r.HTTP)
	}
	return r
}
