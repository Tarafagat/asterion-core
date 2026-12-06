package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFrontendBuild(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"scripts":{"build":"vite build"}}`)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	command, err := detectFrontendBuild(dir)
	if err != nil {
		t.Fatal(err)
	}
	if command != "pnpm build" {
		t.Fatalf("comando inesperado: %q", command)
	}
}

func TestFirebaseDeployCommand(t *testing.T) {
	command, err := firebaseDeployCommand("asterion-7d606", "main")
	if err != nil {
		t.Fatal(err)
	}
	want := "firebase deploy --only hosting:main --project asterion-7d606 --non-interactive"
	if command != want {
		t.Fatalf("comando inesperado: %q", command)
	}
	if _, err := firebaseDeployCommand("../bad", ""); err == nil {
		t.Fatal("se esperaba error para project inválido")
	}
}
