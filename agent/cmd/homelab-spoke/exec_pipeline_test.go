package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveConfinedHomeDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	if _, err := resolveConfinedHomeDir("/etc"); err == nil {
		t.Fatal("expected /etc outside home to be rejected")
	}
	if _, err := resolveConfinedHomeDir(filepath.Join(home, "..")); err == nil {
		t.Fatal("expected parent traversal outside home to be rejected")
	}
	got, err := resolveConfinedHomeDir(home)
	if err != nil {
		t.Fatalf("expected home dir accepted, got %v", err)
	}
	if got == "" {
		t.Fatal("expected non-empty resolved home dir")
	}
}
