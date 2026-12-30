package usecase

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
	"github.com/google/uuid"
)

var (
	ErrUnknownProject   = errors.New("traccia: unknown project")
	ErrOriginNotAllowed = errors.New("traccia: origin does not belong to this project")
)

const (
	gateTTL = 30 * time.Second
	// gateMaxEntries bounds the cache against a flood of made-up IDs.
	gateMaxEntries = 10_000
)

// ProjectGate decides whether an ingest request may write to a project. It
// caches lookups briefly because it sits in front of every tracked event; a
// change to a project's domain takes up to gateTTL to apply.
type ProjectGate struct {
	Projects ports.ProjectRepository

	mu    sync.Mutex
	cache map[string]gateEntry
}

type gateEntry struct {
	project domain.Project
	known   bool
	expires time.Time
}

func NewProjectGate(projects ports.ProjectRepository) *ProjectGate {
	return &ProjectGate{Projects: projects, cache: map[string]gateEntry{}}
}

func (g *ProjectGate) Admit(ctx context.Context, projectID, origin string) (domain.Project, error) {
	if uuid.Validate(projectID) != nil {
		return domain.Project{}, ErrUnknownProject
	}
	entry, err := g.lookup(ctx, projectID)
	if err != nil {
		return domain.Project{}, err
	}
	if !entry.known {
		return domain.Project{}, ErrUnknownProject
	}
	if !entry.project.AcceptsOrigin(origin) {
		return domain.Project{}, ErrOriginNotAllowed
	}
	return entry.project, nil
}

func (g *ProjectGate) lookup(ctx context.Context, id string) (gateEntry, error) {
	now := time.Now()
	g.mu.Lock()
	entry, ok := g.cache[id]
	g.mu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry, nil
	}

	project, err := g.Projects.FindByID(ctx, id)
	if err != nil && !errors.Is(err, domain.ErrProjectNotFound) {
		return gateEntry{}, err
	}
	entry = gateEntry{project: project, known: err == nil, expires: now.Add(gateTTL)}

	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.cache) >= gateMaxEntries {
		clear(g.cache)
	}
	g.cache[id] = entry
	return entry, nil
}
