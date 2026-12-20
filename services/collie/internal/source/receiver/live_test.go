package receiver

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/intake"
)

// Exercise the standalone TLS process across a restart with two fresh databases.
func liveRelay(t *testing.T, s intake.Sync, a adapter) {
	root := os.Getenv("T13_RECEIVER_ROOT")
	if root == "" {
		t.Fatal("missing fixture")
	}
	dir := t.TempDir()
	binary, cert, key, config := filepath.Join(dir, "receiver"), filepath.Join(dir, "cert"), filepath.Join(dir, "key"), filepath.Join(dir, "routes")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/receiver")
	build.Dir = root
	must(build.Run())
	must(exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", key, "-out", cert).Run())
	must(os.WriteFile(config, []byte(`[{"Binding":"`+s.Binding+`","Provider":"gitlab","Endpoint":"https://test.invalid","Project":"7","Consumer":"worker","SecretRef":"ref","Secret":"synthetic","PullToken":"pull","OpsToken":"ops"}]`), 0600))
	ca := x509.NewCertPool()
	pem, e := os.ReadFile(cert)
	must(e)
	if !ca.AppendCertsFromPEM(pem) {
		t.Fatal("certificate")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := func() (string, func()) {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		must(e)
		addr := l.Addr().String()
		must(l.Close())
		cmd := exec.Command(binary)
		cmd.Dir = root
		cmd.Stderr = os.Stderr
		cmd.Env = []string{"DATABASE_URL=host=127.0.0.1 user=receiver_app dbname=receiver sslmode=disable port=" + os.Getenv("T13_RECEIVER_PORT"), "PGPASSWORD=" + os.Getenv("T13_RECEIVER_PASSWORD"), "RECEIVER_ROUTES=" + config, "TLS_CERT=" + cert, "TLS_KEY=" + key, "RECEIVER_ADDR=" + addr}
		must(cmd.Start())
		stop := func() {
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		}
		t.Cleanup(stop)
		origin := "https://" + addr
		for range 80 {
			if resp, e := client.Get(origin + "/readyz"); e == nil {
				resp.Body.Close()
				if resp.StatusCode == 200 {
					return origin, stop
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("startup")
		return "", nil
	}
	origin, stop := start()
	req, e := http.NewRequest("POST", origin+"/webhooks/gitlab/"+s.Binding, strings.NewReader(`{"object_kind":"issue","project":{"id":7},"object_attributes":{"id":101,"iid":1,"action":"open","updated_at":"`+a.h.OccurredAt.Format(time.RFC3339Nano)+`"}}`))
	must(e)
	req.Header.Set("X-Gitlab-Token", "synthetic")
	req.Header.Set("X-Gitlab-Event", "Issue Hook")
	req.Header.Set("X-Gitlab-Event-UUID", "live")
	resp, e := client.Do(req)
	must(e)
	var result map[string]string
	must(json.NewDecoder(resp.Body).Decode(&result))
	resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatal(resp.StatusCode)
	}
	stop()
	origin, _ = start()
	service := &http.Client{Transport: ServiceTransport{Origin: origin, Binding: s.Binding, Token: "pull", Base: tr}}
	must(Pull(t.Context(), s, a, service, origin))
	req, e = http.NewRequest("GET", origin+"/api/v1/connections/"+s.Binding+"/deliveries/"+result["resourceId"], nil)
	must(e)
	req.Header.Set("Authorization", "Bearer ops")
	resp, e = client.Do(req)
	must(e)
	defer resp.Body.Close()
	must(json.NewDecoder(resp.Body).Decode(&result))
	if result["state"] != "acked" {
		t.Fatal("missing ACK after restart")
	}
}
