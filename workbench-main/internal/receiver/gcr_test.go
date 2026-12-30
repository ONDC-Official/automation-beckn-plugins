package receiver

import (
	"testing"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/ondc/cache"
)

func TestFlowSettings(t *testing.T) {
	cases := []struct {
		name, npType, flow    string
		gcr, validation, gzip bool
		usecase               string
	}{
		{"seller app under test", "BPP", "GCR_S01_GENERIC_FULL_CATALOG", true, true, false, "GCR_SELLER"},
		{"buyer app under test", "BAP", "GCR_B01_FULL_CATALOG_SEARCH", true, true, true, "GCR_BUYER"},
		{"workbench plays the seller app", "BAP", "GCR_S01_GENERIC_FULL_CATALOG", false, false, false, "GCR_SELLER"},
		{"workbench plays the buyer app", "BPP", "GCR_B01_FULL_CATALOG_SEARCH", false, false, false, "GCR_BUYER"},
		{"normal flow", "BPP", "Discovery_Flow", false, true, false, "GROCERY"},
		{"no flow", "BAP", "", false, true, false, "GROCERY"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			session := &cache.SessionCache{NpType: c.npType, UsecaseId: "GROCERY"}
			session.SessionDifficulty.ProtocolValidations = true
			got, usecase := flowSettings(session, c.flow)
			if got.GcrMode != c.gcr || got.ProtocolValidations != c.validation || got.UseGzip != c.gzip || usecase != c.usecase {
				t.Errorf("got gcr=%v validation=%v gzip=%v usecase=%s", got.GcrMode, got.ProtocolValidations, got.UseGzip, usecase)
			}
			if session.SessionDifficulty.GcrMode || session.UsecaseId != "GROCERY" {
				t.Error("the session itself must not change")
			}
		})
	}
}

func TestFlowSettingsKeepsSessionsApart(t *testing.T) {
	// what the user switches on or off for the normal flows does not reach a GCR case
	session := &cache.SessionCache{NpType: "BPP", UsecaseId: "GROCERY"}
	session.SessionDifficulty = cache.SessionDifficulty{
		UseGateway: true, UseGzip: true, EncryptionValidation: true, UseCare: true, UseTunnelForFIS: true,
	}
	got, _ := flowSettings(session, "GCR_S01")
	want := cache.SessionDifficulty{
		GcrMode: true, ProtocolValidations: true, StopAfterFirstNack: true,
		SensitiveTTL: true, TimeValidations: true, HeaderValidaton: true,
	}
	if got != want {
		t.Errorf("a GCR case took the session's settings: %+v", got)
	}
	normal, _ := flowSettings(session, "Discovery_Flow")
	if normal != session.SessionDifficulty {
		t.Errorf("a normal flow must keep the session's settings: %+v", normal)
	}
}
