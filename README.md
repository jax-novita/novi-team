# nvi — Novita enterprise CLI

A direct client for the existing Novita gateway. No relay, daemon, cookie extraction or web API-key copy step. State belongs to ~/.nvi/ only; nvi never reads or migrates Novita Connect's novi profile. Go 1.23+.

## Install in one command

The repository is private. After the first release, use an already authenticated GitHub CLI with read access. Run from a trusted terminal. macOS and Linux:

```sh
gh release download --repo jax-novita/nvi --pattern install.sh --output - | sh
```

Windows x64, PowerShell:

```powershell
gh release download --repo jax-novita/nvi --pattern install.ps1 --output - | Out-String | Invoke-Expression
```

Alternatively, serve the script, five binaries and SHA256SUMS from the same approved HTTPS release directory. With NVI_RELEASE_URL set in the environment, run `curl -fsSL "$NVI_RELEASE_URL/install.sh" | sh` or `Invoke-RestMethod "$env:NVI_RELEASE_URL/install.ps1" | Invoke-Expression`. The same variable accepts a local file URL or loopback HTTP for offline verification. Override the default ~/.local/bin with NVI_INSTALL_DIR, or pin a GitHub release tag via NVI_VERSION. Add the directory to PATH, then run `nvi --version`. Checksums are verified before installation; use a trusted source for the checksum file itself.

## First three minutes

1. Accept your invitation. Sign in with Google, select the company team and set NVI_TEAM_ID to the company team ID supplied by your admin. Pass it explicitly with `--team` instead if preferred. Without a pin, the CLI checks for a nonempty team, member and role but cannot distinguish your intended employer from another team.
2. Run `nvi login` when your admin has provided NVI_CLIENT_ID. Approve in the browser. The default callback is http://127.0.0.1:47891/callback; use `--port` only with another registered callback. `--no-browser` prints the authorization URL. The timeout defaults to 120s. Public OAuth compatibility on the legacy gateway is **not yet verified**. PKCE is enabled by default; no credentials are embedded. A legacy client must be explicitly provisioned with NVI_CLIENT_SECRET, including on refresh, before opting out with `--pkce=false`. Never distribute a shared secret with the binary.
3. If OAuth is not provisioned, supply an authorized Console session via NVI_SESSION_TOKEN or pipe it to `nvi login --token -`. This checks the selected team, creates **one new member key** using the signed-in session and verifies its identity before saving. It does not read browser cookies. Re-running this method creates another key. On an uncertain failure, check Key Management before retrying. An existing key can be provided to `nvi login --api-key -` on stdin, or via NVI_API_KEY and `nvi login --method key` in CI. Avoid literal credentials in shell history or argv. Remove temporary login environment variables afterwards.

```sh
nvi whoami --json
nvi models
nvi doctor                  # billable: 2–3 models, one output token requested each
nvi setup codex --model MODEL_ID
nvi setup claude --model MODEL_ID
```

Select models from the catalog that actually support Responses (Codex) or Anthropic Messages (Claude Code). Without --model the first preferred catalog model is used; listing is not a guarantee of protocol access. Restart clients after configuration. `doctor --model ID` tests one; `doctor --all` opts into a billable probe of every model. A 400 is a skipped incompatible probe. Exit codes: 0 complete without failures, 1 gateway or probe failure, 2 expired or wrong identity, 3 arguments/local configuration. Environment warnings print only names. Use `--json` or `--debug` for diagnostics.

## Private state and rollback

Credentials are plaintext in ~/.nvi/credentials.json (0600 on Unix; a protected current-user ACL on Windows). Setup writes a direct Responses provider in ~/.codex/config.toml without changing auth.json, or scoped env entries in ~/.claude/settings.json. Original bytes, which can contain personal secrets, are private in ~/.nvi/backups/. Journals contain hashes rather than tokens. Never publish these files. To restore, use `nvi setup codex --uninstall` or `nvi setup claude --uninstall`. Unedited files return byte-for-byte; later user changes are preserved. A conflicting user value is kept and reported. Damaged config or missing original backup stops the operation rather than overwriting data.

`nvi run -- COMMAND [ARGS...]` provides OPENAI_API_KEY, OPENAI_BASE_URL, ANTHROPIC_AUTH_TOKEN and ANTHROPIC_BASE_URL to that child only. Use a trusted command that reads these variables. CLI access tokens refresh under a process lock; `nvi refresh` rotates explicitly. Neither running processes nor plaintext settings update automatically: rerun setup after credential rotation and restart long-running clients. Uninstall both integrations **before** `nvi logout`. Logout removes local login state, not a server key or a configured client. Have an admin revoke keys in Console for offboarding.

## Usage and administrators

```sh
nvi quota --json
nvi usage today
nvi usage 7d --by model --csv
nvi usage 30d --by key --json
nvi member ls --json
nvi member add developer@example.invalid
nvi member set MEMBER_ID --budget-usd 10.50 --cycle monthly
nvi member set MEMBER_ID --budget-usd 1.00 --cycle one-time
nvi member set MEMBER_ID --cycle unlimited
nvi member set KEY_STRING_ID --models MODEL_A,MODEL_B
nvi member remove MEMBER_ID
```

Usage covers UTC calendar days through now, scoped to the current member, not team totals. Unattributed rows must match the current key ID. LLM input/output use billNum0/1; paid USD uses payAmount/10000. Expect 10–15 minutes of posting lag. Budget JSON uses 10,000 units/USD and unlimited is a type, not a zero allowance. Minimum finite budget is $1.00, exact cents only. Updates are read back. Charging is asynchronous; checks may fail open and revocation may be cached. Model policies target regular key IDs, not OAuth temporary keys. No concurrency flag. If the current credential cannot invite/remove members, use https://novita.ai/settings/team and verify manually. An instruction to use Console is not a successful mutation.

## Offline development and QA

```sh
go vet ./...
go test -race -count=3 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
sh scripts/build.sh 0.1.0-dev
NVI_RELEASE_URL="file://$PWD/dist" NVI_INSTALL_DIR="$PWD/dist/installed" sh scripts/install.sh
NVI_TEST_BINARY="$PWD/dist/installed/nvi" go test -count=1 -v ./internal/cli -run TestBinarySmoke
```

Windows requires a compatible C compiler for race detection; use CC=clang with LLVM-MinGW. Run build.sh under Git Bash; use the Windows executable path in NVI_TEST_BINARY. All test identities are synthetic. TestBinarySmoke uses an isolated HOME and a loopback httptest gateway. The mockserver package supports per-model errors, numbered HTTP faults, disconnects, delayed responses, rotating grants, budget exhaustion and revocation. Integration tests set NVI_GATEWAY to its URL. `--gateway` overrides NVI_GATEWAY at login and binds credentials to the selected origin. No test needs production. A v* tag triggers the release workflow; building locally does not publish.
