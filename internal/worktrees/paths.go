package worktrees

import (
	"fmt"
	"path/filepath"
	"strings"
)

func resolveTaskWorktreePath(worktreeRoot, taskID string) (string, error) {
	root := strings.TrimSpace(worktreeRoot)
	if root == "" {
		return "", fmt.Errorf("worktree root is required")
	}
	id := strings.TrimSpace(taskID)
	if id == "" {
		return "", fmt.Errorf("task id is required")
	}

	cleanRoot := filepath.Clean(root)
	candidate := filepath.Clean(filepath.Join(cleanRoot, id))
	rel, err := filepath.Rel(cleanRoot, candidate)
	if err != nil {
		return "", fmt.Errorf("unable to resolve worktree path for task %s: %w", id, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("task %s resolves outside worktree root", id)
	}

	return candidate, nil
}
