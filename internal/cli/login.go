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

	"github.com/jax-novita/novi-team/internal/auth"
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
	var cmd *cobra.Command
	cmd = simple("login", "Sign in via Google OAuth, Console session or member key", func(ctx context.Context) error {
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
			case id == "" && os.Getenv("NVI_API_KEY") != "":
				method = "key"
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
		case "browser", "oauth":
			open := func(target string) error {
				if !manual && openBrowser(target) == nil {
					fmt.Fprintln(a.stderr, "In the browser, select your company team and click Authorize.")
					return nil
				}
				fmt.Fprintln(a.stderr, "Open in a browser, select the company team and click Authorize:", target)
				return nil
			}
			if id == "" {
				strategy = auth.BrowserOAuthStrategy{ClientID: os.Getenv("NVI_BROWSER_CLIENT_ID"), Port: port, Open: open}
			} else {
				// Existing PKCE clients may have a fixed registered callback.
				if !cmd.Flags().Changed("port") {
					port = 47891
				}
				strategy = auth.OAuth2Strategy{ClientID: id, Port: port, PKCE: pkce, Open: open}
			}
		case "key":
			a.key, err = input(a.key, "NVI_API_KEY")
			strategy = auth.DirectKeyStrategy{Key: a.key}
		case "token":
			a.session, err = input(a.session, "NVI_SESSION_TOKEN")
			strategy = auth.SessionKeyStrategy{Session: a.session}
		default:
			return errors.New("method must be browser, oauth, token or key")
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
	f.StringVar(&method, "method", "", "browser, oauth, token or key")
	f.StringVar(&a.session, "token", "", "Console session; use - for stdin (creates a member key)")
	f.StringVar(&a.key, "api-key", "", "existing API key; use - for stdin")
	f.StringVar(&id, "client-id", os.Getenv("NVI_CLIENT_ID"), "registered OAuth client ID")
	f.IntVar(&port, "port", 0, "loopback port (random for browser login; 47891 with a registered client)")
	f.BoolVar(&manual, "no-browser", false, "print the authorization URL instead of opening it")
	f.BoolVar(&pkce, "pkce", true, "S256 PKCE; disabling requires an explicitly provisioned legacy client")
	f.DurationVar(&timeout, "timeout", 180*time.Second, "authorization timeout")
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
