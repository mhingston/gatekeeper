package gates

import "testing"

func TestEvidenceHelpers(t *testing.T) {
	if _, ok := asInt(float64(1)); !ok {
		t.Fatal("expected float64 conversion")
	}
	if _, ok := asInt(float32(1)); !ok {
		t.Fatal("expected float32 conversion")
	}
	if _, ok := asInt(int(1)); !ok {
		t.Fatal("expected int conversion")
	}
	if _, ok := asInt(int64(1)); !ok {
		t.Fatal("expected int64 conversion")
	}
	if _, ok := asInt("1"); ok {
		t.Fatal("expected string conversion to fail")
	}
	if _, ok := asInt(float64(1.2)); ok {
		t.Fatal("expected non-integer float conversion to fail")
	}

	issues := []Issue{
		{Path: "b", Code: "B", Message: "b"},
		{Path: "a", Code: "B", Message: "b"},
		{Path: "a", Code: "A", Message: "a"},
	}
	sortIssues(issues)
	if issues[0].Path != "a" || issues[0].Code != "A" {
		t.Fatalf("expected sorted issues, got %#v", issues)
	}

	if !contains([]string{"a", "b"}, "a") {
		t.Fatal("expected contains true")
	}
	if contains([]string{"a", "b"}, "c") {
		t.Fatal("expected contains false")
	}
}

func TestValidateBehaviorChangeEvidenceBranches(t *testing.T) {
	issues := []Issue{}
	validateBehaviorChangeEvidence(map[string]any{}, "verification/tdd-evidence.json", &issues)
	if len(issues) == 0 {
		t.Fatal("expected redRun issue")
	}

	issues = []Issue{}
	validateBehaviorChangeEvidence(map[string]any{
		"redRun": map[string]any{"exitCode": 1},
	}, "verification/tdd-evidence.json", &issues)
	if len(issues) == 0 {
		t.Fatal("expected greenRun issue")
	}

	issues = []Issue{}
	validateBehaviorChangeEvidence(map[string]any{
		"redRun":   map[string]any{"exitCode": float64(0)},
		"greenRun": map[string]any{"exitCode": float64(1)},
	}, "verification/tdd-evidence.json", &issues)
	if len(issues) < 2 {
		t.Fatalf("expected multiple exit code issues, got %#v", issues)
	}

	issues = []Issue{}
	validateBehaviorChangeEvidence(map[string]any{
		"criteriaRefs": []any{"AC-001"},
		"redRun":       map[string]any{"exitCode": float64(1)},
		"greenRun":     map[string]any{"exitCode": float64(0)},
		"testDelta":    map[string]any{"added": 1},
	}, "verification/tdd-evidence.json", &issues)
	if len(issues) != 0 {
		t.Fatalf("expected no issues with valid criteria refs, got %#v", issues)
	}

	issues = []Issue{}
	validateBehaviorChangeEvidence(map[string]any{
		"criteriaRefs": []any{"AC-001"},
		"redRun":       map[string]any{},
		"greenRun":     map[string]any{},
	}, "verification/tdd-evidence.json", &issues)
	if len(issues) < 2 {
		t.Fatalf("expected missing exit code issues, got %#v", issues)
	}

	issues = []Issue{}
	validateBehaviorChangeEvidence(map[string]any{
		"criteriaRefs": []any{"AC-001"},
		"redRun":       map[string]any{"exitCode": float64(1.2)},
		"greenRun":     map[string]any{"exitCode": float64(0.4)},
	}, "verification/tdd-evidence.json", &issues)
	if len(issues) < 2 {
		t.Fatalf("expected non-integer exit code issues, got %#v", issues)
	}
}

func TestValidateChangeIdentifier(t *testing.T) {
	issues := []Issue{}
	validateChangeIdentifier(nil, &issues)
	if len(issues) != 0 {
		t.Fatalf("expected no issues for nil change file, got %#v", issues)
	}

	issues = []Issue{}
	validateChangeIdentifier(map[string]any{}, &issues)
	if len(issues) == 0 {
		t.Fatal("expected missing change id issue")
	}

	issues = []Issue{}
	validateChangeIdentifier(map[string]any{"change": "Bad_ID"}, &issues)
	if len(issues) == 0 {
		t.Fatal("expected kebab-case issue")
	}

	issues = []Issue{}
	validateChangeIdentifier(map[string]any{"change": "good-id"}, &issues)
	if len(issues) != 0 {
		t.Fatalf("expected no issues for valid id, got %#v", issues)
	}
}
