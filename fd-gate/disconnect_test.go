package fdgate

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beckn-one/beckn-onix/core/module"
	"github.com/beckn-one/beckn-onix/core/module/handler"
	"github.com/beckn-one/beckn-onix/pkg/model"
	"github.com/beckn-one/beckn-onix/pkg/plugin"
	"github.com/beckn-one/beckn-onix/pkg/plugin/definition"

	"github.com/ONDC-Official/automation-beckn-plugins/pkg/fdroute"
)

type ctxKey struct{}

// fd-gate hands the inner chain a context that the client's disconnect cannot cancel, and that
// still carries every value the request had (ONIX keeps its post-response hooks in one).
func TestHandlerContextOutlivesClient(t *testing.T) {
	var seen context.Context
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Context()
		w.WriteHeader(http.StatusAccepted)
	})
	tg := newTestGate(t, baseConfig(t, ModeStandalone, prefix))

	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxKey{}, "kept"))
	req := httptest.NewRequest("POST", prefix+"/deposits/query", strings.NewReader(`{"a":1}`)).WithContext(ctx)
	tg.serve(next, req)
	cancel() // the client (or a proxy) closes the connection

	if seen == nil {
		t.Fatal("the inner chain was not called")
	}
	if err := seen.Err(); err != nil {
		t.Fatalf("the inner chain's context was cancelled with the client's: %v", err)
	}
	if seen.Value(ctxKey{}) != "kept" {
		t.Fatal("the inner chain's context lost the request's values")
	}
	if fdroute.FromContext(seen) == nil {
		t.Fatal("the route resolution is missing")
	}
}

// The real ONIX module (the version go.mod pins) behind fd-gate forwards an async request to the
// playground in a post-response hook. A client that closes the connection as soon as it has the
// ACK, as nginx does without an upstream keep-alive, must not cancel that forward. This pins the
// ONIX behaviour fd-gate's fix relies on: the forward's context comes from the request fd-gate
// passes down. If an ONIX upgrade changes that, this test fails.
func TestHandlerForwardSurvivesClientDisconnect(t *testing.T) {
	const slow = 300 * time.Millisecond // an FD engine building on a session's first message

	outcome := make(chan string, 1)
	playground := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		select {
		case <-r.Context().Done():
			outcome <- "cancelled" // the forward's client side went away mid-flight
		case <-time.After(slow):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(becknACK))
			outcome <- "completed"
		}
	}))
	defer playground.Close()
	target, _ := url.Parse(playground.URL + "/mock/manual/application_confirm")

	tg := newNPGate(t)
	mgr := &onixPlugins{gate: tg.g.Handler, route: &model.Route{TargetType: "url", URL: target}}
	mux := http.NewServeMux()
	err := module.Register(context.Background(), []module.Config{{
		Name: "fd-issuer",
		Path: prefix + "/",
		Handler: handler.Config{
			Type:  handler.HandlerTypeStd,
			Role:  model.RoleBPP,
			Steps: []string{"addRoute"},
			Plugins: handler.PluginCfg{
				Router:     &plugin.Config{ID: "router"},
				Middleware: []plugin.Config{{ID: "fdgate"}},
			},
		},
	}}, mux, mgr)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(mux)
	defer api.Close()

	body := confirmMsg("m-disconnect").bytes(t)
	signed := npRequest(t, "POST", confirmTarget, body, signOpts{})
	req, err := http.NewRequest("POST", api.URL+confirmTarget, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = signed.Header.Clone()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}} // Connection: close
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close() // the client hangs up right after the ACK
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}

	select {
	case got := <-outcome:
		if got != "completed" {
			t.Fatalf("the async forward was %s by the client's disconnect", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the async forward never reached the playground")
	}
}

// onixPlugins is the PluginManager for the ONIX module above: fd-gate as its middleware and a
// router that sends every request to the playground asynchronously. Nothing else is configured.
type onixPlugins struct {
	gate  func(http.Handler) http.Handler
	route *model.Route
}

type fixedRouter struct{ route *model.Route }

func (f fixedRouter) Route(context.Context, *url.URL, []byte, *http.Request) (*model.Route, error) {
	r := *f.route
	return &r, nil
}

func (m *onixPlugins) Middleware(context.Context, *plugin.Config) (func(http.Handler) http.Handler, error) {
	return m.gate, nil
}
func (m *onixPlugins) Router(context.Context, *plugin.Config) (definition.Router, error) {
	return fixedRouter{m.route}, nil
}
func (m *onixPlugins) SignValidator(context.Context, *plugin.Config) (definition.SignValidator, error) {
	return nil, nil
}
func (m *onixPlugins) Validator(context.Context, *plugin.Config) (definition.SchemaValidator, error) {
	return nil, nil
}
func (m *onixPlugins) Publisher(context.Context, *plugin.Config) (definition.Publisher, error) {
	return nil, nil
}
func (m *onixPlugins) Signer(context.Context, *plugin.Config) (definition.Signer, error) {
	return nil, nil
}
func (m *onixPlugins) Step(context.Context, *plugin.Config) (definition.Step, error) {
	return nil, nil
}
func (m *onixPlugins) Cache(context.Context, *plugin.Config) (definition.Cache, error) {
	return nil, nil
}
func (m *onixPlugins) Registry(context.Context, *plugin.Config) (definition.RegistryLookup, error) {
	return nil, nil
}
func (m *onixPlugins) KeyManager(context.Context, definition.Cache, definition.RegistryLookup, *plugin.Config) (definition.KeyManager, error) {
	return nil, nil
}
func (m *onixPlugins) TransportWrapper(context.Context, *plugin.Config) (definition.TransportWrapper, error) {
	return nil, nil
}
func (m *onixPlugins) SchemaValidator(context.Context, *plugin.Config) (definition.SchemaValidator, error) {
	return nil, nil
}
func (m *onixPlugins) OndcValidator(context.Context, definition.Cache, *plugin.Config) (definition.OndcValidator, error) {
	return nil, nil
}
func (m *onixPlugins) OndcWorkbench(context.Context, definition.Cache, *plugin.Config) (definition.OndcWorkbench, error) {
	return nil, nil
}
