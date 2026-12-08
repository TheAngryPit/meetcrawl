# meetcrawl verification map

This directory is the maintained source for verifying meetcrawl. Recipes drive the built binary on synthetic fixtures, the headless proof in [docs/SPEC.md](../../../../docs/SPEC.md) section 9, and the repo gates.

## Baseline preconditions

- Run from the repository root with a clean git view of tracked files.
- Export `RUN_ID` and `EVIDENCE_DIR` per [SKILL.md](../SKILL.md) Launch.
- Run `meetcrawl-verify doctor` and require a recorded `docs/SPEC.md` hash under `$EVIDENCE_DIR/spec.sha256`.
- Do not modify `docs/SPEC.md` during a verification run.

## Driving conventions

- Use `.cursor/skills/verify-meetcrawl/bin/meetcrawl-verify` for doctor, drive, and cleanup.
- One Drive step maps to one feature ID unless the feature file says otherwise.
- Log output is tee'd to `$EVIDENCE_DIR/doctor.log` and `$EVIDENCE_DIR/drive-<feature-id>.log`.

## Proof and skip reporting

- Repo checks call the same scripts CI runs (`scripts/hygiene.sh`, `make check`, `scripts/proof.sh`). Do not copy their logic into the driver.
- Record feature ID and exit code in `$EVIDENCE_DIR/summary.txt`.

## Feature entry contract

Each feature file uses exactly four H2 sections: `Sub-features`, `How to get to it (user POV)`, `Driving it with meetcrawl-verify`, `Gotchas`.

## Features

- [privacy-rules](./privacy-rules.md) — classes, what MCP hides, settings the index refuses.
- [source-promises](./source-promises.md) — no source writes, no snapshot left, 0700/0600 modes (ISC-1, ISC-2, ISC-5).
- [required-docs-and-ci](./required-docs-and-ci.md) — README, spec, security, contributing, CODEOWNERS, dependabot, check workflow.
- [secrets-and-tracked-forbidden](./secrets-and-tracked-forbidden.md) — CI docs/secret check and forbidden tracked paths.
- [spec-integrity](./spec-integrity.md) — SPEC hash unchanged across the run.
- [phase1-headless-proof](./phase1-headless-proof.md) — section 9 headless proof via `scripts/proof.sh`.
