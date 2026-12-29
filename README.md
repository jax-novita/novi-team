# nvi — Novita for your team

## Administrator · start with your agent

Give your agent [AGENTS.md](AGENTS.md), your company Team ID, approved download URL, invitees and budgets. Authorize your own account once in the browser. The agent verifies your role, invites colleagues, applies budgets to active members and returns `nvi handoff` instructions. No shared API key.

Use `nvi handoff --release-url https://downloads.example.org/nvi` with your **actual** public HTTPS directory containing both installers, five binaries and SHA256SUMS. Without the flag the command points to GitHub's latest public release. A private or unpublished release is not accessible anonymously.

For invitations and removals use **your own administrator Console session**. With NVI_SESSION_TOKEN provisioned locally, run `nvi member add EMAIL --json`. Alternatively use `nvi member add EMAIL --session - --json` or `nvi member remove MEMBER_ID --session -` to read the session from stdin without displaying it. The session must match the saved team and member when logged in. Share the returned `invite_url` **only with the intended recipient**. Verify membership with `nvi member ls --json` after acceptance. If no session is provided and the key is rejected, use [Team settings](https://novita.ai/settings/team).

## Colleague · three commands

Accept the invitation first. Use your administrator's handoff in one terminal. It fills in your installation source, Team ID, gateway and public client ID. No agent is required. Example for a **published public release**:

1. Install — choose one:

   **macOS / Linux**

   ```sh
   curl -fsSL https://github.com/jax-novita/nvi/releases/latest/download/install.sh | sh && export PATH="$HOME/.local/bin:$PATH"
   ```

   **Windows PowerShell**

   ```powershell
   irm https://github.com/jax-novita/nvi/releases/latest/download/install.ps1 | iex; $env:Path="$HOME\.local\bin;$env:Path"
   ```

2. Sign in: `nvi login --team TEAM_ID --client-id PUBLIC_CLIENT_ID`. Choose your company team in the browser. If OAuth is unavailable, your own authorized Console session must be provisioned locally (NVI_SESSION_TOKEN); then use `nvi login --team TEAM_ID` instead. It creates a member key automatically.
3. Run `nvi setup` and restart the detected clients. One small billable probe checks gateway connectivity before writing. Discovery checks PATH, common local/npm/Homebrew directories, app bundles and existing profiles. No client yet? Follow the printed install instruction and rerun setup.

To configure just one client, use `nvi setup CLIENT`. Add `--model MODEL_ID` to select a catalog model.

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
sh scripts/build.sh 0.2.0-dev
NVI_RELEASE_URL="file://$PWD/dist" NVI_INSTALL_DIR="$PWD/dist/installed" sh scripts/install.sh
NVI_TEST_BINARY="$PWD/dist/installed/nvi" go test -race -count=3 -v -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

On Windows, run the build in Git Bash and use the absolute installed nvi.exe path for NVI_TEST_BINARY. See [Windows CI](.github/workflows/ci.yml) for PowerShell. With powershell.exe and pwsh on PATH, the binary onboarding test runs the local installer under both shells and simulates all six clients, including a stub Magpie CLI. NVI_RELEASE_URL takes priority over authenticated gh and anonymous GitHub HTTPS; NVI_VERSION pins a release tag when no URL is set. Every installer checks SHA256SUMS before replacement. Custom gateways accept HTTPS or loopback HTTP. Do not use production for automated tests.
