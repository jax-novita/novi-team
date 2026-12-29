# nvi — Novita for your team

## Administrator · start with your agent

Give your agent [AGENTS.md](AGENTS.md), your company Team ID, approved download URL, invitees and budgets. Authorize your own account once in the browser. The agent verifies your role, invites colleagues, applies budgets to active members and returns `nvi handoff` instructions. No shared API key.

Use `nvi handoff --release-url https://downloads.example.org/nvi` with your **actual** public HTTPS directory containing both installers, five binaries and SHA256SUMS. Without the flag the command points to GitHub's latest public release. A private or unpublished release is not accessible anonymously. A signed-in maintainer can instead run `gh release download --repo jax-novita/nvi --pattern install.sh --output - | sh` or `gh release download --repo jax-novita/nvi --pattern install.ps1 --output - | Out-String | Invoke-Expression`.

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
3. Run `nvi setup`, then restart Codex and Claude Code. This detects installed clients and runs **one small billable probe** before writing. No client yet? Follow the printed install instruction and rerun setup. Target one explicitly with `nvi setup codex --model MODEL_ID` or `nvi setup claude`.

Credentials and backups in ~/.nvi/ and managed settings in ~/.codex/config.toml or ~/.claude/settings.json are private plaintext (0600 or a Windows user-only ACL). Never share them. `nvi run -- COMMAND` injects credentials into a child process instead. After token rotation, rerun setup and restart clients. Undo with `nvi setup --uninstall`, then `nvi logout`. This does not revoke server keys. Use `nvi quota`, `nvi usage 7d` and `nvi --help` for details.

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

On Windows, run the build in Git Bash and use the absolute installed nvi.exe path for NVI_TEST_BINARY. See [Windows CI](.github/workflows/ci.yml) for PowerShell. NVI_RELEASE_URL takes priority over authenticated gh and anonymous GitHub HTTPS; NVI_VERSION pins a release tag when no URL is set. Every installer checks SHA256SUMS before replacement. Custom gateways accept HTTPS or loopback HTTP. Do not use production for automated tests.
