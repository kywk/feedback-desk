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
		t.Skip("run sh internal/retention/test.sh")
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
		PreviewID  string
		Items      []item
		Categories []struct {
			Count, Days int
			Enabled     bool
		}
		Holds []string
		Audit []struct{ Action, Target string }
	}
	call := func(method, path, body, key string, status int) response {
		t.Helper()
		r := httptest.NewRequest(method, "https://localhost/ops/v1/routes/"+route+"/retention"+path, strings.NewReader(body))
		if cert != nil {
			r.TLS.VerifiedChains = [][]*x509.Certificate{{cert}}
		}
		r.Header.Set("Authorization", "Bearer consumer")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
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
		return result
	}
	get := func() response { return call("GET", "", "", "", 200) }
	preview := func() response { return call("POST", "/preview", "{}", rand.Text(), 200) }
	execute := func(p response, status int) response {
		return call("POST", "/execute", `{"previewId":"`+p.PreviewID+`"}`, rand.Text(), status)
	}
	hold := func(on bool) {
		call("PUT", "/hold", fmt.Sprintf(`{"caseId":"%s","held":%t}`, first, on), rand.Text(), 200)
	}
	good := cert
	cert = nil
	call("GET", "", "", "", 401)
	cert = &x509.Certificate{Raw: []byte("consumer"), NotAfter: good.NotAfter}
	call("GET", "", "", "", 403)
	cert = good
	check(g.sweep(ctx, pool))
	if c := get().Categories[0]; c.Count != 5 || c.Enabled || c.Days != 7 {
		t.Fatal(c)
	}
	call("POST", "/preview", "{}", "", 400)
	key := rand.Text()
	call("POST", "/preview", "{}", key, 200)
	call("POST", "/preview", "{}", key, 409)
	p := preview()
	if len(p.Items) != 1 || p.Items[0].ID != first {
		t.Fatal(p)
	}
	var id pgtype.UUID
	check(id.Scan(route))
	expired := response{PreviewID: rand.Text()}
	check(platform.WithRoute(ctx, pool, id, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `insert into retention_previews(route_id,actor_id,token_hash,snapshot,expires_at)
       select route_id,actor_id,$1,snapshot,now()-interval '1 second' from retention_previews where token_hash=$2`, hash(expired.PreviewID), hash(p.PreviewID))
		if err == nil && tag.RowsAffected() != 1 {
			t.Fatal("missing preview")
		}
		return err
	}))
	execute(expired, 409)
	hold(true)
	if len(preview().Items) != 0 || len(get().Holds) != 1 {
		t.Fatal("hold ignored")
	}
	hold(false)
	execute(p, 409)
	p = preview()
	write(platform.NewID().String())
	execute(p, 409)
	write(actor)
	if x := execute(p, 200); len(x.Items) != 1 || x.Items[0].ID != first {
		t.Fatal(x)
	}
	execute(p, 409)
	call("PUT", "/policy", `{"category":"webhook","days":2,"enabled":false}`, rand.Text(), 200)
	check(g.sweep(ctx, pool))
	p = preview()
	if len(p.Items) != 1 || p.Items[0].ID != second {
		t.Fatal(p)
	}
	call("PUT", "/policy", `{"category":"webhook","days":2,"enabled":true}`, rand.Text(), 200)
	execute(p, 409)
	checks := 0
	_, err = run(ctx, pool, request{route: route, actor: actor, action: "scheduled"}, func() bool { checks++; return checks == 1 })
	if err != denied || get().Categories[0].Count != 4 {
		t.Fatal("revocation did not roll back sweep")
	}
	check(g.sweep(ctx, pool))
	x := get()
	if x.Categories[0].Count != 3 || x.Audit[0].Action != "retention.erase" || x.Audit[0].Target != second {
		t.Fatal(x)
	}

	check(platform.WithRoute(ctx, pool, id, func(tx pgx.Tx) error {
		var ok bool
		err := tx.QueryRow(ctx, `select count(*)=1 and (select count(*) from delivery_receipts)=4
 and not has_column_privilege('deliveries','envelope','UPDATE')
 and not has_table_privilege('retention_audit','DELETE')
 from deliveries where event_id='event-1' and digest='digest' and state='acked' and envelope='{}'`).Scan(&ok)
		if err == nil && !ok {
			t.Fatal("dedup, receipts or privileges changed")
		}
		return err
	}))
}
