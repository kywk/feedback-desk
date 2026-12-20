package workbench

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type Object = map[string]any

// The last visible ID binds the continuation to actor, path and filters.
// Never trust a cursor as evidence of visibility.
func Page(q url.Values, actor, path string, items []Object, key string) (Object, bool) {
	limit := 25
	if q.Has("limit") {
		n, e := strconv.Atoi(q.Get("limit"))
		if e != nil || n < 1 || n > 100 {
			return nil, false
		}
		limit = n
	}
	cursor := q.Get("cursor")
	q.Del("cursor")
	q.Del("limit")
	prefix := strings.Join([]string{actor, path, q.Encode()}, "\x00")
	token := func(item Object) string {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(prefix+"\x00"+fmt.Sprint(item[key]))))
	}
	if cursor != "" {
		found := false
		for i, item := range items {
			if token(item) == cursor {
				items = items[i+1:]
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	var next any
	if len(items) > limit {
		items = items[:limit]
		next = token(items[limit-1])
	}
	if items == nil {
		items = []Object{}
	}
	return Object{"items": items, "nextCursor": next}, true
}
