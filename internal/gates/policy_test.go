package gates

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecodePolicyRejectsMissingPhases(t *testing.T) {
	_, err := decodePolicy([]byte(`{"version":1,"phases":{}}`))
	if err == nil {
		t.Fatal("expected error for missing phases")
	}
}

func TestDecodePolicyAppliesDefaults(t *testing.T) {
	policy, err := decodePolicy([]byte(`{"version":1,"phases":{"apply":{"required":[".change.json"],"requires_tdd_evidence":false}},"lock":{}}`))
	if err != nil {
		t.Fatalf("decodePolicy failed: %v", err)
	}
	if policy.Lock.HighConfidenceScoreThreshold != 0.9 {
		t.Fatalf("expected default threshold 0.9, got %v", policy.Lock.HighConfidenceScoreThreshold)
	}
	if policy.Lock.DefaultDecision != "reopen" {
		t.Fatalf("expected default decision reopen, got %s", policy.Lock.DefaultDecision)
	}
	if len(policy.TDDExemptReasons) == 0 {
		t.Fatal("expected default exemption reasons")
	}
}

func TestDecodePolicyRejectsInvalidLockDefaultDecision(t *testing.T) {
	_, err := decodePolicy([]byte(`{"version":1,"phases":{"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"lock":{"default_decision":"foo"}}`))
	if err == nil {
		t.Fatal("expected invalid lock.default_decision error")
	}
}

func TestLoadPolicyFromPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gates.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"phases":{"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"lock":{"high_confidence_score_threshold":0.95,"default_decision":"reopen"},"tdd_exempt_reasons":["docs-only"]}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}

	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}
	if policy.Lock.HighConfidenceScoreThreshold != 0.95 {
		t.Fatalf("expected 0.95, got %v", policy.Lock.HighConfidenceScoreThreshold)
	}
}

func TestLoadPolicyUsesDotGatekeeperOnly(t *testing.T) {
	dir := t.TempDir()
	originalCWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	t.Cleanup(func() {
		if chdirErr := os.Chdir(originalCWD); chdirErr != nil {
			t.Fatalf("restore cwd: %v", chdirErr)
		}
	})
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	legacyPath := filepath.Join(dir, "gatekeeper", "config", "gates.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatalf("mkdir legacy policy dir: %v", err)
	}
	if err := os.WriteFile(legacyPath, []byte(`{"version":1,"phases":{"verify":{"required":["legacy"],"requires_tdd_evidence":true}},"lock":{"high_confidence_score_threshold":0.8,"default_decision":"reopen"},"tdd_exempt_reasons":["docs-only"]}`), 0o644); err != nil {
		t.Fatalf("write legacy policy: %v", err)
	}

	legacyPolicyIgnored, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("LoadPolicy with only legacy path should fall back to embedded default, got error: %v", err)
	}
	if legacyPolicyIgnored.Phases["verify"].Required[0] == "legacy" {
		t.Fatalf("expected legacy path to be ignored, got %#v", legacyPolicyIgnored.Phases["verify"].Required)
	}

	primaryPath := filepath.Join(dir, ".gatekeeper", "config", "gates.json")
	if err := os.MkdirAll(filepath.Dir(primaryPath), 0o755); err != nil {
		t.Fatalf("mkdir primary policy dir: %v", err)
	}
	if err := os.WriteFile(primaryPath, []byte(`{"version":1,"phases":{"verify":{"required":["primary"],"requires_tdd_evidence":true}},"lock":{"high_confidence_score_threshold":0.7,"default_decision":"reopen"},"tdd_exempt_reasons":["docs-only"]}`), 0o644); err != nil {
		t.Fatalf("write primary policy: %v", err)
	}

	primaryPolicy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("LoadPolicy primary failed: %v", err)
	}
	if primaryPolicy.Phases["verify"].Required[0] != "primary" {
		t.Fatalf("expected .gatekeeper policy to take precedence, got %#v", primaryPolicy.Phases["verify"].Required)
	}
}
