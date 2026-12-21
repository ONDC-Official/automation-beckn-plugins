package encryptionmiddleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const searchBody = `{"context":{"action":"search"},"message":{}}`

func gzipped(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve runs the request through the middleware and returns the response plus what the
// next handler saw (nil body when it was not reached).
func serve(r *http.Request) (*httptest.ResponseRecorder, []byte, *http.Request) {
	var seenBody []byte
	var seen *http.Request
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		seenBody, _ = io.ReadAll(r.Body)
	})
	rec := httptest.NewRecorder()
	(&EncryptionMiddleware{}).handler(next).ServeHTTP(rec, r)
	return rec, seenBody, seen
}

func TestGzipRequestBodyIsDecoded(t *testing.T) {
	for _, encoding := range []string{"gzip", "GZIP", "x-gzip"} {
		r := httptest.NewRequest(http.MethodPost, "/search", bytes.NewReader(gzipped(t, []byte(searchBody))))
		r.Header.Set("Content-Encoding", encoding)
		rec, body, seen := serve(r)
		if seen == nil {
			t.Fatalf("%s: next handler not reached, status %d", encoding, rec.Code)
		}
		if string(body) != searchBody {
			t.Errorf("%s: body = %q, want the decompressed JSON", encoding, body)
		}
		if seen.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: Content-Encoding still set", encoding)
		}
		if seen.ContentLength != int64(len(searchBody)) {
			t.Errorf("%s: ContentLength = %d, want %d", encoding, seen.ContentLength, len(searchBody))
		}
	}
}

func TestPlainRequestBodyIsUntouched(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/search", bytes.NewReader([]byte(searchBody)))
	_, body, seen := serve(r)
	if seen == nil || string(body) != searchBody {
		t.Errorf("plain body changed: %q", body)
	}
}

func TestInvalidGzipRequestBodyIsRejected(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/search", bytes.NewReader([]byte(searchBody)))
	r.Header.Set("Content-Encoding", "gzip")
	rec, _, seen := serve(r)
	if seen != nil || rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, reached next = %v; want 400 and not reached", rec.Code, seen != nil)
	}
}

func TestGzipBombIsRejected(t *testing.T) {
	bomb := gzipped(t, make([]byte, maxDecodedBodyBytes+1))
	r := httptest.NewRequest(http.MethodPost, "/search", bytes.NewReader(bomb))
	r.Header.Set("Content-Encoding", "gzip")
	rec, _, seen := serve(r)
	if seen != nil || rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, reached next = %v; want 413 and not reached", rec.Code, seen != nil)
	}
	// the NP is told why, not that the gzip is invalid
	if body := rec.Body.String(); !strings.Contains(body, "too large") {
		t.Errorf("body = %q, want it to say the body is too large", body)
	}
}
