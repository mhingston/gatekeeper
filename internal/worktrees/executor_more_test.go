package worktrees

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecuteGitFailureBranch(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "task-1", Class: "parallel", Owner: "o1", Files: []string{"a"}, Branch: "wt/task-1"}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"task-1"}}}}

	root := t.TempDir()
	result := Execute(file, plan, filepath.Join(root, "not-a-repo"), "main", filepath.Join(root, "worktrees"), true)
	if result.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", result.Status)
	}
}

func TestLoadTaskFileError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{bad-json"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := LoadTaskFile(bad); err == nil {
		t.Fatal("expected load task file parse error")
	}
}

func TestExecuteApplyRollsBackEarlierWorktreesOnFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoRoot := t.TempDir()
	runCmd(t, repoRoot, "git", "init", "-b", "main")
	runCmd(t, repoRoot, "git", "config", "user.name", "test")
	runCmd(t, repoRoot, "git", "config", "user.email", "test@example.com")
	runCmd(t, repoRoot, "git", "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("seed\n"), 0o644); err != nil {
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

	// Force the second worktree add to fail due to branch already existing.
	runCmd(t, repoRoot, "git", "branch", "wt/task-b", "main")

	file := TaskFile{Tasks: []Task{
		{ID: "task-a", Class: "parallel", Owner: "o1", Files: []string{"a.txt"}, Branch: "wt/task-a"},
		{ID: "task-b", Class: "parallel", Owner: "o2", Files: []string{"b.txt"}, Branch: "wt/task-b"},
	}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"task-a", "task-b"}}}}
	worktreeRoot := filepath.Join(repoRoot, "tmp-worktrees")

	out := Execute(file, plan, repoRoot, "main", worktreeRoot, true)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if !strings.Contains(out.Reason, "rolled back") {
		t.Fatalf("expected rollback summary in reason, got %q", out.Reason)
	}
	if _, err := os.Stat(filepath.Join(worktreeRoot, "task-a")); !os.IsNotExist(err) {
		t.Fatalf("expected task-a worktree to be removed during rollback, err=%v", err)
	}

	branchList := exec.Command("git", "-C", repoRoot, "branch", "--list", "wt/task-a")
	outBytes, err := branchList.CombinedOutput()
	if err != nil {
		t.Fatalf("git branch --list failed: %v (%s)", err, string(outBytes))
	}
	if strings.TrimSpace(string(outBytes)) != "" {
		t.Fatalf("expected wt/task-a branch deleted by rollback, got %q", strings.TrimSpace(string(outBytes)))
	}
}

func TestExecuteBlocksTaskPathOutsideWorktreeRoot(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "../../../../tmp/escape", Class: "parallel", Owner: "o1", Files: []string{"a"}, Branch: "wt/task-escape"}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"../../../../tmp/escape"}}}}

	out := Execute(file, plan, ".", "main", t.TempDir(), false)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "invalid-task-path" {
		t.Fatalf("expected invalid-task-path blocker, got %#v", out.BlockerType)
	}
}

func TestExecuteDryRunNormalizesTaskIDs(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{{ID: " task-a ", Class: "parallel", Owner: "owner-1", Files: []string{"a.txt"}}}}
	plan := Plan(policy, file)
	if plan.Status != "OK" {
		t.Fatalf("expected plan OK, got %s (%s)", plan.Status, plan.Reason)
	}

	out := Execute(file, plan, "/repo", "main", "/repo/worktrees", false)
	if out.Status != "OK" {
		t.Fatalf("expected execute OK, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Operations) != 1 {
		t.Fatalf("expected one operation, got %d", len(out.Operations))
	}
	if out.Operations[0].TaskID != "task-a" {
		t.Fatalf("expected normalized operation task id, got %q", out.Operations[0].TaskID)
	}
}
