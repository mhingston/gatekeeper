# /gatekeeper-plan

Generate or refine `tasks.md` from acceptance criteria and gate evidence needs.

## Usage

```text
/gatekeeper-plan
/gatekeeper-plan my-change
/gatekeeper-plan break tasks into smaller steps
```

## Workflow

1. Resolve target change (`<id>` or `gatekeeper current`).
2. Read:
- `specs/<change-id>/acceptance-criteria.md`
- `specs/<change-id>/tasks.md`
- `specs/<change-id>/.change.json`

3. Build task checklist.
- Map each `AC-*` to one or more concrete tasks.
- Add testing tasks (red/green) where behavior changes.
- Add evidence tasks for `verification/criteria-results.json` and, if required, `verification/tdd-evidence.json`.

4. Sequence tasks.
- Keep dependency order explicit.
- Prefer small, verifiable units.

5. Validate apply readiness.

```bash
gatekeeper gate-check --change-id <change-id> --phase apply --enforcement strict
```

6. Return.
- Updated task list summary
- Coverage mapping (`AC-*` -> task ids)
- Recommended next command

## Rules

- Do not mark tasks complete unless user confirms completion.
- Keep tasks action-oriented and testable.
