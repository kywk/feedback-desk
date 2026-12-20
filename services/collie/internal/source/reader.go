package source

import (
	"context"
	"errors"
)

var Hidden = errors.New("source unavailable to actor")

type Reference struct{ Kind, Connection, Endpoint, Project, Actor, ExternalID string }
type Snapshot struct {
	TicketID, Summary, Description, SourceState, Version, Control, ReporterRef, Status, IssueType, Priority, Component string
	Labels                                                                                                             []string
	Environment                                                                                                        *struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
}

// Read must enforce the verified actor's current access at the source.
type Reader interface {
	Read(context.Context, Reference) (Snapshot, error)
}
