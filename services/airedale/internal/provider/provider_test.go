package provider

import (
	"testing"

	"airedale/internal/gateway"
)

func TestProviderCatalog(t *testing.T) {
	c := gateway.Connection{Kind: "corgi", ParentRef: "root", SubprojectRef: "child"}
	target := gateway.Target{Alias: "one", Name: "Assistant", Mode: "execution", State: "available", Roles: []string{"pm"}, Capabilities: []string{"text"}}
	cat := gateway.Catalog{ParentRef: "root", SubprojectRef: "child", Targets: []gateway.Target{target}}
	if !ValidCatalog(c, cat) || !Selectable(target, "pm", []string{"text"}) {
		t.Fatal("valid catalog rejected")
	}
	if Selectable(target, "rd", []string{"text"}) || Selectable(target, "pm", []string{"mr"}) {
		t.Fatal("privilege expansion")
	}
	cat.SubprojectRef = "other"
	if ValidCatalog(c, cat) {
		t.Fatal("subproject drift")
	}
	cat.SubprojectRef = "child"
	cat.Targets = append(cat.Targets, target)
	if ValidCatalog(c, cat) {
		t.Fatal("ambiguous alias")
	}
	for _, state := range []string{"stale", "unavailable", "denied"} {
		target.State = state
		if Selectable(target, "pm", []string{"text"}) {
			t.Fatal(state)
		}
	}
}
