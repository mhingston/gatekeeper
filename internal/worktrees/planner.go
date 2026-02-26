package worktrees

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type TaskFile struct {
	Change string `json:"change"`
	Tasks  []Task `json:"tasks"`
}

type Task struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Class     string   `json:"class"`
	Owner     string   `json:"owner"`
	Branch    string   `json:"branch"`
	Files     []string `json:"files"`
	DependsOn []string `json:"depends_on"`
}

type Wave struct {
	Index int      `json:"index"`
	Mode  string   `json:"mode"`
	Tasks []string `json:"tasks"`
}

type Conflict struct {
	TaskA string `json:"task_a"`
	TaskB string `json:"task_b"`
	File  string `json:"file"`
}

type Summary struct {
	TotalTasks    int `json:"total_tasks"`
	ParallelTasks int `json:"parallel_tasks"`
	SerialTasks   int `json:"serial_tasks"`
	ParallelWaves int `json:"parallel_waves"`
	SerialWaves   int `json:"serial_waves"`
}

type PlanOutput struct {
	Status      string     `json:"status"`
	Reason      string     `json:"reason"`
	BlockerType *string    `json:"blockerType"`
	Waves       []Wave     `json:"waves"`
	Conflicts   []Conflict `json:"conflicts"`
	Summary     Summary    `json:"summary"`
}

const (
	taskClassSerial   = "serial"
	taskClassParallel = "parallel"
)

var taskIDPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func LoadTaskFile(path string) (TaskFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return TaskFile{}, err
	}
	var tf TaskFile
	if err := json.Unmarshal(b, &tf); err != nil {
		return TaskFile{}, err
	}
	normalizeTaskFile(&tf)
	return tf, nil
}

func normalizeTaskFile(taskFile *TaskFile) {
	taskFile.Change = strings.TrimSpace(taskFile.Change)
	for i := range taskFile.Tasks {
		task := &taskFile.Tasks[i]
		task.ID = strings.TrimSpace(task.ID)
		task.Title = strings.TrimSpace(task.Title)
		task.Class = strings.TrimSpace(task.Class)
		task.Owner = strings.TrimSpace(task.Owner)
		task.Branch = strings.TrimSpace(task.Branch)
		task.Files = normalizeFileClaims(task.Files)
		for j := range task.DependsOn {
			task.DependsOn[j] = strings.TrimSpace(task.DependsOn[j])
		}
	}
}

func Plan(policy Policy, taskFile TaskFile) PlanOutput {
	tasksByID := map[string]Task{}
	parallelBranchOwner := map[string]string{}
	parallelCount := 0
	serialCount := 0

	for _, task := range taskFile.Tasks {
		task.ID = strings.TrimSpace(task.ID)
		if task.ID == "" {
			blocker := "invalid-task-id"
			return PlanOutput{Status: "BLOCKED", Reason: "Task id is required", BlockerType: &blocker}
		}
		if !taskIDPattern.MatchString(task.ID) {
			blocker := "invalid-task-id"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task id must be kebab-case: %s", task.ID), BlockerType: &blocker}
		}

		normalizedDependsOn := make([]string, 0, len(task.DependsOn))
		for _, rawDep := range task.DependsOn {
			dep := strings.TrimSpace(rawDep)
			if dep == "" {
				blocker := "invalid-dependency"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s has an empty dependency", task.ID), BlockerType: &blocker}
			}
			if !taskIDPattern.MatchString(dep) {
				blocker := "invalid-dependency"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s has invalid dependency id %s", task.ID, dep), BlockerType: &blocker}
			}
			normalizedDependsOn = append(normalizedDependsOn, dep)
		}
		task.DependsOn = normalizedDependsOn
		task.Files = normalizeFileClaims(task.Files)
		for _, fileClaim := range task.Files {
			if !isRepositoryRelativeFileClaim(fileClaim) {
				blocker := "invalid-file-claim"
				return PlanOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Task %s has invalid file claim %s; use repository-relative paths", task.ID, fileClaim),
					BlockerType: &blocker,
				}
			}
		}

		task.Class = strings.TrimSpace(task.Class)
		if task.Class == "" && policy.Classification.RequiredBeforeParallelDispatch {
			blocker := "missing-classification"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s missing class", task.ID), BlockerType: &blocker}
		}
		if task.Class == "" {
			task.Class = defaultTaskClass(policy)
		}
		if _, exists := tasksByID[task.ID]; exists {
			blocker := "duplicate-task"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Duplicate task id: %s", task.ID), BlockerType: &blocker}
		}
		if !isAllowedClass(policy, task.Class) {
			blocker := "invalid-class"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s has unsupported class %s", task.ID, task.Class), BlockerType: &blocker}
		}
		if task.Class == taskClassParallel && !policy.Parallel.Enabled {
			blocker := "parallel-disabled"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s is parallel but policy disables parallel execution", task.ID), BlockerType: &blocker}
		}
		if task.Class == taskClassParallel {
			branch := strings.TrimSpace(task.Branch)
			if branch == "" {
				branch = fmt.Sprintf("wt/%s", task.ID)
			}
			if ownerTaskID, exists := parallelBranchOwner[branch]; exists {
				blocker := "duplicate-branch"
				return PlanOutput{
					Status:      "BLOCKED",
					Reason:      fmt.Sprintf("Parallel tasks %s and %s use the same branch %s", ownerTaskID, task.ID, branch),
					BlockerType: &blocker,
				}
			}
			parallelBranchOwner[branch] = task.ID
			task.Branch = branch

			if policy.Parallel.RequireOwner && strings.TrimSpace(task.Owner) == "" {
				blocker := "missing-owner"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s requires owner in parallel mode", task.ID), BlockerType: &blocker}
			}
			if policy.Parallel.RequireFileClaims && len(task.Files) == 0 {
				blocker := "missing-file-claims"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s requires file claims in parallel mode", task.ID), BlockerType: &blocker}
			}
			parallelCount++
		} else if task.Class == taskClassSerial {
			serialCount++
		} else {
			// Defensive guard: policy loading should reject unsupported classes.
			blocker := "invalid-class"
			return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s has unsupported execution class %s", task.ID, task.Class), BlockerType: &blocker}
		}
		tasksByID[task.ID] = task
	}

	adj := map[string][]string{}
	indegree := map[string]int{}
	for id := range tasksByID {
		indegree[id] = 0
	}
	for id, task := range tasksByID {
		for _, dep := range task.DependsOn {
			if _, ok := tasksByID[dep]; !ok {
				blocker := "missing-dependency"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s depends on unknown task %s", id, dep), BlockerType: &blocker}
			}
			adj[dep] = append(adj[dep], id)
			indegree[id]++
		}
	}

	waves := []Wave{}
	processed := 0
	for processed < len(tasksByID) {
		ready := make([]string, 0)
		for id, degree := range indegree {
			if degree == 0 {
				ready = append(ready, id)
			}
		}
		sort.Strings(ready)
		if len(ready) == 0 {
			blocker := "dependency-cycle"
			return PlanOutput{Status: "BLOCKED", Reason: "Task dependency cycle detected", BlockerType: &blocker}
		}

		serialReady := []string{}
		parallelReady := []string{}
		for _, id := range ready {
			task := tasksByID[id]
			if task.Class == taskClassSerial {
				serialReady = append(serialReady, id)
			} else if task.Class == taskClassParallel {
				parallelReady = append(parallelReady, id)
			} else {
				blocker := "invalid-class"
				return PlanOutput{Status: "BLOCKED", Reason: fmt.Sprintf("Task %s has unsupported execution class %s", id, task.Class), BlockerType: &blocker}
			}
		}

		for _, id := range serialReady {
			waves = append(waves, Wave{Index: len(waves) + 1, Mode: "serial", Tasks: []string{id}})
			processed = markProcessed(id, indegree, adj, processed)
		}

		if len(parallelReady) > 0 {
			waves = append(waves, Wave{Index: len(waves) + 1, Mode: "parallel", Tasks: append([]string{}, parallelReady...)})
			for _, id := range parallelReady {
				processed = markProcessed(id, indegree, adj, processed)
			}
		}
	}

	conflicts := detectConflicts(policy, tasksByID, waves)
	maxParallelWave := 0
	parallelWaves := 0
	serialWaves := 0
	for _, wave := range waves {
		if wave.Mode == "parallel" {
			parallelWaves++
			if len(wave.Tasks) > maxParallelWave {
				maxParallelWave = len(wave.Tasks)
			}
		} else {
			serialWaves++
		}
	}

	if maxParallelWave > policy.Parallel.MaxActiveWorktrees {
		blocker := "max-active-worktrees"
		return PlanOutput{
			Status:      "BLOCKED",
			Reason:      fmt.Sprintf("Parallel wave size %d exceeds max_active_worktrees %d", maxParallelWave, policy.Parallel.MaxActiveWorktrees),
			BlockerType: &blocker,
			Waves:       waves,
			Conflicts:   conflicts,
			Summary:     Summary{TotalTasks: len(taskFile.Tasks), ParallelTasks: parallelCount, SerialTasks: serialCount, ParallelWaves: parallelWaves, SerialWaves: serialWaves},
		}
	}

	if len(conflicts) > 0 && !policy.Safety.AllowSharedFileClaims {
		blocker := policy.Safety.ConflictMode
		if strings.TrimSpace(blocker) == "" {
			blocker = "needs-human"
		}
		return PlanOutput{
			Status:      "BLOCKED",
			Reason:      "Parallel file-claim conflicts detected",
			BlockerType: &blocker,
			Waves:       waves,
			Conflicts:   conflicts,
			Summary:     Summary{TotalTasks: len(taskFile.Tasks), ParallelTasks: parallelCount, SerialTasks: serialCount, ParallelWaves: parallelWaves, SerialWaves: serialWaves},
		}
	}

	return PlanOutput{
		Status:    "OK",
		Reason:    "Worktree plan generated",
		Waves:     waves,
		Conflicts: conflicts,
		Summary:   Summary{TotalTasks: len(taskFile.Tasks), ParallelTasks: parallelCount, SerialTasks: serialCount, ParallelWaves: parallelWaves, SerialWaves: serialWaves},
	}
}

func markProcessed(id string, indegree map[string]int, adj map[string][]string, processed int) int {
	delete(indegree, id)
	for _, next := range adj[id] {
		if _, ok := indegree[next]; ok {
			indegree[next]--
		}
	}
	return processed + 1
}

func detectConflicts(policy Policy, tasksByID map[string]Task, waves []Wave) []Conflict {
	conflicts := []Conflict{}
	seen := map[string]struct{}{}
	for _, wave := range waves {
		if wave.Mode != "parallel" {
			continue
		}
		for i := 0; i < len(wave.Tasks); i++ {
			for j := i + 1; j < len(wave.Tasks); j++ {
				a := tasksByID[wave.Tasks[i]]
				b := tasksByID[wave.Tasks[j]]
				for _, rawFileA := range a.Files {
					fileA := normalizeFileClaim(rawFileA)
					if fileA == "" {
						continue
					}
					for _, rawFileB := range b.Files {
						fileB := normalizeFileClaim(rawFileB)
						if fileB == "" {
							continue
						}
						if fileA == fileB {
							key := a.ID + "\x00" + b.ID + "\x00" + fileA
							if _, ok := seen[key]; ok {
								continue
							}
							seen[key] = struct{}{}
							conflicts = append(conflicts, Conflict{TaskA: a.ID, TaskB: b.ID, File: fileA})
						}
					}
				}
			}
		}
	}
	sort.SliceStable(conflicts, func(i, j int) bool {
		if conflicts[i].TaskA == conflicts[j].TaskA {
			if conflicts[i].TaskB == conflicts[j].TaskB {
				return conflicts[i].File < conflicts[j].File
			}
			return conflicts[i].TaskB < conflicts[j].TaskB
		}
		return conflicts[i].TaskA < conflicts[j].TaskA
	})
	return conflicts
}

func defaultTaskClass(policy Policy) string {
	if isAllowedClass(policy, "serial") {
		return "serial"
	}
	if len(policy.Classification.Classes) > 0 {
		return policy.Classification.Classes[0]
	}
	return ""
}

func normalizeFileClaim(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	if clean == "." {
		return ""
	}
	return filepath.ToSlash(clean)
}

func normalizeFileClaims(rawClaims []string) []string {
	claims := make([]string, 0, len(rawClaims))
	for _, raw := range rawClaims {
		claim := normalizeFileClaim(raw)
		if claim == "" {
			continue
		}
		claims = append(claims, claim)
	}
	return claims
}

func isRepositoryRelativeFileClaim(claim string) bool {
	if claim == "" {
		return false
	}
	if filepath.IsAbs(claim) || isLikelyWindowsAbsolutePath(claim) {
		return false
	}
	if claim == ".." || strings.HasPrefix(claim, "../") {
		return false
	}
	return true
}

func isLikelyWindowsAbsolutePath(claim string) bool {
	if len(claim) < 3 {
		return false
	}
	drive := claim[0]
	isLetter := (drive >= 'a' && drive <= 'z') || (drive >= 'A' && drive <= 'Z')
	return isLetter && claim[1] == ':' && claim[2] == '/'
}
