package schemavalidator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/beckn-one/beckn-onix/pkg/model"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestIsGcrMode(t *testing.T) {
	request := func(cookie string) *http.Request {
		r, _ := http.NewRequest(http.MethodPost, "http://localhost/search", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "gcr_mode", Value: cookie})
		}
		return r
	}
	cases := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"plain context", context.Background(), false},
		{"no cookie", &model.StepContext{Context: context.Background(), Request: request("")}, false},
		{"cookie false", &model.StepContext{Context: context.Background(), Request: request("false")}, false},
		{"cookie true", &model.StepContext{Context: context.Background(), Request: request("true")}, true},
	}
	for _, c := range cases {
		if got := isGcrMode(c.ctx); got != c.want {
			t.Errorf("%s: isGcrMode = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRelaxGcrSearch(t *testing.T) {
	var data any
	raw := `{"context":{"domain":"ONDC:RET10"},"message":{"intent":{"provider":{"id":"P1"},"payment":{"x":"1"}}}}`
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	relaxGcrSearch(data)
	root := data.(map[string]any)
	if city := root["context"].(map[string]any)["city"]; city != "*" {
		t.Errorf("city = %v, want *", city)
	}
	intent := root["message"].(map[string]any)["intent"].(map[string]any)
	if _, ok := intent["provider"]; ok {
		t.Error("intent.provider was not removed")
	}
	if _, ok := intent["payment"]; !ok {
		t.Error("intent.payment must be kept")
	}

	// A city that is present is left alone.
	json.Unmarshal([]byte(`{"context":{"city":"std:080"}}`), &data)
	relaxGcrSearch(data)
	if city := data.(map[string]any)["context"].(map[string]any)["city"]; city != "std:080" {
		t.Errorf("city = %v, want std:080", city)
	}
}

func TestIsGcrModeForGcrUsecase(t *testing.T) {
	for usecase, want := range map[string]bool{"GCR_BUYER": true, "GCR_SELLER": true, "DISCOVERY": false} {
		r, _ := http.NewRequest(http.MethodPost, "http://localhost/search", nil)
		r.AddCookie(&http.Cookie{Name: "gcr_mode", Value: "false"})
		r.AddCookie(&http.Cookie{Name: "usecase_id", Value: usecase})
		if got := isGcrMode(&model.StepContext{Context: context.Background(), Request: r}); got != want {
			t.Errorf("usecase %s: isGcrMode = %v, want %v", usecase, got, want)
		}
	}
}

func gcrStepContext(gcrMode string) context.Context {
	r, _ := http.NewRequest(http.MethodPost, "http://localhost/catalog_rejection", nil)
	r.AddCookie(&http.Cookie{Name: "gcr_mode", Value: gcrMode})
	return &model.StepContext{Context: context.Background(), Request: r}
}

const gcrRejectionContext = `"context":{"domain":"ONDC:RET12","action":"catalog_rejection","country":"IND","city":"std:080","core_version":"1.2.5","bap_id":"gcr.example.com","bap_uri":"https://gcr.example.com","bpp_id":"seller.example.com","bpp_uri":"https://seller.example.com","transaction_id":"t1","message_id":"m1","timestamp":"2026-01-01T00:00:00.000Z"}`

// catalog_rejection is the domain's: a GCR session validates it against the domain's own
// schema, and a domain whose spec has none gets no schema for it, GCR session or not.
func TestCatalogRejectionUsesTheDomainSchema(t *testing.T) {
	// The shape RET10 expects: errors under message, nothing else allowed beside them.
	domainSchema := jsonschema.NewCompiler()
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"type":"object","required":["context","message"],"properties":{"message":{"type":"object","required":["errors"],"additionalProperties":false,"properties":{"errors":{"type":"array"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := domainSchema.AddResource("ret10_catalog_rejection.json", doc); err != nil {
		t.Fatal(err)
	}
	ret10, err := domainSchema.Compile("ret10_catalog_rejection.json")
	if err != nil {
		t.Fatal(err)
	}
	withSchema := &schemaValidator{config: &Config{}, schemaCache: map[string]*jsonschema.Schema{"ondc_ret12_v1.2.5_catalog_rejection": ret10}}
	withoutSchema := &schemaValidator{config: &Config{}, schemaCache: map[string]*jsonschema.Schema{}}
	endpoint, _ := url.Parse("http://localhost/buyer/catalog_rejection")

	domainFormat := `{` + gcrRejectionContext + `,"message":{"errors":[{"type":"PROVIDER-ERROR","code":"90003","message":"m","path":"message.catalog.bpp/providers[?(@.id=='P1')]"}]}}`
	otherFormat := `{` + gcrRejectionContext + `,"message":{"catalog_status":{"state":{"descriptor":{"code":"PROCESSED"}}},"refs":[{"id":"P1","code":"PROVIDER-LINK","path":"p","uri":"u"}]}}`
	for _, gcr := range []string{"true", "false"} {
		if err := withSchema.Validate(gcrStepContext(gcr), endpoint, []byte(domainFormat)); err != nil {
			t.Errorf("gcr_mode=%s: the domain's format: %v, want it accepted", gcr, err)
		}
		if err := withSchema.Validate(gcrStepContext(gcr), endpoint, []byte(otherFormat)); err == nil {
			t.Errorf("gcr_mode=%s: a format the domain's schema does not allow was accepted", gcr)
		}
		err := withoutSchema.Validate(gcrStepContext(gcr), endpoint, []byte(domainFormat))
		if err == nil || !strings.Contains(err.Error(), "schema not found") {
			t.Errorf("gcr_mode=%s, domain without catalog_rejection: %v, want schema not found", gcr, err)
		}
	}
}
