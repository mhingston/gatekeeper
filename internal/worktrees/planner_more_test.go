package worktrees

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTaskFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.json")
	if err := os.WriteFile(path, []byte(`{"change":"x","tasks":[{"id":"task-1","class":"serial"}]}`), 0o644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}
	if _, err := LoadTaskFile(path); err != nil {
		t.Fatalf("LoadTaskFile failed: %v", err)
	}
}

func TestLoadTaskFileNormalizesTaskIdentifiers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.json")
	raw := `{
		"change":" demo-change ",
		"tasks":[
			{
				"id":" task-a ",
				"class":" parallel ",
				"owner":" alice ",
				"branch":" wt/task-a ",
				"files":[" src/a.go "],
				"depends_on":[" task-b "]
			}
		]
	}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}

	file, err := LoadTaskFile(path)
	if err != nil {
		t.Fatalf("LoadTaskFile failed: %v", err)
	}
	if file.Change != "demo-change" {
		t.Fatalf("expected trimmed change id, got %q", file.Change)
	}
	if got := file.Tasks[0].ID; got != "task-a" {
		t.Fatalf("expected normalized task id, got %q", got)
	}
	if got := file.Tasks[0].DependsOn[0]; got != "task-b" {
		t.Fatalf("expected normalized dependency id, got %q", got)
	}
	if got := file.Tasks[0].Branch; got != "wt/task-a" {
		t.Fatalf("expected normalized branch, got %q", got)
	}
	if len(file.Tasks[0].Files) != 1 || file.Tasks[0].Files[0] != "src/a.go" {
		t.Fatalf("expected normalized file claims, got %#v", file.Tasks[0].Files)
	}
}

func TestPlanBlocksForInvalidDefinitions(t *testing.T) {
	policy := testPolicy()

	outMissingID := Plan(policy, TaskFile{Tasks: []Task{{Class: "serial", Owner: "a", Files: []string{"a.txt"}}}})
	if outMissingID.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED missing id, got %s", outMissingID.Status)
	}
	if outMissingID.BlockerType == nil || *outMissingID.BlockerType != "invalid-task-id" {
		t.Fatalf("expected invalid-task-id blocker, got %#v", outMissingID.BlockerType)
	}

	outTraversalID := Plan(policy, TaskFile{Tasks: []Task{{ID: "../../../../tmp/escape", Class: "serial", Owner: "a", Files: []string{"a.txt"}}}})
	if outTraversalID.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED traversal id, got %s", outTraversalID.Status)
	}
	if outTraversalID.BlockerType == nil || *outTraversalID.BlockerType != "invalid-task-id" {
		t.Fatalf("expected invalid-task-id blocker for traversal id, got %#v", outTraversalID.BlockerType)
	}

	outDuplicate := Plan(policy, TaskFile{Tasks: []Task{{ID: "t1", Class: "serial", Owner: "a", Files: []string{"a.txt"}}, {ID: "t1", Class: "serial", Owner: "b", Files: []string{"b.txt"}}}})
	if outDuplicate.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED duplicate id, got %s", outDuplicate.Status)
	}

	outBadClass := Plan(policy, TaskFile{Tasks: []Task{{ID: "t2", Class: "weird", Owner: "a", Files: []string{"a.txt"}}}})
	if outBadClass.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED bad class, got %s", outBadClass.Status)
	}

	outMissingClass := Plan(policy, TaskFile{Tasks: []Task{{ID: "t2b", Owner: "a", Files: []string{"a.txt"}}}})
	if outMissingClass.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED missing class, got %s", outMissingClass.Status)
	}
	if outMissingClass.BlockerType == nil || *outMissingClass.BlockerType != "missing-classification" {
		t.Fatalf("expected missing-classification blocker, got %#v", outMissingClass.BlockerType)
	}

	outMissingDep := Plan(policy, TaskFile{Tasks: []Task{{ID: "t3", Class: "serial", Owner: "a", Files: []string{"a.txt"}, DependsOn: []string{"unknown"}}}})
	if outMissingDep.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED missing dependency, got %s", outMissingDep.Status)
	}

	outCycle := Plan(policy, TaskFile{Tasks: []Task{{ID: "a", Class: "serial", Owner: "x", Files: []string{"a"}, DependsOn: []string{"b"}}, {ID: "b", Class: "serial", Owner: "x", Files: []string{"b"}, DependsOn: []string{"a"}}}})
	if outCycle.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED cycle, got %s", outCycle.Status)
	}

	outAbsoluteClaim := Plan(policy, TaskFile{Tasks: []Task{{ID: "t4", Class: "serial", Owner: "a", Files: []string{"/tmp/shared.go"}}}})
	if outAbsoluteClaim.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED absolute file claim, got %s", outAbsoluteClaim.Status)
	}
	if outAbsoluteClaim.BlockerType == nil || *outAbsoluteClaim.BlockerType != "invalid-file-claim" {
		t.Fatalf("expected invalid-file-claim blocker, got %#v", outAbsoluteClaim.BlockerType)
	}

	outTraversalClaim := Plan(policy, TaskFile{Tasks: []Task{{ID: "t5", Class: "serial", Owner: "a", Files: []string{"../outside.go"}}}})
	if outTraversalClaim.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED traversal file claim, got %s", outTraversalClaim.Status)
	}
	if outTraversalClaim.BlockerType == nil || *outTraversalClaim.BlockerType != "invalid-file-claim" {
		t.Fatalf("expected invalid-file-claim blocker for traversal, got %#v", outTraversalClaim.BlockerType)
	}
}

func TestPlanDefaultsClassWhenClassificationIsOptional(t *testing.T) {
	policy := testPolicy()
	policy.Classification.RequiredBeforeParallelDispatch = false
	file := TaskFile{Tasks: []Task{{ID: "t-serial", Owner: "a", Files: []string{"a.txt"}}}}

	out := Plan(policy, file)
	if out.Status != "OK" {
		t.Fatalf("expected OK with optional classification, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Waves) != 1 {
		t.Fatalf("expected one wave, got %d", len(out.Waves))
	}
	if out.Waves[0].Mode != "serial" {
		t.Fatalf("expected default serial wave, got %#v", out.Waves[0])
	}
}

func TestPlanBlocksUnsupportedExecutionClassEvenWhenAllowlisted(t *testing.T) {
	policy := testPolicy()
	policy.Classification.Classes = []string{"serial", "parallel", "custom"}
	file := TaskFile{Tasks: []Task{{ID: "t-custom", Class: "custom", Owner: "a", Files: []string{"a.txt"}}}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for unsupported execution class, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "invalid-class" {
		t.Fatalf("expected invalid-class blocker, got %#v", out.BlockerType)
	}
}

func TestPlanBlocksMaxActiveWorktreesExceeded(t *testing.T) {
	policy := testPolicy()
	policy.Safety.AllowSharedFileClaims = true
	policy.Parallel.MaxActiveWorktrees = 1

	file := TaskFile{Tasks: []Task{
		{ID: "t1", Class: "parallel", Owner: "a", Files: []string{"a"}},
		{ID: "t2", Class: "parallel", Owner: "b", Files: []string{"b"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestPlanBlocksDuplicateParallelBranches(t *testing.T) {
	policy := testPolicy()
	policy.Safety.AllowSharedFileClaims = true

	file := TaskFile{Tasks: []Task{
		{ID: "t1", Class: "parallel", Owner: "a", Branch: "wt/shared", Files: []string{"a"}},
		{ID: "t2", Class: "parallel", Owner: "b", Branch: "wt/shared", Files: []string{"b"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED duplicate branch, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "duplicate-branch" {
		t.Fatalf("expected duplicate-branch blocker, got %#v", out.BlockerType)
	}
}

func TestPlanDetectsConflictsForEquivalentNormalizedFileClaims(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-a", Files: []string{"./src/app.go"}},
		{ID: "task-b", Class: "parallel", Owner: "owner-b", Files: []string{"src/./app.go"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED for normalized file-claim conflict, got %s", out.Status)
	}
	if len(out.Conflicts) != 1 {
		t.Fatalf("expected exactly one normalized conflict, got %#v", out.Conflicts)
	}
	if out.Conflicts[0].File != "src/app.go" {
		t.Fatalf("expected normalized conflict file src/app.go, got %#v", out.Conflicts[0])
	}
}

func TestExecuteBlockedBranches(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "t1", Class: "parallel", Owner: "a", Files: []string{"a"}}}}

	blockedPlan := PlanOutput{Status: "BLOCKED"}
	outBlocked := Execute(file, blockedPlan, ".", "main", t.TempDir(), false)
	if outBlocked.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED invalid plan, got %s", outBlocked.Status)
	}

	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"t1"}}}}
	root := t.TempDir()
	path := filepath.Join(root, "t1")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir path: %v", err)
	}
	outPathExists := Execute(file, plan, ".", "main", root, true)
	if outPathExists.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED path exists, got %s", outPathExists.Status)
	}
}
