package main

import "testing"

func TestRunReturnsExitCode(t *testing.T) {
	if code := run([]string{"unknown"}); code != 2 {
		t.Fatalf("expected 2, got %d", code)
	}
}
