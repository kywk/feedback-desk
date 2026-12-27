package source

import (
	"fmt"
	"strings"
	"testing"

	"airedale/internal/platform"
)

func TestDirectRoute(t *testing.T) {
	org, ws, binding := platform.NewID(), platform.NewID(), platform.NewID()
	row := fmt.Sprintf(`{"organizationId":%q,"workspaceId":%q,"bindingId":%q,"connectionId":"conn","instanceKey":"site","projectRef":"7","ingress":"direct","secretRef":"hook","secretVersion":"1"}`, org.String(), ws.String(), binding.String())
	t.Setenv("AIREDALE_SOURCE_VERIFIERS", "["+row+"]")
	route, s, err := LookupDirect(binding.String())
	if err != nil || s.OrganizationID != org || s.WorkspaceID != ws || s.UserID != binding {
		t.Fatal("incorrect scope", err)
	}
	b := Binding{ID: binding.String(), Kind: "jira", ConnectionID: "conn", ProjectRef: "7", Config: []byte(`{"mode":"hybrid","native":{"ingress":"direct","verifySecretRef":"hook"}}`)}
	b.Grant.InstanceKey = "site"
	if !route.Matches(b, "jira") || route.Matches(b, "gitlab") {
		t.Fatal("provider")
	}
	b.ConnectionID = "other"
	if route.Matches(b, "jira") {
		t.Fatal("wrong connection")
	}
	for _, bad := range []string{row + "," + row, strings.Replace(row, "direct", "receiver", 1), strings.Replace(row, "bindingId", "other", 1), strings.Replace(row, "{", `{"WORKSPACEID":"x",`, 1)} {
		t.Setenv("AIREDALE_SOURCE_VERIFIERS", "["+bad+"]")
		if _, _, err := LookupDirect(binding.String()); err == nil {
			t.Fatal("ambiguous or untrusted route")
		}
	}
}
