package source

import (
	"context"
	"errors"
	"regexp"
)

var Hidden = errors.New("source unavailable to actor")

type Reference struct{ Kind, Connection, Endpoint, Project, Actor, ExternalID string }

// Version is the business revision. ETag is the quoted HTTP validator.
type Snapshot struct {
	ETag                                                                                                               string `json:"-"`
	TicketID, Summary, Description, SourceState, Version, Control, ReporterRef, Status, IssueType, Priority, Component string
	Labels                                                                                                             []string
	Environment                                                                                                        *struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
}

var strongETag = regexp.MustCompile(`^"[!#-~]+"$`)

func StrongETag(tag string) bool { return strongETag.MatchString(tag) }

// Read must enforce the verified actor's current access at the source.
type Reader interface {
	Read(context.Context, Reference) (Snapshot, error)
}
