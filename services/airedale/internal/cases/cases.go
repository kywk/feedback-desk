// Package cases projects manually confirmed links. A link never grants access.
package cases

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Case struct {
	ID      string
	Tickets []string
}

// Visible filters before pagination. Query in batches so inaccessible cases
// don't create empty pages or leak their IDs through the continuation cursor.
// A resolution only follows direct links, never the peers' other cases.
func Visible(ctx context.Context, tx pgx.Tx, ticket, after string, limit int, allowed func(string) bool) ([]Case, error) {
	const batch = 64
	var result []Case
	seen := map[string]bool{}
	for {
		rows, err := tx.Query(ctx, `SELECT case_id::text,array_agg(ticket_id::text ORDER BY ticket_id)
 FROM case_links l WHERE active AND ($1='' OR case_id>nullif($1,'')::uuid)
 AND ($2='' OR EXISTS (SELECT FROM case_links a WHERE a.case_id=l.case_id
 AND a.active AND a.ticket_id=nullif($2,'')::uuid))
 GROUP BY l.case_id ORDER BY l.case_id LIMIT $3`, after, ticket, batch)
		if err != nil {
			return nil, err
		}
		group, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Case])
		if err != nil {
			return nil, err
		}
		for _, c := range group {
			after = c.ID
			c.Tickets = filter(c.Tickets, seen, allowed)
			if len(c.Tickets) == 0 {
				continue
			}
			result = append(result, c)
			if len(result) == limit {
				return result, nil
			}
		}
		if len(group) < batch {
			return result, nil
		}
	}
}

func filter(ids []string, seen map[string]bool, allowed func(string) bool) []string {
	visible := ids[:0]
	for _, id := range ids {
		ok, known := seen[id]
		if !known {
			ok = allowed(id)
			seen[id] = ok
		}
		if ok {
			visible = append(visible, id)
		}
	}
	return visible
}
