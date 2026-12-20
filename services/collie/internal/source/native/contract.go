// Package native defines the Collie side of the R5 provider boundary.
package native

import (
	"context"
	"net/http"
	"time"

	"collie/internal/source"
)

// Hint is the allowlisted NativeHint payload. It carries no authorization.
type Hint struct {
	ExternalID string    `json:"externalId"`
	Kind       string    `json:"kind"`
	CommentID  string    `json:"commentId,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
	ChangeRef  string    `json:"changeRef"`
}

// Route is resolved from trusted configuration for one binding.
// Verification material stays in the provider's secret resolver.
type Route struct {
	Binding, Provider, Deployment, Endpoint, Project, VerifySecretRef string
}

// Adapter must authenticate the original bytes before returning an event ID.
// Resolve rechecks the source and returns a normalized ticket event and
// trigger authorization. A false decision still allows synchronization.
type Adapter interface {
	source.Stream
	source.Writer
	Verify(ctx context.Context, route Route, headers http.Header, raw []byte) (eventID string, hint Hint, err error)
	Resolve(ctx context.Context, binding source.Binding, eventID string, hint Hint) (event []byte, authorized bool, err error)
}
