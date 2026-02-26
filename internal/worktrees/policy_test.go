package worktrees

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPolicySuccessAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":["serial","parallel"]},"parallel":{"enabled":true,"max_active_worktrees":0,"require_owner":true,"require_file_claims":true,"require_sync_point_before_merge":true},"safety":{"allow_shared_file_claims":false,"conflict_mode":""}}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}

	p, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}
	if p.Parallel.MaxActiveWorktrees != 1 {
		t.Fatalf("expected default max_active_worktrees=1, got %d", p.Parallel.MaxActiveWorktrees)
	}
	if p.Safety.ConflictMode != "needs-human" {
		t.Fatalf("expected default conflict_mode needs-human, got %s", p.Safety.ConflictMode)
	}
}

func TestLoadPolicyRequiresClasses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":[]},"parallel":{"enabled":true,"max_active_worktrees":1},"safety":{"allow_shared_file_claims":false,"conflict_mode":"needs-human"}}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	if _, err := LoadPolicy(path); err == nil {
		t.Fatal("expected error for missing classes")
	}
}

func TestLoadPolicyRejectsUnsupportedClass(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad-class.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":["serial","custom"]},"parallel":{"enabled":true,"max_active_worktrees":1},"safety":{"allow_shared_file_claims":false,"conflict_mode":"needs-human"}}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	if _, err := LoadPolicy(path); err == nil {
		t.Fatal("expected error for unsupported class")
	}
}

func TestIsAllowedClass(t *testing.T) {
	p := Policy{Classification: ClassificationPolicy{Classes: []string{"serial", "parallel"}}}
	if !isAllowedClass(p, "parallel") {
		t.Fatal("expected parallel allowed")
	}
	if isAllowedClass(p, "unknown") {
		t.Fatal("expected unknown not allowed")
	}
}

func TestLoadPolicyUsesDotGatekeeperOnly(t *testing.T) {
	dir := t.TempDir()
	originalCWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	t.Cleanup(func() {
		if chdirErr := os.Chdir(originalCWD); chdirErr != nil {
			t.Fatalf("restore cwd: %v", chdirErr)
		}
	})
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	legacyPath := filepath.Join(dir, "gatekeeper", "worktrees", "policy.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatalf("mkdir legacy policy dir: %v", err)
	}
	if err := os.WriteFile(legacyPath, []byte(`{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":["serial"]},"parallel":{"enabled":true,"max_active_worktrees":1},"safety":{"allow_shared_file_claims":false,"conflict_mode":"needs-human"}}`), 0o644); err != nil {
		t.Fatalf("write legacy policy: %v", err)
	}

	if _, err := LoadPolicy(""); err == nil {
		t.Fatal("expected error when only legacy policy path exists")
	}

	primaryPath := filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")
	if err := os.MkdirAll(filepath.Dir(primaryPath), 0o755); err != nil {
		t.Fatalf("mkdir primary policy dir: %v", err)
	}
	if err := os.WriteFile(primaryPath, []byte(`{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":["serial","parallel"]},"parallel":{"enabled":true,"max_active_worktrees":2},"safety":{"allow_shared_file_claims":false,"conflict_mode":"needs-human"}}`), 0o644); err != nil {
		t.Fatalf("write primary policy: %v", err)
	}

	primaryPolicy, err := LoadPolicy("")
	if err != nil {
		t.Fatalf("LoadPolicy primary failed: %v", err)
	}
	if primaryPolicy.Parallel.MaxActiveWorktrees != 2 {
		t.Fatalf("expected .gatekeeper policy to take precedence, got %#v", primaryPolicy)
	}
}
