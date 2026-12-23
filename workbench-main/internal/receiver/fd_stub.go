//go:build !fd

package receiver

// Beckn builds (no -tags fd) carry no FD code; see fd_receiver.go for the FD build.

import (
	"context"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/apiservice"
	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/ondc/cache"
)

// EnableFD is never called in a Beckn build (isFD is false).
func (r *WorkbenchRequestReceiver) EnableFD() {}

// fdExpectationExpired: nothing to report outside FD.
func (r *WorkbenchRequestReceiver) fdExpectationExpired(context.Context, []cache.Expectation, *apiservice.WorkbenchRequestData) error {
	return nil
}
