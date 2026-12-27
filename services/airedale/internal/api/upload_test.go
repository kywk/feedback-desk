package api

import (
	"airedale/internal/platform"
	"bytes"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func uploadReject(t *testing.T, want int, fn func()) {
	t.Helper()
	defer func() {
		f, ok := recover().(failure)
		if !ok || statusOf(f.err) != want {
			t.Fatalf("expected HTTP %d, got %v", want, f.err)
		}
	}()
	fn()
}

func TestUploadIntegrity(t *testing.T) {
	data := []byte("sample")
	f := file{size: int64(len(data)), digest: digest(string(data)), mime: "text/plain"}
	f.verify(data)
	uploadReject(t, 422, func() { f.verify(data[:3]) })
	uploadReject(t, 422, func() { f.verify([]byte("tamper")) })
	f.mime = "image/png"
	uploadReject(t, 422, func() { f.verify(data) })
	for _, tc := range []struct {
		size   int64
		status int
	}{{0, 400}, {-1, 400}, {maxUpload + 1, 413}} {
		q := request{op: "startUpload", input: object{"name": "test", "mediaType": "text/plain", "size": tc.size, "digest": f.digest}}
		uploadReject(t, tc.status, q.uploadOwned)
	}
}

func TestUploadStorageIsolation(t *testing.T) {
	q := &request{ctx: t.Context(), ws: id()}
	f := file{bucket: "synthetic", key: q.ws + "/" + id()}
	t.Setenv("AIREDALE_S3_ENDPOINT", "http://example.invalid")
	uploadReject(t, 503, func() { f.get(q) })
	t.Setenv("AIREDALE_S3_ENDPOINT", "https://example.invalid")
	t.Setenv("AIREDALE_S3_REGION", "local")
	t.Setenv("AIREDALE_S3_ACCESS_KEY", token())
	t.Setenv("AIREDALE_S3_SECRET_KEY", token())
	t.Setenv("AIREDALE_S3_BUCKET", "synthetic")
	for _, key := range []string{id() + "/" + id(), q.ws + "/../other", q.ws + "/%2e%2e"} {
		f.key = key
		uploadReject(t, 503, func() { f.get(q) })
	}
}

// Exercise the storage and receipt transactions after the source has
// selected a workspace and resolved the actor. Requires an empty V1.
func TestUploadPostgres(t *testing.T) {
	dsn := os.Getenv("AIREDALE_UPLOAD_EMPTY_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated upload PostgreSQL")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal("pool")
	}
	defer pool.Close()
	if os.Getenv("DB_MANIFEST") == "" {
		t.Setenv("DB_MANIFEST", "../../db/manifest.json")
	}
	if err = platform.CheckSchema(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	localStorage(t)
	org, ws, user, actor, tid, mid := id(), id(), id(), id(), id(), id()
	run := func(want int, fn func(*request)) *request {
		t.Helper()
		q := &request{org: org, ws: ws, user: user, actor: actor, ctx: t.Context(), trace: id(), receipt: id(), key: id(), limit: 10, r: httptest.NewRequest("GET", "/", nil)}
		err := transaction(q, pool, func() { q.scope(user); fn(q) })
		got := 200
		if err != nil {
			got = statusOf(err)
		}
		if got != want {
			t.Fatalf("want %d, got %v", want, err)
		}
		return q
	}
	run(200, func(q *request) {
		var empty bool
		check(q.row("SELECT NOT EXISTS(SELECT FROM users) AND NOT EXISTS(SELECT FROM organizations)").Scan(&empty))
		require(empty, 409)
		q.exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,'sample','Sample','active')", org)
		q.input = object{"name": "Sample", "slug": "sample", "keyPrefix": "S", "publicReporting": true, "state": "active"}
		q.insertProject()
		q.exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
 VALUES($1,$2,$3,'S-1',$4,'Sample','Sample','{}','open',false,false,1,now())`, tid, org, ws, actor)
		q.exec(`INSERT INTO messages(id,organization_id,workspace_id,report_id,author_ref,revision,author_kind,visibility,body)
 VALUES($1,$2,$3,$4,$5,1,'reporter','public','Sample')`, mid, org, ws, tid, actor)
	})
	data := []byte("synthetic evidence")
	sum := digest(string(data))
	startKey, putKey, completeKey := id(), id(), id()
	start := func(q *request) {
		q.op, q.key = "startUpload", startKey
		q.input = object{"name": "sample.txt", "mediaType": "text/plain", "size": int64(len(data)), "digest": sum}
		q.uploadOwned()
	}
	first := run(200, start)
	run(409, start)
	aid, nonce := first.output["attachmentId"].(string), first.output["uploadToken"].(string)
	read := func(q *request) {
		q.op = "readUpload"
		q.r.SetPathValue("attachmentId", aid)
		q.uploadOwned()
	}
	run(404, func(q *request) { q.actor = id(); read(q) })
	if first.etag == "" || run(200, read).etag != first.etag {
		t.Fatal("initial tag")
	}
	put := func(match, secret string, b []byte) func(*request) {
		return func(q *request) {
			q.op, q.key, q.match, q.binary = "uploadContent", putKey, match, b
			q.r.SetPathValue("attachmentId", aid)
			q.r.Header.Set("Upload-Token", secret)
			q.r.Header.Set("Content-Type", "application/octet-stream")
			q.input = object{"digest": digest(string(b))}
			q.uploadOwned()
		}
	}
	run(403, put(first.etag, token(), data))
	run(404, func(q *request) { q.ws = id(); q.scope(user); read(q) })
	run(428, put("", nonce, data))
	run(412, put(`"stale"`, nonce, data))
	run(422, put(first.etag, nonce, data[:1]))
	write := put(first.etag, nonce, data)
	second := run(200, write)
	run(409, put(first.etag, nonce, data[:1]))
	run(403, put(first.etag, token(), data))
	if second.etag == "" || second.etag == first.etag || run(200, read).etag != second.etag {
		t.Fatal("PUT tag")
	}
	complete := func(q *request) {
		q.op, q.key, q.match = "completeUpload", completeKey, second.etag
		q.r.SetPathValue("attachmentId", aid)
		q.input = object{"digest": sum}
		q.uploadOwned()
	}
	third := run(200, complete)
	if third.output["state"] != "available" || third.etag == "" || third.etag == second.etag || run(200, complete).etag != third.etag || run(200, write).etag != second.etag {
		t.Fatal("receipt or tag changed")
	}
	claim := func(q *request) {
		q.input = object{"attachmentIds": []string{aid}}
		q.attach(tid, 1, mid, nil, "public")
	}
	run(404, func(q *request) { q.actor = id(); claim(q) })
	run(200, claim)
	run(404, read)
	run(404, complete)
	download := func(q *request) {
		q.op = "downloadAttachment"
		q.r.SetPathValue("attachmentId", aid)
		q.attachments(tid)
	}
	list := func(n int) {
		t.Helper()
		q := run(200, func(q *request) { q.op = "listAttachments"; q.attachments(tid) })
		if len(q.output["items"].([]object)) != n {
			t.Fatal("attachment visibility")
		}
	}
	list(1)
	if !bytes.Equal(run(200, download).binary, data) {
		t.Fatal("download")
	}
	run(200, func(q *request) {
		q.exec("UPDATE messages SET revision=revision+1,body='',deleted_at=clock_timestamp() WHERE id=$1", mid)
	})
	list(0)
	run(404, download)

	// Give the DB identity team visibility. API access must still follow
	// the current caller, even when RLS would allow reading the draft.
	did := id()
	member := run(200, func(q *request) {
		om := id()
		q.exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','Sample',false)", user)
		q.exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", om, org, user)
		q.addMember(om, "developer")
		q.exec(`INSERT INTO message_drafts(id,organization_id,workspace_id,report_id,author_id,body,state)
 VALUES($1,$2,$3,$4,$5,'Sample','draft')`, did, org, ws, tid, q.member)
	}).member
	actor = member
	startKey, putKey, completeKey = id(), id(), id()
	first = run(200, start)
	aid, nonce = first.output["attachmentId"].(string), first.output["uploadToken"].(string)
	second = run(200, put(first.etag, nonce, data))
	run(200, complete)
	run(200, func(q *request) {
		q.input = object{"attachmentIds": []string{aid}}
		q.attach(tid, 1, nil, did, "internal")
	})
	list(0)
	run(404, download)
	teamDownload := func(q *request) { q.roles = []string{"developer"}; download(q) }
	run(200, teamDownload)
	run(404, func(q *request) { q.kind = "service"; teamDownload(q) })
	run(404, func(q *request) { q.rpcID = 1; teamDownload(q) })
	run(200, func(q *request) { q.exec("UPDATE message_drafts SET state='discarded' WHERE id=$1", did) })
	run(404, teamDownload)

	startKey = id()
	aid = run(200, start).output["attachmentId"].(string)
	run(200, func(q *request) {
		q.exec("UPDATE objects SET expires_at=clock_timestamp() WHERE id=(SELECT object_id FROM uploads WHERE id=$1)", aid)
	})
	run(404, read)
}
