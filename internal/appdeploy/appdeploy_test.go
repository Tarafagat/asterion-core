package appdeploy

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeRejectsBadSpecs(t *testing.T) {
	cases := []Spec{
		{},
		{Path: "/ruta/que/no/existe"},
		{Path: t.TempDir(), Branch: "../main"},
		{Path: t.TempDir(), RestartServices: []string{"com.asterion.agent.1"}},
	}
	for _, spec := range cases {
		if _, err := normalize(spec); err == nil {
			t.Fatalf("se esperaba error para %+v", spec)
		}
	}
}

func TestNormalizeAcceptsRepo(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec, err := normalize(Spec{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Branch != "main" || spec.Remote != "origin" || spec.TimeoutSeconds != 300 {
		t.Fatalf("defaults inesperados: %+v", spec)
	}
}

func TestNormalizeRejectsProtectedService(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("las unidades protegidas de systemd solo aplican en Linux")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := normalize(Spec{Path: dir, RestartServices: []string{"com.asterion.agent.1"}}); err == nil {
		t.Fatal("se esperaba error para una unidad del agente")
	}
}

func TestRunFastForward(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git no está instalado")
	}
	run := func(dir string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	source := t.TempDir()
	run(source, "init", "-b", "main")
	run(source, "config", "user.email", "test@example.com")
	run(source, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(source, "app.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(source, "add", "app.txt")
	run(source, "commit", "-m", "v1")
	remote := t.TempDir()
	run(remote, "init", "--bare")
	run(source, "remote", "add", "origin", remote)
	run(source, "push", "-u", "origin", "main")

	deploy := t.TempDir()
	run(filepath.Dir(deploy), "clone", remote, deploy)
	if err := os.WriteFile(filepath.Join(source, "app.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(source, "add", "app.txt")
	run(source, "commit", "-m", "v2")
	run(source, "push", "origin", "main")
	want := run(source, "rev-parse", "HEAD")

	envFile := filepath.Join(t.TempDir(), "deploy.env")
	if err := os.WriteFile(envFile, []byte("FOO=bar\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), Spec{
		Path: deploy, BuildCommand: "true", EnvFile: envFile,
		DeployCommand: `printf %s "$FOO" > deployed.txt`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.CommitAfter != want {
		t.Fatalf("deploy inesperado: %+v (want %s)", result, want)
	}
	data, err := os.ReadFile(filepath.Join(deploy, "app.txt"))
	if err != nil || string(data) != "v2\n" {
		t.Fatalf("archivo no actualizado: %q %v", data, err)
	}
	deployed, err := os.ReadFile(filepath.Join(deploy, "deployed.txt"))
	if err != nil || string(deployed) != "bar" {
		t.Fatalf("env/deploy command no ejecutado: %q %v", deployed, err)
	}
}

func TestNormalizeAcceptsPluginService(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec, err := normalize(Spec{Path: dir, RestartServices: []string{"asterion-transport"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.RestartServices) != 1 || spec.RestartServices[0] != "asterion-transport" {
		t.Fatalf("plugin no aceptado: %+v", spec.RestartServices)
	}
}
