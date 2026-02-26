package worktrees

import "testing"

func TestLoadPolicyMissingPath(t *testing.T) {
	if _, err := LoadPolicy("/definitely/missing/policy.json"); err == nil {
		t.Fatal("expected missing policy error")
	}
}

func TestExecuteUsesDefaultBranchNameWhenMissing(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "task-z", Class: "parallel", Owner: "o1", Files: []string{"x"}}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"task-z"}}}}
	out := Execute(file, plan, ".", "main", t.TempDir(), false)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s", out.Status)
	}
	if len(out.Operations) != 1 || out.Operations[0].Branch != "wt/task-z" {
		t.Fatalf("expected default branch wt/task-z, got %#v", out.Operations)
	}
}
