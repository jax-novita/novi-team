package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jax-novita/novi-team/internal/auth"
	b "github.com/jax-novita/novi-team/internal/backend"
	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
	"github.com/jax-novita/novi-team/internal/redact"
)

type app struct {
	home, gateway, team, key, session string
	json, debug                       bool
	out, stderr                       io.Writer
	store                             auth.Store
	api                               b.GatewayBackend
	cred                              auth.Credentials
}

type exit struct {
	code    int
	message string
}

func (e exit) Error() string { return e.message }

func (a *app) clean(s string) string {
	return redact.Clean(s, a.key, a.session, a.store.Secret, a.cred.Access, a.cred.Refresh)
}

func (a *app) print(format string, args ...any) {
	fmt.Fprint(a.out, a.clean(fmt.Sprintf(format, args...)))
}

func (a *app) show(data any) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err == nil {
		a.print("%s\n", raw)
	}
	return err
}

func Execute(ctx context.Context, args []string, out, stderr io.Writer, version string) (code int) {
	defer func() {
		if recover() != nil {
			fmt.Fprintln(stderr, "novi-team: internal error (sensitive details suppressed)")
			code = 3
		}
	}()
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "novi-team: home directory unavailable")
		return 3
	}
	a := &app{home: home, out: out, stderr: stderr}
	a.store = auth.Store{Dir: filepath.Join(home, ".nvi"), Secret: os.Getenv("NVI_CLIENT_SECRET")}
	root := a.root(version)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(stderr)
	executed, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}
	code = 3
	msg := err.Error()
	var result exit
	switch {
	case errors.As(err, &result):
		code = result.code
	case errors.Is(err, auth.ErrBrowserLogin) || b.Status(err) == 401 && a.cred.Method == auth.BrowserMethod:
		code = 2
		msg = auth.ErrBrowserLogin.Error()
	case errors.Is(err, auth.ErrLogin) || errors.Is(err, b.ErrInvalidGrant) || errors.Is(err, b.ErrIdentity) || b.Status(err) == 401:
		code = 2
	case b.Status(err) != 0 || strings.HasPrefix(msg, "network:"):
		code = 1
	}
	if msg != "" && a.json && executed != nil && executed.Name() == "doctor" {
		category := map[int]string{1: "gateway", 2: "auth", 3: "local_env"}[code]
		_ = a.show(map[string]any{"exit_code": code, "category": category, "http_status": b.Status(err), "hint": msg, "results": []b.Result{}})
	} else if msg != "" {
		fmt.Fprintln(stderr, "novi-team:", a.clean(msg))
	}
	return code
}

func (a *app) root(version string) *cobra.Command {
	root := &cobra.Command{Use: "novi-team", Short: "Novita enterprise gateway CLI", Version: version, SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs}
	root.CompletionOptions.DisableDefaultCmd = true
	flags := root.PersistentFlags()
	flags.StringVar(&a.gateway, "gateway", "", "gateway origin (HTTPS or loopback)")
	flags.StringVar(&a.team, "team", os.Getenv("NVI_TEAM_ID"), "expected company team ID")
	flags.BoolVar(&a.json, "json", false, "structured JSON output")
	flags.BoolVarP(&a.debug, "debug", "v", false, "diagnostic command names only")
	root.PersistentPreRunE = a.prepare
	root.SetFlagErrorFunc(func(_ *cobra.Command, _ error) error { return errors.New("invalid option; see novi-team --help") })
	root.AddCommand(
		a.loginCmd(),
		simple("logout", "Clear local credentials", func(ctx context.Context) error { return a.store.Logout(ctx) }),
		simple("refresh", "Rotate OAuth credentials", a.refresh),
		simple("whoami", "Show verified membership", func(context.Context) error { return a.who() }),
		simple("models", "List models and prices", a.models),
		a.doctorCmd(), a.setupCmd(), a.handoffCmd(), a.runCmd(),
		simple("quota", "Show personal budget and team balance", a.quota),
		a.usageCmd(), a.memberCmd(), a.keyCmd(),
	)
	return root
}

func simple(name, description string, run func(context.Context) error) *cobra.Command {
	return &cobra.Command{Use: name, Short: description, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return run(cmd.Context()) }}
}

func (a *app) prepare(cmd *cobra.Command, _ []string) error {
	if a.debug {
		fmt.Fprintln(a.stderr, "novi-team:", cmd.CommandPath())
	}
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	if cmd.Name() == "logout" || uninstall || cmd.Name() == "help" {
		return nil
	}
	ctx := cmd.Context()
	var err error
	if a.gateway == "" {
		a.gateway = os.Getenv("NVI_GATEWAY")
	}
	a.gateway = strings.TrimRight(a.gateway, "/")
	if cmd.Name() == "login" {
		if a.gateway == "" {
			a.gateway = v1.Default
		}
	} else {
		saved, e := a.store.Read()
		if e != nil {
			return e
		}
		if a.gateway == "" {
			a.gateway = saved.Gateway
		}
		if a.team != "" && a.team != saved.Identity.Team {
			return b.ErrIdentity
		}
	}
	a.api, err = v1.New(a.gateway)
	if err != nil {
		return err
	}
	a.store.Backend = a.api
	a.store.Gateway = a.gateway
	if cmd.Name() == "login" {
		return nil
	}
	if cmd.Name() == "refresh" {
		a.cred, err = a.store.Read()
		return err
	}
	a.cred, err = a.store.Current(ctx)
	if err != nil {
		return err
	}
	who, err := a.api.Who(ctx, a.cred.Access)
	if b.Status(err) == 401 && a.cred.Method == "oauth" {
		a.cred, err = a.store.Refresh(ctx, a.cred)
		return err
	}
	if err != nil {
		return err
	}
	if err = auth.Validate(who, a.cred.Identity); err != nil {
		return err
	}
	a.cred.Identity = who
	return nil
}

func (a *app) who() error {
	expires := ""
	if !a.cred.Expires.IsZero() {
		expires = a.cred.Expires.Format(time.RFC3339)
	}
	id := a.cred.Identity
	if a.json {
		return a.show(struct {
			b.Identity
			Method string `json:"method"`
			Expiry string `json:"expires_at,omitempty"`
			Scope  string `json:"scope,omitempty"`
		}{id, a.cred.Method, expires, a.cred.Scope})
	}
	keyID := ""
	if id.KeyID != "" {
		keyID = "  key_id=" + id.KeyID
	}
	a.print("%s  team=%s  member=%s%s  role=%s  method=%s  expires=%s  scope=%s\n", id.Email, id.Team, id.Member, keyID, id.Role, a.cred.Method, expires, a.cred.Scope)
	return nil
}

func (a *app) refresh(ctx context.Context) error {
	if a.cred.Method != "oauth" && a.cred.Method != auth.BrowserMethod {
		a.print("Member API keys do not need refresh.\n")
		return nil
	}
	next, err := a.store.Refresh(ctx, a.cred)
	if err != nil {
		return err
	}
	a.cred = next
	return a.who()
}
