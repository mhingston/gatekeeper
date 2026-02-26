# Gatekeeper Verify

Purpose: enforce verify-phase checks before lock/archive with one CLI command.

Instructions:

1. Run:

```bash
gatekeeper verify --enforcement strict
```

2. If `BLOCKED`, return blockers and recommended command.
3. Report lock decision (`resolved|reopen`) and next command.

Rules:

- In strict mode, `BLOCKED` is a hard stop.
- Evidence gaps must default to `reopen`.
- Validation is implicit in `gatekeeper verify`; do not run separate validation commands unless debugging.
