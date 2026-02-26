package specs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateChangeID(t *testing.T) {
	if err := ValidateChangeID("my-change"); err != nil {
		t.Fatalf("expected valid id, got %v", err)
	}
	if err := ValidateChangeID(""); err == nil {
		t.Fatal("expected error for empty id")
	}
	if err := ValidateChangeID("Bad_ID"); err == nil {
		t.Fatal("expected kebab-case error")
	}
}

func TestSetAndReadCurrentChange(t *testing.T) {
	dir := t.TempDir()
	specsRoot := filepath.Join(dir, "specs")

	id, changeDir, err := SetCurrentChange(specsRoot, "my-change")
	if err != nil {
		t.Fatalf("SetCurrentChange failed: %v", err)
	}
	if id != "my-change" {
		t.Fatalf("unexpected id: %s", id)
	}
	if changeDir != filepath.Join(specsRoot, "my-change") {
		t.Fatalf("unexpected changeDir: %s", changeDir)
	}
	if _, err := os.Stat(changeDir); err != nil {
		t.Fatalf("expected change dir to exist: %v", err)
	}

	current, err := ReadCurrentChange(specsRoot)
	if err != nil {
		t.Fatalf("ReadCurrentChange failed: %v", err)
	}
	if current != "my-change" {
		t.Fatalf("unexpected current change: %s", current)
	}
}

func TestResolveChangeDir(t *testing.T) {
	dir := t.TempDir()
	specsRoot := filepath.Join(dir, "specs")
	if _, _, err := SetCurrentChange(specsRoot, "tracked-change"); err != nil {
		t.Fatalf("SetCurrentChange failed: %v", err)
	}

	got, err := ResolveChangeDir(filepath.Join(dir, "custom"), "", specsRoot)
	if err != nil {
		t.Fatalf("ResolveChangeDir explicit dir failed: %v", err)
	}
	if got != filepath.Join(dir, "custom") {
		t.Fatalf("unexpected explicit dir: %s", got)
	}

	gotByID, err := ResolveChangeDir("", "new-change", specsRoot)
	if err != nil {
		t.Fatalf("ResolveChangeDir by id failed: %v", err)
	}
	if gotByID != filepath.Join(specsRoot, "new-change") {
		t.Fatalf("unexpected dir by id: %s", gotByID)
	}

	gotTracked, err := ResolveChangeDir("", "", specsRoot)
	if err != nil {
		t.Fatalf("ResolveChangeDir tracked failed: %v", err)
	}
	if gotTracked != filepath.Join(specsRoot, "tracked-change") {
		t.Fatalf("unexpected tracked dir: %s", gotTracked)
	}

	if _, err := ResolveChangeDir(filepath.Join(dir, "custom"), "my-change", specsRoot); err == nil {
		t.Fatal("expected error when both change and change-id are set")
	}

	if _, err := ResolveChangeDir("", "Bad_ID", specsRoot); err == nil {
		t.Fatal("expected error for invalid change id")
	}
}

func TestReadCurrentChangeErrors(t *testing.T) {
	dir := t.TempDir()
	specsRoot := filepath.Join(dir, "specs")

	if _, err := ReadCurrentChange(specsRoot); err == nil {
		t.Fatal("expected error for missing current change file")
	}

	if err := os.MkdirAll(specsRoot, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(specsRoot, currentChangeFile), []byte("Bad_ID\n"), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if _, err := ReadCurrentChange(specsRoot); err == nil {
		t.Fatal("expected error for invalid current change id")
	}
}
