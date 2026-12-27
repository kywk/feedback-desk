package tracker

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
)

const marker = "[Airedale] "

var operationID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func unmark(body string) (string, string) {
	line, rest, ok := strings.Cut(body, "\n")
	op, marked := strings.CutPrefix(line, marker)
	if !ok || !marked || !operationID.MatchString(op) {
		return "", body
	}
	return op, rest
}

// Post requires the caller to serialize the operation and authorize the exact
// published text. After an unknown outcome reconcile via Read before retrying.
func Post(ctx context.Context, c Config, id, revision, operation, body string) (string, error) {
	if c.ActorID == "" || !operationID.MatchString(operation) || revision == "" || strings.TrimSpace(body) == "" || strings.ContainsAny(body, "\x00\r") || strings.Contains(body, marker) {
		return "", ErrDenied
	}
	if c.Kind == "gitlab" {
		// GitLab interprets slash commands in notes as issue mutations.
		for line := range strings.SplitSeq(body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "/") {
				return "", ErrDenied
			}
		}
	}
	s, e := connect(ctx, c, true)
	if e != nil {
		return "", e
	}
	i, e := s.read(id)
	if e != nil {
		return "", e
	}
	receipt := ""
	for _, m := range i.Messages {
		if m.Operation != operation {
			continue
		}
		if m.Body != body || receipt != "" {
			return "", ErrConflict
		}
		receipt = m.ID
	}
	if receipt != "" {
		return receipt, nil
	}
	if i.Closed || i.Revision != revision {
		return "", ErrConflict
	}
	text := marker + operation + "\n" + body
	var content any = text
	path := "/issue/" + id + "/comment"
	if s.Kind == "gitlab" {
		path = s.projectPath() + "/issues/" + i.Key + "/notes"
	} else {
		var p struct {
			Permissions map[string]struct{ HavePermission bool }
		}
		if e := s.get("/mypermissions?issueId="+id+"&permissions=BROWSE_PROJECTS,ADD_COMMENTS", &p); e != nil {
			return "", e
		}
		if !p.Permissions["BROWSE_PROJECTS"].HavePermission || !p.Permissions["ADD_COMMENTS"].HavePermission {
			return "", ErrDenied
		}
		if c.Deployment == "jira_cloud" {
			var paragraphs []any
			for line := range strings.SplitSeq(text, "\n") {
				children := []any{}
				if line != "" {
					children = append(children, map[string]string{"type": "text", "text": line})
				}
				paragraphs = append(paragraphs, map[string]any{"type": "paragraph", "content": children})
			}
			content = map[string]any{"type": "doc", "version": 1, "content": paragraphs}
		}
	}
	b, _, e := s.request(path, map[string]any{"body": content}, 1<<20)
	if e != nil {
		return "", e
	}
	var result struct{ ID json.Number }
	if json.Unmarshal(b, &result) != nil || !decimal.MatchString(result.ID.String()) {
		return "", ErrUnknown
	}
	return result.ID.String(), nil
}
