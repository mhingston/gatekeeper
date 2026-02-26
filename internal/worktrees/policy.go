package worktrees

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Policy struct {
	Version        int                  `json:"version"`
	UpdatedAt      string               `json:"updated_at"`
	Classification ClassificationPolicy `json:"classification"`
	Parallel       ParallelPolicy       `json:"parallel"`
	Safety         SafetyPolicy         `json:"safety"`
}

type ClassificationPolicy struct {
	RequiredBeforeParallelDispatch bool     `json:"required_before_parallel_dispatch"`
	Classes                        []string `json:"classes"`
}

type ParallelPolicy struct {
	Enabled                     bool `json:"enabled"`
	MaxActiveWorktrees          int  `json:"max_active_worktrees"`
	RequireOwner                bool `json:"require_owner"`
	RequireFileClaims           bool `json:"require_file_claims"`
	RequireSyncPointBeforeMerge bool `json:"require_sync_point_before_merge"`
}

type SafetyPolicy struct {
	AllowSharedFileClaims bool   `json:"allow_shared_file_claims"`
	ConflictMode          string `json:"conflict_mode"`
}

func LoadPolicy(path string) (Policy, error) {
	if path == "" {
		path = filepath.Join(".gatekeeper", "worktrees", "policy.json")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, err
	}
	var p Policy
	if err := json.Unmarshal(b, &p); err != nil {
		return Policy{}, err
	}
	classes, err := normalizeClassificationClasses(p.Classification.Classes)
	if err != nil {
		return Policy{}, err
	}
	p.Classification.Classes = classes
	if p.Parallel.MaxActiveWorktrees <= 0 {
		p.Parallel.MaxActiveWorktrees = 1
	}
	if p.Safety.ConflictMode == "" {
		p.Safety.ConflictMode = "needs-human"
	}
	return p, nil
}

func normalizeClassificationClasses(classes []string) ([]string, error) {
	if len(classes) == 0 {
		return nil, errors.New("classification classes are required")
	}

	allowed := map[string]struct{}{
		"serial":   {},
		"parallel": {},
	}

	seen := map[string]struct{}{}
	normalized := make([]string, 0, len(classes))
	for _, raw := range classes {
		class := strings.TrimSpace(raw)
		if class == "" {
			return nil, errors.New("classification class values cannot be empty")
		}
		if _, ok := allowed[class]; !ok {
			return nil, fmt.Errorf("unsupported classification class: %s", class)
		}
		if _, ok := seen[class]; ok {
			continue
		}
		seen[class] = struct{}{}
		normalized = append(normalized, class)
	}

	if len(normalized) == 0 {
		return nil, errors.New("classification classes are required")
	}
	return normalized, nil
}

func isAllowedClass(policy Policy, class string) bool {
	for _, v := range policy.Classification.Classes {
		if v == class {
			return true
		}
	}
	return false
}
