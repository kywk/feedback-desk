// Package routing classifies an already authorized provider. It grants no access.
package routing

type Executor string

const (
	Managed     Executor = "managed"
	Claim       Executor = "claim"
	ExternalA2A Executor = "external_a2a"
	Corgi       Executor = "corgi_sdk"
)

type Route struct {
	Executor       Executor
	ConnectionKind string
}

// Resolve rejects missing and unknown combinations. Only Claim uses paired instances.
func Resolve(source, protocol string) (Route, bool) {
	switch source {
	case "managed":
		if protocol == "chat_completions" || protocol == "responses" {
			return Route{Managed, "llm"}, true
		}
	case "external":
		switch protocol {
		case "mcp", "bridge":
			return Route{Claim, protocol}, true
		case "a2a_1.0":
			return Route{ExternalA2A, "a2a"}, true
		}
	case "corgi":
		if protocol == "a2a_1.0" {
			return Route{Corgi, "corgi"}, true
		}
	}
	return Route{}, false
}
