package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	b "github.com/jax-novita/novi-team/internal/backend"
	"github.com/jax-novita/novi-team/internal/local"
)

var ErrLogin = errors.New("not logged in; run novi-team login")

type Credentials struct {
	b.Token
	Identity b.Identity `json:"identity"`
	Method   string     `json:"method"`
	Gateway  string     `json:"gateway"`
	ClientID string     `json:"client_id,omitempty"`
}

type Store struct {
	Dir             string
	Backend         b.AuthProvider
	Gateway, Secret string
}

func (s Store) path() string { return filepath.Join(s.Dir, "credentials.json") }

func (s Store) Read() (Credentials, error) {
	var c Credentials
	data, err := local.Read(s.path())
	if os.IsNotExist(err) {
		return c, ErrLogin
	}
	if err != nil || json.Unmarshal(data, &c) != nil || c.Access == "" || c.Gateway == "" {
		return c, errors.New("unreadable credentials; run novi-team login")
	}
	if s.Gateway != "" && s.Gateway != c.Gateway {
		return c, errors.New("gateway mismatch; log in to this gateway first")
	}
	return c, nil
}

func (s Store) save(c Credentials) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := local.Write(s.path(), raw); err != nil {
		return fmt.Errorf("could not save credentials; run novi-team login: %w", err)
	}
	return nil
}

func (s Store) Logout(ctx context.Context) error {
	unlock, err := local.Lock(ctx, s.Dir, "auth")
	if err != nil {
		return err
	}
	defer unlock()
	err = os.Remove(s.path())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func Validate(got, want b.Identity) error {
	if got.Team == "" || got.Member == "" || got.Role == "" || want.Team != "" && want.Team != got.Team || want.Member != "" && want.Member != got.Member {
		return b.ErrIdentity
	}
	return nil
}

type Strategy interface {
	obtain(context.Context, Store, string) (Credentials, error)
}

type DirectKeyStrategy struct{ Key string }

func (d DirectKeyStrategy) obtain(_ context.Context, _ Store, _ string) (Credentials, error) {
	if d.Key == "" || strings.HasPrefix(d.Key, "oauth_") || strings.HasPrefix(d.Key, "session_") {
		return Credentials{}, errors.New("expected a member API key")
	}
	return Credentials{Token: b.Token{Access: d.Key}, Method: "key"}, nil
}

type SessionKeyStrategy struct{ Session string }

func (d SessionKeyStrategy) obtain(ctx context.Context, s Store, team string) (Credentials, error) {
	if d.Session == "" {
		return Credentials{}, errors.New("a Console session is required")
	}
	key, who, err := s.Backend.CreateKey(ctx, d.Session, team)
	return Credentials{Token: b.Token{Access: key}, Method: "token", Identity: who}, err
}

func (s Store) Login(ctx context.Context, strategy Strategy, team string) (Credentials, error) {
	unlock, err := local.Lock(ctx, s.Dir, "auth")
	if err != nil {
		return Credentials{}, err
	}
	defer unlock()
	c, err := strategy.obtain(ctx, s, team)
	if err != nil {
		return Credentials{}, err
	}
	c.Gateway = s.Gateway
	if team != "" {
		c.Identity.Team = team
	}
	who, err := s.Backend.Who(ctx, c.Access)
	if err == nil {
		err = Validate(who, c.Identity)
		if c.Method == BrowserMethod && team != "" && who.Team != team {
			return Credentials{}, fmt.Errorf("%w: 你在浏览器授权页选错了团队，请重新运行 novi-team login --team %s 并在下拉框选择正确的企业团队", b.ErrIdentity, team)
		}
	} else if c.Method == BrowserMethod && b.Status(err) == 401 {
		return Credentials{}, ErrBrowserLogin
	}
	if err != nil {
		if c.Method == "token" {
			return Credentials{}, fmt.Errorf("new key not saved; check Console Key Management: %w", err)
		}
		return Credentials{}, err
	}
	c.Identity = who
	return c, s.save(c)
}

func (s Store) Current(ctx context.Context) (Credentials, error) {
	c, err := s.Read()
	if err != nil || c.Method != "oauth" || time.Until(c.Expires) > 2*time.Minute {
		return c, err
	}
	next, err := s.Refresh(ctx, c)
	if err != nil && time.Now().Before(c.Expires) && (b.Status(err) >= 500 || strings.HasPrefix(err.Error(), "network:")) {
		return c, nil
	}
	return next, err
}

func (s Store) Refresh(ctx context.Context, old Credentials) (Credentials, error) {
	unlock, err := local.Lock(ctx, s.Dir, "auth")
	if err != nil {
		return Credentials{}, err
	}
	defer unlock()
	c, err := s.Read()
	if err != nil {
		return Credentials{}, err
	}
	if err = Validate(c.Identity, old.Identity); err != nil {
		return Credentials{}, err
	}
	if c.Method == BrowserMethod {
		return Credentials{}, ErrBrowserLogin
	}
	if c.Method != "oauth" || c.Refresh != old.Refresh {
		return c, nil
	}
	next, err := s.Backend.Renew(ctx, c.ClientID, s.Secret, c.Refresh)
	if errors.Is(err, b.ErrInvalidGrant) {
		newer, readErr := s.Read()
		if readErr == nil && newer.Refresh != c.Refresh && Validate(newer.Identity, c.Identity) == nil {
			return newer, nil
		}
	}
	if err != nil {
		return Credentials{}, err
	}
	if next.Scope == "" {
		next.Scope = c.Scope
	}
	// Persist rotation before a transient network failure can strand the new refresh token.
	c.Token = next
	if err = s.save(c); err != nil {
		return Credentials{}, err
	}
	who, err := s.Backend.Who(ctx, c.Access)
	if err != nil {
		return Credentials{}, err
	}
	if err = Validate(who, c.Identity); err != nil {
		return Credentials{}, err
	}
	c.Identity = who
	return c, s.save(c)
}
