# /gatekeeper-onboard

Guide a new user through the Gatekeeper flow end-to-end.

## Workflow

1. Bootstrap repo.

```bash
gatekeeper init
```

2. Create first change.

```bash
gatekeeper new <change-id>
```

3. Author acceptance criteria.
- Use `/gatekeeper-spec` behavior.

4. Plan implementation tasks.
- Use `/gatekeeper-plan` behavior.

5. Check state.

```bash
gatekeeper status --change-id <change-id> --enforcement strict
```

6. Execute implementation through precheck.

```bash
gatekeeper apply --change-id <change-id> --enforcement strict -- <command...>
```

7. Run verify pipeline.

```bash
gatekeeper verify --change-id <change-id> --enforcement strict
```

8. Archive when resolved.

```bash
gatekeeper archive --change-id <change-id>
```

## Rules

- Always show current command and output status (`OK|WARN|BLOCKED`).
- Treat `BLOCKED` in strict mode as a hard stop.
- Use `recommendedNextCommand` from CLI output whenever present.
