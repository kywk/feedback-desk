package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

const dukeAddr = "127.0.0.1:19443"

// Run only inside the isolated database container created by duke-live.sh.
func TestDukeLivePostgres(t *testing.T) {
	if os.Getenv("DUKE_LIVE") != "1" {
		t.Skip("requires duke-live.sh")
	}
	const issuer = "https://" + dukeAddr
	t.Setenv("AIREDALE_DESKTOP_ISSUER", issuer)
	f := newSDLCFixture(t)
	result := f.submit(f.add("Duke 合成成果"))["current"].(object)
	visit := result["visit"].(object)["visitId"]
	var artifact, org string
	if err := f.owner.QueryRow(t.Context(), "SELECT id,organization_id FROM review_artifacts WHERE visit_id=$1", visit).Scan(&artifact, &org); err != nil {
		t.Fatal(err)
	}

	card := f.add("Duke 待回答")
	help := object{"background": "合成整合測試", "question": "是否採用合成範例？", "suggestion": "採用", "options": []string{}, "evidenceIds": []string{}, "impact": "範例內容", "waitingItemIds": []string{}}
	f.decisionAct(card, 200, object{"action": "help", "help": help})
	view := f.decisionAct(card, 200, object{"action": "assign", "assignee": object{"type": "person", "id": f.user}})["item"].(object)
	current := view["current"].(object)

	// newSDLCFixture keeps the original random password private.
	password := token()
	f.sql("UPDATE users SET password_hash=$2 WHERE id=$1", f.user, passwordHash(password, token()))
	expires := time.Now().Add(4 * time.Hour)
	seed, err := json.MarshalIndent(object{
		"issuer": issuer, "expiresAt": expires.UTC(), "login": "dev", "password": password, "userId": f.user,
		"organizationId": org, "workspaceId": f.ws, "otherWorkspaceId": f.ws2, "ticketId": f.tid, "otherTicketId": f.tid2,
		"answerWorkItemId": current["workItemId"], "answerVisitId": current["visit"].(object)["visitId"], "decisionId": pendingRef(view)["decisionId"],
		"resultWorkItemId": result["workItemId"], "resultVisitId": visit, "artifactId": artifact, "artifactRevision": 1,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cert := dukeCertificate(t, expires)
	listener, err := net.Listen("tcp4", dukeAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := &http.Server{Handler: f.h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	defer server.Close()
	if err := os.WriteFile("/fixtures/seed.json", seed, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	select {
	case err := <-done:
		t.Fatal(err)
	case <-time.After(time.Until(expires)):
	}
}

// Only the trust anchor leaves memory. Each run gets a fresh key.
func dukeCertificate(t *testing.T, expires time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "Duke local fixture"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: expires, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("/fixtures/ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
