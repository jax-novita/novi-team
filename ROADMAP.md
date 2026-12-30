# novi-team roadmap

The pilot target below is not a release deadline.

## Release transition · open

The repository and CLI source are named `novi-team`. The [v0.2.0 release](https://github.com/jax-novita/novi-team/releases/tag/v0.2.0) still installs `nvi`. Its [CI](https://github.com/jax-novita/novi-team/actions/runs/52535392947) and [release workflow](https://github.com/jax-novita/novi-team/actions/runs/52535392966) passed for the old name, not the renamed binaries. A merge alone does not publish new installers.

- [ ] **Keep instructions paired with their installer.** Until a renamed release is available, follow the [README](README.md) for a source build or a pinned v0.2.0 install. An owner or admin can supply a verified distribution with `novi-team handoff --release-url URL`. The command generates instructions without inspecting the assets. Do not distribute its default output while `latest` still installs `nvi`.
- [ ] **Verify the release.** Check [Ubuntu and Windows CI](.github/workflows/ci.yml) on the rename revision. When a release is authorized, check the [tag workflow](.github/workflows/release.yml) for both installers, five `novi-team-*` binaries, matching `nvi-*` copies for cached installers and all ten entries in `SHA256SUMS`.
- [ ] **Switch the quick start only after a clean install.** Test anonymous HTTPS and authenticated `gh` downloads, plus an older handoff. On a clean PATH, both default handoff installers must produce `novi-team --version` with the expected tag, and the printed login and setup commands must work. On upgrade, preserve the old executable, reuse a valid `~/.nvi` session and verify that uninstall restores managed profiles. Keep existing `NVI_*` variables and `nvi` provider IDs.

## Canada pilot and maintenance handover · target 2027-01-04

Each tester needs their own invitation or active membership, the intended Team ID, a working `novi-team` install path and a supported client. Open the invitation, accept the terms if prompted and join the company team. Use the company Google account for `novi-team login --team TEAM_ID`, confirm the team with `novi-team whoami`, run `novi-team setup` and restart the client.

- [ ] **Tester 1:** install independently, complete first sign-in and setup, and finish a real task in the configured client.
- [ ] **Tester 2:** independently install and complete the same steps on a separate workstation, including a real client task.
- [ ] **Verify both results separately.** Check that each client used the team provider, not a personal default. Check posted usage or ask an authorized admin to confirm the task in Console, allowing for reporting delay. A successful setup probe alone does not count.
- [ ] **Resolve blockers.** Each tester reports the OS, CLI and client versions, failing step and sanitized error. The original author helps diagnose onboarding blockers; the affected tester retries and records the outcome. Keep identities, credentials, invitation and authorization links, and raw configurations out of public reports.
- [ ] **Transfer maintenance.** The incoming maintainer confirms both results, records an owner and next check for any remaining issue, and takes over triage and release coordination.

## Current limits and workarounds

| Behavior | What to do now | What would change it |
| --- | --- | --- |
| The consent page says **Novita Sandbox CLI**. Renaming the executable does not rename the registered OAuth app. | Use the expected company team and verify it in the terminal. A registered `NVI_CLIENT_ID` or `--client-id` selects PKCE. For default browser login, omit these and unset `NVI_API_KEY` and `NVI_SESSION_TOKEN`. | A separate app name needs an OAuth registration change. Verify the displayed name, callback and team identity before updating instructions. |
| Browser login returns no refresh token. `refresh` cannot renew it, and configured clients do not automatically pick up rotated credentials. | Repeat `novi-team login --team TEAM_ID` and `novi-team setup`, then restart clients. Keep any `--no-browser` link on the same machine. | Automatic renewal depends on server support and a way to update clients safely. Verify expiry recovery and preservation of personal settings. |
| Only owners/admins can generate a handoff. Browser OAuth cannot invite or remove members. | Use [Team settings](https://novita.ai/settings/team) or an authorized admin's Console session via `--session -`. Wait for **Active** before setting budgets. | OAuth-only invitations and removals require service support. Verify team, role and roster changes, including rejection of unauthorized requests. |
| A member may get HTTP 403 for detailed `usage`. Even admins see only their own attributed charges in this command. | Use `novi-team quota` for personal usage and allowance. Ask an admin to check Console for details. Billing is asynchronous; budgets are not real-time spending guarantees. | Broader reporting needs an authorized billing API and separate attribution checks. Never infer another member's charges from personal totals. |
| Temporary OAuth keys cannot use `member set --models`. | Apply model policies only to regular key IDs with an authorized non-OAuth login. | Extending policy support requires service enforcement for temporary credentials. |

## Verification still needed

- [ ] **Live sign-in and administration.** With authorized test accounts, verify the default three-step handoff, first-time terms, automatic personal team creation and selection of the company team, browser callback, owner/member identity and access to models. Confirm a wrong team preserves the previous login. In an authorized test team, compare invitations, removal, budget readback and member `quota` after a `usage` 403 with Console. Check revocation separately: local `logout` does not revoke server keys.
- [ ] **Native installers.** Cross-compilation is not a native install test. Record clean install, upgrade, PATH, version and rollback on macOS and Linux (arm64 and amd64) and Windows amd64. Local Windows installer checks covered Git Bash and PowerShell 5.1/7. Recheck the symlink test on a runner that supports it; it skipped on Windows without that privilege.
- [ ] **Real clients.** Automated onboarding uses temporary profiles, a loopback server and a Magpie stub. Test [each supported client](README.md#six-supported-clients) independently: Codex and dsh Responses, Claude Code first launch and Messages, OpenCode and Pi completions, and the real Magpie provider CLI. Record versions, a successful team request and restoration of personal settings after uninstall. Check Pi's selected provider explicitly; it can retain a personal default.

## Feature gaps · not scheduled

- **Handoff validation.** An admin must check the installer manually today. Consider an optional check for mismatched installer and binary names. It should flag a legacy-only release before a new handoff is shared, without sending any team credentials to the distribution host.
- **Consistent messages.** The browser success page, wrong-team and expiry guidance, and member billing errors mix Chinese and English. Agree on a language policy and test that each path gives an actionable next step without exposing credentials or changing exit codes.
- **Distribution checks.** The release publishes checksums, not a separate signature. CI does not run `govulncheck`. Evaluate signing or provenance verification and a dependency scan separately. A verification procedure should reject modified artifacts; a scan should report its database status and findings.
