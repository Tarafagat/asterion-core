package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"asterion-core/internal/appdeploy"
	"asterion-core/internal/dbbackup"
	"asterion-core/internal/osuser"
	"asterion-core/internal/safety"
	"asterion-core/internal/sysservices"
)

// executeJob corre un PendingJob recibido en la respuesta del heartbeat y
// reporta el resultado de vuelta a Cloud. Nunca reintenta solo ni simula
// éxito — cualquier error (sin privilegios, distro no soportada, binario
// faltante, ya administrado) se manda tal cual en el campo "error" de la
// respuesta, mismo criterio que el resto de Asterion.
func executeJob(apiBaseURL, apiKey string, job PendingJob) {
	switch job.JobType {
	case "os_user_manage":
		executeOSUserJob(apiBaseURL, apiKey, job)
	case "database_discover":
		executeDatabaseDiscoverJob(apiBaseURL, apiKey, job)
	case "database_backup":
		executeDatabaseBackupJob(apiBaseURL, apiKey, job)
	case "system_service_discover":
		executeSystemServiceDiscoverJob(apiBaseURL, apiKey, job)
	case "system_service_control":
		executeSystemServiceControlJob(apiBaseURL, apiKey, job)
	case "app_deploy":
		go executeAppDeployJob(apiBaseURL, apiKey, job)
	case "frontend_env_sync":
		executeFrontendEnvSyncJob(apiBaseURL, apiKey, job)
	case "database_query", "database_execute":
		executeDatabaseSQLJob(apiBaseURL, apiKey, job)
	default:
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("tipo de job desconocido: %q", job.JobType))
	}
}

// executeSystemServiceDiscoverJob no necesita payload — un scan siempre
// lista TODAS las unidades .service de la máquina, mismo criterio que
// executeDatabaseDiscoverJob.
func executeSystemServiceDiscoverJob(apiBaseURL, apiKey string, job PendingJob) {
	units, err := sysservices.List()
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"units": units}, "")
}

// executeSystemServiceControlJob: job.Action ya es "restart"/"start"/"stop"
// (viene directo de la columna ENUM agent_jobs.action) — sysservices.Control
// revalida todo (acción, nombre, denylist) de punta a punta, así que este
// executor es puro plumbing: parsear el payload y postear el resultado.
func executeSystemServiceControlJob(apiBaseURL, apiKey string, job PendingJob) {
	var payload struct {
		UnitName string `json:"unit_name"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("payload inválido: %v", err))
		return
	}
	unit, err := sysservices.Control(job.Action, payload.UnitName)
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"unit": unit}, "")
}

func executeDatabaseSQLJob(apiBaseURL, apiKey string, job PendingJob) {
	var payload struct {
		ConnectionID int    `json:"connection_id"`
		Query        string `json:"query"`
		MaxRows      int    `json:"max_rows"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.ConnectionID == 0 || strings.TrimSpace(payload.Query) == "" {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "payload inválido: connection_id/query")
		return
	}
	body, err := agentAPIRequest(context.Background(), apiBaseURL, apiKey, http.MethodGet, fmt.Sprintf("/agent/database-connections/%d/credentials", payload.ConnectionID), nil)
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	var creds struct {
		Engine       string `json:"engine"`
		Host         string `json:"host"`
		Port         int    `json:"port"`
		DatabaseName string `json:"database_name"`
		DBUsername   string `json:"db_username"`
		DBPassword   string `json:"db_password"`
	}
	if err := json.Unmarshal(body, &creds); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "respuesta de credenciales inválida")
		return
	}
	var cmd *exec.Cmd
	query := strings.TrimSpace(payload.Query)
	if job.JobType == "database_query" {
		if !strings.HasPrefix(strings.ToLower(query), "select") && !strings.HasPrefix(strings.ToLower(query), "show") && !strings.HasPrefix(strings.ToLower(query), "explain") && !strings.HasPrefix(strings.ToLower(query), "describe") {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "database_query solo permite lectura")
			return
		}
	}
	if creds.Engine == "mysql" {
		args := []string{"--batch", "--raw", "--skip-column-names", "-h", creds.Host, "-P", fmt.Sprintf("%d", creds.Port), "-u", creds.DBUsername, "-D", creds.DatabaseName}
		if job.JobType == "database_query" {
			args = append(args, "-e", query)
			cmd = exec.Command("mysql", args...)
		} else {
			cmd = exec.Command("mysql", args...)
			cmd.Stdin = strings.NewReader(query)
		}
		cmd.Env = append(os.Environ(), "MYSQL_PWD="+creds.DBPassword)
	} else if creds.Engine == "postgres" {
		args := []string{"-h", creds.Host, "-p", fmt.Sprintf("%d", creds.Port), "-U", creds.DBUsername, "-d", creds.DatabaseName, "-A", "-t", "-c", query}
		cmd = exec.Command("psql", args...)
		cmd.Env = append(os.Environ(), "PGPASSWORD="+creds.DBPassword)
	} else {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "motor de base de datos no soportado")
		return
	}
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))
	if len(output) > 50000 {
		output = output[:50000] + "\n...[truncado]"
	}
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, map[string]any{"output": output}, fmt.Sprintf("SQL falló: %v", err))
		return
	}
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"output": output}, "")
}

func executeFrontendEnvSyncJob(apiBaseURL, apiKey string, job PendingJob) {
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.Token == "" {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "payload inválido: falta token")
		return
	}
	body, err := agentAPIRequest(context.Background(), apiBaseURL, apiKey, http.MethodPost, "/agent/frontend-env", map[string]any{"token": payload.Token})
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	var data struct {
		CredentialsJSON string `json:"credentials_json"`
		CredentialsPath string `json:"credentials_path"`
		EnvFile         string `json:"env_file"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "respuesta inválida de Cloud")
		return
	}
	if !filepath.IsAbs(data.CredentialsPath) || !filepath.IsAbs(data.EnvFile) {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, "Cloud devolvió rutas no absolutas")
		return
	}
	if err := os.MkdirAll(filepath.Dir(data.CredentialsPath), 0o700); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Dir(data.EnvFile), 0o700); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	if err := os.WriteFile(data.CredentialsPath, []byte(data.CredentialsJSON), 0o600); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	env := "GOOGLE_APPLICATION_CREDENTIALS=" + data.CredentialsPath + "\n"
	if err := os.WriteFile(data.EnvFile, []byte(env), 0o600); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}
	_ = os.Chmod(data.CredentialsPath, 0o600)
	_ = os.Chmod(data.EnvFile, 0o600)
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{
		"credentials_path": data.CredentialsPath,
		"env_file":         data.EnvFile,
		"message":          "Credenciales Firebase guardadas con permisos 600.",
	}, "")
}

func executeAppDeployJob(apiBaseURL, apiKey string, job PendingJob) {
	var spec appdeploy.Spec
	if err := json.Unmarshal(job.Payload, &spec); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("payload inválido: %v", err))
		return
	}
	result, err := appdeploy.Run(context.Background(), spec)
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, result, err.Error())
		return
	}
	postJobResult(apiBaseURL, apiKey, job.ID, true, result, "")
}

func executeOSUserJob(apiBaseURL, apiKey string, job PendingJob) {
	// Mismo gate que ya usa 'asterion local user' — un job del Agent nunca
	// se salta la regla de que Apply solo corre si el adapter también
	// declaró Rollback.
	if err := safety.RequireSafeApply(safety.OSUserAdapter{}); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
		return
	}

	switch job.Action {
	case "create":
		var spec osuser.Spec
		if err := json.Unmarshal(job.Payload, &spec); err != nil {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("payload inválido: %v", err))
			return
		}
		diff, err := osuser.Plan(spec)
		if err != nil {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
			return
		}
		result, err := osuser.Apply(diff)
		if err != nil {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
			return
		}
		if err := osuser.RecordApply(result.Diff); err != nil {
			// La operación real ya se aplicó — no registrarla localmente
			// (inventario de 'asterion local user list') es una falla
			// menor, se reporta como warning en vez de como fallo del job.
			fmt.Fprintf(os.Stderr, "job %d: aplicado pero no se pudo registrar localmente: %v\n", job.ID, err)
		}
		postJobResult(apiBaseURL, apiKey, job.ID, true, result, "")

	case "remove":
		var diff osuser.Diff
		if err := json.Unmarshal(job.Payload, &diff); err != nil {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("payload inválido: %v", err))
			return
		}
		if err := osuser.Rollback(&diff); err != nil {
			postJobResult(apiBaseURL, apiKey, job.ID, false, nil, err.Error())
			return
		}
		_ = osuser.RemoveManaged(diff.Username) // no-op si el CLI local nunca lo tuvo registrado (job creado del lado agente)
		postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"diff": diff}, "")

	default:
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("acción desconocida: %q", job.Action))
	}
}

// executeDatabaseDiscoverJob no necesita ningún payload — Discover es
// credential-less, siempre prueba los mismos puertos default. Nunca falla
// (ver dbbackup.Discover): en el peor caso, "detected" sale vacío.
func executeDatabaseDiscoverJob(apiBaseURL, apiKey string, job PendingJob) {
	detected := dbbackup.Discover(context.Background())
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"detected": detected}, "")
}

// agentBackupInit es la respuesta de POST /agent/database-backups (ver
// AgentBackupInitOut en asterion-cloud/backend/app/schemas/agent.py) — la
// contraseña real de la base viaja acá, recién en este momento, nunca
// antes en el payload del job en cola.
type agentBackupInit struct {
	BackupID     int64  `json:"backup_id"`
	Engine       string `json:"engine"`
	Port         int    `json:"port"`
	DatabaseName string `json:"database_name"`
	DBUsername   string `json:"db_username"`
	DBPassword   string `json:"db_password"`
	UploadURL    string `json:"upload_url"`
}

// executeDatabaseBackupJob es el ciclo completo: pide el trabajo a Cloud
// (con la contraseña real recién ahora), hace el dump local, lo sube
// directo a Firebase Storage, y avisa a Cloud cómo salió — tanto por el
// endpoint síncrono (POST .../complete, que es lo que actualiza el
// historial) como por el resultado genérico del job (lo que cierra la
// fila de agent_jobs). Los dos existen porque son cosas distintas: uno es
// "cómo terminó ESTE backup", el otro es "cómo terminó ESTE job" —
// database backup y CLI (ver database.go) comparten el primero, solo el
// job dispatch usa el segundo.
func executeDatabaseBackupJob(apiBaseURL, apiKey string, job PendingJob) {
	var payload struct {
		ConnectionID int    `json:"connection_id"`
		TriggeredBy  string `json:"triggered_by"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("payload inválido: %v", err))
		return
	}

	ctx := context.Background()
	init, err := initAgentBackup(ctx, apiBaseURL, apiKey, payload.ConnectionID, payload.TriggeredBy)
	if err != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, fmt.Sprintf("no pude iniciar el backup contra Cloud: %v", err))
		return
	}

	size, dumpErr := runAndUploadDump(ctx, init)
	if err := completeAgentBackup(ctx, apiBaseURL, apiKey, init.BackupID, size, dumpErr); err != nil {
		// El dump puede haber salido bien igual — esto solo avisa que Cloud
		// se quedó sin saberlo, no cambia el resultado del job en sí.
		fmt.Fprintf(os.Stderr, "job %d: no pude avisarle a Cloud que el backup %d terminó: %v\n", job.ID, init.BackupID, err)
	}

	if dumpErr != nil {
		postJobResult(apiBaseURL, apiKey, job.ID, false, nil, dumpErr.Error())
		return
	}
	postJobResult(apiBaseURL, apiKey, job.ID, true, map[string]any{"backup_id": init.BackupID, "size_bytes": size}, "")
}

// initAgentBackup y completeAgentBackup son el mismo par de llamadas que
// usa tanto el job dispatch (arriba) como 'asterion database backup' (ver
// database.go) — un solo lugar para el protocolo síncrono con Cloud, no
// duplicado entre los dos disparadores.
func initAgentBackup(ctx context.Context, apiBaseURL, apiKey string, connectionID int, triggeredBy string) (agentBackupInit, error) {
	body := map[string]any{"connection_id": connectionID, "triggered_by": triggeredBy}
	respBody, err := agentAPIRequest(ctx, apiBaseURL, apiKey, http.MethodPost, "/agent/database-backups", body)
	if err != nil {
		return agentBackupInit{}, err
	}
	var init agentBackupInit
	if err := json.Unmarshal(respBody, &init); err != nil {
		return agentBackupInit{}, fmt.Errorf("respuesta inválida: %w", err)
	}
	return init, nil
}

func completeAgentBackup(ctx context.Context, apiBaseURL, apiKey string, backupID int64, sizeBytes int64, dumpErr error) error {
	body := map[string]any{"success": dumpErr == nil}
	if dumpErr != nil {
		body["error"] = dumpErr.Error()
	} else {
		body["size_bytes"] = sizeBytes
	}
	path := fmt.Sprintf("/agent/database-backups/%d/complete", backupID)
	_, err := agentAPIRequest(ctx, apiBaseURL, apiKey, http.MethodPost, path, body)
	return err
}

// runAndUploadDump corre el dump local y lo sube — dueño del archivo
// temporal de punta a punta, lo borra apenas termina de subirlo (o al
// fallar), nunca lo deja tirado en /tmp.
func runAndUploadDump(ctx context.Context, init agentBackupInit) (int64, error) {
	path, err := dbbackup.Dump(ctx, init.Engine, init.Port, init.DatabaseName, init.DBUsername, init.DBPassword)
	if err != nil {
		return 0, err
	}
	defer os.Remove(path)

	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if err := dbbackup.Upload(ctx, init.UploadURL, path); err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func postJobResult(apiBaseURL, apiKey string, jobID int64, success bool, result any, errMsg string) {
	payload := map[string]any{"success": success, "result": result}
	if errMsg != "" {
		payload["error"] = errMsg
	}
	path := fmt.Sprintf("/agent/jobs/%d/result", jobID)
	if _, err := agentAPIRequest(context.Background(), apiBaseURL, apiKey, http.MethodPost, path, payload); err != nil {
		fmt.Fprintln(os.Stderr, "agente (job result):", err)
	}
}
