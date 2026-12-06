package localtasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoundTripMarkdown(t *testing.T) {
	root := t.TempDir()
	project, err := Init(root, "Demo", false)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := project.AddStage("Etapa 1", "desc")
	if err != nil {
		t.Fatal(err)
	}
	phase, err := project.AddPhase(stage.ID, "Fase 1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := project.AddTask(phase.ID, "Hacer algo", "detalle", "pendiente"); err != nil {
		t.Fatal(err)
	}
	if _, err := project.AddTask(phase.ID, "Terminado", "", "completada"); err != nil {
		t.Fatal(err)
	}
	if err := project.Save(root); err != nil {
		t.Fatal(err)
	}
	md := project.ExportMarkdown()
	if !strings.Contains(md, "## Etapa 1") || !strings.Contains(md, "- [x] Terminado") {
		t.Fatalf("markdown inesperado:\n%s", md)
	}

	other, err := Init(t.TempDir(), "Importado", false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ImportMarkdown(other, md, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.TasksCreated != 2 || len(other.Stages) != 1 || len(other.Stages[0].Phases) != 1 {
		t.Fatalf("import inesperado: %+v %+v", result, other)
	}
	if got := other.Stages[0].Phases[0].Tasks[1].Status; got != "completada" {
		t.Fatalf("estado inesperado: %s", got)
	}
}

func TestInitDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	if _, err := Init(root, "Demo", false); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(root, "Otra", false); err == nil {
		t.Fatal("se esperaba error al reinicializar")
	}
	if _, err := os.Stat(filepath.Join(root, DataDir, ProjectFile)); err != nil {
		t.Fatal(err)
	}
}
