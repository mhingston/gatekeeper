package worktrees

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncBlocksWhenSyncPointRequired(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "task-a", Class: "parallel", Owner: "owner-1", Files: []string{"a.txt"}}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"task-a"}}}}

	out := Sync(file, plan, ".", "main", t.TempDir(), false, true, true, false)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "sync-point-required" {
		t.Fatalf("expected sync-point-required blocker, got %#v", out.BlockerType)
	}
}

func TestSyncDryRunBuildsOperations(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "task-a", Class: "parallel", Owner: "owner-1", Branch: "wt/task-a", Files: []string{"a.txt"}}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"task-a"}}}}

	out := Sync(file, plan, "/repo", "main", "/repo/worktrees", false, true, false, false)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Operations) != 4 {
		t.Fatalf("expected 4 operations, got %d", len(out.Operations))
	}
	if out.Operations[0].Kind != "checkout-base" || out.Operations[1].Kind != "merge" {
		t.Fatalf("unexpected operation order: %#v", out.Operations)
	}
}

func TestSyncDryRunNormalizesTaskIDs(t *testing.T) {
	policy := testPolicy()
	file := TaskFile{Tasks: []Task{{ID: " task-a ", Class: "parallel", Owner: "owner-1", Branch: " wt/task-a ", Files: []string{"a.txt"}}}}
	plan := Plan(policy, file)
	if plan.Status != "OK" {
		t.Fatalf("expected plan OK, got %s (%s)", plan.Status, plan.Reason)
	}

	out := Sync(file, plan, "/repo", "main", "/repo/worktrees", false, false, false, false)
	if out.Status != "OK" {
		t.Fatalf("expected sync OK, got %s (%s)", out.Status, out.Reason)
	}
	if len(out.Operations) < 2 {
		t.Fatalf("expected at least checkout and merge operations, got %#v", out.Operations)
	}
	if out.Operations[1].TaskID != "task-a" {
		t.Fatalf("expected normalized operation task id, got %q", out.Operations[1].TaskID)
	}
	if out.Operations[1].Branch != "wt/task-a" {
		t.Fatalf("expected normalized branch, got %q", out.Operations[1].Branch)
	}
}

func TestSyncBlocksTaskPathOutsideWorktreeRoot(t *testing.T) {
	file := TaskFile{Tasks: []Task{{ID: "../../../../tmp/escape", Class: "parallel", Owner: "owner-1", Files: []string{"a.txt"}, Branch: "wt/task-escape"}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{"../../../../tmp/escape"}}}}

	out := Sync(file, plan, ".", "main", t.TempDir(), false, true, false, false)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.BlockerType == nil || *out.BlockerType != "invalid-task-path" {
		t.Fatalf("expected invalid-task-path blocker, got %#v", out.BlockerType)
	}
}

func TestSyncApplyMergesAndCleansUp(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoRoot := t.TempDir()
	runCmd(t, repoRoot, "git", "init", "-b", "main")
	runCmd(t, repoRoot, "git", "config", "user.name", "test")
	runCmd(t, repoRoot, "git", "config", "user.email", "test@example.com")
	runCmd(t, repoRoot, "git", "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte("worktrees/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	runCmd(t, repoRoot, "git", "add", "README.md", ".gitignore")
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

	worktreeRoot := filepath.Join(repoRoot, "worktrees")
	taskID := "task-a"
	branch := "wt/task-a"
	taskPath := filepath.Join(worktreeRoot, taskID)

	runCmd(t, repoRoot, "git", "worktree", "add", "-b", branch, taskPath, "main")
	if err := os.WriteFile(filepath.Join(taskPath, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatalf("write feature file: %v", err)
	}
	runCmd(t, taskPath, "git", "add", "feature.txt")
	runCmd(
		t,
		taskPath,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "feature",
	)

	file := TaskFile{Tasks: []Task{{ID: taskID, Class: "parallel", Owner: "owner-1", Branch: branch, Files: []string{"feature.txt"}}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{taskID}}}}

	out := Sync(file, plan, repoRoot, "main", worktreeRoot, true, true, false, false)
	if out.Status != "OK" {
		t.Fatalf("expected OK, got %s (%s)", out.Status, out.Reason)
	}

	mergedPath := filepath.Join(repoRoot, "feature.txt")
	if _, err := os.Stat(mergedPath); err != nil {
		t.Fatalf("expected merged file in base branch: %v", err)
	}
	if _, err := os.Stat(taskPath); !os.IsNotExist(err) {
		t.Fatalf("expected worktree path removed, err=%v", err)
	}

	branchList := exec.Command("git", "-C", repoRoot, "branch", "--list", branch)
	outBytes, err := branchList.CombinedOutput()
	if err != nil {
		t.Fatalf("git branch --list failed: %v (%s)", err, string(outBytes))
	}
	if strings.TrimSpace(string(outBytes)) != "" {
		t.Fatalf("expected branch deleted, got: %s", string(outBytes))
	}
}

func TestSyncApplyRollsBackMergeStageOnFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoRoot := t.TempDir()
	runCmd(t, repoRoot, "git", "init", "-b", "main")
	runCmd(t, repoRoot, "git", "config", "user.name", "test")
	runCmd(t, repoRoot, "git", "config", "user.email", "test@example.com")
	runCmd(t, repoRoot, "git", "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repoRoot, "shared.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("write shared file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte("worktrees/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	runCmd(t, repoRoot, "git", "add", "shared.txt", ".gitignore")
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

	worktreeRoot := filepath.Join(repoRoot, "worktrees")

	taskAID := "task-a"
	taskABranch := "wt/task-a"
	taskAPath := filepath.Join(worktreeRoot, taskAID)
	runCmd(t, repoRoot, "git", "worktree", "add", "-b", taskABranch, taskAPath, "main")
	if err := os.WriteFile(filepath.Join(taskAPath, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatalf("write task-a file: %v", err)
	}
	runCmd(t, taskAPath, "git", "add", "a.txt")
	runCmd(
		t,
		taskAPath,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "task-a",
	)

	taskBID := "task-b"
	taskBBranch := "wt/task-b"
	taskBPath := filepath.Join(worktreeRoot, taskBID)
	runCmd(t, repoRoot, "git", "worktree", "add", "-b", taskBBranch, taskBPath, "main")
	if err := os.WriteFile(filepath.Join(taskBPath, "shared.txt"), []byte("from task-b\n"), 0o644); err != nil {
		t.Fatalf("write task-b file: %v", err)
	}
	runCmd(t, taskBPath, "git", "add", "shared.txt")
	runCmd(
		t,
		taskBPath,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "task-b",
	)

	// Diverge main after the task worktrees are created so merging task-b conflicts.
	if err := os.WriteFile(filepath.Join(repoRoot, "shared.txt"), []byte("from main\n"), 0o644); err != nil {
		t.Fatalf("write main shared file: %v", err)
	}
	runCmd(t, repoRoot, "git", "add", "shared.txt")
	runCmd(
		t,
		repoRoot,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "main-diverge",
	)

	startHeadCmd := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD")
	startHeadOut, err := startHeadCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rev-parse HEAD failed: %v (%s)", err, string(startHeadOut))
	}
	startHead := strings.TrimSpace(string(startHeadOut))

	file := TaskFile{Tasks: []Task{
		{ID: taskAID, Class: "parallel", Owner: "owner-a", Branch: taskABranch, Files: []string{"a.txt"}},
		{ID: taskBID, Class: "parallel", Owner: "owner-b", Branch: taskBBranch, Files: []string{"shared.txt"}},
	}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{taskAID, taskBID}}}}

	out := Sync(file, plan, repoRoot, "main", worktreeRoot, true, false, false, false)
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if !strings.Contains(out.Reason, "rolled back repository to pre-sync state") {
		t.Fatalf("expected rollback summary in reason, got %q", out.Reason)
	}

	endHeadCmd := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD")
	endHeadOut, err := endHeadCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rev-parse HEAD failed: %v (%s)", err, string(endHeadOut))
	}
	endHead := strings.TrimSpace(string(endHeadOut))
	if endHead != startHead {
		t.Fatalf("expected HEAD %s after rollback, got %s", startHead, endHead)
	}

	if _, err := os.Stat(filepath.Join(repoRoot, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected task-a merge to be rolled back, err=%v", err)
	}
}

func TestSyncApplyReturnsWarnWhenCleanupFailsAfterMerge(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoRoot := t.TempDir()
	runCmd(t, repoRoot, "git", "init", "-b", "main")
	runCmd(t, repoRoot, "git", "config", "user.name", "test")
	runCmd(t, repoRoot, "git", "config", "user.email", "test@example.com")
	runCmd(t, repoRoot, "git", "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte("worktrees/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	runCmd(t, repoRoot, "git", "add", "README.md", ".gitignore")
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

	worktreeRoot := filepath.Join(repoRoot, "worktrees")
	taskID := "task-a"
	branch := "wt/task-a"
	taskPath := filepath.Join(worktreeRoot, taskID)

	runCmd(t, repoRoot, "git", "worktree", "add", "-b", branch, taskPath, "main")
	if err := os.WriteFile(filepath.Join(taskPath, "feature.txt"), []byte("feature\n"), 0o644); err != nil {
		t.Fatalf("write feature file: %v", err)
	}
	runCmd(t, taskPath, "git", "add", "feature.txt")
	runCmd(
		t,
		taskPath,
		"git",
		"-c", "user.name=test",
		"-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false",
		"commit",
		"-m", "feature",
	)

	// Leave untracked content so `git worktree remove` fails during cleanup.
	if err := os.WriteFile(filepath.Join(taskPath, "dirty.tmp"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	file := TaskFile{Tasks: []Task{{ID: taskID, Class: "parallel", Owner: "owner-1", Branch: branch, Files: []string{"feature.txt"}}}}
	plan := PlanOutput{Status: "OK", Waves: []Wave{{Index: 1, Mode: "parallel", Tasks: []string{taskID}}}}

	out := Sync(file, plan, repoRoot, "main", worktreeRoot, true, true, false, false)
	if out.Status != "WARN" {
		t.Fatalf("expected WARN, got %s (%s)", out.Status, out.Reason)
	}
	if !strings.Contains(out.Reason, "cleanup completed with warnings") {
		t.Fatalf("expected cleanup warning reason, got %q", out.Reason)
	}

	if _, err := os.Stat(filepath.Join(repoRoot, "feature.txt")); err != nil {
		t.Fatalf("expected feature to be merged despite cleanup warnings: %v", err)
	}
	if _, err := os.Stat(taskPath); err != nil {
		t.Fatalf("expected worktree path to remain after cleanup failure: %v", err)
	}
}
