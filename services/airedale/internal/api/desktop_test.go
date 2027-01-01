package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDesktopPostgres(t *testing.T) {
	const issuer = "https://airedale.invalid"
	const grants = "/api/v2/auth/desktop/grants"
	const devices = "/api/v2/auth/devices"
	const sessionPath = "/api/v2/auth/session"
	t.Setenv("AIREDALE_DESKTOP_ISSUER", issuer)
	f := newSDLCFixture(t)
	var cookie *http.Cookie
	origin := issuer
	var header http.Header
	jsonRedirect := false
	call := func(want int, method, path, auth, key, match string, body any) object {
		t.Helper()
		var raw, media string
		switch v := body.(type) {
		case url.Values:
			raw, media = v.Encode(), "application/x-www-form-urlencoded"
		case object:
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			raw, media = string(b), "application/json"
		}
		r := httptest.NewRequest(method, issuer+path, strings.NewReader(raw))
		if media != "" {
			r.Header.Set("Content-Type", media)
		}
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		if strings.HasPrefix(path, "/api/") {
			r.Header.Set("Origin", origin)
		}
		if jsonRedirect && path == grants {
			r.Header.Set("Accept", "application/json")
		}
		if cookie != nil && strings.HasPrefix(path, grants) {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		header = w.Header()
		if w.Code != want || header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d, want %d and no-store", method, w.Code, want)
		}
		if want >= 400 && header.Get("Location") != "" {
			t.Fatal("redirect on failure")
		}
		if want == 302 || want == 303 {
			if header.Get("Referrer-Policy") != "no-referrer" || w.Body.Len() != 0 {
				t.Fatal("unsafe redirect")
			}
			if want == 302 {
				cookies := w.Result().Cookies()
				if len(cookies) != 1 || cookies[0].Name != "desktop_transaction" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
					t.Fatal("transaction cookie")
				}
				cookie = cookies[0]
			}
			return nil
		}
		var result object
		if json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("expected JSON")
		}
		return result
	}
	location := func() *url.URL {
		u, err := url.Parse(header.Get("Location"))
		if err != nil {
			t.Fatal("invalid location")
		}
		return u
	}
	verifier := token()
	challenge := sha256.Sum256([]byte(verifier))
	const callback = "http://[::1]:52710/duke/callback"
	params := url.Values{"client_id": {"duke-desktop"}, "response_type": {"code"}, "scope": {"duke.session"}, "state": {"opaque +&="}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}}
	start := func(status int, redirect string) string {
		params.Set("redirect_uri", redirect)
		out := call(status, "GET", "/oauth/authorize?"+params.Encode(), "", "", "", nil)
		if status != 302 {
			if out["error"] != "invalid_request" {
				t.Fatal("expected OAuth error")
			}
			return ""
		}
		u := location()
		if u.Scheme+"://"+u.Host != issuer || len(u.Query()) != 1 || !uuid7.MatchString(u.Query().Get("transactionId")) {
			t.Fatal("unsafe interaction URL")
		}
		return u.Query().Get("transactionId")
	}
	for _, bad := range []string{"http://localhost:3333/duke/callback", "http://127.0.0.1:65536/duke/callback", callback + "?next=x", callback + "#", "http://127.0.0.1:1@evil.invalid/duke/callback"} {
		start(400, bad)
	}
	expired := start(302, callback)
	f.sql("UPDATE desktop_grants SET expires_at=clock_timestamp() WHERE id=$1", expired)
	call(404, "GET", grants+"/"+expired, f.dev, "", "", nil)
	tx := start(302, "http://127.0.0.1:3456/duke/callback")
	saved := cookie
	cookie = nil
	call(403, "GET", grants+"/"+tx, f.dev, "", "", nil)
	cookie = saved
	call(200, "GET", grants+"/"+tx, f.dev, "", "", nil)
	tag := header.Get("ETag")
	decision := object{"transactionId": tx, "choice": "deny"}
	origin = "https://other.invalid"
	call(403, "POST", grants, f.dev, id(), tag, decision)
	origin = issuer
	call(412, "POST", grants, f.viewer, id(), tag, decision)
	call(303, "POST", grants, f.dev, id(), tag, decision)
	denied := location().Query()
	if denied.Get("error") != "access_denied" || denied.Has("code") || denied.Get("state") != params.Get("state") {
		t.Fatal("denial callback")
	}
	tx = start(302, callback)
	fresh := cookie
	cookie = saved
	call(404, "GET", grants+"/"+tx, f.dev, "", "", nil)
	cookie = fresh
	grant := call(200, "GET", grants+"/"+tx, f.dev, "", "", nil)
	if grant["issuer"] != issuer || grant["scope"] != "duke.session" || grant["transactionId"] != tx {
		t.Fatal("grant summary")
	}
	tag = header.Get("ETag")
	decision = object{"transactionId": tx, "choice": "approve"}
	key := id()
	call(428, "POST", grants, f.dev, key, "", decision)
	jsonRedirect = true
	body := call(200, "POST", grants, f.dev, key, tag, decision)
	jsonRedirect = false
	if len(body) != 1 || header.Get("Location") != "" || header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("unsafe grant navigation")
	}
	u, err := url.Parse(body["redirectUri"].(string))
	if err != nil {
		t.Fatal("invalid grant navigation")
	}
	args := u.Query()
	if strings.Split(u.String(), "?")[0] != callback || args.Get("iss") != issuer || args.Get("state") != params.Get("state") || args.Get("code") == "" {
		t.Fatal("approval callback")
	}
	call(409, "POST", grants, f.dev, key, tag, decision)
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {"duke-desktop"}, "redirect_uri": {callback}, "code": {args.Get("code")}, "code_verifier": {token()}}
	exchange := func(status int, key string) object {
		out := call(status, "POST", "/oauth/token", "", key, "", form)
		if status == 400 && out["error"] != "invalid_grant" {
			t.Fatal("expected invalid_grant")
		}
		return out
	}
	exchange(400, id())
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", "http://127.0.0.1:3456/duke/callback")
	exchange(400, id())
	form.Set("redirect_uri", callback)
	key = id()
	result := exchange(200, key)
	if result["token_type"] != "Bearer" || result["refresh_token"] != nil || header.Get("Pragma") != "no-cache" {
		t.Fatal("token response")
	}
	exchange(400, key)
	exchange(400, id())
	raw := result["access_token"].(string)
	call(401, "GET", "/api/v1/auth/session", raw, "", "", nil)
	principal := call(200, "GET", sessionPath, raw, "", "", nil)
	if principal["userId"] != f.user || principal["workspaceId"] != nil {
		t.Fatal("initial scope")
	}
	device := principal["deviceSessionId"].(string)
	tag = header.Get("ETag")
	deviceRow := func(auth string) object {
		page := call(200, "GET", devices, auth, "", "", nil)
		for _, row := range page["items"].([]any) {
			item := row.(object)
			if item["deviceSessionId"] == device {
				if item["clientType"] != "desktop" || len(item) != 8 {
					t.Fatal("device projection")
				}
				return item
			}
		}
		t.Fatal("missing device")
		return nil
	}
	before := deviceRow(raw)
	if before["current"] != true {
		t.Fatal("current device")
	}
	next := call(200, "POST", sessionPath+"/workspace", raw, id(), tag, object{"workspaceId": f.ws})["accessToken"].(string)
	call(401, "GET", sessionPath, raw, "", "", nil)
	selected := call(200, "GET", sessionPath, next, "", "", nil)
	if selected["deviceSessionId"] != device || selected["workspaceId"] != f.ws {
		t.Fatal("rotation")
	}
	after := deviceRow(f.dev)
	if after["current"] != false || before["expiresAt"] != after["expiresAt"] {
		t.Fatal("device isolation")
	}
	page := call(200, "GET", devices+"?limit=1", f.dev, "", "", nil)
	cursor := devices + "?limit=1&cursor=" + url.QueryEscape(page["nextCursor"].(string))
	call(200, "GET", cursor, f.dev, "", "", nil)
	call(400, "GET", cursor, f.viewer, "", "", nil)
	path := devices + "/" + device
	tag = after["etag"].(string)
	call(404, "DELETE", path, f.viewer, id(), tag, nil)
	call(412, "DELETE", path, f.dev, id(), before["etag"].(string), nil)
	key = id()
	receipt := call(200, "DELETE", path, f.dev, key, tag, nil)
	replay := call(200, "DELETE", path, f.dev, key, tag, nil)
	if receipt["state"] != "recorded" || receipt["eventId"] == nil || receipt["eventId"] != replay["eventId"] {
		t.Fatal("revocation receipt")
	}
	call(409, "DELETE", path, f.dev, key, before["etag"].(string), nil)
	call(401, "GET", sessionPath, next, "", "", nil)
	call(200, "GET", sessionPath, f.other, "", "", nil)
	tx = start(302, callback)
	call(200, "GET", grants+"/"+tx, f.dev, "", "", nil)
	call(303, "POST", grants, f.dev, id(), header.Get("ETag"), object{"transactionId": tx, "choice": "approve"})
	form.Set("code", location().Query().Get("code"))
	f.sql("UPDATE desktop_grants SET code_expires_at=clock_timestamp() WHERE id=$1", tx)
	exchange(400, id())
}
