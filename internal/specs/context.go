package specs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	DefaultSpecsRoot  = "specs"
	currentChangeFile = ".current-change"
)

var changeIDPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func ResolveChangeDir(changePath, changeID, specsRoot string) (string, error) {
	if strings.TrimSpace(changePath) != "" && strings.TrimSpace(changeID) != "" {
		return "", errors.New("use either --change or --change-id, not both")
	}
	if strings.TrimSpace(changePath) != "" {
		return filepath.Clean(changePath), nil
	}
	if strings.TrimSpace(specsRoot) == "" {
		specsRoot = DefaultSpecsRoot
	}
	if strings.TrimSpace(changeID) != "" {
		if err := ValidateChangeID(changeID); err != nil {
			return "", err
		}
		return ChangeDir(specsRoot, changeID), nil
	}

	current, err := ReadCurrentChange(specsRoot)
	if err != nil {
		return "", err
	}
	return ChangeDir(specsRoot, current), nil
}

func SetCurrentChange(specsRoot, changeID string) (string, string, error) {
	if strings.TrimSpace(specsRoot) == "" {
		specsRoot = DefaultSpecsRoot
	}
	if err := ValidateChangeID(changeID); err != nil {
		return "", "", err
	}

	changeDir := ChangeDir(specsRoot, changeID)
	if err := os.MkdirAll(changeDir, 0o755); err != nil {
		return "", "", err
	}
	currentPath := filepath.Join(specsRoot, currentChangeFile)
	if err := os.WriteFile(currentPath, []byte(changeID+"\n"), 0o644); err != nil {
		return "", "", err
	}
	return changeID, changeDir, nil
}

func ReadCurrentChange(specsRoot string) (string, error) {
	if strings.TrimSpace(specsRoot) == "" {
		specsRoot = DefaultSpecsRoot
	}
	b, err := os.ReadFile(filepath.Join(specsRoot, currentChangeFile))
	if err != nil {
		return "", fmt.Errorf("unable to read current change from %s/%s: %w", specsRoot, currentChangeFile, err)
	}
	changeID := strings.TrimSpace(string(b))
	if err := ValidateChangeID(changeID); err != nil {
		return "", fmt.Errorf("current change is invalid: %w", err)
	}
	return changeID, nil
}

func ChangeDir(specsRoot, changeID string) string {
	if strings.TrimSpace(specsRoot) == "" {
		specsRoot = DefaultSpecsRoot
	}
	return filepath.Join(specsRoot, changeID)
}

func ValidateChangeID(changeID string) error {
	value := strings.TrimSpace(changeID)
	if value == "" {
		return errors.New("change id is required")
	}
	if !changeIDPattern.MatchString(value) {
		return fmt.Errorf("change id must be kebab-case: %s", changeID)
	}
	return nil
}
