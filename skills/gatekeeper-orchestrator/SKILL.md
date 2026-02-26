---
name: gatekeeper-orchestrator
description: Lifecycle orchestrator for file-first gate workflow with deterministic Go gate checks.
---

# Gatekeeper Orchestrator

## Use When

- A task needs workflow routing (`status/continue/ff/apply/sync/archive`) plus verification gates (`gate-check/validate/lock-evaluate`).
- You need explicit phase gate decisions before progression.
- You need deterministic lock outcome and next-command guidance.

## Workflow

1. Resolve the target change directory and run:
   - `gatekeeper status --change <dir> --enforcement strict`
2. Run phase precheck:
   - `gatekeeper gate-check --change <dir> --phase apply --enforcement strict`
   - `gatekeeper gate-check --change <dir> --phase verify --enforcement strict`
   - `gatekeeper gate-check --change <dir> --phase lock --enforcement strict`
3. If status is `BLOCKED`, stop and return blocker + recommended next command.
4. For implementation execution:
   - `gatekeeper apply --change <dir> --enforcement strict -- <command...>`
5. For verification/lock evidence:
   - `gatekeeper validate --change <dir> --phase verify --enforcement strict`
   - `gatekeeper lock-evaluate --change <dir>`
6. Only archive after lock is `resolved`:
   - `gatekeeper archive --change <dir>`

## Output Contract

Always return:

- command executed
- status (`OK|WARN|BLOCKED`)
- lock decision (`resolved|reopen`)
- blockers and recommended next command
