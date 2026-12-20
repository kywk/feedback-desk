package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dbcheck"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/identity"
	"collie/internal/integration/airedale"
	"collie/internal/native"
	"collie/internal/platform"
	"collie/internal/resolution"
	"collie/internal/source"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	coverage   = "verification.coverage"
	manual     = "verification.manual"
	invitation = "case.invitation"
)

type request struct {
	v.Subject
	OrganizationID, WorkspaceID, OperationKey, Kind string
	Coverage                                        []string
	DeploymentDigest, ExecutedAt, Result            string
	EvidenceDigest, Summary, Version                string
	Steps                                           []string
}

func decode(r io.Reader) (q request, err error) {
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) {
		return q, v.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return q, v.ErrInvalid
	}
	fields := map[string]bool{}
	for d.More() {
		k, e := d.Token()
		name, ok := k.(string)
		var raw json.RawMessage
		if e != nil || !ok || fields[name] || d.Decode(&raw) != nil || string(raw) == "null" {
			return q, v.ErrInvalid
		}
		fields[name] = true
	}
	if json.Unmarshal(b, &q) != nil {
		return q, v.ErrInvalid
	}
	keys := "OrganizationID WorkspaceID OperationKey Kind TicketID VersionID RunID SourceRevision PlanID PlanDigest EnvironmentID"
	switch q.Kind {
	case coverage:
		keys += " Coverage"
	case manual:
		keys += " Coverage DeploymentDigest ExecutedAt Result"
	case invitation:
		keys += " EvidenceDigest Summary Version Steps"
	default:
		return q, v.ErrInvalid
	}
	for _, name := range strings.Fields(keys) {
		if !fields[name] {
			return q, v.ErrInvalid
		}
		delete(fields, name)
	}
	if len(fields) != 0 || strings.TrimSpace(q.SourceRevision) == "" || strings.TrimSpace(q.PlanDigest) == "" {
		return q, v.ErrInvalid
	}
	for _, id := range []string{q.OrganizationID, q.WorkspaceID, q.OperationKey, q.TicketID, q.VersionID, q.RunID, q.PlanID, q.EnvironmentID} {
		u, e := uuid.Parse(id)
		if e != nil || u.Version() != 7 || u.Variant() != uuid.RFC4122 || u.String() != id {
			return q, v.ErrInvalid
		}
	}
	return q, nil
}

func pin(args ...any) string {
	b, err := json.Marshal(args)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

func issue(ctx context.Context, pool *pgxpool.Pool, c resolution.Config, q request, token string) (string, error) {
	r := (&http.Request{Header: http.Header{}}).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+token)
	p, err := identity.Authenticate(r, pool)
	var s platform.Scope
	if err != nil || p.Kind != "session" || s.OrganizationID.Scan(q.OrganizationID) != nil || s.WorkspaceID.Scan(q.WorkspaceID) != nil || s.UserID.Scan(p.UserID) != nil {
		return "", v.ErrDenied
	}
	var id string
	observed := map[string]origin{}
	for _, final := range []bool{false, true} {
		err = platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
			var ok bool
			if err := tx.QueryRow(ctx, `select true from workspaces where id=$1 and organization_id=$2 and state='active' for update`, s.WorkspaceID, s.OrganizationID).Scan(&ok); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `select true from credentials c join organization_members o on o.user_id=c.user_id
 join workspace_members m on m.member_id=o.id join member_roles r on r.member_id=m.id
 where c.id=$1 and c.user_id=$2 and c.kind='session' and c.revoked_at is null and c.expires_at>clock_timestamp()
 and m.workspace_id=$3 and m.state='active' and o.state='active' and r.role='reviewer' for share of c,o,m`, p.CredentialID, s.UserID, s.WorkspaceID).Scan(&ok); err != nil {
				return err
			}
			a, err := q.check(ctx, tx, s, checks{c, q.Kind == coverage}, observed, final)
			if err != nil {
				return err
			}
			if !final {
				return nil
			}
			id, err = record(ctx, tx, q, p.UserID, a)
			return err
		})
		if err != nil {
			return "", err
		}
		if !final {
			if err = refresh(ctx, c, s, observed); err != nil {
				return "", err
			}
		}
	}
	return id, nil
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url := os.Getenv("COLLIE_DATABASE_URL")
	token := os.Getenv("COLLIE_ATTEST_SESSION")
	if len(os.Args) != 1 || url == "" || token == "" {
		return v.ErrInvalid
	}
	q, err := decode(os.Stdin)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = dbcheck.Verify(ctx, pool, "collie", "db/manifest.json"); err != nil {
		return err
	}
	var reader source.Reader = airedale.Reader{Origin: os.Getenv("COLLIE_AIREDALE_ORIGIN"), TokenDir: os.Getenv("COLLIE_AIREDALE_TOKEN_DIR")}
	if path := os.Getenv("COLLIE_NATIVE_CONFIG"); path != "" {
		reader, err = native.New(source.Scope{Pool: pool, Org: os.Getenv("COLLIE_ORG_ID"), Workspace: os.Getenv("COLLIE_WORKSPACE_ID"), User: os.Getenv("COLLIE_WORKER_USER")}, path, reader)
		if err != nil {
			return err
		}
	}
	id, err := issue(ctx, pool, resolution.ConfigFromEnv(reader), q, token)
	if err == nil {
		fmt.Println(id)
	}
	return err
}
func main() {
	if run() != nil {
		fmt.Fprintln(os.Stderr, "collie-attest: issuance refused or unavailable")
		os.Exit(1)
	}
}
