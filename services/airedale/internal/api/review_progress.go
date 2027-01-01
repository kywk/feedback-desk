package api

func (v *reviewVersion) progress() {
	q := v.q
	require(q.humanReviewer(), 403)
	snap, ok := v.space["snapshot"].(object)
	require(ok, 404)
	stored := q.one(`SELECT coalesce((SELECT jsonb_build_object('revision',revision,'progress',progress) FROM review_progress
 WHERE artifact_id=$1 AND artifact_revision=$2 AND user_id=$3 ORDER BY revision DESC LIMIT 1),'{}'::jsonb)`, v.aid, v.rev, q.user)
	progress, ok := stored["progress"].(object)
	if !ok {
		progress = object{"snapshotId": snap["snapshotId"], "viewedFiles": []any{}}
	}
	v.tag([]any{snap, amount(stored, "revision"), progress})
	if q.op == "readReviewProgress" {
		q.output = progress
		return
	}
	workflowFields(q.input, "snapshotId viewedFiles", "")
	require(sdlcID(q.input, "snapshotId") == snap["snapshotId"], 409)
	seen := map[string]bool{}
	for _, raw := range workflowList(q.input["viewedFiles"]) {
		f := workflowObject(raw)
		workflowFields(f, "path fingerprint", "")
		path := sdlcString(f, "path")
		require(!seen[path], 400)
		seen[path] = true
		fingerprint := sdlcString(f, "fingerprint")
		require(reviewFingerprint.MatchString(fingerprint), 400)
		require(v.file(path)["fingerprint"] == fingerprint, 409)
	}
	if !v.begin("") {
		return
	}
	q.exec(`INSERT INTO review_progress(organization_id,workspace_id,artifact_id,artifact_revision,user_id,revision,progress)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, q.org, q.ws, v.aid, v.rev, q.user, amount(stored, "revision")+1, q.input)
	v.finish(object{"progress": q.input})
}
