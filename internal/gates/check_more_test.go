package gates

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateAndGateInvalidInputs(t *testing.T) {
	dir := t.TempDir()

	v := Validate(dir, "bad-phase", "strict", "")
	if v.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for invalid phase, got %s", v.Status)
	}

	v2 := Validate(dir, "verify", "bad", "")
	if v2.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for invalid enforcement, got %s", v2.Status)
	}

	g := GateCheck(dir, "bad-phase", "strict", "")
	if g.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED gate invalid phase, got %s", g.Status)
	}

	g2 := GateCheck(dir, "apply", "bad", "")
	if g2.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED gate invalid enforcement, got %s", g2.Status)
	}
}

func TestGateCheckWarnModesAndPolicyLoadFailure(t *testing.T) {
	dir := t.TempDir()

	gPolicyFail := GateCheck(dir, "verify", "strict", filepath.Join(dir, "missing.json"))
	if gPolicyFail.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for missing policy, got %s", gPolicyFail.Status)
	}

	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "warn",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeText(t, filepath.Join(dir, "acceptance-criteria.md"), "# ac")
	writeText(t, filepath.Join(dir, "tasks.md"), "# tasks")

	warnMissing := GateCheck(dir, "verify", "warn", "")
	if warnMissing.Status != "WARN" {
		t.Fatalf("expected WARN for missing prereqs, got %s", warnMissing.Status)
	}

	writeJSON(t, filepath.Join(dir, "verification", "criteria-results.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})
	writeFile(t, filepath.Join(dir, "verification", "tdd-evidence.json"), "{bad-json")

	warnInvalidEvidence := GateCheck(dir, "verify", "warn", "")
	if warnInvalidEvidence.Status != "WARN" {
		t.Fatalf("expected WARN for invalid evidence, got %s", warnInvalidEvidence.Status)
	}
}

func TestGateCheckLockWarnAndApplyOK(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "warn",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeText(t, filepath.Join(dir, "acceptance-criteria.md"), "# ac")
	writeText(t, filepath.Join(dir, "tasks.md"), "# tasks")

	applyOK := GateCheck(dir, "apply", "strict", "")
	if applyOK.Status != "OK" {
		t.Fatalf("expected apply OK, got %s", applyOK.Status)
	}

	writeJSON(t, filepath.Join(dir, "verification", "criteria-results.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})
	writeText(t, filepath.Join(dir, "verification", "tdd-evidence.json"), "{bad-json")

	lockWarn := GateCheck(dir, "lock", "warn", "")
	if lockWarn.Status != "WARN" {
		t.Fatalf("expected WARN for lock invalid evidence, got %s", lockWarn.Status)
	}
}

func TestReadLockConfidenceAndHelpers(t *testing.T) {
	dir := t.TempDir()
	policy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}

	if got := readLockConfidence(dir, policy); got != "low" {
		t.Fatalf("expected low missing file, got %s", got)
	}

	if err := os.MkdirAll(filepath.Join(dir, "verification"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(dir, "verification", "criteria-results.json"), "{bad-json")
	if got := readLockConfidence(dir, policy); got != "low" {
		t.Fatalf("expected low invalid json, got %s", got)
	}

	writeJSON(t, filepath.Join(dir, "verification", "criteria-results.json"), map[string]any{"summary": map[string]any{"confidence_score": 0.95}})
	if got := readLockConfidence(dir, policy); got != "high" {
		t.Fatalf("expected high from score, got %s", got)
	}

	if normalizedPhase("bad", policy) != "verify" {
		t.Fatal("expected normalized phase verify")
	}
	if normalizedEnforcement("bad") != "strict" {
		t.Fatal("expected normalized enforcement strict")
	}
	joined := joinIssueMessages([]Issue{{Message: "a"}, {Message: "b"}})
	if joined != "a; b" {
		t.Fatalf("unexpected joined message: %s", joined)
	}
}

func TestValidateApplyPhaseUsesApplyPrerequisitesOnly(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeText(t, filepath.Join(dir, "acceptance-criteria.md"), "# ac")
	writeText(t, filepath.Join(dir, "tasks.md"), "# tasks")

	out := Validate(dir, "apply", "strict", "")
	if out.Status != "OK" {
		t.Fatalf("expected apply validate OK, got %s (%#v)", out.Status, out.Errors)
	}
	if len(out.Errors) != 0 {
		t.Fatalf("expected no apply validation errors, got %#v", out.Errors)
	}

	if err := os.Remove(filepath.Join(dir, "tasks.md")); err != nil {
		t.Fatalf("remove tasks.md: %v", err)
	}
	out = Validate(dir, "apply", "strict", "")
	if out.Status != "BLOCKED" {
		t.Fatalf("expected apply validate BLOCKED when tasks.md missing, got %s", out.Status)
	}
	if len(out.Errors) != 1 || out.Errors[0].Path != "tasks.md" {
		t.Fatalf("expected missing tasks.md error, got %#v", out.Errors)
	}
}

func TestValidateVerifyDoesNotDuplicateMissingEvidenceErrors(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})

	out := Validate(dir, "verify", "strict", "")
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for missing verify evidence, got %s", out.Status)
	}
	if len(out.Errors) != 2 {
		t.Fatalf("expected exactly two missing evidence issues, got %#v", out.Errors)
	}

	expected := map[string]bool{
		"verification/criteria-results.json": false,
		"verification/tdd-evidence.json":     false,
	}
	for _, issue := range out.Errors {
		if _, ok := expected[issue.Path]; !ok {
			t.Fatalf("unexpected evidence path %q in %#v", issue.Path, out.Errors)
		}
		if issue.Code != "MISSING_EVIDENCE" {
			t.Fatalf("expected MISSING_EVIDENCE only, got %#v", out.Errors)
		}
		if expected[issue.Path] {
			t.Fatalf("duplicate issue for path %q in %#v", issue.Path, out.Errors)
		}
		expected[issue.Path] = true
	}
	for path, seen := range expected {
		if !seen {
			t.Fatalf("missing expected issue for path %q in %#v", path, out.Errors)
		}
	}
}

func TestGateCheckLockUsesCustomCriteriaPathFromPolicy(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeText(t, filepath.Join(dir, "acceptance-criteria.md"), "# ac")
	writeText(t, filepath.Join(dir, "tasks.md"), "# tasks")
	writeJSON(t, filepath.Join(dir, "verification", "custom-criteria.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})
	writeJSON(t, filepath.Join(dir, "verification", "custom-tdd.json"), map[string]any{
		"criteriaRefs": []string{"AC-001"},
		"redRun":       map[string]any{"exitCode": 1},
		"greenRun":     map[string]any{"exitCode": 0},
		"testDelta":    map[string]any{"added": 1},
	})

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/custom-criteria.json","verification/custom-tdd.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/custom-criteria.json","verification/custom-tdd.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	out := GateCheck(dir, "lock", "strict", policyPath)
	if out.Status != "OK" {
		t.Fatalf("expected OK for custom criteria path, got %s (%#v)", out.Status, out.EvidenceErrors)
	}
	if out.LockDecision != "resolved" {
		t.Fatalf("expected resolved lock decision, got %s", out.LockDecision)
	}
}

func TestGateCheckVerifyUsesCustomTDDEvidencePathFromPolicy(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeJSON(t, filepath.Join(dir, "verification", "custom-criteria.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})
	writeJSON(t, filepath.Join(dir, "verification", "custom-tdd.json"), map[string]any{
		"criteriaRefs": []string{"AC-001"},
		"redRun":       map[string]any{"exitCode": 1},
		"greenRun":     map[string]any{"exitCode": 0},
		"testDelta":    map[string]any{"added": 1},
	})

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/custom-criteria.json","verification/custom-tdd.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/custom-criteria.json","verification/custom-tdd.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	out := GateCheck(dir, "verify", "strict", policyPath)
	if out.Status != "OK" {
		t.Fatalf("expected OK for custom tdd evidence path, got %s (%#v)", out.Status, out.EvidenceErrors)
	}
}

func TestGateCheckVerifyUsesVerifyPhaseEvidenceRequirementsOnly(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeJSON(t, filepath.Join(dir, "verification", "verify-criteria.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/verify-criteria.json"],"requires_tdd_evidence":false},"lock":{"required":["verification/lock-criteria.json","verification/lock-tdd.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	out := GateCheck(dir, "verify", "strict", policyPath)
	if out.Status != "OK" {
		t.Fatalf("expected verify OK without lock-only evidence, got %s (%#v)", out.Status, out.EvidenceErrors)
	}
}

func TestValidateVerifyUsesVerifyPhaseEvidenceRequirementsOnly(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeJSON(t, filepath.Join(dir, "verification", "verify-criteria.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/verify-criteria.json"],"requires_tdd_evidence":false},"lock":{"required":["verification/lock-criteria.json","verification/lock-tdd.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	out := Validate(dir, "verify", "strict", policyPath)
	if out.Status != "OK" {
		t.Fatalf("expected verify validation OK without lock-only evidence, got %s (%#v)", out.Status, out.Errors)
	}
}

func TestEvaluateLockDecisionBlocksWhenLockPrerequisitesAreMissing(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, ".change.json"), map[string]any{
		"change":           "fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeJSON(t, filepath.Join(dir, "verification", "criteria-results.json"), map[string]any{
		"summary": map[string]any{"consensus_lock_decision": "resolved", "confidence": "high"},
	})
	writeJSON(t, filepath.Join(dir, "verification", "tdd-evidence.json"), map[string]any{
		"criteriaRefs": []string{"AC-001"},
		"redRun":       map[string]any{"exitCode": 1},
		"greenRun":     map[string]any{"exitCode": 0},
		"testDelta":    map[string]any{"added": 1},
	})

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json","verification/security-report.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)
	policy, err := LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}

	out := EvaluateLockDecision(dir, policy)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED when lock prerequisites are missing, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "missing-prerequisites" {
		t.Fatalf("expected missing-prerequisites blocker, got %#v", out.BlockerType)
	}
	if len(out.EvidenceErrors) != 1 || out.EvidenceErrors[0].Path != "verification/security-report.json" {
		t.Fatalf("expected missing security-report evidence error, got %#v", out.EvidenceErrors)
	}
}

func TestEvaluateLockDecisionUsesPolicyDefaultDecisionWhenConfidenceIsLow(t *testing.T) {
	dir := t.TempDir()
	makeBehaviorChangeFixture(t, dir, "low", 0)

	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"resolved"}}`)
	policy, err := LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}

	out := EvaluateLockDecision(dir, policy)
	if out.Status != "OK" {
		t.Fatalf("expected OK when evidence is valid but low confidence, got %s", out.Status)
	}
	if out.LockDecision != "resolved" {
		t.Fatalf("expected lock decision to use policy default resolved, got %s", out.LockDecision)
	}
}

func TestGateCheckLockWarnPropagatesPolicyDefaultDecision(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "custom-policy.json")
	writeFile(t, policyPath, `{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"resolved"}}`)

	out := GateCheck(dir, "lock", "warn", policyPath)
	if out.Status != "WARN" {
		t.Fatalf("expected WARN for missing lock prerequisites under warn enforcement, got %s", out.Status)
	}
	if out.LockDecision != "resolved" {
		t.Fatalf("expected lock decision to use policy default resolved, got %s", out.LockDecision)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
