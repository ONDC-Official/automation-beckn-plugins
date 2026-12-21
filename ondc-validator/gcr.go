package ondcvalidator

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/beckn-one/beckn-onix/pkg/model"
)

// GCR (Global Cache Repository) adds to the retail search, and the retail domains' L1
// rules predate it. In a GCR session the domain's L1 runs on a copy of a search without
// GCR's additions, and gcrL1 checks those additions:
//   - the auto flag of the catalog_full tag (paginated catalogue) is GCR's.
//   - a feature discovery search has no context.city (the domain's L1 sees "*") and its
//     bap_features tag is GCR's.
//   - a provider pull names the provider in message.intent.provider, which must carry an id.
// Everything else, catalog_rejection included, is the domain's: its own L1 applies, and a
// domain whose spec has no catalog_rejection rejects it, GCR session or not.

const gcrL1Code = "30000"

// isGcrMode reports whether the request belongs to a GCR compliance session, or to the
// session standing in for the NP in workbench-to-workbench testing (a GCR_ use case).
// The cookies are set by the workbench receive step. Mirrors isGcrMode in schemavalidator.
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

func gcrError(path, format string, args ...any) model.Error {
	return model.Error{Code: gcrL1Code, Paths: path, Message: "GCR: " + fmt.Sprintf(format, args...)}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// gcrL1 checks GCR's additions to a payload, as received.
func gcrL1(endpoint string, payload any) []model.Error {
	if endpoint == "search" {
		return gcrSearchL1(asMap(payload))
	}
	return nil
}

func gcrSearchL1(root map[string]any) []model.Error {
	var errs []model.Error
	tags := asList(asMap(asMap(root["message"])["intent"])["tags"])
	hasFeatures := false
	for _, t := range tags {
		tag := asMap(t)
		switch text(tag["code"]) {
		case "bap_features":
			hasFeatures = len(asList(tag["list"])) > 0
		case "catalog_full":
			for _, item := range asList(tag["list"]) {
				entry := asMap(item)
				if text(entry["code"]) == "auto" && !slices.Contains([]string{"true", "false"}, text(entry["value"])) {
					errs = append(errs, gcrError("message.intent.tags[catalog_full].list[auto]", "catalog_full auto must be \"true\" or \"false\""))
				}
			}
		}
	}
	if _, hasCity := asMap(root["context"])["city"]; !hasCity && !hasFeatures {
		errs = append(errs, gcrError("message.intent.tags", "a feature discovery search (no context.city) must carry the bap_features tag"))
	}
	// A provider pull names the provider by ID. The domain's schema never sees
	// intent.provider in a GCR session (it predates GCR), so its ID is checked here.
	if provider, named := asMap(asMap(root["message"])["intent"])["provider"]; named {
		if strings.TrimSpace(text(asMap(provider)["id"])) == "" {
			errs = append(errs, gcrError("message.intent.provider.id", "a search that names a provider must carry message.intent.provider.id"))
		}
	}
	return errs
}

// relaxGcrSearchL1 takes GCR's additions out of the copy of a search the domain's L1 runs
// on. It changes only that copy, never the payload forwarded.
func relaxGcrSearchL1(payload any) {
	root := asMap(payload)
	reqContext := asMap(root["context"])
	featureDiscovery := false
	if reqContext != nil {
		if _, hasCity := reqContext["city"]; !hasCity {
			reqContext["city"] = "*"
			featureDiscovery = true
		}
	}
	intent := asMap(asMap(root["message"])["intent"])
	if intent == nil {
		return
	}
	kept := []any{}
	for _, t := range asList(intent["tags"]) {
		tag := asMap(t)
		switch text(tag["code"]) {
		case "bap_features":
			if featureDiscovery {
				continue
			}
		case "catalog_full":
			list := []any{}
			for _, item := range asList(tag["list"]) {
				if text(asMap(item)["code"]) != "auto" {
					list = append(list, item)
				}
			}
			if len(list) == 0 {
				continue
			}
			tag["list"] = list
		}
		kept = append(kept, t)
	}
	if len(kept) == 0 {
		delete(intent, "tags")
	} else {
		intent["tags"] = kept
	}
}
