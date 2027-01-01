package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func registerDesktop(add routes) {
	add("GET /oauth/authorize", "authorizeDesktop", authorizeDesktop)
	add("POST /oauth/token", "exchangeDesktopCode", exchangeDesktopCode)
	add("GET /api/v2/auth/desktop/grants/{transactionId}", "readDesktopGrant", readDesktopGrant)
	add("POST /api/v2/auth/desktop/grants", "decideDesktopGrant", decideDesktopGrant)
	add("GET /api/v2/auth/devices", "listDevices", listDevices)
	add("DELETE /api/v2/auth/devices/{deviceSessionId}", "revokeDevice", revokeDevice)
}

const desktopClient = "duke-desktop"
const desktopName = "Duke Desktop"
const desktopCookie = "desktop_transaction"

var desktopCallback = regexp.MustCompile(`^http://(127\.0\.0\.1|\[::1\]):([1-9][0-9]{0,4})/duke/callback$`)
var desktopVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
var desktopChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// The gateway preserves Host. Never derive an issuer or redirect from proxy headers.
func configuredDesktopIssuer() (string, bool) {
	issuer := os.Getenv("AIREDALE_DESKTOP_ISSUER")
	u, err := url.Parse(issuer)
	return issuer, err == nil && u.Scheme == "https" && u.Hostname() != "" && issuer == "https://"+u.Host
}
func desktopIssuer(q *request) string {
	issuer, ok := configuredDesktopIssuer()
	require(ok, 503)
	require(strings.EqualFold(q.r.Host, strings.TrimPrefix(issuer, "https://")), 400)
	return issuer
}

func authorizeDesktop(q *request) {
	v := q.query
	require(len(v) == 7 && len(q.r.Header.Values("Authorization")) == 0, 400)
	for _, values := range v {
		require(len(values) == 1, 400)
	}
	require(v.Get("client_id") == desktopClient && v.Get("response_type") == "code" && v.Get("scope") == "duke.session", 400)
	require(v.Get("code_challenge_method") == "S256" && desktopChallenge.MatchString(v.Get("code_challenge")), 400)
	state := v.Get("state")
	require(utf8.ValidString(state) && strings.TrimSpace(state) != "" && utf8.RuneCountInString(state) <= 4000 && !strings.ContainsRune(state, 0), 400)
	redirect := v.Get("redirect_uri")
	m := desktopCallback.FindStringSubmatch(redirect)
	require(m != nil, 400)
	port, err := strconv.Atoi(m[2])
	require(err == nil && port <= 65535, 400)
	issuer := desktopIssuer(q)
	browser, transactionID := token(), id()
	proof := digest(browser)
	q.exec("SELECT set_config('app.desktop_browser',$1,true)", proof)
	q.exec(`INSERT INTO desktop_grants(id,issuer,browser_digest,redirect_uri,state,challenge,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,clock_timestamp()+interval '5 minutes')`, transactionID, issuer, proof, redirect, state, v.Get("code_challenge"))
	q.cookie = &http.Cookie{Name: desktopCookie, Value: browser, Path: "/api/v2/auth/desktop/grants", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 300}
	q.status = 302
	q.location = issuer + "/desktop/authorize?transactionId=" + transactionID
}

type desktopGrant struct {
	redirect, state string
}

func browserGrant(q *request, transactionID string, decide bool) desktopGrant {
	require(len(q.query) == 0 && uuid7.MatchString(transactionID), 400)
	issuer := desktopIssuer(q)
	origin, site := q.r.Header.Values("Origin"), q.r.Header.Values("Sec-Fetch-Site")
	require(len(site) == 0 || len(site) == 1 && site[0] == "same-origin", 403)
	require(len(origin) == 1 && origin[0] == issuer || !decide && len(origin) == 0 && len(site) == 1, 403)
	cookies := q.r.CookiesNamed(desktopCookie)
	require(len(cookies) == 1 && len(cookies[0].Value) == 64, 403)
	q.authenticate()
	var account, client string
	check(q.row("SELECT u.display_name,c.client_type FROM credentials c JOIN users u ON u.id=c.user_id WHERE c.id=$1", q.session).Scan(&account, &client))
	require(client == "web", 403)
	proof := digest(cookies[0].Value)
	q.exec("SELECT set_config('app.desktop_browser',$1,true)", proof)
	var g desktopGrant
	var expires time.Time
	var used bool
	check(q.row(`SELECT redirect_uri,state,expires_at,decision IS NOT NULL FROM desktop_grants
 WHERE id=$1 AND issuer=$2 AND browser_digest=$3 AND expires_at>clock_timestamp() FOR UPDATE`, transactionID, issuer, proof).Scan(&g.redirect, &g.state, &expires, &used))
	if decide {
		require(!used, 409)
	}
	require(!used, 404)
	q.output = object{"transactionId": transactionID, "issuer": issuer, "account": account, "deviceName": desktopName, "clientId": desktopClient, "scope": "duke.session", "expiresAt": expires}
	q.tag(q.session, proof, q.output)
	return g
}

func readDesktopGrant(q *request) {
	browserGrant(q, strings.ToLower(q.r.PathValue("transactionId")), false)
}

func decideDesktopGrant(q *request) {
	fields(q.input, "transactionId choice", "")
	transactionID := strings.ToLower(q.input["transactionId"].(string))
	choice := q.input["choice"].(string)
	choices([]string{choice}, "approve deny")
	g := browserGrant(q, transactionID, true)
	q.precondition()
	args := url.Values{"state": {g.state}, "iss": {q.output["issuer"].(string)}}
	var codeDigest any
	if choice == "approve" {
		code := token()
		args.Set("code", code)
		codeDigest = digest(code)
	} else {
		args.Set("error", "access_denied")
	}
	var saved string
	check(q.row(`UPDATE desktop_grants SET decision=$2,user_id=$3,browser_session_id=$4,decision_key=$5,
 code_digest=$6,code_expires_at=CASE WHEN $2='approve' THEN clock_timestamp()+interval '60 seconds' END
 WHERE id=$1 AND decision IS NULL AND expires_at>clock_timestamp() RETURNING id`, transactionID, choice, q.user, q.session, hash(transactionID, q.key), codeDigest).Scan(&saved))
	q.systemAudit(q.user, transactionID)
	q.output = nil
	q.status = 303
	q.location = g.redirect + "?" + args.Encode()
}

func (q *request) requireDesktopGrant(valid bool) {
	if !valid {
		q.oauthError = "invalid_grant"
		require(false, 400)
	}
}

func exchangeDesktopCode(q *request) {
	require(len(q.query) == 0 && len(q.r.Header.Values("Authorization")) == 0 && q.match == "", 400)
	fields(q.input, "grant_type client_id code redirect_uri code_verifier", "")
	require(q.input["grant_type"] == "authorization_code" && q.input["client_id"] == desktopClient, 400)
	verifier := q.input["code_verifier"].(string)
	q.requireDesktopGrant(desktopVerifier.MatchString(verifier) && len(q.input["code"].(string)) == 64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	proof := digest(q.input["code"].(string))
	issuer := desktopIssuer(q)
	q.exec("SELECT set_config('app.desktop_code',$1,true)", proof)
	var transactionID, browserID string
	err := q.row(`SELECT id,user_id,browser_session_id FROM desktop_grants
 WHERE code_digest=$1 AND issuer=$2 AND redirect_uri=$3 AND challenge=$4 AND decision='approve'
 AND exchanged_at IS NULL AND code_expires_at>clock_timestamp() FOR UPDATE`, proof, issuer, q.input["redirect_uri"], challenge).Scan(&transactionID, &q.user, &browserID)
	q.requireDesktopGrant(!errors.Is(err, pgx.ErrNoRows))
	check(err)
	q.scope(q.user)
	// Password resets, browser logout and account disablement also fence pending codes.
	var authenticatedAt time.Time
	err = q.row(`SELECT root.created_at FROM credentials c JOIN users u ON u.id=c.user_id
 JOIN credentials root ON root.id=coalesce(c.device_session_id,c.id)
 WHERE c.id=$1 AND c.user_id=$2 AND c.kind='session' AND c.client_type='web' AND c.revoked_at IS NULL
 AND c.expires_at>clock_timestamp() AND u.kind='human' AND u.disabled_at IS NULL FOR SHARE OF c,u`, browserID, q.user).Scan(&authenticatedAt)
	q.requireDesktopGrant(!errors.Is(err, pgx.ErrNoRows))
	check(err)
	var live bool
	err = q.row(`UPDATE desktop_grants SET exchanged_at=clock_timestamp(),exchange_key=$2
 WHERE id=$1 AND exchanged_at IS NULL AND code_expires_at>clock_timestamp() RETURNING true`, transactionID, hash(transactionID, q.key)).Scan(&live)
	q.requireDesktopGrant(!errors.Is(err, pgx.ErrNoRows))
	check(err)
	raw, device := token(), id()
	const lifetime = 3600
	q.exec(`INSERT INTO credentials(id,user_id,kind,digest,client_type,expires_at,desktop_authenticated_at)
 VALUES($1,$2,'session',$3,'desktop',clock_timestamp()+$4*interval '1 second',$5)`, device, q.user, digest(raw), lifetime, authenticatedAt)
	q.systemAudit(q.user, device)
	q.output = object{"access_token": raw, "token_type": "Bearer", "expires_in": lifetime}
}
