package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gatekeeper/internal/gates"
	"gatekeeper/internal/workflow"
)

func TestRunUsageAndUnknownCommand(t *testing.T) {
	if code := Run([]string{}); code != 2 {
		t.Fatalf("expected 2, got %d", code)
	}
	if code := Run([]string{"unknown-cmd"}); code != 2 {
		t.Fatalf("expected 2, got %d", code)
	}
	if code := Run([]string{"--help"}); code != 0 {
		t.Fatalf("expected 0 for --help, got %d", code)
	}
	if code := Run([]string{"version"}); code != 0 {
		t.Fatalf("expected 0 for version, got %d", code)
	}
	if code := Run([]string{"--version"}); code != 0 {
		t.Fatalf("expected 0 for --version, got %d", code)
	}
	if code := Run([]string{"-v"}); code != 0 {
		t.Fatalf("expected 0 for -v, got %d", code)
	}
}

func TestRunVersionOutput(t *testing.T) {
	original := Version
	Version = "test-version"
	defer func() { Version = original }()

	code, output := runAndCaptureOutput(t, []string{"version"})
	if code != 0 {
		t.Fatalf("version expected 0, got %d, output=%s", code, output)
	}

	var payload struct {
		Status  string `json:"status"`
		Reason  string `json:"reason"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("decode version output: %v; output=%s", err, output)
	}
	if payload.Status != "OK" {
		t.Fatalf("expected status OK, got %q", payload.Status)
	}
	if payload.Version != "test-version" {
		t.Fatalf("expected version test-version, got %q", payload.Version)
	}
}

func TestRunRejectsUnexpectedPositionalArgs(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	specsRoot := filepath.Join(dir, "specs")
	mustMkdir(t, filepath.Join(specsRoot, "demo-change"))
	writeFile(t, filepath.Join(specsRoot, ".current-change"), "demo-change\n")

	cases := []struct {
		name string
		args []string
	}{
		{
			name: "status",
			args: []string{"status", "--change", filepath.Join(dir, "change"), "extra"},
		},
		{
			name: "gate-check",
			args: []string{"gate-check", "--change", filepath.Join(dir, "change"), "--phase", "verify", "--enforcement", "strict", "extra"},
		},
		{
			name: "current",
			args: []string{"current", "--specs-root", specsRoot, "extra"},
		},
		{
			name: "init",
			args: []string{"init", "--root", dir, "extra"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, output := runAndCaptureOutput(t, tc.args)
			if code != 2 {
				t.Fatalf("expected 2, got %d, output=%s", code, output)
			}
			if !strings.Contains(output, "unexpected positional arguments") {
				t.Fatalf("expected unexpected positional arguments error, output=%s", output)
			}
		})
	}
}

func TestRunGateCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	if code := Run([]string{"gate-check", "--change", filepath.Join(dir, "change"), "--phase", "verify", "--enforcement", "strict", "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 0 {
		t.Fatalf("gate-check expected 0, got %d", code)
	}
	if code := Run([]string{"validate", "--change", filepath.Join(dir, "change"), "--phase", "verify", "--enforcement", "strict", "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 0 {
		t.Fatalf("validate expected 0, got %d", code)
	}
	if code := Run([]string{"lock-evaluate", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 0 {
		t.Fatalf("lock-evaluate expected 0, got %d", code)
	}
	if code := Run([]string{"verify", "--change", filepath.Join(dir, "change"), "--enforcement", "strict", "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 0 {
		t.Fatalf("verify expected 0, got %d", code)
	}
}

func TestRunStatusKeepsRelativeChangePathWhenSwitchingToRepoRoot(t *testing.T) {
	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	mustMkdir(t, repo)
	mustMkdir(t, filepath.Join(repo, ".git"))
	writeGatekeeperFixture(t, repo)
	writeChangeFixture(t, filepath.Join(repo, "specs", "demo-change"), "demo-change")

	restore := chdirForTest(t, parent)
	defer restore()

	code, output := runAndCaptureOutput(t, []string{
		"status",
		"--change", filepath.Join("repo", "specs", "demo-change"),
		"--enforcement", "strict",
	})
	if code != 0 {
		t.Fatalf("status expected 0, got %d, output=%s", code, output)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("decode status output: %v; output=%s", err, output)
	}

	if status, _ := payload["status"].(string); status != "OK" {
		t.Fatalf("expected status OK, got %q, output=%s", status, output)
	}

	changeDir, _ := payload["changeDir"].(string)
	if filepath.Clean(changeDir) != filepath.Join("specs", "demo-change") {
		t.Fatalf("expected rebased changeDir specs/demo-change, got %q", changeDir)
	}
}

func TestRunDispatchAndJoinCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--tools", "read,test", "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json"), "--registry", filepath.Join(dir, ".gatekeeper", "subagents", "registry.json")}); code != 0 {
		t.Fatalf("dispatch-check expected 0, got %d", code)
	}
	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--tools", "read,test", "--failure-reason", "subagent-unavailable", "--dispatch-attempts", "1", "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json"), "--registry", filepath.Join(dir, ".gatekeeper", "subagents", "registry.json")}); code != 0 {
		t.Fatalf("dispatch-check fallback warn expected 0, got %d", code)
	}
	if code := Run([]string{"join-check", "--phase", "verify", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json"), "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json")}); code != 0 {
		t.Fatalf("join-check expected 0, got %d", code)
	}

	if code := Run([]string{"join-check", "--phase", "verify"}); code != 2 {
		t.Fatalf("join-check missing input expected 2, got %d", code)
	}
	if code := Run([]string{"join-check", "--phase", "unknown-phase", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json"), "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json")}); code != 2 {
		t.Fatalf("join-check invalid phase expected 2, got %d", code)
	}
}

func TestRunWorktreeCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	tasks := filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json")
	policy := filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")

	if code := Run([]string{"worktree-plan", "--tasks-file", tasks, "--policy", policy}); code != 0 {
		t.Fatalf("worktree-plan expected 0, got %d", code)
	}
	if code := Run([]string{"worktree-exec", "--tasks-file", tasks, "--policy", policy, "--repo-root", dir, "--base-branch", "main"}); code != 0 {
		t.Fatalf("worktree-exec expected 0, got %d", code)
	}
	if code := Run([]string{"sync", "--tasks-file", tasks, "--policy", policy, "--repo-root", dir, "--base-branch", "main", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json"), "--join-policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json")}); code != 0 {
		t.Fatalf("sync expected 0, got %d", code)
	}

	if code := Run([]string{"worktree-plan", "--policy", policy}); code != 2 {
		t.Fatalf("worktree-plan missing tasks expected 2, got %d", code)
	}
}

func TestRunWorkflowCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	if code := Run([]string{"apply", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--dry-run", "--", "sh", "-c", "exit 0"}); code != 0 {
		t.Fatalf("apply dry-run expected 0, got %d", code)
	}
	if code := Run([]string{"apply", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--", "sh", "-c", "echo ok"}); code != 0 {
		t.Fatalf("apply expected 0, got %d", code)
	}
	if code := Run([]string{"verify", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 0 {
		t.Fatalf("verify expected 0, got %d", code)
	}
	if code := Run([]string{"continue", "--change", filepath.Join(dir, "change")}); code != 0 {
		t.Fatalf("continue expected 0, got %d", code)
	}
	if code := Run([]string{"ff", "--change", filepath.Join(dir, "change")}); code != 0 {
		t.Fatalf("ff expected 0, got %d", code)
	}

	if code := Run([]string{"continue", "--change", filepath.Join(dir, "missing-change")}); code != 2 {
		t.Fatalf("continue missing artifacts expected 2, got %d", code)
	}
	if code := Run([]string{"ff", "--change", filepath.Join(dir, "missing-change")}); code != 2 {
		t.Fatalf("ff missing artifacts expected 2, got %d", code)
	}
}

func TestRunNewSupportsInterspersedFlagsAndRejectsUnexpectedPositionals(t *testing.T) {
	repo := t.TempDir()
	mustMkdir(t, filepath.Join(repo, ".git"))
	restore := chdirForTest(t, repo)
	defer restore()

	if code := Run([]string{"new", "demo-change", "--yes"}); code != 0 {
		t.Fatalf("new with interspersed --yes expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(repo, "specs", "demo-change", ".change.json")); err != nil {
		t.Fatalf("expected scaffolded change files for demo-change: %v", err)
	}

	code, output := runAndCaptureOutput(t, []string{"new", "--change-id", "alpha", "unexpected"})
	if code != 2 {
		t.Fatalf("new with --change-id and positional args expected 2, got %d (output=%s)", code, output)
	}
	if !strings.Contains(output, "unexpected positional arguments: unexpected") {
		t.Fatalf("expected unexpected positional arguments error, output=%s", output)
	}
	if _, err := os.Stat(filepath.Join(repo, "specs", "alpha")); !os.IsNotExist(err) {
		t.Fatalf("did not expect change directory to be scaffolded for blocked command; err=%v", err)
	}
}

func TestCappedBufferTruncatesOutput(t *testing.T) {
	buf := newCappedBuffer(8)
	if _, err := buf.Write([]byte("abcdefgh")); err != nil {
		t.Fatalf("write expected nil error, got %v", err)
	}
	if _, err := buf.Write([]byte("ijkl")); err != nil {
		t.Fatalf("write expected nil error, got %v", err)
	}

	got := buf.String()
	if got != "abcdefgh\n[output truncated]" {
		t.Fatalf("unexpected capped output: %q", got)
	}
}

func TestRunStatusArchiveAndInitPromptsCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates.json")
	archiveRoot := filepath.Join(dir, "specs", "archive")

	if code := Run([]string{"status", "--change", change, "--config", config}); code != 0 {
		t.Fatalf("status expected 0, got %d", code)
	}
	if code := Run([]string{"archive", "--change", change, "--config", config, "--archive-root", archiveRoot}); code != 0 {
		t.Fatalf("archive expected 0, got %d", code)
	}
	entries, err := os.ReadDir(archiveRoot)
	if err != nil {
		t.Fatalf("read archive root: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one archive entry")
	}

	templates := filepath.Join(dir, "templates")
	dest := filepath.Join(dir, "prompts")
	mustMkdir(t, templates)
	writeFile(t, filepath.Join(templates, "gatekeeper-status.prompt.md"), "# status")
	writeFile(t, filepath.Join(templates, "gatekeeper-verify.prompt.md"), "# verify")

	if code := Run([]string{"init-prompts", "--templates-dir", templates, "--dest", dest, "--dry-run"}); code != 0 {
		t.Fatalf("init-prompts dry-run expected 0, got %d", code)
	}
	if code := Run([]string{"init-prompts", "--templates-dir", templates, "--dest", dest}); code != 0 {
		t.Fatalf("init-prompts expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dest, "gatekeeper-status.prompt.md")); err != nil {
		t.Fatalf("expected prompt file to be written: %v", err)
	}
	if code := Run([]string{"init-prompts", "--templates-dir", templates, "--dest", dest}); code != 0 {
		t.Fatalf("init-prompts with existing files expected 0, got %d", code)
	}
	if code := Run([]string{"init-prompts", "--templates-dir", templates, "--dest", dest, "--yes"}); code != 0 {
		t.Fatalf("init-prompts overwrite expected 0, got %d", code)
	}
}

func TestRunArchiveBlocksWhenLockRequiredArtifactsAreMissing(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	archiveRoot := filepath.Join(dir, "specs", "archive")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates-lock-extra.json")
	writeFile(t, config, `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json","verification/security-report.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	if code := Run([]string{"archive", "--change", change, "--config", config, "--archive-root", archiveRoot}); code != 2 {
		t.Fatalf("archive with missing lock prerequisites expected 2, got %d", code)
	}
	if code := Run([]string{"archive", "--change", change, "--config", config, "--archive-root", archiveRoot, "--force"}); code != 0 {
		t.Fatalf("archive --force with missing lock prerequisites expected 0, got %d", code)
	}
}

func TestRunArchiveBlocksWhenVerifyChecksFailEvenIfLockWouldPass(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	archiveRoot := filepath.Join(dir, "specs", "archive")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates-verify-extra.json")
	writeFile(t, config, `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json","verification/security-report.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	if code := Run([]string{"archive", "--change", change, "--config", config, "--archive-root", archiveRoot}); code != 2 {
		t.Fatalf("archive with verify failure expected 2, got %d", code)
	}
	if code := Run([]string{"archive", "--change", change, "--config", config, "--archive-root", archiveRoot, "--force"}); code != 0 {
		t.Fatalf("archive --force with verify failure expected 0, got %d", code)
	}
}

func TestRunVerifyAndLockEvaluateBlockWhenLockRequiredArtifactsAreMissing(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates-lock-extra.json")
	writeFile(t, config, `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json","verification/security-report.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	if code := Run([]string{"verify", "--change", change, "--config", config, "--enforcement", "strict"}); code != 2 {
		t.Fatalf("verify with missing lock prerequisites expected 2, got %d", code)
	}
	if code := Run([]string{"lock-evaluate", "--change", change, "--config", config}); code != 2 {
		t.Fatalf("lock-evaluate with missing lock prerequisites expected 2, got %d", code)
	}
}

func TestRunChangeTrackingCommands(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)
	restore := chdirForTest(t, dir)
	defer restore()

	if code := Run([]string{"current"}); code != 2 {
		t.Fatalf("current without tracked change expected 2, got %d", code)
	}

	if code := Run([]string{"select", "--change-id", "my-change"}); code != 0 {
		t.Fatalf("select expected 0, got %d", code)
	}
	if code := Run([]string{"current"}); code != 0 {
		t.Fatalf("current expected 0, got %d", code)
	}

	if _, err := os.Stat(filepath.Join(dir, "specs", ".current-change")); err != nil {
		t.Fatalf("expected specs/.current-change to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-change")); err != nil {
		t.Fatalf("expected specs/my-change to exist: %v", err)
	}

	if code := Run([]string{"select", "--change-id", "my-scaffolded-change", "--scaffold"}); code != 0 {
		t.Fatalf("select --scaffold expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-scaffolded-change", ".change.json")); err != nil {
		t.Fatalf("expected scaffolded .change.json to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-scaffolded-change", "acceptance-criteria.md")); err != nil {
		t.Fatalf("expected scaffolded acceptance-criteria.md to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-scaffolded-change", "tasks.md")); err != nil {
		t.Fatalf("expected scaffolded tasks.md to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-scaffolded-change", "workflow", "artifacts.json")); err != nil {
		t.Fatalf("expected scaffolded workflow/artifacts.json to exist: %v", err)
	}

	if code := Run([]string{"new", "--change-id", "docs-change", "--tdd-required=false"}); code != 0 {
		t.Fatalf("new with tdd-required=false expected 0, got %d", code)
	}
	changeJSON, err := os.ReadFile(filepath.Join(dir, "specs", "docs-change", ".change.json"))
	if err != nil {
		t.Fatalf("expected docs-change .change.json to exist: %v", err)
	}
	if !strings.Contains(string(changeJSON), `"required": false`) {
		t.Fatalf("expected scaffolded .change.json to include required=false, got: %s", string(changeJSON))
	}

	if code := Run([]string{"new", "my-new-alias-change"}); code != 0 {
		t.Fatalf("new with positional id expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-new-alias-change", ".change.json")); err != nil {
		t.Fatalf("expected new alias .change.json to exist: %v", err)
	}

	if code := Run([]string{"new", "proposal", "my-proposal-change"}); code != 0 {
		t.Fatalf("new proposal <id> expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "specs", "my-proposal-change", ".change.json")); err != nil {
		t.Fatalf("expected new proposal .change.json to exist: %v", err)
	}
}

func TestRunSelectScaffoldFailureDoesNotAdvanceCurrentChange(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)
	restore := chdirForTest(t, dir)
	defer restore()

	if code := Run([]string{"select", "--change-id", "stable-change"}); code != 0 {
		t.Fatalf("initial select expected 0, got %d", code)
	}

	lockedChangeDir := filepath.Join(dir, "specs", "blocked-change")
	if err := os.MkdirAll(lockedChangeDir, 0o755); err != nil {
		t.Fatalf("mkdir blocked change dir: %v", err)
	}
	if err := os.Chmod(lockedChangeDir, 0o555); err != nil {
		t.Fatalf("chmod blocked change dir: %v", err)
	}
	defer func() {
		_ = os.Chmod(lockedChangeDir, 0o755)
	}()

	if code := Run([]string{"select", "--change-id", "blocked-change", "--scaffold"}); code != 2 {
		t.Fatalf("select scaffold with write failure expected 2, got %d", code)
	}

	current, err := os.ReadFile(filepath.Join(dir, "specs", ".current-change"))
	if err != nil {
		t.Fatalf("read current change pointer: %v", err)
	}
	if strings.TrimSpace(string(current)) != "stable-change" {
		t.Fatalf("expected current change to remain stable-change, got %q", strings.TrimSpace(string(current)))
	}
}

func TestRunGateCommandsWithTrackedChange(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)
	writeChangeFixture(t, filepath.Join(dir, "specs", "tracked-change"), "tracked-change")
	restore := chdirForTest(t, dir)
	defer restore()

	if code := Run([]string{"select", "--change-id", "tracked-change"}); code != 0 {
		t.Fatalf("select expected 0, got %d", code)
	}

	if code := Run([]string{"gate-check", "--phase", "verify", "--enforcement", "strict"}); code != 0 {
		t.Fatalf("gate-check with tracked change expected 0, got %d", code)
	}
	if code := Run([]string{"validate", "--phase", "verify", "--enforcement", "strict"}); code != 0 {
		t.Fatalf("validate with tracked change expected 0, got %d", code)
	}
	if code := Run([]string{"lock-evaluate"}); code != 0 {
		t.Fatalf("lock-evaluate with tracked change expected 0, got %d", code)
	}
	if code := Run([]string{"verify"}); code != 0 {
		t.Fatalf("verify with tracked change expected 0, got %d", code)
	}
	if code := Run([]string{"continue"}); code != 0 {
		t.Fatalf("continue with tracked change expected 0, got %d", code)
	}
	if code := Run([]string{"ff"}); code != 0 {
		t.Fatalf("ff with tracked change expected 0, got %d", code)
	}
}

func TestRunErrorBranches(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	if code := Run([]string{"lock-evaluate", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, "missing-gates.json")}); code != 2 {
		t.Fatalf("lock-evaluate missing policy expected 2, got %d", code)
	}

	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "missing.json"), "--registry", filepath.Join(dir, ".gatekeeper", "subagents", "registry.json")}); code != 2 {
		t.Fatalf("dispatch-check missing policy expected 2, got %d", code)
	}
	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--registry", filepath.Join(dir, ".gatekeeper", "subagents", "registry.json")}); code != 2 {
		t.Fatalf("dispatch-check required policy flag expected 2, got %d", code)
	}
	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json")}); code != 2 {
		t.Fatalf("dispatch-check required registry flag expected 2, got %d", code)
	}
	if code := Run([]string{"dispatch-check", "--phase", "verify", "--role", "reviewer", "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json"), "--registry", filepath.Join(dir, ".gatekeeper", "subagents", "missing-registry.json")}); code != 2 {
		t.Fatalf("dispatch-check missing registry expected 2, got %d", code)
	}

	if code := Run([]string{"join-check", "--phase", "verify", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json")}); code != 2 {
		t.Fatalf("join-check required policy flag expected 2, got %d", code)
	}
	if code := Run([]string{"join-check", "--phase", "verify", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json"), "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "missing-policy.json")}); code != 2 {
		t.Fatalf("join-check missing policy expected 2, got %d", code)
	}
	writeFile(t, filepath.Join(dir, ".gatekeeper", "subagents", "bad-join.json"), "{bad-json")
	if code := Run([]string{"join-check", "--phase", "verify", "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "bad-join.json"), "--policy", filepath.Join(dir, ".gatekeeper", "subagents", "policies.json")}); code != 2 {
		t.Fatalf("join-check bad input expected 2, got %d", code)
	}

	if code := Run([]string{"worktree-plan", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-policy.json")}); code != 2 {
		t.Fatalf("worktree-plan missing policy expected 2, got %d", code)
	}
	if code := Run([]string{"worktree-plan", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("worktree-plan missing tasks file expected 2, got %d", code)
	}

	writeFile(t, filepath.Join(dir, ".gatekeeper", "worktrees", "tasks-conflict.json"), `{"change":"x","tasks":[{"id":"task-a","class":"parallel","owner":"o1","files":["shared"]},{"id":"task-b","class":"parallel","owner":"o2","files":["shared"]}]}`)
	if code := Run([]string{"worktree-plan", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks-conflict.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("worktree-plan blocked plan expected 2, got %d", code)
	}
	writeFile(t, filepath.Join(dir, ".gatekeeper", "worktrees", "tasks-escape.json"), `{"change":"x","tasks":[{"id":"../../../../tmp/escape","class":"parallel","owner":"o1","files":["shared"]}]}`)
	if code := Run([]string{"worktree-plan", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks-escape.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("worktree-plan traversal id expected 2, got %d", code)
	}

	if code := Run([]string{"worktree-exec", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-policy.json")}); code != 2 {
		t.Fatalf("worktree-exec missing policy expected 2, got %d", code)
	}
	if code := Run([]string{"worktree-exec", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("worktree-exec missing tasks expected 2, got %d", code)
	}
	if code := Run([]string{"worktree-exec", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks-conflict.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("worktree-exec blocked plan expected 2, got %d", code)
	}
	if code := Run([]string{"sync", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")}); code != 2 {
		t.Fatalf("sync missing join-input expected 2, got %d", code)
	}
	if code := Run([]string{"sync", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json"), "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json")}); code != 2 {
		t.Fatalf("sync missing join-policy flag expected 2, got %d", code)
	}
	if code := Run([]string{"sync", "--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"), "--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json"), "--join-input", filepath.Join(dir, ".gatekeeper", "subagents", "join.json"), "--join-policy", filepath.Join(dir, ".gatekeeper", "subagents", "missing-policy.json")}); code != 2 {
		t.Fatalf("sync missing join-policy expected 2, got %d", code)
	}
	if code := Run([]string{"apply", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 2 {
		t.Fatalf("apply missing command expected 2, got %d", code)
	}
	if code := Run([]string{"apply", "--change", filepath.Join(dir, "missing-change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--", "sh", "-c", "exit 0"}); code != 2 {
		t.Fatalf("apply blocked precheck expected 2, got %d", code)
	}
	if code := Run([]string{"verify", "--change", filepath.Join(dir, "missing-change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 2 {
		t.Fatalf("verify missing change expected 2, got %d", code)
	}
	if code := Run([]string{"apply", "--change", filepath.Join(dir, "change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--", "sh", "-c", "exit 7"}); code != 7 {
		t.Fatalf("apply non-zero command expected 7, got %d", code)
	}
	if code := Run([]string{"status", "--change", filepath.Join(dir, "missing-change"), "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json")}); code != 2 {
		t.Fatalf("status missing change expected 2, got %d", code)
	}
	lowChange := filepath.Join(dir, "low-confidence-change")
	writeChangeFixture(t, lowChange, "low-confidence-change")
	writeFile(t, filepath.Join(lowChange, "verification", "criteria-results.json"), `{"summary":{"consensus_lock_decision":"resolved","confidence":"low"}}`)
	if code := Run([]string{"archive", "--change", lowChange, "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--archive-root", filepath.Join(dir, "specs", "archive")}); code != 2 {
		t.Fatalf("archive unresolved lock expected 2, got %d", code)
	}
	if code := Run([]string{"archive", "--change", lowChange, "--config", filepath.Join(dir, ".gatekeeper", "config", "gates.json"), "--archive-root", filepath.Join(dir, "specs", "archive"), "--force"}); code != 0 {
		t.Fatalf("archive force expected 0, got %d", code)
	}
	if code := Run([]string{"init-prompts", "--templates-dir", filepath.Join(dir, "missing-templates"), "--dest", filepath.Join(dir, "prompts")}); code != 2 {
		t.Fatalf("init-prompts missing templates expected 2, got %d", code)
	}
}

func TestRunVerifyAndStatusWarnDoNotHardBlockOnLockEvidence(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	warnChange := filepath.Join(dir, "warn-change")
	mustMkdir(t, warnChange)
	config := filepath.Join(dir, ".gatekeeper", "config", "gates.json")

	if code := Run([]string{"verify", "--change", warnChange, "--config", config, "--enforcement", "warn"}); code != 0 {
		t.Fatalf("verify warn expected 0, got %d", code)
	}
	if code := Run([]string{"status", "--change", warnChange, "--config", config, "--enforcement", "warn"}); code != 0 {
		t.Fatalf("status warn expected 0, got %d", code)
	}
}

func TestRunStatusWarnsWhenLockDecisionIsReopenInStrictMode(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	lowChange := filepath.Join(dir, "low-confidence-change")
	writeChangeFixture(t, lowChange, "low-confidence-change")
	writeFile(t, filepath.Join(lowChange, "verification", "criteria-results.json"), `{"summary":{"consensus_lock_decision":"resolved","confidence":"low"}}`)
	config := filepath.Join(dir, ".gatekeeper", "config", "gates.json")

	code, raw := runAndCaptureOutput(t, []string{"status", "--change", lowChange, "--config", config, "--enforcement", "strict"})
	if code != 0 {
		t.Fatalf("status expected 0 for WARN, got %d", code)
	}

	var out struct {
		Status string `json:"status"`
		Lock   struct {
			LockDecision string `json:"lockDecision"`
		} `json:"lock"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "WARN" {
		t.Fatalf("expected WARN when lock decision is reopen, got %s", out.Status)
	}
	if out.Lock.LockDecision != "reopen" {
		t.Fatalf("expected lockDecision reopen, got %s", out.Lock.LockDecision)
	}
}

func TestRunStatusDoesNotRecommendArchiveWhenVerifyIsBlocked(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "verify-blocked-lock-resolved-change")
	writeChangeFixture(t, change, "verify-blocked-lock-resolved-change")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates-verify-extra.json")
	writeFile(t, config, `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json","verification/security-report.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	code, raw := runAndCaptureOutput(t, []string{"status", "--change", change, "--config", config, "--enforcement", "strict"})
	if code != 0 {
		t.Fatalf("status expected 0 when downstream verify/lock checks are deferred, got %d", code)
	}

	var out struct {
		Status     string `json:"status"`
		GateChecks struct {
			Verify struct {
				Status string `json:"status"`
			} `json:"verify"`
		} `json:"gateChecks"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "WARN" {
		t.Fatalf("expected WARN when verify evidence is deferred during implementation, got %s", out.Status)
	}
	if out.GateChecks.Verify.Status != "WARN" {
		t.Fatalf("expected deferred verify status WARN, got %s", out.GateChecks.Verify.Status)
	}
	if out.RecommendedNextCommand == nil {
		t.Fatalf("expected recommendedNextCommand, got %#v", out.RecommendedNextCommand)
	}
	if strings.Contains(*out.RecommendedNextCommand, "archive --change") {
		t.Fatalf("expected non-archive recommendation while verify is blocked, got %s", *out.RecommendedNextCommand)
	}
}

func TestRunStatusWarnsWhenWorkflowArtifactsUnavailable(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates.json")
	artifactPath := filepath.Join(change, "workflow", "artifacts.json")
	if err := os.Remove(artifactPath); err != nil {
		t.Fatalf("remove artifacts file: %v", err)
	}

	code, raw := runAndCaptureOutput(t, []string{"status", "--change", change, "--config", config, "--enforcement", "strict"})
	if code != 0 {
		t.Fatalf("status expected 0 for WARN, got %d", code)
	}

	var out struct {
		Status        string  `json:"status"`
		ContinueError *string `json:"continueError"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "WARN" {
		t.Fatalf("expected WARN when workflow artifacts are missing, got %s", out.Status)
	}
	if out.ContinueError == nil || !strings.Contains(*out.ContinueError, "Unable to load workflow artifacts") {
		t.Fatalf("expected continueError for missing artifacts, got %#v", out.ContinueError)
	}
}

func TestRunStatusWithoutTrackedChangeReturnsBlockedGateChecksAndNextCommand(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)
	restore := chdirForTest(t, dir)
	defer restore()

	if err := os.Remove(filepath.Join(dir, "specs", ".current-change")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove current change pointer: %v", err)
	}

	code, raw := runAndCaptureOutput(t, []string{"status", "--enforcement", "strict"})
	if code != 2 {
		t.Fatalf("status expected 2 when no tracked change is set, got %d", code)
	}

	var out struct {
		Status                 string  `json:"status"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
		GateChecks             struct {
			Apply struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"apply"`
			Verify struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"verify"`
			Lock struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"lock"`
		} `json:"gateChecks"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED status, got %s", out.Status)
	}
	if out.RecommendedNextCommand == nil || !strings.HasPrefix(*out.RecommendedNextCommand, "gatekeeper new ") {
		t.Fatalf("expected gatekeeper new recommendation, got %#v", out.RecommendedNextCommand)
	}
	if out.GateChecks.Apply.Status != "BLOCKED" || out.GateChecks.Apply.Phase != "apply" {
		t.Fatalf("expected blocked apply gate check, got %#v", out.GateChecks.Apply)
	}
	if out.GateChecks.Verify.Status != "BLOCKED" || out.GateChecks.Verify.Phase != "verify" {
		t.Fatalf("expected blocked verify gate check, got %#v", out.GateChecks.Verify)
	}
	if out.GateChecks.Lock.Status != "BLOCKED" || out.GateChecks.Lock.Phase != "lock" {
		t.Fatalf("expected blocked lock gate check, got %#v", out.GateChecks.Lock)
	}
}

func TestRunStatusStrictDefersDownstreamVerifyAndLockBlockersWhenWorkflowReady(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "scaffold-change")
	writeScaffoldOnlyChangeFixture(t, change, "scaffold-change")
	config := filepath.Join(dir, ".gatekeeper", "config", "gates.json")

	code, raw := runAndCaptureOutput(t, []string{"status", "--change", change, "--config", config, "--enforcement", "strict"})
	if code != 0 {
		t.Fatalf("status expected 0 while implementation can continue, got %d\nraw: %s", code, raw)
	}

	var out struct {
		Status                 string  `json:"status"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
		GateChecks             struct {
			Verify struct {
				Status string `json:"status"`
			} `json:"verify"`
			Lock struct {
				Status string `json:"status"`
			} `json:"lock"`
		} `json:"gateChecks"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "WARN" {
		t.Fatalf("expected WARN for deferred downstream gate failures, got %s", out.Status)
	}
	if out.GateChecks.Verify.Status != "WARN" {
		t.Fatalf("expected verify WARN in strict mode while implementation is pending, got %s", out.GateChecks.Verify.Status)
	}
	if out.GateChecks.Lock.Status != "WARN" {
		t.Fatalf("expected lock WARN in strict mode while implementation is pending, got %s", out.GateChecks.Lock.Status)
	}
	if out.RecommendedNextCommand == nil || !strings.HasPrefix(*out.RecommendedNextCommand, "gatekeeper continue --change ") {
		t.Fatalf("expected continue recommendation while implementation is pending, got %#v", out.RecommendedNextCommand)
	}
}

func TestRunWorktreeExecUsesCanonicalEnvelopeAndActionableRecovery(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	code, raw := runAndCaptureOutput(t, []string{
		"worktree-exec",
		"--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-tasks.json"),
		"--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json"),
	})
	if code != 2 {
		t.Fatalf("worktree-exec expected 2 for missing tasks, got %d", code)
	}

	var out struct {
		Plan struct {
			Status string `json:"status"`
		} `json:"plan"`
		Execution struct {
			Status string `json:"status"`
		} `json:"execution"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode worktree-exec output: %v\nraw: %s", err, raw)
	}
	if out.Plan.Status != "BLOCKED" || out.Execution.Status != "BLOCKED" {
		t.Fatalf("expected canonical blocked envelope, got plan=%s execution=%s", out.Plan.Status, out.Execution.Status)
	}
	if out.RecommendedNextCommand == nil || !strings.HasPrefix(*out.RecommendedNextCommand, "gatekeeper worktree-plan ") {
		t.Fatalf("expected worktree-plan recovery command, got %#v", out.RecommendedNextCommand)
	}
}

func TestRunSyncUsesCanonicalEnvelopeOnPolicyLoadFailure(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	code, raw := runAndCaptureOutput(t, []string{
		"sync",
		"--tasks-file", filepath.Join(dir, ".gatekeeper", "worktrees", "tasks.json"),
		"--policy", filepath.Join(dir, ".gatekeeper", "worktrees", "missing-policy.json"),
	})
	if code != 2 {
		t.Fatalf("sync expected 2 for missing policy, got %d", code)
	}

	var out struct {
		Plan struct {
			Status string `json:"status"`
		} `json:"plan"`
		Sync struct {
			Status string `json:"status"`
		} `json:"sync"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode sync output: %v\nraw: %s", err, raw)
	}
	if out.Plan.Status != "BLOCKED" || out.Sync.Status != "BLOCKED" {
		t.Fatalf("expected canonical blocked sync envelope, got plan=%s sync=%s", out.Plan.Status, out.Sync.Status)
	}
	if out.RecommendedNextCommand == nil || !strings.HasPrefix(*out.RecommendedNextCommand, "gatekeeper worktree-plan ") {
		t.Fatalf("expected worktree-plan recovery command, got %#v", out.RecommendedNextCommand)
	}
}

func TestRunDispatchCheckPolicyLoadFailureRecommendsDispatchRetry(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	code, raw := runAndCaptureOutput(t, []string{
		"dispatch-check",
		"--phase", "verify",
		"--role", "reviewer",
		"--policy", filepath.Join(dir, ".gatekeeper", "subagents", "missing-policy.json"),
		"--registry", filepath.Join(dir, ".gatekeeper", "subagents", "registry.json"),
	})
	if code != 2 {
		t.Fatalf("dispatch-check expected 2 for missing policy, got %d", code)
	}

	var out struct {
		Status            string  `json:"status"`
		RecommendedAction *string `json:"recommendedAction"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode dispatch-check output: %v\nraw: %s", err, raw)
	}
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED status, got %s", out.Status)
	}
	if out.RecommendedAction == nil || !strings.HasPrefix(*out.RecommendedAction, "gatekeeper dispatch-check ") {
		t.Fatalf("expected dispatch-check recovery command, got %#v", out.RecommendedAction)
	}
	if strings.Contains(*out.RecommendedAction, "join-check") {
		t.Fatalf("unexpected join-check recommendation for dispatch precondition failure: %s", *out.RecommendedAction)
	}
}

func TestRunStatusPolicyLoadFailureIncludesBlockedGateChecksAndNextCommand(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	change := filepath.Join(dir, "change")
	code, raw := runAndCaptureOutput(t, []string{"status", "--change", change, "--config", filepath.Join(dir, "missing-gates.json"), "--enforcement", "strict"})
	if code != 2 {
		t.Fatalf("status expected 2 for missing policy, got %d", code)
	}

	var out struct {
		Status                 string  `json:"status"`
		RecommendedNextCommand *string `json:"recommendedNextCommand"`
		GateChecks             struct {
			Apply struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"apply"`
			Verify struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"verify"`
			Lock struct {
				Status string `json:"status"`
				Phase  string `json:"phase"`
			} `json:"lock"`
		} `json:"gateChecks"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode status output: %v\nraw: %s", err, raw)
	}
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED, got %s", out.Status)
	}
	if out.RecommendedNextCommand == nil || !strings.HasPrefix(*out.RecommendedNextCommand, "gatekeeper status --change ") {
		t.Fatalf("expected top-level recommendedNextCommand, got %#v", out.RecommendedNextCommand)
	}
	if out.GateChecks.Apply.Status != "BLOCKED" || out.GateChecks.Apply.Phase != "apply" {
		t.Fatalf("expected blocked apply gate check, got %#v", out.GateChecks.Apply)
	}
	if out.GateChecks.Verify.Status != "BLOCKED" || out.GateChecks.Verify.Phase != "verify" {
		t.Fatalf("expected blocked verify gate check, got %#v", out.GateChecks.Verify)
	}
	if out.GateChecks.Lock.Status != "BLOCKED" || out.GateChecks.Lock.Phase != "lock" {
		t.Fatalf("expected blocked lock gate check, got %#v", out.GateChecks.Lock)
	}
}

func TestRunArchivePolicyLoadFailureIncludesResolvedChangeIdentity(t *testing.T) {
	dir := t.TempDir()
	writeGatekeeperFixture(t, dir)

	changeDir := filepath.Join(dir, "change")
	code, raw := runAndCaptureOutput(t, []string{
		"archive",
		"--change", changeDir,
		"--config", filepath.Join(dir, "missing-gates.json"),
	})
	if code != 2 {
		t.Fatalf("archive expected 2 for policy load failure, got %d", code)
	}

	var out struct {
		Status    string  `json:"status"`
		Change    *string `json:"change"`
		ChangeDir *string `json:"changeDir"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode archive output: %v\nraw: %s", err, raw)
	}
	if out.Status != "BLOCKED" {
		t.Fatalf("expected BLOCKED status, got %s", out.Status)
	}
	if out.Change == nil || *out.Change != "example-change" {
		t.Fatalf("expected resolved change identity example-change, got %#v", out.Change)
	}
	if out.ChangeDir == nil || filepath.Clean(*out.ChangeDir) != filepath.Clean(changeDir) {
		t.Fatalf("expected changeDir %s, got %#v", changeDir, out.ChangeDir)
	}
}

func TestRunInitCommand(t *testing.T) {
	dir := t.TempDir()

	if code := Run([]string{"init", "--root", dir, "--dry-run"}); code != 0 {
		t.Fatalf("init dry-run expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gatekeeper", "config", "gates.json")); !os.IsNotExist(err) {
		t.Fatalf("expected dry-run to avoid writes, stat err=%v", err)
	}

	if code := Run([]string{"init", "--root", dir}); code != 0 {
		t.Fatalf("init expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gatekeeper", "config", "gates.json")); err != nil {
		t.Fatalf("expected gates scaffold file to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gatekeeper", "worktrees", "policy.json")); err != nil {
		t.Fatalf("expected worktree policy scaffold file to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS scaffold file to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "gatekeeper-orchestrator", "SKILL.md")); err != nil {
		t.Fatalf("expected gatekeeper-orchestrator skill scaffold to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "subagent-coordinator", "SKILL.md")); err != nil {
		t.Fatalf("expected subagent-coordinator skill scaffold to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gatekeeper", "prompts", "gatekeeper-status.prompt.md")); err != nil {
		t.Fatalf("expected prompt scaffold file to be written: %v", err)
	}

	if code := Run([]string{"init", "--root", dir}); code != 0 {
		t.Fatalf("init with existing files expected 0, got %d", code)
	}
	if code := Run([]string{"init", "--root", dir, "--yes"}); code != 0 {
		t.Fatalf("init overwrite expected 0, got %d", code)
	}
}

func TestRunInitPromptsWithEmbeddedTemplates(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "prompts")

	if code := Run([]string{"init-prompts", "--dest", dest}); code != 0 {
		t.Fatalf("init-prompts with embedded templates expected 0, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dest, "README.md")); err != nil {
		t.Fatalf("expected embedded README prompt file to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "gatekeeper-verify.prompt.md")); err != nil {
		t.Fatalf("expected embedded verify prompt file to be written: %v", err)
	}
}

func TestRunGateCheckFromSubdirUsesRepoRootPolicy(t *testing.T) {
	repoRoot := t.TempDir()
	mustMkdir(t, filepath.Join(repoRoot, ".git"))
	mustMkdir(t, filepath.Join(repoRoot, ".gatekeeper", "config"))

	change := filepath.Join(repoRoot, "specs", "my-change")
	mustMkdir(t, change)
	writeFile(t, filepath.Join(change, ".change.json"), `{"change":"my-change","status":"in_progress","enforcementLevel":"strict","tdd":{"required":true}}`)
	writeFile(t, filepath.Join(change, "acceptance-criteria.md"), "# AC")
	writeFile(t, filepath.Join(change, "tasks.md"), "# Tasks")

	// custom-required.md is intentionally missing so we can tell repo-root policy was used.
	writeFile(
		t,
		filepath.Join(repoRoot, ".gatekeeper", "config", "gates.json"),
		`{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md","custom-required.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`,
	)

	subdir := filepath.Join(repoRoot, "nested", "path")
	mustMkdir(t, subdir)
	restore := chdirForTest(t, subdir)
	defer restore()

	code, raw := runAndCaptureOutput(t, []string{
		"gate-check",
		"--change", change,
		"--phase", "apply",
		"--enforcement", "strict",
	})
	if code != 2 {
		t.Fatalf("expected blocked gate-check from subdir, got %d with output %s", code, raw)
	}
	if !strings.Contains(raw, "custom-required.md") {
		t.Fatalf("expected repo-root policy requirement in output, got %s", raw)
	}
}

func TestRunGateCheckOutsideRepoUsesChangePathRepoRoot(t *testing.T) {
	repoRoot := t.TempDir()
	mustMkdir(t, filepath.Join(repoRoot, ".git"))
	mustMkdir(t, filepath.Join(repoRoot, ".gatekeeper", "config"))

	change := filepath.Join(repoRoot, "specs", "my-change")
	mustMkdir(t, change)
	writeFile(t, filepath.Join(change, ".change.json"), `{"change":"my-change","status":"in_progress","enforcementLevel":"strict","tdd":{"required":true}}`)
	writeFile(t, filepath.Join(change, "acceptance-criteria.md"), "# AC")
	writeFile(t, filepath.Join(change, "tasks.md"), "# Tasks")

	writeFile(
		t,
		filepath.Join(repoRoot, ".gatekeeper", "config", "gates.json"),
		`{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md","custom-required.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`,
	)

	outside := t.TempDir()
	restore := chdirForTest(t, outside)
	defer restore()

	code, raw := runAndCaptureOutput(t, []string{
		"gate-check",
		"--change", change,
		"--phase", "apply",
		"--enforcement", "strict",
	})
	if code != 2 {
		t.Fatalf("expected blocked gate-check from outside repo, got %d with output %s", code, raw)
	}
	if !strings.Contains(raw, "custom-required.md") {
		t.Fatalf("expected repo-root policy requirement in output, got %s", raw)
	}
}

func TestInternalHelpers(t *testing.T) {
	if joined := filepathJoin(); joined != "" {
		t.Fatalf("expected empty join, got %q", joined)
	}
	if joined := filepathJoin("a", "b", "c"); joined != "a/b/c" {
		t.Fatalf("expected a/b/c, got %q", joined)
	}

	changeDir := "/tmp/path with space"
	readyArtifact := "ready-artifact"
	nextContinue := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{},
		gates.GateOutput{},
		gates.GateOutput{},
		gates.LockOutput{Status: "OK", LockDecision: "reopen"},
		&workflow.ContinueOutput{Status: "OK", NextReadyArtifact: &readyArtifact},
	)
	if nextContinue == nil || !strings.Contains(*nextContinue, "--change \"/tmp/path with space\"") {
		t.Fatalf("expected quoted continue change path, got %#v", nextContinue)
	}

	nextArchive := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{Status: "OK"},
		gates.GateOutput{Status: "OK"},
		gates.GateOutput{Status: "OK"},
		gates.LockOutput{Status: "OK", LockDecision: "resolved"},
		nil,
	)
	if nextArchive == nil || !strings.Contains(*nextArchive, "--change \"/tmp/path with space\"") {
		t.Fatalf("expected quoted archive change path, got %#v", nextArchive)
	}

	nextArchiveOverContinue := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{Status: "OK"},
		gates.GateOutput{Status: "OK"},
		gates.GateOutput{Status: "OK"},
		gates.LockOutput{Status: "OK", LockDecision: "resolved"},
		&workflow.ContinueOutput{Status: "OK", NextReadyArtifact: &readyArtifact},
	)
	if nextArchiveOverContinue == nil || strings.HasPrefix(*nextArchiveOverContinue, "gatekeeper continue") {
		t.Fatalf("expected archive recommendation to take priority, got %#v", nextArchiveOverContinue)
	}

	nextVerifyBlocked := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{Status: "OK"},
		gates.GateOutput{Status: "BLOCKED"},
		gates.GateOutput{Status: "OK"},
		gates.LockOutput{Status: "OK", LockDecision: "resolved"},
		&workflow.ContinueOutput{Status: "OK", NextReadyArtifact: &readyArtifact},
	)
	if nextVerifyBlocked == nil || strings.Contains(*nextVerifyBlocked, "archive --change") {
		t.Fatalf("expected non-archive recommendation when verify is blocked, got %#v", nextVerifyBlocked)
	}

	statusLoop := statusCommandForChange(changeDir, "strict")
	nextNoLoop := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{RecommendedNextCommand: &statusLoop},
		gates.GateOutput{},
		gates.GateOutput{},
		gates.LockOutput{Status: "OK", LockDecision: "reopen"},
		nil,
	)
	if nextNoLoop == nil || strings.HasPrefix(*nextNoLoop, "gatekeeper status") {
		t.Fatalf("expected non-status next command, got %#v", nextNoLoop)
	}

	nextApplyBlocked := recommendedStatusCommand(
		changeDir,
		"strict",
		gates.GateOutput{Status: "BLOCKED", RecommendedNextCommand: &statusLoop},
		gates.GateOutput{},
		gates.GateOutput{},
		gates.LockOutput{Status: "OK", LockDecision: "reopen"},
		nil,
	)
	if nextApplyBlocked == nil || !strings.Contains(*nextApplyBlocked, "--phase apply") {
		t.Fatalf("expected apply-phase recovery command when apply is blocked, got %#v", nextApplyBlocked)
	}
	if strings.HasPrefix(*nextApplyBlocked, "gatekeeper verify") {
		t.Fatalf("expected apply-phase guidance, got verify command: %#v", nextApplyBlocked)
	}

	writeJSON(make(chan int))
}

func writeGatekeeperFixture(t *testing.T, root string) {
	t.Helper()
	mustMkdir(t, filepath.Join(root, ".gatekeeper", "config"))
	mustMkdir(t, filepath.Join(root, ".gatekeeper", "subagents"))
	mustMkdir(t, filepath.Join(root, ".gatekeeper", "worktrees"))

	writeChangeFixture(t, filepath.Join(root, "change"), "example-change")

	writeFile(t, filepath.Join(root, ".gatekeeper", "config", "gates.json"), `{"version":1,"phases":{"apply":{"required":[".change.json","acceptance-criteria.md","tasks.md"],"requires_tdd_evidence":false},"verify":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true},"lock":{"required":["verification/criteria-results.json"],"requires_tdd_evidence":true}},"tdd_exempt_reasons":["docs-only","comment-only","format-only","rename-only","non-runtime-config"],"lock":{"high_confidence_score_threshold":0.9,"default_decision":"reopen"}}`)

	writeFile(t, filepath.Join(root, ".gatekeeper", "subagents", "policies.json"), `{"version":1,"enforcement":{"level":"strict","fail_closed":true,"unknown_subagent_action":"blocked","unknown_tool_action":"blocked"},"allowlist":{"verify":{"allowed_subagents":["reviewer"]}},"parallelism":{"enabled":true,"max_fan_out":4,"max_delegation_depth":2,"barrier_join_required":true,"join_policy":"deterministic","conflict_classes":["mergeable","needs-human","rerun"]},"fallback":{"mode":"single-agent","trigger":["subagent-unavailable"],"retries_before_fallback":1,"preserve_artifacts":true,"preserve_audit_trail":true}}`)
	writeFile(t, filepath.Join(root, ".gatekeeper", "subagents", "registry.json"), `{"version":1,"roles":{"reviewer":{"purpose":"review","allowed_tools":["read","test"],"forbidden_tools":["write_code"]}}}`)
	writeFile(t, filepath.Join(root, ".gatekeeper", "subagents", "join.json"), `{"barrier_reached":true,"results":[{"role":"reviewer","status":"OK","conflict_class":"mergeable"}]}`)

	writeFile(t, filepath.Join(root, ".gatekeeper", "worktrees", "policy.json"), `{"version":1,"classification":{"required_before_parallel_dispatch":true,"classes":["serial","parallel"]},"parallel":{"enabled":true,"max_active_worktrees":4,"require_owner":true,"require_file_claims":true,"require_sync_point_before_merge":true},"safety":{"allow_shared_file_claims":false,"conflict_mode":"needs-human"}}`)
	writeFile(t, filepath.Join(root, ".gatekeeper", "worktrees", "tasks.json"), `{"change":"x","tasks":[{"id":"task-1","class":"serial","owner":"o1","files":["a"]},{"id":"task-2","class":"parallel","owner":"o2","branch":"wt/task-2","files":["b"],"depends_on":["task-1"]}]}`)
}

func writeChangeFixture(t *testing.T, changeRoot, changeID string) {
	t.Helper()
	mustMkdir(t, filepath.Join(changeRoot, "verification"))
	mustMkdir(t, filepath.Join(changeRoot, "workflow"))
	writeFile(t, filepath.Join(changeRoot, ".change.json"), `{"change":"`+changeID+`","status":"in_progress","enforcementLevel":"strict","tdd":{"required":true}}`)
	writeFile(t, filepath.Join(changeRoot, "acceptance-criteria.md"), "# AC")
	writeFile(t, filepath.Join(changeRoot, "tasks.md"), "# Tasks")
	writeFile(t, filepath.Join(changeRoot, "verification", "criteria-results.json"), `{"summary":{"consensus_lock_decision":"resolved","confidence":"high"}}`)
	writeFile(t, filepath.Join(changeRoot, "verification", "tdd-evidence.json"), `{"schemaVersion":"1.0.0","change":"`+changeID+`","generatedAt":"2026-02-26T00:00:00Z","criteriaRefs":["AC-001"],"redRun":{"command":"go test ./...","exitCode":1,"failedTestCount":1},"greenRun":{"command":"go test ./...","exitCode":0,"passedTestCount":1},"testDelta":{"added":1,"modified":0}}`)
	writeFile(t, filepath.Join(changeRoot, "workflow", "artifacts.json"), `{"version":1,"artifacts":[{"id":"define-scope","done":true},{"id":"implement-change","depends_on":["define-scope"]},{"id":"ship-change","depends_on":["implement-change"]}]}`)
}

func writeScaffoldOnlyChangeFixture(t *testing.T, changeRoot, changeID string) {
	t.Helper()
	mustMkdir(t, changeRoot)
	mustMkdir(t, filepath.Join(changeRoot, "workflow"))
	writeFile(t, filepath.Join(changeRoot, ".change.json"), `{"change":"`+changeID+`","status":"in_progress","enforcementLevel":"strict","tdd":{"required":true}}`)
	writeFile(t, filepath.Join(changeRoot, "acceptance-criteria.md"), "# AC")
	writeFile(t, filepath.Join(changeRoot, "tasks.md"), "# Tasks")
	writeFile(t, filepath.Join(changeRoot, "workflow", "artifacts.json"), `{"version":1,"artifacts":[{"id":"define-scope","done":true},{"id":"implement-change","depends_on":["define-scope"]},{"id":"ship-change","depends_on":["implement-change"]}]}`)
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func chdirForTest(t *testing.T, dir string) func() {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	return func() {
		if err := os.Chdir(cwd); err != nil {
			t.Fatalf("restore chdir: %v", err)
		}
	}
}

func runAndCaptureOutput(t *testing.T, args []string) (int, string) {
	t.Helper()
	original := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe stdout: %v", err)
	}
	os.Stdout = w
	code := Run(args)
	if err := w.Close(); err != nil {
		t.Fatalf("close stdout writer: %v", err)
	}
	os.Stdout = original

	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close stdout reader: %v", err)
	}
	return code, string(b)
}
