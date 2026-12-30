package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	v1 "github.com/jax-novita/novi-team/internal/backend/novita_v1"
	"github.com/jax-novita/novi-team/internal/redact"
)

const publicRelease = "https://github.com/jax-novita/novi-team/releases/latest/download"

// Keep this allowlist separate from the credentials and userinfo structs.
// A handoff is intended to be forwarded verbatim to other people.
type handoff struct {
	Team      string `json:"team_id"`
	Gateway   string `json:"gateway"`
	ClientID  string `json:"client_id,omitempty"`
	InstallSH string `json:"install_sh"`
	InstallPS string `json:"install_ps1"`
	Login     string `json:"login"`
	Setup     string `json:"setup"`
	Note      string `json:"note"`
}

var publicID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]*$`)
var publicURL = regexp.MustCompile(`^https?://[a-zA-Z0-9._:-]+(/[a-zA-Z0-9._~/-]*)?$`)

func shareableURL(raw string) bool {
	// No userinfo, signed queries, fragments, escapes or shell syntax. Loopback
	// HTTP is useful for a local rehearsal; shared releases should use HTTPS.
	u, err := url.Parse(raw)
	if err != nil || !publicURL.MatchString(raw) || u.Hostname() == "" {
		return false
	}
	return u.Scheme == "https" || u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
}

func (a *app) handoffCmd() *cobra.Command {
	var release string
	cmd := simple("handoff", "Generate shareable three-step onboarding instructions", func(context.Context) error {
		if !isAdmin(a.cred.Identity.Role) {
			return exit{1, "403: team owner or admin required"}
		}
		h := handoff{Team: a.cred.Identity.Team, Gateway: a.cred.Gateway, ClientID: a.cred.ClientID, Setup: "novi-team setup"}
		if h.ClientID == "" {
			h.ClientID = os.Getenv("NVI_CLIENT_ID")
		}
		base := strings.TrimRight(release, "/")
		if !publicID.MatchString(h.Team) || (h.ClientID != "" && !publicID.MatchString(h.ClientID)) || !shareableURL(base) || !shareableURL(h.Gateway) {
			return errors.New("handoff needs plain team/client IDs and HTTPS URLs without credentials, queries or fragments")
		}
		for _, value := range []string{h.Team, h.Gateway, h.ClientID, base} {
			if redact.Clean(a.clean(value), os.Getenv("NVI_SESSION_TOKEN"), os.Getenv("NVI_API_KEY")) != value {
				return errors.New("cannot share credential-like input")
			}
		}
		h.InstallSH = fmt.Sprintf(`curl -fsSL '%[1]s/install.sh' | NVI_RELEASE_URL='%[1]s' sh && export PATH="$HOME/.local/bin:$PATH"`, base)
		h.InstallPS = fmt.Sprintf(`$env:NVI_RELEASE_URL='%[1]s'; irm '%[1]s/install.ps1' | iex; $env:Path="$HOME\.local\bin;$env:Path"`, base)
		h.Login = "novi-team login --team " + h.Team
		if h.Gateway != v1.Default {
			h.Login += " --gateway " + h.Gateway
		}
		if h.ClientID != "" {
			h.Login += " --client-id " + h.ClientID
		}
		h.Note = "Open your administrator's invitation, sign in with your company Google account and click Join Team. First sign-in: accept the terms; no need to create a team. Run these three commands in the same terminal. In step 2, select the company team in the browser and click Authorize. No API key or session cookie to copy."
		if a.json {
			return a.show(h)
		}
		a.print("%s\n", h.Note)
		a.print("1. Install (choose one):\nmacOS/Linux:\n%s\nWindows PowerShell:\n%s\n", h.InstallSH, h.InstallPS)
		a.print("2. Sign in:\n%s\n3. Connect installed clients (one small billable check):\n%s\n", h.Login, h.Setup)
		return nil
	})
	cmd.Flags().StringVar(&release, "release-url", publicRelease, "public HTTPS release directory with scripts, binaries and SHA256SUMS")
	return cmd
}
