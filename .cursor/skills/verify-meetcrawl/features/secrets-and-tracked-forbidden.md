# Secrets and forbidden tracked files

The repository must not track env files, SQLite archives, credential JSON, or obvious secret material in version control.

## Sub-features

- `required-docs-license` — README, SPEC, SECURITY, CONTRIBUTING, LICENSE on disk.
- `forbidden-paths` — no tracked `.env*`, `*.db*`, or OAuth/credential JSON patterns.
- `secret-grep` — git grep finds no AWS/GitHub/Slack key patterns in tracked content.

## How to get to it (user POV)

- Work in a local clone with no extra tracked secrets added for the run.

## Driving it with meetcrawl-verify

Preconditions:

- Doctor completed successfully.

- **Run the hygiene gate.** Run `"$REPO_ROOT/.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify" drive --feature secrets-and-tracked-forbidden`. It runs `scripts/hygiene.sh`, the same script `make check` runs in CI.
- **Proof.** Exit code 0, `drive-<feature-id>.log` shows `hygiene check passed` and `drive ok feature=secrets-and-tracked-forbidden`.
- For secrets anywhere in git history, `make secrets` runs gitleaks.

## Gotchas

- `git grep` exit 1 means no matches — that is success.
- Untracked local secrets do not fail this check; only **tracked** paths matter.
