# Gatekeeper Continue

Purpose: advance exactly one next-ready artifact in dependency order.

Instructions:

1. Run status first:

```bash
gatekeeper status --enforcement strict
```

2. If status is `BLOCKED`, stop and return blockers.
3. If `continue.nextReadyArtifact` exists, run:

```bash
gatekeeper continue
```

4. Return the updated artifact status list.
5. Suggest the next command from a fresh `gatekeeper status`.

Rules:

- Never create artifacts out of order.
- Respect strict mode blocking.
- Use `--change-id <id>` when user targets a specific change.
