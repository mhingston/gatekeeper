package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReadJSONHelpersAndExemptionBranches(t *testing.T) {
	dir := t.TempDir()
	issues := []Issue{}

	if _, ok := readOptionalJSON(dir, "missing.json", &issues); ok {
		t.Fatal("expected missing optional file to return false")
	}

	writeGateJSON(t, filepath.Join(dir, "ok.json"), map[string]any{"x": 1})
	if _, ok := readOptionalJSON(dir, "ok.json", &issues); !ok {
		t.Fatal("expected optional json read success")
	}

	if _, ok := readRequiredJSON(dir, "missing-required.json", &issues); ok {
		t.Fatal("expected missing required to return false")
	}

	writeFile(t, filepath.Join(dir, "bad.json"), "{bad-json")
	if _, ok := readRequiredJSON(dir, "bad.json", &issues); ok {
		t.Fatal("expected invalid json to fail")
	}

	policy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}

	if validateExemption(nil, policy, &issues) {
		t.Fatal("expected nil change not exempt")
	}
	if validateExemption(map[string]any{"tdd": map[string]any{"required": true}}, policy, &issues) {
		t.Fatal("expected required=true not exempt")
	}

	issues = []Issue{}
	if !validateExemption(map[string]any{"tdd": map[string]any{"required": false}}, policy, &issues) {
		t.Fatal("expected required=false to be exempt flow")
	}
	if len(issues) == 0 {
		t.Fatal("expected missing exemption issue")
	}
}

func TestValidatePolicyLoadFailure(t *testing.T) {
	out := Validate(t.TempDir(), "verify", "strict", filepath.Join(t.TempDir(), "missing-policy.json"))
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for missing policy, got %s", out.Status)
	}
}

func writeGateJSON(t *testing.T, path string, payload map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
