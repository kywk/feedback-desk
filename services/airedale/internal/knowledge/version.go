// Package knowledge models human decisions on immutable knowledge versions.
package knowledge

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Version struct {
	ID          string
	Revision    int64
	Title, Body string
	Sources     []string
	State       string
}

// Only an explicit confirmation publishes a candidate. Editing a published
// version suspends retrieval until the replacement is reviewed.
func (v Version) Review(action, body string) (Version, bool) {
	if v.State == "rejected" || v.State != "candidate" && action != "edit" {
		return v, false
	}
	switch action {
	case "edit":
		if strings.TrimSpace(body) == "" {
			return v, false
		}
		v.Body, v.State = body, "candidate"
	case "confirm":
		v.State = "confirmed"
	case "reject":
		v.State = "rejected"
	default:
		return v, false
	}
	v.Revision++
	return v, true
}

func (v Version) Visible(read func(string) bool) bool {
	for _, ref := range v.Sources {
		if !read(ref) {
			return false
		}
	}
	return len(v.Sources) > 0
}

const columns = "knowledge_id::text,revision,title,body,source_refs,state"

func Latest(ctx context.Context, tx pgx.Tx, ws, id string) (v Version, err error) {
	err = tx.QueryRow(ctx, `SELECT `+columns+` FROM knowledge_versions WHERE workspace_id=$1 AND knowledge_id=$2 ORDER BY revision DESC LIMIT 1`, ws, id).Scan(&v.ID, &v.Revision, &v.Title, &v.Body, &v.Sources, &v.State)
	return
}

func (v Version) Append(ctx context.Context, tx pgx.Tx, org, ws, actor, reason string) error {
	_, err := tx.Exec(ctx, `INSERT INTO knowledge_versions(organization_id,workspace_id,knowledge_id,revision,title,body,source_refs,state,actor_id,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''))`, org, ws, v.ID, v.Revision, v.Title, v.Body, v.Sources, v.State, actor, reason)
	return err
}

// Select the latest revision before matching. Close each batch before
// authorizing its sources on the same transaction. Hidden rows never count
// towards the page size or become client cursors.
func Search(ctx context.Context, tx pgx.Tx, ws, after, keyword string, limit int, read func(string) bool, allowed func(string) bool) ([]Version, error) {
	var result []Version
	for len(result) < limit {
		rows, err := tx.Query(ctx, `SELECT `+columns+` FROM (
 SELECT DISTINCT ON (knowledge_id) * FROM knowledge_versions
 WHERE workspace_id=$1 AND knowledge_id>coalesce(nullif($2,'')::uuid,'00000000-0000-0000-0000-000000000000')
 ORDER BY knowledge_id,revision DESC
 ) latest WHERE state='confirmed' AND (strpos(lower(title),lower($3))>0 OR strpos(lower(body),lower($3))>0)
 ORDER BY knowledge_id LIMIT 32`, ws, after, keyword)
		if err != nil {
			return nil, err
		}
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Version])
		if err != nil {
			return nil, err
		}
		for _, v := range batch {
			after = v.ID
			if v.Visible(read) && allowed(v.ID) {
				result = append(result, v)
				if len(result) == limit {
					break
				}
			}
		}
		if len(batch) < 32 {
			break
		}
	}
	return result, nil
}
