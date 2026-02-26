# Gatekeeper Status

Purpose: show deterministic workflow state and next action.

Instructions:

1. Resolve the target change (`--change-id`, `--change`, or tracked current change).
2. Run:

```bash
gatekeeper status --enforcement strict
```

3. If output status is `BLOCKED`, stop and surface blockers exactly.
4. If output status is `WARN`, show warnings and suggested next command.
5. If output status is `OK`, show the recommended next command.

Rules:

- Do not infer state from memory; use CLI output only.
- Do not skip blocked checks in strict mode.
- Prefer the command in `recommendedNextCommand`.
