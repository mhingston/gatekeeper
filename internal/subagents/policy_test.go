package subagents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPolicySuccessAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policies.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"allowlist":{"verify":{"allowed_subagents":["reviewer"]}},"parallelism":{"enabled":true,"max_fan_out":0,"max_delegation_depth":0,"barrier_join_required":true,"join_policy":"deterministic","conflict_classes":[]}}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}

	p, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy failed: %v", err)
	}
	if p.Parallelism.MaxFanOut != 1 || p.Parallelism.MaxDelegationDepth != 1 {
		t.Fatalf("expected defaults to be applied, got fanout=%d depth=%d", p.Parallelism.MaxFanOut, p.Parallelism.MaxDelegationDepth)
	}
	if len(p.Parallelism.ConflictClasses) == 0 {
		t.Fatal("expected default conflict classes")
	}
	if p.Fallback.Mode != "single-agent" {
		t.Fatalf("expected fallback mode normalization, got %s", p.Fallback.Mode)
	}
}

func TestLoadPolicyRequiresAllowlist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	if _, err := LoadPolicy(""); err == nil {
		t.Fatal("expected error for empty policy path")
	}
	if _, err := LoadPolicy(path); err == nil {
		t.Fatal("expected error for missing allowlist")
	}

	if _, err := LoadPolicy(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected missing file error")
	}

	invalidPath := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalidPath, []byte("{invalid-json"), 0o644); err != nil {
		t.Fatalf("write invalid policy: %v", err)
	}
	if _, err := LoadPolicy(invalidPath); err == nil {
		t.Fatal("expected invalid json error")
	}

	invalidIDs := filepath.Join(dir, "invalid-ids.json")
	if err := os.WriteFile(invalidIDs, []byte(`{"version":1,"allowlist":{"verify":{"allowed_subagents":["bad_role"]}},"parallelism":{"enabled":true,"max_fan_out":1,"max_delegation_depth":1,"barrier_join_required":true,"join_policy":"deterministic","conflict_classes":["mergeable"]}}`), 0o644); err != nil {
		t.Fatalf("write invalid id policy: %v", err)
	}
	if _, err := LoadPolicy(invalidIDs); err == nil {
		t.Fatal("expected invalid kebab-case role error")
	}
}

func TestLoadRegistrySuccessAndError(t *testing.T) {
	dir := t.TempDir()
	okPath := filepath.Join(dir, "registry.json")
	if err := os.WriteFile(okPath, []byte(`{"version":1,"roles":{"reviewer":{"purpose":"p","allowed_tools":["read"],"forbidden_tools":["write_code"]}}}`), 0o644); err != nil {
		t.Fatalf("write registry: %v", err)
	}
	if _, err := LoadRegistry(""); err == nil {
		t.Fatal("expected error for empty registry path")
	}
	if _, err := LoadRegistry(okPath); err != nil {
		t.Fatalf("LoadRegistry failed: %v", err)
	}

	invalidIDPath := filepath.Join(dir, "invalid-role-id.json")
	if err := os.WriteFile(invalidIDPath, []byte(`{"version":1,"roles":{"bad_role":{"purpose":"p","allowed_tools":["read"],"forbidden_tools":[]}}}`), 0o644); err != nil {
		t.Fatalf("write invalid role id registry: %v", err)
	}
	if _, err := LoadRegistry(invalidIDPath); err == nil {
		t.Fatal("expected kebab-case role identifier error")
	}

	badPath := filepath.Join(dir, "bad-registry.json")
	if err := os.WriteFile(badPath, []byte(`{"version":1,"roles":{}}`), 0o644); err != nil {
		t.Fatalf("write bad registry: %v", err)
	}
	if _, err := LoadRegistry(badPath); err == nil {
		t.Fatal("expected error for missing roles")
	}

	if _, err := LoadRegistry(filepath.Join(dir, "missing-registry.json")); err == nil {
		t.Fatal("expected missing registry error")
	}

	invalidPath := filepath.Join(dir, "invalid-registry.json")
	if err := os.WriteFile(invalidPath, []byte("{invalid-json"), 0o644); err != nil {
		t.Fatalf("write invalid registry: %v", err)
	}
	if _, err := LoadRegistry(invalidPath); err == nil {
		t.Fatal("expected invalid registry json error")
	}
}
