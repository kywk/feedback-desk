package automation

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Read the current report projection, never an old message event body,
// attachment, internal note, reporter profile or URL field.
func pmInput(ctx context.Context, tx pgx.Tx, ticket string) (json.RawMessage, error) {
	var title, description, evidence string
	err := tx.QueryRow(ctx, `SELECT coalesce(edit.payload->>'summary',r.title),
 coalesce(edit.payload->>'description',r.description)||coalesce((
 SELECT string_agg(E'\n'||part, '' ORDER BY revision) FROM (
 SELECT m.revision,'補件 '||m.body AS part FROM messages m
 WHERE m.report_id=r.id AND m.visibility='public' AND m.deleted_at IS NULL AND m.author_kind<>'agent'
 AND EXISTS (SELECT FROM report_events e JOIN report_events c USING(report_id,revision) WHERE e.report_id=m.report_id AND c.kind='comment.created' AND c.message_id=m.id AND e.payload->>'action'='supplement')
 UNION ALL SELECT a.revision,'異議 '||coalesce(a.comment,'') FROM report_acceptances a
 WHERE a.report_id=r.id AND a.outcome='unresolved'
 ) additions),''), 'report:'||r.id||':'||r.revision
 FROM reports r LEFT JOIN LATERAL (SELECT payload FROM report_events WHERE report_id=r.id
 AND kind='ticket.updated' AND payload?'summary' ORDER BY sequence DESC LIMIT 1) edit ON true WHERE r.id=$1`, ticket).Scan(&title, &description, &evidence)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]string{"title": redactPM(title), "description": redactPM(description), "evidence": evidence})
}

var sensitivePM = regexp.MustCompile(`(?i)https?://\S+|\S+@\S+|(?:authorization|bearer|password|passwd|secret|token|api[_ -]?key|密碼|金鑰)\s*[:=：]?[^\n]*|[a-z0-9_+/=-]{24,}|\+?\d[\d -]{7,}\d|[a-z][12]\d{8}`)

func redactPM(s string) string {
	return sensitivePM.ReplaceAllString(strings.TrimSpace(s), "[已遮蔽]")
}
