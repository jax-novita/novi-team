# nvi — Novita for your team

## Join your team in three commands

Open your invitation, sign in with your company Google account and click **Join Team**. First-time users accept the terms once. No need to create a team, copy an API key or find a session cookie. Use the Team ID and commands from your administrator's `nvi handoff` in one terminal.

1. Install — choose one:

   **macOS / Linux**

   ```sh
   curl -fsSL https://github.com/jax-novita/nvi/releases/latest/download/install.sh | sh && export PATH="$HOME/.local/bin:$PATH"
   ```

   **Windows PowerShell**

   ```powershell
   irm https://github.com/jax-novita/nvi/releases/latest/download/install.ps1 | iex; $env:Path="$HOME\.local\bin;$env:Path"
   ```

2. Sign in: `nvi login --team TEAM_ID`. Choose your **company team** in the browser and click **Authorize**. A mismatch leaves your previous login untouched.
3. Connect: `nvi setup`. Restart the configured clients. One small billable probe checks connectivity before writing. If none are detected, follow the install hint and run setup again.

The authorization page currently says **Novita Sandbox CLI**. This uses Novita's existing server-side OAuth exchange; the app name will change with the new gateway. The browser sends a temporary credential to a one-time localhost address. When it expires, repeat login and setup. If the browser does not open, use `--no-browser` and open the printed URL on the same machine. Do not share that link.

## Administrator · start with your agent

Give your agent [AGENTS.md](AGENTS.md), the intended team, approved download URL, invitees and budgets. Run `nvi login`, authorize in your browser, then verify `nvi whoami` and `nvi member ls`. New accounts automatically have an Owner team. You can invite unregistered colleagues; set budgets **only after** they join and become Active.

**Invitations and removals require a Console session**, not browser OAuth. Use [Team settings](https://novita.ai/settings/team) or let an authorized agent run `nvi member add EMAIL --json` or `nvi member remove MEMBER_ID` with your locally provisioned `NVI_SESSION_TOKEN` (or `--session -` for stdin). Share each `invite_url` only with its intended recipient. `nvi handoff` generates the three commands without credentials. Use `--release-url URL` for a public HTTPS directory with the installers, binaries and SHA256SUMS instead of GitHub's latest public release.

For a different gateway, use `nvi login --gateway URL`. `NVI_BROWSER_CLIENT_ID` overrides the browser client. A registered `--client-id` or `NVI_CLIENT_ID` selects standard OAuth with PKCE. Existing `--method key` (`NVI_API_KEY`) and `--method token` (`NVI_SESSION_TOKEN`, creates a member key) still work. Unset credential and client ID variables for the default browser flow.

## Six supported clients

Setup checks PATH, common local/npm/Homebrew directories, app bundles and existing profiles. To configure just one client, use `nvi setup CLIENT`. Add `--model MODEL_ID` to select a catalog model.

| CLIENT | What changes |
|---|---|
| `codex` | Responses provider in `~/.codex/config.toml`; leaves auth.json alone |
| `claude` | Anthropic URL, token, selected and fallback models in `~/.claude/settings.json`; merges `hasCompletedOnboarding: true` into `~/.claude.json` |
| `opencode` | OpenAI-compatible `provider.nvi` and model in `~/.config/opencode/opencode.json` |
| `pi` | `~/.pi/agent/models.json` and defaults in `settings.json`; existing defaults stay unless you explicitly pass `--model` |
| `dsh` | Responses provider under `llm-pi-ai.providers.nvi` in `~/.dsh/settings.yaml` |
| `magpie` | Adds or updates provider `nvi` via Magpie CLI. NVI_MAGPIE_BIN can point to its executable. This ID is reserved for nvi and is removed on uninstall. |

Credentials, original backups and managed files are private plaintext (0600 or a Windows user-only ACL). Never share them. Magpie manages its own storage. Undo one client with `nvi setup CLIENT --uninstall`, or all managed clients with `nvi setup --uninstall` before `nvi logout`. Unchanged files are restored byte for byte; later edits are preserved. Logout does not revoke server keys. Rerun setup after credential rotation. `nvi run -- COMMAND` injects credentials into a child process instead. If detailed `nvi usage` returns 403, use `nvi quota` for your remaining allowance or ask the administrator for billing details.

## Offline development and QA

Go 1.23+ and a race-compatible C compiler (e.g. LLVM-MinGW on Windows). All tests use loopback fixtures and temporary profiles. From a clean checkout:

```sh
go mod verify
go vet ./...
sh scripts/build.sh 0.2.1-dev
NVI_RELEASE_URL="file://$PWD/dist" NVI_INSTALL_DIR="$PWD/dist/installed" sh scripts/install.sh
NVI_TEST_BINARY="$PWD/dist/installed/nvi" go test -race -count=3 -v -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

On Windows, run the build in Git Bash and use the absolute installed nvi.exe path for NVI_TEST_BINARY. See [Windows CI](.github/workflows/ci.yml) for PowerShell. With powershell.exe and pwsh on PATH, the binary onboarding test runs the local installer under both shells and simulates all six clients, including a stub Magpie CLI. NVI_RELEASE_URL takes priority over authenticated gh and anonymous GitHub HTTPS; NVI_VERSION pins a release tag when no URL is set. Every installer checks SHA256SUMS before replacement. Custom gateways accept HTTPS or loopback HTTP. Do not use production for automated tests.
