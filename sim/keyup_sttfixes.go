// sim/keyup_sttfixes.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

import (
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
)

const (
	// keyUpRouteFixDistance is how far away a fix of the filed route may be
	// for the controller to name it ("radar vectors Mystic", "direct
	// HAGAL").
	keyUpRouteFixDistance = 250
	// keyUpVORDistance is how far away a VOR may be that the controller
	// sends an aircraft direct to without it being on its route ("direct
	// Shelbyville VOR").
	keyUpVORDistance = 60
)

// keyUpSTTFixes adds to the fixes speech recognition can hear for the
// aircraft (KeyUp): every fix of its filed route that is near enough,
// whether or not the aircraft is flying it yet (a departure on the
// ground or on a heading after takeoff still files its whole route), and
// the VORs around it.
func (s *Sim) keyUpSTTFixes(ac *Aircraft, fixes []string) []string {
	p := ac.Nav.FlightState.Position
	if p.IsZero() || db.DB == nil {
		return fixes
	}
	add := func(fix string, loc math.Point2LL, limit float32) {
		if !slices.Contains(fixes, fix) && math.NMDistance2LL(p, loc) <= limit {
			fixes = append(fixes, fix)
		}
	}
	// The route of the aircraft's flight plan, and of an unassociated plan
	// with its callsign as well: a pop-up's plan may be made before its
	// track is started (Sam, 10-12).
	var routes []string
	if fp := ac.FlightPlan; fp != nil {
		routes = append(routes, fp.Route)
	}
	if s.STARSComputer != nil {
		if fp := s.STARSComputer.lookupFlightPlanByACID(ACID(ac.ADSBCallsign)); fp != nil && fp != ac.FlightPlan {
			routes = append(routes, fp.Route)
		}
	}
	for _, route := range routes {
		for _, tok := range strings.Fields(route) {
			// Strip "/..." qualifiers; airways and procedures (with
			// digits) are no fixes.
			tok, _, _ = strings.Cut(tok, "/")
			if !av.IsNamedFix(tok) {
				continue
			}
			if loc, ok := db.DB.LookupWaypoint(tok); ok {
				add(tok, loc, keyUpRouteFixDistance)
			}
		}
	}
	for _, id := range keyUpVORsNear(p) {
		add(id, db.DB.Navaids[id].Location, keyUpVORDistance)
	}
	return fixes
}

// keyUpVORsNear returns the VORs within keyUpVORDistance of p, sorted by
// identifier.
func keyUpVORsNear(p math.Point2LL) []string {
	var ids []string
	for id, n := range db.DB.Navaids {
		if n.Type == "VOR" && math.NMDistance2LL(p, n.Location) <= keyUpVORDistance {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
