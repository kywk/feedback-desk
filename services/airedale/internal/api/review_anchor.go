package api

import (
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func reviewPath(p string) bool {
	return fs.ValidPath(p) && p != "." && strings.TrimSpace(p) == p && !strings.ContainsAny(p, "\\:\r\n\x00")
}

func (v *reviewVersion) file(path string) object {
	require(reviewPath(path), 400)
	for _, raw := range asList(v.space["files"]) {
		f := raw.(object)
		if f["path"] == path {
			return f
		}
	}
	require(false, 400)
	return nil
}

func (v *reviewVersion) testCase(ref object) {
	sdlcID(ref, "runId")
	reviewText(ref, "caseId")
	for _, raw := range asList(v.space["testCases"]) {
		c := raw.(object)
		if c["runId"] == ref["runId"] && c["caseId"] == ref["caseId"] {
			return
		}
	}
	require(false, 400)
}

func reviewLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// Scalar offsets are measured after LF normalization. Reject boundaries
// inside combining sequences, emoji modifiers, flags and joined glyphs.
func reviewBoundary(r []rune, i int64) bool {
	if i == 0 || i == int64(len(r)) {
		return true
	}
	a, b := r[i-1], r[i]
	if unicode.IsMark(b) || b == 0x200d || a == 0x200d || b == 0x200c || b >= 0x1f3fb && b <= 0x1f3ff || b >= 0xe0020 && b <= 0xe007f {
		return false
	}
	if b >= 0x1f1e6 && b <= 0x1f1ff {
		n := 0
		for j := i - 1; j >= 0 && r[j] >= 0x1f1e6 && r[j] <= 0x1f1ff; j-- {
			n++
		}
		return n%2 == 0
	}
	if a >= 0x1100 && a <= 0x11ff && b >= 0x1100 && b <= 0x11ff || a >= 0xac00 && a <= 0xd7a3 && b >= 0x11a8 && b <= 0x11ff {
		return false
	}
	return true
}
func reviewCoordinate(m object, k string) float64 {
	switch n := m[k].(type) {
	case int64:
		return float64(n)
	case float64:
		return n
	}
	require(false, 400)
	return 0
}
func (v *reviewVersion) checkAnchor(a object) {
	kind := sdlcString(a, "kind")
	require(slices.Contains(asList(v.space["kinds"]), any(kind)), 400)
	switch kind {
	case "global":
		workflowFields(a, "kind", "")
	case "text":
		workflowFields(a, "kind start end excerptDigest", "")
		workflowNonnegative(a["start"])
		sdlcPositive(a, "end")
		i, j := amount(a, "start"), amount(a, "end")
		text := []rune(reviewLF(string(v.content())))
		require(i < j && j <= int64(len(text)) && reviewBoundary(text, i) && reviewBoundary(text, j) && digest(string(text[i:j])) == a["excerptDigest"], 400)
	case "test":
		workflowFields(a, "kind runId caseId", "")
		v.testCase(a)
	case "file":
		workflowFields(a, "kind path", "")
		v.file(sdlcString(a, "path"))
	case "diff":
		workflowFields(a, "kind repo base head path side startLine endLine", "")
		snap := workflowObject(v.space["snapshot"])
		for _, k := range []string{"repo", "base", "head"} {
			require(sdlcString(a, k) == snap[k], 400)
		}
		p := sdlcString(a, "path")
		v.file(p)
		side := workflowEnum(a, "side", "base head")
		sdlcPositive(a, "startLine")
		sdlcPositive(a, "endLine")
		lo, hi := amount(a, "startLine"), amount(a, "endLine")
		require(lo <= hi && reviewDiffRange(string(v.content()), p, side, lo, hi), 400)
	case "image":
		workflowFields(a, "kind width height x y w h", "")
		sdlcPositive(a, "width")
		sdlcPositive(a, "height")
		images := asList(v.space["images"])
		require(len(images) == 1, 400)
		img := images[0].(object)
		require(amount(img, "width") == amount(a, "width") && amount(img, "height") == amount(a, "height"), 400)
		x, y, w, h := reviewCoordinate(a, "x"), reviewCoordinate(a, "y"), reviewCoordinate(a, "w"), reviewCoordinate(a, "h")
		require(x >= 0 && y >= 0 && w > 0 && h > 0 && x+w <= 1 && y+h <= 1, 400)
	default:
		require(false, 400)
	}
}

var reviewHunk = regexp.MustCompile(`^@@ -([0-9]+)(,[0-9]+)? \+([0-9]+)(,[0-9]+)? @@`)

// Count actual lines, including context, on the selected side. Hunk
// headers alone cannot establish that the requested lines exist.
func reviewDiffRange(patch, path, side string, lo, hi int64) bool {
	var oldPath, newPath string
	var base, head, oldLeft, newLeft int64
	for line := range strings.SplitSeq(patch, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if oldLeft == 0 && newLeft == 0 {
			if strings.HasPrefix(line, "diff --git ") {
				oldPath, newPath = "", ""
				continue
			}
			if strings.HasPrefix(line, "--- ") {
				name, _, _ := strings.Cut(line[4:], "\t")
				oldPath = strings.TrimPrefix(name, "a/")
				newPath = ""
				continue
			}
			if strings.HasPrefix(line, "+++ ") {
				name, _, _ := strings.Cut(line[4:], "\t")
				newPath = strings.TrimPrefix(name, "b/")
				continue
			}
			m := reviewHunk.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			for i, dst := range []*int64{&base, &oldLeft, &head, &newLeft} {
				raw := strings.TrimPrefix(m[i+1], ",")
				if raw == "" {
					*dst = 1
					continue
				}
				n, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					return false
				}
				*dst = n
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "\\") {
			continue
		}
		matches := newPath == path || newPath == "/dev/null" && oldPath == path
		n := int64(-1)
		if line[0] == ' ' || line[0] == '-' {
			if oldLeft <= 0 {
				return false
			}
			if side == "base" {
				n = base
			}
			oldLeft--
			base++
		}
		if line[0] == ' ' || line[0] == '+' {
			if newLeft <= 0 {
				return false
			}
			if side == "head" {
				n = head
			}
			newLeft--
			head++
		}
		if matches && n == lo {
			if lo == hi {
				return true
			}
			lo++
		}
	}
	return false
}

func (v *reviewVersion) imageRegion(m object) object {
	workflowFields(m, "v src sourceLine naturalWidth naturalHeight box", "")
	sdlcPositive(m, "sourceLine")
	sdlcPositive(m, "v")
	require(amount(m, "v") == 1, 400)
	src := sdlcString(m, "src")
	require(reviewPath(src), 400)
	sdlcPositive(m, "naturalWidth")
	sdlcPositive(m, "naturalHeight")
	w, h := amount(m, "naturalWidth"), amount(m, "naturalHeight")
	found := false
	for _, raw := range asList(v.space["images"]) {
		img := raw.(object)
		if img["src"] == src && amount(img, "width") == w && amount(img, "height") == h {
			found = true
		}
	}
	require(found, 400)
	box := workflowObject(m["box"])
	workflowFields(box, "x y w h", "")
	workflowNonnegative(box["x"])
	workflowNonnegative(box["y"])
	sdlcPositive(box, "w")
	sdlcPositive(box, "h")
	a := object{"kind": "image", "width": w, "height": h}
	for _, axis := range []struct {
		pos, size string
		bound     int64
	}{{"x", "w", w}, {"y", "h", h}} {
		p, d := amount(box, axis.pos), amount(box, axis.size)
		require(p <= axis.bound-d, 400)
		a[axis.pos] = float64(p) / float64(axis.bound)
		a[axis.size] = float64(d) / float64(axis.bound)
	}
	return a
}

// Store within the producer's transaction, after appending the result.
// The raw bytes (including a raw patch) are never embedded in metadata.
func storeReviewArtifact(q *request, workItemID string, metadata, anchorSpace object, content []byte) {
	require(len(content) <= maxUpload, 413)
	if content == nil {
		content = []byte{}
	}
	for _, k := range []string{"kinds", "files", "images", "testCases"} {
		switch rows := anchorSpace[k].(type) {
		case []string:
			a := make([]any, len(rows))
			for i, x := range rows {
				a[i] = x
			}
			anchorSpace[k] = a
		case []object:
			a := make([]any, len(rows))
			for i, x := range rows {
				a[i] = x
			}
			anchorSpace[k] = a
		case []any, nil:
		default:
			require(false, 400)
		}
	}
	workflowFields(metadata, "artifactId revision visitId kind resultVersion mediaType previewState source", "filename gitRef digest size allowedActions")
	aid, visit := sdlcID(metadata, "artifactId"), sdlcID(metadata, "visitId")
	rev := amount(metadata, "revision")
	require(rev > 0, 400)
	result := workflowObject(metadata["resultVersion"])
	workflowFields(result, "resultId revision", "")
	sdlcID(result, "resultId")
	require(amount(result, "revision") > 0, 400)
	require(q.exists(`SELECT FROM work_items i CROSS JOIN LATERAL jsonb_array_elements(i.manual_detail->'results') r WHERE i.id=$1 AND r->'version'=$2::jsonb AND r#>>'{current,visit,visitId}'=$3 AND r->>'valid'='true'`, workItemID, result, visit), 409)
	kind := workflowEnum(metadata, "kind", "plan document diff image test report file")
	workflowEnum(metadata, "previewState", "ready pending unsupported blocked failed")
	for _, k := range []string{"mediaType", "source", "gitRef", "filename"} {
		if metadata[k] != nil {
			value := reviewText(metadata, k)
			require(!strings.Contains(value, "://"), 400)
		}
	}
	workflowFields(anchorSpace, "kinds", "scalarLength snapshot files images testCases")
	kinds := workflowStrings(anchorSpace["kinds"], false)
	if len(kinds) > 0 {
		choices(kinds, "global text diff file image test")
	}
	if slices.Contains(kinds, "text") {
		require(utf8.Valid(content), 400)
		anchorSpace["scalarLength"] = utf8.RuneCountInString(reviewLF(string(content)))
	}
	if kind == "diff" || slices.Contains(kinds, "diff") || anchorSpace["snapshot"] != nil {
		snap := workflowObject(anchorSpace["snapshot"])
		workflowFields(snap, "snapshotId repo base head", "")
		sdlcID(snap, "snapshotId")
		sdlcID(snap, "repo")
		reviewText(snap, "base")
		reviewText(snap, "head")
		workflowList(anchorSpace["files"])
	}
	seen := map[string]bool{}
	for _, raw := range asList(anchorSpace["files"]) {
		f := workflowObject(raw)
		workflowFields(f, "path fingerprint", "")
		path := sdlcString(f, "path")
		require(reviewPath(path) && !seen[path] && reviewFingerprint.MatchString(sdlcString(f, "fingerprint")), 400)
		seen[path] = true
	}
	for _, raw := range asList(anchorSpace["images"]) {
		img := workflowObject(raw)
		workflowFields(img, "src width height", "")
		require(reviewPath(sdlcString(img, "src")) && amount(img, "width") > 0 && amount(img, "height") > 0, 400)
	}
	for _, raw := range asList(anchorSpace["testCases"]) {
		c := workflowObject(raw)
		workflowFields(c, "runId caseId", "")
		sdlcID(c, "runId")
		reviewText(c, "caseId")
	}
	delete(metadata, "allowedActions")
	metadata["size"], metadata["digest"] = len(content), digest(string(content))
	q.exec(`INSERT INTO review_artifacts(organization_id,workspace_id,work_item_id,visit_id,id,revision,metadata,anchor_space,content)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, q.org, q.ws, workItemID, visit, aid, rev, metadata, anchorSpace, content)
}

var reviewFingerprint = regexp.MustCompile("^[0-9a-f]{64}$")
