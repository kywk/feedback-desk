package workspace

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A trusted verifier signs the JSON string array below after confirming the
// stable source ID. Both public key and signature use unpadded base64url.
// Proof format is Unix seconds "." signature. Never use a caller-supplied key.
func (s *request) verifyExternal() error {
	f := s.fields
	var instance string
	if e := s.row(`select c.instance_key from connections c join connection_grants g on g.connection_id=c.id
where c.id=$1 and c.enabled and g.revoked_at is null and 'read'=any(g.actions) for share of c,g`, f["connectionId"]).Scan(&instance); e != nil {
		return e
	}
	stamp, sig, _ := strings.Cut(f["proof"], ".")
	issued, e := strconv.ParseInt(stamp, 10, 64)
	now := time.Now().Unix()
	if e != nil || strconv.FormatInt(issued, 10) != stamp || issued > now || issued <= now-300 {
		return problem("unverified_identity")
	}
	key, e := base64.RawURLEncoding.DecodeString(os.Getenv("COLLIE_EXTERNAL_VERIFIER_KEY"))
	if e != nil || len(key) != ed25519.PublicKeySize {
		return problem("unverified_identity")
	}
	payload, _ := json.Marshal([]string{"collie.external.v1", s.org, s.ws, s.actor.UserID, f["connectionId"], instance, f["externalUserId"], stamp})
	signature, e := base64.RawURLEncoding.DecodeString(sig)
	if e != nil || !ed25519.Verify(key, payload, signature) {
		return problem("unverified_identity")
	}
	f["instance"] = instance
	return nil
}

func (s *request) bind() error {
	f := s.fields
	stamp, _, _ := strings.Cut(f["proof"], ".")
	issued, _ := strconv.ParseInt(stamp, 10, 64)
	e := s.row(`insert into external_accounts(id,organization_id,workspace_id,instance_key,external_user_id,member_id,verified_at)
values($1,$2,$3,$4,$5,$6,clock_timestamp())
on conflict(organization_id,workspace_id,instance_key,external_user_id) do update
set member_id=excluded.member_id,verified_at=excluded.verified_at
where external_accounts.member_id is null and external_accounts.verified_at is null and external_accounts.updated_at < $7
returning id::text`, s.id, s.org, s.ws, f["instance"], f["externalUserId"], s.member, time.Unix(issued, 0)).Scan(&s.id)
	if errors.Is(e, pgx.ErrNoRows) {
		return problem("already_bound")
	}
	return e
}
