package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
	"github.com/google/uuid"
)

var ErrInvalidIdentify = errors.New("traccia: invalid identify call")

type IdentifyVisitorInput struct {
	ProjectID  string
	VisitorID  string
	Name       string
	Properties map[string]any
	Origin     string
}

type IdentifyVisitor struct {
	Visitors ports.VisitorRepository
	Gate     *ProjectGate
}

func NewIdentifyVisitor(visitors ports.VisitorRepository, gate *ProjectGate) *IdentifyVisitor {
	return &IdentifyVisitor{Visitors: visitors, Gate: gate}
}

func (uc *IdentifyVisitor) Execute(ctx context.Context, in IdentifyVisitorInput) error {
	if uuid.Validate(in.VisitorID) != nil {
		return ErrInvalidIdentify
	}
	if _, err := uc.Gate.Admit(ctx, in.ProjectID, in.Origin); err != nil {
		return err
	}
	return uc.Visitors.Upsert(ctx, domain.Visitor{
		ProjectID:  in.ProjectID,
		VisitorID:  in.VisitorID,
		Name:       clip(in.Name, maxNameLen),
		Properties: in.Properties,
		UpdatedAt:  time.Now().UTC(),
	})
}
