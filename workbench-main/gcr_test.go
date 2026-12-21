package ondcworkbench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/apiservice"
	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/ondc/cache"
)

func TestSessionDifficultyGcrModeJSON(t *testing.T) {
	var s cache.SessionCache
	if err := json.Unmarshal([]byte(`{"sessionDifficulty":{"gcrMode":true,"useGzip":true}}`), &s); err != nil {
		t.Fatal(err)
	}
	if !s.SessionDifficulty.GcrMode || !s.SessionDifficulty.UseGzip {
		t.Fatalf("gcrMode/useGzip not decoded: %+v", s.SessionDifficulty)
	}
}

func TestSetRequestCookiesGcrMode(t *testing.T) {
	for _, on := range []bool{true, false} {
		req := httptest.NewRequest(http.MethodPost, "/search", nil)
		data := &apiservice.WorkbenchRequestData{Request: req}
		data.Difficulty.GcrMode = on
		if err := setRequestCookies(data); err != nil {
			t.Fatal(err)
		}
		c, err := req.Cookie("gcr_mode")
		if err != nil {
			t.Fatalf("gcr_mode cookie missing: %v", err)
		}
		if c.Value != getBooleanString(on) {
			t.Errorf("gcr_mode = %q, want %q", c.Value, getBooleanString(on))
		}
	}
}

func ackFor(t *testing.T, moduleType, gcrCookie, action, version string) string {
	t.Helper()
	w := &ondcWorkbench{Config: &Config{ModuleType: moduleType, SubscriberID: "workbench.example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/search", nil)
	if gcrCookie != "" {
		req.AddCookie(&http.Cookie{Name: "gcr_mode", Value: gcrCookie})
	}
	var env apiservice.PayloadEnvelope
	env.Context.Action = action
	env.Context.Version = version
	raw := apiservice.PayloadRaw{"context": map[string]any{"action": action}}
	b, err := json.Marshal(w.syncAckBody(req, env, raw))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSyncAckBppsNotifiedTag(t *testing.T) {
	const plain = `{"message":{"ack":{"status":"ACK"}}}`
	const tagged = `{"message":{"ack":{"status":"ACK"},"tags":[{"code":"bpps_notified","list":[{"code":"bpp_id","value":"workbench.example.com"}]}]}}`

	cases := []struct {
		name, moduleType, cookie, action, want string
	}{
		{"gcr receiver search", "receiver", "true", "search", tagged},
		{"gcr off", "receiver", "false", "search", plain},
		{"no cookie", "receiver", "", "search", plain},
		{"gcr receiver on_search", "receiver", "true", "on_search", plain},
		{"gcr receiver select", "receiver", "true", "select", plain},
		{"gcr caller search", "caller", "true", "search", plain},
	}
	for _, c := range cases {
		if got := ackFor(t, c.moduleType, c.cookie, c.action, "2.0.0"); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}

	// v1 ACKs carry the context; the tag is added next to ack and the context is kept.
	var v1 map[string]any
	if err := json.Unmarshal([]byte(ackFor(t, "receiver", "true", "search", "1.2.0")), &v1); err != nil {
		t.Fatal(err)
	}
	if v1["context"] == nil {
		t.Errorf("v1 ACK lost its context: %v", v1)
	}
	if v1["message"].(map[string]any)["tags"] == nil {
		t.Errorf("v1 ACK has no tags: %v", v1)
	}
}

func TestWorkbenchSubscriberID(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://workbench.localhost:8080/search", nil)

	w := &ondcWorkbench{Config: &Config{SubscriberID: "configured.example.com"}}
	if got := w.workbenchSubscriberID(req); got != "configured.example.com" {
		t.Errorf("configured id: got %q", got)
	}

	w = &ondcWorkbench{Config: &Config{}}
	if got := w.workbenchSubscriberID(req); got != "workbench.localhost" {
		t.Errorf("host fallback: got %q", got)
	}
	req.Header.Set("X-Forwarded-Host", "public.example.com")
	if got := w.workbenchSubscriberID(req); got != "public.example.com" {
		t.Errorf("forwarded host fallback: got %q", got)
	}
}

func TestSetRequestCookiesIgnoresSenderCookies(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/on_search", nil)
	req.AddCookie(&http.Cookie{Name: "protocol_validation", Value: "false"})
	data := &apiservice.WorkbenchRequestData{Request: req}
	data.Difficulty.ProtocolValidations = true
	if err := setRequestCookies(data); err != nil {
		t.Fatal(err)
	}
	c, err := req.Cookie("protocol_validation")
	if err != nil {
		t.Fatalf("protocol_validation cookie missing: %v", err)
	}
	if c.Value != "true" {
		t.Errorf("protocol_validation = %q, want the session's value %q", c.Value, "true")
	}
}

func TestSigningSubscriberID(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/catalog_rejection", nil)
	data := func(gcr bool) *apiservice.WorkbenchRequestData {
		d := &apiservice.WorkbenchRequestData{Request: req, SubscriberID: "gcr-test-buyer.workbench.example.com"}
		d.Difficulty.GcrMode = gcr
		return d
	}
	caller := &ondcWorkbench{Config: &Config{ModuleType: string(apiservice.Caller), SubscriberID: "workbench.example.com"}}
	receiver := &ondcWorkbench{Config: &Config{ModuleType: string(apiservice.Receiver), SubscriberID: "workbench.example.com"}}

	// GCR forwarding a buyer app's catalog_rejection signs as itself, not as the bap_id
	if got := caller.signingSubscriberID(req, data(true)); got != "workbench.example.com" {
		t.Errorf("GCR mode caller: got %q, want the workbench's own ID", got)
	}
	if got := caller.signingSubscriberID(req, data(false)); got != "gcr-test-buyer.workbench.example.com" {
		t.Errorf("caller outside GCR mode: got %q, want the context's ID", got)
	}
	if got := receiver.signingSubscriberID(req, data(true)); got != "gcr-test-buyer.workbench.example.com" {
		t.Errorf("receiver: got %q, want the context's ID", got)
	}
}
