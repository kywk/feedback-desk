package api

import "strings"

func registerDuke(add routes) {
	add("POST /api/v2/auth/local", "loginLocalV2", login)
	add("POST /api/v2/auth/oidc/start", "startOidcV2", startOIDC)
	add("POST /api/v2/auth/oidc/callback", "finishOidcV2", finishOIDC)
	add("GET /api/v2/auth/session", "readSessionV2", session)
	add("DELETE /api/v2/auth/session", "logoutV2", session)
	add("POST /api/v2/auth/session/workspace", "switchWorkspaceV2", switchWorkspace)
	add("GET /api/v2/organizations", "listOrganizationsV2", organization)
	add("GET /api/v2/organizations/{organizationId}/workspaces", "listWorkspacesV2", project)
	add("GET /api/v2/workspaces/{workspaceId}", "readWorkspaceV2", project)
	add("GET /api/v2/organizations/{organizationId}/me/overview", "readOverviewV2", hub)
	add("GET /api/v2/workspaces/{workspaceId}/board", "readBoardV2", readBoard)
	add("GET /api/v2/workspaces/{workspaceId}/inbox", "listInboxV2", listInbox)
	add("GET /api/v2/workspaces/{workspaceId}/decisions", "listDecisionsV2", listDecisions)
	add("GET /api/v2/workspaces/{workspaceId}/decisions/{id}", "readDecisionV2", readDecision)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}", "readWorkItemV2", readWorkItem)
	add("GET /api/v2/workspaces/{workspaceId}/operations/{operationId}", "readOperationV2", readOperation)
	add("POST /api/v2/workspaces/{workspaceId}/operations/{operationId}/reconcile", "reconcileOperationV2", reconcileOperation)
	add("GET /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/deliveries", "readDeliveriesV2", deliveries)
	add("POST /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/decisions", "decideDeliveryV2", deliveries)
	add("GET /api/v2/workspaces/{workspaceId}/tickets/{ticketId}", "readTicketV2", detail)
	add("GET /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages", "listMessagesV2", conversation)
	add("POST /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages", "postMessageV2", conversation)
	add("PATCH /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}", "editMessageV2", conversation)
	add("DELETE /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}", "withdrawMessageV2", conversation)
	add("POST /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/supplements", "supplementTicketV2", workflow)
	add("POST /api/v2/workspaces/{workspaceId}/tickets/{ticketId}/acceptance", "acceptTicketV2", workflow)
}

// Share authorization, idempotency and receipt identities only for operations
// with unchanged business semantics. Never retry a request on another path.
func businessOperation(op string) string {
	switch op {
	case "loginLocalV2", "startOidcV2", "finishOidcV2", "readSessionV2",
		"logoutV2", "switchWorkspaceV2", "listOrganizationsV2", "listWorkspacesV2",
		"readWorkspaceV2", "readOverviewV2", "readBoardV2", "listInboxV2",
		"listDecisionsV2", "readDecisionV2", "readWorkItemV2", "readOperationV2",
		"reconcileOperationV2", "readDeliveriesV2", "decideDeliveryV2", "readTicketV2",
		"listMessagesV2", "postMessageV2", "editMessageV2", "withdrawMessageV2",
		"supplementTicketV2", "acceptTicketV2":
		return strings.TrimSuffix(op, "V2")
	}
	return op
}
