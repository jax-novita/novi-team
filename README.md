# novi-team — Novita for your team

## Upgrading from nvi

The command is now `novi-team`. Its installer leaves any existing `nvi` executable alone. Both commands use the same `~/.nvi` credentials, backups and setup records, `NVI_*` environment variables and `nvi` provider IDs. No migration or second login is required for a valid session. Check it with `novi-team whoami`. Logout and uninstall affect this shared state.

Releases through v0.2.0 still install `nvi`. Until [the latest release](https://github.com/jax-novita/novi-team/releases/latest) includes `novi-team-*` assets, use `nvi` with those releases or run `go install ./cmd/novi-team` from this checkout with Go 1.23+ and your Go bin directory on PATH. Only distribute a `novi-team handoff` for a release that installs that command.

## Join your team in three commands

Open your invitation, sign in with your company Google account and click **Join Team**. First-time users accept the terms once. No need to create a team, copy an API key or find a session cookie. Use the Team ID and commands from your administrator's `novi-team handoff` in one terminal.

1. Install — choose one:

   **macOS / Linux**

   ```sh
   curl -fsSL https://github.com/jax-novita/novi-team/releases/latest/download/install.sh | sh && export PATH="$HOME/.local/bin:$PATH"
   ```

   **Windows PowerShell**

   ```powershell
   irm https://github.com/jax-novita/novi-team/releases/latest/download/install.ps1 | iex; $env:Path="$HOME\.local\bin;$env:Path"
   ```

2. Sign in: `novi-team login --team TEAM_ID`. Choose your **company team** in the browser and click **Authorize**. A mismatch leaves your previous login untouched.
3. Connect: `novi-team setup`. Restart the configured clients. One small billable probe checks connectivity before writing. If none are detected, follow the install hint and run setup again.

The authorization page currently says **Novita Sandbox CLI**. This uses Novita's existing server-side OAuth exchange; the app name will change with the new gateway. The browser sends a temporary credential to a one-time localhost address. When it expires, repeat login and setup. If the browser does not open, use `--no-browser` and open the printed URL on the same machine. Do not share that link.

## Administrator · start with your agent

Give your agent [AGENTS.md](AGENTS.md), the intended team, approved download URL, invitees and budgets. Run `novi-team login`, authorize in your browser, then verify `novi-team whoami` and `novi-team member ls`. New accounts automatically have an Owner team. You can invite unregistered colleagues; set budgets **only after** they join and become Active.

**Invitations and removals require a Console session**, not browser OAuth. Use [Team settings](https://novita.ai/settings/team) or let an authorized agent run `novi-team member add EMAIL --json` or `novi-team member remove MEMBER_ID` with your locally provisioned `NVI_SESSION_TOKEN` (or `--session -` for stdin). Share each `invite_url` only with its intended recipient. `novi-team handoff` generates the three commands without credentials. Use `--release-url URL` for a public HTTPS directory with the installers, binaries and SHA256SUMS instead of GitHub's latest public release.

For a different gateway, use `novi-team login --gateway URL`. `NVI_BROWSER_CLIENT_ID` overrides the browser client. A registered `--client-id` or `NVI_CLIENT_ID` selects standard OAuth with PKCE. Existing `--method key` (`NVI_API_KEY`) and `--method token` (`NVI_SESSION_TOKEN`, creates a member key) still work. Unset credential and client ID variables for the default browser flow.

## Six supported clients

Setup checks PATH, common local/npm/Homebrew directories, app bundles and existing profiles. To configure just one client, use `novi-team setup CLIENT`. Add `--model MODEL_ID` to select a catalog model.

| CLIENT | What changes |
|---|---|
| `codex` | Responses provider in `~/.codex/config.toml`; leaves auth.json alone |
| `claude` | Anthropic URL, token, selected and fallback models in `~/.claude/settings.json`; merges `hasCompletedOnboarding: true` into `~/.claude.json` |
| `opencode` | OpenAI-compatible `provider.nvi` and model in `~/.config/opencode/opencode.json` |
| `pi` | `~/.pi/agent/models.json` and defaults in `settings.json`; existing defaults stay unless you explicitly pass `--model` |
| `dsh` | Responses provider under `llm-pi-ai.providers.nvi` in `~/.dsh/settings.yaml` |
| `magpie` | Adds or updates provider `nvi` via Magpie CLI. NVI_MAGPIE_BIN can point to its executable. This ID is reserved for novi-team and is removed on uninstall. |

Credentials, original backups and managed files are private plaintext (0600 or a Windows user-only ACL). Never share them. Magpie manages its own storage. Undo one client with `novi-team setup CLIENT --uninstall`, or all managed clients with `novi-team setup --uninstall` before `novi-team logout`. Unchanged files are restored byte for byte; later edits are preserved. Logout does not revoke server keys. Rerun setup after credential rotation. `novi-team run -- COMMAND` injects credentials into a child process instead. If detailed `novi-team usage` returns 403, use `novi-team quota` for your remaining allowance or ask the administrator for billing details.

## TODO: Canada pilot by 2027-01-04

- [ ] Tester 1: independently install `novi-team`, join the company team, sign in and run setup. Complete a real task in a configured client and verify it used the team account.
- [ ] Tester 2: independently install `novi-team` and complete the same onboarding on your own machine. Confirm that a real task ran under the team account. The setup probe alone does not count.
- [ ] Both testers: report any blockers with the OS, CLI version, failing step and a sanitized error. The original author will help resolve them; each affected tester should retry and confirm the fix.
- [ ] The incoming maintainer will take over maintenance, confirm both results and track any remaining issues to resolution.

## Offline development and QA

Go 1.23+ and a race-compatible C compiler (e.g. LLVM-MinGW on Windows). All tests use loopback fixtures and temporary profiles. From a clean checkout:

```sh
go mod verify
go vet ./...
sh scripts/build.sh 0.2.1-dev
NVI_RELEASE_URL="file://$PWD/dist" NVI_INSTALL_DIR="$PWD/dist/installed" sh scripts/install.sh
NVI_TEST_BINARY="$PWD/dist/installed/novi-team" go test -race -count=3 -v -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

On Windows, run the build in Git Bash and use the absolute installed novi-team.exe path for NVI_TEST_BINARY. See [Windows CI](.github/workflows/ci.yml) for PowerShell. With powershell.exe and pwsh on PATH, the binary onboarding test runs the local installer under both shells and simulates all six clients, including a stub Magpie CLI. NVI_RELEASE_URL takes priority over authenticated gh and anonymous GitHub HTTPS; NVI_VERSION pins a release tag when no URL is set. Every installer checks SHA256SUMS before replacement. Keep the matching `nvi-*` assets in releases for cached installers. When the new installer targets an old release, the executable is named `novi-team` but still prints the old name. Custom gateways accept HTTPS or loopback HTTP. Do not use production for automated tests.
