package ticket

import (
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

func (s *request) base() string { return s.Origin + "/api/v1/workspaces/" + s.ws }
func (s *request) uploadGrant(id string) (obj, error) {
	var key string
	var until time.Time
	e := s.row(`select object_key,expires_at from objects where id=$1 and version=$2 and bucket='local' and expires_at>clock_timestamp() and state='pending'`, id, s.user).Scan(&key, &until)
	if e != nil {
		return nil, e
	}
	return obj{"attachmentId": id, "expiresAt": until, "uploadUrl": s.base() + "/uploads/" + id + "/" + hash(key)}, nil
}
func (s *request) fileWrite() (obj, error) {
	if s.Origin == "" || s.UploadDir == "" {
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
 values($1,$2,$3,'local',$4,$5,$6,$7,$8,$9,'pending',clock_timestamp()+interval '10 minutes')`, s.id, s.org, s.ws, rand.Text(), s.user, m["digest"], m["mediaType"], m["name"], m["size"])
		if e != nil {
			return nil, e
		}
		s.etag = `"v1"`
		return s.uploadGrant(s.id)
	}
	if !fields(m, "digest", "") {
		return nil, bad
	}
	var version, digest string
	var size int64
	e := s.row(`select 'v'||row_version,digest,bytes from objects where id=$1 and version=$2 and bucket='local' and state='pending' and expires_at>clock_timestamp() for update`, s.id, s.user).Scan(&version, &digest, &size)
	if e != nil {
		return nil, e
	}
	if e = s.check(version); e != nil {
		return nil, e
	}
	b, e := os.ReadFile(filepath.Join(s.UploadDir, s.id))
	if e != nil || digest != m["digest"] || int64(len(b)) != size || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != digest {
		return nil, invalid
	}
	return s.receipt("recorded"), s.exec("update objects set state='available',expires_at=null where id=$1", s.id)
}
func (s *request) upload() (obj, error) {
	if s.UploadDir == "" || s.Origin == "" {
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
 where id=$1 and state='available' and bucket='local' and version=$4 and deleted_at is null and not exists(select from ticket_attachments where object_id=$1)`, id, s.tid, nullable(comment), s.user, visibility)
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

const visibleFiles = ` from ticket_attachments a left join ticket_comments c on a.comment_id=c.id join objects o on o.id=a.object_id
 where a.ticket_id=$1 and a.withdrawn_at is null and o.state='available' and o.deleted_at is null
 and (a.visibility='public' or $2) and (a.comment_id is null or (c.deleted_at is null and (c.visibility='public' or $2))) `

func (s *request) attachments() (obj, error) {
	if s.action == "listAttachments" {
		return s.objects(`select jsonb_strip_nulls(jsonb_build_object('attachmentId',a.id,'name',a.filename,'size',a.bytes,'mediaType',a.mime,'revision',a.revision,'authorRef',a.author_ref,'visibility',a.visibility,'commentId',a.comment_id))`+visibleFiles+"order by a.id", "attachmentId", s.tid, s.team)
	}
	if s.Origin == "" || s.UploadDir == "" {
		return nil, status(503)
	}
	var key, digest string
	e := s.row("select o.object_key,o.digest"+visibleFiles+"and a.id=$3 and o.bucket='local' and o.id=a.id", s.tid, s.team, s.id).Scan(&key, &digest)
	if e != nil {
		return nil, e
	}
	now := time.Now().Unix()
	token := func(t int64) string { return fmt.Sprintf("%d-%s", t, hash([]any{key, s.user, s.tid, s.id, t})) }
	if s.action == "content" {
		var exp int64
		grant := s.r.PathValue("grant")
		if _, e = fmt.Sscanf(grant, "%d-", &exp); e != nil || exp <= now || grant != token(exp) {
			return nil, hidden
		}
		s.content, e = os.ReadFile(filepath.Join(s.UploadDir, s.id))
		if e != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(s.content)) != digest {
			return nil, hidden
		}
		return nil, nil
	}
	return obj{"downloadUrl": s.base() + "/tickets/" + s.tid + "/attachments/" + s.id + "/content/" + token(now+120), "expiresAt": time.Unix(now+120, 0).UTC()}, nil
}
