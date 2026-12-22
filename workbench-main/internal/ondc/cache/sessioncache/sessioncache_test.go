package sessioncache

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type memCache struct{ m map[string]string }

func (c *memCache) Get(_ context.Context, k string) (string, error) { return c.m[k], nil }
func (c *memCache) Set(_ context.Context, k, v string, _ time.Duration) error {
	c.m[k] = v
	return nil
}
func (c *memCache) Delete(_ context.Context, k string) error { delete(c.m, k); return nil }
func (c *memCache) Clear(context.Context) error              { c.m = map[string]string{}; return nil }

func TestUpdateSessionCacheKeepsFieldsItHasNoStructFieldFor(t *testing.T) {
	c := &memCache{m: map[string]string{"S1": `{"transactionIds":["t0"],"flowMap":{"f0":"t0"},"npType":"BAP","activeStep":2,"formSubmissions":{"a":{"submitted":true}},"fdFixturesKey":"FDGEN::fixtures::abc","fdFlowgen":{"release":"0.1.4"}}`}}
	s := &Service{Cache: c}
	if err := s.UpdateSessionCache(context.Background(), "S1", "f1", "t1", 0); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(c.m["S1"]), &got); err != nil {
		t.Fatal(err)
	}
	if ids := got["transactionIds"].([]any); len(ids) != 2 || ids[1] != "t1" {
		t.Fatalf("transactionIds = %v", ids)
	}
	if fm := got["flowMap"].(map[string]any); fm["f0"] != "t0" || fm["f1"] != "t1" {
		t.Fatalf("flowMap = %v", fm)
	}
	for _, k := range []string{"npType", "activeStep", "formSubmissions", "fdFixturesKey", "fdFlowgen"} {
		if _, ok := got[k]; !ok {
			t.Errorf("%s was dropped", k)
		}
	}
	if got["fdFixturesKey"] != "FDGEN::fixtures::abc" {
		t.Errorf("fdFixturesKey = %v", got["fdFixturesKey"])
	}
}

func TestUpdateSessionCacheStartsEmptyListsAndMaps(t *testing.T) {
	c := &memCache{m: map[string]string{"S1": `{"npType":"BPP","flowMap":null}`}}
	s := &Service{Cache: c}
	if err := s.UpdateSessionCache(context.Background(), "S1", "f1", "t1", 0); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(c.m["S1"]), &got)
	if got["flowMap"].(map[string]any)["f1"] != "t1" || len(got["transactionIds"].([]any)) != 1 {
		t.Fatalf("got %v", got)
	}
}
