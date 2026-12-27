package retention

import (
	"context"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

var uuid7 = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

var storage = &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// A delete marker is not physical removal. Refuse versioned and suspended
// buckets, redirects, unexpected keys and ambiguous verification responses.
func (c Candidate) Remove(ctx context.Context, ws string) bool {
	endpoint, err := url.Parse(os.Getenv("AIREDALE_S3_ENDPOINT"))
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		!(endpoint.Scheme == "https" || endpoint.Scheme == "http" && endpoint.Hostname() == "127.0.0.1") {
		return false
	}
	creds := aws.Credentials{AccessKeyID: os.Getenv("AIREDALE_S3_ACCESS_KEY"), SecretAccessKey: os.Getenv("AIREDALE_S3_SECRET_KEY")}
	region := os.Getenv("AIREDALE_S3_REGION")
	if !uuid7.MatchString(ws) || !uuid7.MatchString(c.ObjectID) || strings.Contains(c.Bucket, "/") || c.Bucket == "." || c.Bucket == ".." || !creds.HasKeys() || region == "" || c.Bucket == "" || c.Bucket != os.Getenv("AIREDALE_S3_BUCKET") || c.Key != ws+"/"+c.ObjectID {
		return false
	}
	call := func(method string, u *url.URL, status int, body any) bool {
		req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
		if err != nil {
			return false
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(nil))
		req.Header.Set("X-Amz-Content-Sha256", sum)
		if v4.NewSigner().SignHTTP(ctx, creds, req, sum, "s3", region, time.Now().UTC(), func(o *v4.SignerOptions) { o.DisableURIPathEscaping = true }) != nil {
			return false
		}
		res, err := storage.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		if res.StatusCode != status || res.Header.Get("X-Amz-Delete-Marker") != "" || res.Header.Get("X-Amz-Version-Id") != "" {
			return false
		}
		return body == nil || xml.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(body) == nil
	}
	var config struct {
		XMLName xml.Name `xml:"VersioningConfiguration"`
		Status  string
	}
	bucket := endpoint.JoinPath(c.Bucket)
	bucket.RawQuery = "versioning="
	obj := endpoint.JoinPath(c.Bucket, c.Key)
	return call("GET", bucket, 200, &config) && config.Status == "" && call("DELETE", obj, 204, nil) && call("HEAD", obj, 404, nil)
}
