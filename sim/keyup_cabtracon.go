// sim/keyup_cabtracon.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: a TRACON and the tower cab of its main airport in one sim (Sam,
// 1-1): the arrivals of the TRACON land on the field and taxi in, and the
// aircraft that local departs are the TRACON's departures. Everybody flies
// with vice's navigation outside; on final, once the pilot is with the
// tower (or close in), the cab takes the aircraft over, and after a
// go-around it gives it back.

import (
	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/util"
)

// cabHas reports whether an airport's surface is worked in this sim next to
// a TRACON: vice then makes no departures there.
func (s *Sim) cabHas(ap av.ICAOAirportCode) bool {
	return s.KeyUpCab != nil && s.KeyUpCab.Combined && s.KeyUpCab.Airport == ap
}

// cabRates is the traffic of the cab: what was set, or, with the TRACON,
// its departures, and no arrivals of the cab's own.
func (s *Sim) cabRates() KeyUpCabRates {
	lc := &s.State.LaunchConfig
	r := lc.KeyUpCab
	if cab := s.KeyUpCab; cab != nil && cab.Combined {
		// VFR aircraft inbound and through the Bravo call the TRACON.
		r.Spacing, r.Departures, r.VFRIn, r.Transitions = 0, 0, 0, 0
		for _, rates := range lc.DepartureRates[cab.Airport] {
			r.Departures += sumRateMap(rates, lc.DepartureRateScale)
		}
	}
	return r
}

// cabFromTRACON takes the TRACON's arrivals over on final.
func (s *Sim) cabFromTRACON(cab *KeyUpCab, sf *Surface) {
	if !cab.Combined {
		return
	}
	for _, cs := range util.SortedMapKeys(s.Aircraft) {
		ac := s.Aircraft[cs]
		ap := ac.Nav.Approach.Assigned
		if ac.Cab != nil || ac.ArrivalAirport != cab.Airport || !ac.IsAirborne() {
			continue
		}
		if ac.FlightRules == av.FlightRulesVFR && ac.GotContactTower {
			s.cabAdoptVFR(cab, sf, ac)
			continue
		}
		if !ac.IsArrival() || ap == nil || !ac.Nav.Approach.Cleared {
			continue
		}
		rwy := av.RunwayID(ap.Runway).Base()
		rw, thr, far, ok := sf.RunwayEnd(rwy)
		if !ok {
			continue
		}
		u := far.sub(thr).scale(1 / rw.length())
		p := sf.ToFeet(ac.Position())
		out := thr.sub(p)
		d, lat := out.dot(u)/feetPerNM, p.sub(thr).dot(FeetPt{u[1], -u[0]})
		tower := ac.GotContactTower
		if tower && s.State.SimTime.Time().Second()%20 == 0 {
			cabDebug("ADOPT? %s d %.1f lat %.0f hdg %.0f alt %.0f", ac.ADSBCallsign, d, lat, turnFrom(s.cabMagToTrue(float32(ac.Heading())), feetHeading(u)), ac.Altitude())
		}
		if d < 0.2 || d > 15 || d > 3.5 && !tower || cabAbs(lat) > 250+d*120 ||
			cabAbs(turnFrom(s.cabMagToTrue(float32(ac.Heading())), feetHeading(u))) > 20 || ac.Altitude() > cabGlideAlt(sf, d)+700 {
			continue
		}
		s.cabAdopt(cab, sf, ac, rwy, d, lat)
	}
}

// cabAdopt makes an arrival on final the cab's.
func (s *Sim) cabAdopt(cab *KeyUpCab, sf *Surface, ac *Aircraft, rwy string, d, lat float32) {
	now := s.State.SimTime
	size, half := cabSize(ac.AircraftType)
	kind := cabKind(ac)
	c := &KeyUpCabAC{Phase: CabFinal, Kind: kind, Runway: rwy, SquawkCode: ac.Squawk, Fix: cab.at().Fix, Dest: string(cab.Airport),
		Size: size, Half: half, D: d, Lat: lat, V: ac.GS(), Info: s.cabInfo()}
	if off := ac.Altitude() - min(cabGlideAlt(sf, d), 5000); off > 0 {
		c.AltOff = off
	} else {
		c.Level = ac.Altitude()
	}
	if c.V < s.cabFinalSpeed(ac, d) {
		c.TopV = max(c.V, db.DB.AircraftPerformance[ac.AircraftType].Speed.Landing)
	}
	c.init(now)
	ac.Cab = c
	if ac.GotContactTower {
		s.setControllerFrequency(ac, ControlPosition(cab.local(rwy)))
		c.NextCall = now.Add(s.Rand.DurationRange(2e9, 7e9))
	}
	s.cabPlaceFinal(cab, sf, ac)
}

// cabAdoptVFR makes a VFR arrival that the TRACON sent to the tower the
// cab's.
func (s *Sim) cabAdoptVFR(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	p := sf.ToFeet(ac.Position())
	if p.len() > 14*feetPerNM {
		return
	}
	size, half := cabSize(ac.AircraftType)
	c := &KeyUpCabAC{Phase: CabVFR, Kind: "GA", Size: size, Half: half, P: p, SquawkCode: ac.Squawk, Fix: "VFR", Info: s.cabInfo(),
		Hdg: s.cabMagToTrue(float32(ac.Heading())), Alt: ac.Altitude(), V: ac.GS()}
	c.init(s.State.SimTime)
	c.Air.Leg = LegInbound
	c.Air.CruiseAlt = ac.Altitude()
	c.Air.Bravo = cab.UserTower // the TRACON cleared it in
	c.NextCall = s.State.SimTime.Add(s.Rand.DurationRange(2e9, 7e9))
	ac.Cab = c
	s.setControllerFrequency(ac, ControlPosition(cab.local("")))
}

// cabBackToNav gives an aircraft that goes around back to vice's
// navigation, on the runway heading.
func (s *Sim) cabBackToNav(cab *KeyUpCab, ac *Aircraft) {
	if ac.Nav.Approach.Assigned == nil {
		return
	}
	proc := s.getGoAroundProcedureForAircraft(ac)
	contact := TCP("")
	if !cab.UserTower {
		if contact = proc.HandoffController; contact == "" {
			contact = s.getGoAroundController(ac)
		}
	}
	s.startGoAround(ac, proc, float32(proc.Altitude), contact)
	ac.Cab.Flown = true
}

// cabToTRACON has an aircraft in the air go over to the TRACON's controller.
// It reports false if there is none for it.
func (s *Sim) cabToTRACON(cab *KeyUpCab, ac *Aircraft) bool {
	if !cab.Combined {
		return false
	}
	c := ac.Cab
	tcp := TCP("")
	if ac.WentAround {
		tcp = s.getGoAroundController(ac)
	} else if fp := s.cabFlightPlan(ac); fp != nil {
		tcp = fp.InboundHandoffController
	}
	if tcp == "" || ac.FlightRules != av.FlightRulesIFR {
		return false
	}
	s.setControllerFrequency(ac, ControlPosition(tcp))
	if ac.WentAround {
		s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionGoAround)
	} else if fp := s.cabFlightPlan(ac); fp != nil {
		s.contactDeparture(ac, fp)
	}
	if c.Alt > s.cabSurface().Elevation+400 {
		ac.Cab = nil
	}
	return true
}
