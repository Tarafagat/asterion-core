package main

import (
	"os"
	"path/filepath"
	"strings"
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

func TestFirebaseCredentialEnv(t *testing.T) {
	env, cleanup, err := firebaseCredentialEnv("", `{"type":"service_account"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	var path string
	for _, entry := range env {
		if strings.HasPrefix(entry, "GOOGLE_APPLICATION_CREDENTIALS=") {
			path = strings.TrimPrefix(entry, "GOOGLE_APPLICATION_CREDENTIALS=")
		}
	}
	if path == "" {
		t.Fatal("no se agregó GOOGLE_APPLICATION_CREDENTIALS")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permisos inesperados: %o", info.Mode().Perm())
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("el archivo temporal no se borró")
	}
}
