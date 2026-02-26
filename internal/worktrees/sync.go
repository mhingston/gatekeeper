package worktrees

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type SyncOperation struct {
	Kind     string `json:"kind"`
	TaskID   string `json:"task_id,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Path     string `json:"path,omitempty"`
	Command  string `json:"command"`
	Executed bool   `json:"executed"`
	Error    string `json:"error,omitempty"`
}

type SyncOutput struct {
	Status      string          `json:"status"`
	Reason      string          `json:"reason"`
	BlockerType *string         `json:"blockerType"`
	DryRun      bool            `json:"dry_run"`
	Operations  []SyncOperation `json:"operations"`
}

func Sync(
	taskFile TaskFile,
	plan PlanOutput,
	repoRoot,
	baseBranch,
	worktreeRoot string,
	apply,
	cleanup,
	syncPointRequired,
	syncPointApproved bool,
) SyncOutput {
	if plan.Status != "OK" {
		blocker := "invalid-plan"
		return SyncOutput{
			Status:      "BLOCKED",
			Reason:      "Cannot sync blocked plan",
			BlockerType: &blocker,
			DryRun:      !apply,
			Operations:  []SyncOperation{},
		}
	}

	if syncPointRequired && !syncPointApproved {
		blocker := "sync-point-required"
		return SyncOutput{
			Status:      "BLOCKED",
			Reason:      "Sync-point approval is required before merge",
			BlockerType: &blocker,
			DryRun:      !apply,
			Operations:  []SyncOperation{},
		}
	}

	tasksByID := map[string]Task{}
	for _, task := range taskFile.Tasks {
		task.ID = strings.TrimSpace(task.ID)
		task.Branch = strings.TrimSpace(task.Branch)
		tasksByID[task.ID] = task
	}

	operations := []SyncOperation{
		{
			Kind:    "checkout-base",
			Command: fmt.Sprintf("git -C %s checkout %s", repoRoot, baseBranch),
		},
	}

	branches := map[string]struct{}{}
	parallelTasks := 0
	type syncTask struct {
		id     string
		branch string
		path   string
	}
	parallel := []syncTask{}
	for _, wave := range plan.Waves {
		if wave.Mode != "parallel" {
			continue
		}
		for _, taskID := range wave.Tasks {
			resolvedTaskID := strings.TrimSpace(taskID)
			task, ok := tasksByID[resolvedTaskID]
			if !ok {
				blocker := "invalid-plan"
				return SyncOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Plan references unknown task %q", resolvedTaskID),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}
			parallelTasks++
			branch := task.Branch
			if branch == "" {
				branch = fmt.Sprintf("wt/%s", task.ID)
			}
			if strings.TrimSpace(branch) == baseBranch {
				blocker := "invalid-branch"
				return SyncOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Task %s cannot sync from base branch %s", task.ID, baseBranch),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}
			if _, ok := branches[branch]; ok {
				blocker := "duplicate-branch"
				return SyncOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Duplicate branch in sync plan: %s", branch),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}
			branches[branch] = struct{}{}

			taskPath, err := resolveTaskWorktreePath(worktreeRoot, task.ID)
			if err != nil {
				blocker := "invalid-task-path"
				return SyncOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Invalid worktree path for task %s: %v", task.ID, err),
					BlockerType: &blocker,
					DryRun:      !apply,
					Operations:  operations,
				}
			}

			parallel = append(parallel, syncTask{
				id:     task.ID,
				branch: branch,
				path:   taskPath,
			})
			operations = append(operations, SyncOperation{
				Kind:    "merge",
				TaskID:  task.ID,
				Branch:  branch,
				Command: fmt.Sprintf("git -C %s merge --no-ff --no-edit %s", repoRoot, branch),
			})
		}
	}
	if cleanup {
		for _, task := range parallel {
			operations = append(operations, SyncOperation{
				Kind:    "remove-worktree",
				TaskID:  task.id,
				Branch:  task.branch,
				Path:    task.path,
				Command: fmt.Sprintf("git -C %s worktree remove %s", repoRoot, task.path),
			})
		}
		for _, task := range parallel {
			operations = append(operations, SyncOperation{
				Kind:    "delete-branch",
				TaskID:  task.id,
				Branch:  task.branch,
				Command: fmt.Sprintf("git -C %s branch -d %s", repoRoot, task.branch),
			})
		}
	}

	if parallelTasks == 0 {
		return SyncOutput{
			Status:     "OK",
			Reason:     "No parallel tasks to sync",
			DryRun:     !apply,
			Operations: operations[:1],
		}
	}

	if !apply {
		return SyncOutput{
			Status:     "OK",
			Reason:     "Dry-run sync plan generated",
			DryRun:     true,
			Operations: operations,
		}
	}

	transaction, err := beginSyncTransaction(repoRoot)
	if err != nil {
		blocker := "transaction-precheck-failed"
		return SyncOutput{
			Status:      "BLOCKED",
			Reason:      fmt.Sprintf("Unable to start transactional sync: %v", err),
			BlockerType: &blocker,
			DryRun:      false,
			Operations:  operations,
		}
	}

	cleanupErrors := []string{}
	for i := range operations {
		op := &operations[i]
		args := syncCommandArgs(op, repoRoot, baseBranch)
		if len(args) == 0 {
			op.Error = "unsupported sync operation"
			blocker := "invalid-operation"
			return SyncOutput{
				Status:      "BLOCKED",
				Reason:      fmt.Sprintf("Unsupported sync operation: %s", op.Kind),
				BlockerType: &blocker,
				DryRun:      false,
				Operations:  operations,
			}
		}

		if op.Kind == "remove-worktree" {
			if _, err := os.Stat(op.Path); os.IsNotExist(err) {
				op.Executed = true
				continue
			}
		}

		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			trimmedOutput := strings.TrimSpace(string(out))
			op.Error = trimmedOutput
			reason := fmt.Sprintf("Failed sync operation %s for task %s", op.Kind, op.TaskID)
			if shouldRollbackSyncOperation(op.Kind) {
				blocker := syncBlockerType(op.Kind)
				rollbackSummary := rollbackSyncTransaction(repoRoot, transaction)
				if rollbackSummary != "" {
					reason = fmt.Sprintf("%s; %s", reason, rollbackSummary)
				}
				return SyncOutput{
					Status:      "BLOCKED",
					Reason:      reason,
					BlockerType: &blocker,
					DryRun:      false,
					Operations:  operations,
				}
			}
			cleanupErrors = append(cleanupErrors, fmt.Sprintf("%s: %s", reason, trimmedOutput))
			continue
		}
		op.Executed = true
	}

	if len(cleanupErrors) > 0 {
		return SyncOutput{
			Status:     "WARN",
			Reason:     fmt.Sprintf("Branches merged to base; cleanup completed with warnings: %s", strings.Join(cleanupErrors, "; ")),
			DryRun:     false,
			Operations: operations,
		}
	}

	return SyncOutput{
		Status:     "OK",
		Reason:     "Branches merged to base and sync operations completed",
		DryRun:     false,
		Operations: operations,
	}
}

func syncCommandArgs(op *SyncOperation, repoRoot, baseBranch string) []string {
	switch op.Kind {
	case "checkout-base":
		return []string{"-C", repoRoot, "checkout", baseBranch}
	case "merge":
		return []string{"-C", repoRoot, "merge", "--no-ff", "--no-edit", op.Branch}
	case "remove-worktree":
		return []string{"-C", repoRoot, "worktree", "remove", op.Path}
	case "delete-branch":
		return []string{"-C", repoRoot, "branch", "-d", op.Branch}
	default:
		return nil
	}
}

func syncBlockerType(kind string) string {
	switch kind {
	case "checkout-base":
		return "checkout-base-failed"
	case "merge":
		return "merge-failed"
	case "remove-worktree":
		return "worktree-remove-failed"
	case "delete-branch":
		return "branch-delete-failed"
	default:
		return "sync-failed"
	}
}

type syncTransaction struct {
	startHead   string
	startBranch string
}

func beginSyncTransaction(repoRoot string) (syncTransaction, error) {
	statusOut, err := exec.Command("git", "-C", repoRoot, "status", "--porcelain").CombinedOutput()
	if err != nil {
		return syncTransaction{}, fmt.Errorf("unable to inspect repository state: %s", strings.TrimSpace(string(statusOut)))
	}
	if strings.TrimSpace(string(statusOut)) != "" {
		return syncTransaction{}, fmt.Errorf("repository must be clean before sync --apply")
	}

	headOut, err := exec.Command("git", "-C", repoRoot, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		return syncTransaction{}, fmt.Errorf("unable to resolve starting HEAD: %s", strings.TrimSpace(string(headOut)))
	}
	branchOut, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--abbrev-ref", "HEAD").CombinedOutput()
	if err != nil {
		return syncTransaction{}, fmt.Errorf("unable to resolve starting branch: %s", strings.TrimSpace(string(branchOut)))
	}

	return syncTransaction{
		startHead:   strings.TrimSpace(string(headOut)),
		startBranch: strings.TrimSpace(string(branchOut)),
	}, nil
}

func shouldRollbackSyncOperation(kind string) bool {
	return kind == "checkout-base" || kind == "merge"
}

func rollbackSyncTransaction(repoRoot string, transaction syncTransaction) string {
	if strings.TrimSpace(transaction.startHead) == "" {
		return "rollback skipped: missing starting HEAD"
	}

	failures := []string{}
	if out, err := exec.Command("git", "-C", repoRoot, "reset", "--hard", transaction.startHead).CombinedOutput(); err != nil {
		failures = append(failures, fmt.Sprintf("reset failed: %s", strings.TrimSpace(string(out))))
	}
	branch := strings.TrimSpace(transaction.startBranch)
	if branch != "" && branch != "HEAD" {
		if out, err := exec.Command("git", "-C", repoRoot, "checkout", branch).CombinedOutput(); err != nil {
			failures = append(failures, fmt.Sprintf("checkout %s failed: %s", branch, strings.TrimSpace(string(out))))
		}
	}

	if len(failures) == 0 {
		return "rolled back repository to pre-sync state"
	}
	return fmt.Sprintf("rollback incomplete: %s", strings.Join(failures, "; "))
}
