# /gatekeeper-new

Create a new change and scaffold the initial spec artifacts before implementation.

## Usage

```text
/gatekeeper-new my-change
/gatekeeper-new Add audit logging to billing events
```

## Workflow

1. Determine change id.
- If user gives a natural language phrase, derive kebab-case.
- Validate id format (`^[a-z0-9]+(?:-[a-z0-9]+)*$`).

2. Create and select change.

```bash
gatekeeper new <change-id>
```

3. Read scaffolded files.
- `specs/<change-id>/.change.json`
- `specs/<change-id>/acceptance-criteria.md`
- `specs/<change-id>/tasks.md`

4. Populate `acceptance-criteria.md`.
- Convert user intent into binary, testable criteria.
- Keep IDs stable (`AC-*` and `ANTI-*`).
- Include verification method and expected evidence path.

5. Populate `tasks.md`.
- Add ordered checklist tasks that implement criteria.
- Include explicit testing and evidence tasks.

6. Check apply readiness.

```bash
gatekeeper gate-check --change-id <change-id> --phase apply --enforcement strict
```

7. Return summary.
- Created files
- Criteria count
- Task count
- Recommended next command from CLI output

## Rules

- Do not implement product code in this prompt.
- Do not skip `gate-check`.
- Keep all artifact edits in `specs/<change-id>/`.
