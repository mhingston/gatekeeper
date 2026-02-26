package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gatekeeper/internal/gates"
	"gatekeeper/internal/specs"
	"gatekeeper/internal/subagents"
	"gatekeeper/internal/workflow"
	"gatekeeper/internal/worktrees"
)

const maxApplyCommandOutputBytes = 64 * 1024

var Version = "dev"

type cappedBuffer struct {
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit <= 0 {
		if len(p) > 0 {
			c.truncated = true
		}
		return len(p), nil
	}

	remaining := c.limit - c.buf.Len()
	if remaining <= 0 {
		if len(p) > 0 {
			c.truncated = true
		}
		return len(p), nil
	}

	if len(p) > remaining {
		_, _ = c.buf.Write(p[:remaining])
		c.truncated = true
		return len(p), nil
	}

	_, _ = c.buf.Write(p)
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	out := c.buf.String()
	if c.truncated {
		if out == "" {
			return "[output truncated]"
		}
		return out + "\n[output truncated]"
	}
	return out
}

func Run(args []string) int {
	if len(args) == 0 {
		writeUsageJSON("BLOCKED", "command is required")
		return 2
	}

	normalizedArgs, err := ensureRepoRootCWD(args)
	if err != nil {
		writeCommandError(args[0], fmt.Sprintf("unable to switch to repository root: %v", err), nil)
		return 2
	}
	args = normalizedArgs

	switch args[0] {
	case "help", "--help", "-h":
		writeUsageJSON("OK", "usage")
		return 0
	case "version", "--version", "-v":
		writeVersionJSON()
		return 0
	}

	switch args[0] {
	case "gate-check":
		return runGateCheck(args[1:])
	case "validate":
		return runValidate(args[1:])
	case "lock-evaluate":
		return runLockEvaluate(args[1:])
	case "dispatch-check":
		return runDispatchCheck(args[1:])
	case "join-check":
		return runJoinCheck(args[1:])
	case "worktree-plan":
		return runWorktreePlan(args[1:])
	case "worktree-exec":
		return runWorktreeExec(args[1:])
	case "sync":
		return runSync(args[1:])
	case "apply":
		return runApply(args[1:])
	case "verify":
		return runVerify(args[1:])
	case "status":
		return runStatus(args[1:])
	case "continue":
		return runContinue(args[1:])
	case "ff":
		return runFF(args[1:])
	case "archive":
		return runArchive(args[1:])
	case "init":
		return runInit(args[1:])
	case "init-prompts":
		return runInitPrompts(args[1:])
	case "select":
		return runSelect(args[1:])
	case "new":
		return runNew(args[1:])
	case "current":
		return runCurrent(args[1:])
	default:
		writeUsageJSON("BLOCKED", fmt.Sprintf("unknown command: %s", args[0]))
		return 2
	}
}

func recommendedJoinCommand(phase, policyPath string) string {
	resolvedPhase := strings.TrimSpace(phase)
	if resolvedPhase == "" {
		resolvedPhase = "verify"
	}
	resolvedPolicy := strings.TrimSpace(policyPath)
	if resolvedPolicy == "" {
		resolvedPolicy = "<subagent-policy.json>"
	}
	return fmt.Sprintf("gatekeeper join-check --phase %s --join-input <join-input.json> --policy %q", resolvedPhase, resolvedPolicy)
}

func recommendedWorktreeExecCommand(tasksFile, policyPath string) string {
	resolvedTasks := strings.TrimSpace(tasksFile)
	if resolvedTasks == "" {
		resolvedTasks = "<tasks-file.json>"
	}
	cmd := fmt.Sprintf("gatekeeper worktree-exec --tasks-file %q --repo-root . --base-branch main", resolvedTasks)
	if strings.TrimSpace(policyPath) != "" {
		cmd += fmt.Sprintf(" --policy %q", policyPath)
	}
	return cmd
}

func recommendedWorktreePlanCommand(tasksFile, policyPath string) string {
	resolvedTasks := strings.TrimSpace(tasksFile)
	if resolvedTasks == "" {
		resolvedTasks = "<tasks-file.json>"
	}
	cmd := fmt.Sprintf("gatekeeper worktree-plan --tasks-file %q", resolvedTasks)
	if strings.TrimSpace(policyPath) != "" {
		cmd += fmt.Sprintf(" --policy %q", policyPath)
	}
	return cmd
}

func recommendedSyncCommand(tasksFile, policyPath, repoRoot, baseBranch, worktreeRoot string) string {
	resolvedTasks := strings.TrimSpace(tasksFile)
	if resolvedTasks == "" {
		resolvedTasks = "<tasks-file.json>"
	}
	resolvedRepoRoot := strings.TrimSpace(repoRoot)
	if resolvedRepoRoot == "" {
		resolvedRepoRoot = "."
	}
	resolvedBaseBranch := strings.TrimSpace(baseBranch)
	if resolvedBaseBranch == "" {
		resolvedBaseBranch = "main"
	}
	resolvedWorktreeRoot := strings.TrimSpace(worktreeRoot)
	if resolvedWorktreeRoot == "" {
		resolvedWorktreeRoot = statePath("worktrees", "runs")
	}

	cmd := fmt.Sprintf("gatekeeper sync --tasks-file %q --repo-root %q --base-branch %q --worktree-root %q --join-input <join-input.json> --join-policy <subagent-policy.json>", resolvedTasks, resolvedRepoRoot, resolvedBaseBranch, resolvedWorktreeRoot)
	if strings.TrimSpace(policyPath) != "" {
		cmd += fmt.Sprintf(" --policy %q", policyPath)
	}
	return cmd
}

func recommendedDispatchCheckCommand(phase, role, policyPath, registryPath string) string {
	resolvedPhase := strings.TrimSpace(phase)
	if resolvedPhase == "" {
		resolvedPhase = "<phase>"
	}
	resolvedRole := strings.TrimSpace(role)
	if resolvedRole == "" {
		resolvedRole = "<role>"
	}
	resolvedPolicy := strings.TrimSpace(policyPath)
	if resolvedPolicy == "" {
		resolvedPolicy = "<subagent-policy.json>"
	}
	resolvedRegistry := strings.TrimSpace(registryPath)
	if resolvedRegistry == "" {
		resolvedRegistry = "<subagent-registry.json>"
	}
	return fmt.Sprintf("gatekeeper dispatch-check --phase %s --role %s --policy %q --registry %q", resolvedPhase, resolvedRole, resolvedPolicy, resolvedRegistry)
}

func recommendedSyncNextCommand(
	plan worktrees.PlanOutput,
	syncOut worktrees.SyncOutput,
	tasksFile,
	policyPath,
	repoRoot,
	baseBranch,
	worktreeRoot string,
) string {
	if plan.Status == "BLOCKED" {
		return recommendedWorktreePlanCommand(tasksFile, policyPath)
	}
	if syncOut.Status == "BLOCKED" {
		return recommendedSyncCommand(tasksFile, policyPath, repoRoot, baseBranch, worktreeRoot)
	}
	return "gatekeeper status --enforcement strict"
}

func runGateCheck(args []string) int {
	fs := flag.NewFlagSet("gate-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	phase := fs.String("phase", "verify", "phase to validate")
	enforcement := fs.String("enforcement", "strict", "enforcement level: assist|warn|strict")
	config := fs.String("config", "", "path to gate config JSON")

	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		out := blockedGateForChangeContext(*phase, *enforcement, err)
		writeJSON(out)
		return 2
	}

	result := gates.GateCheck(resolvedChangeDir, *phase, *enforcement, *config)
	if result.RecommendedNextCommand == nil {
		next := statusCommandForChange(resolvedChangeDir, *enforcement)
		result.RecommendedNextCommand = &next
	}
	writeJSON(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}
func runValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	phase := fs.String("phase", "verify", "phase to validate")
	enforcement := fs.String("enforcement", "strict", "enforcement level: assist|warn|strict")
	config := fs.String("config", "", "path to gate config JSON")

	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		out := blockedValidationForChangeContext(*phase, *enforcement, err)
		writeJSON(out)
		return 2
	}

	result := gates.Validate(resolvedChangeDir, *phase, *enforcement, *config)
	next := statusCommandForChange(resolvedChangeDir, *enforcement)
	result.RecommendedNextCommand = &next
	writeJSON(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}

func runLockEvaluate(args []string) int {
	fs := flag.NewFlagSet("lock-evaluate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	config := fs.String("config", "", "path to gate config JSON")

	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		result := gates.LockOutput{
			Status:       "BLOCKED",
			Reason:       fmt.Sprintf("Unable to resolve change context: %v", err),
			LockDecision: "reopen",
			EvidenceErrors: []gates.Issue{{
				Code:    "INVALID_INPUT",
				Message: fmt.Sprintf("Unable to resolve change context: %v", err),
				Path:    "change",
			}},
		}
		writeJSON(result)
		return 2
	}

	next := statusCommandForChange(resolvedChangeDir, "strict")
	policy, err := gates.LoadPolicy(*config)
	if err != nil {
		result := gates.LockOutput{
			Status:       "BLOCKED",
			Reason:       fmt.Sprintf("Unable to load policy: %v", err),
			LockDecision: "reopen",
			EvidenceErrors: []gates.Issue{{
				Code:    "INVALID_INPUT",
				Message: fmt.Sprintf("Unable to load policy: %v", err),
				Path:    "policy",
			}},
			RecommendedNextCommand: &next,
		}
		writeJSON(result)
		return 2
	}

	result := gates.EvaluateLockDecision(resolvedChangeDir, policy)
	result.RecommendedNextCommand = &next
	writeJSON(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}

func runDispatchCheck(args []string) int {
	fs := flag.NewFlagSet("dispatch-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	phase := fs.String("phase", "", "phase to validate dispatch against")
	role := fs.String("role", "", "subagent role")
	tools := fs.String("tools", "", "comma-separated requested tools")
	fanOut := fs.Int("fan-out", 1, "requested parallel fan-out")
	delegationDepth := fs.Int("delegation-depth", 1, "requested delegation depth")
	failureReason := fs.String("failure-reason", "", "dispatch failure reason for fallback evaluation")
	dispatchAttempts := fs.Int("dispatch-attempts", 0, "dispatch attempts already performed for the current failure")
	policyPath := fs.String("policy", "", "path to subagent policy JSON")
	registryPath := fs.String("registry", "", "path to subagent registry JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}
	if strings.TrimSpace(*policyPath) == "" {
		writeCommandError("dispatch-check", "--policy is required", nil)
		return 2
	}
	if strings.TrimSpace(*registryPath) == "" {
		writeCommandError("dispatch-check", "--registry is required", nil)
		return 2
	}

	policy, err := subagents.LoadPolicy(*policyPath)
	if err != nil {
		result := subagents.DispatchCheckOutput{
			Status: "BLOCKED",
			Phase:  *phase,
			Role:   *role,
			Reason: fmt.Sprintf("Unable to load subagent policy: %v", err),
		}
		next := recommendedDispatchCheckCommand(*phase, *role, *policyPath, *registryPath)
		result.RecommendedAction = &next
		writeJSON(result)
		return 2
	}
	registry, err := subagents.LoadRegistry(*registryPath)
	if err != nil {
		result := subagents.DispatchCheckOutput{
			Status: "BLOCKED",
			Phase:  *phase,
			Role:   *role,
			Reason: fmt.Sprintf("Unable to load subagent registry: %v", err),
		}
		next := recommendedDispatchCheckCommand(*phase, *role, *policyPath, *registryPath)
		result.RecommendedAction = &next
		writeJSON(result)
		return 2
	}

	requestedTools := []string{}
	if strings.TrimSpace(*tools) != "" {
		requestedTools = strings.Split(*tools, ",")
	}
	result := subagents.DispatchCheckWithFallback(
		policy,
		registry,
		*phase,
		*role,
		requestedTools,
		*fanOut,
		*delegationDepth,
		*failureReason,
		*dispatchAttempts,
	)
	if result.RecommendedAction == nil {
		next := recommendedJoinCommand(*phase, *policyPath)
		result.RecommendedAction = &next
	}
	writeJSON(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}
func runJoinCheck(args []string) int {
	fs := flag.NewFlagSet("join-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	phase := fs.String("phase", "", "phase to validate join against")
	inputPath := fs.String("join-input", "", "path to join input JSON")
	policyPath := fs.String("policy", "", "path to subagent policy JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}
	if strings.TrimSpace(*inputPath) == "" {
		writeCommandError("join-check", "--join-input is required", nil)
		return 2
	}
	if strings.TrimSpace(*policyPath) == "" {
		writeCommandError("join-check", "--policy is required", nil)
		return 2
	}

	next := "gatekeeper status --enforcement strict"
	writeOut := func(result subagents.JoinCheckOutput) {
		writeJSON(struct {
			subagents.JoinCheckOutput
			RecommendedNextCommand *string `json:"recommendedNextCommand,omitempty"`
		}{
			JoinCheckOutput:        result,
			RecommendedNextCommand: &next,
		})
	}

	policy, err := subagents.LoadPolicy(*policyPath)
	if err != nil {
		result := subagents.JoinCheckOutput{
			Status: "BLOCKED",
			Phase:  *phase,
			Reason: fmt.Sprintf("Unable to load subagent policy: %v", err),
		}
		writeOut(result)
		return 2
	}
	input, err := subagents.LoadJoinInput(*inputPath)
	if err != nil {
		result := subagents.JoinCheckOutput{
			Status: "BLOCKED",
			Phase:  *phase,
			Reason: fmt.Sprintf("Unable to load join input: %v", err),
		}
		writeOut(result)
		return 2
	}
	result := subagents.JoinCheck(policy, *phase, input)
	writeOut(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}
func runWorktreePlan(args []string) int {
	fs := flag.NewFlagSet("worktree-plan", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tasksFile := fs.String("tasks-file", "", "path to task file JSON")
	policyPath := fs.String("policy", "", "path to worktree policy JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}
	if strings.TrimSpace(*tasksFile) == "" {
		writeCommandError("worktree-plan", "--tasks-file is required", nil)
		return 2
	}

	next := recommendedWorktreeExecCommand(*tasksFile, *policyPath)
	writeOut := func(out worktrees.PlanOutput) {
		writeJSON(struct {
			worktrees.PlanOutput
			RecommendedNextCommand *string `json:"recommendedNextCommand,omitempty"`
		}{
			PlanOutput:             out,
			RecommendedNextCommand: &next,
		})
	}

	policy, err := worktrees.LoadPolicy(*policyPath)
	if err != nil {
		out := worktrees.PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Unable to load worktree policy: %v", err)}
		writeOut(out)
		return 2
	}
	taskFile, err := worktrees.LoadTaskFile(*tasksFile)
	if err != nil {
		out := worktrees.PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Unable to load task file: %v", err)}
		writeOut(out)
		return 2
	}
	out := worktrees.Plan(policy, taskFile)
	writeOut(out)
	if out.Status == "BLOCKED" {
		return 2
	}
	return 0
}
func runWorktreeExec(args []string) int {
	fs := flag.NewFlagSet("worktree-exec", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tasksFile := fs.String("tasks-file", "", "path to task file JSON")
	policyPath := fs.String("policy", "", "path to worktree policy JSON")
	repoRoot := fs.String("repo-root", ".", "git repository root")
	baseBranch := fs.String("base-branch", "main", "base branch for new worktrees")
	worktreeRoot := fs.String("worktree-root", statePath("worktrees", "runs"), "root path for created worktrees")
	apply := fs.Bool("apply", false, "execute git worktree commands (default dry-run)")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}
	if strings.TrimSpace(*tasksFile) == "" {
		writeCommandError("worktree-exec", "--tasks-file is required", nil)
		return 2
	}

	writeExecution := func(plan worktrees.PlanOutput, out worktrees.ExecuteOutput, next string) {
		type combined struct {
			Plan                   worktrees.PlanOutput    `json:"plan"`
			Execution              worktrees.ExecuteOutput `json:"execution"`
			RecommendedNextCommand *string                 `json:"recommendedNextCommand,omitempty"`
		}
		writeJSON(combined{Plan: plan, Execution: out, RecommendedNextCommand: &next})
	}
	blockedPlanOutput := func(reason string) worktrees.PlanOutput {
		blocker := "invalid-input"
		return worktrees.PlanOutput{
			Status:      "BLOCKED",
			Reason:      reason,
			BlockerType: &blocker,
			Waves:       []worktrees.Wave{},
			Conflicts:   []worktrees.Conflict{},
			Summary:     worktrees.Summary{},
		}
	}

	policy, err := worktrees.LoadPolicy(*policyPath)
	if err != nil {
		plan := blockedPlanOutput(fmt.Sprintf("Unable to load worktree policy: %v", err))
		out := worktrees.Execute(taskFileZeroValue(), plan, *repoRoot, *baseBranch, *worktreeRoot, *apply)
		next := recommendedWorktreePlanCommand(*tasksFile, *policyPath)
		writeExecution(plan, out, next)
		return 2
	}
	taskFile, err := worktrees.LoadTaskFile(*tasksFile)
	if err != nil {
		plan := blockedPlanOutput(fmt.Sprintf("Unable to load task file: %v", err))
		out := worktrees.Execute(taskFileZeroValue(), plan, *repoRoot, *baseBranch, *worktreeRoot, *apply)
		next := recommendedWorktreePlanCommand(*tasksFile, *policyPath)
		writeExecution(plan, out, next)
		return 2
	}
	plan := worktrees.Plan(policy, taskFile)
	result := worktrees.Execute(taskFile, plan, *repoRoot, *baseBranch, *worktreeRoot, *apply)

	next := recommendedSyncCommand(*tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
	if plan.Status == "BLOCKED" {
		next = recommendedWorktreePlanCommand(*tasksFile, *policyPath)
	} else if result.Status == "BLOCKED" {
		next = recommendedWorktreeExecCommand(*tasksFile, *policyPath)
	}
	writeExecution(plan, result, next)
	if plan.Status == "BLOCKED" || result.Status == "BLOCKED" {
		return 2
	}
	return 0
}
func runSync(args []string) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tasksFile := fs.String("tasks-file", "", "path to task file JSON")
	policyPath := fs.String("policy", "", "path to worktree policy JSON")
	repoRoot := fs.String("repo-root", ".", "git repository root")
	baseBranch := fs.String("base-branch", "main", "base branch to merge into")
	worktreeRoot := fs.String("worktree-root", statePath("worktrees", "runs"), "root path for created worktrees")
	joinInput := fs.String("join-input", "", "path to join input JSON (required when worktree policy requires sync point)")
	joinPolicyPath := fs.String("join-policy", "", "path to subagent policy JSON for join checks")
	joinPhase := fs.String("join-phase", "verify", "phase name used for join check")
	cleanup := fs.Bool("cleanup", true, "remove synced worktrees and delete merged branches")
	apply := fs.Bool("apply", false, "execute git sync commands (default dry-run)")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}
	if strings.TrimSpace(*tasksFile) == "" {
		writeCommandError("sync", "--tasks-file is required", nil)
		return 2
	}

	writeSync := func(plan worktrees.PlanOutput, joinResult *subagents.JoinCheckOutput, syncOut worktrees.SyncOutput, next string) {
		type combined struct {
			Plan                   worktrees.PlanOutput       `json:"plan"`
			Join                   *subagents.JoinCheckOutput `json:"join,omitempty"`
			Sync                   worktrees.SyncOutput       `json:"sync"`
			RecommendedNextCommand *string                    `json:"recommendedNextCommand,omitempty"`
		}
		writeJSON(combined{Plan: plan, Join: joinResult, Sync: syncOut, RecommendedNextCommand: &next})
	}
	blockedPlanOutput := func(reason string) worktrees.PlanOutput {
		blocker := "invalid-input"
		return worktrees.PlanOutput{
			Status:      "BLOCKED",
			Reason:      reason,
			BlockerType: &blocker,
			Waves:       []worktrees.Wave{},
			Conflicts:   []worktrees.Conflict{},
			Summary:     worktrees.Summary{},
		}
	}

	policy, err := worktrees.LoadPolicy(*policyPath)
	if err != nil {
		plan := blockedPlanOutput(fmt.Sprintf("Unable to load worktree policy: %v", err))
		out := worktrees.Sync(taskFileZeroValue(), plan, *repoRoot, *baseBranch, *worktreeRoot, *apply, *cleanup, false, false)
		next := recommendedWorktreePlanCommand(*tasksFile, *policyPath)
		writeSync(plan, nil, out, next)
		return 2
	}
	taskFile, err := worktrees.LoadTaskFile(*tasksFile)
	if err != nil {
		plan := blockedPlanOutput(fmt.Sprintf("Unable to load task file: %v", err))
		out := worktrees.Sync(taskFileZeroValue(), plan, *repoRoot, *baseBranch, *worktreeRoot, *apply, *cleanup, false, false)
		next := recommendedWorktreePlanCommand(*tasksFile, *policyPath)
		writeSync(plan, nil, out, next)
		return 2
	}
	plan := worktrees.Plan(policy, taskFile)

	var joinResult *subagents.JoinCheckOutput
	syncPointApproved := !policy.Parallel.RequireSyncPointBeforeMerge
	if policy.Parallel.RequireSyncPointBeforeMerge {
		if strings.TrimSpace(*joinInput) == "" {
			syncOut := worktrees.Sync(taskFile, plan, *repoRoot, *baseBranch, *worktreeRoot, *apply, *cleanup, true, false)
			next := recommendedSyncNextCommand(plan, syncOut, *tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
			writeSync(plan, nil, syncOut, next)
			return 2
		}
		if strings.TrimSpace(*joinPolicyPath) == "" {
			syncOut := worktrees.SyncOutput{
				Status:     "BLOCKED",
				Reason:     "--join-policy is required when sync-point enforcement is enabled",
				DryRun:     !*apply,
				Operations: []worktrees.SyncOperation{},
			}
			next := recommendedSyncNextCommand(plan, syncOut, *tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
			writeSync(plan, nil, syncOut, next)
			return 2
		}
		subPolicy, err := subagents.LoadPolicy(*joinPolicyPath)
		if err != nil {
			syncOut := worktrees.SyncOutput{
				Status:     "BLOCKED",
				Reason:     fmt.Sprintf("Unable to load subagent policy: %v", err),
				DryRun:     !*apply,
				Operations: []worktrees.SyncOperation{},
			}
			next := recommendedSyncNextCommand(plan, syncOut, *tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
			writeSync(plan, nil, syncOut, next)
			return 2
		}
		input, err := subagents.LoadJoinInput(*joinInput)
		if err != nil {
			syncOut := worktrees.SyncOutput{
				Status:     "BLOCKED",
				Reason:     fmt.Sprintf("Unable to load join input: %v", err),
				DryRun:     !*apply,
				Operations: []worktrees.SyncOperation{},
			}
			next := recommendedSyncNextCommand(plan, syncOut, *tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
			writeSync(plan, nil, syncOut, next)
			return 2
		}
		result := subagents.JoinCheck(subPolicy, *joinPhase, input)
		joinResult = &result
		syncPointApproved = result.Status == "OK" && result.JoinDecision == "mergeable"
	}

	syncOut := worktrees.Sync(
		taskFile,
		plan,
		*repoRoot,
		*baseBranch,
		*worktreeRoot,
		*apply,
		*cleanup,
		policy.Parallel.RequireSyncPointBeforeMerge,
		syncPointApproved,
	)

	next := recommendedSyncNextCommand(plan, syncOut, *tasksFile, *policyPath, *repoRoot, *baseBranch, *worktreeRoot)
	writeSync(plan, joinResult, syncOut, next)
	if plan.Status == "BLOCKED" || syncOut.Status == "BLOCKED" {
		return 2
	}
	return 0
}

func taskFileZeroValue() worktrees.TaskFile {
	return worktrees.TaskFile{Tasks: []worktrees.Task{}}
}

type applyOutput struct {
	Status                 string           `json:"status"`
	Reason                 string           `json:"reason"`
	ChangeDir              *string          `json:"changeDir"`
	Enforcement            string           `json:"enforcementLevel"`
	Precheck               gates.GateOutput `json:"precheck"`
	Command                []string         `json:"command"`
	ExitCode               *int             `json:"exitCode,omitempty"`
	Stdout                 *string          `json:"stdout,omitempty"`
	Stderr                 *string          `json:"stderr,omitempty"`
	DryRun                 bool             `json:"dryRun"`
	RecommendedNextCommand *string          `json:"recommendedNextCommand,omitempty"`
}

func runApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	enforcement := fs.String("enforcement", "strict", "enforcement level: assist|warn|strict")
	config := fs.String("config", "", "path to gate config JSON")
	dryRun := fs.Bool("dry-run", false, "run precheck only; do not execute command")
	if !parseFlags(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		reason := fmt.Sprintf("Unable to resolve change context: %v", err)
		out := applyOutput{
			Status:      "BLOCKED",
			Reason:      reason,
			ChangeDir:   nil,
			Enforcement: *enforcement,
			Precheck:    blockedGateForChangeContext("apply", *enforcement, err),
			Command:     fs.Args(),
			DryRun:      *dryRun,
		}
		writeJSON(out)
		return 2
	}

	precheck := gates.GateCheck(resolvedChangeDir, "apply", *enforcement, *config)
	next := statusCommandForChange(resolvedChangeDir, *enforcement)
	if precheck.Status == "BLOCKED" {
		out := applyOutput{
			Status:      "BLOCKED",
			Reason:      precheck.Reason,
			ChangeDir:   &resolvedChangeDir,
			Enforcement: *enforcement,
			Precheck:    precheck,
			Command:     fs.Args(),
			DryRun:      *dryRun,
		}
		out.RecommendedNextCommand = precheck.RecommendedNextCommand
		writeJSON(out)
		return 2
	}

	command := fs.Args()
	if len(command) == 0 {
		reason := "apply command is required; pass command args after --"
		out := applyOutput{
			Status:      "BLOCKED",
			Reason:      reason,
			ChangeDir:   &resolvedChangeDir,
			Enforcement: *enforcement,
			Precheck:    precheck,
			Command:     command,
			DryRun:      *dryRun,
		}
		out.RecommendedNextCommand = &next
		writeJSON(out)
		return 2
	}

	if *dryRun {
		status := "OK"
		reason := "Apply precheck passed; dry run only"
		if precheck.Status == "WARN" {
			status = "WARN"
			reason = "Apply precheck returned WARN; dry run only"
		}
		out := applyOutput{
			Status:      status,
			Reason:      reason,
			ChangeDir:   &resolvedChangeDir,
			Enforcement: *enforcement,
			Precheck:    precheck,
			Command:     command,
			DryRun:      true,
		}
		out.RecommendedNextCommand = &next
		writeJSON(out)
		return 0
	}

	cmd := exec.Command(command[0], command[1:]...)
	stdoutBuf := newCappedBuffer(maxApplyCommandOutputBytes)
	stderrBuf := newCappedBuffer(maxApplyCommandOutputBytes)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf
	err = cmd.Run()
	stdout := stdoutBuf.String()
	stderr := stderrBuf.String()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			reason := fmt.Sprintf("Unable to execute apply command: %v", err)
			out := applyOutput{
				Status:      "BLOCKED",
				Reason:      reason,
				ChangeDir:   &resolvedChangeDir,
				Enforcement: *enforcement,
				Precheck:    precheck,
				Command:     command,
				Stderr:      &stderr,
				DryRun:      false,
			}
			out.RecommendedNextCommand = &next
			writeJSON(out)
			return 2
		}
	}

	status := "OK"
	reason := "Apply command completed"
	if exitCode != 0 {
		status = "BLOCKED"
		reason = fmt.Sprintf("Apply command exited non-zero: %d", exitCode)
	} else if precheck.Status == "WARN" {
		status = "WARN"
		reason = "Apply precheck returned WARN; command executed"
	}

	out := applyOutput{
		Status:      status,
		Reason:      reason,
		ChangeDir:   &resolvedChangeDir,
		Enforcement: *enforcement,
		Precheck:    precheck,
		Command:     command,
		ExitCode:    &exitCode,
		Stdout:      &stdout,
		Stderr:      &stderr,
		DryRun:      false,
	}
	out.RecommendedNextCommand = &next
	writeJSON(out)
	if exitCode != 0 {
		return exitCode
	}
	return 0
}

type verifyOutput struct {
	Status                 string                 `json:"status"`
	Reason                 string                 `json:"reason"`
	ChangeDir              *string                `json:"changeDir"`
	Enforcement            string                 `json:"enforcementLevel"`
	Precheck               gates.GateOutput       `json:"precheck"`
	Validation             gates.ValidationOutput `json:"validation"`
	Lock                   gates.LockOutput       `json:"lock"`
	RecommendedNextCommand *string                `json:"recommendedNextCommand,omitempty"`
}

func runVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	enforcement := fs.String("enforcement", "strict", "enforcement level: assist|warn|strict")
	config := fs.String("config", "", "path to gate config JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		reason := fmt.Sprintf("Unable to resolve change context: %v", err)
		out := verifyOutput{
			Status:      "BLOCKED",
			Reason:      reason,
			ChangeDir:   nil,
			Enforcement: *enforcement,
			Precheck:    blockedGateForChangeContext("verify", *enforcement, err),
			Validation:  blockedValidationForChangeContext("verify", *enforcement, err),
			Lock: gates.LockOutput{
				Status:       "BLOCKED",
				Reason:       reason,
				LockDecision: "reopen",
				EvidenceErrors: []gates.Issue{{
					Code:    "INVALID_INPUT",
					Message: reason,
					Path:    "change",
				}},
			},
		}
		writeJSON(out)
		return 2
	}

	next := statusCommandForChange(resolvedChangeDir, *enforcement)
	precheck := gates.GateCheck(resolvedChangeDir, "verify", *enforcement, *config)
	validation := gates.Validate(resolvedChangeDir, "verify", *enforcement, *config)
	validation.RecommendedNextCommand = &next

	policy, policyErr := gates.LoadPolicy(*config)
	lock := gates.LockOutput{}
	if policyErr != nil {
		lock = gates.LockOutput{
			Status:       "BLOCKED",
			Reason:       fmt.Sprintf("Unable to load policy: %v", policyErr),
			LockDecision: "reopen",
			EvidenceErrors: []gates.Issue{{
				Code:    "INVALID_INPUT",
				Message: fmt.Sprintf("Unable to load policy: %v", policyErr),
				Path:    "policy",
			}},
			RecommendedNextCommand: &next,
		}
	} else {
		lock = gates.EvaluateLockDecision(resolvedChangeDir, policy)
		lock.RecommendedNextCommand = &next
	}
	lock = lockForEnforcement(lock, *enforcement)

	status := "OK"
	reason := "Verify and lock checks passed"
	if precheck.Status == "BLOCKED" {
		status = "BLOCKED"
		reason = precheck.Reason
	} else if validation.Status == "BLOCKED" {
		status = "BLOCKED"
		reason = "Verify validation failed"
	} else if lock.Status == "BLOCKED" {
		status = "BLOCKED"
		reason = lock.Reason
	} else if lock.Status == "WARN" {
		status = "WARN"
		reason = "Lock checks returned WARN"
	} else if precheck.Status == "WARN" || validation.Status == "WARN" {
		status = "WARN"
		reason = "Verify checks returned WARN"
	} else if lock.LockDecision != "resolved" {
		status = "WARN"
		reason = "Lock decision is reopen"
	}

	var recommended *string
	if precheck.RecommendedNextCommand != nil && !strings.HasPrefix(strings.TrimSpace(*precheck.RecommendedNextCommand), "gatekeeper verify") {
		recommended = precheck.RecommendedNextCommand
	} else if lock.LockDecision == "resolved" && lock.Status == "OK" && status != "BLOCKED" {
		archiveNext := fmt.Sprintf("gatekeeper archive --change \"%s\"", resolvedChangeDir)
		recommended = &archiveNext
	} else {
		recommended = &next
	}

	out := verifyOutput{
		Status:                 status,
		Reason:                 reason,
		ChangeDir:              &resolvedChangeDir,
		Enforcement:            *enforcement,
		Precheck:               precheck,
		Validation:             validation,
		Lock:                   lock,
		RecommendedNextCommand: recommended,
	}
	writeJSON(out)
	if status == "BLOCKED" {
		return 2
	}
	return 0
}

func runContinue(args []string) int {
	fs := flag.NewFlagSet("continue", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	artifactPath := fs.String("artifacts", "", "path to workflow artifacts JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		blockerType := "invalid-change-context"
		out := workflow.ContinueOutput{
			Status:      "BLOCKED",
			Reason:      fmt.Sprintf("Unable to resolve change context: %v", err),
			BlockerType: &blockerType,
			Artifacts:   []workflow.ArtifactStatus{},
		}
		writeJSON(out)
		return 2
	}

	next := statusCommandForChange(resolvedChangeDir, "strict")
	path := *artifactPath
	if strings.TrimSpace(path) == "" {
		path = workflow.DefaultArtifactPath(resolvedChangeDir)
	}

	file, err := workflow.LoadArtifactFile(path)
	if err != nil {
		blockerType := "invalid-artifact-file"
		out := workflow.ContinueOutput{
			Status:      "BLOCKED",
			Reason:      fmt.Sprintf("Unable to load workflow artifacts: %v", err),
			BlockerType: &blockerType,
			Artifacts:   []workflow.ArtifactStatus{},
		}
		out.RecommendedNextCommand = &next
		writeJSON(out)
		return 2
	}

	out := workflow.Continue(file)
	out.RecommendedNextCommand = &next
	writeJSON(out)
	if out.Status == "BLOCKED" {
		return 2
	}
	return 0
}

func runFF(args []string) int {
	fs := flag.NewFlagSet("ff", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	artifactPath := fs.String("artifacts", "", "path to workflow artifacts JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		blockerType := "invalid-change-context"
		out := workflow.FFOutput{
			Status:       "BLOCKED",
			Reason:       fmt.Sprintf("Unable to resolve change context: %v", err),
			BlockerType:  &blockerType,
			AdvanceOrder: []string{},
			Artifacts:    []workflow.ArtifactStatus{},
		}
		writeJSON(out)
		return 2
	}

	next := statusCommandForChange(resolvedChangeDir, "strict")
	path := *artifactPath
	if strings.TrimSpace(path) == "" {
		path = workflow.DefaultArtifactPath(resolvedChangeDir)
	}

	file, err := workflow.LoadArtifactFile(path)
	if err != nil {
		blockerType := "invalid-artifact-file"
		out := workflow.FFOutput{
			Status:       "BLOCKED",
			Reason:       fmt.Sprintf("Unable to load workflow artifacts: %v", err),
			BlockerType:  &blockerType,
			AdvanceOrder: []string{},
			Artifacts:    []workflow.ArtifactStatus{},
		}
		out.RecommendedNextCommand = &next
		writeJSON(out)
		return 2
	}

	out := workflow.FF(file)
	out.RecommendedNextCommand = &next
	writeJSON(out)
	if out.Status == "BLOCKED" {
		return 2
	}
	return 0
}

type statusGateChecks struct {
	Apply  gates.GateOutput `json:"apply"`
	Verify gates.GateOutput `json:"verify"`
	Lock   gates.GateOutput `json:"lock"`
}

type statusOutput struct {
	Status                 string                   `json:"status"`
	Change                 *string                  `json:"change"`
	ChangeDir              *string                  `json:"changeDir"`
	EnforcementLevel       string                   `json:"enforcementLevel"`
	Reason                 string                   `json:"reason"`
	GateChecks             statusGateChecks         `json:"gateChecks"`
	Lock                   gates.LockOutput         `json:"lock"`
	Continue               *workflow.ContinueOutput `json:"continue,omitempty"`
	ContinuePath           *string                  `json:"continuePath,omitempty"`
	ContinueError          *string                  `json:"continueError,omitempty"`
	RecommendedNextCommand *string                  `json:"recommendedNextCommand,omitempty"`
}

func runStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	enforcement := fs.String("enforcement", "strict", "enforcement level: assist|warn|strict")
	config := fs.String("config", "", "path to gate config JSON")
	artifactPath := fs.String("artifacts", "", "path to workflow artifacts JSON")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		reason := fmt.Sprintf("Unable to resolve change context: %v", err)
		next := "gatekeeper new <change-id>"
		blockerType := "invalid-change-context"
		blockedGate := func(phase string) gates.GateOutput {
			return gates.GateOutput{
				Status:               "BLOCKED",
				Phase:                phase,
				EnforcementLevel:     *enforcement,
				BlockerType:          &blockerType,
				Reason:               reason,
				MissingPrerequisites: []string{},
				EvidenceErrors: []gates.Issue{{
					Code:    "INVALID_INPUT",
					Message: reason,
					Path:    "change",
				}},
				LockDecision:           "reopen",
				RecommendedNextCommand: &next,
			}
		}
		out := statusOutput{
			Status:           "BLOCKED",
			Change:           nil,
			ChangeDir:        nil,
			EnforcementLevel: *enforcement,
			Reason:           reason,
			GateChecks: statusGateChecks{
				Apply:  blockedGate("apply"),
				Verify: blockedGate("verify"),
				Lock:   blockedGate("lock"),
			},
			Lock: gates.LockOutput{
				Status:       "BLOCKED",
				BlockerType:  &blockerType,
				Reason:       reason,
				LockDecision: "reopen",
				EvidenceErrors: []gates.Issue{{
					Code:    "INVALID_INPUT",
					Message: reason,
					Path:    "change",
				}},
				RecommendedNextCommand: &next,
			},
			RecommendedNextCommand: &next,
		}
		writeJSON(out)
		return 2
	}

	statusNext := statusCommandForChange(resolvedChangeDir, *enforcement)
	policy, err := gates.LoadPolicy(*config)
	if err != nil {
		reason := fmt.Sprintf("Unable to load policy: %v", err)
		change := filepath.Base(resolvedChangeDir)
		blockerType := "invalid-input"
		blockedGate := func(phase string) gates.GateOutput {
			return gates.GateOutput{
				Status:               "BLOCKED",
				Phase:                phase,
				EnforcementLevel:     *enforcement,
				BlockerType:          &blockerType,
				Reason:               reason,
				MissingPrerequisites: []string{},
				EvidenceErrors: []gates.Issue{{
					Code:    "INVALID_INPUT",
					Message: reason,
					Path:    "policy",
				}},
				LockDecision:           "reopen",
				RecommendedNextCommand: &statusNext,
			}
		}
		out := statusOutput{
			Status:           "BLOCKED",
			Change:           &change,
			ChangeDir:        &resolvedChangeDir,
			EnforcementLevel: *enforcement,
			Reason:           reason,
			GateChecks: statusGateChecks{
				Apply:  blockedGate("apply"),
				Verify: blockedGate("verify"),
				Lock:   blockedGate("lock"),
			},
			Lock: gates.LockOutput{
				Status:       "BLOCKED",
				Reason:       reason,
				LockDecision: "reopen",
				EvidenceErrors: []gates.Issue{{
					Code:    "INVALID_INPUT",
					Message: reason,
					Path:    "policy",
				}},
				RecommendedNextCommand: &statusNext,
			},
			RecommendedNextCommand: &statusNext,
		}
		writeJSON(out)
		return 2
	}

	applyResult := gates.GateCheck(resolvedChangeDir, "apply", *enforcement, *config)
	verifyResult := gates.GateCheck(resolvedChangeDir, "verify", *enforcement, *config)
	lockResult := gates.GateCheck(resolvedChangeDir, "lock", *enforcement, *config)
	lockDecision := gates.EvaluateLockDecision(resolvedChangeDir, policy)
	lockDecision = lockForEnforcement(lockDecision, *enforcement)

	var continueOut *workflow.ContinueOutput
	var continuePath *string
	var continueErr *string
	path := strings.TrimSpace(*artifactPath)
	if path == "" {
		path = workflow.DefaultArtifactPath(resolvedChangeDir)
	}
	continuePath = &path
	file, err := workflow.LoadArtifactFile(path)
	if err != nil {
		reason := fmt.Sprintf("Unable to load workflow artifacts: %v", err)
		continueErr = &reason
	} else {
		out := workflow.Continue(file)
		continueOut = &out
	}
	if applyResult.Status != "BLOCKED" && hasReadyArtifact(continueOut) {
		verifyResult = deferDownstreamGate(verifyResult)
		lockResult = deferDownstreamGate(lockResult)
		lockDecision = deferDownstreamLock(lockDecision)
	}

	status := "OK"
	reason := "All status checks passed"
	if applyResult.Status == "BLOCKED" || verifyResult.Status == "BLOCKED" || lockResult.Status == "BLOCKED" || lockDecision.Status == "BLOCKED" {
		status = "BLOCKED"
		reason = firstBlockedReason(applyResult, verifyResult, lockResult, lockDecision)
	} else if applyResult.Status == "WARN" || verifyResult.Status == "WARN" || lockResult.Status == "WARN" || lockDecision.Status == "WARN" {
		status = "WARN"
		reason = "One or more phase checks returned WARN"
	} else if lockDecision.LockDecision != "resolved" {
		status = "WARN"
		reason = "Lock decision is reopen"
	} else if continueErr != nil {
		status = "WARN"
		reason = "Workflow artifacts unavailable for continue/ff guidance"
	}

	next := recommendedStatusCommand(resolvedChangeDir, *enforcement, applyResult, verifyResult, lockResult, lockDecision, continueOut)
	change := filepath.Base(resolvedChangeDir)
	result := statusOutput{
		Status:                 status,
		Change:                 &change,
		ChangeDir:              &resolvedChangeDir,
		EnforcementLevel:       *enforcement,
		Reason:                 reason,
		GateChecks:             statusGateChecks{Apply: applyResult, Verify: verifyResult, Lock: lockResult},
		Lock:                   lockDecision,
		Continue:               continueOut,
		ContinuePath:           continuePath,
		ContinueError:          continueErr,
		RecommendedNextCommand: next,
	}
	writeJSON(result)
	if result.Status == "BLOCKED" {
		return 2
	}
	return 0
}

type archiveOutput struct {
	Status                 string           `json:"status"`
	Forced                 bool             `json:"forced"`
	Reason                 string           `json:"reason"`
	Change                 *string          `json:"change"`
	ChangeDir              *string          `json:"changeDir"`
	ArchivedTo             *string          `json:"archivedTo"`
	ArchiveRoot            string           `json:"archiveRoot"`
	Lock                   gates.LockOutput `json:"lock"`
	LockDecision           string           `json:"lockDecision"`
	RecommendedNextCommand *string          `json:"recommendedNextCommand,omitempty"`
}

func runArchive(args []string) int {
	fs := flag.NewFlagSet("archive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changePath := fs.String("change", "", "change directory")
	changeID := fs.String("change-id", "", "change id under specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	config := fs.String("config", "", "path to gate config JSON")
	archiveRoot := fs.String("archive-root", "", "archive destination root (default: <specs-root>/archive)")
	force := fs.Bool("force", false, "archive even when lock decision is not resolved")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeDir, err := specs.ResolveChangeDir(*changePath, *changeID, *specsRoot)
	if err != nil {
		reason := fmt.Sprintf("Unable to resolve change context: %v", err)
		out := archiveOutput{
			Status:      "BLOCKED",
			Forced:      *force,
			Reason:      reason,
			Change:      nil,
			ChangeDir:   nil,
			ArchivedTo:  nil,
			ArchiveRoot: archiveRootValue(*archiveRoot, *specsRoot),
			Lock: gates.LockOutput{
				Status:       "BLOCKED",
				Reason:       reason,
				LockDecision: "reopen",
			},
			LockDecision: "reopen",
		}
		writeJSON(out)
		return 2
	}

	next := statusCommandForChange(resolvedChangeDir, "strict")
	_, policyErr := gates.LoadPolicy(*config)
	var verify gates.GateOutput
	var lock gates.LockOutput
	if policyErr != nil {
		reason := fmt.Sprintf("Unable to load policy: %v", policyErr)
		change := detectChangeIDForArchive(resolvedChangeDir)
		lock = gates.LockOutput{
			Status:       "BLOCKED",
			Reason:       reason,
			LockDecision: "reopen",
			EvidenceErrors: []gates.Issue{{
				Code:    "INVALID_INPUT",
				Message: reason,
				Path:    "policy",
			}},
			RecommendedNextCommand: &next,
		}
		if !*force {
			out := archiveOutput{
				Status:       "BLOCKED",
				Forced:       *force,
				Reason:       reason,
				Change:       &change,
				ChangeDir:    &resolvedChangeDir,
				ArchivedTo:   nil,
				ArchiveRoot:  archiveRootValue(*archiveRoot, *specsRoot),
				Lock:         lock,
				LockDecision: "reopen",
			}
			writeJSON(out)
			return 2
		}
	} else {
		verify = gates.GateCheck(resolvedChangeDir, "verify", "strict", *config)
		lock = lockOutputFromGateCheck(gates.GateCheck(resolvedChangeDir, "lock", "strict", *config))
	}
	if !*force && verify.Status == "BLOCKED" {
		reason := fmt.Sprintf("Archive requires verify checks to pass: %s", verify.Reason)
		change := detectChangeIDForArchive(resolvedChangeDir)
		recommended := verify.RecommendedNextCommand
		if recommended == nil {
			recommended = &next
		}
		out := archiveOutput{
			Status:                 "BLOCKED",
			Forced:                 *force,
			Reason:                 reason,
			Change:                 &change,
			ChangeDir:              &resolvedChangeDir,
			ArchivedTo:             nil,
			ArchiveRoot:            archiveRootValue(*archiveRoot, *specsRoot),
			Lock:                   lock,
			LockDecision:           lock.LockDecision,
			RecommendedNextCommand: recommended,
		}
		writeJSON(out)
		return 2
	}
	if !*force && (lock.Status == "BLOCKED" || lock.LockDecision != "resolved") {
		reason := "Archive requires lock decision resolved (use --force to override)"
		change := detectChangeIDForArchive(resolvedChangeDir)
		out := archiveOutput{
			Status:       "BLOCKED",
			Forced:       *force,
			Reason:       reason,
			Change:       &change,
			ChangeDir:    &resolvedChangeDir,
			ArchivedTo:   nil,
			ArchiveRoot:  archiveRootValue(*archiveRoot, *specsRoot),
			Lock:         lock,
			LockDecision: lock.LockDecision,
		}
		writeJSON(out)
		return 2
	}

	change := detectChangeIDForArchive(resolvedChangeDir)
	root := archiveRootValue(*archiveRoot, *specsRoot)
	if err := os.MkdirAll(root, 0o755); err != nil {
		reason := fmt.Sprintf("Unable to create archive root: %v", err)
		out := archiveOutput{
			Status:       "BLOCKED",
			Forced:       *force,
			Reason:       reason,
			Change:       &change,
			ChangeDir:    &resolvedChangeDir,
			ArchivedTo:   nil,
			ArchiveRoot:  root,
			Lock:         lock,
			LockDecision: lock.LockDecision,
		}
		writeJSON(out)
		return 2
	}

	dest, err := nextArchiveDestination(root, change, time.Now().UTC())
	if err != nil {
		reason := fmt.Sprintf("Unable to allocate archive destination: %v", err)
		out := archiveOutput{
			Status:       "BLOCKED",
			Forced:       *force,
			Reason:       reason,
			Change:       &change,
			ChangeDir:    &resolvedChangeDir,
			ArchivedTo:   nil,
			ArchiveRoot:  root,
			Lock:         lock,
			LockDecision: lock.LockDecision,
		}
		writeJSON(out)
		return 2
	}

	if err := renameOrCopy(resolvedChangeDir, dest); err != nil {
		reason := fmt.Sprintf("Unable to archive change directory: %v", err)
		out := archiveOutput{
			Status:       "BLOCKED",
			Forced:       *force,
			Reason:       reason,
			Change:       &change,
			ChangeDir:    &resolvedChangeDir,
			ArchivedTo:   nil,
			ArchiveRoot:  root,
			Lock:         lock,
			LockDecision: lock.LockDecision,
		}
		writeJSON(out)
		return 2
	}

	clearCurrentChangeIfMatches(*specsRoot, change)
	out := archiveOutput{
		Status:       "OK",
		Forced:       *force,
		Reason:       "Change archived",
		Change:       &change,
		ChangeDir:    &resolvedChangeDir,
		ArchivedTo:   &dest,
		ArchiveRoot:  root,
		Lock:         lock,
		LockDecision: lock.LockDecision,
	}
	writeJSON(out)
	return 0
}

func renameOrCopy(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return copyDir(src, dst)
	}
	return err
}

func copyDir(src, dst string) error {
	si, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, si.Mode()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			if err := copyFile(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()
	srcInfo, err := srcFile.Stat()
	if err != nil {
		return err
	}
	dstFile, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, srcInfo.Mode())
	if err != nil {
		return err
	}
	defer dstFile.Close()
	_, err = io.Copy(dstFile, srcFile)
	return err
}

func lockOutputFromGateCheck(check gates.GateOutput) gates.LockOutput {
	return gates.LockOutput{
		Status:                 check.Status,
		BlockerType:            check.BlockerType,
		Reason:                 check.Reason,
		LockDecision:           check.LockDecision,
		EvidenceErrors:         append([]gates.Issue{}, check.EvidenceErrors...),
		RecommendedNextCommand: check.RecommendedNextCommand,
	}
}

type initPromptsOutput struct {
	Status                 string   `json:"status"`
	Reason                 string   `json:"reason"`
	TemplatesDir           string   `json:"templatesDir"`
	Destination            string   `json:"destination"`
	DryRun                 bool     `json:"dryRun"`
	Planned                []string `json:"planned"`
	Written                []string `json:"written"`
	Skipped                []string `json:"skipped"`
	RecommendedNextCommand *string  `json:"recommendedNextCommand,omitempty"`
}

const defaultInitGatesPolicyJSON = `{
  "version": 1,
  "phases": {
    "apply": {
      "required": [".change.json", "acceptance-criteria.md", "tasks.md"],
      "requires_tdd_evidence": false
    },
    "verify": {
      "required": ["verification/criteria-results.json"],
      "requires_tdd_evidence": true
    },
    "lock": {
      "required": ["verification/criteria-results.json"],
      "requires_tdd_evidence": true
    }
  },
  "tdd_exempt_reasons": [
    "docs-only",
    "comment-only",
    "format-only",
    "rename-only",
    "non-runtime-config"
  ],
  "lock": {
    "high_confidence_score_threshold": 0.9,
    "default_decision": "reopen"
  }
}`

const defaultInitWorktreePolicyJSON = `{
  "version": 1,
  "classification": {
    "required_before_parallel_dispatch": true,
    "classes": ["serial", "parallel"]
  },
  "parallel": {
    "enabled": true,
    "max_active_worktrees": 4,
    "require_owner": true,
    "require_file_claims": true,
    "require_sync_point_before_merge": true
  },
  "safety": {
    "allow_shared_file_claims": false,
    "conflict_mode": "needs-human"
  }
}`

type initOutput struct {
	Status                 string   `json:"status"`
	Reason                 string   `json:"reason"`
	Root                   string   `json:"root"`
	DryRun                 bool     `json:"dryRun"`
	Planned                []string `json:"planned"`
	Written                []string `json:"written"`
	Skipped                []string `json:"skipped"`
	RecommendedNextCommand *string  `json:"recommendedNextCommand,omitempty"`
}

func runInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("root", ".", "repository root to initialize")
	dryRun := fs.Bool("dry-run", false, "preview scaffold writes without writing files")
	yes := fs.Bool("yes", false, "overwrite existing files")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	targets := []scaffoldTarget{
		{relPath: filepath.Join(".gatekeeper", "config", "gates.json"), content: defaultInitGatesPolicyJSON},
		{relPath: filepath.Join(".gatekeeper", "worktrees", "policy.json"), content: defaultInitWorktreePolicyJSON},
	}
	agentTargets, err := loadDefaultAgentTargets()
	if err != nil {
		out := initOutput{
			Status:  "BLOCKED",
			Reason:  fmt.Sprintf("Unable to load embedded agent scaffold files: %v", err),
			Root:    *root,
			DryRun:  *dryRun,
			Planned: []string{},
			Written: []string{},
			Skipped: []string{},
		}
		writeJSON(out)
		return 2
	}
	targets = append(targets, agentTargets...)

	promptTemplates, err := loadDefaultPromptTemplates()
	if err != nil {
		out := initOutput{
			Status:  "BLOCKED",
			Reason:  fmt.Sprintf("Unable to load embedded prompt templates: %v", err),
			Root:    *root,
			DryRun:  *dryRun,
			Planned: []string{},
			Written: []string{},
			Skipped: []string{},
		}
		writeJSON(out)
		return 2
	}
	for _, name := range sortedPromptTemplateNames(promptTemplates) {
		targets = append(targets, scaffoldTarget{
			relPath: filepath.Join(".gatekeeper", "prompts", name),
			content: promptTemplates[name],
		})
	}

	planned := make([]string, 0, len(targets))
	for _, target := range targets {
		planned = append(planned, filepath.Join(*root, target.relPath))
	}

	written := []string{}
	skipped := []string{}
	for _, target := range targets {
		dest := filepath.Join(*root, target.relPath)

		if _, err := os.Stat(dest); err == nil && !*yes {
			skipped = append(skipped, dest)
			continue
		}

		if *dryRun {
			continue
		}

		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			out := initOutput{
				Status:  "BLOCKED",
				Reason:  fmt.Sprintf("Unable to create destination directory for %s: %v", dest, err),
				Root:    *root,
				DryRun:  *dryRun,
				Planned: planned,
				Written: written,
				Skipped: skipped,
			}
			writeJSON(out)
			return 2
		}
		if err := os.WriteFile(dest, []byte(target.content), 0o644); err != nil {
			out := initOutput{
				Status:  "BLOCKED",
				Reason:  fmt.Sprintf("Unable to write scaffold file %s: %v", dest, err),
				Root:    *root,
				DryRun:  *dryRun,
				Planned: planned,
				Written: written,
				Skipped: skipped,
			}
			writeJSON(out)
			return 2
		}
		written = append(written, dest)
	}

	status := "OK"
	reason := "Gatekeeper scaffolding initialized"
	if *dryRun {
		reason = "Dry run complete"
	}
	if len(skipped) > 0 {
		status = "WARN"
		reason = "Some scaffold files already exist; rerun with --yes to overwrite"
	}
	next := "gatekeeper new <change-id>"

	out := initOutput{
		Status:                 status,
		Reason:                 reason,
		Root:                   *root,
		DryRun:                 *dryRun,
		Planned:                planned,
		Written:                written,
		Skipped:                skipped,
		RecommendedNextCommand: &next,
	}
	writeJSON(out)
	return 0
}

func runInitPrompts(args []string) int {
	fs := flag.NewFlagSet("init-prompts", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	destDir := fs.String("dest", filepath.Join(".gatekeeper", "prompts"), "destination directory for prompt files")
	templatesDir := fs.String("templates-dir", "", "optional source directory containing prompt templates (default: embedded)")
	dryRun := fs.Bool("dry-run", false, "preview without writing files")
	yes := fs.Bool("yes", false, "overwrite existing files")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	source := strings.TrimSpace(*templatesDir)
	templates := map[string]string{}
	if source == "" {
		source = "embedded"
		builtins, err := loadDefaultPromptTemplates()
		if err != nil {
			out := initPromptsOutput{
				Status:       "BLOCKED",
				Reason:       fmt.Sprintf("Unable to load embedded prompt templates: %v", err),
				TemplatesDir: source,
				Destination:  *destDir,
				DryRun:       *dryRun,
				Planned:      []string{},
				Written:      []string{},
				Skipped:      []string{},
			}
			writeJSON(out)
			return 2
		}
		templates = builtins
	} else {
		entries, err := os.ReadDir(source)
		if err != nil {
			out := initPromptsOutput{
				Status:       "BLOCKED",
				Reason:       fmt.Sprintf("Unable to read templates directory: %v", err),
				TemplatesDir: source,
				Destination:  *destDir,
				DryRun:       *dryRun,
				Planned:      []string{},
				Written:      []string{},
				Skipped:      []string{},
			}
			writeJSON(out)
			return 2
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".md") {
				continue
			}
			b, readErr := os.ReadFile(filepath.Join(source, name))
			if readErr != nil {
				out := initPromptsOutput{
					Status:       "BLOCKED",
					Reason:       fmt.Sprintf("Unable to read template %s: %v", filepath.Join(source, name), readErr),
					TemplatesDir: source,
					Destination:  *destDir,
					DryRun:       *dryRun,
					Planned:      []string{},
					Written:      []string{},
					Skipped:      []string{},
				}
				writeJSON(out)
				return 2
			}
			templates[name] = string(b)
		}
	}

	templateNames := sortedPromptTemplateNames(templates)
	if len(templateNames) == 0 {
		out := initPromptsOutput{
			Status:       "BLOCKED",
			Reason:       "No .md templates found in template source",
			TemplatesDir: source,
			Destination:  *destDir,
			DryRun:       *dryRun,
			Planned:      []string{},
			Written:      []string{},
			Skipped:      []string{},
		}
		writeJSON(out)
		return 2
	}

	planned := make([]string, 0, len(templateNames))
	for _, name := range templateNames {
		planned = append(planned, filepath.Join(*destDir, name))
	}

	if !*dryRun {
		if err := os.MkdirAll(*destDir, 0o755); err != nil {
			out := initPromptsOutput{
				Status:       "BLOCKED",
				Reason:       fmt.Sprintf("Unable to create destination directory: %v", err),
				TemplatesDir: source,
				Destination:  *destDir,
				DryRun:       *dryRun,
				Planned:      planned,
				Written:      []string{},
				Skipped:      []string{},
			}
			writeJSON(out)
			return 2
		}
	}

	written := []string{}
	skipped := []string{}
	for _, name := range templateNames {
		dst := filepath.Join(*destDir, name)

		if _, err := os.Stat(dst); err == nil && !*yes {
			skipped = append(skipped, dst)
			continue
		}

		if *dryRun {
			continue
		}

		if err := os.WriteFile(dst, []byte(templates[name]), 0o644); err != nil {
			out := initPromptsOutput{
				Status:       "BLOCKED",
				Reason:       fmt.Sprintf("Unable to write prompt file %s: %v", dst, err),
				TemplatesDir: source,
				Destination:  *destDir,
				DryRun:       *dryRun,
				Planned:      planned,
				Written:      written,
				Skipped:      skipped,
			}
			writeJSON(out)
			return 2
		}
		written = append(written, dst)
	}

	status := "OK"
	reason := "Prompt templates initialized"
	if *dryRun {
		reason = "Dry run complete"
	}
	if len(skipped) > 0 {
		status = "WARN"
		reason = "Some prompt files already exist; rerun with --yes to overwrite"
	}
	next := "gatekeeper status --enforcement strict"

	out := initPromptsOutput{
		Status:                 status,
		Reason:                 reason,
		TemplatesDir:           source,
		Destination:            *destDir,
		DryRun:                 *dryRun,
		Planned:                planned,
		Written:                written,
		Skipped:                skipped,
		RecommendedNextCommand: &next,
	}
	writeJSON(out)
	return 0
}

type changeOutput struct {
	Status                 string   `json:"status"`
	Change                 *string  `json:"change"`
	ChangeDir              *string  `json:"changeDir"`
	Reason                 string   `json:"reason"`
	Scaffolded             bool     `json:"scaffolded,omitempty"`
	Planned                []string `json:"planned,omitempty"`
	Written                []string `json:"written,omitempty"`
	Skipped                []string `json:"skipped,omitempty"`
	RecommendedNextCommand *string  `json:"recommendedNextCommand,omitempty"`
}

func runSelect(args []string) int {
	fs := flag.NewFlagSet("select", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	changeID := fs.String("change-id", "", "change id to track in specs/")
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	scaffold := fs.Bool("scaffold", false, "create baseline change files")
	tddRequired := fs.Bool("tdd-required", true, "set tdd.required in scaffolded .change.json")
	yes := fs.Bool("yes", false, "overwrite scaffolded files when --scaffold is used")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	resolvedChangeID := strings.TrimSpace(*changeID)
	if err := specs.ValidateChangeID(resolvedChangeID); err != nil {
		out := changeOutput{
			Status:    "BLOCKED",
			Change:    nil,
			ChangeDir: nil,
			Reason:    fmt.Sprintf("Unable to set current change: %v", err),
		}
		writeJSON(out)
		return 2
	}
	resolvedSpecsRoot := strings.TrimSpace(*specsRoot)
	if resolvedSpecsRoot == "" {
		resolvedSpecsRoot = specs.DefaultSpecsRoot
	}

	change := resolvedChangeID
	changeDir := specs.ChangeDir(resolvedSpecsRoot, change)

	written := []string{}
	skipped := []string{}
	planned := []string{}
	if *scaffold {
		changeJSON, err := defaultScaffoldChangeJSON(change, *tddRequired)
		if err != nil {
			out := changeOutput{
				Status:    "BLOCKED",
				Change:    &change,
				ChangeDir: &changeDir,
				Reason:    fmt.Sprintf("Unable to generate scaffold .change.json: %v", err),
			}
			writeJSON(out)
			return 2
		}
		targets := []scaffoldTarget{
			{relPath: ".change.json", content: changeJSON},
			{relPath: "acceptance-criteria.md", content: defaultScaffoldAcceptanceCriteriaMD},
			{relPath: "tasks.md", content: defaultScaffoldTasksMD},
			{relPath: filepath.Join("workflow", "artifacts.json"), content: defaultScaffoldArtifactsJSON},
		}

		if err := os.MkdirAll(changeDir, 0o755); err != nil {
			out := changeOutput{
				Status:     "BLOCKED",
				Change:     &change,
				ChangeDir:  &changeDir,
				Reason:     fmt.Sprintf("Unable to create change directory %s: %v", changeDir, err),
				Scaffolded: true,
				Planned:    []string{},
				Written:    []string{},
				Skipped:    []string{},
			}
			writeJSON(out)
			return 2
		}

		planned = make([]string, 0, len(targets))
		for _, target := range targets {
			dest := filepath.Join(changeDir, target.relPath)
			planned = append(planned, dest)

			if _, err := os.Stat(dest); err == nil && !*yes {
				skipped = append(skipped, dest)
				continue
			}

			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				out := changeOutput{
					Status:     "BLOCKED",
					Change:     &change,
					ChangeDir:  &changeDir,
					Reason:     fmt.Sprintf("Unable to create scaffold directory for %s: %v", dest, err),
					Scaffolded: true,
					Planned:    planned,
					Written:    written,
					Skipped:    skipped,
				}
				writeJSON(out)
				return 2
			}

			if err := os.WriteFile(dest, []byte(target.content), 0o644); err != nil {
				out := changeOutput{
					Status:     "BLOCKED",
					Change:     &change,
					ChangeDir:  &changeDir,
					Reason:     fmt.Sprintf("Unable to write scaffold file %s: %v", dest, err),
					Scaffolded: true,
					Planned:    planned,
					Written:    written,
					Skipped:    skipped,
				}
				writeJSON(out)
				return 2
			}
			written = append(written, dest)
		}
	}

	selectedChange, selectedChangeDir, err := specs.SetCurrentChange(resolvedSpecsRoot, change)
	if err != nil {
		out := changeOutput{
			Status:     "BLOCKED",
			Change:     &change,
			ChangeDir:  &changeDir,
			Reason:     fmt.Sprintf("Unable to set current change: %v", err),
			Scaffolded: *scaffold,
			Planned:    planned,
			Written:    written,
			Skipped:    skipped,
		}
		writeJSON(out)
		return 2
	}
	change = selectedChange
	changeDir = selectedChangeDir

	next := statusCommandForChange(changeDir, "strict")
	status := "OK"
	reason := "Current change updated"
	if *scaffold {
		reason = "Current change updated and scaffolded"
		if len(skipped) > 0 {
			status = "WARN"
			reason = "Current change updated; some scaffold files already exist (rerun with --yes to overwrite)"
		}
	}

	out := changeOutput{
		Status:                 status,
		Change:                 &change,
		ChangeDir:              &changeDir,
		Reason:                 reason,
		Scaffolded:             *scaffold,
		Planned:                planned,
		Written:                written,
		Skipped:                skipped,
		RecommendedNextCommand: &next,
	}
	writeJSON(out)
	return 0
}

func runNew(args []string) int {
	parsed, err := parseNewCommandArgs(args)
	if err != nil {
		writeCommandError("new", err.Error(), nil)
		return 2
	}

	resolvedChangeID := strings.TrimSpace(parsed.changeID)
	if resolvedChangeID != "" && len(parsed.positionals) > 0 {
		writeCommandError("new", fmt.Sprintf("unexpected positional arguments: %s", strings.Join(parsed.positionals, " ")), nil)
		return 2
	}
	if resolvedChangeID == "" {
		if len(parsed.positionals) == 1 {
			resolvedChangeID = strings.TrimSpace(parsed.positionals[0])
		} else if len(parsed.positionals) == 2 {
			kind := strings.TrimSpace(parsed.positionals[0])
			if kind == "change" || kind == "proposal" {
				resolvedChangeID = strings.TrimSpace(parsed.positionals[1])
			} else {
				writeCommandError("new", "for two positional arguments use: new change <id> or new proposal <id>", nil)
				return 2
			}
		} else if len(parsed.positionals) > 1 {
			writeCommandError("new", "pass one positional change id, or use: new change <id>, new proposal <id>, or --change-id", nil)
			return 2
		}
	}
	if resolvedChangeID == "" {
		writeCommandError("new", "change id is required (use --change-id or a positional id)", nil)
		return 2
	}

	resolvedSpecsRoot := strings.TrimSpace(parsed.specsRoot)
	if resolvedSpecsRoot == "" {
		resolvedSpecsRoot = specs.DefaultSpecsRoot
	}

	forward := []string{
		"--change-id", resolvedChangeID,
		"--specs-root", resolvedSpecsRoot,
		"--scaffold",
	}
	if !parsed.tddRequired {
		forward = append(forward, "--tdd-required=false")
	}
	if parsed.yes {
		forward = append(forward, "--yes")
	}
	return runSelect(forward)
}

type newCommandArgs struct {
	changeID    string
	specsRoot   string
	tddRequired bool
	yes         bool
	positionals []string
}

func parseNewCommandArgs(args []string) (newCommandArgs, error) {
	parsed := newCommandArgs{
		specsRoot:   specs.DefaultSpecsRoot,
		tddRequired: true,
		yes:         false,
		positionals: []string{},
	}

	for i := 0; i < len(args); i++ {
		raw := args[i]
		if raw == "--" {
			parsed.positionals = append(parsed.positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(raw, "--") {
			parsed.positionals = append(parsed.positionals, raw)
			continue
		}

		flagName := strings.TrimPrefix(raw, "--")
		if flagName == "" {
			return parsed, fmt.Errorf("invalid flag syntax: %s", raw)
		}

		name := flagName
		value := ""
		hasValue := false
		if eq := strings.Index(flagName, "="); eq >= 0 {
			name = flagName[:eq]
			value = flagName[eq+1:]
			hasValue = true
		}

		switch name {
		case "change-id":
			if !hasValue {
				if i+1 >= len(args) {
					return parsed, fmt.Errorf("flag needs an argument: --change-id")
				}
				i++
				value = args[i]
			}
			parsed.changeID = value
		case "specs-root":
			if !hasValue {
				if i+1 >= len(args) {
					return parsed, fmt.Errorf("flag needs an argument: --specs-root")
				}
				i++
				value = args[i]
			}
			parsed.specsRoot = value
		case "tdd-required":
			if !hasValue {
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
					if boolValue, ok := parseBoolValue(args[i+1]); ok {
						parsed.tddRequired = boolValue
						i++
						continue
					}
				}
				parsed.tddRequired = true
				continue
			}
			boolValue, ok := parseBoolValue(value)
			if !ok {
				return parsed, fmt.Errorf("invalid boolean value %q for --tdd-required", value)
			}
			parsed.tddRequired = boolValue
		case "yes":
			if !hasValue {
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
					if boolValue, ok := parseBoolValue(args[i+1]); ok {
						parsed.yes = boolValue
						i++
						continue
					}
				}
				parsed.yes = true
				continue
			}
			boolValue, ok := parseBoolValue(value)
			if !ok {
				return parsed, fmt.Errorf("invalid boolean value %q for --yes", value)
			}
			parsed.yes = boolValue
		default:
			return parsed, fmt.Errorf("flag provided but not defined: --%s", name)
		}
	}

	return parsed, nil
}

func parseBoolValue(raw string) (bool, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return false, false
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, false
	}
	return parsed, true
}

const defaultScaffoldAcceptanceCriteriaMD = `# Acceptance Criteria
- AC-001: Describe expected user-visible behavior
`

const defaultScaffoldTasksMD = `# Tasks
- [ ] Implement change
- [ ] Add/adjust tests
- [ ] Update docs if behavior changed
`

const defaultScaffoldArtifactsJSON = `{
  "version": 1,
  "artifacts": [
    {"id":"define-scope","done":true},
    {"id":"implement-change","depends_on":["define-scope"]},
    {"id":"ship-change","depends_on":["implement-change"]}
  ]
}`

func defaultScaffoldChangeJSON(changeID string, tddRequired bool) (string, error) {
	tdd := map[string]any{
		"required": tddRequired,
	}
	if !tddRequired {
		tdd["exemption"] = map[string]any{
			"reasonCode":    "docs-only",
			"justification": "No runtime behavior changes",
		}
	}

	payload := map[string]any{
		"change":           changeID,
		"status":           "in_progress",
		"enforcementLevel": "strict",
		"tdd":              tdd,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

func runCurrent(args []string) int {
	fs := flag.NewFlagSet("current", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	specsRoot := fs.String("specs-root", specs.DefaultSpecsRoot, "specs root directory")
	if !parseFlagsNoPositionals(fs, args) {
		return 2
	}

	changeID, err := specs.ReadCurrentChange(*specsRoot)
	if err != nil {
		out := changeOutput{
			Status:    "BLOCKED",
			Change:    nil,
			ChangeDir: nil,
			Reason:    fmt.Sprintf("Unable to read current change: %v", err),
		}
		writeJSON(out)
		return 2
	}

	changeDir := specs.ChangeDir(*specsRoot, changeID)
	next := statusCommandForChange(changeDir, "strict")
	out := changeOutput{
		Status:                 "OK",
		Change:                 &changeID,
		ChangeDir:              &changeDir,
		Reason:                 "Current change resolved",
		RecommendedNextCommand: &next,
	}
	writeJSON(out)
	return 0
}

func firstBlockedReason(apply gates.GateOutput, verify gates.GateOutput, lock gates.GateOutput, lockDecision gates.LockOutput) string {
	if apply.Status == "BLOCKED" {
		return apply.Reason
	}
	if verify.Status == "BLOCKED" {
		return verify.Reason
	}
	if lock.Status == "BLOCKED" {
		return lock.Reason
	}
	if lockDecision.Status == "BLOCKED" {
		return lockDecision.Reason
	}
	return "Blocked checks detected"
}

func statusCommandForChange(changeDir, enforcement string) string {
	level := strings.TrimSpace(enforcement)
	if level == "" {
		level = "strict"
	}
	return fmt.Sprintf("gatekeeper status --change \"%s\" --enforcement %s", changeDir, level)
}

func recommendedStatusCommand(
	changeDir string,
	enforcement string,
	apply gates.GateOutput,
	verify gates.GateOutput,
	lock gates.GateOutput,
	lockDecision gates.LockOutput,
	continueOut *workflow.ContinueOutput,
) *string {
	if apply.Status == "BLOCKED" {
		return nextPhaseRecoveryCommand(changeDir, enforcement, "apply", apply.RecommendedNextCommand)
	}
	if lockDecision.Status == "OK" && lockDecision.LockDecision == "resolved" && verify.Status == "OK" && lock.Status == "OK" {
		next := fmt.Sprintf("gatekeeper archive --change %q", changeDir)
		return &next
	}
	if verify.Status == "BLOCKED" {
		return nextPhaseRecoveryCommand(changeDir, enforcement, "verify", verify.RecommendedNextCommand)
	}
	if lock.Status == "BLOCKED" {
		return nextPhaseRecoveryCommand(changeDir, enforcement, "lock", lock.RecommendedNextCommand)
	}
	if lockDecision.Status == "BLOCKED" {
		if lockDecision.RecommendedNextCommand != nil && !isStatusRecommendation(*lockDecision.RecommendedNextCommand) {
			return lockDecision.RecommendedNextCommand
		}
		next := fmt.Sprintf("gatekeeper lock-evaluate --change %q", changeDir)
		return &next
	}
	if hasReadyArtifact(continueOut) {
		next := fmt.Sprintf("gatekeeper continue --change %q", changeDir)
		return &next
	}

	if apply.RecommendedNextCommand != nil && !isStatusRecommendation(*apply.RecommendedNextCommand) {
		return apply.RecommendedNextCommand
	}
	if verify.RecommendedNextCommand != nil && !isStatusRecommendation(*verify.RecommendedNextCommand) {
		return verify.RecommendedNextCommand
	}
	if lock.RecommendedNextCommand != nil && !isStatusRecommendation(*lock.RecommendedNextCommand) {
		return lock.RecommendedNextCommand
	}
	next := fmt.Sprintf("gatekeeper verify --change \"%s\" --enforcement %s", changeDir, enforcement)
	return &next
}

func nextPhaseRecoveryCommand(changeDir, enforcement, phase string, recommended *string) *string {
	if recommended != nil && !isStatusRecommendation(*recommended) {
		return recommended
	}
	next := fmt.Sprintf("gatekeeper gate-check --change %q --phase %s --enforcement %s", changeDir, phase, enforcement)
	return &next
}

func lockForEnforcement(lock gates.LockOutput, enforcement string) gates.LockOutput {
	if lock.Status != "BLOCKED" {
		return lock
	}
	if strings.TrimSpace(enforcement) == "strict" {
		return lock
	}
	lock.Status = "WARN"
	return lock
}

func hasReadyArtifact(continueOut *workflow.ContinueOutput) bool {
	return continueOut != nil && continueOut.Status == "OK" && continueOut.NextReadyArtifact != nil
}

func deferDownstreamGate(out gates.GateOutput) gates.GateOutput {
	if out.Status != "BLOCKED" || out.BlockerType == nil {
		return out
	}
	blocker := strings.TrimSpace(*out.BlockerType)
	if blocker != "missing-prerequisites" && blocker != "invalid-evidence" {
		return out
	}
	out.Status = "WARN"
	out.RecommendedNextCommand = nil
	return out
}

func deferDownstreamLock(out gates.LockOutput) gates.LockOutput {
	if out.Status != "BLOCKED" || out.BlockerType == nil {
		return out
	}
	blocker := strings.TrimSpace(*out.BlockerType)
	if blocker != "missing-prerequisites" && blocker != "invalid-evidence" {
		return out
	}
	out.Status = "WARN"
	out.RecommendedNextCommand = nil
	return out
}

func archiveRootValue(archiveRoot, specsRoot string) string {
	if strings.TrimSpace(archiveRoot) != "" {
		return archiveRoot
	}
	if strings.TrimSpace(specsRoot) == "" {
		specsRoot = specs.DefaultSpecsRoot
	}
	return filepath.Join(specsRoot, "archive")
}

func detectChangeIDForArchive(changeDir string) string {
	path := filepath.Join(changeDir, ".change.json")
	b, err := os.ReadFile(path)
	if err == nil {
		var payload map[string]any
		if json.Unmarshal(b, &payload) == nil {
			if raw, ok := payload["change"].(string); ok && specs.ValidateChangeID(raw) == nil {
				return raw
			}
		}
	}

	base := strings.TrimSpace(filepath.Base(changeDir))
	if specs.ValidateChangeID(base) == nil {
		return base
	}
	return "change"
}

func nextArchiveDestination(root, changeID string, now time.Time) (string, error) {
	prefix := fmt.Sprintf("%s-%s", now.Format("2006-01-02"), changeID)
	first := filepath.Join(root, prefix)
	if _, err := os.Stat(first); errors.Is(err, os.ErrNotExist) {
		return first, nil
	}
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(root, fmt.Sprintf("%s-%d", prefix, i))
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("unable to allocate archive path for prefix %s", prefix)
}

func clearCurrentChangeIfMatches(specsRoot, changeID string) {
	current, err := specs.ReadCurrentChange(specsRoot)
	if err != nil || current != changeID {
		return
	}
	path := filepath.Join(specsRoot, ".current-change")
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "warning: unable to clear current change pointer: %v\n", err)
	}
}

func blockedGateForChangeContext(phase, enforcement string, err error) gates.GateOutput {
	blockerType := "invalid-change-context"
	reason := fmt.Sprintf("Unable to resolve change context: %v", err)
	return gates.GateOutput{
		Status:               "BLOCKED",
		Phase:                phase,
		EnforcementLevel:     enforcement,
		BlockerType:          &blockerType,
		Reason:               reason,
		MissingPrerequisites: []string{},
		EvidenceErrors: []gates.Issue{{
			Code:    "INVALID_INPUT",
			Message: reason,
			Path:    "change",
		}},
		LockDecision:           "reopen",
		RecommendedNextCommand: nil,
	}
}

func blockedValidationForChangeContext(phase, enforcement string, err error) gates.ValidationOutput {
	reason := fmt.Sprintf("Unable to resolve change context: %v", err)
	return gates.ValidationOutput{
		Status:           "BLOCKED",
		Phase:            phase,
		EnforcementLevel: enforcement,
		LockDecision:     "reopen",
		Errors: []gates.Issue{{
			Code:    "INVALID_INPUT",
			Message: reason,
			Path:    "change",
		}},
	}
}

func filepathJoin(parts ...string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out += "/" + parts[i]
	}
	return out
}

func statePath(parts ...string) string {
	return filepathJoin(append([]string{".gatekeeper"}, parts...)...)
}

func isStatusRecommendation(command string) bool {
	return strings.HasPrefix(strings.TrimSpace(command), "gatekeeper status")
}

func ensureRepoRootCWD(args []string) ([]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	root := detectRepoRoot(args, cwd)
	if root == "" || filepath.Clean(root) == filepath.Clean(cwd) {
		return args, nil
	}
	rebased := rebasePathFlagArgs(args, cwd, root)
	if err := os.Chdir(root); err != nil {
		return nil, err
	}
	return rebased, nil
}

func detectRepoRoot(args []string, cwd string) string {
	for _, hint := range repoRootHints(args) {
		trimmed := strings.TrimSpace(hint)
		if trimmed == "" {
			continue
		}
		candidate := trimmed
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(cwd, candidate)
		}
		if root := findRepoRoot(candidate); root != "" {
			return root
		}
	}
	return findRepoRoot(cwd)
}

func repoRootHints(args []string) []string {
	if len(args) <= 1 {
		return []string{}
	}

	hints := []string{}
	for i := 1; i < len(args); i++ {
		raw := args[i]
		if raw == "--" {
			break
		}
		if !strings.HasPrefix(raw, "--") {
			continue
		}

		flagName := strings.TrimPrefix(raw, "--")
		if eq := strings.Index(flagName, "="); eq >= 0 {
			name := flagName[:eq]
			if _, ok := repoRootPathFlags[name]; ok {
				value := strings.TrimSpace(flagName[eq+1:])
				if value != "" {
					hints = append(hints, value)
				}
			}
			continue
		}

		if _, ok := repoRootPathFlags[flagName]; !ok {
			continue
		}
		if i+1 >= len(args) {
			continue
		}
		next := strings.TrimSpace(args[i+1])
		if next == "" || next == "--" || strings.HasPrefix(next, "--") {
			continue
		}
		hints = append(hints, next)
		i++
	}
	return hints
}

var repoRootPathFlags = map[string]struct{}{
	"change":        {},
	"specs-root":    {},
	"config":        {},
	"policy":        {},
	"registry":      {},
	"tasks-file":    {},
	"repo-root":     {},
	"worktree-root": {},
	"join-input":    {},
	"join-policy":   {},
	"artifacts":     {},
	"archive-root":  {},
	"root":          {},
	"dest":          {},
	"templates-dir": {},
}

func rebasePathFlagArgs(args []string, fromDir, toDir string) []string {
	rebased := append([]string{}, args...)
	for i := 1; i < len(rebased); i++ {
		raw := rebased[i]
		if raw == "--" {
			break
		}
		if !strings.HasPrefix(raw, "--") {
			continue
		}

		flagName := strings.TrimPrefix(raw, "--")
		if eq := strings.Index(flagName, "="); eq >= 0 {
			name := flagName[:eq]
			if _, ok := repoRootPathFlags[name]; !ok {
				continue
			}
			value := flagName[eq+1:]
			rebased[i] = fmt.Sprintf("--%s=%s", name, rebasePathArgValue(value, fromDir, toDir))
			continue
		}

		if _, ok := repoRootPathFlags[flagName]; !ok {
			continue
		}
		if i+1 >= len(rebased) {
			continue
		}
		next := rebased[i+1]
		if strings.TrimSpace(next) == "" || next == "--" || strings.HasPrefix(next, "--") {
			continue
		}
		rebased[i+1] = rebasePathArgValue(next, fromDir, toDir)
		i++
	}
	return rebased
}

func rebasePathArgValue(value, fromDir, toDir string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return value
	}

	absPath := trimmed
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(fromDir, absPath)
	}
	absPath = filepath.Clean(absPath)

	relPath, err := filepath.Rel(toDir, absPath)
	if err == nil {
		if relPath == "." {
			return "."
		}
		if relPath != ".." && !strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
			return relPath
		}
	}
	return absPath
}

func findRepoRoot(start string) string {
	path := filepath.Clean(start)
	for {
		if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	return ""
}

type cliErrorOutput struct {
	Status                 string  `json:"status"`
	Command                *string `json:"command,omitempty"`
	Reason                 string  `json:"reason"`
	RecommendedNextCommand *string `json:"recommendedNextCommand,omitempty"`
}

type usageOutput struct {
	Status   string   `json:"status"`
	Reason   string   `json:"reason"`
	Commands []string `json:"commands"`
}

func parseFlags(fs *flag.FlagSet, args []string) bool {
	if err := fs.Parse(args); err != nil {
		command := fs.Name()
		writeCommandError(command, err.Error(), nil)
		return false
	}
	return true
}

func parseFlagsNoPositionals(fs *flag.FlagSet, args []string) bool {
	if !parseFlags(fs, args) {
		return false
	}
	if fs.NArg() > 0 {
		writeCommandError(fs.Name(), fmt.Sprintf("unexpected positional arguments: %s", strings.Join(fs.Args(), " ")), nil)
		return false
	}
	return true
}

type versionOutput struct {
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Version string `json:"version"`
}

func writeVersionJSON() {
	writeJSON(versionOutput{
		Status:  "OK",
		Reason:  "version",
		Version: Version,
	})
}

func writeCommandError(command, reason string, recommended *string) {
	command = strings.TrimSpace(command)
	var commandPtr *string
	if command != "" {
		commandPtr = &command
	}
	writeJSON(cliErrorOutput{
		Status:                 "BLOCKED",
		Command:                commandPtr,
		Reason:                 reason,
		RecommendedNextCommand: recommended,
	})
}

func writeUsageJSON(status, reason string) {
	writeJSON(usageOutput{
		Status:   status,
		Reason:   reason,
		Commands: usageLines(),
	})
}

func writeJSON(v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to encode result: %v\n", err)
		return
	}
	fmt.Printf("%s\n", string(b))
}

func usageLines() []string {
	return []string{
		"gate-check [--change <dir> | --change-id <id>] [--specs-root <dir>] --phase <apply|verify|lock> --enforcement <assist|warn|strict> [--config <file>]",
		"validate [--change <dir> | --change-id <id>] [--specs-root <dir>] --phase <apply|verify|lock> --enforcement <assist|warn|strict> [--config <file>]",
		"lock-evaluate [--change <dir> | --change-id <id>] [--specs-root <dir>] [--config <file>]",
		"dispatch-check --phase <name> --role <name> --policy <file> --registry <file> [--tools tool1,tool2] [--fan-out n] [--delegation-depth n] [--failure-reason <code>] [--dispatch-attempts n]",
		"join-check --phase <name> --join-input <file> --policy <file>",
		"worktree-plan --tasks-file <file> [--policy <file>]",
		"worktree-exec --tasks-file <file> [--policy <file>] [--repo-root <dir>] [--base-branch <name>] [--worktree-root <dir>] [--apply]",
		"sync --tasks-file <file> [--policy <file>] [--repo-root <dir>] [--base-branch <name>] [--worktree-root <dir>] [--join-input <file>] [--join-policy <file>] [--join-phase <name>] [--cleanup] [--apply]  (join flags required when sync-point enforcement is enabled)",
		"apply [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>] [--dry-run] -- <command...>",
		"verify [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>]",
		"status [--change <dir> | --change-id <id>] [--specs-root <dir>] [--enforcement <assist|warn|strict>] [--config <file>] [--artifacts <file>]",
		"continue [--change <dir> | --change-id <id>] [--specs-root <dir>] [--artifacts <file>]",
		"ff [--change <dir> | --change-id <id>] [--specs-root <dir>] [--artifacts <file>]",
		"archive [--change <dir> | --change-id <id>] [--specs-root <dir>] [--config <file>] [--archive-root <dir>] [--force]",
		"init [--root <dir>] [--dry-run] [--yes]",
		"init-prompts [--dest <dir>] [--templates-dir <dir>] [--dry-run] [--yes]",
		"select --change-id <id> [--specs-root <dir>] [--scaffold] [--tdd-required] [--yes]",
		"new [--change-id <id> | <id> | change <id> | proposal <id>] [--specs-root <dir>] [--tdd-required] [--yes]",
		"current [--specs-root <dir>]",
		"version",
	}
}
