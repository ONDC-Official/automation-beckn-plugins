package receiver

import (
	"strings"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/ondc/cache"
)

const (
	gcrSellerFlow    = "GCR_S"
	gcrBuyerFlow     = "GCR_B"
	gcrSellerUsecase = "GCR_SELLER"
	gcrBuyerUsecase  = "GCR_BUYER"
)

// flowSettings returns the settings and use case for a call of this flow. They are the
// session's own, except for a GCR compliance case (flow ID GCR_S.. for seller apps, GCR_B..
// for buyer apps): it runs in the same session as the normal flows, with settings of its own.
//
// When the case is for the kind of app the session tests, the workbench acts as GCR. For the
// other kind the workbench plays the app itself, against its own GCR side (testing with
// https://testing), and what GCR sends is not checked against the domain's rules, which
// predate GCR.
func flowSettings(session *cache.SessionCache, flowID string) (cache.SessionDifficulty, string) {
	var usecase, testedApp string
	switch {
	case strings.HasPrefix(flowID, gcrSellerFlow):
		usecase, testedApp = gcrSellerUsecase, "BPP"
	case strings.HasPrefix(flowID, gcrBuyerFlow):
		usecase, testedApp = gcrBuyerUsecase, "BAP"
	default:
		settings := session.SessionDifficulty
		settings.GcrMode = false
		return settings, session.UsecaseId
	}

	actsAsGcr := session.NpType == testedApp
	// Built afresh: a setting not named here is off, whatever the session has
	return cache.SessionDifficulty{
		GcrMode:             actsAsGcr,
		ProtocolValidations: actsAsGcr,
		StopAfterFirstNack:  actsAsGcr,
		// GCR sends gzipped catalogues to buyer apps
		UseGzip:         actsAsGcr && testedApp == "BAP",
		SensitiveTTL:    true,
		TimeValidations: true,
		HeaderValidaton: true,
	}, usecase
}
