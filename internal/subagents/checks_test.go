package subagents

import "testing"

func testPolicy() Policy {
	return Policy{
		Allowlist: map[string]AllowlistDef{
			"verify": {AllowedSubagents: []string{"reviewer", "reliability-reviewer"}},
			"apply":  {AllowedSubagents: []string{"implementer"}},
		},
		Parallelism: ParallelismPolicy{
			MaxFanOut:           4,
			MaxDelegationDepth:  2,
			BarrierJoinRequired: true,
			ConflictClasses:     []string{"mergeable", "needs-human", "rerun"},
		},
		Fallback: FallbackPolicy{
			Mode:                  "single-agent",
			Trigger:               []string{"subagent-unavailable", "permission-denied", "dispatch-timeout"},
			RetriesBeforeFallback: 1,
		},
	}
}

func testRegistry() Registry {
	return Registry{
		Roles: map[string]RoleDef{
			"reviewer": {
				AllowedTools:   []string{"read", "test", "validate"},
				ForbiddenTools: []string{"write_code"},
			},
			"implementer": {
				AllowedTools:   []string{"read", "write_code"},
				ForbiddenTools: []string{"lock"},
			},
		},
	}
}

func TestDispatchCheckBlocksRoleOutsidePhaseAllowlist(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "implementer", []string{"read"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "phase-allowlist" {
		t.Fatalf("unexpected blocker: %#v", out.BlockerType)
	}
}

func TestDispatchCheckBlocksForbiddenTool(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"write_code"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "forbidden-tool" {
		t.Fatalf("unexpected blocker: %#v", out.BlockerType)
	}
}

func TestDispatchCheckPassesForAllowedRoleAndTools(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read", "test"}, 2, 1)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
}

func TestJoinCheckBlocksWhenBarrierNotReached(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: false,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "mergeable"}},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "barrier-not-reached" {
		t.Fatalf("unexpected blocker: %#v", out.BlockerType)
	}
}

func TestJoinCheckClassifiesNeedsHumanAsBlocked(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "needs-human"}},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.JoinDecision != "needs-human" {
		t.Fatalf("expected needs-human decision, got %s", out.JoinDecision)
	}
}

func TestJoinCheckPassesWhenAllMergeable(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results: []JoinResult{
			{Role: "reviewer", Status: "OK", ConflictClass: "mergeable"},
			{Role: "reliability-reviewer", Status: "OK", ConflictClass: "mergeable"},
		},
	})
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s", out.Status)
	}
	if out.JoinDecision != "mergeable" {
		t.Fatalf("expected mergeable decision, got %s", out.JoinDecision)
	}
}

func TestDispatchCheckWithFallback(t *testing.T) {
	outWarn := DispatchCheckWithFallback(
		testPolicy(),
		testRegistry(),
		"verify",
		"reviewer",
		[]string{"read"},
		1,
		1,
		"subagent-unavailable",
		1,
	)
	if outWarn.Status != "WARN" {
		t.Fatalf("expected WARN fallback, got %s", outWarn.Status)
	}
	if !outWarn.FallbackActivated || outWarn.ExecutionMode != "single-agent" {
		t.Fatalf("expected single-agent fallback, got %#v", outWarn)
	}

	outRetry := DispatchCheckWithFallback(
		testPolicy(),
		testRegistry(),
		"verify",
		"reviewer",
		[]string{"read"},
		1,
		1,
		"subagent-unavailable",
		0,
	)
	if outRetry.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED before retry threshold, got %s", outRetry.Status)
	}

	outUnsupported := DispatchCheckWithFallback(
		testPolicy(),
		testRegistry(),
		"verify",
		"reviewer",
		[]string{"read"},
		1,
		1,
		"unexpected-failure",
		1,
	)
	if outUnsupported.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED unsupported reason, got %s", outUnsupported.Status)
	}
}

func TestDispatchCheckUnknownActionsCanWarnInSingleAgentMode(t *testing.T) {
	policy := testPolicy()
	policy.Enforcement = EnforcementPolicy{
		Level:                 "warn",
		FailClosed:            false,
		UnknownSubagentAction: "warn",
		UnknownToolAction:     "warn",
	}

	unknownRole := DispatchCheck(policy, testRegistry(), "verify", "unknown", []string{"read"}, 1, 1)
	if unknownRole.Status != "WARN" {
		t.Fatalf("expected WARN for unknown role, got %s", unknownRole.Status)
	}
	if !unknownRole.FallbackActivated || unknownRole.ExecutionMode != "single-agent" {
		t.Fatalf("expected single-agent fallback for unknown role, got %#v", unknownRole)
	}

	disallowedTool := DispatchCheck(policy, testRegistry(), "verify", "reviewer", []string{"merge"}, 1, 1)
	if disallowedTool.Status != "WARN" {
		t.Fatalf("expected WARN for disallowed tool, got %s", disallowedTool.Status)
	}
	if !disallowedTool.FallbackActivated || disallowedTool.ExecutionMode != "single-agent" {
		t.Fatalf("expected single-agent fallback for disallowed tool, got %#v", disallowedTool)
	}
}

func TestDispatchCheckUnknownActionsRespectFailClosed(t *testing.T) {
	policy := testPolicy()
	policy.Enforcement = EnforcementPolicy{
		Level:                 "warn",
		FailClosed:            true,
		UnknownSubagentAction: "warn",
		UnknownToolAction:     "warn",
	}

	out := DispatchCheck(policy, testRegistry(), "verify", "unknown", []string{"read"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED with fail_closed=true, got %s", out.Status)
	}
}

func TestDispatchCheckUnknownActionsFailClosedInStrictLevel(t *testing.T) {
	policy := testPolicy()
	policy.Enforcement = EnforcementPolicy{
		Level:                 "strict",
		FailClosed:            false,
		UnknownSubagentAction: "warn",
		UnknownToolAction:     "warn",
	}

	outRole := DispatchCheck(policy, testRegistry(), "verify", "unknown", []string{"read"}, 1, 1)
	if outRole.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for unknown role in strict level, got %s", outRole.Status)
	}

	outTool := DispatchCheck(policy, testRegistry(), "verify", "reviewer", []string{"merge"}, 1, 1)
	if outTool.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for unknown tool in strict level, got %s", outTool.Status)
	}
}
