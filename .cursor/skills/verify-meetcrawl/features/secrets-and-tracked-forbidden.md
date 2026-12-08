# Secrets and forbidden tracked files

The repository must not track env files, SQLite archives, credential JSON, or obvious secret material in version control.

## Sub-features

- `required-docs-license` — README, `docs/SPEC.md`, `docs/ISA.md`, SECURITY, CONTRIBUTING, LICENSE, AGENTS.md, RULES.md on disk.
- `forbidden-paths` — no tracked `.env*`, no tracked `.db`, `.db-wal` or `.db-shm` outside `testdata/`, and no token or OAuth/credential JSON.
- `secret-grep` — git grep finds no AWS, GitHub or Slack key patterns and no private-key header in tracked content.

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
