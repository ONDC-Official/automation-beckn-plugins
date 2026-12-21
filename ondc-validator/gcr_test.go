package ondcvalidator

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/beckn-one/beckn-onix/pkg/model"

	"validationpkg"
	"validationpkg/validationutils"
)

// Buyer-app calls of the GCR flows for ONDC:RET10 1.2.5, the domain the validationpkg
// these tests build against was generated for.
const (
	gcrContext    = `"domain":"ONDC:RET10","country":"IND","core_version":"1.2.5","bap_id":"buyer.example.com","bap_uri":"https://buyer.example.com","bpp_id":"gcr.example.com","bpp_uri":"https://gcr.example.com","transaction_id":"8c7a5d2e-3f1b-4b9a-9e6d-2a4c5b7d9e01","message_id":"1f2e3d4c-5b6a-4978-8a9b-0c1d2e3f4a5b","timestamp":"2026-01-01T00:00:00.000Z","ttl":"PT30S"`
	payment       = `"payment":{"@ondc/org/buyer_app_finder_fee_type":"percent","@ondc/org/buyer_app_finder_fee_amount":"3"}`
	bapTerms      = `{"code":"bap_terms","list":[{"code":"static_terms","value":" https://github.com/ONDC-Official/NP-Static-Terms/buyerNP_BNP/0.9/tc.pdf"},{"code":"static_terms_new","value":"https://github.com/ONDC-Official/NP-Static-Terms/buyerNP_BNP/1.0/tc.pdf"},{"code":"effective_date","value":"2025-02-01T00:00:00.000Z"}]}`
	providerError = `{"type":"PROVIDER-ERROR","code":"90003","message":"Provider has no locations","path":"message.catalog.bpp/providers[?(@.id=='P2')]"}`
)

func gcrSearch(city, tags string) []byte {
	return []byte(`{"context":{"action":"search",` + city + gcrContext + `},"message":{"intent":{` + payment + `,"tags":[` + tags + `]}}}`)
}

// The search with message.intent.provider set to provider (a JSON object).
func withProvider(search []byte, provider string) []byte {
	return []byte(strings.Replace(string(search), `"intent":{`, `"intent":{"provider":`+provider+`,`, 1))
}

func gcrRejection(message string) []byte {
	return []byte(`{"context":{"action":"catalog_rejection","city":"std:080",` + gcrContext + `},"message":{` + message + `}}`)
}

func stepContext(cookies map[string]string) context.Context {
	r, _ := http.NewRequest(http.MethodPost, "http://localhost/seller/search", nil)
	for name, value := range cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return &model.StepContext{Context: context.Background(), Request: r}
}

func validate(t *testing.T, ctx context.Context, endpoint string, payload []byte) error {
	t.Helper()
	v, _, err := New(context.Background(), newMemoryCache(), &Config{})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("http://localhost/seller/" + endpoint)
	return v.ValidatePayload(ctx, u, payload)
}

var (
	gcrSession   = map[string]string{"gcr_mode": "true"}
	plainSession = map[string]string{"gcr_mode": "false", "usecase_id": "GROCERY"}
)

// The buyer-app calls of the GCR cases pass L1 in a GCR session. Outside one, RET10's own
// rules reject what GCR adds to a search; catalog_rejection is RET10's own either way.
func TestGcrBuyerCallsPassL1(t *testing.T) {
	cases := []struct {
		name          string
		endpoint      string
		payload       []byte
		retailAccepts bool
	}{
		{"B6 catalog_full auto", "search", gcrSearch(`"city":"std:080",`, bapTerms+`,{"code":"catalog_full","list":[{"code":"auto","value":"false"}]}`), false},
		{"B10 feature discovery", "search", gcrSearch("", `{"code":"bap_features","list":[{"code":"003","value":"yes"}]}`), false},
		{"B4 provider error", "catalog_rejection", gcrRejection(`"errors":[` + providerError + `]`), true},
	}
	for _, c := range cases {
		if err := validate(t, stepContext(gcrSession), c.endpoint, c.payload); err != nil {
			t.Errorf("%s: GCR session: %v", c.name, err)
		}
		err := validate(t, stepContext(plainSession), c.endpoint, c.payload)
		if c.retailAccepts && err != nil {
			t.Errorf("%s: RET10's L1 outside a GCR session: %v", c.name, err)
		}
		if !c.retailAccepts && err == nil {
			t.Errorf("%s: outside a GCR session RET10's L1 should reject it", c.name)
		}
	}
	// The stand-in for the NP in workbench-to-workbench testing is a GCR session too.
	if err := validate(t, stepContext(map[string]string{"usecase_id": "GCR_BUYER"}), "search", cases[0].payload); err != nil {
		t.Errorf("GCR use case: %v", err)
	}
}

func TestGcrL1Rules(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		payload  []byte
		want     string
	}{
		{"auto not a boolean", "search", gcrSearch(`"city":"std:080",`, bapTerms+`,{"code":"catalog_full","list":[{"code":"auto","value":"yes"}]}`), "catalog_full auto"},
		{"feature discovery without bap_features", "search", gcrSearch("", bapTerms), "bap_features"},
		{"provider pull without a provider id", "search", withProvider(gcrSearch(`"city":"std:080",`, bapTerms), `{"descriptor":{"name":"P1"}}`), "provider.id"},
	}
	for _, c := range cases {
		err := validate(t, stepContext(gcrSession), c.endpoint, c.payload)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error about %q", c.name, err, c.want)
		}
	}
}

// catalog_rejection is the domain's: a GCR session checks it with RET10's own L1 alone.
func TestGcrCatalogRejectionIsTheDomains(t *testing.T) {
	invalid := map[string][]byte{
		"an error without a path":     gcrRejection(`"errors":[{"type":"PROVIDER-ERROR","code":"90003","message":"m"}]`),
		"an error type RET10 lacks":   gcrRejection(`"errors":[{"type":"SELLER-ERROR","code":"90003","message":"m","path":"p"}]`),
		"refs in place of the errors": gcrRejection(`"refs":[{"id":"P1","code":"PROVIDER-LINK","path":"p","uri":"u"}]`),
	}
	for name, payload := range invalid {
		for _, cookies := range []map[string]string{gcrSession, plainSession} {
			if err := validate(t, stepContext(cookies), "catalog_rejection", payload); err == nil {
				t.Errorf("%s, %v: accepted, want RET10's L1 to reject it", name, cookies)
			}
		}
	}
}

// A provider pull that names its provider by ID meets GCR's rules.
func TestGcrProviderPullWithIdPasses(t *testing.T) {
	payload := withProvider(gcrSearch(`"city":"std:080",`, bapTerms), `{"id":"P1"}`)
	for _, e := range gcrL1("search", mustPayload(t, payload)) {
		t.Errorf("GCR rule failed: %s", e.Message)
	}
}

func mustPayload(t *testing.T, raw []byte) any {
	t.Helper()
	payload, _, _, err := convertToPayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// The domain's own rules still apply to the rest of a GCR search.
func TestGcrSearchKeepsDomainRules(t *testing.T) {
	payload := gcrSearch(`"city":"std:080",`, bapTerms+`,{"code":"catalog_full","list":[{"code":"auto","value":"true"}]}`)
	payload = []byte(strings.Replace(string(payload), `buyer_app_finder_fee_type":"percent"`, `buyer_app_finder_fee_type":"commission"`, 1))
	err := validate(t, stepContext(gcrSession), "search", payload)
	if err == nil || !strings.Contains(err.Error(), "finder_fee_type") {
		t.Errorf("an invalid finder fee type in a GCR search: %v, want RET10's L1 to reject it", err)
	}
}

func TestRelaxGcrSearchL1(t *testing.T) {
	payload, _, _, err := convertToPayload(gcrSearch("", `{"code":"bap_features","list":[{"code":"003","value":"yes"}]},{"code":"catalog_full","list":[{"code":"auto","value":"true"},{"code":"payload_type","value":"link"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	relaxGcrSearchL1(payload)
	root := payload.(map[string]any)
	if city := root["context"].(map[string]any)["city"]; city != "*" {
		t.Errorf("city = %v, want *", city)
	}
	tags := root["message"].(map[string]any)["intent"].(map[string]any)["tags"].([]any)
	if len(tags) != 1 || tags[0].(map[string]any)["code"] != "catalog_full" {
		t.Fatalf("tags = %v, want catalog_full only (bap_features is GCR's in a feature discovery search)", tags)
	}
	list := tags[0].(map[string]any)["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != "payload_type" {
		t.Errorf("catalog_full list = %v, want payload_type only", list)
	}
}

// A domain whose spec has no catalog_rejection: its L1 knows no such action, and a GCR
// session does not work around that.
func TestGcrCatalogRejectionNeedsTheDomainSpec(t *testing.T) {
	performL1 = func(action string, _ interface{}, _ *validationutils.ValidationConfig, _ validationutils.ExternalData) ([]validationutils.ValidationOutput, error) {
		return nil, fmt.Errorf("action not found: %s", action)
	}
	defer func() { performL1 = validationpkg.PerformL1validations }()

	payload := gcrRejection(`"errors":[` + providerError + `]`)
	for _, cookies := range []map[string]string{gcrSession, plainSession} {
		err := validate(t, stepContext(cookies), "catalog_rejection", payload)
		if err == nil || !strings.Contains(err.Error(), "action not found") {
			t.Errorf("%v: %v, want the domain's action not found", cookies, err)
		}
	}
}
