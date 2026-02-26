package worktrees

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Operation struct {
	TaskID   string `json:"task_id"`
	Branch   string `json:"branch"`
	Path     string `json:"path"`
	Command  string `json:"command"`
	Executed bool   `json:"executed"`
	Error    string `json:"error,omitempty"`
}

type ExecuteOutput struct {
	Status      string      `json:"status"`
	Reason      string      `json:"reason"`
	BlockerType *string     `json:"blockerType"`
	DryRun      bool        `json:"dry_run"`
	Operations  []Operation `json:"operations"`
}

func Execute(taskFile TaskFile, plan PlanOutput, repoRoot, baseBranch, worktreeRoot string, apply bool) ExecuteOutput {
	if plan.Status != "OK" {
		blocker := "invalid-plan"
		return ExecuteOutput{
			Status:      "BLOCKED",
			Reason:      "Cannot execute blocked plan",
			BlockerType: &blocker,
			DryRun:      !apply,
			Operations:  []Operation{},
		}
	}

	tasksByID := map[string]Task{}
	for _, task := range taskFile.Tasks {
		task.ID = strings.TrimSpace(task.ID)
		task.Branch = strings.TrimSpace(task.Branch)
		tasksByID[task.ID] = task
	}

	operations := []Operation{}
	for _, wave := range plan.Waves {
		if wave.Mode != "parallel" {
			continue
		}
		for _, taskID := range wave.Tasks {
			resolvedTaskID := strings.TrimSpace(taskID)
			task, ok := tasksByID[resolvedTaskID]
			if !ok {
				blocker := "invalid-plan"
				return ExecuteOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Plan references unknown task %q", resolvedTaskID),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}
			branch := task.Branch
			if branch == "" {
				branch = fmt.Sprintf("wt/%s", task.ID)
			}
			path, err := resolveTaskWorktreePath(worktreeRoot, task.ID)
			if err != nil {
				blocker := "invalid-task-path"
				return ExecuteOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Invalid worktree path for task %s: %v", task.ID, err),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}
			cmdText := fmt.Sprintf("git -C %s worktree add -b %s %s %s", repoRoot, branch, path, baseBranch)
			operations = append(operations, Operation{
				TaskID:  task.ID,
				Branch:  branch,
				Path:    path,
				Command: cmdText,
			})
		}
	}

	if !apply {
		return ExecuteOutput{
			Status:     "OK",
			Reason:     "Dry-run execution plan generated",
			DryRun:     true,
			Operations: operations,
		}
	}

	for i := range operations {
		op := &operations[i]
		if _, err := os.Stat(op.Path); err == nil {
			op.Error = "target worktree path already exists"
			blocker := "path-exists"
			return ExecuteOutput{
				Status:      "BLOCKED",
				Reason:      fmt.Sprintf("Worktree path already exists: %s", op.Path),
				BlockerType: &blocker,
				DryRun:      false,
				Operations:  operations,
			}
		}

		if err := os.MkdirAll(filepath.Dir(op.Path), 0o755); err != nil {
			op.Error = err.Error()
			blocker := "mkdir-failed"
			return ExecuteOutput{
				Status:      "BLOCKED",
				Reason:      fmt.Sprintf("Failed creating worktree parent directory for %s", op.TaskID),
				BlockerType: &blocker,
				DryRun:      false,
				Operations:  operations,
			}
		}

		cmd := exec.Command("git", "-C", repoRoot, "worktree", "add", "-b", op.Branch, op.Path, baseBranch)
		if out, err := cmd.CombinedOutput(); err != nil {
			op.Error = string(out)
			reason := fmt.Sprintf("Failed creating worktree for %s", op.TaskID)
			if rollbackSummary := rollbackCreatedWorktrees(repoRoot, operations[:i]); rollbackSummary != "" {
				reason = fmt.Sprintf("%s; %s", reason, rollbackSummary)
			}
			blocker := "git-worktree-add-failed"
			return ExecuteOutput{
				Status:      "BLOCKED",
				Reason:      reason,
				BlockerType: &blocker,
				DryRun:      false,
				Operations:  operations,
			}
		}
		op.Executed = true
	}

	return ExecuteOutput{
		Status:     "OK",
		Reason:     "Worktree operations executed",
		DryRun:     false,
		Operations: operations,
	}
}

func rollbackCreatedWorktrees(repoRoot string, operations []Operation) string {
	if len(operations) == 0 {
		return ""
	}

	failures := []string{}
	for i := len(operations) - 1; i >= 0; i-- {
		op := operations[i]
		if !op.Executed {
			continue
		}
		if _, err := os.Stat(op.Path); err == nil {
			if out, err := exec.Command("git", "-C", repoRoot, "worktree", "remove", "--force", op.Path).CombinedOutput(); err != nil {
				failures = append(failures, fmt.Sprintf("unable to remove worktree %s: %s", op.Path, strings.TrimSpace(string(out))))
			}
		}
		if branchExists(repoRoot, op.Branch) {
			if out, err := exec.Command("git", "-C", repoRoot, "branch", "-D", op.Branch).CombinedOutput(); err != nil {
				failures = append(failures, fmt.Sprintf("unable to delete branch %s: %s", op.Branch, strings.TrimSpace(string(out))))
			}
		}
	}

	if len(failures) == 0 {
		return "rolled back previously created worktrees"
	}
	return fmt.Sprintf("rollback incomplete: %s", strings.Join(failures, "; "))
}

func branchExists(repoRoot, branch string) bool {
	cmd := exec.Command("git", "-C", repoRoot, "show-ref", "--verify", "--quiet", fmt.Sprintf("refs/heads/%s", branch))
	return cmd.Run() == nil
}
