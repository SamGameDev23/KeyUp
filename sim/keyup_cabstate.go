// sim/keyup_cabstate.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: what the client gets of a tower cab sim: every aircraft on and
// near the airport, for the ASDE-X, the tower cab display, and the safety
// logic.

import (
	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/util"
)

// CabTarget is an aircraft as the surface sensors and the cab windows show
// it.
type CabTarget struct {
	Callsign  av.ADSBCallsign
	Type      string
	CWT       string
	P         FeetPt
	Hdg       float32 // true
	Alt       float32 // feet MSL
	GS        float32
	Airborne  bool
	Squawk    av.Squawk
	Assigned  av.Squawk // the code of its flight plan; 0 without one
	Standby   bool
	VFR       bool
	Fix       string // the departure gate, or the destination of an arrival
	Departure bool
	Runway    string
	Phase     CabPhase
	Half      float32 // half its length, feet
	Stand     bool    // parked
	Frequency ControlPosition
	FirstFix  string // where an RNAV departure goes off the ground
	Monitors  bool   // it only listens to the tower
}

// CabState is the tower cab sim as the client sees it.
type CabState struct {
	Airport           av.ICAOAirportCode
	North             bool
	Ground, Tower     bool // which positions the controller works
	GroundPos         TCP
	TowerPos          TCP
	Cover             map[TCP]TCP // the position that works each of the cab's
	Combined          bool        // with the TRACON in the same sim
	Targets           []CabTarget
	RunwayConfig      string
	MagneticVariation float32
	Counts            CabCounts
}

func (s *Sim) keyUpCabState() *CabState {
	cab, sf := s.KeyUpCab, s.cabSurface()
	if cab == nil || sf == nil {
		return nil
	}
	cs := &CabState{Airport: cab.Airport, North: cab.North, Ground: cab.UserGround, Tower: cab.UserTower,
		GroundPos: cab.GroundPos, TowerPos: cab.TowerPos, Cover: cab.Cover, Combined: cab.Combined, MagneticVariation: s.State.MagneticVariation, Counts: cab.Counts,
		RunwayConfig: cab.at().Configs[cab.flow()]}
	for callsign, ac := range util.SortedMap(s.Aircraft) {
		c := ac.Cab
		if c == nil {
			continue
		}
		t := CabTarget{Callsign: callsign, Type: ac.AircraftType, P: c.P, Hdg: c.Hdg, Alt: c.Alt, GS: c.V, Airborne: !c.onSurface(),
			Squawk: ac.Squawk, Standby: ac.Mode == av.TransponderModeStandby, VFR: ac.FlightRules == av.FlightRulesVFR,
			Fix: c.Fix, Departure: ac.TypeOfFlight == av.FlightTypeDeparture, Runway: c.Runway, Phase: c.Phase, Half: c.Half,
			Stand: c.Phase == CabParked || c.Phase == CabArrived, Frequency: ac.ControllerFrequency}
		if t.Departure && c.Phase <= CabLinedUp {
			t.FirstFix = s.cabFirstFix(ac)
			t.Monitors = c.told("MONITOR") && !c.LUAW && !c.Takeoff
		}
		if c.Phase == CabClimb {
			t.Hdg = s.cabMagToTrue(float32(ac.Heading()))
		}
		// A VFR aircraft that came in on 1200 has a code once the controller
		// made a flight plan for it.
		if t.Assigned = c.SquawkCode; t.VFR {
			if fp := s.cabFlightPlan(ac); fp != nil {
				t.Assigned = fp.AssignedSquawk
			} else if t.Assigned == 0o1200 {
				t.Assigned = 0
			}
		}
		if perf, ok := db.DB.AircraftPerformance[ac.AircraftType]; ok {
			t.CWT = perf.Category.CWT
		}
		cs.Targets = append(cs.Targets, t)
	}
	if cab.Combined {
		// The TRACON's aircraft near the field, for the displays.
		for callsign, ac := range util.SortedMap(s.Aircraft) {
			if ac.Cab != nil || !ac.IsAirborne() || ac.Altitude() > 6000 {
				continue
			}
			p := sf.ToFeet(ac.Position())
			if p.len() > 14*feetPerNM {
				continue
			}
			t := CabTarget{Callsign: callsign, Type: ac.AircraftType, P: p, Hdg: s.cabMagToTrue(float32(ac.Heading())), Alt: ac.Altitude(),
				GS: ac.GS(), Airborne: true, Squawk: ac.Squawk, Standby: ac.Mode == av.TransponderModeStandby,
				VFR: ac.FlightRules == av.FlightRulesVFR, Departure: ac.TypeOfFlight == av.FlightTypeDeparture && ac.DepartureAirport == cab.Airport,
				Phase: CabClimb, Frequency: ac.ControllerFrequency}
			_, t.Half = cabSize(ac.AircraftType)
			if ac.ArrivalAirport == cab.Airport && ac.Nav.Approach.Assigned != nil {
				t.Runway, t.Fix, t.Phase = av.RunwayID(ac.Nav.Approach.Assigned.Runway).Base(), cab.at().Fix, CabFinal
			} else if ac.ArrivalAirport == cab.Airport {
				t.Fix = cab.at().Fix
			} else if t.Departure {
				t.Fix = cab.gateFix(ac)
			}
			if fp := s.cabFlightPlan(ac); fp != nil {
				t.Assigned = fp.AssignedSquawk
			}
			if perf, ok := db.DB.AircraftPerformance[ac.AircraftType]; ok {
				t.CWT = perf.Category.CWT
			}
			cs.Targets = append(cs.Targets, t)
		}
	}
	return cs
}

// keyUpCabTrack marks the track of an aircraft in the tower cab: on the
// surface STARS does not show it, but its pilot can be talked to.
func (s *Sim) keyUpCabTrack(ac *Aircraft, trk *Track) {
	c := ac.Cab
	trk.Cab, trk.CabAirport, trk.CabType = true, s.KeyUpCab.Airport, ac.AircraftType
	if c.onSurface() {
		trk.RadarLost = true
	}
	switch {
	case ac.FlightRules == av.FlightRulesVFR:
		trk.CabState = "vfr flight following"
	case ac.TypeOfFlight == av.FlightTypeDeparture:
		trk.CabState = "departure"
	default:
		trk.CabState = "arrival"
	}
}

// cabKeepsPlan reports whether the tower cab still has the aircraft of a
// dropped flight plan: one that landed keeps its callsign on the surface
// display, and its plan, until it is parked (Sam, 1-1).
func (s *Sim) cabKeepsPlan(fp *FlightPlan) bool {
	if s.KeyUpCab == nil {
		return false
	}
	ac, ok := s.Aircraft[av.ADSBCallsign(fp.ACID)]
	return ok && ac.Cab != nil && ac.Cab.Phase != CabArrived && ac.Cab.Phase != CabParked
}
