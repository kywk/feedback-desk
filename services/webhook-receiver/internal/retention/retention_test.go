package retention

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

const route = "01940000-0000-7000-8000-000000000001"
const first = "01940000-0000-7000-8000-000000000011"
const second = "01940000-0000-7000-8000-000000000012"

func TestRetention(t *testing.T) {
	port := os.Getenv("Q61_PORT")
	if port == "" {
		t.Skip("requires isolated QA fixture and Q61_PORT")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, "host=127.0.0.1 dbname=receiver user=receiver_app sslmode=disable port="+port)
	check(err)
	defer pool.Close()
	check(platform.CheckSchema(ctx, pool))
	actor := platform.NewID().String()
	g := Grants(t.TempDir() + "/grants")
	write := func(who string) {
		list := []grant{{route, who, fmt.Sprintf("%x", hash("client")), false}, {route, actor, "", true}}
		data, err := json.Marshal(list)
		check(err)
		check(os.WriteFile(string(g), data, 0600))
	}
	write(actor)
	mux := http.NewServeMux()
	Register(mux, pool, g)
	cert := &x509.Certificate{Raw: []byte("client"), NotAfter: time.Now().Add(time.Hour)}
	type response struct {
		PreviewID, OperationID, ReceiptID, ResourceID string
		Count, Days                                   int
		Enabled                                       bool
		Holds                                         []string
	}
	var etag string
	call := func(method, path, body, key string, status int) response {
		t.Helper()
		r := httptest.NewRequest(method, "https://localhost/ops/v1/routes/"+route+"/retention"+path, strings.NewReader(body))
		if cert != nil {
			r.TLS.VerifiedChains = [][]*x509.Certificate{{cert}}
		}
		r.Header.Set("Authorization", "Bearer consumer")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		if method != "GET" && etag != "" {
			r.Header.Set("If-Match", etag)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d want %d", method, path, w.Code, status)
		}
		var result response
		check(json.Unmarshal(w.Body.Bytes(), &result))
		if strings.Contains(w.Body.String(), "synthetic") {
			t.Fatal("payload leaked")
		}
		if status == 200 {
			etag = w.Header().Get("ETag")
			if !strongTag.MatchString(etag) {
				t.Fatal("missing ETag")
			}
		}
		if status == 202 && path != "/preview" && (!uuid.MatchString(result.OperationID) || !uuid.MatchString(result.ReceiptID) || !uuid.MatchString(result.ResourceID)) {
			t.Fatal("invalid receipt")
		}
		return result
	}
	get := func() response { return call("GET", "", "", "", 200) }
	before := fmt.Sprintf(`{"before":"%s"}`, time.Now().UTC().Format(time.RFC3339))
	preview := func() response { return call("POST", "/preview", before, rand.Text(), 202) }
	execute := func(p response, status int) response {
		return call("POST", "/execute", `{"previewId":"`+p.PreviewID+`"}`, rand.Text(), status)
	}
	hold := func(on bool) {
		call("PUT", "/hold", fmt.Sprintf(`{"resourceId":"%s","held":%t}`, first, on), rand.Text(), 202)
		get()
	}
	good := cert
	cert = nil
	call("GET", "", "", "", 401)
	cert = &x509.Certificate{Raw: []byte("consumer"), NotAfter: good.NotAfter}
	call("GET", "", "", "", 403)
	cert = good
	check(g.sweep(ctx, pool))
	call("POST", "/preview", before, rand.Text(), 428)
	if c := get(); c.Enabled || c.Days != 7 {
		t.Fatal(c)
	}
	call("POST", "/preview", before, "", 400)
	key := rand.Text()
	p := call("POST", "/preview", before, key, 202)
	if p.Count != 1 || !uuid.MatchString(p.PreviewID) || call("POST", "/preview", before, key, 202).PreviewID != p.PreviewID {
		t.Fatal(p)
	}
	const past = `{"before":"2000-01-01T00:00:00Z"}`
	call("POST", "/preview", past, key, 409)
	old := call("POST", "/preview", past, rand.Text(), 202)
	if old.Count != 0 {
		t.Fatal("before ignored")
	}
	execute(old, 202)
	var id pgtype.UUID
	check(id.Scan(route))
	expired := response{PreviewID: platform.NewID().String()}
	check(platform.WithRoute(ctx, pool, id, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `insert into retention_previews(route_id,actor_id,token_hash,snapshot,before_at,expires_at)
       select route_id,actor_id,$1,snapshot,before_at,now()-interval '1 second' from retention_previews where token_hash=$2`, hash(expired.PreviewID), hash(p.PreviewID))
		if err == nil && tag.RowsAffected() != 1 {
			t.Fatal("missing preview")
		}
		return err
	}))
	execute(expired, 409)
	hold(true)
	if preview().Count != 0 || len(get().Holds) != 1 {
		t.Fatal("hold ignored")
	}
	hold(false)
	execute(p, 409)
	p = preview()
	write(platform.NewID().String())
	execute(p, 409)
	write(actor)
	execute(p, 202)
	execute(p, 409)
	key = rand.Text()
	policy := call("PUT", "/policy", `{"days":2}`, key, 202)
	if call("PUT", "/policy", `{"days":2}`, key, 202).ReceiptID != policy.ReceiptID {
		t.Fatal("lost policy receipt")
	}
	call("PUT", "/policy", `{"days":2}`, rand.Text(), 412)
	get()
	check(g.sweep(ctx, pool))
	p = preview()
	if p.Count != 1 {
		t.Fatal(p)
	}
	call("PUT", "/policy", `{"days":2,"enabled":true}`, rand.Text(), 202)
	get()
	execute(p, 409)
	checks := 0
	_, err = run(ctx, pool, request{route: route, actor: actor, action: "scheduled"}, func() bool { checks++; return checks == 1 })
	if err != denied || preview().Count != 1 {
		t.Fatal("revocation did not roll back sweep")
	}
	check(g.sweep(ctx, pool))
	if preview().Count != 0 {
		t.Fatal("scheduled cleanup missed")
	}
	check(platform.WithRoute(ctx, pool, id, func(tx pgx.Tx) error {
		var ok bool
		err := tx.QueryRow(ctx, `select count(*)=1 and (select count(*) from delivery_receipts)=4
 and (select count(*) from retention_audit where action='retention.erase' and target in ($1,$2))=2
 and not has_column_privilege('deliveries','envelope','UPDATE')
 and not has_table_privilege('retention_audit','DELETE')
 from deliveries where event_id='event-1' and digest='digest' and state='acked' and envelope='{}'`, first, second).Scan(&ok)
		if err == nil && !ok {
			t.Fatal("dedup, receipts or privileges changed")
		}
		return err
	}))
}

func TestUnifiedRequests(t *testing.T) {
	for _, tc := range []struct {
		action, body string
		status       int
	}{
		{"policy", `{"days":1}`, 0}, {"policy", `{"days":3650,"enabled":true}`, 0},
		{"policy", `{"days":3651}`, 422}, {"policy", `{"days":1,"enabled":null}`, 400},
		{"policy", `{"days":1,"days":2}`, 400}, {"policy", `{"days":1,"category":"webhook"}`, 400},
		{"hold", `{"caseId":"` + first + `","held":true}`, 400}, {"hold", `{"resourceId":"` + first + `","held":false}`, 0},
		{"preview", `{}`, 422}, {"preview", `{"before":"2026-12-26T16:00:00Z"}`, 0},
		{"execute", `{"previewId":"bad"}`, 422}, {"execute", `{"previewId":"` + route + `"}`, 0},
		{"execute", strings.Repeat(" ", 4097), 413},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "test")
		r.Header.Set("If-Match", `"v1"`)
		q := request{action: tc.action}
		if got := q.parse(r); got != tc.status {
			t.Errorf("%s: got %d want %d", tc.action, got, tc.status)
		}
	}
}

func TestMaintenanceBoundary(t *testing.T) {
	g := Grants(t.TempDir() + "/grants")
	if err := os.WriteFile(string(g), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, nil, g)
	for path, method := range map[string]string{"": "GET", "/policy": "PUT", "/hold": "PUT", "/preview": "POST", "/execute": "POST"} {
		r := httptest.NewRequest(method, "https://localhost/ops/v1/routes/"+route+"/retention"+path, nil)
		r.Header.Set("Authorization", "Bearer synthetic")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var body struct{ Code, Message, RequestID string }
		if w.Code != 401 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code != "unauthenticated" || body.Message == "" || !uuid.MatchString(body.RequestID) {
			t.Fatal(path, w.Code)
		}
	}
}
