package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jax-novita/nvi/internal/auth"
)

func input(value, env string) (string, error) {
	if value == "" {
		value = os.Getenv(env)
	}
	if value == "" || value == "-" {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "Enter credential (hidden): ")
			raw, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return "", errors.New("credential input failed")
			}
			value = string(raw)
		} else {
			value, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		}
	}
	return strings.TrimSpace(value), nil
}

func (a *app) loginCmd() *cobra.Command {
	var method, id string
	var port int
	var manual, pkce bool
	var timeout time.Duration
	cmd := simple("login", "Sign in via Google OAuth, Console session or member key", func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if a.session != "" && a.key != "" {
			return errors.New("choose one login method")
		}
		if method == "" {
			switch {
			case a.key != "":
				method = "key"
			case a.session != "" || id == "" && os.Getenv("NVI_SESSION_TOKEN") != "":
				method = "token"
			default:
				method = "oauth"
			}
		}
		if a.session != "" && method != "token" || a.key != "" && method != "key" {
			return errors.New("conflicting login options")
		}
		var strategy auth.Strategy
		var err error
		switch method {
		case "oauth":
			strategy = auth.OAuth2Strategy{ClientID: id, Port: port, PKCE: pkce, Open: func(target string) error {
				if !manual && openBrowser(target) == nil {
					return nil
				}
				fmt.Fprintln(a.stderr, "Open in a browser and select your company team:", target)
				return nil
			}}
		case "key":
			a.key, err = input(a.key, "NVI_API_KEY")
			strategy = auth.DirectKeyStrategy{Key: a.key}
		case "token":
			a.session, err = input(a.session, "NVI_SESSION_TOKEN")
			strategy = auth.SessionKeyStrategy{Session: a.session}
		default:
			return errors.New("method must be oauth, token or key")
		}
		if err != nil {
			return err
		}
		if old, e := a.store.Read(); e == nil {
			fmt.Fprintln(a.stderr, "Successful login will replace the saved identity for team", a.clean(old.Identity.Team))
		}
		a.cred, err = a.store.Login(ctx, strategy, a.team)
		if err != nil {
			return err
		}
		return a.who()
	})
	f := cmd.Flags()
	f.StringVar(&method, "method", "", "oauth, token or key")
	f.StringVar(&a.session, "token", "", "Console session; use - for stdin (creates a member key)")
	f.StringVar(&a.key, "api-key", "", "existing API key; use - for stdin")
	f.StringVar(&id, "client-id", os.Getenv("NVI_CLIENT_ID"), "registered OAuth client ID")
	f.IntVar(&port, "port", 47891, "registered loopback callback port")
	f.BoolVar(&manual, "no-browser", false, "print the authorization URL instead of opening it")
	f.BoolVar(&pkce, "pkce", true, "S256 PKCE; disabling requires an explicitly provisioned legacy client")
	f.DurationVar(&timeout, "timeout", 120*time.Second, "authorization timeout")
	return cmd
}

func openBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
