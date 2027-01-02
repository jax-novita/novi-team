package novita_v1

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
)

// Protobuf int64 fields can arrive as JSON numbers or decimal strings.
type integer int64

func (v *integer) UnmarshalJSON(raw []byte) error {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return err
	}
	i, err := n.Int64()
	*v = integer(i)
	return err
}

func (c *Client) Budgets(ctx context.Context, access string) ([]b.Budget, error) {
	return c.budgets(ctx, c.api+"/openapi/v1/user/team/budget-list", access)
}

func (c *Client) SessionBudgets(ctx context.Context, session string) ([]b.Budget, error) {
	return c.budgets(ctx, c.console+"/v1/user/team/budget-list", session)
}

func (c *Client) budgets(ctx context.Context, endpoint, access string) ([]b.Budget, error) {
	var reply struct {
		Budgets []struct {
			Member                     string `json:"member_id"`
			Email, Role, Status, Cycle string
			Type                       string  `json:"budget_type"`
			Limit                      integer `json:"budget_limit"`
			Used, Remaining            integer
		}
	}
	if _, err := c.request(ctx, "GET", endpoint, access, nil, &reply); err != nil {
		return nil, err
	}
	rows := make([]b.Budget, 0, len(reply.Budgets))
	for _, v := range reply.Budgets {
		rows = append(rows, b.Budget{Member: v.Member, Email: v.Email, Role: v.Role, Status: v.Status, Cycle: v.Cycle, Type: v.Type, Limit: int64(v.Limit), Used: int64(v.Used), Remaining: int64(v.Remaining)})
	}
	return rows, nil
}

func (c *Client) Balance(ctx context.Context, access string) (int64, error) {
	var reply struct {
		Total        *integer `json:"total_balance"`
		TotalBalance *integer
	}
	if err := c.get(ctx, "/openapi/v1/billing/balance/total", access, &reply); err != nil {
		return 0, err
	}
	if reply.Total == nil {
		reply.Total = reply.TotalBalance
	}
	if reply.Total == nil {
		return 0, errors.New("missing team balance")
	}
	return int64(*reply.Total), nil
}

func (c *Client) Bills(ctx context.Context, access string, start, end time.Time) ([]b.Bill, error) {
	q := url.Values{"category": {"llm"}, "cycleType": {"Day"}, "startTime": {strconv.FormatInt(start.Unix(), 10)}, "endTime": {strconv.FormatInt(end.Unix(), 10)}}
	var reply struct {
		Bills []struct {
			MemberID, OwnerID, ProductName string
			BillNum0, BillNum1, PayAmount  integer
		}
	}
	if err := c.get(ctx, "/openapi/v1/billing/apikey/bill/list?"+q.Encode(), access, &reply); err != nil {
		return nil, err
	}
	rows := make([]b.Bill, 0, len(reply.Bills))
	for _, v := range reply.Bills {
		rows = append(rows, b.Bill{Member: v.MemberID, Key: v.OwnerID, Model: v.ProductName, Input: int64(v.BillNum0), Output: int64(v.BillNum1), Cost: int64(v.PayAmount)})
	}
	return rows, nil
}

func (c *Client) SetBudget(ctx context.Context, access string, budget b.Budget) error {
	payload := map[string]any{"member_id": budget.Member, "budget_type": budget.Type, "budget_limit": budget.Limit, "cycle": budget.Cycle}
	_, err := c.request(ctx, "PUT", c.api+"/openapi/v1/user/team/member-budget", access, payload, nil)
	return err
}

func (c *Client) SetModels(ctx context.Context, access, keyID string, models []string) error {
	if !safeID.MatchString(keyID) {
		return errors.New("expected key string ID, not an API key")
	}
	var allowed []map[string]string
	for _, id := range models {
		allowed = append(allowed, map[string]string{"type": "llm", "id": id})
	}
	payload := map[string]any{"policy": map[string]any{"schemaVersion": 1, "mode": "selected", "productScope": "model_api", "allowedModels": allowed, "excludedModels": []any{}}}
	_, err := c.request(ctx, "PUT", c.api+"/openapi/v2/user/key/"+keyID+"/model-access-policy", access, payload, nil)
	return err
}

func (c *Client) Invite(ctx context.Context, access, email string) (string, error) {
	var reply struct {
		URLs []struct {
			Email string `json:"email"`
			URL   string `json:"invite_url"`
		}
	}
	payload := map[string]any{"emails": []string{email}, "role": "developer"}
	if _, err := c.request(ctx, "POST", c.console+"/v1/user/team/batch-invite-by-email", access, payload, &reply); err != nil {
		return "", err
	}
	// Never display another recipient's invitation or a server echo of the session.
	for _, item := range reply.URLs {
		if !strings.EqualFold(item.Email, email) {
			continue
		}
		u, err := url.Parse(item.URL)
		if err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.Contains(item.URL, access) {
			return item.URL, nil
		}
	}
	return "", errors.New("invitation submitted but no matching invite URL returned; verify member ls before retrying")
}

// A long-lived gateway key: the "nvi_live_" prefix plus at least a few
// random characters. Anything else in api_key_once is not a key we issued.
var liveKey = regexp.MustCompile(`^nvi_live_[A-Za-z0-9_-]{8,}$`)

// IssueKey creates a long-lived nvi_live_ API key for the caller through the
// Aegis self-service route POST /api/v1/keys. The gateway returns the plaintext
// exactly once as api_key_once; it is never logged or echoed in an error.
func (c *Client) IssueKey(ctx context.Context, access, name string) (string, string, error) {
	var reply struct {
		Key string `json:"api_key_once"`
		ID  string `json:"id"`
	}
	if _, err := c.request(ctx, "POST", c.api+"/api/v1/keys", access, map[string]string{"name": name}, &reply); err != nil {
		return "", "", err
	}
	if !liveKey.MatchString(reply.Key) || !safeID.MatchString(reply.ID) {
		return "", "", errors.New("key issue failed or uncertain; list the gateway keys before retrying")
	}
	return reply.Key, reply.ID, nil
}

// maskPrefix mirrors the gateway's api_key_prefix: the first 12 characters.
func maskPrefix(key string) string {
	if len(key) > 12 {
		return key[:12] + "..."
	}
	return ""
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ListKeys lists the caller's gateway keys through GET /api/v1/keys. The
// gateway returns masked prefixes only; anything that looks like a full key is
// masked again here so a plaintext key can never reach a terminal.
func (c *Client) ListKeys(ctx context.Context, access string) ([]b.Key, error) {
	var reply struct {
		Keys []struct {
			ID     string `json:"id"`
			Prefix string `json:"api_key_prefix"`
		}
		Current string `json:"current_key_id"`
	}
	if err := c.get(ctx, "/api/v1/keys", access, &reply); err != nil {
		return nil, err
	}
	rows := make([]b.Key, 0, len(reply.Keys))
	for _, v := range reply.Keys {
		if !safeID.MatchString(v.ID) {
			return nil, errors.New("malformed gateway response")
		}
		prefix := v.Prefix
		if !printable(prefix) {
			prefix = ""
		} else if liveKey.MatchString(prefix) {
			prefix = maskPrefix(prefix)
		}
		status := "active"
		if v.ID == reply.Current {
			status = "current"
		}
		rows = append(rows, b.Key{ID: v.ID, Prefix: prefix, Status: status})
	}
	return rows, nil
}

// RevokeKey revokes one gateway key through DELETE /api/v1/keys/{id}. The
// gateway answers {"ok":true,"id":…,"revoked":true}; anything else is reported
// as unconfirmed so the caller re-lists instead of assuming the key is gone.
func (c *Client) RevokeKey(ctx context.Context, access, id string) error {
	if !safeID.MatchString(id) || strings.HasPrefix(id, "nvi_live_") {
		return errors.New("expected key string ID, not an API key")
	}
	var reply struct {
		OK      bool   `json:"ok"`
		ID      string `json:"id"`
		Revoked bool   `json:"revoked"`
	}
	if _, err := c.request(ctx, "DELETE", c.api+"/api/v1/keys/"+id, access, nil, &reply); err != nil {
		return err
	}
	if !reply.OK || !reply.Revoked || reply.ID != id {
		return errors.New("revocation not confirmed; run novi-team key ls before retrying")
	}
	return nil
}

func (c *Client) Remove(ctx context.Context, access, member string) error {
	_, err := c.request(ctx, "POST", c.console+"/v1/user/team/remove-member", access, map[string]string{"member_id": member}, nil)
	return err
}
