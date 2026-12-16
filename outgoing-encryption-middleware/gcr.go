package outgoingencryptionmiddleware

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/beckn-one/beckn-onix/pkg/log"
)

// gcrTransport applies what a session in GCR mode (the workbench playing the gateway /
// Global Cache Repository) needs on a request going out to the NP:
//   - the signed Authorization header is also sent as X-Gateway-Authorization
//   - with use_gzip, the body is sent gzip compressed
//
// It runs as the last wrapper before the real transport, so the sign step has already
// signed the uncompressed body and the body is final (encrypted, when that is enabled).
// Sessions without the gcr_mode cookie pass through untouched.
type gcrTransport struct {
	base http.RoundTripper
}

func cookieIsTrue(req *http.Request, name string) bool {
	c, err := req.Cookie(name)
	return err == nil && c.Value == "true"
}

func (t *gcrTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !cookieIsTrue(req, "gcr_mode") {
		return t.base.RoundTrip(req)
	}
	ctx := req.Context()

	// A RoundTripper must not modify the caller's request.
	out := req.Clone(ctx)

	if auth := out.Header.Get("Authorization"); auth != "" {
		out.Header.Set("X-Gateway-Authorization", auth)
	} else {
		log.Warnf(ctx, "outgoing-encryption-middleware: gcr_mode=true but no Authorization header to copy to X-Gateway-Authorization")
	}

	if cookieIsTrue(req, "use_gzip") && out.Body != nil && out.Body != http.NoBody && out.Header.Get("Content-Encoding") == "" {
		body, err := io.ReadAll(out.Body)
		if err != nil {
			return nil, fmt.Errorf("outgoing-encryption-middleware: failed to read request body for gzip: %w", err)
		}
		out.Body.Close()

		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(body); err != nil {
			return nil, fmt.Errorf("outgoing-encryption-middleware: failed to gzip request body: %w", err)
		}
		if err := gz.Close(); err != nil {
			return nil, fmt.Errorf("outgoing-encryption-middleware: failed to gzip request body: %w", err)
		}
		compressed := buf.Bytes()

		out.Body = io.NopCloser(bytes.NewReader(compressed))
		out.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(compressed)), nil
		}
		out.ContentLength = int64(len(compressed))
		out.Header.Set("Content-Length", strconv.Itoa(len(compressed)))
		out.Header.Set("Content-Encoding", "gzip")
		log.Infof(ctx, "outgoing-encryption-middleware: gcr_mode + use_gzip, body gzipped (%d -> %d bytes)", len(body), len(compressed))
	}

	return t.base.RoundTrip(out)
}
