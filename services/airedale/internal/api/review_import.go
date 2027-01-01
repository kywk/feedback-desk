package api

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type reviewImport struct {
	entry       object
	key, parent string
}

func (v *reviewVersion) importBatch(version int64) {
	q := v.q
	m := q.input
	workflowFields(m, "visitId mode profile payload", "")
	require(q.r.ContentLength <= 262144, 413)
	require(m["profile"] == "duke-plannotator-1", 400)
	mode := workflowEnum(m, "mode", "plan review")
	require((mode == "review") == (v.meta["kind"] == "diff"), 400)
	payload := workflowObject(m["payload"])
	rows := []any{payload}
	if payload["annotations"] != nil {
		workflowFields(payload, "annotations", "")
		rows = workflowList(payload["annotations"])
		require(len(rows) > 0, 400)
		require(len(rows) <= 100, 413)
	}
	ids := []string{}
	mapping := []object{}
	batch := make([]reviewImport, len(rows))
	bySource := map[string]int{}
	for i, raw := range rows {
		q.importIndex = i
		r := workflowObject(raw)
		source := reviewText(r, "source")
		e := v.newEntry(source)
		item := &batch[i]
		item.entry = e
		key := e["annotationId"].(string)
		ids = append(ids, key)
		link := object{"index": i, "annotationId": key}
		mapping = append(mapping, link)
		if r["id"] != nil {
			external := reviewText(r, "id")
			item.key = hash(q.session, source, external)
			_, dup := bySource[item.key]
			require(!dup && !q.exists("SELECT FROM review_annotations WHERE artifact_id=$1 AND artifact_revision=$2 AND import_key=$3", v.aid, v.rev, item.key), 400)
			bySource[item.key] = i
			link["sourceId"] = external
		}
		if r["inReplyTo"] != nil {
			item.parent = hash(q.session, source, reviewText(r, "inReplyTo"))
		}
		if r["role"] != nil {
			e["role"] = workflowEnum(r, "role", "feedback context")
		}
		if e["role"] == "context" {
			require(q.humanReviewer(), 403)
			require(r["filePath"] != nil, 400)
		}
		if r["filePath"] != nil {
			v.file(sdlcString(r, "filePath"))
		}
		if r["attachmentIds"] != nil {
			v.attachments(workflowList(r["attachmentIds"]), 400)
			e["attachmentIds"] = r["attachmentIds"]
		}
		if r["text"] != nil {
			e["body"] = reviewText(r, "text")
		}
		if mode == "plan" {
			v.planImport(r, e)
		} else {
			v.codeImport(r, e)
		}
	}
	// Resolve forward references as well as earlier imports in this session.
	for i, item := range batch {
		q.importIndex = i
		if item.parent == "" {
			continue
		}
		var parent object
		if j, ok := bySource[item.parent]; ok {
			parent = batch[j].entry
			seen := map[int]bool{i: true}
			for ok {
				require(!seen[j], 400)
				seen[j] = true
				j, ok = bySource[batch[j].parent]
			}
		} else {
			var key string
			check(q.row("SELECT coalesce((SELECT id::text FROM review_annotations WHERE artifact_id=$1 AND artifact_revision=$2 AND import_key=$3),'')", v.aid, v.rev, item.parent).Scan(&key))
			require(key != "", 400)
			rows := v.entries(key)
			require(len(rows) == 1, 400)
			parent = rows[0]
		}
		require(parent["role"] == item.entry["role"] && parent["state"] != "withdrawn", 400)
		item.entry["inReplyTo"] = parent["annotationId"]
	}
	for i, item := range batch {
		q.importIndex = i
		v.appendEntry(item.entry, item.key)
	}
	v.finish(object{"ids": ids, "mapping": mapping, "version": version + int64(len(rows))})
}

const reviewImportCommon = "id role filePath inReplyTo attachmentIds"

func (v *reviewVersion) planImport(r, e object) {
	workflowFields(r, "source type text", reviewImportCommon+" originalText imageRegion startOffset endOffset blockId diagramAnchor")
	typ := workflowEnum(r, "type", "GLOBAL_COMMENT COMMENT DELETION")
	if typ == "DELETION" {
		e["type"] = "deletion"
	}
	if typ != "GLOBAL_COMMENT" || r["originalText"] != nil {
		e["originalText"] = reviewText(r, "originalText")
	}
	if r["blockId"] != nil {
		reviewText(r, "blockId")
	}
	for _, k := range []string{"startOffset", "endOffset"} {
		if r[k] != nil {
			workflowNonnegative(r[k])
		}
	}
	if r["startOffset"] != nil && r["endOffset"] != nil {
		require(amount(r, "startOffset") <= amount(r, "endOffset"), 400)
	}
	if r["imageRegion"] != nil {
		require(slices.Contains(asList(v.space["kinds"]), any("image")), 400)
		region := workflowObject(r["imageRegion"])
		e["anchor"] = v.imageRegion(region)
		e["imageRegion"] = region
	}
	if r["diagramAnchor"] != nil {
		workflowObject(r["diagramAnchor"])
		delete(e, "anchor")
		e["location"] = "unanchored"
		return
	}
	if e["anchor"] != nil {
		return
	}
	if typ == "GLOBAL_COMMENT" {
		a := object{"kind": "global"}
		v.checkAnchor(a)
		e["anchor"] = a
		return
	}
	e["location"] = "unanchored"
	if !slices.Contains(asList(v.space["kinds"]), any("text")) {
		return
	}
	text := reviewLF(string(v.content()))
	quote := reviewLF(e["originalText"].(string))
	offset := strings.Index(text, quote)
	if offset < 0 || offset != strings.LastIndex(text, quote) {
		return
	}
	start := utf8.RuneCountInString(text[:offset])
	end := start + utf8.RuneCountInString(quote)
	runes := []rune(text)
	if !reviewBoundary(runes, int64(start)) || !reviewBoundary(runes, int64(end)) {
		return
	}
	e["anchor"] = object{"kind": "text", "start": start, "end": end, "excerptDigest": digest(quote)}
	e["location"] = "located"
}

func (v *reviewVersion) codeImport(r, e object) {
	workflowFields(r, "source", reviewImportCommon+" text scope type lineStart lineEnd side suggestedCode")
	require(r["text"] != nil || r["suggestedCode"] != nil, 400)
	if r["suggestedCode"] != nil {
		e["suggestedCode"] = reviewText(r, "suggestedCode")
	}
	if r["type"] != nil {
		e["type"] = workflowEnum(r, "type", "comment suggestion concern")
	}
	scope := "line"
	if r["scope"] != nil {
		scope = workflowEnum(r, "scope", "line file general")
	}
	side := "head"
	if r["side"] != nil && workflowEnum(r, "side", "old new") == "old" {
		side = "base"
	}
	if scope != "line" {
		require(r["lineStart"] == nil && r["lineEnd"] == nil, 400)
	}
	var a object
	switch scope {
	case "line":
		snap := workflowObject(v.space["snapshot"])
		a = object{"kind": "diff", "repo": snap["repo"], "base": snap["base"], "head": snap["head"], "path": r["filePath"], "side": side, "startLine": r["lineStart"], "endLine": r["lineEnd"]}
	case "file":
		a = object{"kind": "file", "path": r["filePath"]}
	case "general":
		e["location"] = "unanchored"
		return
	}
	v.checkAnchor(a)
	e["anchor"] = a
}
