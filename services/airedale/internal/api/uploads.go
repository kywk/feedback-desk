package api

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const maxUpload = 32 << 20

var sha256hex = regexp.MustCompile("^[0-9a-f]{64}$")

func registerUploads(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/attachments", "startUpload", upload)
	add("GET /api/v1/workspaces/{workspaceId}/attachments/{attachmentId}", "readUpload", upload)
	add("PUT /api/v1/workspaces/{workspaceId}/attachments/{attachmentId}/content", "uploadContent", upload)
	add("POST /api/v1/workspaces/{workspaceId}/attachments/{attachmentId}/complete", "completeUpload", upload)
}

type file struct {
	bucket, key, digest, mime string
	size                      int64
}

func upload(q *request) {
	q.authorize("attachments:write")
	q.uploadOwned()
}

// Authorization establishes the workspace lock and the owner, including
// the short-lived public reporting identity, before any receipt lookup.
func (q *request) uploadOwned() {
	if q.op == "startUpload" {
		fields(q.input, "name size mediaType digest", "")
		size := q.input["size"].(int64)
		require(size > 0, 400)
		require(size <= maxUpload, 413)
		media, _, err := mime.ParseMediaType(q.input["mediaType"].(string))
		require(err == nil && strings.Contains(media, "/") && sha256hex.MatchString(q.input["digest"].(string)), 400)
		if q.replay(q.ws) {
			return
		}
		bucket := os.Getenv("AIREDALE_S3_BUCKET")
		require(bucket != "", 503)
		aid, oid, raw := id(), id(), token()
		q.exec(`INSERT INTO objects(id,organization_id,workspace_id,bucket,object_key,digest,mime,filename,bytes,state,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',now()+interval '15 minutes')`, oid, q.org, q.ws, bucket, q.ws+"/"+oid, q.input["digest"], media, q.input["name"], size)
		var expires time.Time
		check(q.row(`INSERT INTO uploads(id,organization_id,workspace_id,owner_ref,object_id,nonce_hash,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,now()+interval '15 minutes') RETURNING expires_at`, aid, q.org, q.ws, q.actor, oid, digest(raw)).Scan(&expires))
		q.output = object{"attachmentId": aid, "uploadToken": raw, "expiresAt": expires}
		q.finish(true)
		q.tag(aid, 1)
		return
	}
	aid := q.r.PathValue("attachmentId")
	var f file
	var nonce, state, oid string
	var version int64
	var expires time.Time
	check(q.row(`SELECT o.bucket,o.object_key,o.digest,o.mime,o.bytes,o.id,o.row_version,o.state,u.nonce_hash,u.expires_at
 FROM uploads u JOIN objects o ON o.id=u.object_id WHERE u.id=$1 AND u.owner_ref=$2 AND u.claimed_at IS NULL
 AND u.expires_at>clock_timestamp() AND o.expires_at>clock_timestamp() AND o.deleted_at IS NULL
 AND o.state IN ('pending','available','quarantined','failed') FOR UPDATE OF u,o`, aid, q.actor).Scan(&f.bucket, &f.key, &f.digest, &f.mime, &f.size, &oid, &version, &state, &nonce, &expires))
	q.tag(aid, version)
	if q.op != "readUpload" {
		if q.op == "uploadContent" {
			require(digest(q.r.Header.Get("Upload-Token")) == nonce, 403)
			media, _, err := mime.ParseMediaType(q.r.Header.Get("Content-Type"))
			require(err == nil && media == "application/octet-stream" && len(q.r.Header.Values("Content-Type")) == 1, 400)
		} else {
			fields(q.input, "digest", "")
			require(sha256hex.MatchString(q.input["digest"].(string)), 400)
		}
		// V1 permits only state/expiry changes on objects. While unclaimed,
		// versions 1, 2 and 3 represent allocation, PUT and verification.
		if q.replay(aid) {
			if q.op == "uploadContent" {
				q.tag(aid, 2)
			} else {
				q.tag(aid, 3)
			}
			return
		}
		q.precondition()
		require(state == "pending", 409)
		require(q.input["digest"] == f.digest, 422)
		if q.op == "uploadContent" {
			require(version == 1, 409)
			f.verify(q.binary)
			f.exchange(q, "PUT", q.binary)
		} else {
			require(version == 2, 409)
			f.get(q)
			state = "available"
		}
		check(q.row("UPDATE objects SET state=$2 WHERE id=$1 AND expires_at>clock_timestamp() RETURNING row_version", oid, state).Scan(&version))
	}
	q.output = object{"attachmentId": aid, "state": state, "expiresAt": expires}
	if q.op != "readUpload" {
		q.finish(false)
		q.tag(aid, version)
	}
}

func (f file) verify(data []byte) {
	require(int64(len(data)) == f.size && digest(string(data)) == f.digest, 422)
	media, _, err := mime.ParseMediaType(http.DetectContentType(data))
	require(err == nil && media == f.mime, 422)
}

func (f file) get(q *request) []byte {
	data := f.exchange(q, "GET", nil)
	f.verify(data)
	return data
}

var storageClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (f file) exchange(q *request, method string, data []byte) []byte {
	endpoint, err := url.Parse(os.Getenv("AIREDALE_S3_ENDPOINT"))
	require(err == nil && endpoint.Host != "" && endpoint.User == nil && endpoint.RawQuery == "" && endpoint.Fragment == "", 503)
	require(endpoint.Scheme == "https" || endpoint.Scheme == "http" && endpoint.Hostname() == "127.0.0.1", 503)
	creds := aws.Credentials{AccessKeyID: os.Getenv("AIREDALE_S3_ACCESS_KEY"), SecretAccessKey: os.Getenv("AIREDALE_S3_SECRET_KEY")}
	region := os.Getenv("AIREDALE_S3_REGION")
	require(creds.HasKeys() && region != "" && f.bucket != "" && f.bucket == os.Getenv("AIREDALE_S3_BUCKET"), 503)
	// Only server-issued keys in this workspace may reach the signer.
	ws, oid, ok := strings.Cut(f.key, "/")
	require(ok && ws == q.ws && uuid7.MatchString(ws) && uuid7.MatchString(oid) && !strings.Contains(f.bucket, "/") && f.bucket != "." && f.bucket != "..", 503)
	r, err := http.NewRequestWithContext(q.ctx, method, endpoint.JoinPath(f.bucket, f.key).String(), bytes.NewReader(data))
	check(err)
	sum := digest(string(data))
	r.Header.Set("X-Amz-Content-Sha256", sum)
	r.Header.Set("Accept-Encoding", "identity")
	if method == "PUT" {
		r.Header.Set("Content-Type", f.mime)
	}
	check(v4.NewSigner().SignHTTP(q.ctx, creds, r, sum, "s3", region, time.Now().UTC(), func(o *v4.SignerOptions) { o.DisableURIPathEscaping = true }))
	res, err := storageClient.Do(r)
	check(err)
	defer res.Body.Close()
	require(res.StatusCode == 200, 503)
	if method == "PUT" {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxUpload+1))
	check(err)
	return b
}
