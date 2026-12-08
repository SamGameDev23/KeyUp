// scope/keyup_fpwindow.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package scope

import av "github.com/mmp/vice/aviation"

// keyUpFlightPlanRequest is the aircraft whose flight plan a scope asked
// the KeyUp flight plan window to show, until the window takes it.
var keyUpFlightPlanRequest av.ADSBCallsign

// KeyUpRequestFlightPlanWindow asks for the flight plan window for the
// aircraft, as Ctrl+click on a track does in CRC.
func KeyUpRequestFlightPlanWindow(callsign av.ADSBCallsign) {
	keyUpFlightPlanRequest = callsign
}

// KeyUpTakeFlightPlanRequest returns the aircraft asked for, if any, and
// clears the request.
func KeyUpTakeFlightPlanRequest() av.ADSBCallsign {
	cs := keyUpFlightPlanRequest
	keyUpFlightPlanRequest = ""
	return cs
}
