package worktrees

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func testPolicy() Policy {
	return Policy{
		Classification: ClassificationPolicy{
			RequiredBeforeParallelDispatch: true,
			Classes:                        []string{"serial", "parallel"},
		},
		Parallel: ParallelPolicy{
			Enabled:            true,
			MaxActiveWorktrees: 3,
			RequireOwner:       true,
			RequireFileClaims:  true,
		},
		Safety: SafetyPolicy{
			AllowSharedFileClaims: false,
			ConflictMode:          "needs-human",
		},
	}
}

func TestPlanBuildsDeterministicWaves(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "serial", Owner: "owner-1", Files: []string{"a.txt"}},
		{ID: "task-b", Class: "parallel", Owner: "owner-2", Files: []string{"b.txt"}, DependsOn: []string{"task-a"}},
		{ID: "task-c", Class: "parallel", Owner: "owner-3", Files: []string{"c.txt"}, DependsOn: []string{"task-a"}},
	}}

	out := Plan(policy, file)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Waves) != 2 {
		t.Fatalf("expected 2 waves, got %d", len(out.Waves))
	}
	if out.Waves[0].Mode != "serial" || out.Waves[0].Tasks[0] != "task-a" {
		t.Fatalf("unexpected first wave: %#v", out.Waves[0])
	}
	if out.Waves[1].Mode != "parallel" || len(out.Waves[1].Tasks) != 2 {
		t.Fatalf("unexpected second wave: %#v", out.Waves[1])
	}
}

func TestPlanBlocksParallelFileConflicts(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"shared.txt"}},
		{ID: "task-b", Class: "parallel", Owner: "owner-2", Files: []string{"shared.txt"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if len(out.Conflicts) == 0 {
		t.Fatalf("expected conflicts, got %#v", out.Conflicts)
	}
}

func TestPlanBlocksMissingOwnerForParallelTask(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Files: []string{"a.txt"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
}

func TestPlanBlocksWhitespaceOnlyFileClaimsForParallelTask(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"   ", "\t"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "missing-file-claims" {
		t.Fatalf("expected missing-file-claims blocker, got %#v", out.BlockerType)
	}
}

func TestPlanBlocksParallelTasksWhenPolicyDisablesParallel(t *testing.T) {
	policy := testPolicy()
	policy.Parallel.Enabled = false
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"a.txt"}},
	}}

	out := Plan(policy, file)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "parallel-disabled" {
		t.Fatalf("expected parallel-disabled blocker, got %#v", out.BlockerType)
	}
}

func TestExecuteDryRunReturnsGitCommands(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"a.txt"}, Branch: "wt/task-a"},
	}}
	plan := Plan(policy, file)
	if plan.Status != "OK" {
		t.Fatalf("expected plan OK, got %s", plan.Status)
	}

	out := Execute(file, plan, "/repo", "main", "/repo/worktrees", false)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s", out.Status)
	}
	if len(out.Operations) != 1 {
		t.Fatalf("expected one operation, got %d", len(out.Operations))
	}
	if out.Operations[0].Command == "" {
		t.Fatal("expected command text")
	}
}

func TestExecuteApplyCreatesWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoRoot := t.TempDir()
	runCmd(t, repoRoot, "git", "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runCmd(t, repoRoot, "git", "add", "README.md")
	runCmd(
		t,
		repoRoot,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "init",
	)

	policy := testPolicy()
	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"README.md"}, Branch: "wt/task-a"},
	}}
	plan := Plan(policy, file)
	if plan.Status != "OK" {
		t.Fatalf("expected plan OK, got %s", plan.Status)
	}

	worktreeRoot := filepath.Join(repoRoot, "tmp-worktrees")
	out := Execute(file, plan, repoRoot, "main", worktreeRoot, true)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Operations) != 1 || !out.Operations[0].Executed {
		t.Fatalf("expected executed operation, got %#v", out.Operations)
	}
	if _, err := os.Stat(filepath.Join(worktreeRoot, "task-a", ".git")); err != nil {
		t.Fatalf("expected worktree to exist: %v", err)
	}
}

func runCmd(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("command failed: %s %v\n%s", name, args, string(out))
	}
}
