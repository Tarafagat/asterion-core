// Package apiclient es el cliente Go de la API de Asterion (FastAPI). El
// CLI nunca le habla directo a un proveedor cloud: toda mutación de estado
// pasa por acá, para que la API siga siendo la que aplica permisos (RBAC) y
// deja rastro en auditoría — el Core (adapters) es un detalle de
// implementación de "cómo se aplica un paso", no reemplaza esas reglas.
package apiclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Client es el cliente HTTP de la API de Asterion. TokenFunc se llama antes
// de cada request para obtener un access token de sesión vigente — en el
// CLI eso implica renovarlo si venció (ver cmd/asterion/main.go:apiToken).
// Cómo la API arma o valida ese token es un detalle interno suyo; el
// cliente solo sabe que existe /auth/cli/*.
type Client struct {
	BaseURL    string
	TokenFunc  func() (string, error)
	HTTPClient *http.Client
}

// New arma un Client autenticado contra baseURL (ej. "http://localhost:8000"),
// resolviendo el token de autenticación con tokenFunc en cada llamada.
func New(baseURL string, tokenFunc func() (string, error)) *Client {
	return &Client{BaseURL: baseURL, TokenFunc: tokenFunc, HTTPClient: http.DefaultClient}
}

// NewUnauthenticated arma un Client sin sesión, para los únicos endpoints
// que no la requieren: el propio flujo de login (/auth/cli/request-code,
// /auth/cli/verify-code, /auth/cli/refresh).
func NewUnauthenticated(baseURL string) *Client {
	return &Client{BaseURL: baseURL, HTTPClient: http.DefaultClient}
}

// APIError envuelve una respuesta de error de la API (status >= 300) con el
// mensaje `detail` que devuelve FastAPI.
type APIError struct {
	StatusCode int
	Detail     string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("la API respondió %d: %s", e.StatusCode, e.Detail)
}

func (c *Client) do(method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	if c.TokenFunc != nil {
		token, err := c.TokenFunc()
		if err != nil {
			return fmt.Errorf("no se pudo obtener un token válido, ejecuta 'asterion login': %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo contactar la API de Asterion (%s): %w", c.BaseURL, err)
	}
	defer resp.Body.Close()

	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var errBody struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(data, &errBody)
		detail := errBody.Detail
		if detail == "" {
			detail = string(data)
		}
		return &APIError{StatusCode: resp.StatusCode, Detail: detail}
	}

	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Session es una sesión de Asterion Cloud: un access token para llamar a
// la API (vía Authorization: Bearer) y un refresh token para renovarlo sin
// volver a pedir un código. Cómo se arman por dentro es un detalle interno
// de la API — este es el único contrato que ve el CLI.
type Session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// RequestLoginCode le pide a Asterion Cloud que mande un código de acceso
// de un solo uso al email dado (POST /auth/cli/request-code). No requiere
// sesión previa.
func (c *Client) RequestLoginCode(email string) error {
	return c.do(http.MethodPost, "/auth/cli/request-code", map[string]any{"email": email}, nil)
}

// VerifyLoginCode canjea el código recibido por email por una Session
// (POST /auth/cli/verify-code). No requiere sesión previa.
func (c *Client) VerifyLoginCode(email, code string) (Session, error) {
	var out Session
	err := c.do(http.MethodPost, "/auth/cli/verify-code", map[string]any{"email": email, "code": code}, &out)
	return out, err
}

// RefreshSession renueva una Session vencida sin pedir un código nuevo
// (POST /auth/cli/refresh). No requiere sesión previa (usa el refresh token).
func (c *Client) RefreshSession(refreshToken string) (Session, error) {
	var out Session
	err := c.do(http.MethodPost, "/auth/cli/refresh", map[string]any{"refresh_token": refreshToken}, &out)
	return out, err
}

// Me devuelve el perfil del usuario autenticado (GET /auth/me).
func (c *Client) Me() (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, "/auth/me", nil, &out)
	return out, err
}

// ListProjects lista los proyectos a los que pertenece el usuario autenticado.
func (c *Client) ListProjects() ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, "/projects", nil, &out)
	return out, err
}

// CreateProject da de alta un proyecto nuevo en Asterion Cloud
// (POST /projects) — quien lo crea queda como owner. Lo usa `asterion cloud
// connect`/`install-agent` cuando el usuario no tiene ningún proyecto
// todavía y elige crear uno ahí mismo en vez de cortar el flujo.
func (c *Client) CreateProject(name, description string) (map[string]any, error) {
	payload := map[string]any{"name": name}
	if description != "" {
		payload["description"] = description
	}
	var out map[string]any
	err := c.do(http.MethodPost, "/projects", payload, &out)
	return out, err
}

// ConnectLocalInstance vincula una instancia creada localmente
// (asterion instances add) a un proyecto de Asterion Cloud, sin
// duplicarla: si externalRef ya está conectado, la API devuelve la misma
// instancia en vez de crear una nueva (POST /projects/{slug}/instances/connect-local).
func (c *Client) ConnectLocalInstance(projectSlug string, payload map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/instances/connect-local", projectSlug), payload, &out)
	return out, err
}

// ConnectLocalPlugin vincula un plugin instalado localmente
// (asterion plugin install) a un proyecto de Asterion Cloud, sin
// duplicarlo: si externalRef ya está conectado, la API devuelve el mismo
// registro en vez de crear uno nuevo (POST /projects/{slug}/plugins/connect-local).
func (c *Client) ConnectLocalPlugin(projectSlug string, payload map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/plugins/connect-local", projectSlug), payload, &out)
	return out, err
}

// DisconnectPlugin desconecta un plugin de un proyecto de Asterion Cloud
// (DELETE /projects/{slug}/plugins/{id}) — a diferencia de una instancia
// (ver DeleteInstance), acá el backend no borra la fila: la marca
// 'disconnected', lo que deja su external_ref libre para reconectarse al
// mismo proyecto o a uno distinto (ver connect_local_plugin del backend).
// No toca nada de la instalación local — para eso está
// 'asterion plugin remove'.
func (c *Client) DisconnectPlugin(projectSlug string, pluginID int) error {
	return c.do(http.MethodDelete, fmt.Sprintf("/projects/%s/plugins/%d", projectSlug, pluginID), nil, nil)
}

// ListPlugins lista los plugins conectados a un proyecto.
func (c *Client) ListPlugins(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/plugins", projectSlug), nil, &out)
	return out, err
}

// ListServices consulta el Service Registry de un proyecto
// (GET /projects/{slug}/services) — servicios con réplicas agregadas de
// todas las instancias que los reportaron por heartbeat (ver
// 'plugin set-service' y reportHeartbeat en cmd/asterion/agent.go).
func (c *Client) ListServices(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/services", projectSlug), nil, &out)
	return out, err
}

// CreateInstanceAPIKey genera una API key nueva para que asterion agent-run
// pueda reportar métricas de una instancia (POST /instances/{id}/api-keys).
// La clave cruda solo se devuelve en esta llamada — no se puede volver a leer.
func (c *Client) CreateInstanceAPIKey(instanceID int, label string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/instances/%d/api-keys", instanceID), map[string]any{"label": label}, &out)
	return out, err
}

// GetAgentStatus consulta el estado del agente de una instancia
// (GET /instances/{id}/agent-status): online/offline/stale/unknown,
// calculado del lado del servidor a partir del último heartbeat.
func (c *Client) GetAgentStatus(instanceID int) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/instances/%d/agent-status", instanceID), nil, &out)
	return out, err
}

// RevokeAgent revoca todas las API keys activas de una instancia
// (POST /instances/{id}/agent/revoke) — el paso del lado de Cloud antes de
// desinstalar el servicio local con `asterion cloud uninstall-agent`.
func (c *Client) RevokeAgent(instanceID int) error {
	return c.do(http.MethodPost, fmt.Sprintf("/instances/%d/agent/revoke", instanceID), nil, nil)
}

// DeleteInstance desconecta una instancia de Asterion Cloud por completo
// (DELETE /instances/{id}) — a diferencia de un plugin (ver
// DisconnectPlugin), acá no hay estado intermedio 'disconnected': la fila
// se borra, lo que deja su external_ref libre para volver a conectarse a
// cualquier proyecto (el mismo u otro) la próxima vez con
// 'asterion cloud connect'. No toca nada del perfil SSH local
// (localstore) — para eso está 'asterion instances remove'.
func (c *Client) DeleteInstance(instanceID int) error {
	return c.do(http.MethodDelete, fmt.Sprintf("/instances/%d", instanceID), nil, nil)
}

// ListCloudAccounts lista las cuentas cloud conectadas a un proyecto.
func (c *Client) ListCloudAccounts(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/cloud-accounts", projectSlug), nil, &out)
	return out, err
}

// CreateCloudAccount conecta una cuenta cloud nueva a un proyecto. payload
// debe incluir provider_id, alias, region_default y credentials (ver
// app/schemas/cloud_accounts.py del backend para el contrato exacto).
func (c *Client) CreateCloudAccount(projectSlug string, payload map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/cloud-accounts", projectSlug), payload, &out)
	return out, err
}

// ListInstances lista las instancias de un proyecto.
func (c *Client) ListInstances(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/instances", projectSlug), nil, &out)
	return out, err
}

// ListProvisioningRequests lista el historial de solicitudes de
// aprovisionamiento de un proyecto.
func (c *Client) ListProvisioningRequests(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/provisioning-requests", projectSlug), nil, &out)
	return out, err
}

// CreateProvisioningRequest es el paso "Describir": crea una solicitud en
// estado draft con resourceType (network|instance|managed_database|
// storage_bucket) y su spec, sin validar ni aplicar nada todavía.
func (c *Client) CreateProvisioningRequest(projectSlug string, resourceType string, spec map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/provisioning-requests", projectSlug), map[string]any{
		"resource_type": resourceType,
		"spec":          spec,
	}, &out)
	return out, err
}

// GetProvisioningRequest devuelve el estado actual de una solicitud y, si
// ya fue planificada, sus plan_steps.
func (c *Client) GetProvisioningRequest(requestID int) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/provisioning-requests/%d", requestID), nil, &out)
	return out, err
}

// PlanProvisioningRequest es "Validar + Planificar + Estimar": arma el DAG
// de pasos y calcula el costo mensual estimado. No aplica nada todavía.
func (c *Client) PlanProvisioningRequest(requestID int) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/provisioning-requests/%d/plan", requestID), nil, &out)
	return out, err
}

// ConfirmProvisioningRequest es "Confirmar": aprueba explícitamente un plan
// ya estimado. Requerido antes de poder aplicarlo.
func (c *Client) ConfirmProvisioningRequest(requestID int) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/provisioning-requests/%d/confirm", requestID), nil, &out)
	return out, err
}

// ApplyProvisioningRequest es "Aplicar + Verificar": ejecuta cada paso del
// plan en orden. Requiere que la solicitud esté confirmed.
func (c *Client) ApplyProvisioningRequest(requestID int) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/provisioning-requests/%d/apply", requestID), nil, &out)
	return out, err
}

// SearchMarketplacePlugins busca plugins públicos del marketplace de
// Asterion Cloud (GET /marketplace/plugins) — no requiere sesión (el
// endpoint es público), pero si TokenFunc resuelve una, cada resultado
// viene con is_purchased/purchase_required calculados contra ese usuario
// (ver marketplace_repo._SELECT_WITH_ENTITLEMENT del backend).
func (c *Client) SearchMarketplacePlugins(q string) ([]map[string]any, error) {
	path := "/marketplace/plugins"
	if q != "" {
		path += "?q=" + url.QueryEscape(q)
	}
	var out []map[string]any
	err := c.do(http.MethodGet, path, nil, &out)
	return out, err
}

// GetMarketplacePlugin devuelve el detalle de un plugin del marketplace por
// su slug (GET /marketplace/plugins/{slug}) — repo_url viene nil
// (purchase_required=true) si es de pago y el usuario autenticado no lo
// compró ni lo publicó.
func (c *Client) GetMarketplacePlugin(slug string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/marketplace/plugins/%s", slug), nil, &out)
	return out, err
}

// CheckoutMarketplacePlugin inicia la compra de un plugin pago del
// marketplace (POST /marketplace/plugins/{slug}/checkout) — devuelve
// init_point, la URL de Checkout Pro de MercadoPago para completar el pago
// en el navegador. Requiere sesión.
func (c *Client) CheckoutMarketplacePlugin(slug string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/marketplace/plugins/%s/checkout", slug), nil, &out)
	return out, err
}

// ---- Tasks (checklist por proyecto: fases y tareas) ----

// GetTaskBoard devuelve las fases de un proyecto, cada una con sus tareas e
// IDs (GET /projects/{slug}/tasks/board). Es lo que hace falta para conocer
// el phase_id al que agregar una tarea.
func (c *Client) GetTaskBoard(projectSlug string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/tasks/board", projectSlug), nil, &out)
	return out, err
}

// CreateTaskPhase crea una fase nueva en el checklist del proyecto
// (POST /projects/{slug}/tasks/phases).
func (c *Client) CreateTaskPhase(projectSlug, name, description string) (map[string]any, error) {
	payload := map[string]any{"name": name}
	if description != "" {
		payload["description"] = description
	}
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/tasks/phases", projectSlug), payload, &out)
	return out, err
}

// CreateTaskItem agrega una tarea a una fase
// (POST /projects/{slug}/tasks/phases/{phaseID}/items). status es uno de
// pendiente|en_progreso|completada (vacío = pendiente, el default de la API).
func (c *Client) CreateTaskItem(projectSlug string, phaseID int, title, description, status string) (map[string]any, error) {
	payload := map[string]any{"title": title}
	if description != "" {
		payload["description"] = description
	}
	if status != "" {
		payload["status"] = status
	}
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/tasks/phases/%d/items", projectSlug, phaseID), payload, &out)
	return out, err
}

// SetTaskItemStatus cambia el estado de una tarea
// (PATCH /projects/{slug}/tasks/items/{itemID}/status).
func (c *Client) SetTaskItemStatus(projectSlug string, itemID int, status string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPatch, fmt.Sprintf("/projects/%s/tasks/items/%d/status", projectSlug, itemID), map[string]any{"status": status}, &out)
	return out, err
}

// ---- Stages (etapas que agrupan fases) ----

// CreateStage crea una etapa en el proyecto
// (POST /projects/{slug}/tasks/stages). payload: name (obligatorio), description
// y responsable_id opcionales.
func (c *Client) CreateStage(projectSlug string, payload map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/tasks/stages", projectSlug), payload, &out)
	return out, err
}

// MovePhaseToStage mueve una fase a una etapa (o la saca, con stageID nil)
// (PATCH /projects/{slug}/tasks/phases/{phaseID}/stage).
func (c *Client) MovePhaseToStage(projectSlug string, phaseID int, stageID *int) (map[string]any, error) {
	var sid any
	if stageID != nil {
		sid = *stageID
	}
	var out map[string]any
	err := c.do(http.MethodPatch, fmt.Sprintf("/projects/%s/tasks/phases/%d/stage", projectSlug, phaseID), map[string]any{"stage_id": sid}, &out)
	return out, err
}

// ---- Sugerencias del proyecto (panel de sugerencias de colaboradores) ----

// ListSuggestions lista las sugerencias de un proyecto
// (GET /projects/{slug}/tasks/suggestions).
func (c *Client) ListSuggestions(projectSlug string) ([]map[string]any, error) {
	var out []map[string]any
	err := c.do(http.MethodGet, fmt.Sprintf("/projects/%s/tasks/suggestions", projectSlug), nil, &out)
	return out, err
}

// CreateSuggestion propone una sugerencia
// (POST /projects/{slug}/tasks/suggestions). payload: contenido (obligatorio),
// titulo y categoria (opcionales).
func (c *Client) CreateSuggestion(projectSlug string, payload map[string]any) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPost, fmt.Sprintf("/projects/%s/tasks/suggestions", projectSlug), payload, &out)
	return out, err
}

// SetSuggestionStatus cambia el estado de una sugerencia
// (PATCH /projects/{slug}/tasks/suggestions/{id}/estado). estado: abierta|
// en_revision|aceptada|implementada|descartada.
func (c *Client) SetSuggestionStatus(projectSlug string, suggestionID int, estado string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodPatch, fmt.Sprintf("/projects/%s/tasks/suggestions/%d/estado", projectSlug, suggestionID), map[string]any{"estado": estado}, &out)
	return out, err
}
