package api

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

type externalDenied struct{ pgx.Tx }

func (externalDenied) QueryRow(context.Context, string, ...any) pgx.Row {
	return loginRow(func(...any) error { return pgx.ErrNoRows })
}

func TestExternalAccountFences(t *testing.T) {
	q := request{ctx: t.Context(), tx: externalDenied{}, ws: id(), org: id(), member: id(), user: id(), kind: "session",
		input: object{"connectionId": id(), "externalUserId": "42", "proof": "untrusted"}}
	// A missing live read grant blocks even an idempotent retry.
	claimReject(t, 404, q.bindExternalAccount)
	for _, field := range []string{"userId", "instanceKey", "memberId", "verifiedAt"} {
		q.input[field] = id()
		claimReject(t, 400, q.bindExternalAccount)
		delete(q.input, field)
	}
	target := id()
	q.output = object{"resourceId": target}
	claimReject(t, 404, func() { q.externalAccountReceipt("unbindExternalAccount", target) })
	q.tx = nil
	claimReject(t, 404, func() { q.externalAccountReceipt("unbindExternalAccount", id()) })
	q.kind = "service"
	claimReject(t, 404, func() { q.externalAccountReceipt("unbindExternalAccount", target) })
}
