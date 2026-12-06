package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// tasksCmd gestiona el checklist (fases y tareas) de un proyecto de Asterion
// Cloud, pegándole a la API de Tasks (/projects/{slug}/tasks/*) con la sesión
// del CLI. Todo pasa por la API para respetar permisos (recurso 'tasks') y el
// historial de cambios del proyecto. Requiere 'asterion cloud login'.
func tasksCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "tasks",
		Short: "Fases y tareas (checklist) de un proyecto de Asterion Cloud",
		Long: "Gestiona el checklist de un proyecto: lista fases y tareas con sus IDs,\n" +
			"crea fases, agrega tareas a una fase, cambia su estado, o importa muchas\n" +
			"de un archivo JSON. Requiere sesión: 'asterion cloud login'.",
	}
	root.AddCommand(
		tasksBoardCmd(),
		tasksAddPhaseCmd(),
		tasksAddCmd(),
		tasksSetStatusCmd(),
		tasksImportCmd(),
		tasksSuggestionsCmd(),
		tasksSuggestCmd(),
		tasksSuggestionStatusCmd(),
		tasksLocalCmd(),
		tasksAddStageCmd(),
		tasksMovePhaseCmd(),
	)
	return root
}

func tasksAddStageCmd() *cobra.Command {
	var desc string
	cmd := &cobra.Command{
		Use:   "add-stage <proyecto> <nombre>",
		Short: "Crea una etapa (stage) que agrupa fases",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			payload := map[string]any{"name": args[1]}
			if desc != "" {
				payload["description"] = desc
			}
			out, err := client.CreateStage(args[0], payload)
			if err != nil {
				return err
			}
			printJSON(out)
			return nil
		},
	}
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción de la etapa")
	return cmd
}

func tasksMovePhaseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "move-phase <proyecto> <fase-id> <stage-id|none>",
		Short: "Mueve una fase a una etapa (o 'none' para sacarla de toda etapa)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			phaseID, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("fase-id debe ser un número: %w", err)
			}
			var stagePtr *int
			if args[2] != "none" && args[2] != "0" {
				sid, err := strconv.Atoi(args[2])
				if err != nil {
					return fmt.Errorf("stage-id debe ser un número o 'none': %w", err)
				}
				stagePtr = &sid
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			out, err := client.MovePhaseToStage(args[0], phaseID, stagePtr)
			if err != nil {
				return err
			}
			printJSON(out)
			return nil
		},
	}
}

func validTaskStatus(s string) bool {
	return s == "pendiente" || s == "en_progreso" || s == "completada"
}

func validSuggestionStatus(s string) bool {
	switch s {
	case "abierta", "en_revision", "aceptada", "implementada", "descartada":
		return true
	}
	return false
}

func tasksSuggestionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "suggestions <proyecto>",
		Short: "Lista las sugerencias del proyecto (con sus IDs)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			out, err := client.ListSuggestions(args[0])
			if err != nil {
				return err
			}
			printJSON(out)
			return nil
		},
	}
}

func tasksSuggestCmd() *cobra.Command {
	var titulo, categoria string
	cmd := &cobra.Command{
		Use:   "suggest <proyecto> <contenido>",
		Short: "Propone una sugerencia para el proyecto",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			payload := map[string]any{"contenido": args[1]}
			if titulo != "" {
				payload["titulo"] = titulo
			}
			if categoria != "" {
				payload["categoria"] = categoria
			}
			out, err := client.CreateSuggestion(args[0], payload)
			if err != nil {
				return err
			}
			printJSON(out)
			return nil
		},
	}
	cmd.Flags().StringVar(&titulo, "titulo", "", "Título de la sugerencia (opcional)")
	cmd.Flags().StringVar(&categoria, "categoria", "", "Categoría (opcional, default general)")
	return cmd
}

func tasksSuggestionStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "suggestion-status <proyecto> <id> <estado>",
		Short: "Cambia el estado de una sugerencia (abierta|en_revision|aceptada|implementada|descartada)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("id debe ser un número: %w", err)
			}
			if !validSuggestionStatus(args[2]) {
				return fmt.Errorf("estado inválido %q (usa abierta|en_revision|aceptada|implementada|descartada)", args[2])
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			out, err := client.SetSuggestionStatus(args[0], id, args[2])
			if err != nil {
				return err
			}
			printJSON(out)
			return nil
		},
	}
}

func tasksBoardCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "board <proyecto>",
		Short: "Lista las fases y tareas del proyecto (con sus IDs)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			board, err := client.GetTaskBoard(args[0])
			if err != nil {
				return err
			}
			printJSON(board)
			return nil
		},
	}
}

func tasksAddPhaseCmd() *cobra.Command {
	var desc string
	cmd := &cobra.Command{
		Use:   "add-phase <proyecto> <nombre>",
		Short: "Crea una fase nueva en el proyecto",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			phase, err := client.CreateTaskPhase(args[0], args[1], desc)
			if err != nil {
				return err
			}
			printJSON(phase)
			return nil
		},
	}
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción de la fase")
	return cmd
}

func tasksAddCmd() *cobra.Command {
	var desc, status string
	cmd := &cobra.Command{
		Use:   "add <proyecto> <fase-id> <titulo>",
		Short: "Agrega una tarea a una fase (usa 'tasks board' para ver los fase-id)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			phaseID, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("fase-id debe ser un número: %w", err)
			}
			if status == "" {
				status = "pendiente"
			}
			if !validTaskStatus(status) {
				return fmt.Errorf("estado inválido %q (usa pendiente|en_progreso|completada)", status)
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			item, err := client.CreateTaskItem(args[0], phaseID, args[2], desc, status)
			if err != nil {
				return err
			}
			printJSON(item)
			return nil
		},
	}
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción de la tarea")
	cmd.Flags().StringVar(&status, "status", "pendiente", "Estado: pendiente|en_progreso|completada")
	return cmd
}

func tasksSetStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-status <proyecto> <tarea-id> <estado>",
		Short: "Cambia el estado de una tarea (pendiente|en_progreso|completada)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			itemID, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("tarea-id debe ser un número: %w", err)
			}
			if !validTaskStatus(args[2]) {
				return fmt.Errorf("estado inválido %q (usa pendiente|en_progreso|completada)", args[2])
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			item, err := client.SetTaskItemStatus(args[0], itemID, args[2])
			if err != nil {
				return err
			}
			printJSON(item)
			return nil
		},
	}
}

// taskImportFile es el formato del archivo que consume 'tasks import'.
type taskImportFile struct {
	Phases []taskImportPhase `json:"phases"`
}

type taskImportPhase struct {
	// Match: texto (case-insensitive) para ubicar una fase YA existente por su
	// nombre. Si queda vacío se usa Name. Si no hay match y --create-missing
	// está activo, se crea una fase con Name/Description.
	Match       string           `json:"match"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Items       []taskImportItem `json:"items"`
}

type taskImportItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

func tasksImportCmd() *cobra.Command {
	var file string
	var createMissing bool
	cmd := &cobra.Command{
		Use:   "import <proyecto>",
		Short: "Importa fases y tareas de un archivo JSON (--file)",
		Long: "Carga en bloque el checklist de un proyecto desde un JSON:\n\n" +
			"  {\n" +
			"    \"phases\": [\n" +
			"      { \"match\": \"Fase 1\", \"name\": \"Fase 1 — ...\",\n" +
			"        \"items\": [ { \"title\": \"...\", \"description\": \"...\", \"status\": \"completada\" } ] }\n" +
			"    ]\n" +
			"  }\n\n" +
			"Cada fase se ubica por 'match' (o 'name') contra las fases existentes;\n" +
			"con --create-missing, las que no existan se crean. Las tareas se agregan\n" +
			"en orden. status por defecto: pendiente.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return fmt.Errorf("--file es obligatorio (ruta al JSON con las fases/tareas)")
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("no se pudo leer %s: %w", file, err)
			}
			var spec taskImportFile
			if err := json.Unmarshal(raw, &spec); err != nil {
				return fmt.Errorf("JSON inválido en %s: %w", file, err)
			}

			project := args[0]
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			board, err := client.GetTaskBoard(project)
			if err != nil {
				return err
			}

			// Índice de fases existentes: nombre (minúscula) -> id.
			existing := map[string]int{}
			if phases, ok := board["phases"].([]any); ok {
				for _, p := range phases {
					pm, _ := p.(map[string]any)
					name, _ := pm["name"].(string)
					idf, _ := pm["id"].(float64)
					if name != "" {
						existing[strings.ToLower(name)] = int(idf)
					}
				}
			}
			findPhase := func(match string) int {
				needle := strings.ToLower(strings.TrimSpace(match))
				if needle == "" {
					return 0
				}
				for name, id := range existing {
					if strings.Contains(name, needle) {
						return id
					}
				}
				return 0
			}

			phasesCreated, itemsCreated := 0, 0
			for _, ph := range spec.Phases {
				match := ph.Match
				if match == "" {
					match = ph.Name
				}
				phaseID := findPhase(match)
				if phaseID == 0 {
					if !createMissing {
						fmt.Fprintf(os.Stderr, "⚠ no encontré una fase que coincida con %q; se omite (usa --create-missing para crearla)\n", match)
						continue
					}
					if ph.Name == "" {
						return fmt.Errorf("la fase con match %q no existe y no tiene 'name' para crearla", match)
					}
					created, err := client.CreateTaskPhase(project, ph.Name, ph.Description)
					if err != nil {
						return fmt.Errorf("creando la fase %q: %w", ph.Name, err)
					}
					idf, _ := created["id"].(float64)
					phaseID = int(idf)
					existing[strings.ToLower(ph.Name)] = phaseID
					phasesCreated++
					fmt.Printf("+ fase «%s» (id %d)\n", ph.Name, phaseID)
				}
				for _, it := range ph.Items {
					status := it.Status
					if status == "" {
						status = "pendiente"
					}
					if !validTaskStatus(status) {
						return fmt.Errorf("estado inválido %q en la tarea %q", status, it.Title)
					}
					if _, err := client.CreateTaskItem(project, phaseID, it.Title, it.Description, status); err != nil {
						return fmt.Errorf("agregando la tarea %q: %w", it.Title, err)
					}
					itemsCreated++
					fmt.Printf("  ✓ [%s] %s\n", status, it.Title)
				}
			}
			fmt.Printf("\nListo: %d fase(s) creada(s), %d tarea(s) agregada(s) en «%s».\n", phasesCreated, itemsCreated, project)
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Archivo JSON con {phases:[{match,name,description,items:[{title,description,status}]}]}")
	cmd.Flags().BoolVar(&createMissing, "create-missing", false, "Crear las fases que no existan (si no, se omiten con aviso)")
	return cmd
}
