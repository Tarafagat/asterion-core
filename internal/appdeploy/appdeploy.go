package appdeploy

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"asterion-core/internal/sysservices"
)

var (
	branchPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,119}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

type Spec struct {
	Path            string   `json:"path"`
	Remote          string   `json:"remote,omitempty"`
	Branch          string   `json:"branch,omitempty"`
	Commit          string   `json:"commit,omitempty"`
	BuildCommand    string   `json:"build_command,omitempty"`
	RestartServices []string `json:"restart_services,omitempty"`
	HealthURL       string   `json:"health_url,omitempty"`
	TimeoutSeconds  int      `json:"timeout_seconds,omitempty"`
}

type Step struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
}

type Result struct {
	Path         string             `json:"path"`
	Remote       string             `json:"remote"`
	Branch       string             `json:"branch"`
	CommitBefore string             `json:"commit_before"`
	CommitAfter  string             `json:"commit_after"`
	Changed      bool               `json:"changed"`
	Steps        []Step             `json:"steps"`
	Services     []sysservices.Unit `json:"services,omitempty"`
	HealthOK     bool               `json:"health_ok,omitempty"`
	HealthStatus int                `json:"health_status,omitempty"`
}

func normalize(spec Spec) (Spec, error) {
	if strings.TrimSpace(spec.Path) == "" {
		return spec, fmt.Errorf("falta 'path' (ruta absoluta del repo en la instancia)")
	}
	path, err := filepath.Abs(strings.TrimSpace(spec.Path))
	if err != nil {
		return spec, fmt.Errorf("path inválido: %w", err)
	}
	info, err := os.Stat(filepath.Join(path, ".git"))
	if err != nil || !info.IsDir() {
		return spec, fmt.Errorf("%s no es un repositorio git (falta .git)", path)
	}
	spec.Path = path

	spec.Remote = strings.TrimSpace(spec.Remote)
	if spec.Remote == "" {
		spec.Remote = "origin"
	}
	if !branchPattern.MatchString(spec.Remote) || strings.HasPrefix(spec.Remote, "-") {
		return spec, fmt.Errorf("remote inválido: %q", spec.Remote)
	}

	spec.Branch = strings.TrimSpace(spec.Branch)
	if spec.Branch == "" {
		spec.Branch = "main"
	}
	if !branchPattern.MatchString(spec.Branch) || strings.HasPrefix(spec.Branch, "-") ||
		strings.Contains(spec.Branch, "..") || strings.HasSuffix(spec.Branch, "/") {
		return spec, fmt.Errorf("branch inválida: %q", spec.Branch)
	}

	spec.Commit = strings.TrimSpace(spec.Commit)
	if spec.Commit != "" && !commitPattern.MatchString(spec.Commit) {
		return spec, fmt.Errorf("commit inválido: %q", spec.Commit)
	}

	if len(spec.BuildCommand) > 2000 {
		return spec, fmt.Errorf("build_command supera 2000 caracteres")
	}
	if spec.TimeoutSeconds <= 0 {
		spec.TimeoutSeconds = 300
	}
	if spec.TimeoutSeconds < 30 {
		spec.TimeoutSeconds = 30
	}
	if spec.TimeoutSeconds > 900 {
		spec.TimeoutSeconds = 900
	}

	seen := map[string]bool{}
	cleanServices := make([]string, 0, len(spec.RestartServices))
	for _, unit := range spec.RestartServices {
		unit = strings.TrimSpace(unit)
		if !sysservices.ValidUnitName(unit) {
			return spec, fmt.Errorf("servicio inválido: %q", unit)
		}
		if sysservices.IsProtected(unit) {
			return spec, fmt.Errorf("el servicio %q está protegido por Asterion", unit)
		}
		if !seen[unit] {
			seen[unit] = true
			cleanServices = append(cleanServices, unit)
		}
	}
	spec.RestartServices = cleanServices

	return spec, nil
}

func Run(parent context.Context, spec Spec) (Result, error) {
	spec, err := normalize(spec)
	if err != nil {
		return Result{}, err
	}

	ctx, cancel := context.WithTimeout(parent, time.Duration(spec.TimeoutSeconds)*time.Second)
	defer cancel()

	result := Result{Path: spec.Path, Remote: spec.Remote, Branch: spec.Branch}
	before, err := gitOutput(ctx, spec.Path, "rev-parse", "HEAD")
	if err != nil {
		return result, fmt.Errorf("no pude leer el commit actual: %w", err)
	}
	result.CommitBefore = strings.TrimSpace(before)

	dirty, err := gitOutput(ctx, spec.Path, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return result, fmt.Errorf("no pude revisar el estado del repo: %w", err)
	}
	if strings.TrimSpace(dirty) != "" {
		return result, fmt.Errorf("el repo tiene cambios locales sin commitear; el deploy se canceló para no pisarlos")
	}

	if out, err := gitOutput(ctx, spec.Path, "fetch", spec.Remote, spec.Branch, "--prune"); err != nil {
		return result, fmt.Errorf("git fetch falló: %v (%s)", err, out)
	}
	result.Steps = append(result.Steps, Step{Name: "git fetch", OK: true})

	current, _ := gitOutput(ctx, spec.Path, "rev-parse", "--abbrev-ref", "HEAD")
	current = strings.TrimSpace(current)
	if current != spec.Branch {
		if out, err := gitOutput(ctx, spec.Path, "checkout", spec.Branch); err != nil {
			if out2, err2 := gitOutput(ctx, spec.Path, "checkout", "-b", spec.Branch, "--track", spec.Remote+"/"+spec.Branch); err2 != nil {
				return result, fmt.Errorf("no pude cambiar a la rama %s: %v (%s / %s)", spec.Branch, err, out, out2)
			}
		}
	}
	upstream := spec.Remote + "/" + spec.Branch
	if out, err := gitOutput(ctx, spec.Path, "merge", "--ff-only", upstream); err != nil {
		return result, fmt.Errorf("la rama %s no se puede actualizar con fast-forward: %v (%s)", spec.Branch, err, out)
	}
	result.Steps = append(result.Steps, Step{Name: "git merge --ff-only " + upstream, OK: true})

	after, err := gitOutput(ctx, spec.Path, "rev-parse", "HEAD")
	if err != nil {
		return result, fmt.Errorf("no pude leer el commit nuevo: %w", err)
	}
	result.CommitAfter = strings.TrimSpace(after)
	result.Changed = result.CommitBefore != result.CommitAfter
	if spec.Commit != "" && !strings.HasPrefix(result.CommitAfter, strings.ToLower(spec.Commit)) {
		return result, fmt.Errorf("HEAD quedó en %s, no en el commit solicitado %s", result.CommitAfter, spec.Commit)
	}

	if spec.BuildCommand != "" {
		out, err := shellOutput(ctx, spec.Path, spec.BuildCommand)
		result.Steps = append(result.Steps, Step{Name: "build", OK: err == nil, Output: truncate(out, 6000)})
		if err != nil {
			return result, fmt.Errorf("build falló: %v", err)
		}
	}

	for _, unit := range spec.RestartServices {
		service, err := sysservices.Control("restart", unit)
		if err != nil {
			result.Steps = append(result.Steps, Step{Name: "restart " + unit, OK: false, Output: err.Error()})
			return result, fmt.Errorf("no pude reiniciar %s: %w", unit, err)
		}
		result.Services = append(result.Services, service)
		result.Steps = append(result.Steps, Step{Name: "restart " + unit, OK: true})
	}

	if spec.HealthURL != "" {
		status, err := healthCheck(ctx, spec.HealthURL)
		result.HealthStatus = status
		result.HealthOK = err == nil && status >= 200 && status < 400
		result.Steps = append(result.Steps, Step{Name: "health " + spec.HealthURL, OK: result.HealthOK})
		if err != nil {
			return result, fmt.Errorf("health check falló: %w", err)
		}
		if !result.HealthOK {
			return result, fmt.Errorf("health check devolvió HTTP %d", status)
		}
	}

	return result, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return truncate(strings.TrimSpace(string(out)), 6000), err
}

func shellOutput(ctx context.Context, dir, command string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-lc", command)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return truncate(strings.TrimSpace(string(out)), 6000), err
}

func healthCheck(ctx context.Context, url string) (int, error) {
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

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max] + "\n...[truncado]"
}
