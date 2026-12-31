package verification

import (
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

// A trusted node exports one immutable receipt per inspection. No test is
// dispatched or retried by the API. QA supplies the verdict for Whippet.
type attestation struct {
	Manual
	Mode           string `json:"mode"`
	ActorID        string `json:"actorId"`
	ArtifactDigest string `json:"artifactDigest"`
	RunID          string `json:"runId,omitempty"`
	TestVersion    string `json:"testVersion,omitempty"`
	QAID           string `json:"qaId,omitempty"`
}

func (m Manual) valid() bool {
	_, err := time.Parse(time.RFC3339Nano, m.ExecutedAt)
	if err != nil || !strings.HasSuffix(m.ExecutedAt, "Z") || !digest.MatchString(m.DeploymentDigest) || !uuid.MatchString(m.ProofID) ||
		!slices.Contains([]string{"passed", "failed", "inconclusive"}, m.Result) || len(m.Coverage) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, c := range m.Coverage {
		if strings.TrimSpace(c) == "" || seen[c] || strings.ContainsRune(c, 0) {
			return false
		}
		seen[c] = true
	}
	return true
}

func (m Manual) matches(other Manual) bool {
	return m.DeploymentDigest == other.DeploymentDigest && m.ProofID == other.ProofID && m.Result == other.Result &&
		m.ExecutedAt == other.ExecutedAt && slices.Equal(m.Coverage, other.Coverage)
}

func owned(info os.FileInfo, mode os.FileMode) bool {
	if info == nil || info.Mode() != mode {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && (info.IsDir() || st.Nlink == 1)
}

func readProof(version, mode, actor, grant string, since time.Time) (*attestation, error) {
	if !digest.MatchString(version) {
		return nil, ErrInvalid
	}
	if mode == "manual" && grant != "" || mode == "whippet" && grant == "" {
		return nil, ErrDenied
	}
	dir := os.Getenv("AIREDALE_VERIFICATION_ROOT")
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(dir) || canonical != dir {
		return nil, ErrBlocked
	}
	info, err := os.Lstat(dir)
	if err != nil || !owned(info, os.ModeDir|0700) {
		return nil, ErrBlocked
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrBlocked
	}
	defer root.Close()
	name := strings.TrimPrefix(version, "sha256:") + ".json"
	before, err := root.Lstat(name)
	if err != nil || !owned(before, 0400) || before.Size() > 65536 {
		return nil, ErrBlocked
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, ErrBlocked
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !owned(info, 0400) || !os.SameFile(before, info) {
		return nil, ErrBlocked
	}
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || int64(len(b)) != before.Size() {
		return nil, ErrBlocked
	}
	var p attestation
	if json.Unmarshal(b, &p, json.RejectUnknownMembers(true)) != nil || !p.valid() || p.DeploymentDigest != version || p.ActorID != actor ||
		p.Mode != mode || !digest.MatchString(p.ArtifactDigest) {
		return nil, ErrBlocked
	}
	executed, _ := time.Parse(time.RFC3339Nano, p.ExecutedAt)
	if executed.Before(since) || executed.After(time.Now()) {
		return nil, ErrStale
	}
	switch mode {
	case "manual":
		if p.RunID != "" || p.TestVersion != "" || p.QAID != "" {
			return nil, ErrBlocked
		}
	case "whippet":
		if !uuid.MatchString(p.RunID) || !uuid.MatchString(p.TestVersion) || !uuid.MatchString(p.QAID) {
			return nil, ErrBlocked
		}
	default:
		return nil, ErrInvalid
	}
	return &p, nil
}

// Once configured, a revoked or ambiguous binding cannot silently fall
// back to manual testing. Include connection and grant revisions in the round.
func whippetGrant(ctx context.Context, tx pgx.Tx, s Scope) (string, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.row_version,g.id::text,g.row_version,
 c.enabled AND c.instance_key=g.instance_key AND g.revoked_at IS NULL
 AND (c.private_workspace_id IS NULL OR c.private_workspace_id=g.workspace_id)
 AND g.actions @> ARRAY['read','invoke'] AND g.resource_ref=$3
 FROM connection_grants g JOIN connections c ON c.organization_id=g.organization_id AND c.id=g.connection_id
 WHERE g.organization_id=$1 AND g.workspace_id=$2 AND c.kind='whippet' FOR SHARE OF c,g`,
		s.OrganizationID, s.WorkspaceID, s.EnvironmentID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var binding string
	configured := false
	for rows.Next() {
		var connection, grant string
		var cv, gv int64
		var active bool
		if err := rows.Scan(&connection, &cv, &grant, &gv, &active); err != nil {
			return "", err
		}
		configured = true
		if active {
			if binding != "" {
				return "", ErrDenied
			}
			binding = hash([]any{connection, cv, grant, gv})
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if configured && binding == "" {
		return "", ErrDenied
	}
	return binding, nil
}

// DeliveryProof reuses the local proof store for a delivery inspection whose
// targets come from the S8 ledger instead of the legacy repair tables.
func DeliveryProof(ctx context.Context, tx pgx.Tx, s Scope, r Request, version string, since time.Time) (string, string, string, error) {
	grant, err := whippetGrant(ctx, tx, s)
	if err != nil {
		return "", "", "", err
	}
	if r.Mode == "inspect" {
		return "deployed", "", grant, nil
	}
	proof, err := readProof(version, r.Mode, s.ActorID, grant, since)
	if err != nil {
		return "", "", "", err
	}
	if r.Mode == "manual" && (r.Manual == nil || !r.Manual.matches(proof.Manual)) {
		return "", "", "", ErrBlocked
	}
	return proof.Result, proof.ProofID, hash([]any{grant, proof}), nil
}
