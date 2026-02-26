package cli

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed defaults/AGENTS.md defaults/skills/gatekeeper-orchestrator/SKILL.md defaults/skills/subagent-coordinator/SKILL.md defaults/prompts/*.md
var defaultScaffoldFS embed.FS

type scaffoldTarget struct {
	relPath string
	content string
}

func loadDefaultAgentTargets() ([]scaffoldTarget, error) {
	sources := []struct {
		source string
		dest   string
	}{
		{source: "defaults/AGENTS.md", dest: "AGENTS.md"},
		{source: "defaults/skills/gatekeeper-orchestrator/SKILL.md", dest: filepath.Join("skills", "gatekeeper-orchestrator", "SKILL.md")},
		{source: "defaults/skills/subagent-coordinator/SKILL.md", dest: filepath.Join("skills", "subagent-coordinator", "SKILL.md")},
	}

	targets := make([]scaffoldTarget, 0, len(sources))
	for _, source := range sources {
		b, err := defaultScaffoldFS.ReadFile(source.source)
		if err != nil {
			return nil, fmt.Errorf("unable to load embedded scaffold %s: %w", source.source, err)
		}
		targets = append(targets, scaffoldTarget{relPath: source.dest, content: string(b)})
	}

	return targets, nil
}

func loadDefaultPromptTemplates() (map[string]string, error) {
	entries, err := fs.ReadDir(defaultScaffoldFS, "defaults/prompts")
	if err != nil {
		return nil, fmt.Errorf("unable to read embedded prompt templates: %w", err)
	}

	templates := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		filePath := path.Join("defaults/prompts", name)
		b, readErr := defaultScaffoldFS.ReadFile(filePath)
		if readErr != nil {
			return nil, fmt.Errorf("unable to read embedded prompt template %s: %w", filePath, readErr)
		}
		templates[name] = string(b)
	}

	if len(templates) == 0 {
		return nil, fmt.Errorf("no embedded .md prompt templates found")
	}
	return templates, nil
}

func sortedPromptTemplateNames(templates map[string]string) []string {
	names := make([]string, 0, len(templates))
	for name := range templates {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
