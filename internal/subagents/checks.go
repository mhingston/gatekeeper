package subagents

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type DispatchCheckOutput struct {
	Status             string   `json:"status"`
	Phase              string   `json:"phase"`
	Role               string   `json:"role"`
	RequestedTools     []string `json:"requested_tools"`
	Reason             string   `json:"reason"`
	BlockerType        *string  `json:"blockerType"`
	MaxFanOut          int      `json:"maxFanOut"`
	MaxDelegationDepth int      `json:"maxDelegationDepth"`
	RecommendedAction  *string  `json:"recommendedAction"`
	ExecutionMode      string   `json:"executionMode"`
	FallbackActivated  bool     `json:"fallbackActivated"`
	FallbackReason     *string  `json:"fallbackReason"`
	GateContracts      bool     `json:"gateContractsRequired"`
}

type JoinResult struct {
	Role          string `json:"role"`
	Status        string `json:"status"`
	ConflictClass string `json:"conflict_class"`
}

type JoinInput struct {
	BarrierReached bool         `json:"barrier_reached"`
	Results        []JoinResult `json:"results"`
}

type JoinCheckOutput struct {
	Status         string         `json:"status"`
	Phase          string         `json:"phase"`
	BarrierReached bool           `json:"barrier_reached"`
	ConflictCounts map[string]int `json:"conflict_counts"`
	Reason         string         `json:"reason"`
	BlockerType    *string        `json:"blockerType"`
	JoinDecision   string         `json:"joinDecision"`
}

func DispatchCheck(policy Policy, registry Registry, phase, role string, requestedTools []string, fanOut, delegationDepth int) DispatchCheckOutput {
	return DispatchCheckWithFallback(policy, registry, phase, role, requestedTools, fanOut, delegationDepth, "", 0)
}

func DispatchCheckWithFallback(
	policy Policy,
	registry Registry,
	phase,
	role string,
	requestedTools []string,
	fanOut,
	delegationDepth int,
	failureReason string,
	dispatchAttempts int,
) DispatchCheckOutput {
	normalizedTools := normalizeTools(requestedTools)
	recommended := "Review the supplied subagent policy and registry files for phase allowlists and role tool permissions"
	role = strings.TrimSpace(role)

	allow, ok := policy.Allowlist[phase]
	if !ok {
		blocker := "invalid-phase"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Phase is not allowlisted: %s", phase), blocker, &recommended)
	}

	if !isKebabCase(role) {
		blocker := "invalid-role-id"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Role must be kebab-case: %s", role), blocker, &recommended)
	}

	roleDef, ok := registry.Roles[role]
	if !ok {
		blocker := "unknown-role"
		return unknownActionDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Role is not registered: %s", role), blocker, &recommended, "subagent")
	}

	if !contains(allow.AllowedSubagents, role) {
		blocker := "phase-allowlist"
		return unknownActionDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Role %s is not allowlisted for phase %s", role, phase), blocker, &recommended, "subagent")
	}

	if fanOut <= 0 {
		blocker := "invalid-fanout"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Requested fan-out must be >= 1, got %d", fanOut), blocker, &recommended)
	}

	if fanOut > policy.Parallelism.MaxFanOut {
		blocker := "fanout-limit"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Requested fan-out %d exceeds max_fan_out %d", fanOut, policy.Parallelism.MaxFanOut), blocker, &recommended)
	}

	if delegationDepth <= 0 {
		blocker := "invalid-delegation-depth"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Requested delegation depth must be >= 1, got %d", delegationDepth), blocker, &recommended)
	}

	if delegationDepth > policy.Parallelism.MaxDelegationDepth {
		blocker := "delegation-depth-limit"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Requested delegation depth %d exceeds max_delegation_depth %d", delegationDepth, policy.Parallelism.MaxDelegationDepth), blocker, &recommended)
	}

	for _, tool := range normalizedTools {
		if contains(roleDef.ForbiddenTools, tool) {
			blocker := "forbidden-tool"
			return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Tool %s is forbidden for role %s", tool, role), blocker, &recommended)
		}
		if !contains(roleDef.AllowedTools, tool) {
			blocker := "disallowed-tool"
			return unknownActionDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Tool %s is not in allowed_tools for role %s", tool, role), blocker, &recommended, "tool")
		}
	}

	success := DispatchCheckOutput{
		Status:             "OK",
		Phase:              phase,
		Role:               role,
		RequestedTools:     normalizedTools,
		Reason:             "Dispatch policy checks passed",
		BlockerType:        nil,
		MaxFanOut:          policy.Parallelism.MaxFanOut,
		MaxDelegationDepth: policy.Parallelism.MaxDelegationDepth,
		RecommendedAction:  nil,
		ExecutionMode:      "subagent",
		FallbackActivated:  false,
		FallbackReason:     nil,
		GateContracts:      true,
	}

	reason := strings.TrimSpace(failureReason)
	if reason == "" {
		return success
	}

	if !contains(policy.Fallback.Trigger, reason) {
		blocker := "unsupported-dispatch-failure"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Dispatch failure reason is not allowlisted: %s", reason), blocker, &recommended)
	}

	retriesBeforeFallback := policy.Fallback.RetriesBeforeFallback
	if retriesBeforeFallback < 0 {
		retriesBeforeFallback = 0
	}
	if dispatchAttempts < retriesBeforeFallback {
		blocker := "retry-dispatch"
		retryRecommendation := fmt.Sprintf("Retry dispatch until attempts reach %d before fallback", retriesBeforeFallback)
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Dispatch failure %s requires retry before fallback", reason), blocker, &retryRecommendation)
	}

	mode := strings.TrimSpace(policy.Fallback.Mode)
	if mode != "single-agent" && mode != "single_agent" {
		blocker := "invalid-fallback-mode"
		return blockedDispatch(policy, phase, role, normalizedTools, fmt.Sprintf("Unsupported fallback mode: %s", mode), blocker, &recommended)
	}

	fallbackReason := reason
	fallbackAction := "Proceed in single-agent mode and keep gate-check/validate contracts before phase transition"
	return DispatchCheckOutput{
		Status:             "WARN",
		Phase:              phase,
		Role:               role,
		RequestedTools:     normalizedTools,
		Reason:             fmt.Sprintf("Dispatch failure %s degraded to single-agent mode", reason),
		BlockerType:        nil,
		MaxFanOut:          policy.Parallelism.MaxFanOut,
		MaxDelegationDepth: policy.Parallelism.MaxDelegationDepth,
		RecommendedAction:  &fallbackAction,
		ExecutionMode:      "single-agent",
		FallbackActivated:  true,
		FallbackReason:     &fallbackReason,
		GateContracts:      true,
	}
}

func blockedDispatch(
	policy Policy,
	phase string,
	role string,
	requestedTools []string,
	reason string,
	blocker string,
	recommended *string,
) DispatchCheckOutput {
	return DispatchCheckOutput{
		Status:             "BLOCKED",
		Phase:              phase,
		Role:               role,
		RequestedTools:     requestedTools,
		Reason:             reason,
		BlockerType:        &blocker,
		MaxFanOut:          policy.Parallelism.MaxFanOut,
		MaxDelegationDepth: policy.Parallelism.MaxDelegationDepth,
		RecommendedAction:  recommended,
		ExecutionMode:      "subagent",
		FallbackActivated:  false,
		FallbackReason:     nil,
		GateContracts:      true,
	}
}

func unknownActionDispatch(
	policy Policy,
	phase string,
	role string,
	requestedTools []string,
	reason string,
	blocker string,
	recommended *string,
	kind string,
) DispatchCheckOutput {
	if unknownActionStatus(policy, kind) == "BLOCKED" {
		return blockedDispatch(policy, phase, role, requestedTools, reason, blocker, recommended)
	}
	fallbackReason := reason
	fallbackAction := "Proceed in single-agent mode and keep gate-check/validate contracts before phase transition"
	return DispatchCheckOutput{
		Status:             "WARN",
		Phase:              phase,
		Role:               role,
		RequestedTools:     requestedTools,
		Reason:             reason,
		BlockerType:        nil,
		MaxFanOut:          policy.Parallelism.MaxFanOut,
		MaxDelegationDepth: policy.Parallelism.MaxDelegationDepth,
		RecommendedAction:  &fallbackAction,
		ExecutionMode:      "single-agent",
		FallbackActivated:  true,
		FallbackReason:     &fallbackReason,
		GateContracts:      true,
	}
}

func unknownActionStatus(policy Policy, kind string) string {
	level := strings.ToLower(strings.TrimSpace(policy.Enforcement.Level))
	if level == "strict" {
		return "BLOCKED"
	}
	if policy.Enforcement.FailClosed {
		return "BLOCKED"
	}
	var raw string
	if kind == "tool" {
		raw = policy.Enforcement.UnknownToolAction
	} else {
		raw = policy.Enforcement.UnknownSubagentAction
	}
	switch normalizeUnknownAction(raw) {
	case "warn", "allow":
		return "WARN"
	case "blocked":
		return "BLOCKED"
	}
	if level == "warn" || level == "assist" {
		return "WARN"
	}
	return "BLOCKED"
}

func normalizeUnknownAction(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	switch normalized {
	case "blocked", "block", "deny":
		return "blocked"
	case "warn":
		return "warn"
	case "allow":
		return "allow"
	default:
		return ""
	}
}

func JoinCheck(policy Policy, phase string, input JoinInput) JoinCheckOutput {
	counts := map[string]int{}
	allowed := make(map[string]struct{}, len(policy.Parallelism.ConflictClasses))
	for _, class := range policy.Parallelism.ConflictClasses {
		allowed[class] = struct{}{}
	}
	phase = strings.TrimSpace(phase)
	if phase == "" {
		blocker := "invalid-phase"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         "phase is required",
			BlockerType:    &blocker,
			JoinDecision:   "needs-human",
		}
	}
	phaseAllowlist, ok := policy.Allowlist[phase]
	if !ok {
		blocker := "invalid-phase"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         fmt.Sprintf("Phase is not allowlisted: %s", phase),
			BlockerType:    &blocker,
			JoinDecision:   "needs-human",
		}
	}
	if len(input.Results) == 0 {
		blocker := "missing-results"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         "Join input must include at least one delegated result",
			BlockerType:    &blocker,
			JoinDecision:   "needs-human",
		}
	}

	if policy.Parallelism.BarrierJoinRequired && !input.BarrierReached {
		blocker := "barrier-not-reached"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         "Barrier join is required before phase transition",
			BlockerType:    &blocker,
			JoinDecision:   "needs-human",
		}
	}

	seenRoles := map[string]struct{}{}
	for _, result := range input.Results {
		role := strings.TrimSpace(result.Role)
		if role == "" {
			blocker := "invalid-role-id"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         "Join result role is required",
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		if !isKebabCase(role) {
			blocker := "invalid-role-id"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Join result role must be kebab-case: %s", role),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		if !contains(phaseAllowlist.AllowedSubagents, role) {
			blocker := "phase-allowlist"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Role %s is not allowlisted for phase %s", role, phase),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		if _, exists := seenRoles[role]; exists {
			blocker := "duplicate-role-result"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Duplicate join result for role %s", role),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		seenRoles[role] = struct{}{}

		resultStatus := strings.ToUpper(strings.TrimSpace(result.Status))
		if resultStatus == "" {
			blocker := "invalid-result-status"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Missing result status from %s", role),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		if resultStatus != "OK" && resultStatus != "WARN" && resultStatus != "BLOCKED" {
			blocker := "invalid-result-status"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Unsupported result status from %s: %s", role, result.Status),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		conflictClass := strings.TrimSpace(result.ConflictClass)
		if _, ok := allowed[conflictClass]; !ok {
			blocker := "invalid-conflict-class"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Unknown conflict class from %s: %s", role, result.ConflictClass),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		if resultStatus != "OK" {
			blocker := "subagent-result-status"
			return JoinCheckOutput{
				Status:         "BLOCKED",
				Phase:          phase,
				BarrierReached: input.BarrierReached,
				ConflictCounts: counts,
				Reason:         fmt.Sprintf("Join reported non-OK subagent status from %s: %s", role, result.Status),
				BlockerType:    &blocker,
				JoinDecision:   "needs-human",
			}
		}
		counts[conflictClass]++
	}

	if counts["needs-human"] > 0 {
		blocker := "needs-human"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         "Join reported needs-human conflicts",
			BlockerType:    &blocker,
			JoinDecision:   "needs-human",
		}
	}

	if counts["rerun"] > 0 {
		blocker := "rerun"
		return JoinCheckOutput{
			Status:         "BLOCKED",
			Phase:          phase,
			BarrierReached: input.BarrierReached,
			ConflictCounts: counts,
			Reason:         "Join reported rerun conflicts",
			BlockerType:    &blocker,
			JoinDecision:   "rerun",
		}
	}

	return JoinCheckOutput{
		Status:         "OK",
		Phase:          phase,
		BarrierReached: input.BarrierReached,
		ConflictCounts: counts,
		Reason:         "Join checks passed with mergeable outputs",
		BlockerType:    nil,
		JoinDecision:   "mergeable",
	}
}

func LoadJoinInput(path string) (JoinInput, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return JoinInput{}, err
	}
	var input JoinInput
	if err := json.Unmarshal(b, &input); err != nil {
		return JoinInput{}, err
	}
	return input, nil
}

func normalizeTools(tools []string) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		trimmed := strings.TrimSpace(tool)
		if trimmed == "" {
			continue
		}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
