package workflow

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadArtifactFile(t *testing.T) {
	dir := t.TempDir()
	okPath := filepath.Join(dir, "artifacts.json")
	if err := os.WriteFile(okPath, []byte(`{"version":1,"artifacts":[{"id":"define-scope","done":true}]}`), 0o644); err != nil {
		t.Fatalf("write artifact file: %v", err)
	}

	file, err := LoadArtifactFile(okPath)
	if err != nil {
		t.Fatalf("LoadArtifactFile failed: %v", err)
	}
	if len(file.Artifacts) != 1 {
		t.Fatalf("expected one artifact, got %d", len(file.Artifacts))
	}

	emptyPath := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(emptyPath, []byte(`{"version":1,"artifacts":[]}`), 0o644); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	if _, err := LoadArtifactFile(emptyPath); err == nil {
		t.Fatal("expected error for missing artifacts")
	}

	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{bad-json`), 0o644); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	if _, err := LoadArtifactFile(badPath); err == nil {
		t.Fatal("expected parse error")
	}

	if _, err := LoadArtifactFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestDefaultArtifactPath(t *testing.T) {
	got := DefaultArtifactPath("/tmp/change")
	if got != "/tmp/change/workflow/artifacts.json" {
		t.Fatalf("unexpected path: %s", got)
	}
}

func TestContinueSelectsExactlyOneNextReadyArtifact(t *testing.T) {
	file := ArtifactFile{
		Version: 1,
		Artifacts: []Artifact{
			{ID: "define-scope", Done: true},
			{ID: "add-tests", DependsOn: []string{"define-scope"}},
			{ID: "update-docs", DependsOn: []string{"define-scope"}},
			{ID: "ship-change", DependsOn: []string{"add-tests"}},
		},
	}

	out := Continue(file)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
	if out.NextReadyArtifact == nil || *out.NextReadyArtifact != "add-tests" {
		t.Fatalf("expected add-tests, got %#v", out.NextReadyArtifact)
	}
	if len(out.Artifacts) != 4 {
		t.Fatalf("expected status entries for all artifacts, got %d", len(out.Artifacts))
	}
}

func TestContinueBlocksWhenNoReadyArtifactsRemain(t *testing.T) {
	file := ArtifactFile{
		Version: 1,
		Artifacts: []Artifact{
			{ID: "define-scope", Done: true},
		},
	}

	out := Continue(file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "no-ready-artifacts" {
		t.Fatalf("unexpected blocker: %#v", out.BlockerType)
	}
}

func TestFFBuildsDeterministicDependencyOrder(t *testing.T) {
	file := ArtifactFile{
		Version: 1,
		Artifacts: []Artifact{
			{ID: "define-scope"},
			{ID: "add-tests", DependsOn: []string{"define-scope"}},
			{ID: "update-docs", DependsOn: []string{"define-scope"}},
			{ID: "ship-change", DependsOn: []string{"add-tests"}},
		},
	}

	out := FF(file)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
	expected := []string{"define-scope", "add-tests", "update-docs", "ship-change"}
	if len(out.AdvanceOrder) != len(expected) {
		t.Fatalf("expected %d entries, got %d (%#v)", len(expected), len(out.AdvanceOrder), out.AdvanceOrder)
	}
	for i := range expected {
		if out.AdvanceOrder[i] != expected[i] {
			t.Fatalf("unexpected order at %d: got %s want %s", i, out.AdvanceOrder[i], expected[i])
		}
	}
}

func TestWorkflowValidationFailures(t *testing.T) {
	invalidID := Continue(ArtifactFile{Version: 1, Artifacts: []Artifact{{ID: "Bad_ID"}}})
	if invalidID.Status != "BLOCKED" {
		t.Fatalf("expected blocked invalid id, got %s", invalidID.Status)
	}

	duplicateID := Continue(ArtifactFile{Version: 1, Artifacts: []Artifact{{ID: "same-id"}, {ID: "same-id"}}})
	if duplicateID.Status != "BLOCKED" {
		t.Fatalf("expected blocked duplicate id, got %s", duplicateID.Status)
	}

	missingDep := Continue(ArtifactFile{Version: 1, Artifacts: []Artifact{{ID: "task-a", DependsOn: []string{"task-b"}}}})
	if missingDep.Status != "BLOCKED" {
		t.Fatalf("expected blocked missing dependency, got %s", missingDep.Status)
	}

	cycle := Continue(ArtifactFile{Version: 1, Artifacts: []Artifact{
		{ID: "task-a", DependsOn: []string{"task-b"}},
		{ID: "task-b", DependsOn: []string{"task-a"}},
	}})
	if cycle.Status != "BLOCKED" {
		t.Fatalf("expected blocked cycle, got %s", cycle.Status)
	}
}

func TestFFWithAllDoneHasEmptyAdvanceOrder(t *testing.T) {
	file := ArtifactFile{Version: 1, Artifacts: []Artifact{
		{ID: "define-scope", Done: true},
		{ID: "add-tests", DependsOn: []string{"define-scope"}, Done: true},
	}}
	out := FF(file)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s", out.Status)
	}
	if len(out.AdvanceOrder) != 0 {
		t.Fatalf("expected empty advance order, got %#v", out.AdvanceOrder)
	}
}
