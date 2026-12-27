//go:build !fd

package ondcworkbench

// Beckn builds (no -tags fd) carry no FD code: FD (ONDC:FIS14:FD) is compiled in only with
// -tags fd (buildplugins.sh, PWB_PROFILE=fd). isFD is then always false, so the two below are
// never called.

import (
	"context"
	"net/http"
)

func isFD(*Config) bool { return false }

func (w *ondcWorkbench) receiveFD(context.Context, *http.Request, []byte) error { return nil }

func (w *ondcWorkbench) validateFDContext(context.Context, *http.Request, []byte) error {
	return nil
}
