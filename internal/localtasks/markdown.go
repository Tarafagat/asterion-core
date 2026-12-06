package localtasks

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

var checkboxPattern = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]\s+(.+?)\s*$`)

type ImportResult struct {
	StagesCreated int
	PhasesCreated int
	TasksCreated  int
	TasksUpdated  int
	Skipped       int
}

func (p *Project) ExportMarkdown() string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(p.Name)
	b.WriteString("\n\n")
	b.WriteString("> Proyecto local-first de Asterion. No requiere Cloud para editar este tablero.\n")
	if p.CloudProjectSlug != "" {
		b.WriteString("> Cloud: `" + p.CloudProjectSlug + "` (sincronización explícita).\n")
	}
	b.WriteString("\n")
	for _, stage := range p.Stages {
		b.WriteString("## ")
		b.WriteString(stage.Name)
		b.WriteString("\n\n")
		if stage.Description != "" {
			b.WriteString("_")
			b.WriteString(stage.Description)
			b.WriteString("_\n\n")
		}
		for _, phase := range stage.Phases {
			b.WriteString("### ")
			b.WriteString(phase.Name)
			b.WriteString("\n\n")
			if phase.Description != "" {
				b.WriteString("_")
				b.WriteString(phase.Description)
				b.WriteString("_\n\n")
			}
			for _, task := range phase.Tasks {
				mark := " "
				if task.Status == "completada" {
					mark = "x"
				}
				b.WriteString("- [")
				b.WriteString(mark)
				b.WriteString("] ")
				b.WriteString(task.Title)
				if task.Status == "en_progreso" {
					b.WriteString(" _(en progreso)_")
				}
				b.WriteString("\n")
				if task.Description != "" {
					for _, line := range strings.Split(task.Description, "\n") {
						b.WriteString("  ")
						b.WriteString(line)
						b.WriteString("\n")
					}
				}
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func ImportMarkdown(p *Project, content string, replace bool) (ImportResult, error) {
	var result ImportResult
	if replace {
		p.Stages = []Stage{}
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var stage *Stage
	var phase *Phase
	fallbackStage := func() *Stage {
		if stage != nil {
			return stage
		}
		for i := range p.Stages {
			if p.Stages[i].Name == "Sin etapa" {
				stage = &p.Stages[i]
				return stage
			}
		}
		stage = &Stage{ID: newID("stg"), Name: "Sin etapa", Phases: []Phase{}}
		p.Stages = append(p.Stages, *stage)
		stage = &p.Stages[len(p.Stages)-1]
		result.StagesCreated++
		return stage
	}
	fallbackPhase := func() *Phase {
		s := fallbackStage()
		if phase != nil {
			return phase
		}
		for i := range s.Phases {
			if s.Phases[i].Name == "General" {
				phase = &s.Phases[i]
				return phase
			}
		}
		phase = &Phase{ID: newID("phs"), Name: "General", Tasks: []Task{}}
		s.Phases = append(s.Phases, *phase)
		phase = &s.Phases[len(s.Phases)-1]
		result.PhasesCreated++
		return phase
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "# ") && !strings.HasPrefix(line, "## "):
			if p.Name == "" {
				p.Name = strings.TrimSpace(strings.TrimPrefix(line, "# "))
			}
		case strings.HasPrefix(line, "## ") && !strings.HasPrefix(line, "### "):
			name := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if name == "" {
				continue
			}
			found := false
			for i := range p.Stages {
				if strings.EqualFold(p.Stages[i].Name, name) {
					stage = &p.Stages[i]
					found = true
					break
				}
			}
			if !found {
				p.Stages = append(p.Stages, Stage{ID: newID("stg"), Name: name, Phases: []Phase{}})
				stage = &p.Stages[len(p.Stages)-1]
				result.StagesCreated++
			}
			phase = nil
		case strings.HasPrefix(line, "### "):
			name := strings.TrimSpace(strings.TrimPrefix(line, "### "))
			if name == "" {
				continue
			}
			s := stage
			if s == nil {
				s = fallbackStage()
			}
			found := false
			for i := range s.Phases {
				if strings.EqualFold(s.Phases[i].Name, name) {
					phase = &s.Phases[i]
					found = true
					break
				}
			}
			if !found {
				s.Phases = append(s.Phases, Phase{ID: newID("phs"), Name: name, Tasks: []Task{}})
				phase = &s.Phases[len(s.Phases)-1]
				result.PhasesCreated++
			}
		case checkboxPattern.MatchString(line):
			match := checkboxPattern.FindStringSubmatch(line)
			title := strings.TrimSpace(match[2])
			status := "pendiente"
			if strings.EqualFold(match[1], "x") {
				status = "completada"
			}
			if strings.HasSuffix(title, "_(en progreso)_") {
				title = strings.TrimSpace(strings.TrimSuffix(title, "_(en progreso)_"))
				status = "en_progreso"
			}
			if title == "" {
				continue
			}
			ph := phase
			if ph == nil {
				ph = fallbackPhase()
			}
			existing := false
			for i := range ph.Tasks {
				if strings.EqualFold(ph.Tasks[i].Title, title) {
					ph.Tasks[i].Status = status
					result.TasksUpdated++
					existing = true
					break
				}
			}
			if existing {
				continue
			}
			now := time.Now().UTC()
			task := Task{ID: newID("tsk"), Title: title, Status: status, CreatedAt: now}
			if status == "completada" {
				task.DoneAt = &now
			}
			ph.Tasks = append(ph.Tasks, task)
			result.TasksCreated++
		}
	}
	return result, nil
}

func WriteMarkdown(path string, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

func ParseMarkdownFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("no pude leer %s: %w", path, err)
	}
	return string(raw), nil
}
