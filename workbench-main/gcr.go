package ondcworkbench

import (
	"net"
	"net/http"
	"strings"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/apiservice"
)

// isGcrSearch reports whether this is a search an NP sent to the workbench while the
// session is in GCR mode, where the workbench plays the gateway (Global Cache Repository).
// The gcr_mode cookie is set by setRequestCookies in the receive step, on this same request.
func (w *ondcWorkbench) isGcrSearch(request *http.Request, action string) bool {
	if w.Config.ModuleType != string(apiservice.Receiver) || action != "search" {
		return false
	}
	c, err := request.Cookie("gcr_mode")
	return err == nil && c.Value == "true"
}

// workbenchSubscriberID is the workbench's own subscriber ID: the subscriberId plugin
// config, else the SUBSCRIBER_ID env the keymanager uses (resolved in New), else the
// host the NP called.
func (w *ondcWorkbench) workbenchSubscriberID(request *http.Request) string {
	if id := strings.TrimSpace(w.Config.SubscriberID); id != "" {
		return id
	}
	host := request.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = request.Host
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// signingSubscriberID is who a call is signed as: the context's bap_id or bpp_id, or in
// GCR mode, the workbench itself for every call it sends. There it plays GCR, which signs
// what it sends as itself, also a catalog_rejection it forwards with the buyer app's
// bap_id (S9). A receiver looks the keyId up in the registry, and only GCR is in it.
func (w *ondcWorkbench) signingSubscriberID(request *http.Request, data *apiservice.WorkbenchRequestData) string {
	if w.Config.ModuleType == string(apiservice.Caller) && data.Difficulty.GcrMode {
		return w.workbenchSubscriberID(request)
	}
	return data.SubscriberID
}

// addBppsNotifiedTag adds the tag a gateway returns in its sync ACK to a search, listing
// the BPPs the search was sent to. In GCR mode that is the workbench itself.
func addBppsNotifiedTag(ack map[string]any, bppID string) {
	message, ok := ack["message"].(map[string]any)
	if !ok {
		return
	}
	message["tags"] = []any{
		map[string]any{
			"code": "bpps_notified",
			"list": []any{
				map[string]any{"code": "bpp_id", "value": bppID},
			},
		},
	}
}
