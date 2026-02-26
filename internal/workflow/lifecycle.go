package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type ArtifactFile struct {
	Version   int        `json:"version"`
	Artifacts []Artifact `json:"artifacts"`
}

type Artifact struct {
	ID        string   `json:"id"`
	DependsOn []string `json:"depends_on"`
	Done      bool     `json:"done"`
}

type ArtifactStatus struct {
	ID        string   `json:"id"`
	Status    string   `json:"status"`
	DependsOn []string `json:"depends_on"`
}

type ContinueOutput struct {
	Status                 string           `json:"status"`
	Reason                 string           `json:"reason"`
	BlockerType            *string          `json:"blockerType"`
	NextReadyArtifact      *string          `json:"nextReadyArtifact"`
	RecommendedNextCommand *string          `json:"recommendedNextCommand,omitempty"`
	Artifacts              []ArtifactStatus `json:"artifacts"`
}

type FFOutput struct {
	Status                 string           `json:"status"`
	Reason                 string           `json:"reason"`
	BlockerType            *string          `json:"blockerType"`
	AdvanceOrder           []string         `json:"advanceOrder"`
	RecommendedNextCommand *string          `json:"recommendedNextCommand,omitempty"`
	Artifacts              []ArtifactStatus `json:"artifacts"`
}

var kebabCasePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func LoadArtifactFile(path string) (ArtifactFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ArtifactFile{}, err
	}

	var out ArtifactFile
	if err := json.Unmarshal(b, &out); err != nil {
		return ArtifactFile{}, err
	}
	if len(out.Artifacts) == 0 {
		return ArtifactFile{}, errors.New("artifacts are required")
	}

	return out, nil
}

func DefaultArtifactPath(changeDir string) string {
	return filepath.Join(changeDir, "workflow", "artifacts.json")
}

func Continue(file ArtifactFile) ContinueOutput {
	artifactsByID, blocker := validate(file)
	if blocker != nil {
		return ContinueOutput{
			Status:      "BLOCKED",
			Reason:      blocker.reason,
			BlockerType: &blocker.blockerType,
			Artifacts:   []ArtifactStatus{},
		}
	}

	statuses := computeStatuses(artifactsByID)
	ready := collectByStatus(statuses, "ready")
	if len(ready) == 0 {
		blockerType := "no-ready-artifacts"
		return ContinueOutput{
			Status:      "BLOCKED",
			Reason:      "No ready artifacts available",
			BlockerType: &blockerType,
			Artifacts:   statuses,
		}
	}

	next := ready[0]
	return ContinueOutput{
		Status:            "OK",
		Reason:            fmt.Sprintf("Generated next-ready artifact: %s", next),
		BlockerType:       nil,
		NextReadyArtifact: &next,
		Artifacts:         statuses,
	}
}

func FF(file ArtifactFile) FFOutput {
	artifactsByID, blocker := validate(file)
	if blocker != nil {
		return FFOutput{
			Status:       "BLOCKED",
			Reason:       blocker.reason,
			BlockerType:  &blocker.blockerType,
			AdvanceOrder: []string{},
			Artifacts:    []ArtifactStatus{},
		}
	}

	statuses := computeStatuses(artifactsByID)
	order, err := dependencyAdvanceOrder(artifactsByID)
	if err != nil {
		blockerType := "dependency-cycle"
		return FFOutput{
			Status:       "BLOCKED",
			Reason:       err.Error(),
			BlockerType:  &blockerType,
			AdvanceOrder: []string{},
			Artifacts:    statuses,
		}
	}

	return FFOutput{
		Status:       "OK",
		Reason:       "Artifacts advanced in dependency order to implementation-ready",
		BlockerType:  nil,
		AdvanceOrder: order,
		Artifacts:    statuses,
	}
}

type validationBlocker struct {
	blockerType string
	reason      string
}

func validate(file ArtifactFile) (map[string]Artifact, *validationBlocker) {
	artifactsByID := make(map[string]Artifact, len(file.Artifacts))
	for _, artifact := range file.Artifacts {
		id := strings.TrimSpace(artifact.ID)
		if id == "" {
			return nil, &validationBlocker{
				blockerType: "invalid-artifact-id",
				reason:      "artifact id is required",
			}
		}
		if !isKebabCase(id) {
			return nil, &validationBlocker{
				blockerType: "invalid-artifact-id",
				reason:      fmt.Sprintf("artifact id must be kebab-case: %s", id),
			}
		}
		if _, exists := artifactsByID[id]; exists {
			return nil, &validationBlocker{
				blockerType: "duplicate-artifact-id",
				reason:      fmt.Sprintf("duplicate artifact id: %s", id),
			}
		}
		artifact.ID = id
		artifactsByID[id] = artifact
	}

	for id, artifact := range artifactsByID {
		for _, dep := range artifact.DependsOn {
			trimmedDep := strings.TrimSpace(dep)
			if trimmedDep == "" {
				return nil, &validationBlocker{
					blockerType: "invalid-dependency",
					reason:      fmt.Sprintf("artifact %s has an empty dependency", id),
				}
			}
			if !isKebabCase(trimmedDep) {
				return nil, &validationBlocker{
					blockerType: "invalid-dependency",
					reason:      fmt.Sprintf("dependency must be kebab-case: %s", trimmedDep),
				}
			}
			if trimmedDep == id {
				return nil, &validationBlocker{
					blockerType: "invalid-dependency",
					reason:      fmt.Sprintf("artifact %s cannot depend on itself", id),
				}
			}
			if _, ok := artifactsByID[trimmedDep]; !ok {
				return nil, &validationBlocker{
					blockerType: "missing-dependency",
					reason:      fmt.Sprintf("artifact %s depends on unknown artifact %s", id, trimmedDep),
				}
			}
		}
	}

	if hasCycle(artifactsByID) {
		return nil, &validationBlocker{
			blockerType: "dependency-cycle",
			reason:      "artifact dependency cycle detected",
		}
	}

	return artifactsByID, nil
}

func computeStatuses(artifactsByID map[string]Artifact) []ArtifactStatus {
	ids := sortedIDs(artifactsByID)
	out := make([]ArtifactStatus, 0, len(ids))
	for _, id := range ids {
		artifact := artifactsByID[id]
		status := "blocked"
		if artifact.Done {
			status = "done"
		} else if depsDone(artifact, artifactsByID) {
			status = "ready"
		}
		out = append(out, ArtifactStatus{
			ID:        id,
			Status:    status,
			DependsOn: append([]string{}, artifact.DependsOn...),
		})
	}
	return out
}

func collectByStatus(statuses []ArtifactStatus, status string) []string {
	ids := []string{}
	for _, item := range statuses {
		if item.Status == status {
			ids = append(ids, item.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

func dependencyAdvanceOrder(artifactsByID map[string]Artifact) ([]string, error) {
	simDone := map[string]bool{}
	for id, artifact := range artifactsByID {
		if artifact.Done {
			simDone[id] = true
		}
	}

	order := []string{}
	pending := 0
	for _, artifact := range artifactsByID {
		if !artifact.Done {
			pending++
		}
	}

	for pending > 0 {
		ready := []string{}
		for _, id := range sortedIDs(artifactsByID) {
			artifact := artifactsByID[id]
			if artifact.Done || simDone[id] {
				continue
			}
			if depsDoneInSim(artifact, simDone) {
				ready = append(ready, id)
			}
		}

		if len(ready) == 0 {
			return nil, errors.New("artifact dependency cycle detected")
		}

		for _, id := range ready {
			simDone[id] = true
			order = append(order, id)
			pending--
		}
	}

	return order, nil
}

func depsDone(artifact Artifact, artifactsByID map[string]Artifact) bool {
	for _, dep := range artifact.DependsOn {
		depArtifact := artifactsByID[dep]
		if !depArtifact.Done {
			return false
		}
	}
	return true
}

func depsDoneInSim(artifact Artifact, simDone map[string]bool) bool {
	for _, dep := range artifact.DependsOn {
		if !simDone[dep] {
			return false
		}
	}
	return true
}

func hasCycle(artifactsByID map[string]Artifact) bool {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := map[string]int{}
	var visit func(string) bool
	visit = func(id string) bool {
		switch state[id] {
		case visiting:
			return true
		case visited:
			return false
		}
		state[id] = visiting
		for _, dep := range artifactsByID[id].DependsOn {
			if visit(dep) {
				return true
			}
		}
		state[id] = visited
		return false
	}

	for _, id := range sortedIDs(artifactsByID) {
		if state[id] == unvisited && visit(id) {
			return true
		}
	}
	return false
}

func sortedIDs(artifactsByID map[string]Artifact) []string {
	ids := make([]string, 0, len(artifactsByID))
	for id := range artifactsByID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func isKebabCase(value string) bool {
	return kebabCasePattern.MatchString(value)
}
