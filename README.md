# novi-team — Novita for your team

**Choose one install path.** This checkout builds `novi-team`. The [v0.2.0 release](https://github.com/jax-novita/novi-team/releases/tag/v0.2.0) installs `nvi`. Merging the rename does not update GitHub's latest download. See the [roadmap](ROADMAP.md) for the release transition, pilot and known limitations.

## Join your team

Open your invitation, sign in with your company Google account and click **Join Team**. Accept the terms on first sign-in. Use your administrator's Team ID, not your personal team. You do not need to create a team, copy an API key or find a session cookie.

### novi-team from this checkout or a verified distribution

1. **Install.** From this checkout, run `go install ./cmd/novi-team` with Go 1.23+ and your Go bin directory on PATH. Alternatively, use your administrator's installer for a release with `novi-team-*` assets. Check that `novi-team --version` prints `novi-team version` before continuing.
2. **Sign in.** Run `novi-team login --team TEAM_ID`. Choose your company team and click **Authorize**. A mismatch leaves your previous login untouched.
3. **Connect.** Run `novi-team setup` and restart the configured clients. Automatic setup makes one small billable connectivity check before writing. If no client is detected, follow the install hint and run setup again.

The authorization page currently says **Novita Sandbox CLI**. If your browser does not open, add `--no-browser` to the login command and open the printed URL on the same machine. Do not share that link. When browser access expires, repeat steps 2 and 3.

### Published v0.2.0 only: nvi

For the pre-rename release, use one of these installers. Both the script and the binaries are pinned to v0.2.0.

**macOS / Linux**

```sh
release=https://github.com/jax-novita/novi-team/releases/download/v0.2.0
curl -fsSL "$release/install.sh" | NVI_RELEASE_URL="$release" sh && export PATH="$HOME/.local/bin:$PATH"
```

**Windows PowerShell**

```powershell
$previousRelease = $env:NVI_RELEASE_URL
try {
    $env:NVI_RELEASE_URL = 'https://github.com/jax-novita/novi-team/releases/download/v0.2.0'
    irm "$env:NVI_RELEASE_URL/install.ps1" | iex
    $env:Path = "$HOME\.local\bin;$env:Path"
} finally {
    $env:NVI_RELEASE_URL = $previousRelease
}
```

Confirm `nvi --version` reports v0.2.0. Run `nvi login --team TEAM_ID`, then `nvi setup` and restart your clients. Use `nvi`, **not** `novi-team`, for this release.

## Upgrading from nvi

Installing `novi-team` leaves existing `nvi` executables alone. Both commands use the same `~/.nvi` credentials, backups and setup records, `NVI_*` environment variables and `nvi` provider IDs. No migration or second login is required for a valid session. Check it with `novi-team whoami`. Logout and uninstall affect this shared state.

## Administrator · start with your agent

Give your agent [AGENTS.md](AGENTS.md), the intended team, approved download URL, invitees and budgets. Run `novi-team login`, authorize in your browser, then verify `novi-team whoami` and `novi-team member ls`. `whoami` also prints the current key ID (`key_id=key_…`) when the gateway reports it. New accounts automatically have an Owner team. You can invite unregistered colleagues; set budgets **only after** they join and become Active.

**Invitations and removals require a Console session**, not browser OAuth. Use [Team settings](https://novita.ai/settings/team) or let an authorized agent run `novi-team member add EMAIL --json` or `novi-team member remove MEMBER_ID` with your locally provisioned `NVI_SESSION_TOKEN` (or `--session -` for stdin); `novi-team member ls` accepts the same session for reading the roster. Share each `invite_url` only with its intended recipient. `handoff` generates commands without credentials but does not check the download. Use `novi-team handoff --release-url URL` with a verified HTTPS directory containing the matching installers, binaries and SHA256SUMS. Only use the default `novi-team handoff` once the latest public release installs `novi-team`. For v0.2.0, use `nvi handoff --release-url https://github.com/jax-novita/novi-team/releases/download/v0.2.0`.

For a different gateway, use `novi-team login --gateway URL`. `NVI_BROWSER_CLIENT_ID` overrides the browser client. A registered `--client-id` or `NVI_CLIENT_ID` selects standard OAuth with PKCE. Existing `--method key` (`NVI_API_KEY`) and `--method token` (`NVI_SESSION_TOKEN`, creates a member key) still work. Unset credential and client ID variables for the default browser flow.

## Six supported clients

Setup checks PATH, common local/npm/Homebrew directories, app bundles and existing profiles. To configure just one client, use `novi-team setup CLIENT`. Add `--model MODEL_ID` to select a catalog model.

| CLIENT | What changes |
|---|---|
| `codex` | Responses provider in `~/.codex/config.toml`; leaves auth.json alone. Codex speaks only `/v1/responses`, so setup selects a catalog model whose provider serves that endpoint when one is declared |
| `claude` | Anthropic URL, token, selected and fallback models in `~/.claude/settings.json`; merges `hasCompletedOnboarding: true` into `~/.claude.json` |
| `opencode` | OpenAI-compatible `provider.nvi` and model in `~/.config/opencode/opencode.json`, with `limit.output` 16384 so requests stay under the gateway route's output cap |
| `pi` | `~/.pi/agent/models.json` and defaults in `settings.json`; existing defaults stay unless you explicitly pass `--model` |
| `dsh` | OpenAI-completions provider under `llm-pi-ai.providers.nvi` in `~/.dsh/settings.yaml`, with `apiKeyEnv: NVI_API_KEY` and `maxTokens` 16384. dsh stores only the name of the credential variable, so export `NVI_API_KEY=<your novi-team API key>` in the shell that runs dsh |
| `magpie` | Adds or updates provider `nvi` via Magpie CLI. NVI_MAGPIE_BIN can point to its executable. This ID is reserved for novi-team and is removed on uninstall. |

Credentials, original backups and managed files are private plaintext (0600 or a Windows user-only ACL). Never share them. Magpie manages its own storage. Undo one client with `novi-team setup CLIENT --uninstall`, or all managed clients with `novi-team setup --uninstall` before `novi-team logout`. Unchanged files are restored byte for byte; later edits are preserved. Logout does not revoke server keys. Rerun setup after credential rotation. `novi-team run -- COMMAND` injects credentials into a child process instead. If detailed `novi-team usage` returns 403, use `novi-team quota` for your remaining allowance or ask an administrator to check billing in Console. The CLI's `usage` command is personal even for administrators.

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
