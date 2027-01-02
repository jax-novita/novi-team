// Package mockserver is a deterministic loopback-only gateway for integration
// tests. All credentials are synthetic. No request is forwarded.
package mockserver

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
)

const Key = "sk_" + "CANARYMEMBER1234567890"
const AdminSession = "session_" + "CANARYADMINSESSION"
const Session = "CANARYSESSION1234567890"
const Admin = "sk_CANARYADMIN1234567890"
const Access = "oauth_CANARYACCESS1234567890"
const Refresh = "CANARYREFRESH1234567890"
const Secret = "CANARY" + "FAKECLIENT1234567890"
const Code = "CANARYCODE1234567890"
const Team = "team-test"
const Member = "member-test"

// Issued is the plaintext of a key created by POST /api/v1/keys. Like the real
// gateway's api_key_once, it is returned once and must never reach a terminal
// unless the caller explicitly asks for it.
const Issued = "nvi_live_" + "CANARYISSUED0123456789abcdef0123456789abcdef01"

// mockKey is one key created through POST /api/v1/keys, as listed by GET.
type mockKey struct {
	ID, Prefix string
}

type Fault struct {
	Status     int
	Body       string
	Delay      time.Duration
	Disconnect bool
}

type Request struct {
	Method, Path, Authorization string
	Query                       url.Values
}

type Server struct {
	*httptest.Server
	mu                                                 sync.Mutex
	calls                                              []Request
	faults                                             map[string]map[int]Fault
	probes                                             map[string]Fault
	counts                                             map[string]int
	access, refresh, challenge, redirect, client, code string
	sandboxState                                       string
	serial                                             int
	budget                                             b.Budget
	keyNames                                           []string
	issued                                             []mockKey
	revoked, deny, console                             bool
}

func New() *Server {
	s := &Server{access: Access, refresh: Refresh, client: "nvi", faults: map[string]map[int]Fault{}, counts: map[string]int{}, probes: map[string]Fault{}, budget: b.Budget{Member: Member, Email: "member@example.invalid", Role: "developer", Status: "Active", Type: "Recurring", Cycle: "Monthly", Limit: 10000, Remaining: 10000}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func (s *Server) Fail(path string, n int, f Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.faults[path] == nil {
		s.faults[path] = map[int]Fault{}
	}
	s.faults[path][n] = f
}

func (s *Server) Model(name string, f Fault) { s.mu.Lock(); defer s.mu.Unlock(); s.probes[name] = f }

func (s *Server) Revoke(v bool) { s.mu.Lock(); defer s.mu.Unlock(); s.revoked = v }

func (s *Server) Deny(v bool) { s.mu.Lock(); defer s.mu.Unlock(); s.deny = v }

func (s *Server) Console(v bool) { s.mu.Lock(); defer s.mu.Unlock(); s.console = v }

func (s *Server) Count(path string) int { s.mu.Lock(); defer s.mu.Unlock(); return s.counts[path] }

// KeyNames returns the name of every key requested through POST /api/v1/keys.
func (s *Server) KeyNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.keyNames...)
}

func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.calls...)
}

func reply(w http.ResponseWriter, data any) { _ = json.NewEncoder(w).Encode(data) }

func inject(w http.ResponseWriter, r *http.Request, f Fault) bool {
	if f.Delay > 0 {
		select {
		case <-time.After(f.Delay):
		case <-r.Context().Done():
			return true
		}
	}
	if f.Disconnect {
		panic(http.ErrAbortHandler)
	}
	if f.Status == 0 {
		return false
	}
	if f.Status == 429 {
		w.Header().Set("Retry-After", "4")
	}
	w.WriteHeader(f.Status)
	_, _ = w.Write([]byte(f.Body))
	return true
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	auth := r.Header.Get("Authorization")
	s.mu.Lock()
	s.calls = append(s.calls, Request{r.Method, path, auth, r.URL.Query()})
	s.counts[path]++
	n := s.counts[path]
	f := s.faults[path][n]
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "mock-"+strconv.Itoa(n))
	if inject(w, r, f) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch path {
	case "/oauth/authorize":
		q := r.URL.Query()
		s.client = q.Get("client_id")
		s.challenge = q.Get("code_challenge")
		s.redirect = q.Get("redirect_uri")
		u, err := url.Parse(s.redirect)
		if s.redirect == s.URL+"/oauth/sandbox/token" {
			if s.client == "" || q.Get("response_type") != "code" || q.Get("scope") != "openid profile api sandbox" || s.challenge != "" {
				w.WriteHeader(400)
				return
			}
			s.sandboxState = q.Get("state")
		} else if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/callback" {
			w.WriteHeader(400)
			return
		}
		s.code = Code + strconv.Itoa(n)
		resp := url.Values{"state": {q.Get("state")}, "code": {s.code}}
		if s.deny {
			resp.Del("code")
			resp.Set("error", "access_denied")
		}
		u.RawQuery = resp.Encode()
		http.Redirect(w, r, u.String(), 302)
		return
	case "/oauth/sandbox/token":
		s.sandboxToken(w, r)
		return
	case "/oauth/token":
		s.token(w, r)
		return
	}
	token := strings.TrimPrefix(auth, "Bearer ")
	if s.revoked || token == "" || token != Key && token != Admin && token != AdminSession && token != Session && token != s.access {
		w.WriteHeader(401)
		return
	}
	id := b.Identity{Team: Team, Member: Member, Role: "developer", Email: "member@example.invalid", KeyID: "key-1"}
	if token == Admin || token == AdminSession {
		id.Role = "admin"
		id.Member = "admin"
		id.Email = "admin@example.invalid"
		id.KeyID = "key-2"
	}
	if strings.HasPrefix(path, "/api/v1/keys/") {
		s.keyByID(w, r, path)
		return
	}
	switch path {
	case "/v1/user/team/info", "/openapi/v1/auth/userinfo":
		reply(w, id)
	case "/v2/user/key":
		if token != Session || r.Method != "POST" {
			w.WriteHeader(403)
			return
		}
		reply(w, map[string]string{"apiKey": Key, "id": "key-1"})
	case "/api/v1/keys":
		// Aegis self-service keys: the plaintext is returned once as
		// api_key_once with the same response shape as pkg/core/core.go.
		switch r.Method {
		case http.MethodGet:
			keys := make([]map[string]any, 0, len(s.issued))
			for _, k := range s.issued {
				keys = append(keys, map[string]any{"id": k.ID, "api_key_prefix": k.Prefix})
			}
			// The mock treats the most recently issued key as the caller's
			// current key, so `key ls` can show the current/active statuses.
			current := ""
			if len(s.issued) > 0 {
				current = s.issued[len(s.issued)-1].ID
			}
			reply(w, map[string]any{"ok": true, "keys": keys, "current_key_id": current})
			return
		case http.MethodPost:
		default:
			w.Header().Set("Allow", "GET, POST")
			w.WriteHeader(405)
			return
		}
		var req struct{ Name string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" {
			w.WriteHeader(400)
			return
		}
		s.keyNames = append(s.keyNames, req.Name)
		key := Issued + strconv.Itoa(n)
		created := mockKey{ID: "key-issued-" + strconv.Itoa(n), Prefix: key[:12] + "..."}
		s.issued = append(s.issued, created)
		reply(w, map[string]any{"ok": true, "id": created.ID, "api_key_once": key, "api_key_prefix": created.Prefix})
	case "/openai/v1/models":
		reply(w, map[string]any{"data": []b.Model{{ID: "alpha", Context: 4096, Input: 100, Output: 200}, {ID: "beta"}, {ID: "gamma"}, {ID: "delta"}}})
	case "/openai/v1/chat/completions":
		var req struct {
			Model string
			Max   int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Max != 1 {
			w.WriteHeader(400)
			return
		}
		if inject(w, r, s.probes[req.Model]) {
			return
		}
		if s.budget.Type != "Unlimited" && s.budget.Used >= s.budget.Limit {
			http.Error(w, "NOT_ENOUGH_MEMBER_BUDGET", 403)
			return
		}
		s.budget.Used += 100
		s.budget.Remaining = s.budget.Limit - s.budget.Used
		reply(w, map[string]any{"choices": []any{map[string]string{"text": "ok"}}})
	case "/openapi/v1/user/team/budget-list", "/v1/user/team/budget-list":
		reply(w, map[string]any{"budgets": []b.Budget{s.budget}})
	case "/openapi/v1/billing/balance/total":
		reply(w, map[string]string{"totalBalance": "100000"})
	case "/openapi/v1/billing/apikey/bill/list":
		reply(w, map[string]any{"bills": []any{map[string]string{"memberId": Member, "ownerID": "key-1", "productName": "alpha", "billNum0": "120", "billNum1": "5", "payAmount": "300"}, map[string]string{"memberId": "admin", "ownerID": "key-2", "productName": "private-other", "payAmount": "999"}}})
	default:
		s.admin(w, r, token)
	}
}

// keyByID serves DELETE /api/v1/keys/{id} with the Aegis response shapes.
func (s *Server) keyByID(w http.ResponseWriter, r *http.Request, path string) {
	id := strings.TrimPrefix(path, "/api/v1/keys/")
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", "DELETE")
		w.WriteHeader(405)
		return
	}
	for i, k := range s.issued {
		if k.ID == id {
			s.issued = append(s.issued[:i], s.issued[i+1:]...)
			reply(w, map[string]any{"ok": true, "id": id, "revoked": true})
			return
		}
	}
	w.WriteHeader(404)
	reply(w, map[string]any{"ok": false, "code": "KEY_NOT_FOUND", "id": id})
}

func (s *Server) admin(w http.ResponseWriter, r *http.Request, token string) {
	if token != Admin && token != AdminSession {
		w.WriteHeader(403)
		return
	}
	switch r.URL.Path {
	case "/openapi/v1/user/team/member-budget":
		var update b.Budget
		if r.Method != "PUT" || json.NewDecoder(r.Body).Decode(&update) != nil || update.Member != Member || update.Type != "Unlimited" && (update.Limit < 10000 || update.Limit%100 != 0) {
			w.WriteHeader(400)
			return
		}
		s.budget.Type = update.Type
		s.budget.Cycle = update.Cycle
		s.budget.Limit = update.Limit
		s.budget.Remaining = update.Limit - s.budget.Used
	case "/openapi/v2/user/key/key-1/model-access-policy":
		var policy struct {
			Policy struct {
				Mode, ProductScope string
				AllowedModels      []struct{ ID, Type string }
			}
		}
		if r.Method != "PUT" || json.NewDecoder(r.Body).Decode(&policy) != nil || policy.Policy.Mode != "selected" || policy.Policy.ProductScope != "model_api" || len(policy.Policy.AllowedModels) == 0 {
			w.WriteHeader(400)
			return
		}
	case "/v1/user/team/batch-invite-by-email", "/v1/user/team/remove-member":
		if !s.console && token != AdminSession {
			w.WriteHeader(403)
			return
		}
		if strings.HasSuffix(r.URL.Path, "remove-member") {
			s.revoked = true
			break
		}
		var req struct{ Emails []string }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Emails) != 1 {
			w.WriteHeader(400)
			return
		}
		reply(w, map[string]any{"urls": []map[string]string{{"email": req.Emails[0], "invite_url": "https://example.invalid/team-invite?token=mock-invitation"}}})
		return
	default:
		w.WriteHeader(404)
		return
	}
	reply(w, map[string]any{})
}

// Simulate the Console exchanging the one-time code, replacing the query
// while preserving the CLI's loopback path. Never redirect off this host.
func (s *Server) sandboxToken(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	raw, region, _ := strings.Cut(state, "?")
	callback, err := url.Parse(raw)
	if r.Method != http.MethodGet || len(q["state"]) != 1 || state != s.sandboxState || region != "us-phx-01" ||
		err != nil || callback.Scheme != "http" || callback.User != nil || callback.Fragment != "" || callback.Port() == "" ||
		(callback.Hostname() != "127.0.0.1" && callback.Hostname() != "localhost") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	response := url.Values{}
	if s.deny && q.Get("error") == "access_denied" {
		response.Set("error", "access_denied")
	} else if !s.deny && !q.Has("error") && len(q["code"]) == 1 && s.code != "" && q.Get("code") == s.code {
		response.Set("accessToken", s.access)
		response.Set("email", "member@example.invalid")
		response.Set("defaultTeamId", Team)
	} else {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.code, s.sandboxState = "", ""
	callback.RawQuery = response.Encode()
	w.Header().Set("Location", callback.String())
	w.WriteHeader(http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	valid := r.Method == "POST" && r.FormValue("client_id") == s.client
	switch r.FormValue("grant_type") {
	case "authorization_code":
		digest := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		valid = valid && s.code != "" && r.FormValue("code") == s.code && r.FormValue("redirect_uri") == s.redirect
		if s.challenge != "" {
			valid = valid && s.challenge == base64.RawURLEncoding.EncodeToString(digest[:])
		} else {
			valid = valid && r.FormValue("client_secret") == Secret
		}
		s.code = ""
	case "refresh_token":
		valid = valid && r.FormValue("refresh_token") == s.refresh
	default:
		valid = false
	}
	if !valid {
		w.WriteHeader(400)
		reply(w, map[string]string{"error": "invalid_grant"})
		return
	}
	s.serial++
	s.access = fmt.Sprint(Access, s.serial)
	s.refresh = fmt.Sprint(Refresh, s.serial)
	reply(w, map[string]any{"access_token": s.access, "refresh_token": s.refresh, "scope": "openid api", "expires_in": 3600})
}
