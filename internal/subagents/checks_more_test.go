package subagents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDispatchCheckBlocksInvalidPhase(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "unknown", "reviewer", []string{"read"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestDispatchCheckBlocksUnknownRole(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "unknown", []string{"read"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestDispatchCheckBlocksNonKebabRole(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "bad_role", []string{"read"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestDispatchCheckBlocksFanoutAndDepth(t *testing.T) {
	outFan := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, 10, 1)
	if outFan.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED fanout, got %s", outFan.Status)
	}

	outDepth := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, 1, 10)
	if outDepth.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED depth, got %s", outDepth.Status)
	}

	outFanZero := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, 0, 1)
	if outFanZero.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED zero fanout, got %s", outFanZero.Status)
	}
	if outFanZero.BlockerType == nil || *outFanZero.BlockerType != "invalid-fanout" {
		t.Fatalf("expected invalid-fanout blocker, got %#v", outFanZero.BlockerType)
	}

	outFanNegative := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, -1, 1)
	if outFanNegative.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED negative fanout, got %s", outFanNegative.Status)
	}
	if outFanNegative.BlockerType == nil || *outFanNegative.BlockerType != "invalid-fanout" {
		t.Fatalf("expected invalid-fanout blocker, got %#v", outFanNegative.BlockerType)
	}

	outDepthZero := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, 1, 0)
	if outDepthZero.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED zero depth, got %s", outDepthZero.Status)
	}
	if outDepthZero.BlockerType == nil || *outDepthZero.BlockerType != "invalid-delegation-depth" {
		t.Fatalf("expected invalid-delegation-depth blocker, got %#v", outDepthZero.BlockerType)
	}

	outDepthNegative := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"read"}, 1, -1)
	if outDepthNegative.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED negative depth, got %s", outDepthNegative.Status)
	}
	if outDepthNegative.BlockerType == nil || *outDepthNegative.BlockerType != "invalid-delegation-depth" {
		t.Fatalf("expected invalid-delegation-depth blocker, got %#v", outDepthNegative.BlockerType)
	}
}

func TestDispatchCheckBlocksDisallowedTool(t *testing.T) {
	out := DispatchCheck(testPolicy(), testRegistry(), "verify", "reviewer", []string{"merge"}, 1, 1)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestJoinCheckBlocksInvalidConflictClassAndRerun(t *testing.T) {
	invalid := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "unknown"}},
	})
	if invalid.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", invalid.Status)
	}

	rerun := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "rerun"}},
	})
	if rerun.Status != "BLOCKED" || rerun.JoinDecision != "rerun" {
		t.Fatalf("expected BLOCKED/rerun, got %s/%s", rerun.Status, rerun.JoinDecision)
	}
}

func TestJoinCheckBlocksMissingResultStatus(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", ConflictClass: "mergeable"}},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "invalid-result-status" {
		t.Fatalf("expected invalid-result-status blocker, got %#v", out.BlockerType)
	}
}

func TestJoinCheckBlocksMissingResults(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "missing-results" {
		t.Fatalf("expected missing-results blocker, got %#v", out.BlockerType)
	}
}

func TestJoinCheckBlocksRoleOutsidePhaseAllowlist(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "implementer", Status: "OK", ConflictClass: "mergeable"}},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "phase-allowlist" {
		t.Fatalf("expected phase-allowlist blocker, got %#v", out.BlockerType)
	}
}

func TestJoinCheckBlocksInvalidPhase(t *testing.T) {
	outMissing := JoinCheck(testPolicy(), "", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "mergeable"}},
	})
	if outMissing.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", outMissing.Status)
	}
	if outMissing.BlockerType == nil || *outMissing.BlockerType != "invalid-phase" {
		t.Fatalf("expected invalid-phase blocker, got %#v", outMissing.BlockerType)
	}

	outUnknown := JoinCheck(testPolicy(), "unknown-phase", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "OK", ConflictClass: "mergeable"}},
	})
	if outUnknown.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", outUnknown.Status)
	}
	if outUnknown.BlockerType == nil || *outUnknown.BlockerType != "invalid-phase" {
		t.Fatalf("expected invalid-phase blocker, got %#v", outUnknown.BlockerType)
	}
}

func TestJoinCheckBlocksNonOKResultStatus(t *testing.T) {
	out := JoinCheck(testPolicy(), "verify", JoinInput{
		BarrierReached: true,
		Results:        []JoinResult{{Role: "reviewer", Status: "BLOCKED", ConflictClass: "mergeable"}},
	})
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "subagent-result-status" {
		t.Fatalf("expected subagent-result-status blocker, got %#v", out.BlockerType)
	}
}

func TestLoadJoinInput(t *testing.T) {
	dir := t.TempDir()
	okPath := filepath.Join(dir, "join.json")
	if err := os.WriteFile(okPath, []byte(`{"barrier_reached":true,"results":[{"role":"reviewer","status":"OK","conflict_class":"mergeable"}]}`), 0o644); err != nil {
		t.Fatalf("write join file: %v", err)
	}
	if _, err := LoadJoinInput(okPath); err != nil {
		t.Fatalf("LoadJoinInput failed: %v", err)
	}

	badPath := filepath.Join(dir, "bad-join.json")
	if err := os.WriteFile(badPath, []byte(`{bad-json`), 0o644); err != nil {
		t.Fatalf("write bad join file: %v", err)
	}
	if _, err := LoadJoinInput(badPath); err == nil {
		t.Fatal("expected invalid json error")
	}
}
