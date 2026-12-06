package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"asterion-core/internal/appdeploy"
)

func frontendCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "frontend",
		Short: "Build y deploy de un frontend fuera de los plugins (Firebase, Vercel, etc.)",
	}
	root.AddCommand(frontendBuildCmd(), frontendDeployCmd())
	return root
}

type frontendStep struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
}

type frontendDeployOptions struct {
	Path          string
	BuildCommand  string
	DeployCommand string
	EnvFile       string
	HealthURL     string
	SkipBuild     bool
	Timeout       time.Duration
}

func frontendBuildCmd() *cobra.Command {
	var path, command, envFile string
	var timeoutSeconds int
	var dryRun, asJSON bool
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Compila un frontend (autodetecta pnpm/npm/yarn/bun si no pasás --command)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := frontendDir(path)
			if err != nil {
				return err
			}
			if command == "" {
				command, err = detectFrontendBuild(dir)
				if err != nil {
					return err
				}
			}
			env, err := appdeploy.LoadEnvFile(envFile)
			if err != nil {
				return err
			}
			if dryRun {
				return printFrontendDryRun(frontendDeployOptions{
					Path: dir, BuildCommand: command, EnvFile: envFile, Timeout: time.Duration(timeoutSeconds) * time.Second,
				}, asJSON)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
			defer cancel()
			step := runFrontendStep(ctx, dir, "build", command, env)
			return printFrontendSteps([]frontendStep{step}, asJSON)
		},
	}
	cmd.Flags().StringVar(&path, "path", ".", "Directorio raíz del frontend")
	cmd.Flags().StringVar(&command, "command", "", "Comando de build; si se omite se autodetecta package.json + lockfile")
	cmd.Flags().StringVar(&envFile, "env-file", "", "Archivo .env 600 con credenciales para build/deploy")
	cmd.Flags().IntVar(&timeoutSeconds, "timeout", 600, "Timeout en segundos")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Solo muestra lo que ejecutaría")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Salida JSON")
	return cmd
}

func frontendDeployCmd() *cobra.Command {
	var path, buildCommand, deployCommand, envFile, healthURL string
	var credentialsFile, credentialsJSON string
	var firebaseProject, firebaseTarget string
	var timeoutSeconds int
	var skipBuild, dryRun, asJSON bool
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Compila y despliega un frontend externo (Firebase Hosting, Vercel, etc.)",
		Long: "Compila y despliega un frontend que NO es un plugin de Asterion.\n\n" +
			"Si no pasás --build, autodetecta el comando desde package.json y el lockfile\n" +
			"(pnpm/npm/yarn/bun). Si no pasás --deploy, podés usar --firebase-project para\n" +
			"generar 'firebase deploy --only hosting --project <id> --non-interactive'.\n\n" +
			"Las credenciales se leen de --env-file, que debe ser un archivo 600 propiedad\n" +
			"del usuario que corre el comando — nunca se imprimen sus valores.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := frontendDir(path)
			if err != nil {
				return err
			}
			if buildCommand == "" && !skipBuild {
				buildCommand, err = detectFrontendBuild(dir)
				if err != nil {
					return err
				}
			}
			if deployCommand == "" {
				if firebaseProject == "" {
					return fmt.Errorf("pasá --deploy o --firebase-project para definir cómo desplegar")
				}
				deployCommand, err = firebaseDeployCommand(firebaseProject, firebaseTarget)
				if err != nil {
					return err
				}
			}
			env, cleanup, err := firebaseCredentialEnv(credentialsFile, credentialsJSON, envFile)
			if err != nil {
				return err
			}
			defer cleanup()
			opts := frontendDeployOptions{
				Path: dir, BuildCommand: buildCommand, DeployCommand: deployCommand,
				EnvFile: envFile, HealthURL: healthURL, SkipBuild: skipBuild,
				Timeout: time.Duration(timeoutSeconds) * time.Second,
			}
			if dryRun {
				return printFrontendDryRun(opts, asJSON)
			}
			ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
			defer cancel()
			steps, err := runFrontendDeploy(ctx, opts, env)
			printErr := printFrontendSteps(steps, asJSON)
			if err != nil {
				return err
			}
			return printErr
		},
	}
	cmd.Flags().StringVar(&path, "path", ".", "Directorio raíz del frontend")
	cmd.Flags().StringVar(&buildCommand, "build", "", "Comando de build; si se omite se autodetecta")
	cmd.Flags().StringVar(&deployCommand, "deploy", "", "Comando de deploy (ej. firebase deploy --only hosting)")
	cmd.Flags().StringVar(&firebaseProject, "firebase-project", "", "Atajo: Firebase project ID para generar el deploy")
	cmd.Flags().StringVar(&firebaseTarget, "firebase-target", "", "Atajo: hosting target de Firebase (opcional)")
	cmd.Flags().StringVar(&envFile, "env-file", "", "Archivo .env 600 con credenciales")
	cmd.Flags().StringVar(&credentialsFile, "credentials-file", "", "JSON de service account (ruta); acepta '-' para leer stdin")
	cmd.Flags().StringVar(&credentialsJSON, "credentials-json", "", "JSON de service account inline; usá '-' para pegarlo por stdin")
	cmd.Flags().StringVar(&healthURL, "health-url", "", "URL a verificar después del deploy")
	cmd.Flags().IntVar(&timeoutSeconds, "timeout", 900, "Timeout total en segundos")
	cmd.Flags().BoolVar(&skipBuild, "skip-build", false, "No compilar; solo desplegar")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Solo muestra lo que ejecutaría")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Salida JSON")
	return cmd
}

func frontendDir(path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s no es un directorio válido", dir)
	}
	return dir, nil
}

func detectFrontendBuild(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", fmt.Errorf("no pude leer package.json: %w (pasá --build explícito)", err)
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return "", fmt.Errorf("package.json inválido: %w", err)
	}
	if _, ok := pkg.Scripts["build"]; !ok {
		return "", fmt.Errorf("package.json no tiene script 'build'; pasá --build explícito")
	}
	switch {
	case fileExists(filepath.Join(dir, "pnpm-lock.yaml")):
		return "pnpm build", nil
	case fileExists(filepath.Join(dir, "yarn.lock")):
		return "yarn build", nil
	case fileExists(filepath.Join(dir, "bun.lockb")) || fileExists(filepath.Join(dir, "bun.lock")):
		return "bun run build", nil
	default:
		return "npm run build", nil
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

var firebaseProjectPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{4,62}[a-z0-9]$`)
var firebaseTargetPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func firebaseCredentialEnv(credentialsFile, credentialsJSON, envFile string) ([]string, func(), error) {
	noop := func() {}
	if credentialsFile != "" && credentialsJSON != "" {
		return nil, noop, fmt.Errorf("usá --credentials-file o --credentials-json, no los dos")
	}
	env, err := appdeploy.LoadEnvFile(envFile)
	if err != nil {
		return nil, noop, err
	}
	var raw []byte
	switch {
	case credentialsJSON == "-" || credentialsFile == "-":
		raw, err = io.ReadAll(os.Stdin)
	case credentialsJSON != "":
		raw = []byte(credentialsJSON)
	case credentialsFile != "":
		raw, err = os.ReadFile(credentialsFile)
	default:
		return env, noop, nil
	}
	if err != nil {
		return nil, noop, fmt.Errorf("no pude leer las credenciales: %w", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed) == 0 {
		return nil, noop, fmt.Errorf("las credenciales no son un JSON de service account válido")
	}
	file, err := os.CreateTemp("", "asterion-firebase-*.json")
	if err != nil {
		return nil, noop, err
	}
	name := file.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		cleanup()
		return nil, noop, err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		cleanup()
		return nil, noop, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return nil, noop, err
	}
	env = append(env, "GOOGLE_APPLICATION_CREDENTIALS="+name)
	return env, cleanup, nil
}

func firebaseDeployCommand(project, target string) (string, error) {
	project = strings.TrimSpace(project)
	if !firebaseProjectPattern.MatchString(project) {
		return "", fmt.Errorf("firebase project ID inválido: %q", project)
	}
	only := "hosting"
	if target != "" {
		if !firebaseTargetPattern.MatchString(target) {
			return "", fmt.Errorf("firebase target inválido: %q", target)
		}
		only += ":" + target
	}
	return fmt.Sprintf("firebase deploy --only %s --project %s --non-interactive", only, project), nil
}

func runFrontendDeploy(ctx context.Context, opts frontendDeployOptions, env []string) ([]frontendStep, error) {
	steps := make([]frontendStep, 0, 2)
	if !opts.SkipBuild && opts.BuildCommand != "" {
		step := runFrontendStep(ctx, opts.Path, "build", opts.BuildCommand, env)
		steps = append(steps, step)
		if !step.OK {
			return steps, fmt.Errorf("build falló")
		}
	}
	if opts.DeployCommand == "" {
		return steps, fmt.Errorf("deploy vacío")
	}
	step := runFrontendStep(ctx, opts.Path, "deploy", opts.DeployCommand, env)
	steps = append(steps, step)
	if !step.OK {
		return steps, fmt.Errorf("deploy falló")
	}
	if opts.HealthURL != "" {
		status, err := frontendHealth(ctx, opts.HealthURL)
		ok := err == nil && status >= 200 && status < 400
		steps = append(steps, frontendStep{Name: "health", OK: ok, Output: fmt.Sprintf("HTTP %d", status)})
		if !ok {
			if err != nil {
				return steps, fmt.Errorf("health check falló: %w", err)
			}
			return steps, fmt.Errorf("health check devolvió HTTP %d", status)
		}
	}
	return steps, nil
}

func runFrontendStep(ctx context.Context, dir, name, command string, env []string) frontendStep {
	output, err := appdeploy.RunShell(ctx, dir, command, env)
	step := frontendStep{Name: name, OK: err == nil, Output: output}
	if err != nil {
		step.Output = strings.TrimSpace(step.Output + "\n" + err.Error())
	}
	return step
}

func frontendHealth(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

func printFrontendSteps(steps []frontendStep, asJSON bool) error {
	if asJSON {
		printJSON(map[string]any{"steps": steps})
	} else {
		for _, step := range steps {
			if step.Output != "" {
				fmt.Println(step.Output)
			}
			mark := "✓"
			if !step.OK {
				mark = "✗"
			}
			fmt.Printf("%s %s\n", mark, step.Name)
		}
	}
	for _, step := range steps {
		if !step.OK {
			return fmt.Errorf("%s falló", step.Name)
		}
	}
	return nil
}

func printFrontendDryRun(opts frontendDeployOptions, asJSON bool) error {
	commands := []map[string]string{}
	if !opts.SkipBuild && opts.BuildCommand != "" {
		commands = append(commands, map[string]string{"step": "build", "command": opts.BuildCommand})
	}
	if opts.DeployCommand != "" {
		commands = append(commands, map[string]string{"step": "deploy", "command": opts.DeployCommand})
	}
	if asJSON {
		printJSON(map[string]any{
			"path": opts.Path, "env_file": opts.EnvFile, "health_url": opts.HealthURL,
			"commands": commands, "dry_run": true,
		})
		return nil
	}
	fmt.Printf("path: %s\n", opts.Path)
	if opts.EnvFile != "" {
		fmt.Printf("env:  %s\n", opts.EnvFile)
	}
	for _, command := range commands {
		fmt.Printf("%s: %s\n", command["step"], command["command"])
	}
	if opts.HealthURL != "" {
		fmt.Printf("health: %s\n", opts.HealthURL)
	}
	return nil
}
