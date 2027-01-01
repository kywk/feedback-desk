package api

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (q *request) validateDukeHeaders() {
	r := q.r
	for _, key := range []string{"deviceSessionId", "transactionId", "annotationId", "artifactId"} {
		if value := r.PathValue(key); value != "" {
			require(uuid7.MatchString(value), 400)
			r.SetPathValue(key, strings.ToLower(value))
		}
	}
	if value := r.PathValue("revision"); value != "" {
		n, e := strconv.ParseUint(value, 10, 63)
		require(e == nil && n > 0, 400)
	}
	for _, name := range []string{"Range", "Last-Event-ID", "If-None-Match", "Content-Type"} {
		require(len(r.Header.Values(name)) <= 1, 400)
	}
	if value := r.Header.Get("If-None-Match"); value != "" {
		require(q.op == "listAnnotations" && strongTag.MatchString(value), 400)
	}
	if q.op == "listArtifacts" {
		require(uuid7.MatchString(r.URL.Query().Get("visitId")), 400)
	}
	if q.op == "authorizeDesktop" || q.op == "exchangeDesktopCode" {
		require(len(r.Header.Values("Authorization")) == 0, 400)
	}
}

func (q *request) dukeQuery(k, v string) bool {
	require(utf8.ValidString(v) && !strings.ContainsRune(v, 0), 400)
	switch q.op {
	case "authorizeDesktop":
		switch k {
		case "response_type", "client_id", "redirect_uri", "state", "code_challenge", "code_challenge_method", "scope":
			return true
		}
		require(false, 400)
	case "readWorkItemThread":
		if k == "before" {
			return true
		}
		if k == "limit" {
			n, e := strconv.Atoi(v)
			require(e == nil && n >= 1 && n <= 100, 400)
			q.limit = n
			return true
		}
	case "listArtifacts":
		if k == "visitId" {
			return true
		}
	case "listAnnotations":
		_, e := strconv.ParseUint(v, 10, 63)
		require(k == "since" && e == nil, 400)
		return true
	}
	return false
}

func (q *request) parseExchange(b []byte) {
	t, _, e := mime.ParseMediaType(q.r.Header.Get("Content-Type"))
	require(e == nil && t == "application/x-www-form-urlencoded", 400)
	form, e := url.ParseQuery(string(b))
	require(e == nil && len(form) == 5, 400)
	q.input = object{}
	for _, key := range []string{"client_id", "code", "code_verifier", "grant_type", "redirect_uri"} {
		v := form[key]
		require(len(v) == 1 && utf8.ValidString(v[0]) && strings.TrimSpace(v[0]) != "" && !strings.ContainsRune(v[0], 0), 400)
		q.input[key] = v[0]
	}
}

func (q *request) writeDuke(w http.ResponseWriter, err error) bool {
	h := w.Header()
	if q.op == "authorizeDesktop" || q.op == "exchangeDesktopCode" {
		h.Set("Pragma", "no-cache")
		if err != nil {
			code := "invalid_request"
			switch q.status {
			case 429, 503:
				code = "temporarily_unavailable"
			case 401, 403, 404, 409, 422:
				code = "invalid_grant"
				q.status = 400
			}
			if q.oauthError != "" {
				code = q.oauthError
			}
			q.output = object{"error": code}
		}
	}
	if err != nil {
		if q.op == "importAnnotations" && q.status == 400 {
			q.output["index"] = q.importIndex
		}
		return false
	}
	switch q.op {
	case "authorizeDesktop", "decideDesktopGrant":
		if q.op == "decideDesktopGrant" && q.r.Header.Get("Accept") == "application/json" {
			h.Set("Referrer-Policy", "no-referrer")
			q.status = 200
			q.output = object{"redirectUri": q.location}
			return false
		}
		h.Set("Location", q.location)
		h.Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(q.status)
	case "streamMyEvents":
		h.Set("X-Accel-Buffering", "no")
		h.Set("Content-Type", "text/event-stream")
		w.WriteHeader(q.status)
		w.Write(q.stream)
	case "readArtifactContent":
		q.writeArtifact(w)
	default:
		return false
	}
	return true
}

func (q *request) writeArtifact(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", "attachment")
	h.Set("X-Content-Type-Options", "nosniff")
	size := int64(len(q.binary))
	total := strconv.FormatInt(size, 10)
	data := q.binary
	if value := q.r.Header.Get("Range"); value != "" {
		spec, ok := strings.CutPrefix(value, "bytes=")
		first, last, found := strings.Cut(spec, "-")
		lo, e := strconv.ParseUint(first, 10, 63)
		hi := uint64(size) - 1
		var endErr error
		if last != "" {
			hi, endErr = strconv.ParseUint(last, 10, 63)
		}
		if !ok || !found || e != nil || endErr != nil || lo >= uint64(size) || hi < lo {
			h.Set("Content-Range", "bytes */"+total)
			h.Set("Content-Type", "application/json")
			h.Del("Content-Disposition")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			json.NewEncoder(w).Encode(object{"requestId": q.trace, "code": "range_not_satisfiable", "message": http.StatusText(416)})
			return
		}
		hi = min(hi, uint64(size)-1)
		data = data[lo : hi+1]
		h.Set("Content-Range", "bytes "+strconv.FormatUint(lo, 10)+"-"+strconv.FormatUint(hi, 10)+"/"+total)
		q.status = http.StatusPartialContent
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(q.status)
	w.Write(data)
}
