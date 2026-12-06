package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"asterion-core/internal/localtasks"
)

func tasksLocalCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "local",
		Short: "Tablero local-first: etapas, fases y tareas sin Cloud",
		Long: "Proyecto local-first: los datos viven en .asterion/project.json y se pueden\n" +
			"importar/exportar como Markdown. No requiere sesión ni conexión a Asterion\n" +
			"Cloud. Conectar Cloud es una decisión explícita (`connect` + `push/pull`).",
	}
	root.AddCommand(
		tasksLocalInitCmd(),
		tasksLocalBoardCmd(),
		tasksLocalAddStageCmd(),
		tasksLocalAddPhaseCmd(),
		tasksLocalAddTaskCmd(),
		tasksLocalStatusCmd(),
		tasksLocalEditStageCmd(),
		tasksLocalRmStageCmd(),
		tasksLocalEditPhaseCmd(),
		tasksLocalRmPhaseCmd(),
		tasksLocalMovePhaseCmd(),
		tasksLocalEditTaskCmd(),
		tasksLocalRmTaskCmd(),
		tasksLocalMoveTaskCmd(),
		tasksLocalImportCmd(),
		tasksLocalExportCmd(),
		tasksLocalValidateCmd(),
		tasksLocalConnectCmd(),
		tasksLocalDisconnectCmd(),
		tasksLocalPushCmd(),
		tasksLocalPullCmd(),
	)
	return root
}

func tasksLocalInitCmd() *cobra.Command {
	var dir string
	var force bool
	cmd := &cobra.Command{
		Use:   "init [nombre]",
		Short: "Crea .asterion/project.json y TASKS.md en el proyecto actual",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			project, err := localtasks.Init(dir, name, force)
			if err != nil {
				return err
			}
			root, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			if err := localtasks.WriteMarkdown(filepath.Join(root, localtasks.MarkdownFile), project.ExportMarkdown()); err != nil {
				return err
			}
			fmt.Printf("✓ Proyecto local %q creado en %s\n", project.Name, filepath.Join(root, localtasks.DataDir, localtasks.ProjectFile))
			fmt.Println("  Siguiente: asterion tasks local add-stage \"Etapa\"")
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().BoolVar(&force, "force", false, "Reinicia el proyecto local si ya existe")
	return cmd
}

func tasksLocalBoardCmd() *cobra.Command {
	var dir, status, stage, text string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "board",
		Short: "Muestra etapas, fases y tareas locales con sus IDs",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, _, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if asJSON {
				printJSON(project)
				return nil
			}
			printLocalBoardFiltered(project, status, stage, text)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&status, "status", "", "Filtrar por estado: pendiente|en_progreso|completada")
	cmd.Flags().StringVar(&stage, "stage", "", "Filtrar por nombre o ID de etapa")
	cmd.Flags().StringVar(&text, "query", "", "Filtrar por texto en etapa/fase/tarea")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Salida JSON")
	return cmd
}

func tasksLocalAddStageCmd() *cobra.Command {
	var dir, desc string
	cmd := &cobra.Command{
		Use:   "add-stage <nombre>",
		Short: "Agrega una etapa local",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			stage, err := project.AddStage(args[0], desc)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Etapa %s · %s\n", stage.ID, stage.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción")
	return cmd
}

func tasksLocalAddPhaseCmd() *cobra.Command {
	var dir, desc string
	cmd := &cobra.Command{
		Use:   "add-phase <stage-id> <nombre>",
		Short: "Agrega una fase local dentro de una etapa",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			phase, err := project.AddPhase(args[0], args[1], desc)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Fase %s · %s\n", phase.ID, phase.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción")
	return cmd
}

func tasksLocalAddTaskCmd() *cobra.Command {
	var dir, desc, status string
	cmd := &cobra.Command{
		Use:   "add-task <phase-id> <título>",
		Short: "Agrega una tarea local a una fase",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			task, err := project.AddTask(args[0], args[1], desc, status)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Tarea %s · [%s] %s\n", task.ID, task.Status, task.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&desc, "desc", "", "Descripción")
	cmd.Flags().StringVar(&status, "status", "pendiente", "pendiente|en_progreso|completada")
	return cmd
}

func tasksLocalStatusCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "status <task-id> <pendiente|en_progreso|completada>",
		Short: "Cambia el estado de una tarea local",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			task, err := project.SetStatus(args[0], args[1])
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ %s → %s\n", task.ID, task.Status)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalEditStageCmd() *cobra.Command {
	var dir, name, desc string
	cmd := &cobra.Command{
		Use:   "edit-stage <stage-id>",
		Short: "Edita el nombre/descripción de una etapa local",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			stage := project.Stage(args[0])
			if stage == nil {
				return fmt.Errorf("etapa no encontrada: %s", args[0])
			}
			if name == "" {
				name = stage.Name
			}
			updated, err := project.EditStage(args[0], name, desc)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Etapa %s · %s\n", updated.ID, updated.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&name, "name", "", "Nuevo nombre")
	cmd.Flags().StringVar(&desc, "desc", "", "Nueva descripción")
	return cmd
}

func tasksLocalRmStageCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "rm-stage <stage-id>",
		Short: "Elimina una etapa local y sus fases/tareas",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if err := project.DeleteStage(args[0]); err != nil {
				return err
			}
			return project.Save(root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalEditPhaseCmd() *cobra.Command {
	var dir, name, desc string
	cmd := &cobra.Command{
		Use:   "edit-phase <phase-id>",
		Short: "Edita el nombre/descripción de una fase local",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			_, phase := project.FindPhase(args[0])
			if phase == nil {
				return fmt.Errorf("fase no encontrada: %s", args[0])
			}
			if name == "" {
				name = phase.Name
			}
			updated, err := project.EditPhase(args[0], name, desc)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Fase %s · %s\n", updated.ID, updated.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&name, "name", "", "Nuevo nombre")
	cmd.Flags().StringVar(&desc, "desc", "", "Nueva descripción")
	return cmd
}

func tasksLocalRmPhaseCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "rm-phase <phase-id>",
		Short: "Elimina una fase local y sus tareas",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if err := project.DeletePhase(args[0]); err != nil {
				return err
			}
			return project.Save(root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalMovePhaseCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "move-phase <phase-id> <stage-id>",
		Short: "Mueve una fase local a otra etapa",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if err := project.MovePhase(args[0], args[1]); err != nil {
				return err
			}
			return project.Save(root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalEditTaskCmd() *cobra.Command {
	var dir, title, desc string
	cmd := &cobra.Command{
		Use:   "edit-task <task-id>",
		Short: "Edita el título/descripción de una tarea local",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			_, _, task := project.FindTask(args[0])
			if task == nil {
				return fmt.Errorf("tarea no encontrada: %s", args[0])
			}
			if title == "" {
				title = task.Title
			}
			updated, err := project.EditTask(args[0], title, desc)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Tarea %s · %s\n", updated.ID, updated.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&title, "title", "", "Nuevo título")
	cmd.Flags().StringVar(&desc, "desc", "", "Nueva descripción")
	return cmd
}

func tasksLocalRmTaskCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "rm-task <task-id>",
		Short: "Elimina una tarea local",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if err := project.DeleteTask(args[0]); err != nil {
				return err
			}
			return project.Save(root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalMoveTaskCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "move-task <task-id> <phase-id>",
		Short: "Mueve una tarea local a otra fase",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if err := project.MoveTask(args[0], args[1]); err != nil {
				return err
			}
			return project.Save(root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalImportCmd() *cobra.Command {
	var dir string
	var replace bool
	cmd := &cobra.Command{
		Use:   "import <archivo.md>",
		Short: "Importa etapas/fases/checklists desde Markdown",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			content, err := localtasks.ParseMarkdownFile(args[0])
			if err != nil {
				return err
			}
			result, err := localtasks.ImportMarkdown(project, content, replace)
			if err != nil {
				return err
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Importado: %d etapa(s), %d fase(s), %d tarea(s) nuevas, %d actualizadas, %d omitidas\n",
				result.StagesCreated, result.PhasesCreated, result.TasksCreated, result.TasksUpdated, result.Skipped)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().BoolVar(&replace, "replace", false, "Reemplaza todo el tablero local antes de importar")
	return cmd
}

func tasksLocalExportCmd() *cobra.Command {
	var dir, out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Exporta el tablero local a Markdown",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if out == "" {
				out = filepath.Join(root, localtasks.MarkdownFile)
			} else if !filepath.IsAbs(out) {
				out = filepath.Join(root, out)
			}
			if err := localtasks.WriteMarkdown(out, project.ExportMarkdown()); err != nil {
				return err
			}
			fmt.Printf("✓ Exportado a %s\n", out)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	cmd.Flags().StringVar(&out, "out", "", "Archivo de salida (default TASKS.md)")
	return cmd
}

func tasksLocalValidateCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Valida IDs, nombres, estados y versión del proyecto local",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			problems := project.Validate()
			if len(problems) == 0 {
				s, p, t, done := project.Counts()
				fmt.Printf("✓ Proyecto válido: %d etapa(s), %d fase(s), %d tarea(s), %d completada(s)\n", s, p, t, done)
				return nil
			}
			for _, problem := range problems {
				fmt.Fprintln(os.Stderr, "-", problem)
			}
			return fmt.Errorf("%d problema(s) en %s", len(problems), root)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalConnectCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "connect <cloud-project-slug>",
		Short: "Vincula el proyecto local a un proyecto de Cloud (opcional)",
		Long: "Solo guarda el slug de Cloud en el proyecto local. No sincroniza nada ni\n" +
			"requiere sesión: la sincronización es explícita con 'push' o 'pull'.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			project.CloudProjectSlug = strings.TrimSpace(args[0])
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Printf("✓ Proyecto local vinculado a Cloud: %s\n", project.CloudProjectSlug)
			fmt.Println("  El proyecto sigue funcionando local. Sincronizá con: asterion tasks local push")
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalDisconnectCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "disconnect",
		Short: "Desvincula Cloud sin borrar el tablero local",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			project.CloudProjectSlug = ""
			for si := range project.Stages {
				project.Stages[si].CloudID = 0
				for pi := range project.Stages[si].Phases {
					project.Stages[si].Phases[pi].CloudID = 0
					for ti := range project.Stages[si].Phases[pi].Tasks {
						project.Stages[si].Phases[pi].Tasks[ti].CloudID = 0
					}
				}
			}
			if err := project.Save(root); err != nil {
				return err
			}
			fmt.Println("✓ Cloud desvinculado. El tablero local quedó intacto.")
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalPushCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Crea/actualiza el tablero local en Cloud (requiere sesión y connect)",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if project.CloudProjectSlug == "" {
				return fmt.Errorf("primero ejecutá 'asterion tasks local connect <proyecto-cloud>'")
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			if err := pushLocalProject(client, project, root); err != nil {
				return err
			}
			fmt.Printf("✓ Push completado a %s\n", project.CloudProjectSlug)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func tasksLocalPullCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Trae el tablero de Cloud al proyecto local (requiere sesión y connect)",
		RunE: func(cmd *cobra.Command, args []string) error {
			project, root, err := localtasks.Load(dir)
			if err != nil {
				return err
			}
			if project.CloudProjectSlug == "" {
				return fmt.Errorf("primero ejecutá 'asterion tasks local connect <proyecto-cloud>'")
			}
			client, err := newAPIClient()
			if err != nil {
				return err
			}
			if err := pullLocalProject(client, project, root); err != nil {
				return err
			}
			fmt.Printf("✓ Pull completado desde %s\n", project.CloudProjectSlug)
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "Directorio del proyecto")
	return cmd
}

func printLocalBoardFiltered(project *localtasks.Project, status, stageFilter, text string) {
	query := strings.ToLower(strings.TrimSpace(text))
	fmt.Printf("%s\n", project.Name)
	if project.CloudProjectSlug != "" {
		fmt.Printf("Cloud: %s (sincronización explícita)\n", project.CloudProjectSlug)
	} else {
		fmt.Println("Cloud: no conectado")
	}
	for _, stage := range project.Stages {
		if stageFilter != "" && !strings.EqualFold(stage.ID, stageFilter) && !strings.EqualFold(stage.Name, stageFilter) {
			continue
		}
		stageMatches := query == "" || strings.Contains(strings.ToLower(stage.Name+" "+stage.Description), query)
		var lines []string
		for _, phase := range stage.Phases {
			phaseMatches := query == "" || strings.Contains(strings.ToLower(phase.Name+" "+phase.Description), query)
			var taskLines []string
			for _, task := range phase.Tasks {
				if status != "" && task.Status != status {
					continue
				}
				if query != "" && !stageMatches && !phaseMatches && !strings.Contains(strings.ToLower(task.Title+" "+task.Description), query) {
					continue
				}
				mark := " "
				if task.Status == "completada" {
					mark = "x"
				} else if task.Status == "en_progreso" {
					mark = "~"
				}
				taskLines = append(taskLines, fmt.Sprintf("    [%s] [%s] %s", task.ID, mark, task.Title))
			}
			if len(taskLines) > 0 {
				if stageMatches || phaseMatches || query == "" {
					lines = append(lines, fmt.Sprintf("  [%s] %s", phase.ID, phase.Name))
				}
				lines = append(lines, taskLines...)
			}
		}
		if len(lines) == 0 && (stageMatches || query == "") {
			lines = []string{}
		}
		if len(lines) > 0 || (query == "" && stageFilter != "") || (query == "" && stageFilter == "") {
			fmt.Printf("\n[%s] %s\n", stage.ID, stage.Name)
			for _, line := range lines {
				fmt.Println(line)
			}
		}
	}
}

func pushLocalProject(client interface {
	CreateStage(string, map[string]any) (map[string]any, error)
	CreateTaskPhase(string, string, string) (map[string]any, error)
	CreateTaskItem(string, int, string, string, string) (map[string]any, error)
	SetTaskItemStatus(string, int, string) (map[string]any, error)
	MovePhaseToStage(string, int, *int) (map[string]any, error)
}, project *localtasks.Project, root string) error {
	slug := project.CloudProjectSlug
	for si := range project.Stages {
		stage := &project.Stages[si]
		if stage.CloudID == 0 {
			desc := stage.Description
			out, err := client.CreateStage(slug, map[string]any{"name": stage.Name, "description": desc})
			if err != nil {
				return fmt.Errorf("crear etapa %q: %w", stage.Name, err)
			}
			stage.CloudID = extractID(out)
			if stage.CloudID == 0 {
				return fmt.Errorf("Cloud no devolvió el id de la etapa %q", stage.Name)
			}
			if err := project.Save(root); err != nil {
				return err
			}
		}
		for pi := range stage.Phases {
			phase := &stage.Phases[pi]
			if phase.CloudID == 0 {
				out, err := client.CreateTaskPhase(slug, phase.Name, phase.Description)
				if err != nil {
					return fmt.Errorf("crear fase %q: %w", phase.Name, err)
				}
				phase.CloudID = extractID(out)
				if phase.CloudID == 0 {
					return fmt.Errorf("Cloud no devolvió el id de la fase %q", phase.Name)
				}
				if stage.CloudID != 0 {
					stageID := stage.CloudID
					if _, err := client.MovePhaseToStage(slug, phase.CloudID, &stageID); err != nil {
						return fmt.Errorf("mover fase %q a etapa: %w", phase.Name, err)
					}
				}
				if err := project.Save(root); err != nil {
					return err
				}
			}
			for ti := range phase.Tasks {
				task := &phase.Tasks[ti]
				if task.CloudID == 0 {
					out, err := client.CreateTaskItem(slug, phase.CloudID, task.Title, task.Description, task.Status)
					if err != nil {
						return fmt.Errorf("crear tarea %q: %w", task.Title, err)
					}
					task.CloudID = extractID(out)
					if task.CloudID == 0 {
						return fmt.Errorf("Cloud no devolvió el id de la tarea %q", task.Title)
					}
					if err := project.Save(root); err != nil {
						return err
					}
				} else {
					if _, err := client.SetTaskItemStatus(slug, task.CloudID, task.Status); err != nil {
						return fmt.Errorf("actualizar tarea %q: %w", task.Title, err)
					}
				}
			}
		}
	}
	return nil
}

func pullLocalProject(client interface {
	GetTaskBoard(string) (map[string]any, error)
}, project *localtasks.Project, root string) error {
	board, err := client.GetTaskBoard(project.CloudProjectSlug)
	if err != nil {
		return err
	}
	if name, ok := board["project_name"].(string); ok && name != "" {
		project.Name = name
	}
	for _, rawStage := range asSlice(board["stages"]) {
		stageMap, ok := rawStage.(map[string]any)
		if !ok {
			continue
		}
		stage := ensureLocalStage(project, stageMap)
		for _, rawPhase := range asSlice(stageMap["phases"]) {
			phaseMap, ok := rawPhase.(map[string]any)
			if !ok {
				continue
			}
			phase := ensureLocalPhase(stage, phaseMap)
			mergeLocalTasks(phase, phaseMap)
		}
	}
	for _, rawPhase := range asSlice(board["phases"]) {
		phaseMap, ok := rawPhase.(map[string]any)
		if !ok {
			continue
		}
		stage := ensureLocalNamedStage(project, "Sin etapa")
		phase := ensureLocalPhase(stage, phaseMap)
		mergeLocalTasks(phase, phaseMap)
	}
	return project.Save(root)
}

func ensureLocalStage(project *localtasks.Project, data map[string]any) *localtasks.Stage {
	cloudID := intValue(data["id"])
	name := stringValue(data["name"])
	for si := range project.Stages {
		if (cloudID != 0 && project.Stages[si].CloudID == cloudID) || strings.EqualFold(project.Stages[si].Name, name) {
			project.Stages[si].CloudID = cloudID
			if name != "" {
				project.Stages[si].Name = name
			}
			if desc := stringValue(data["description"]); desc != "" {
				project.Stages[si].Description = desc
			}
			return &project.Stages[si]
		}
	}
	project.Stages = append(project.Stages, localtasks.Stage{Name: name, CloudID: cloudID})
	return &project.Stages[len(project.Stages)-1]
}

func ensureLocalNamedStage(project *localtasks.Project, name string) *localtasks.Stage {
	for si := range project.Stages {
		if strings.EqualFold(project.Stages[si].Name, name) {
			return &project.Stages[si]
		}
	}
	project.Stages = append(project.Stages, localtasks.Stage{Name: name})
	return &project.Stages[len(project.Stages)-1]
}

func ensureLocalPhase(stage *localtasks.Stage, data map[string]any) *localtasks.Phase {
	cloudID := intValue(data["id"])
	name := stringValue(data["name"])
	for pi := range stage.Phases {
		if (cloudID != 0 && stage.Phases[pi].CloudID == cloudID) || strings.EqualFold(stage.Phases[pi].Name, name) {
			stage.Phases[pi].CloudID = cloudID
			if name != "" {
				stage.Phases[pi].Name = name
			}
			if desc := stringValue(data["description"]); desc != "" {
				stage.Phases[pi].Description = desc
			}
			return &stage.Phases[pi]
		}
	}
	stage.Phases = append(stage.Phases, localtasks.Phase{Name: name, CloudID: cloudID})
	return &stage.Phases[len(stage.Phases)-1]
}

func mergeLocalTasks(phase *localtasks.Phase, data map[string]any) {
	for _, rawTask := range asSlice(data["items"]) {
		taskMap, ok := rawTask.(map[string]any)
		if !ok {
			continue
		}
		cloudID := intValue(taskMap["id"])
		title := stringValue(taskMap["title"])
		status := stringValue(taskMap["status"])
		if !localtasks.ValidStatus(status) {
			status = "pendiente"
		}
		found := false
		for ti := range phase.Tasks {
			if (cloudID != 0 && phase.Tasks[ti].CloudID == cloudID) || strings.EqualFold(phase.Tasks[ti].Title, title) {
				phase.Tasks[ti].CloudID = cloudID
				if title != "" {
					phase.Tasks[ti].Title = title
				}
				phase.Tasks[ti].Description = stringValue(taskMap["description"])
				phase.Tasks[ti].Status = status
				found = true
				break
			}
		}
		if found {
			continue
		}
		phase.Tasks = append(phase.Tasks, localtasks.Task{
			Title: title, Description: stringValue(taskMap["description"]), Status: status, CloudID: cloudID,
		})
	}
}

func asSlice(value any) []any {
	if values, ok := value.([]any); ok {
		return values
	}
	return nil
}

func extractID(value map[string]any) int {
	if value == nil {
		return 0
	}
	if id := intValue(value["id"]); id != 0 {
		return id
	}
	for _, key := range []string{"stage", "phase", "item", "task", "data"} {
		if nested, ok := value[key].(map[string]any); ok {
			if id := intValue(nested["id"]); id != 0 {
				return id
			}
		}
	}
	return 0
}

func intValue(value any) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case int:
		return number
	case int64:
		return int(number)
	case string:
		parsed, _ := strconv.Atoi(number)
		return parsed
	default:
		return 0
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
