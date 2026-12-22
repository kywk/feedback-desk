package agentadmin

import (
	"testing"

	"collie-contracts/routing"
)

func TestDecisionExecutionGrants(t *testing.T) {
	for _, executor := range []routing.Executor{routing.Corgi, routing.ExternalA2A, routing.Managed, routing.Claim} {
		p := provider{DiscoveryRequest: DiscoveryRequest{Executor: executor}, Discover: true, Invoke: true}
		for _, action := range []string{"activate", "selection"} {
			for _, grants := range []struct{ read, cancel bool }{{}, {true, false}, {false, true}, {true, true}} {
				p.Read, p.Cancel = grants.read, grants.cancel
				want := executor == routing.Managed || executor == routing.Claim || grants.read && grants.cancel
				if p.allowsDecision(action, "execution") != want {
					t.Fatalf("%s %s read=%t cancel=%t want %t", executor, action, p.Read, p.Cancel, want)
				}
				if !p.allowsDecision(action, "consultation") || !p.allowsDecision("catalog", "execution") {
					t.Fatal("execution permissions applied to consultation or discovery")
				}
			}
		}
	}
}
