package gates

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Issue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

type EvidenceValidation struct {
	OK           bool    `json:"ok"`
	LockDecision string  `json:"lockDecision"`
	Errors       []Issue `json:"errors"`
}

var kebabCasePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

const (
	defaultCriteriaResultsPath = "verification/criteria-results.json"
	defaultTDDEvidencePath     = "verification/tdd-evidence.json"
)

func ValidateChangeEvidence(changeDir string, policy Policy, phase string) EvidenceValidation {
	issues := []Issue{}
	defaultDecision := policy.Lock.DefaultDecision
	if defaultDecision == "" {
		defaultDecision = "reopen"
	}
	phase = strings.TrimSpace(phase)
	if phase == "" {
		phase = "verify"
	}

	changeFile, _ := readOptionalJSON(changeDir, ".change.json", &issues)
	criteriaPath := criteriaResultsPathForPhase(policy, phase)
	criteriaResults, _ := readRequiredJSON(changeDir, criteriaPath, &issues)
	validateChangeIdentifier(changeFile, &issues)
	exempt := validateExemption(changeFile, policy, &issues)

	var tddEvidence map[string]any
	if !exempt && phaseRequiresTDDEvidence(policy, phase) {
		tddPath := tddEvidencePathForPhase(policy, phase)
		if tddPath == "" {
			tddPath = defaultTDDEvidencePath
		}
		tddEvidence, _ = readRequiredJSON(changeDir, tddPath, &issues)
		if tddEvidence != nil {
			validateBehaviorChangeEvidence(tddEvidence, tddPath, &issues)
		}
	}

	lockDecision := defaultDecision
	if criteriaResults != nil {
		if summary, ok := asMap(criteriaResults["summary"]); ok {
			if decision, ok := summary["consensus_lock_decision"].(string); ok {
				if decision == "resolved" || decision == "reopen" {
					lockDecision = decision
				}
			}
		}
	}

	sortIssues(issues)

	if len(issues) > 0 {
		return EvidenceValidation{
			OK:           false,
			LockDecision: defaultDecision,
			Errors:       issues,
		}
	}

	return EvidenceValidation{
		OK:           true,
		LockDecision: lockDecision,
		Errors:       []Issue{},
	}
}

func readOptionalJSON(changeDir, relPath string, issues *[]Issue) (map[string]any, bool) {
	absPath := filepath.Join(changeDir, relPath)
	if _, err := os.Stat(absPath); err != nil {
		return nil, false
	}

	b, err := os.ReadFile(absPath)
	if err != nil {
		*issues = append(*issues, Issue{
			Code:    "INVALID_JSON",
			Message: fmt.Sprintf("Invalid JSON in %s", toPosix(relPath)),
			Path:    toPosix(relPath),
		})
		return nil, false
	}

	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		*issues = append(*issues, Issue{
			Code:    "INVALID_JSON",
			Message: fmt.Sprintf("Invalid JSON in %s", toPosix(relPath)),
			Path:    toPosix(relPath),
		})
		return nil, false
	}

	return out, true
}

func readRequiredJSON(changeDir, relPath string, issues *[]Issue) (map[string]any, bool) {
	absPath := filepath.Join(changeDir, relPath)
	if _, err := os.Stat(absPath); err != nil {
		*issues = append(*issues, Issue{
			Code:    "MISSING_EVIDENCE",
			Message: fmt.Sprintf("Missing required evidence file: %s", toPosix(relPath)),
			Path:    toPosix(relPath),
		})
		return nil, false
	}
	return readOptionalJSON(changeDir, relPath, issues)
}

func validateExemption(changeFile map[string]any, policy Policy, issues *[]Issue) bool {
	if changeFile == nil {
		return false
	}
	tdd, ok := asMap(changeFile["tdd"])
	if !ok {
		return false
	}

	required, ok := tdd["required"].(bool)
	if !ok || required {
		return false
	}

	exemption, ok := asMap(tdd["exemption"])
	if !ok {
		*issues = append(*issues, Issue{
			Code:    "INVALID_CHANGE",
			Message: "tdd.exemption is required when tdd.required=false",
			Path:    ".change.json",
		})
		return true
	}

	reasonCode, _ := exemption["reasonCode"].(string)
	if !contains(policy.TDDExemptReasons, reasonCode) {
		*issues = append(*issues, Issue{
			Code:    "INVALID_CHANGE",
			Message: "tdd.exemption.reasonCode must be a valid allowlisted value",
			Path:    ".change.json",
		})
	}

	justification, _ := exemption["justification"].(string)
	if strings.TrimSpace(justification) == "" {
		*issues = append(*issues, Issue{
			Code:    "INVALID_CHANGE",
			Message: "tdd.exemption.justification is required when tdd.required=false",
			Path:    ".change.json",
		})
	}

	return true
}

func validateBehaviorChangeEvidence(tddEvidence map[string]any, evidencePath string, issues *[]Issue) {
	evidencePath = normalizePolicyPath(evidencePath)
	if evidencePath == "" {
		evidencePath = defaultTDDEvidencePath
	}

	criteriaRefs, ok := tddEvidence["criteriaRefs"].([]any)
	if !ok || len(criteriaRefs) == 0 {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("criteriaRefs is required in %s", evidencePath),
			Path:    evidencePath,
		})
	} else {
		for _, raw := range criteriaRefs {
			ref, ok := raw.(string)
			if !ok || strings.TrimSpace(ref) == "" {
				*issues = append(*issues, Issue{
					Code:    "INVALID_EVIDENCE",
					Message: fmt.Sprintf("criteriaRefs entries must be non-empty strings in %s", evidencePath),
					Path:    evidencePath,
				})
				break
			}
		}
	}

	redRun, hasRed := asMap(tddEvidence["redRun"])
	if !hasRed {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("redRun is required in %s", evidencePath),
			Path:    evidencePath,
		})
		return
	}

	greenRun, hasGreen := asMap(tddEvidence["greenRun"])
	if !hasGreen {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("greenRun is required in %s", evidencePath),
			Path:    evidencePath,
		})
		return
	}

	redExitCode, redOK := asInt(redRun["exitCode"])
	greenExitCode, greenOK := asInt(greenRun["exitCode"])

	if !redOK {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("redRun.exitCode is required and must be an integer in %s", evidencePath),
			Path:    evidencePath,
		})
	}

	if !greenOK {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("greenRun.exitCode is required and must be an integer in %s", evidencePath),
			Path:    evidencePath,
		})
	}

	if redOK && redExitCode == 0 {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("redRun.exitCode must be non-zero in %s", evidencePath),
			Path:    evidencePath,
		})
	}

	if greenOK && greenExitCode != 0 {
		*issues = append(*issues, Issue{
			Code:    "INVALID_EVIDENCE",
			Message: fmt.Sprintf("greenRun.exitCode must be zero in %s", evidencePath),
			Path:    evidencePath,
		})
	}

	if redOK && greenOK && redExitCode != 0 && greenExitCode == 0 {
		if _, ok := asMap(tddEvidence["testDelta"]); !ok {
			*issues = append(*issues, Issue{
				Code:    "INVALID_EVIDENCE",
				Message: fmt.Sprintf("testDelta is required for behavior-affecting changes in %s", evidencePath),
				Path:    evidencePath,
			})
		}
	}
}

func criteriaResultsPathForPhase(policy Policy, phase string) string {
	if phasePolicy, ok := policy.Phases[phase]; ok {
		if path := pickCriteriaPath(phasePolicy.Required); path != "" {
			return path
		}
	}
	return defaultCriteriaResultsPath
}

func tddEvidencePathForPhase(policy Policy, phase string) string {
	if phasePolicy, ok := policy.Phases[phase]; ok {
		if path := pickTDDEvidencePath(phasePolicy.Required); path != "" {
			return path
		}
	}
	return ""
}

func phaseRequiresTDDEvidence(policy Policy, phase string) bool {
	if phasePolicy, ok := policy.Phases[phase]; ok {
		return phasePolicy.RequiresTDDEvidence
	}
	return false
}

func pickCriteriaPath(required []string) string {
	fallback := ""
	for _, rawPath := range required {
		path := normalizePolicyPath(rawPath)
		if path == "" {
			continue
		}
		lowerPath := strings.ToLower(path)
		if !strings.HasSuffix(lowerPath, ".json") {
			continue
		}
		lowerBase := strings.ToLower(filepath.Base(path))
		if strings.Contains(lowerBase, "criteria") {
			return path
		}
		if fallback == "" && path != defaultTDDEvidencePath {
			fallback = path
		}
	}
	return fallback
}

func pickTDDEvidencePath(required []string) string {
	for _, rawPath := range required {
		path := normalizePolicyPath(rawPath)
		if path == "" {
			continue
		}
		lowerPath := strings.ToLower(path)
		lowerBase := strings.ToLower(filepath.Base(path))
		if strings.HasSuffix(lowerPath, ".json") && strings.Contains(lowerBase, "tdd") {
			return path
		}
	}
	return ""
}

func normalizePolicyPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return toPosix(filepath.Clean(path))
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func asInt(v any) (int, bool) {
	switch val := v.(type) {
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) || math.Trunc(val) != val {
			return 0, false
		}
		return int(val), true
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return 0, false
		}
		return int(val), true
	case int:
		return val, true
	case int64:
		return int(val), true
	default:
		return 0, false
	}
}

func sortIssues(issues []Issue) {
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Path == issues[j].Path {
			if issues[i].Code == issues[j].Code {
				return issues[i].Message < issues[j].Message
			}
			return issues[i].Code < issues[j].Code
		}
		return issues[i].Path < issues[j].Path
	})
}

func toPosix(p string) string {
	return filepath.ToSlash(p)
}

func validateChangeIdentifier(changeFile map[string]any, issues *[]Issue) {
	if changeFile == nil {
		return
	}

	rawID, ok := changeFile["change"].(string)
	if !ok || strings.TrimSpace(rawID) == "" {
		*issues = append(*issues, Issue{
			Code:    "INVALID_CHANGE",
			Message: "change is required in .change.json",
			Path:    ".change.json",
		})
		return
	}

	if !kebabCasePattern.MatchString(strings.TrimSpace(rawID)) {
		*issues = append(*issues, Issue{
			Code:    "INVALID_CHANGE",
			Message: "change must be kebab-case in .change.json",
			Path:    ".change.json",
		})
	}
}
