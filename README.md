# Gatekeeper

Gatekeeper is a file-first CLI for strict change gating.
It keeps workflow state in your repo and returns deterministic JSON decisions (`OK|WARN|BLOCKED`) for apply, verify, and lock/archive flows.

## Install

1. Download the `gatekeeper` binary for your OS/arch from Releases.
2. Put it on your `PATH` (for example `/usr/local/bin/gatekeeper`).
3. Verify:

```bash
gatekeeper --version
```

## Quick Start

```bash
# 1) Initialize Gatekeeper in your repo
gatekeeper init

# 2) Create + track a change and scaffold baseline files
gatekeeper new --change-id my-change

# 3) Check current state and next action
gatekeeper status --enforcement strict

# 4) Run implementation through apply precheck
gatekeeper apply --enforcement strict -- <your-command>

# 5) Run verify pipeline (precheck + validation + lock evaluation)
gatekeeper verify --enforcement strict
```

When lock is `resolved`, archive:

```bash
gatekeeper archive
```

## Concepts

### Enforcement Levels

- **`strict`**: `BLOCKED` exits non-zero. Use for CI/CD gates.
- **`warn`**: Returns `WARN` in JSON but exits zero. Use for local development.
- **`assist`**: Returns guidance without blocking. Use for onboarding.

### Policy

Gatekeeper reads phase requirements from `.gatekeeper/config/gates.json`:

```json
{
  "version": 1,
  "phases": {
    "apply": {
      "required": [".change.json", "acceptance-criteria.md", "tasks.md"],
      "requires_tdd_evidence": false
    },
    "verify": {
      "required": ["verification/criteria-results.json"],
      "requires_tdd_evidence": true
    },
    "lock": {
      "required": ["verification/criteria-results.json"],
      "requires_tdd_evidence": true
    }
  }
}
```

### Lock Decision

The `lockDecision` field indicates change status:

- **`resolved`**: Change verified and ready to ship/archive.
- **`reopen`**: Change requires additional work.

### Output Contract

All commands return JSON with:

| Field | Description |
|-------|-------------|
| `status` | `OK \| WARN \| BLOCKED` |
| `reason` | Human-readable explanation |
| `recommendedNextCommand` | Copy/paste next action |
| `lockDecision` | `resolved \| reopen` (where applicable) |

## What Gets Scaffolded

`gatekeeper init` writes:

- `.gatekeeper/config/gates.json` — Phase requirements
- `.gatekeeper/worktrees/policy.json` — Parallel worktree settings
- `.gatekeeper/prompts/*.md` — AI agent prompts
- `AGENTS.md` — Agent integration guide
- `skills/*/SKILL.md` — Skill definitions

`gatekeeper new --change-id <id>` writes under `specs/<id>/`:

- `.change.json` — Change metadata
- `acceptance-criteria.md` — Definition of done
- `tasks.md` — Implementation tasks
- `workflow/artifacts.json` — Workflow state

## Core Commands

### status

Snapshot of current change state across all phases:

```bash
gatekeeper status --enforcement strict
```

```json
{
  "status": "WARN",
  "change": "my-change",
  "lockDecision": "reopen",
  "gateChecks": {
    "apply": {"status": "OK"},
    "verify": {"status": "WARN", "missingPrerequisites": ["verification/criteria-results.json"]},
    "lock": {"status": "WARN"}
  },
  "recommendedNextCommand": "gatekeeper continue --change \"specs/my-change\""
}
```

### apply

Run a command through apply-phase precheck:

```bash
gatekeeper apply --enforcement strict -- make test
```

Returns the wrapped command's exit code when it runs.

### verify

Single-command verify pipeline:

```bash
gatekeeper verify --enforcement strict
```

Runs precheck + validation + lock evaluation.

### archive

Move resolved change to archive:

```bash
gatekeeper archive
```

Fail-closed by default. Use `--force` to archive blocked changes:

```bash
gatekeeper archive --force
```

### version

Print CLI version:

```bash
gatekeeper version
```

## Change Tracking

```bash
# Create new change
gatekeeper new --change-id <id> [--tdd-required] [--yes]

# Switch to existing change
gatekeeper select --change-id <id> [--scaffold] [--yes]

# Show current change
gatekeeper current
```

## Workflow Commands

```bash
# Advance to next artifact
gatekeeper continue

# Fast-forward workflow
gatekeeper ff
```

## Advanced Commands

### Subagent Coordination

For multi-agent delegation:

```bash
gatekeeper dispatch-check --phase <name> --role <name> --policy <file> --registry <file>
gatekeeper join-check --phase <name> --join-input <file> --policy <file>
```

### Parallel Worktree Flow

For parallel task execution:

```bash
gatekeeper worktree-plan --tasks-file <file> [--policy <file>]
gatekeeper worktree-exec --tasks-file <file> [--apply]
gatekeeper sync --tasks-file <file> [--apply] [--cleanup]
```

### Prompt Installation

Install AI agent prompts:

```bash
gatekeeper init-prompts [--dest <dir>] [--templates-dir <dir>]
```

Includes authoring prompts (`gatekeeper-new/spec/plan/onboard`) and gate prompts (`status/apply/verify/archive`).

## Full Command Reference

```
gate-check [--change <dir> | --change-id <id>] [--specs-root <dir>] --phase <apply|verify|lock> --enforcement <assist|warn|strict> [--config <file>]
validate [--change <dir> | --change-id <id>] [--specs-root <dir>] --phase <apply|verify|lock> --enforcement <assist|warn|strict> [--config <file>]
lock-evaluate [--change <dir> | --change-id <id>] [--specs-root <dir>] [--config <file>]
dispatch-check --phase <name> --role <name> --policy <file> --registry <file> [--tools tool1,tool2] [--fan-out n] [--delegation-depth n] [--failure-reason <code>] [--dispatch-attempts n]
join-check --phase <name> --join-input <file> --policy <file>
worktree-plan --tasks-file <file> [--policy <file>]
worktree-exec --tasks-file <file> [--policy <file>] [--repo-root <dir>] [--base-branch <name>] [--worktree-root <dir>] [--apply]
sync --tasks-file <file> [--policy <file>] [--repo-root <dir>] [--base-branch <name>] [--worktree-root <dir>] [--join-input <file>] [--join-policy <file>] [--join-phase <name>] [--cleanup] [--apply]
apply [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>] [--dry-run] -- <command...>
verify [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>]
status [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>] [--artifacts <file>]
continue [--change <dir> | --change-id <id>] [--specs-root <dir>] [--artifacts <file>]
ff [--change <dir> | --change-id <id>] [--specs-root <dir>] [--artifacts <file>]
archive [--change <dir> | --change-id <id>] [--specs-root <dir>] [--config <file>] [--archive-root <dir>] [--force]
init [--root <dir>] [--dry-run] [--yes]
init-prompts [--dest <dir>] [--templates-dir <dir>] [--dry-run] [--yes]
select --change-id <id> [--specs-root <dir>] [--scaffold] [--tdd-required] [--yes]
new --change-id <id> [--specs-root <dir>] [--tdd-required] [--yes]
current [--specs-root <dir>]
version
```

## Execution Context

Gatekeeper resolves repository root from the current working directory and relevant path flags.
Commands execute from the detected repository root, with path-like flag values rebased automatically.