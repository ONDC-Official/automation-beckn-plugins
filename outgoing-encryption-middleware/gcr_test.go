package outgoingencryptionmiddleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

const searchBody = `{"context":{"action":"search","domain":"ONDC:RET10"},"message":{"intent":{}}}`
const authValue = `Signature keyId="wb.example.com|k1|ed25519",signature="abc"`

type received struct {
	header http.Header
	body   []byte
	length int64
}

// send posts searchBody through the real wrapper chain (encryption transport -> gcr
// transport -> network) with the given session cookies and returns what the NP received.
func send(t *testing.T, cookies map[string]string) received {
	t.Helper()
	var got received
	np := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.header = r.Header.Clone()
		got.body, _ = io.ReadAll(r.Body)
		got.length = r.ContentLength
	}))
	defer np.Close()

	req, err := http.NewRequest(http.MethodPost, np.URL+"/search", strings.NewReader(searchBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authValue)
	for k, v := range cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}

	client := &http.Client{Transport: (&OutgoingEncryptionWrapper{}).Wrap(http.DefaultTransport)}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// The caller's request is left as it was.
	if req.Header.Get("X-Gateway-Authorization") != "" || req.Header.Get("Content-Encoding") != "" {
		t.Errorf("caller's request was modified: %v", req.Header)
	}
	return got
}

func TestGatewayAuthorizationHeader(t *testing.T) {
	got := send(t, map[string]string{"gcr_mode": "true", "encryption_validation": "false"})
	if h := got.header.Get("X-Gateway-Authorization"); h != authValue {
		t.Errorf("X-Gateway-Authorization = %q, want the Authorization value", h)
	}
	if h := got.header.Get("Authorization"); h != authValue {
		t.Errorf("Authorization = %q, want it kept", h)
	}
	if string(got.body) != searchBody || got.header.Get("Content-Encoding") != "" {
		t.Errorf("body must be untouched without use_gzip: encoding=%q body=%s", got.header.Get("Content-Encoding"), got.body)
	}

	for _, cookies := range []map[string]string{
		{"gcr_mode": "false"},
		{},
		{"encryption_validation": "false", "use_gzip": "true"},
	} {
		got := send(t, cookies)
		if h := got.header.Get("X-Gateway-Authorization"); h != "" {
			t.Errorf("cookies %v: unexpected X-Gateway-Authorization %q", cookies, h)
		}
	}
}

func TestGzipOutgoingBody(t *testing.T) {
	got := send(t, map[string]string{"gcr_mode": "true", "use_gzip": "true"})
	if enc := got.header.Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", enc)
	}
	if got.length != int64(len(got.body)) {
		t.Errorf("Content-Length = %d, body is %d bytes", got.length, len(got.body))
	}
	gz, err := gzip.NewReader(bytes.NewReader(got.body))
	if err != nil {
		t.Fatalf("body is not gzip: %v", err)
	}
	plain, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != searchBody {
		t.Errorf("decompressed body = %s, want the signed body", plain)
	}
	if h := got.header.Get("X-Gateway-Authorization"); h != authValue {
		t.Errorf("X-Gateway-Authorization = %q", h)
	}

	// use_gzip alone, or gcr_mode alone, leaves the body as it is.
	for _, cookies := range []map[string]string{
		{"use_gzip": "true"},
		{"gcr_mode": "false", "use_gzip": "true"},
		{"gcr_mode": "true", "use_gzip": "false"},
		{"gcr_mode": "true"},
	} {
		got := send(t, cookies)
		if got.header.Get("Content-Encoding") != "" || string(got.body) != searchBody {
			t.Errorf("cookies %v: body changed: encoding=%q body=%q", cookies, got.header.Get("Content-Encoding"), got.body)
		}
	}
}

func TestGzipGetBodyReplays(t *testing.T) {
	var out *http.Request
	rt := &gcrTransport{base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		out = r
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	req, _ := http.NewRequest(http.MethodPost, "http://np.example.com/search", strings.NewReader(searchBody))
	req.AddCookie(&http.Cookie{Name: "gcr_mode", Value: "true"})
	req.AddCookie(&http.Cookie{Name: "use_gzip", Value: "true"})
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	first, _ := io.ReadAll(out.Body)
	again, err := out.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := io.ReadAll(again)
	if len(first) == 0 || !bytes.Equal(first, second) {
		t.Errorf("GetBody does not replay the gzipped body")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The caller module forwards through httputil.ReverseProxy with the wrapped transport
// (beckn-onix stdHandler.proxy), after the steps set the cookies and the Authorization
// header on the inbound request.
func TestGcrThroughReverseProxy(t *testing.T) {
	var got received
	np := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.header = r.Header.Clone()
		got.body, _ = io.ReadAll(r.Body)
		got.length = r.ContentLength
	}))
	defer np.Close()
	target, _ := url.Parse(np.URL + "/search")

	proxy := &httputil.ReverseProxy{
		Director:  func(req *http.Request) { req.URL = target; req.Host = target.Host },
		Transport: (&OutgoingEncryptionWrapper{}).Wrap(http.DefaultTransport),
	}
	workbench := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "gcr_mode", Value: "true"})
		r.AddCookie(&http.Cookie{Name: "use_gzip", Value: "true"})
		r.Header.Set("Authorization", authValue)
		proxy.ServeHTTP(w, r)
	}))
	defer workbench.Close()

	resp, err := http.Post(workbench.URL+"/mock/search", "application/json", strings.NewReader(searchBody))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}

	if got.header.Get("X-Gateway-Authorization") != authValue || got.header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("headers at NP: %v", got.header)
	}
	if got.length != int64(len(got.body)) {
		t.Errorf("Content-Length = %d, body is %d bytes", got.length, len(got.body))
	}
	gz, err := gzip.NewReader(bytes.NewReader(got.body))
	if err != nil {
		t.Fatalf("body is not gzip: %v", err)
	}
	plain, _ := io.ReadAll(gz)
	if string(plain) != searchBody {
		t.Errorf("decompressed body = %s", plain)
	}
}
