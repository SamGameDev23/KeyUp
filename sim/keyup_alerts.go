// sim/keyup_alerts.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the conflict alert (CA) and low altitude alert (LA), worked out
// once a second in the sim for both the scope and the coach (Sam, 17-12:
// the coach called alerts the scope never showed, and the scope showed a
// CA only once separation was already lost, an LA only once below the
// MVA). Like a real STARS they look ahead, 30 seconds:
//
//   - Where an aircraft will be: turning to its assigned heading at
//     standard rate, or flying its route (the turns of a SID or STAR
//     included), at its ground speed; climbing or descending at its rate
//     but levelling off at the altitude it is cleared to.
//   - LA: an IFR aircraft (associated, Mode C, where MVAs apply: not on an
//     approach) below the MVA, or descending to below the MVA ahead of it
//     within 30 seconds. Not one taking off or landing, nor one climbing.
//   - CA: two associated aircraft with Mode C that will be closer than the
//     separation they need (keyUpSepMinimaFor: the same minima as the loss
//     of separation, so none for visual separation, simultaneous
//     approaches, or departures on diverging SIDs) within 30 seconds, with
//     some slop vertically. Not when they are diverging (their courses
//     cross behind both, 15 degrees or more apart, as STARS has it), on
//     final for the same runway (ATPA shows that), taking off or landing,
//     or both worked by virtual controllers.

import (
	"slices"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
)

const (
	keyUpAlertLookahead = 30 // seconds
	keyUpAlertStep      = 5  // seconds between the predicted points
	keyUpAlertPoints    = keyUpAlertLookahead/keyUpAlertStep + 1
	// keyUpAlertHold keeps an alert on for a while after it was last
	// found, so that it does not flicker on and off at its edge.
	keyUpAlertHold = 6 * time.Second
)

// KeyUpAlert is an aircraft's alerts.
type KeyUpAlert struct {
	LA     bool
	LAMVA  int // the MVA it is below, or will be
	CAWith []av.ADSBCallsign
}

// keyUpPoint is where an aircraft is predicted to be.
type keyUpPoint struct {
	p   math.Point2LL
	alt float32
}

// keyUpPredictPath returns where ac will be now and every keyUpAlertStep
// seconds up to keyUpAlertLookahead.
func keyUpPredictPath(ac *Aircraft) [keyUpAlertPoints]keyUpPoint {
	var path [keyUpAlertPoints]keyUpPoint
	magvar := ac.MagneticVariation()
	p := ac.Position()
	hdg := math.MagneticToTrue(ac.Heading(), magvar)
	gs := ac.GS()
	alt := ac.Altitude()
	rate := ac.Nav.FlightState.AltitudeRate // ft/min
	target, _, _ := ac.Nav.TargetAltitude()
	wps := ac.Nav.Waypoints
	wp := 0

	path[0] = keyUpPoint{p, alt}
	for t := 1; t <= keyUpAlertLookahead; t++ {
		// Which way it is going.
		var want math.TrueHeading
		steer := false
		turn := av.TurnClosest
		switch {
		case ac.Nav.Heading.Assigned != nil:
			want, steer = math.MagneticToTrue(*ac.Nav.Heading.Assigned, magvar), true
			if ac.Nav.Heading.Turn != nil {
				turn = *ac.Nav.Heading.Turn
			}
		case ac.Nav.Heading.Hold == nil:
			for wp < len(wps) && (wps[wp].Location.IsZero() || math.NMDistance2LL(p, wps[wp].Location) < max(0.3, gs/3600)) {
				wp++
			}
			if wp < len(wps) {
				want, steer = math.Heading2LL(p, wps[wp].Location), true
			}
		}
		if steer {
			d := math.HeadingSignedTurn(hdg, want)
			switch turn {
			case av.TurnLeft:
				if d > 0 {
					d -= 360
				}
			case av.TurnRight:
				if d < 0 {
					d += 360
				}
			}
			hdg = math.NormalizeHeading(hdg + math.TrueHeading(math.Clamp(d, -3, 3))) // standard rate
		}
		p = math.Offset2LL(p, hdg, gs/3600)

		// Climbing or descending, levelling off at the target.
		next := alt + rate/60
		if rate > 0 && alt <= target && next > target || rate < 0 && alt >= target && next < target {
			next, rate = target, 0
		}
		alt = next

		if t%keyUpAlertStep == 0 {
			path[t/keyUpAlertStep] = keyUpPoint{p, alt}
		}
	}
	return path
}

// keyUpAlertUpdate works out the alerts of all aircraft (keyUpUpdate,
// once a second).
func (s *Sim) keyUpAlertUpdate() {
	type cand struct {
		ac   *Aircraft
		path [keyUpAlertPoints]keyUpPoint
	}
	var cands []cand
	for _, ac := range s.Aircraft {
		ac.KeyUp.Alert = KeyUpAlert{}
	}
	if s.prespawn || s.State.LaunchConfig.KeyUpAutoControl {
		return
	}
	for _, callsign := range sortedCallsigns(s.Aircraft) {
		ac := s.Aircraft[callsign]
		if !ac.IsAirborne() || !ac.IsAssociated() || ac.Mode != av.TransponderModeAltitude || ac.Cab != nil {
			continue // the tower's: keyup_cabcoach.go
		}
		cands = append(cands, cand{ac, keyUpPredictPath(ac)})
	}

	now := s.State.SimTime
	if s.keyUpAlertSeen == nil {
		s.keyUpAlertSeen = make(map[string]Time)
	}
	// held reports whether the alert named key is on: found now, or not
	// long ago.
	held := func(key string, found bool) bool {
		if found {
			s.keyUpAlertSeen[key] = now
			return true
		}
		t, ok := s.keyUpAlertSeen[key]
		if !ok || t.After(now) || now.Sub(t) >= keyUpAlertHold { // (after a rewind, t can be later)
			delete(s.keyUpAlertSeen, key)
			return false
		}
		return true
	}

	for _, c := range cands {
		mva, found := s.keyUpLowAltitudeAlert(c.ac, c.path)
		if held("LA|"+string(c.ac.ADSBCallsign), found) {
			c.ac.KeyUp.Alert.LA = true
			if mva > 0 {
				c.ac.KeyUp.Alert.LAMVA = mva
			} else {
				c.ac.KeyUp.Alert.LAMVA = s.keyUpMVA(c.ac.Position())
			}
		}
	}

	for i := range cands {
		for j := i + 1; j < len(cands); j++ {
			a, b := cands[i], cands[j]
			found := s.keyUpConflictAlert(a.ac, b.ac, a.path, b.path)
			if held(string(a.ac.ADSBCallsign)+"|"+string(b.ac.ADSBCallsign), found) {
				a.ac.KeyUp.Alert.CAWith = append(a.ac.KeyUp.Alert.CAWith, b.ac.ADSBCallsign)
				b.ac.KeyUp.Alert.CAWith = append(b.ac.KeyUp.Alert.CAWith, a.ac.ADSBCallsign)
			}
		}
	}
	// Forget the alerts of aircraft that are gone.
	for k, t := range s.keyUpAlertSeen {
		if now.Sub(t) >= keyUpAlertHold || t.After(now) {
			delete(s.keyUpAlertSeen, k)
		}
	}
}

// sortedCallsigns returns the callsigns of the aircraft in order, so that
// the alerts come out the same every time.
func sortedCallsigns(m map[av.ADSBCallsign]*Aircraft) []av.ADSBCallsign {
	cs := make([]av.ADSBCallsign, 0, len(m))
	for c := range m {
		cs = append(cs, c)
	}
	slices.Sort(cs)
	return cs
}

// keyUpLowAltitudeAlert reports whether ac is in a low altitude alert,
// and the MVA it is (or will be) below.
func (s *Sim) keyUpLowAltitudeAlert(ac *Aircraft, path [keyUpAlertPoints]keyUpPoint) (int, bool) {
	if ac.FlightRules != av.FlightRulesIFR || !ac.MVAsApply() || keyUpOnApproach(ac) || keyUpNearField(ac) ||
		ac.Nav.FlightState.AltitudeRate > 300 {
		return 0, false
	}
	if mva := s.keyUpMVA(ac.Position()); mva > 0 && ac.Altitude() < float32(mva)-50 {
		return mva, true
	}
	if ac.Nav.FlightState.AltitudeRate >= -200 {
		return 0, false // only one descending can get below the MVA
	}
	for _, pt := range path[1:] {
		if mva := s.keyUpMVA(pt.p); mva > 0 && pt.alt < float32(mva)-50 {
			return mva, true
		}
	}
	return 0, false
}

// keyUpConflictAlert reports whether a and b are in conflict.
func (s *Sim) keyUpConflictAlert(a, b *Aircraft, pa, pb [keyUpAlertPoints]keyUpPoint) bool {
	if math.NMDistance2LL(a.Position(), b.Position()) > 12 || math.Abs(a.Altitude()-b.Altitude()) > 5000 {
		return false
	}
	if s.keyUpVirtual(a) && s.keyUpVirtual(b) {
		return false
	}
	if keyUpNearField(a) || keyUpNearField(b) {
		return false
	}
	if fa, ok := keyUpEstablishedOnFinal(a); ok {
		if fb, ok := keyUpEstablishedOnFinal(b); ok && fa.runway == fb.runway && a.ArrivalAirport == b.ArrivalAirport {
			return false // ATPA
		}
	}
	// Getting apart: the distance in 5 seconds.
	now := math.NMDistance2LL(pa[0].p, pb[0].p)
	getting := math.NMDistance2LL(pa[1].p, pb[1].p) > now
	m, ok := s.keyUpSepMinimaFor(a, b, getting)
	if !ok || m.lat <= 0 {
		return false
	}
	if getting && keyUpCoursesDiverge(a, b) {
		return false
	}
	for i := range pa {
		d := math.NMDistance2LL(pa[i].p, pb[i].p)
		v := math.Abs(pa[i].alt - pb[i].alt)
		if d < m.lat && (m.vert == 0 || v < 0.8*m.vert) {
			return true
		}
	}
	return false
}

// keyUpVirtual reports whether a virtual controller works ac.
func (s *Sim) keyUpVirtual(ac *Aircraft) bool {
	return ac.FlightPlan != nil && s.isVirtualController(ac.FlightPlan.TrackingController)
}

// keyUpCoursesDiverge is STARS's diverging test (7110.65 5-5-7): the
// courses of a and b do not cross ahead of both (one has passed the
// other's course), and are 15 degrees or more apart.
func keyUpCoursesDiverge(a, b *Aircraft) bool {
	nmPerLong := math.NMPerLongitudeAt(a.Position())
	pa, pb := math.LL2NM(a.Position(), nmPerLong), math.LL2NM(b.Position(), nmPerLong)
	ha := math.MagneticToTrue(a.Heading(), a.MagneticVariation())
	hb := math.MagneticToTrue(b.Heading(), b.MagneticVariation())
	da, db := math.HeadingVector(ha), math.HeadingVector(hb)
	pint, ok := math.LineLineIntersect(pa, math.Add2f(pa, da), pb, math.Add2f(pb, db))
	if !ok {
		return false
	}
	if math.Dot(da, math.Sub2f(pint, pa)) > 0 && math.Dot(db, math.Sub2f(pint, pb)) > 0 {
		return false // the crossing is ahead of both: converging
	}
	return math.HeadingDifference(ha, hb) >= 15
}
