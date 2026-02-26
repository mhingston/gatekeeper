package subagents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type Policy struct {
	Version     int                     `json:"version"`
	UpdatedAt   string                  `json:"updated_at"`
	Enforcement EnforcementPolicy       `json:"enforcement"`
	Allowlist   map[string]AllowlistDef `json:"allowlist"`
	Parallelism ParallelismPolicy       `json:"parallelism"`
	Fallback    FallbackPolicy          `json:"fallback"`
}

type EnforcementPolicy struct {
	Level                 string `json:"level"`
	FailClosed            bool   `json:"fail_closed"`
	UnknownSubagentAction string `json:"unknown_subagent_action"`
	UnknownToolAction     string `json:"unknown_tool_action"`
}

type AllowlistDef struct {
	AllowedSubagents []string `json:"allowed_subagents"`
}

type ParallelismPolicy struct {
	Enabled             bool     `json:"enabled"`
	MaxFanOut           int      `json:"max_fan_out"`
	MaxDelegationDepth  int      `json:"max_delegation_depth"`
	BarrierJoinRequired bool     `json:"barrier_join_required"`
	JoinPolicy          string   `json:"join_policy"`
	ConflictClasses     []string `json:"conflict_classes"`
}

type FallbackPolicy struct {
	Mode                  string   `json:"mode"`
	Trigger               []string `json:"trigger"`
	RetriesBeforeFallback int      `json:"retries_before_fallback"`
	PreserveArtifacts     bool     `json:"preserve_artifacts"`
	PreserveAuditTrail    bool     `json:"preserve_audit_trail"`
}

type Registry struct {
	Version                  int                `json:"version"`
	UpdatedAt                string             `json:"updated_at"`
	Roles                    map[string]RoleDef `json:"roles"`
	NormalizedResultContract map[string]any     `json:"normalized_result_contract"`
}

type RoleDef struct {
	Purpose        string   `json:"purpose"`
	AllowedTools   []string `json:"allowed_tools"`
	ForbiddenTools []string `json:"forbidden_tools"`
}

var kebabCasePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func LoadPolicy(path string) (Policy, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Policy{}, errors.New("policy path is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, err
	}
	var p Policy
	if err := json.Unmarshal(b, &p); err != nil {
		return Policy{}, err
	}
	if len(p.Allowlist) == 0 {
		return Policy{}, errors.New("allowlist is required")
	}
	if p.Parallelism.MaxFanOut <= 0 {
		p.Parallelism.MaxFanOut = 1
	}
	if p.Parallelism.MaxDelegationDepth <= 0 {
		p.Parallelism.MaxDelegationDepth = 1
	}
	if len(p.Parallelism.ConflictClasses) == 0 {
		p.Parallelism.ConflictClasses = []string{"mergeable", "needs-human", "rerun"}
	}
	if strings.TrimSpace(p.Fallback.Mode) == "" {
		p.Fallback.Mode = "single-agent"
	}
	if p.Fallback.Mode == "single_agent" {
		p.Fallback.Mode = "single-agent"
	}
	if err := validateAllowlistIdentifiers(p.Allowlist); err != nil {
		return Policy{}, err
	}
	return p, nil
}

func LoadRegistry(path string) (Registry, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Registry{}, errors.New("registry path is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Registry{}, err
	}
	var r Registry
	if err := json.Unmarshal(b, &r); err != nil {
		return Registry{}, err
	}
	if len(r.Roles) == 0 {
		return Registry{}, errors.New("roles are required")
	}
	if err := validateRoleIdentifiers(r.Roles); err != nil {
		return Registry{}, err
	}
	return r, nil
}

func validateAllowlistIdentifiers(allowlist map[string]AllowlistDef) error {
	phases := make([]string, 0, len(allowlist))
	for phase := range allowlist {
		phases = append(phases, phase)
	}
	sort.Strings(phases)

	for _, phase := range phases {
		if !isKebabCase(phase) {
			return fmt.Errorf("phase must be kebab-case: %s", phase)
		}
		def := allowlist[phase]
		for _, role := range def.AllowedSubagents {
			if !isKebabCase(role) {
				return fmt.Errorf("allowed subagent role must be kebab-case: %s", role)
			}
		}
	}
	return nil
}

func validateRoleIdentifiers(roles map[string]RoleDef) error {
	roleIDs := make([]string, 0, len(roles))
	for roleID := range roles {
		roleIDs = append(roleIDs, roleID)
	}
	sort.Strings(roleIDs)
	for _, roleID := range roleIDs {
		if !isKebabCase(roleID) {
			return fmt.Errorf("role identifier must be kebab-case: %s", roleID)
		}
	}
	return nil
}

func isKebabCase(value string) bool {
	return kebabCasePattern.MatchString(strings.TrimSpace(value))
}
