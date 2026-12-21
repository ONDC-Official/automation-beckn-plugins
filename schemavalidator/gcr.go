package schemavalidator

import (
	"context"
	"strings"

	"github.com/beckn-one/beckn-onix/pkg/model"
)

// isGcrMode reports whether the request belongs to a GCR compliance session, or to
// the session that stands in for the NP when one is tested workbench to workbench
// (same GCR use case, gcr_mode off). The cookies are set on the request by the
// workbench receive step, which runs before schema validation.
func isGcrMode(ctx context.Context) bool {
	stepCtx, ok := ctx.(*model.StepContext)
	if !ok || stepCtx.Request == nil {
		return false
	}
	if c, err := stepCtx.Request.Cookie("gcr_mode"); err == nil && c.Value == "true" {
		return true
	}
	c, err := stepCtx.Request.Cookie("usecase_id")
	return err == nil && strings.HasPrefix(c.Value, "GCR_")
}

// relaxGcrSearch adapts a search sent to GCR to the domain's search schema, which
// predates GCR: a provider pull carries message.intent.provider, and a feature
// discovery search has no context.city. Everything else is still validated. It
// changes only the copy handed to the schema, never the payload itself.
func relaxGcrSearch(data any) {
	root, ok := data.(map[string]any)
	if !ok {
		return
	}
	if reqContext, ok := root["context"].(map[string]any); ok {
		if _, hasCity := reqContext["city"]; !hasCity {
			reqContext["city"] = "*"
		}
	}
	if message, ok := root["message"].(map[string]any); ok {
		if intent, ok := message["intent"].(map[string]any); ok {
			delete(intent, "provider")
		}
	}
}
