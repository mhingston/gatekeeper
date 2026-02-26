# Gatekeeper Archive

Purpose: archive only after lock is resolved, unless explicitly forced.

Instructions:

1. Check status:

```bash
gatekeeper status --enforcement strict
```

2. Ensure lock decision is `resolved`.
3. Run archive:

```bash
gatekeeper archive
```

4. If lock is not resolved and user explicitly asks to override, run:

```bash
gatekeeper archive --force
```

5. Return archive destination path and lock decision.

Rules:

- Default behavior is fail-closed (no archive on unresolved lock).
- Use `--force` only with explicit user intent.
- Preserve CLI output fields in your summary.
