# Gatekeeper Apply

Purpose: run implementation commands only after deterministic apply precheck.

Instructions:

1. Run:

```bash
gatekeeper apply --enforcement strict -- <command...>
```

2. If status is `BLOCKED`, stop and surface blockers.
3. If the wrapped command exits non-zero, report the exit code and stderr.
4. After successful apply, run:

```bash
gatekeeper status --enforcement strict
```

5. Recommend next command from status output.

Rules:

- Never run implementation commands before apply precheck.
- In strict mode, `BLOCKED` is a hard stop.
- Preserve command output fields from `gatekeeper apply`.
