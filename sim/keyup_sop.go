// sim/keyup_sop.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: coach checks from the facility's SOP (KeyUpFacility), Memphis
// first (Sam, 18-12):
//
//   - the approach scratchpad (M03 SOP 6-1-1c, 6-1-2): the initial TRACON
//     controller sets it for the runway and approach the arrival was told
//     to expect; checked once the arrival is cleared for its approach;
//   - the transfer to the tower (M03 SOP 4-1-1a): not before 20 DME MEM,
//     and not later than the final approach fix, or, on a visual approach,
//     than entering the Class B surface area.

import (
	"fmt"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
)

// keyUpScratchpadGrace is how long after an approach clearance the
// scratchpad is checked: time to enter it.
const keyUpScratchpadGrace = 20 * time.Second

// keyUpExpectedScratchpad is the scratchpad the SOP has for the aircraft's
// approach, "" if the SOP has none for it.
func (s *Sim) keyUpExpectedScratchpad(ac *Aircraft) string {
	f := s.keyUpFacility()
	appr := ac.Nav.Approach.Assigned
	if appr == nil {
		return ""
	}
	rwy := strings.TrimLeft(appr.Runway, "0")
	if s.isMainAirport(ac.ArrivalAirport) {
		if f.MainScratchpad == nil {
			return ""
		}
		if appr.Type == av.VisualApproach || appr.Type == av.ChartedVisualApproach {
			return rwy
		}
		return f.MainScratchpad[rwy]
	}
	return f.Scratchpads[ac.ArrivalAirport][rwy]
}

// keyUpSOPUpdate runs once a second for each aircraft.
func (s *Sim) keyUpSOPUpdate(ac *Aircraft) {
	if ac.TypeOfFlight != av.FlightTypeArrival || !ac.IsAirborne() || !ac.Nav.Approach.Cleared {
		return
	}
	tcp, withHuman := s.keyUpWithHuman(ac)
	if !withHuman {
		return
	}
	c := &ac.KeyUp.Coach
	if c.ApproachClearedAt.IsZero() {
		c.ApproachClearedAt = s.State.SimTime
	}

	// The scratchpad.
	if !c.ScratchpadChecked && s.State.SimTime.Sub(c.ApproachClearedAt) >= keyUpScratchpadGrace {
		c.ScratchpadChecked = true
		want := s.keyUpExpectedScratchpad(ac)
		if fp := s.aircraftFlightPlan(ac); want != "" && fp != nil && !strings.EqualFold(fp.Scratchpad, want) {
			had := "it is empty"
			if fp.Scratchpad != "" {
				had = "it has " + fp.Scratchpad
			}
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s: the scratchpad for the %s is %s; %s (%s SOP 6-1-2)",
				ac.ADSBCallsign, ac.Nav.Approach.Assigned.FullName, want, had, s.State.Facility))
		}
	}

	// Late for the tower.
	f := s.keyUpFacility()
	if f.TowerSwitchDME == 0 || !s.isMainAirport(ac.ArrivalAirport) || ac.GotContactTower || c.TowerSwitchLate {
		return
	}
	appr := ac.Nav.Approach.Assigned
	if appr == nil {
		return
	}
	if appr.Type == av.VisualApproach || appr.Type == av.ChartedVisualApproach {
		// The surface area: the Class B down to the ground there.
		if s.bravoAirspace != nil && s.bravoAirspace.Inside(ac.Position(), int(ac.ArrivalAirportElevation())+200) {
			c.TowerSwitchLate = true
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s is in the Class B surface area on the visual and still on your "+
				"frequency: switch it to the tower by then (%s SOP 4-1-1a)", ac.ADSBCallsign, s.State.Facility))
		}
		return
	}
	if faf := keyUpAutoFAF(appr); faf != nil {
		ap := ac.ArrivalAirportLocation()
		if math.NMDistance2LL(ac.Position(), ap) < math.NMDistance2LL(faf.Location, ap)-0.3 {
			c.TowerSwitchLate = true
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s passed the final approach fix (%s) still on your frequency: "+
				"switch it to the tower by the FAF (%s SOP 4-1-1a)", ac.ADSBCallsign, faf.Fix, s.State.Facility))
		}
	}
}

// keyUpTowerSwitchEarly checks a "contact tower" to an arrival to the main
// airport: not before the SOP's distance from it.
func (s *Sim) keyUpTowerSwitchEarly(ac *Aircraft, command string) {
	f := s.keyUpFacility()
	if !strings.HasPrefix(command, "TO") || f.TowerSwitchDME == 0 || ac.TypeOfFlight != av.FlightTypeArrival ||
		!s.isMainAirport(ac.ArrivalAirport) || ac.GotContactTower || ac.FlightRules != av.FlightRulesIFR ||
		ac.towerContactRefusal() != nil {
		return // (the pilot says unable himself if it isn't cleared)
	}
	tcp, withHuman := s.keyUpWithHuman(ac)
	if !withHuman {
		return
	}
	if d := math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()); d > f.TowerSwitchDME+0.5 {
		s.keyUpCoachHint(tcp, fmt.Sprintf("%s went to the tower %.0f miles out: not before %.0f DME %s (%s SOP 4-1-1a)",
			ac.ADSBCallsign, d, f.TowerSwitchDME, strings.TrimPrefix(string(ac.ArrivalAirport), "K"), s.State.Facility))
	}
}
