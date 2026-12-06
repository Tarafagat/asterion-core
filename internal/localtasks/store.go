package localtasks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	Version      = 1
	DataDir      = ".asterion"
	ProjectFile  = "project.json"
	MarkdownFile = "TASKS.md"
)

var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)

type Project struct {
	Version          int       `json:"version"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug,omitempty"`
	CloudProjectSlug string    `json:"cloud_project_slug,omitempty"`
	Stages           []Stage   `json:"stages"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type Stage struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	CloudID     int     `json:"cloud_id,omitempty"`
	Phases      []Phase `json:"phases"`
}

type Phase struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CloudID     int    `json:"cloud_id,omitempty"`
	Tasks       []Task `json:"tasks"`
}

type Task struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Status      string     `json:"status"`
	CloudID     int        `json:"cloud_id,omitempty"`
	DoneAt      *time.Time `json:"done_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

func FindRoot(start string) (string, error) {
	dir := start
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, DataDir, ProjectFile)); err == nil {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			break
		}
		abs = parent
	}
	return "", fmt.Errorf("no encontré %s/%s subiendo desde %s — ejecutá 'asterion tasks local init'", DataDir, ProjectFile, start)
}

func Load(start string) (*Project, string, error) {
	root, err := FindRoot(start)
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(filepath.Join(root, DataDir, ProjectFile))
	if err != nil {
		return nil, "", err
	}
	var project Project
	if err := json.Unmarshal(raw, &project); err != nil {
		return nil, "", fmt.Errorf("project.json inválido: %w", err)
	}
	return &project, root, nil
}

func Init(root, name string, force bool) (*Project, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, DataDir, ProjectFile)
	if _, err := os.Stat(path); err == nil && !force {
		return nil, fmt.Errorf("ya existe %s — usá --force para reiniciarlo", path)
	}
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(root)
	}
	project := &Project{
		Version:   Version,
		Name:      strings.TrimSpace(name),
		Slug:      slugify(name),
		Stages:    []Stage{},
		UpdatedAt: time.Now().UTC(),
	}
	if err := project.Save(root); err != nil {
		return nil, err
	}
	return project, nil
}

func (p *Project) Save(root string) error {
	p.Version = Version
	p.UpdatedAt = time.Now().UTC()
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Join(root, DataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".project-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, ProjectFile))
}

func (p *Project) AddStage(name, description string) (*Stage, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("la etapa necesita un nombre")
	}
	stage := Stage{ID: newID("stg"), Name: name, Description: strings.TrimSpace(description), Phases: []Phase{}}
	p.Stages = append(p.Stages, stage)
	return &p.Stages[len(p.Stages)-1], nil
}

func (p *Project) AddPhase(stageID, name, description string) (*Phase, error) {
	stage := p.Stage(stageID)
	if stage == nil {
		return nil, fmt.Errorf("etapa no encontrada: %s", stageID)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("la fase necesita un nombre")
	}
	phase := Phase{ID: newID("phs"), Name: name, Description: strings.TrimSpace(description), Tasks: []Task{}}
	stage.Phases = append(stage.Phases, phase)
	return &stage.Phases[len(stage.Phases)-1], nil
}

func (p *Project) AddTask(phaseID, title, description, status string) (*Task, error) {
	_, phase := p.FindPhase(phaseID)
	if phase == nil {
		return nil, fmt.Errorf("fase no encontrada: %s", phaseID)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("la tarea necesita un título")
	}
	if status == "" {
		status = "pendiente"
	}
	if !ValidStatus(status) {
		return nil, fmt.Errorf("estado inválido: %s", status)
	}
	task := Task{ID: newID("tsk"), Title: title, Description: strings.TrimSpace(description), Status: status, CreatedAt: time.Now().UTC()}
	if status == "completada" {
		now := time.Now().UTC()
		task.DoneAt = &now
	}
	phase.Tasks = append(phase.Tasks, task)
	return &phase.Tasks[len(phase.Tasks)-1], nil
}

func (p *Project) EditStage(stageID, name, description string) (*Stage, error) {
	stage := p.Stage(stageID)
	if stage == nil {
		return nil, fmt.Errorf("etapa no encontrada: %s", stageID)
	}
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("la etapa necesita un nombre")
	}
	stage.Name = strings.TrimSpace(name)
	stage.Description = strings.TrimSpace(description)
	return stage, nil
}

func (p *Project) DeleteStage(stageID string) error {
	for i := range p.Stages {
		if p.Stages[i].ID == stageID {
			p.Stages = append(p.Stages[:i], p.Stages[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("etapa no encontrada: %s", stageID)
}

func (p *Project) EditPhase(phaseID, name, description string) (*Phase, error) {
	_, phase := p.FindPhase(phaseID)
	if phase == nil {
		return nil, fmt.Errorf("fase no encontrada: %s", phaseID)
	}
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("la fase necesita un nombre")
	}
	phase.Name = strings.TrimSpace(name)
	phase.Description = strings.TrimSpace(description)
	return phase, nil
}

func (p *Project) DeletePhase(phaseID string) error {
	for si := range p.Stages {
		for pi := range p.Stages[si].Phases {
			if p.Stages[si].Phases[pi].ID == phaseID {
				p.Stages[si].Phases = append(p.Stages[si].Phases[:pi], p.Stages[si].Phases[pi+1:]...)
				return nil
			}
		}
	}
	return fmt.Errorf("fase no encontrada: %s", phaseID)
}

func (p *Project) MovePhase(phaseID, targetStageID string) error {
	target := p.Stage(targetStageID)
	if target == nil {
		return fmt.Errorf("etapa destino no encontrada: %s", targetStageID)
	}
	_, phase := p.FindPhase(phaseID)
	if phase == nil {
		return fmt.Errorf("fase no encontrada: %s", phaseID)
	}
	copyPhase := *phase
	_ = p.DeletePhase(phaseID)
	target.Phases = append(target.Phases, copyPhase)
	return nil
}

func (p *Project) EditTask(taskID, title, description string) (*Task, error) {
	_, _, task := p.FindTask(taskID)
	if task == nil {
		return nil, fmt.Errorf("tarea no encontrada: %s", taskID)
	}
	if strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("la tarea necesita un título")
	}
	task.Title = strings.TrimSpace(title)
	task.Description = strings.TrimSpace(description)
	return task, nil
}

func (p *Project) DeleteTask(taskID string) error {
	for si := range p.Stages {
		for pi := range p.Stages[si].Phases {
			for ti := range p.Stages[si].Phases[pi].Tasks {
				if p.Stages[si].Phases[pi].Tasks[ti].ID == taskID {
					p.Stages[si].Phases[pi].Tasks = append(
						p.Stages[si].Phases[pi].Tasks[:ti],
						p.Stages[si].Phases[pi].Tasks[ti+1:]...,
					)
					return nil
				}
			}
		}
	}
	return fmt.Errorf("tarea no encontrada: %s", taskID)
}

func (p *Project) MoveTask(taskID, targetPhaseID string) error {
	_, target := p.FindPhase(targetPhaseID)
	if target == nil {
		return fmt.Errorf("fase destino no encontrada: %s", targetPhaseID)
	}
	_, _, task := p.FindTask(taskID)
	if task == nil {
		return fmt.Errorf("tarea no encontrada: %s", taskID)
	}
	copyTask := *task
	_ = p.DeleteTask(taskID)
	target.Tasks = append(target.Tasks, copyTask)
	return nil
}

func (p *Project) SetStatus(taskID, status string) (*Task, error) {
	if !ValidStatus(status) {
		return nil, fmt.Errorf("estado inválido: %s", status)
	}
	_, _, task := p.FindTask(taskID)
	if task == nil {
		return nil, fmt.Errorf("tarea no encontrada: %s", taskID)
	}
	task.Status = status
	if status == "completada" {
		now := time.Now().UTC()
		task.DoneAt = &now
	} else {
		task.DoneAt = nil
	}
	return task, nil
}

func (p *Project) Stage(id string) *Stage {
	for i := range p.Stages {
		if p.Stages[i].ID == id {
			return &p.Stages[i]
		}
	}
	return nil
}

func (p *Project) FindPhase(id string) (*Stage, *Phase) {
	for si := range p.Stages {
		for pi := range p.Stages[si].Phases {
			if p.Stages[si].Phases[pi].ID == id {
				return &p.Stages[si], &p.Stages[si].Phases[pi]
			}
		}
	}
	return nil, nil
}

func (p *Project) FindTask(id string) (*Stage, *Phase, *Task) {
	for si := range p.Stages {
		for pi := range p.Stages[si].Phases {
			for ti := range p.Stages[si].Phases[pi].Tasks {
				if p.Stages[si].Phases[pi].Tasks[ti].ID == id {
					return &p.Stages[si], &p.Stages[si].Phases[pi], &p.Stages[si].Phases[pi].Tasks[ti]
				}
			}
		}
	}
	return nil, nil, nil
}

func (p *Project) Counts() (stages, phases, tasks, done int) {
	stages = len(p.Stages)
	for _, stage := range p.Stages {
		phases += len(stage.Phases)
		for _, phase := range stage.Phases {
			tasks += len(phase.Tasks)
			for _, task := range phase.Tasks {
				if task.Status == "completada" {
					done++
				}
			}
		}
	}
	return
}

func (p *Project) Validate() []string {
	problems := []string{}
	ids := map[string]bool{}
	checkID := func(id string) {
		if id == "" {
			problems = append(problems, "hay un item sin id")
		} else if ids[id] {
			problems = append(problems, "id duplicado: "+id)
		}
		ids[id] = true
	}
	for si := range p.Stages {
		stage := &p.Stages[si]
		checkID(stage.ID)
		if strings.TrimSpace(stage.Name) == "" {
			problems = append(problems, "etapa sin nombre: "+stage.ID)
		}
		for pi := range stage.Phases {
			phase := &stage.Phases[pi]
			checkID(phase.ID)
			if strings.TrimSpace(phase.Name) == "" {
				problems = append(problems, "fase sin nombre: "+phase.ID)
			}
			for ti := range phase.Tasks {
				task := &phase.Tasks[ti]
				checkID(task.ID)
				if strings.TrimSpace(task.Title) == "" {
					problems = append(problems, "tarea sin título: "+task.ID)
				}
				if !ValidStatus(task.Status) {
					problems = append(problems, "estado inválido en "+task.ID+": "+task.Status)
				}
			}
		}
	}
	if p.Version != Version {
		problems = append(problems, fmt.Sprintf("versión local %d, esperada %d", p.Version, Version))
	}
	return problems
}

func ValidStatus(status string) bool {
	return status == "pendiente" || status == "en_progreso" || status == "completada"
}

func newID(prefix string) string {
	for {
		buf := make([]byte, 5)
		_, _ = rand.Read(buf)
		id := prefix + "_" + hex.EncodeToString(buf)
		if id != "" {
			return id
		}
	}
}

func slugify(value string) string {
	slug := strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(value), "-"), "-")
	if slug == "" {
		return "proyecto-local"
	}
	return slug
}
