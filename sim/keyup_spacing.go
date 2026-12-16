// sim/keyup_spacing.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the requests from the satellites come one at a time (Sam, 15-12:
// an IFR clearance request from an airport without a tower and a VFR
// request at the same moment). Pop-ups and flight following requests are
// spaced when they are made (keyup_centervfr.go); the departures' calls,
// an IFR clearance request from an airport without a tower and a tower's
// release request, come when the aircraft is ready, so they wait here
// until keyUpRequestSpacing after the last request said, and a new pop-up
// or flight following request waits while one of them does.

// keyUpGatedRequest reports whether a transmission is a departure's
// request that waits for the spacing.
func (t PendingTransmissionType) keyUpGatedRequest() bool {
	return t == PendingTransmissionClearanceRequest || t == PendingTransmissionTowerRelease ||
		t == PendingTransmissionDiversionRequest
}

// keyUpRequestSpaced reports whether a request may be said now.
func (s *Sim) keyUpRequestSpaced() bool {
	return s.KeyUpLastRequest.IsZero() || s.State.SimTime.Sub(s.KeyUpLastRequest) >= keyUpRequestSpacing
}
