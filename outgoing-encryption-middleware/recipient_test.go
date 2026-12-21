package outgoingencryptionmiddleware

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	cryptoutil "github.com/ONDC-Official/automation-beckn-plugins/pkg/crypto_util"
)

// fakeKeys plays the registry: subscriber ID -> encr_public_key, and the workbench's own
// encryption private key.
type fakeKeys struct {
	priv   string
	pubs   map[string]string
	looked []string
}

func (f *fakeKeys) LookupNPKeysByDomain(_ context.Context, subscriberID, _ string) (string, string, error) {
	f.looked = append(f.looked, subscriberID)
	pub, ok := f.pubs[subscriberID]
	if !ok {
		return "", "", fmt.Errorf("%s is not in the registry", subscriberID)
	}
	return "", pub, nil
}

func (f *fakeKeys) GetEncrPrivateKey() string { return f.priv }

func keyPair(t *testing.T) cryptoutil.KeyPair {
	t.Helper()
	kp, err := cryptoutil.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return kp
}

// The body must be encrypted for the NP the request is addressed to, so that NP can
// decrypt it with its own private key and the workbench's public key.
func TestEncryptsForRecipient(t *testing.T) {
	wb, bap, bpp := keyPair(t), keyPair(t), keyPair(t)

	for _, tc := range []struct {
		name      string
		body      string
		recipient string
		recvKey   cryptoutil.KeyPair
	}{
		{
			name:      "callback to the buyer app",
			body:      `{"context":{"domain":"ONDC:RETeB2B","action":"on_select","bap_id":"buyer.example.com","bpp_id":"workbench.example.com"},"message":{}}`,
			recipient: "buyer.example.com",
			recvKey:   bap,
		},
		{
			name:      "request to the seller app",
			body:      `{"context":{"domain":"ONDC:RETeB2B","action":"select","bap_id":"workbench.example.com","bpp_id":"seller.example.com"},"message":{}}`,
			recipient: "seller.example.com",
			recvKey:   bpp,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys := &fakeKeys{priv: wb.PrivateKey, pubs: map[string]string{
				"workbench.example.com": wb.PublicKey,
				"buyer.example.com":     bap.PublicKey,
				"seller.example.com":    bpp.PublicKey,
			}}
			sent := roundTrip(t, keys, tc.body)

			if len(keys.looked) != 1 || keys.looked[0] != tc.recipient {
				t.Errorf("looked up %v, want [%s]", keys.looked, tc.recipient)
			}
			shared, err := cryptoutil.GenerateSharedKey(tc.recvKey.PrivateKey, wb.PublicKey)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := cryptoutil.DecryptData(shared, string(sent))
			if err != nil {
				t.Fatalf("%s cannot decrypt the body: %v", tc.recipient, err)
			}
			if plain != tc.body {
				t.Errorf("decrypted body = %s, want %s", plain, tc.body)
			}
		})
	}
}

// A search without bpp_id has no single recipient, so it goes out as it is.
func TestSearchWithoutBppSkipsEncryption(t *testing.T) {
	wb := keyPair(t)
	keys := &fakeKeys{priv: wb.PrivateKey, pubs: map[string]string{"workbench.example.com": wb.PublicKey}}
	body := `{"context":{"domain":"ONDC:RETeB2B","action":"search","bap_id":"workbench.example.com"},"message":{}}`

	if sent := roundTrip(t, keys, body); string(sent) != body {
		t.Errorf("body = %s, want it unencrypted", sent)
	}
	if len(keys.looked) != 0 {
		t.Errorf("looked up %v, want no lookup", keys.looked)
	}
}

// roundTrip sends body through the encryption transport with encryption_validation on and
// returns the body that left the workbench.
func roundTrip(t *testing.T, keys encryptionKeys, body string) []byte {
	t.Helper()
	var sent []byte
	rt := &OutgoingEncryptionTransport{
		keyMgr: keys,
		base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			sent, _ = io.ReadAll(r.Body)
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}),
	}
	req, _ := http.NewRequest(http.MethodPost, "http://np.example.com/ondc", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "encryption_validation", Value: "true"})
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	return sent
}
