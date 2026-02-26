# /gatekeeper-spec

Author or refine `acceptance-criteria.md` so it is testable and gate-ready.

## Usage

```text
/gatekeeper-spec
/gatekeeper-spec my-change
/gatekeeper-spec tighten AC-002 for failure handling
```

## Workflow

1. Resolve target change.
- Prefer explicit id from user.
- Otherwise run:

```bash
gatekeeper current
```

2. Read context.
- `specs/<change-id>/.change.json`
- `specs/<change-id>/acceptance-criteria.md`
- `specs/<change-id>/tasks.md` (if present)

3. Edit criteria.
- Express behavior in binary terms (pass/fail).
- Include positive and negative (`ANTI-*`) outcomes where relevant.
- Keep criteria scoped to user-visible behavior.

4. Align evidence plan.
- Ensure each criterion has a verification method and evidence artifact path.
- Ensure no duplicated IDs.

5. Validate gate impact.

```bash
gatekeeper status --change-id <change-id> --enforcement strict
```

6. Report.
- What changed in criteria
- Any blockers from status output
- Recommended next command

## Rules

- Prefer editing existing IDs over renumbering.
- Do not invent implementation details unless user asked.
- If requirements are ambiguous, ask focused clarifying questions.
