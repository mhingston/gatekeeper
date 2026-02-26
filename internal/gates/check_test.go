package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGateCheckApplyStrictBlockedMissingTasks(t *testing.T) {
	changeDir := t.TempDir()
	writeJSON(t, filepath.Join(changeDir, ".change.json"), map[string]any{
		"change":           "wave-fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeText(t, filepath.Join(changeDir, "acceptance-criteria.md"), "# fixture")

	result := GateCheck(changeDir, "apply", "strict", "")
	if result.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", result.Status)
	}
	if result.BlockerType == nil || *result.BlockerType != "missing-prerequisites" {
		t.Fatalf("unexpected blockerType: %#v", result.BlockerType)
	}
	if len(result.MissingPrerequisites) != 1 || result.MissingPrerequisites[0] != "tasks.md" {
		t.Fatalf("unexpected missing prerequisites: %#v", result.MissingPrerequisites)
	}
	if result.RecommendedNextCommand == nil || !strings.Contains(*result.RecommendedNextCommand, "gatekeeper status") {
		t.Fatalf("expected recommended next command, got %#v", result.RecommendedNextCommand)
	}
}

func TestGateCheckVerifyStrictBlockedWhenTDDEvidenceMissing(t *testing.T) {
	changeDir := t.TempDir()
	writeJSON(t, filepath.Join(changeDir, ".change.json"), map[string]any{
		"change":           "wave-fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})
	writeJSON(t, filepath.Join(changeDir, "verification", "criteria-results.json"), map[string]any{
		"summary": map[string]any{
			"consensus_lock_decision": "resolved",
		},
	})

	result := GateCheck(changeDir, "verify", "strict", "")
	if result.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", result.Status)
	}
	if len(result.MissingPrerequisites) != 1 || result.MissingPrerequisites[0] != "verification/tdd-evidence.json" {
		t.Fatalf("unexpected missing prerequisites: %#v", result.MissingPrerequisites)
	}
}

func TestGateCheckVerifyAllowsValidDocsOnlyExemption(t *testing.T) {
	changeDir := t.TempDir()
	writeJSON(t, filepath.Join(changeDir, ".change.json"), map[string]any{
		"change":           "wave-fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": false,
			"exemption": map[string]any{
				"reasonCode":    "docs-only",
				"justification": "Only docs changed, no behavior impact.",
			},
		},
	})
	writeJSON(t, filepath.Join(changeDir, "verification", "criteria-results.json"), map[string]any{
		"summary": map[string]any{
			"consensus_lock_decision": "resolved",
			"confidence":              "high",
		},
	})

	result := GateCheck(changeDir, "verify", "strict", "")
	if result.Status != "OK" {
		t.Fatalf("expected OK, got %s", result.Status)
	}
	if result.BlockerType != nil {
		t.Fatalf("expected nil blockerType, got %#v", result.BlockerType)
	}
}

func TestEvaluateLockDecisionDefaultsToReopenOnLowConfidence(t *testing.T) {
	changeDir := t.TempDir()
	makeBehaviorChangeFixture(t, changeDir, "low", 0)

	policy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}

	result := EvaluateLockDecision(changeDir, policy)
	if result.Status != "OK" {
		t.Fatalf("expected OK, got %s", result.Status)
	}
	if result.LockDecision != "reopen" {
		t.Fatalf("expected reopen, got %s", result.LockDecision)
	}
}

func TestEvaluateLockDecisionResolvesOnHighConfidenceScore(t *testing.T) {
	changeDir := t.TempDir()
	makeBehaviorChangeFixture(t, changeDir, "", 0.95)

	policy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}

	result := EvaluateLockDecision(changeDir, policy)
	if result.Status != "OK" {
		t.Fatalf("expected OK, got %s", result.Status)
	}
	if result.LockDecision != "resolved" {
		t.Fatalf("expected resolved, got %s", result.LockDecision)
	}
}

func TestValidateBlocksInvalidEnforcementInput(t *testing.T) {
	changeDir := t.TempDir()
	result := Validate(changeDir, "verify", "strcit", "")
	if result.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", result.Status)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("expected one error, got %#v", result.Errors)
	}
	if result.Errors[0].Code != "INVALID_INPUT" {
		t.Fatalf("unexpected error code: %#v", result.Errors)
	}
}

func makeBehaviorChangeFixture(t *testing.T, changeDir, confidence string, confidenceScore float64) {
	t.Helper()
	writeJSON(t, filepath.Join(changeDir, ".change.json"), map[string]any{
		"change":           "wave-fixture",
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd": map[string]any{
			"required": true,
		},
	})

	summary := map[string]any{
		"consensus_lock_decision": "resolved",
	}
	if confidence != "" {
		summary["confidence"] = confidence
	}
	if confidenceScore > 0 {
		summary["confidence_score"] = confidenceScore
	}

	writeJSON(t, filepath.Join(changeDir, "verification", "criteria-results.json"), map[string]any{
		"summary": summary,
	})

	writeJSON(t, filepath.Join(changeDir, "verification", "tdd-evidence.json"), map[string]any{
		"schemaVersion": "1.0.0",
		"change":        "wave-fixture",
		"generatedAt":   "2026-02-26T00:00:00Z",
		"criteriaRefs":  []string{"AC-001"},
		"redRun": map[string]any{
			"command":         "go test ./...",
			"exitCode":        1,
			"failedTestCount": 1,
		},
		"greenRun": map[string]any{
			"command":         "go test ./...",
			"exitCode":        0,
			"passedTestCount": 1,
		},
		"testDelta": map[string]any{
			"added":    1,
			"modified": 0,
		},
	})
}

func writeJSON(t *testing.T, filePath string, payload map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filePath, b, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func writeText(t *testing.T, filePath, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filePath, []byte(value), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
