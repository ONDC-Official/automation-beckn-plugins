package encryptionmiddleware

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// maxDecodedBodyBytes caps a decompressed request body, against decompression bombs.
const maxDecodedBodyBytes = 20 << 20

// decodeGzipBody replaces a Content-Encoding: gzip request body with its decompressed
// bytes, so everything downstream (decryption, signature validation, the steps) sees the
// plain body. Other requests are left untouched. On failure it returns the HTTP status
// to reply with.
func decodeGzipBody(r *http.Request) (int, error) {
	encoding := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	if encoding != "gzip" && encoding != "x-gzip" {
		return 0, nil
	}
	if r.Body == nil || r.Body == http.NoBody {
		return 0, nil
	}
	defer r.Body.Close()

	gz, err := gzip.NewReader(r.Body)
	if err != nil {
		return http.StatusBadRequest, err
	}
	defer gz.Close()

	decoded, err := io.ReadAll(io.LimitReader(gz, maxDecodedBodyBytes+1))
	if err != nil {
		return http.StatusBadRequest, err
	}
	if len(decoded) > maxDecodedBodyBytes {
		return http.StatusRequestEntityTooLarge, fmt.Errorf("decompressed body exceeds %d bytes", maxDecodedBodyBytes)
	}

	r.Body = io.NopCloser(bytes.NewReader(decoded))
	r.ContentLength = int64(len(decoded))
	r.Header.Del("Content-Encoding")
	r.Header.Set("Content-Length", strconv.Itoa(len(decoded)))
	return 0, nil
}
