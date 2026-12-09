// stars/keyup_tdm.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

import (
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
)

// keyUpTopDown is KeyUp's top-down mode, toggled with Ctrl+T as in CRC: it
// shows the aircraft on the ground at satellites that are talking to the
// controller about their clearance or release (sim.Track.KeyUpGround), so
// that they can be Ctrl+clicked for their flight plan.
var keyUpTopDown bool

// keyUpStartTrack starts a track on the target, as CRC's Ctrl+Shift+click:
// with the flight plan of the same ACID that is waiting for one (made in
// the flight plan window, say), or with a new one.
func (sp *Scope) keyUpStartTrack(ctx *scope.Context, trk *sim.Track) {
	if trk.IsAssociated() {
		return
	}
	var spec sim.FlightPlanSpecifier
	spec.TrackingController.Set(ctx.UserPrimaryPosition())
	spec.CoordinationTime.Set(ctx.InterpolatedSimTime)
	for _, fp := range ctx.Client.State.UnassociatedFlightPlans {
		if string(fp.ACID) == string(trk.ADSBCallsign) {
			ctx.Client.ActivateFlightPlan(trk.ADSBCallsign, fp.ACID, spec, func(err error) {
				if err != nil {
					sp.displayError(err, ctx, "")
				}
			})
			return
		}
	}
	spec.ACID.Set(sim.ACID(trk.ADSBCallsign))
	associateFlightPlan(sp, ctx, trk.ADSBCallsign, spec)
}
