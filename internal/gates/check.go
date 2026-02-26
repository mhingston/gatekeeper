package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var validEnforcement = map[string]bool{
	"strict": true,
	"warn":   true,
	"assist": true,
}

type ValidationOutput struct {
	Status                 string  `json:"status"`
	Phase                  string  `json:"phase"`
	EnforcementLevel       string  `json:"enforcementLevel"`
	LockDecision           string  `json:"lockDecision"`
	Errors                 []Issue `json:"errors"`
	RecommendedNextCommand *string `json:"recommendedNextCommand,omitempty"`
}

type GateOutput struct {
	Status                 string   `json:"status"`
	Phase                  string   `json:"phase"`
	EnforcementLevel       string   `json:"enforcementLevel"`
	BlockerType            *string  `json:"blockerType"`
	Reason                 string   `json:"reason"`
	MissingPrerequisites   []string `json:"missingPrerequisites"`
	EvidenceErrors         []Issue  `json:"evidenceErrors"`
	LockDecision           string   `json:"lockDecision"`
	RecommendedNextCommand *string  `json:"recommendedNextCommand"`
}

type LockOutput struct {
	Status                 string  `json:"status"`
	BlockerType            *string `json:"blockerType"`
	Reason                 string  `json:"reason"`
	LockDecision           string  `json:"lockDecision"`
	EvidenceErrors         []Issue `json:"evidenceErrors"`
	RecommendedNextCommand *string `json:"recommendedNextCommand,omitempty"`
}

func Validate(changeDir, phase, enforcementLevel, configPath string) ValidationOutput {
	policy, err := LoadPolicy(configPath)
	if err != nil {
		return ValidationOutput{
			Status:           "BLOCKED",
			Phase:            phase,
			EnforcementLevel: enforcementLevel,
			LockDecision:     "reopen",
			Errors: []Issue{{
				Code:    "INVALID_INPUT",
				Message: fmt.Sprintf("Unable to load policy: %v", err),
				Path:    "policy",
			}},
		}
	}

	inputErrors := []Issue{}
	if _, ok := policy.Phases[phase]; !ok {
		inputErrors = append(inputErrors, Issue{
			Code:    "INVALID_INPUT",
			Message: fmt.Sprintf("Unsupported phase: %s", phase),
			Path:    "phase",
		})
	}
	if !validEnforcement[enforcementLevel] {
		inputErrors = append(inputErrors, Issue{
			Code:    "INVALID_INPUT",
			Message: fmt.Sprintf("Unsupported enforcement level: %s", enforcementLevel),
			Path:    "enforcementLevel",
		})
	}
	if len(inputErrors) > 0 {
		sortIssues(inputErrors)
		return ValidationOutput{
			Status:           "BLOCKED",
			Phase:            phase,
			EnforcementLevel: enforcementLevel,
			LockDecision:     "reopen",
			Errors:           inputErrors,
		}
	}

	issues := []Issue{}
	missingPrerequisites := listMissingPrerequisites(changeDir, policy, phase)
	lockDecision := "reopen"
	evidenceMissing := map[string]struct{}{}
	if phase == "verify" || phase == "lock" {
		evidence := ValidateChangeEvidence(changeDir, policy, phase)
		lockDecision = evidence.LockDecision
		for _, issue := range evidence.Errors {
			if issue.Code == "MISSING_EVIDENCE" {
				evidenceMissing[issue.Path] = struct{}{}
			}
		}
		issues = append(issues, evidence.Errors...)
	}
	for _, relPath := range missingPrerequisites {
		if _, exists := evidenceMissing[relPath]; exists {
			continue
		}
		issues = append(issues, Issue{
			Code:    "MISSING_PREREQUISITE",
			Message: fmt.Sprintf("Missing required artifact for %s: %s", phase, relPath),
			Path:    relPath,
		})
	}

	sortIssues(issues)
	status := "OK"
	if len(issues) > 0 {
		if enforcementLevel == "strict" {
			status = "BLOCKED"
		} else {
			status = "WARN"
		}
	}

	return ValidationOutput{
		Status:           status,
		Phase:            phase,
		EnforcementLevel: enforcementLevel,
		LockDecision:     lockDecision,
		Errors:           issues,
	}
}

func GateCheck(changeDir, phase, enforcementLevel, configPath string) GateOutput {
	policy, err := LoadPolicy(configPath)
	if err != nil {
		blockerType := "invalid-input"
		reason := fmt.Sprintf("Unable to load policy: %v", err)
		recommended := recommendedNextCommand(changeDir, normalizedPhase(phase, policy), normalizedEnforcement(enforcementLevel))
		return GateOutput{
			Status:                 "BLOCKED",
			Phase:                  phase,
			EnforcementLevel:       enforcementLevel,
			BlockerType:            &blockerType,
			Reason:                 reason,
			MissingPrerequisites:   []string{},
			EvidenceErrors:         []Issue{{Code: "INVALID_INPUT", Message: reason, Path: "policy"}},
			LockDecision:           "reopen",
			RecommendedNextCommand: &recommended,
		}
	}

	inputErrors := []Issue{}
	if _, ok := policy.Phases[phase]; !ok {
		inputErrors = append(inputErrors, Issue{
			Code:    "INVALID_INPUT",
			Message: fmt.Sprintf("Unsupported phase: %s", phase),
			Path:    "phase",
		})
	}
	if !validEnforcement[enforcementLevel] {
		inputErrors = append(inputErrors, Issue{
			Code:    "INVALID_INPUT",
			Message: fmt.Sprintf("Unsupported enforcement level: %s", enforcementLevel),
			Path:    "enforcementLevel",
		})
	}
	if len(inputErrors) > 0 {
		sortIssues(inputErrors)
		blockerType := "invalid-input"
		recommended := recommendedNextCommand(changeDir, normalizedPhase(phase, policy), normalizedEnforcement(enforcementLevel))
		return GateOutput{
			Status:                 "BLOCKED",
			Phase:                  phase,
			EnforcementLevel:       enforcementLevel,
			BlockerType:            &blockerType,
			Reason:                 joinIssueMessages(inputErrors),
			MissingPrerequisites:   []string{},
			EvidenceErrors:         inputErrors,
			LockDecision:           "reopen",
			RecommendedNextCommand: &recommended,
		}
	}

	missing := listMissingPrerequisites(changeDir, policy, phase)
	if len(missing) > 0 {
		lockDecision := "reopen"
		if phase == "lock" {
			lockDecision = strings.TrimSpace(policy.Lock.DefaultDecision)
			if lockDecision == "" {
				lockDecision = "reopen"
			}
		}
		status := "WARN"
		if enforcementLevel == "strict" {
			status = "BLOCKED"
		}
		blockerType := "missing-prerequisites"
		recommended := recommendedNextCommand(changeDir, phase, enforcementLevel)
		return GateOutput{
			Status:                 status,
			Phase:                  phase,
			EnforcementLevel:       enforcementLevel,
			BlockerType:            &blockerType,
			Reason:                 fmt.Sprintf("Missing required artifacts for %s: %s", phase, strings.Join(missing, ", ")),
			MissingPrerequisites:   missing,
			EvidenceErrors:         []Issue{},
			LockDecision:           lockDecision,
			RecommendedNextCommand: &recommended,
		}
	}

	if phase == "verify" {
		evidence := ValidateChangeEvidence(changeDir, policy, phase)
		if !evidence.OK {
			status := "WARN"
			if enforcementLevel == "strict" {
				status = "BLOCKED"
			}
			blockerType := "invalid-evidence"
			recommended := recommendedNextCommand(changeDir, phase, enforcementLevel)
			return GateOutput{
				Status:                 status,
				Phase:                  phase,
				EnforcementLevel:       enforcementLevel,
				BlockerType:            &blockerType,
				Reason:                 fmt.Sprintf("Evidence checks failed for %s", phase),
				MissingPrerequisites:   []string{},
				EvidenceErrors:         evidence.Errors,
				LockDecision:           "reopen",
				RecommendedNextCommand: &recommended,
			}
		}
		return GateOutput{
			Status:                 "OK",
			Phase:                  phase,
			EnforcementLevel:       enforcementLevel,
			BlockerType:            nil,
			Reason:                 fmt.Sprintf("All checks passed for %s", phase),
			MissingPrerequisites:   []string{},
			EvidenceErrors:         []Issue{},
			LockDecision:           evidence.LockDecision,
			RecommendedNextCommand: nil,
		}
	}

	if phase == "lock" {
		lockEval := EvaluateLockDecision(changeDir, policy)
		if lockEval.Status == "BLOCKED" && enforcementLevel != "strict" {
			blockerType := "invalid-evidence"
			recommended := recommendedNextCommand(changeDir, phase, enforcementLevel)
			return GateOutput{
				Status:                 "WARN",
				Phase:                  phase,
				EnforcementLevel:       enforcementLevel,
				BlockerType:            &blockerType,
				Reason:                 lockEval.Reason,
				MissingPrerequisites:   []string{},
				EvidenceErrors:         lockEval.EvidenceErrors,
				LockDecision:           lockEval.LockDecision,
				RecommendedNextCommand: &recommended,
			}
		}
		if lockEval.Status == "BLOCKED" {
			recommended := recommendedNextCommand(changeDir, phase, enforcementLevel)
			return GateOutput{
				Status:                 "BLOCKED",
				Phase:                  phase,
				EnforcementLevel:       enforcementLevel,
				BlockerType:            lockEval.BlockerType,
				Reason:                 lockEval.Reason,
				MissingPrerequisites:   []string{},
				EvidenceErrors:         lockEval.EvidenceErrors,
				LockDecision:           lockEval.LockDecision,
				RecommendedNextCommand: &recommended,
			}
		}
		return GateOutput{
			Status:                 "OK",
			Phase:                  phase,
			EnforcementLevel:       enforcementLevel,
			BlockerType:            nil,
			Reason:                 lockEval.Reason,
			MissingPrerequisites:   []string{},
			EvidenceErrors:         []Issue{},
			LockDecision:           lockEval.LockDecision,
			RecommendedNextCommand: nil,
		}
	}

	return GateOutput{
		Status:                 "OK",
		Phase:                  phase,
		EnforcementLevel:       enforcementLevel,
		BlockerType:            nil,
		Reason:                 fmt.Sprintf("All checks passed for %s", phase),
		MissingPrerequisites:   []string{},
		EvidenceErrors:         []Issue{},
		LockDecision:           "resolved",
		RecommendedNextCommand: nil,
	}
}

func EvaluateLockDecision(changeDir string, policy Policy) LockOutput {
	defaultDecision := strings.TrimSpace(policy.Lock.DefaultDecision)
	if defaultDecision == "" {
		defaultDecision = "reopen"
	}

	missing := listMissingPrerequisites(changeDir, policy, "lock")
	if len(missing) > 0 {
		blockerType := "missing-prerequisites"
		errors := make([]Issue, 0, len(missing))
		for _, relPath := range missing {
			errors = append(errors, Issue{
				Code:    "MISSING_PREREQUISITE",
				Message: fmt.Sprintf("Missing required artifact for lock: %s", relPath),
				Path:    relPath,
			})
		}
		return LockOutput{
			Status:         "BLOCKED",
			BlockerType:    &blockerType,
			Reason:         fmt.Sprintf("Missing required artifacts for lock: %s", strings.Join(missing, ", ")),
			LockDecision:   defaultDecision,
			EvidenceErrors: errors,
		}
	}

	evidence := ValidateChangeEvidence(changeDir, policy, "lock")
	if !evidence.OK {
		blockerType := "invalid-evidence"
		return LockOutput{
			Status:         "BLOCKED",
			BlockerType:    &blockerType,
			Reason:         "Evidence checks failed for lock",
			LockDecision:   defaultDecision,
			EvidenceErrors: evidence.Errors,
		}
	}

	confidence := readLockConfidence(changeDir, policy)
	if confidence != "high" {
		return LockOutput{
			Status:         "OK",
			BlockerType:    nil,
			Reason:         "Lock evidence confidence is low; defaulting to policy lock decision",
			LockDecision:   defaultDecision,
			EvidenceErrors: []Issue{},
		}
	}

	return LockOutput{
		Status:         "OK",
		BlockerType:    nil,
		Reason:         "Lock evidence checks passed",
		LockDecision:   evidence.LockDecision,
		EvidenceErrors: []Issue{},
	}
}

func readLockConfidence(changeDir string, policy Policy) string {
	criteriaPath := filepath.Join(changeDir, criteriaResultsPathForPhase(policy, "lock"))
	b, err := os.ReadFile(criteriaPath)
	if err != nil {
		return "low"
	}

	var payload map[string]any
	if err := json.Unmarshal(b, &payload); err != nil {
		return "low"
	}

	summary, ok := asMap(payload["summary"])
	if !ok {
		return "low"
	}

	if confidence, ok := summary["confidence"].(string); ok {
		if strings.EqualFold(confidence, "high") {
			return "high"
		}
		return "low"
	}

	if score, ok := summary["confidence_score"].(float64); ok {
		if score >= policy.Lock.HighConfidenceScoreThreshold {
			return "high"
		}
	}

	return "low"
}

func listMissingPrerequisites(changeDir string, policy Policy, phase string) []string {
	phasePolicy, ok := policy.Phases[phase]
	if !ok {
		return []string{}
	}

	required := append([]string{}, phasePolicy.Required...)
	if phasePolicy.RequiresTDDEvidence && !isTDDExempt(changeDir) {
		tddPath := tddEvidencePathForPhase(policy, phase)
		if strings.TrimSpace(tddPath) == "" {
			tddPath = defaultTDDEvidencePath
		}
		required = append(required, tddPath)
	}

	seen := map[string]struct{}{}
	missing := []string{}
	for _, rawPath := range required {
		relPath := normalizePolicyPath(rawPath)
		if relPath == "" {
			continue
		}
		if _, ok := seen[relPath]; ok {
			continue
		}
		seen[relPath] = struct{}{}
		if _, err := os.Stat(filepath.Join(changeDir, relPath)); err != nil {
			missing = append(missing, toPosix(relPath))
		}
	}
	sort.Strings(missing)
	return missing
}

func isTDDExempt(changeDir string) bool {
	changePath := filepath.Join(changeDir, ".change.json")
	b, err := os.ReadFile(changePath)
	if err != nil {
		return false
	}
	var payload map[string]any
	if err := json.Unmarshal(b, &payload); err != nil {
		return false
	}
	tdd, ok := asMap(payload["tdd"])
	if !ok {
		return false
	}
	required, ok := tdd["required"].(bool)
	if !ok {
		return false
	}
	return !required
}

func recommendedNextCommand(changeDir, phase, enforcementLevel string) string {
	switch phase {
	case "verify":
		return fmt.Sprintf("gatekeeper verify --change \"%s\" --enforcement %s", changeDir, enforcementLevel)
	case "lock":
		return fmt.Sprintf("gatekeeper lock-evaluate --change \"%s\"", changeDir)
	default:
		return fmt.Sprintf("gatekeeper status --change \"%s\" --enforcement %s", changeDir, enforcementLevel)
	}
}

func normalizedPhase(phase string, policy Policy) string {
	if _, ok := policy.Phases[phase]; ok {
		return phase
	}
	return "verify"
}

func normalizedEnforcement(enforcementLevel string) string {
	if validEnforcement[enforcementLevel] {
		return enforcementLevel
	}
	return "strict"
}

func joinIssueMessages(issues []Issue) string {
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.Message)
	}
	return strings.Join(parts, "; ")
}
