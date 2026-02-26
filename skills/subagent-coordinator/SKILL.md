---
name: subagent-coordinator
description: Coordinate vendor-neutral subagent dispatch with allowlists, barrier joins, and fallback.
---

# Subagent Coordinator

## Use When

- A phase requires delegated parallel execution.
- Review must include multi-perspective roles.
- File-claim conflicts or join synthesis are needed.

## Required Steps

1. Validate allowed role for current phase from adapter-supplied subagent policy/registry files.
   - Machine check: `gatekeeper dispatch-check --phase <phase> --role <role> --tools <t1,t2> --policy <file> --registry <file>`.
2. Dispatch bounded packets only (goal, constraints, success checks, budget, references).
3. Enforce role-based tool permissions before execution.
4. Join at explicit barrier before downstream phase transition.
   - Machine check: `gatekeeper join-check --phase <phase> --join-input <file> --policy <file>`.
5. Classify join outcomes: `mergeable|needs-human|rerun`.
6. If dispatch fails or unavailable, record fallback event and continue in single-agent mode.

## Guarantees

- Unknown roles/actions are fail-closed in strict mode.
- Parallelism obeys configured fan-out and delegation depth limits.
- Output stays in normalized result contract for every role.
