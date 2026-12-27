//go:build !fd

package ondcvalidator

import "validationpkg/validationutils"

// Beckn builds (no -tags fd) carry no FD code; see fd_ondcvalidator.go for the FD build.
// Every payload uses the plugin's store, as before FD.
func (v *ondcValidator) storageFor(payloadEnvelope) validationutils.StorageInterface {
	return v.storage
}
