# Gatekeeper Agents

## Purpose

This repo uses an agent-agnostic, file-first workflow. Agents should read this overview first, then load only the relevant skill files.

## Skill Index

- `gatekeeper-orchestrator`
  - when to use: routing lifecycle commands, phase prechecks, and lock/archive sequencing.
  - file: `skills/gatekeeper-orchestrator/SKILL.md`
- `subagent-coordinator`
  - when to use: bounded subagent dispatch, allowlist checks, barrier joins, and fallback behavior.
  - file: `skills/subagent-coordinator/SKILL.md`

## Global Policy

1. Run gate precheck before `apply`, `verify`, or `lock`.
2. In `strict`, `BLOCKED` is a hard stop.
3. Evidence gaps default to `reopen`.
4. Use vendor-neutral file contracts; treat runtime-specific integrations as adapters.
5. Validate delegated subagent runs with `gatekeeper dispatch-check` and `gatekeeper join-check`.
6. Plan parallel task execution with `gatekeeper worktree-plan` before any worktree creation.

## Prompt Routing

Use this routing when handling slash commands or equivalent natural-language requests.

- `/gatekeeper-onboard`:
  - intent: first-time setup walkthrough.
  - route: bootstrap, create first change, draft criteria, plan tasks, run gates.
- `/gatekeeper-new`:
  - intent: "create/start a change/proposal".
  - route: `gatekeeper new <id>`; if needed derive kebab-case id from user text.
- `/gatekeeper-spec`:
  - intent: draft/refine acceptance criteria and evidence paths.
  - route: edit `specs/<change-id>/acceptance-criteria.md`, then run status/gate checks.
- `/gatekeeper-plan`:
  - intent: create/refine implementation plan.
  - route: edit `specs/<change-id>/tasks.md` from criteria, then run status/gate checks.
- `/gatekeeper-status`:
  - intent: "where am I / what's next".
  - route: `gatekeeper status --enforcement strict` and follow `recommendedNextCommand`.
- `/gatekeeper-continue`:
  - intent: "do the next artifact step".
  - route: run status first; if not blocked, continue one step.
- `/gatekeeper-apply`:
  - intent: run implementation command with apply precheck.
  - route: `gatekeeper apply --enforcement strict -- <command...>`.
- `/gatekeeper-verify`:
  - intent: validate implementation + evidence completeness.
  - route: `gatekeeper verify --enforcement strict`.
- `/gatekeeper-archive`:
  - intent: finalize completed change.
  - route: run strict status/verify then `gatekeeper archive`.

Natural-language equivalents should map to the same routes above. If intent is unclear, run `/gatekeeper-status` first and present the recommended next command.
