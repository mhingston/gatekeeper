package gates

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Policy struct {
	Version          int                    `json:"version"`
	Phases           map[string]PhasePolicy `json:"phases"`
	TDDExemptReasons []string               `json:"tdd_exempt_reasons"`
	Lock             LockPolicy             `json:"lock"`
}

type PhasePolicy struct {
	Required            []string `json:"required"`
	RequiresTDDEvidence bool     `json:"requires_tdd_evidence"`
}

type LockPolicy struct {
	HighConfidenceScoreThreshold float64 `json:"high_confidence_score_threshold"`
	DefaultDecision              string  `json:"default_decision"`
}

const defaultPolicyJSON = `{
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

func LoadPolicy(configPath string) (Policy, error) {
	if configPath == "" {
		primaryDefaultPath := filepath.Join(".gatekeeper", "config", "gates.json")
		if _, err := os.Stat(primaryDefaultPath); err == nil {
			configPath = primaryDefaultPath
		}
	}

	if configPath != "" {
		b, err := os.ReadFile(configPath)
		if err != nil {
			return Policy{}, err
		}
		policy, err := decodePolicy(b)
		if err != nil {
			return Policy{}, err
		}
		return policy, nil
	}

	return decodePolicy([]byte(defaultPolicyJSON))
}

func decodePolicy(data []byte) (Policy, error) {
	var policy Policy
	if err := json.Unmarshal(data, &policy); err != nil {
		return Policy{}, err
	}
	if len(policy.Phases) == 0 {
		return Policy{}, errors.New("policy must define phases")
	}
	if policy.Lock.HighConfidenceScoreThreshold <= 0 {
		policy.Lock.HighConfidenceScoreThreshold = 0.9
	}
	defaultDecision, err := normalizeLockDefaultDecision(policy.Lock.DefaultDecision)
	if err != nil {
		return Policy{}, err
	}
	policy.Lock.DefaultDecision = defaultDecision
	if len(policy.TDDExemptReasons) == 0 {
		policy.TDDExemptReasons = []string{"docs-only", "comment-only", "format-only", "rename-only", "non-runtime-config"}
	}
	return policy, nil
}

func normalizeLockDefaultDecision(raw string) (string, error) {
	decision := strings.ToLower(strings.TrimSpace(raw))
	if decision == "" {
		return "reopen", nil
	}
	if decision != "resolved" && decision != "reopen" {
		return "", fmt.Errorf("lock.default_decision must be one of: resolved, reopen")
	}
	return decision, nil
}
