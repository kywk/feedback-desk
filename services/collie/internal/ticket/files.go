package ticket

import (
	"collie/internal/objectstore"
	"collie/internal/source"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxSize = 16 << 20

var digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func (s *request) bucket() string {
	if s.evidence != nil {
		return objectstore.Evidence
	}
	return "local"
}

func (s *request) base() string { return s.Origin + "/api/v1/workspaces/" + s.ws }
func (s *request) uploadGrant(id string) (obj, error) {
	var key string
	var until time.Time
	e := s.row(`select object_key,expires_at from objects where id=$1 and version=$2 and bucket=$3 and expires_at>clock_timestamp() and state='pending'`, id, s.user, s.bucket()).Scan(&key, &until)
	if e != nil {
		return nil, e
	}
	return obj{"attachmentId": id, "expiresAt": until, "uploadUrl": s.base() + "/uploads/" + id + "/" + hash(key)}, nil
}
func (s *request) fileWrite() (obj, error) {
	if s.Origin == "" || (s.UploadDir == "" && s.evidence == nil) {
		return nil, status(503)
	}
	m := s.in
	if !digestRE.MatchString(str(m, "digest")) {
		return nil, invalid
	}
	if s.action == "createAttachment" {
		if !fields(m, "name size mediaType digest", "") || str(m, "name") == "" || str(m, "mediaType") == "" || !number(m["size"], 0) {
			return nil, bad
		}
		if m["size"].(float64) > maxSize {
			return nil, status(413)
		}
		s.id = newID()
		e := s.exec(`insert into objects(id,organization_id,workspace_id,bucket,object_key,version,digest,mime,filename,bytes,state,expires_at)
 values($1,$2,$3,$10,$4,$5,$6,$7,$8,$9,'pending',clock_timestamp()+interval '10 minutes')`, s.id, s.org, s.ws, s.org+"/"+s.ws+"/"+s.id+"/"+rand.Text(), s.user, m["digest"], m["mediaType"], m["name"], m["size"], s.bucket())
		if e != nil {
			return nil, e
		}
		s.etag = `"v1"`
		return s.uploadGrant(s.id)
	}
	if !fields(m, "digest", "") {
		return nil, bad
	}
	var version, digest, key string
	var size int64
	e := s.row(`select 'v'||row_version,digest,bytes,object_key from objects where id=$1 and version=$2 and bucket=$3 and state='pending' and expires_at>clock_timestamp() for update`, s.id, s.user, s.bucket()).Scan(&version, &digest, &size, &key)
	if e != nil {
		return nil, e
	}
	if e = s.check(version); e != nil {
		return nil, e
	}
	if digest != m["digest"] {
		return nil, invalid
	}
	if _, e = s.readEvidence(key, size, digest); e != nil {
		return nil, invalid
	}
	return s.receipt("recorded"), s.exec("update objects set state='available',expires_at=null where id=$1", s.id)
}
func (s *request) readEvidence(key string, size int64, digest string) ([]byte, error) {
	if s.evidence != nil {
		if !strings.HasPrefix(key, s.org+"/"+s.ws+"/"+s.id+"/") {
			return nil, hidden
		}
		return s.evidence.Read(s, key, size, digest)
	}
	b, e := os.ReadFile(filepath.Join(s.UploadDir, s.id))
	if e != nil || int64(len(b)) != size || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != digest {
		return nil, hidden
	}
	return b, nil
}
func (s *request) upload() (obj, error) {
	if (s.UploadDir == "" && s.evidence == nil) || s.Origin == "" {
		return nil, hidden
	}
	grant, e := s.uploadGrant(s.id)
	if e != nil || !strings.HasSuffix(str(grant, "uploadUrl"), "/"+s.r.PathValue("grant")) {
		return nil, hidden
	}
	b, e := io.ReadAll(io.LimitReader(s.r.Body, maxSize+1))
	if e != nil || len(b) > maxSize {
		return nil, status(413)
	}
	if s.evidence != nil {
		var key, digest string
		var size int64
		e = s.row(`select object_key,digest,bytes from objects where id=$1 and version=$2 and bucket=$3 and state='pending' and expires_at>clock_timestamp() for update`, s.id, s.user, s.bucket()).Scan(&key, &digest, &size)
		if e != nil || !strings.HasPrefix(key, s.org+"/"+s.ws+"/"+s.id+"/") || !strings.HasSuffix(str(grant, "uploadUrl"), "/"+hash(key)) {
			return nil, hidden
		}
		if int64(len(b)) != size || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != digest {
			return nil, invalid
		}
		if e = s.evidence.Put(s, key, b, digest); e == objectstore.ErrExists {
			return nil, conflict
		}
		return obj{}, e
	}
	f, e := os.OpenFile(filepath.Join(s.UploadDir, s.id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(e) {
		return nil, conflict
	}
	if e != nil {
		return nil, e
	}
	_, e = f.Write(b)
	closeErr := f.Close()
	if e != nil {
		return nil, e
	}
	return obj{}, closeErr
}
func (s *request) attach(comment, visibility string) error {
	if s.in["attachmentIds"] == nil {
		return nil
	}
	ids, ok := s.in["attachmentIds"].([]string)
	if !ok || !unique(ids) {
		return invalid
	}
	for _, id := range ids {
		if !valid(id) {
			return invalid
		}
		tag, e := s.tx.Exec(s, `insert into ticket_attachments(id,organization_id,workspace_id,ticket_id,comment_id,source_ref,filename,mime,bytes,author_ref,revision,visibility,object_id)
 select id,organization_id,workspace_id,$2,$3,id::text,filename,mime,bytes,$4,'v1',$5,id from objects
 where id=$1 and state='available' and bucket=$6 and version=$4 and deleted_at is null and not exists(select from ticket_attachments where object_id=$1)`, id, s.tid, nullable(comment), s.user, visibility, s.bucket())
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return invalid
		}
	}
	return nil
}
func nullable(x string) any {
	if x == "" {
		return nil
	}
	return x
}

const visibleFiles = ` from ticket_attachments a left join ticket_comments c on a.comment_id=c.id left join objects o on o.id=a.object_id
 where a.ticket_id=$1 and a.withdrawn_at is null and ((o.state='available' and o.deleted_at is null and o.bucket=$4 and o.id=a.id and (o.expires_at is null or o.expires_at>clock_timestamp())) or (a.object_id is null and $3))
 and (a.visibility='public' or $2) and (a.comment_id is null or (c.deleted_at is null and (c.visibility='public' or $2))) `

var grantSecret = rand.Text()

func (s *request) attachments() (obj, error) {
	reader, ok := s.Reader.(objectstore.ExternalReader)
	external := ok && one(s.binding.kind, "jira gitlab")
	if s.action == "listAttachments" {
		return s.objects(`select jsonb_strip_nulls(jsonb_build_object('attachmentId',a.id,'name',a.filename,'size',a.bytes,'mediaType',a.mime,'revision',a.revision,'authorRef',a.author_ref,'visibility',a.visibility,'commentId',a.comment_id))`+visibleFiles+"order by a.id", "attachmentId", s.tid, s.team, external, s.bucket())
	}
	if s.Origin == "" {
		return nil, status(503)
	}
	var key, digest, ref, revision string
	var size int64
	var remote bool
	e := s.row("select coalesce(o.object_key,''),coalesce(o.digest,''),a.bytes,a.source_ref,a.revision,a.object_id is null"+visibleFiles+"and a.id=$5 and (a.object_id is null or o.bytes=a.bytes)", s.tid, s.team, external, s.bucket(), s.id).Scan(&key, &digest, &size, &ref, &revision, &remote)
	if e != nil {
		return nil, e
	}
	if remote {
		key = hash([]any{grantSecret, s.binding.id, s.binding.actor, s.detail["sourceRevision"], ref, revision, size})
	} else if s.evidence == nil && s.UploadDir == "" {
		return nil, status(503)
	}
	now := time.Now().Unix()
	token := func(t int64) string { return fmt.Sprintf("%d-%s", t, hash([]any{key, s.user, s.tid, s.id, t})) }
	if s.action == "content" {
		var exp int64
		grant := s.r.PathValue("grant")
		if _, e = fmt.Sscanf(grant, "%d-", &exp); e != nil || exp <= now || grant != token(exp) {
			return nil, hidden
		}
		if remote {
			b := s.binding
			src := source.Reference{Kind: b.kind, Connection: b.connection, Endpoint: b.endpoint, Project: b.project, Actor: b.actor, ExternalID: str(s.detail, "externalId")}
			a := objectstore.Attachment{Source: src, TicketRevision: str(s.detail, "sourceRevision"), Ref: ref, Revision: revision, Size: size}
			scope := source.Scope{Pool: s.pool, Org: s.org, Workspace: s.ws, User: s.user}
			s.content, e = objectstore.OnDemand(scope.ReaderContext(s, s.tx), reader, a, func() error {
				r, err := s.remote(b, src.ExternalID)
				if err != nil || r.Version != a.TicketRevision || r.ReporterRef != s.detail["reporterRef"] {
					return hidden
				}
				return nil
			})
		} else {
			s.content, e = s.readEvidence(key, size, digest)
		}
		if e != nil {
			return nil, hidden
		}
		return nil, nil
	}
	return obj{"downloadUrl": s.base() + "/tickets/" + s.tid + "/attachments/" + s.id + "/content/" + token(now+120), "expiresAt": time.Unix(now+120, 0).UTC()}, nil
}
