// sim/keyup_classb.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: Class B airspace (Sam, 18-12: Memphis; "bravo mag echt niet
// gevoilate worden"). A VFR aircraft needs a clearance to enter it (M03
// SOP 4-1-2a, 7110.65 7-9-2): "N123AB, cleared into the Memphis Class
// Bravo airspace(, maintain VFR at or below 3,500)". Without one it stays
// out, whatever the controller says ("proceed on course" toward Memphis
// included):
//
//   - on a human controller's frequency, the pilot asks for the clearance
//     once ("request clearance into the Bravo"), and keeps clear until
//     it is given: below the shelf if it can be done there, else by
//     turning away from it;
//   - off the frequency it keeps clear the same way, without a call;
//   - the coach says so if it ends up inside without a clearance.
//
// IFR aircraft are cleared by their IFR clearance, and vice's own VFR
// traffic (random routes) is planned around the Class B already.

import (
	"fmt"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/speech"
)

// KeyUpClassB is what an aircraft keeps about the Class B.
type KeyUpClassB struct {
	// Cleared is set once the controller cleared it into the Class B.
	Cleared bool
	// Asked is set once the pilot asked for the clearance (or was told to
	// remain outside, after which it doesn't ask again), AskedAt when;
	// AskedAgain once it asked a second time, still kept out.
	Asked, AskedAgain bool
	AskedAt           Time
	// Avoiding is set while it flies a heading or altitude of its own to
	// keep clear; Inside while it is inside without a clearance (for the
	// coach, once per entry).
	Avoiding, Inside bool
	// WasIFR is set while it is IFR: one that cancels inside the Class B
	// was in it with a clearance and stays cleared.
	WasIFR bool
}

const (
	// keyUpClassBLookahead is how far ahead a pilot looks for the Class B;
	// keyUpClassBAct how close (in time) the boundary is before the pilot
	// turns or descends to keep clear.
	keyUpClassBLookahead = 120 * time.Second
	keyUpClassBAct       = 75 * time.Second
	// keyUpClassBMinAltitude is as low as a VFR pilot goes to stay under a
	// shelf, MSL (Memphis is at about 300 feet).
	keyUpClassBMinAltitude = 1500
	// keyUpClassBAskAgain is how long a pilot kept out waits before asking
	// once more.
	keyUpClassBAskAgain = 3 * time.Minute
)

// keyUpClassBApplies reports whether the Class B rules apply to the
// aircraft: VFR, airborne, not cleared yet.
func (s *Sim) keyUpClassBApplies(ac *Aircraft) bool {
	return s.bravoAirspace != nil && ac.FlightRules == av.FlightRulesVFR && ac.IsAirborne() &&
		!ac.KeyUp.ClassB.Cleared && (ac.KeyUp.CenterVFR || ac.KeyUp.Popup.Planned || ac.KeyUp.Popup.Requested ||
		ac.RequestedFlightFollowing || ac.IsAssociated())
}

// keyUpBravoEntry returns how many seconds ahead the aircraft, flying on a
// true heading at an altitude, enters the Class B, and whether it does
// within keyUpClassBLookahead. With climb set, the altitude is where its
// climb or descent takes it by then instead.
func (s *Sim) keyUpBravoEntry(ac *Aircraft, hdg math.TrueHeading, alt float32, climb bool) (int, bool) {
	gs := max(ac.GS(), 60)
	p := ac.Position()
	rate := ac.Nav.FlightState.AltitudeRate // ft/min
	target, _, _ := ac.Nav.TargetAltitude()
	const step = 5
	for t := step; t <= int(keyUpClassBLookahead.Seconds()); t += step {
		q := math.Offset2LL(p, hdg, gs*float32(t)/3600)
		a := alt
		if climb {
			a = alt + rate*float32(t)/60
			if rate > 0 {
				a = min(a, max(target, alt))
			} else {
				a = max(a, min(target, alt))
			}
		}
		if s.bravoAirspace.Inside(q, int(a)) {
			return t, true
		}
	}
	return 0, false
}

// keyUpClassBCourse is the true heading the aircraft is flying, or turning
// to: an assigned heading, else toward its next fix.
func (s *Sim) keyUpClassBCourse(ac *Aircraft) math.TrueHeading {
	magvar := ac.MagneticVariation()
	if d := ac.Nav.DeferredNavHeading; d != nil && d.Heading.Assigned != nil {
		return math.MagneticToTrue(*d.Heading.Assigned, magvar) // about to turn to it
	}
	if h := ac.Nav.Heading.Assigned; h != nil {
		return math.MagneticToTrue(*h, magvar)
	}
	for _, wp := range ac.Nav.Waypoints {
		if !wp.Location.IsZero() && math.NMDistance2LL(ac.Position(), wp.Location) > 0.5 {
			return math.Heading2LL(ac.Position(), wp.Location)
		}
	}
	return math.MagneticToTrue(ac.Heading(), magvar)
}

// keyUpClassBUpdate runs once a second for each aircraft.
func (s *Sim) keyUpClassBUpdate(ac *Aircraft) {
	cb := &ac.KeyUp.ClassB
	if ac.FlightRules == av.FlightRulesIFR {
		cb.WasIFR = true
	} else if cb.WasIFR {
		cb.WasIFR = false
		if s.bravoAirspace != nil && s.bravoAirspace.Inside(ac.Position(), int(ac.Altitude())) {
			cb.Cleared = true // cancelled IFR inside it
		}
	}
	if !s.keyUpClassBApplies(ac) {
		cb.Avoiding, cb.Inside = false, false
		return
	}
	tcp, withHuman := s.keyUpWithHuman(ac)
	alt := ac.Altitude()

	if s.bravoAirspace.Inside(ac.Position(), int(alt)) {
		if !cb.Inside && withHuman {
			s.keyUpHint(ac, tcp, hintClassB, fmt.Sprintf("%s (VFR) is inside the Class B without a clearance: \"%s, cleared into "+
				"the %s Class Bravo airspace\" before it enters, or keep it clear (M03 SOP 4-1-2a, 7110.65 7-9-2)",
				ac.ADSBCallsign, ac.ADSBCallsign, s.keyUpCity()))
		}
		cb.Inside = true
		return
	}
	cb.Inside = false

	course := s.keyUpClassBCourse(ac)
	t, enters := s.keyUpBravoEntry(ac, course, alt, true)
	if !enters {
		if cb.Avoiding {
			s.keyUpClassBResume(ac)
		}
		return
	}
	// A pop-up waiting for its IFR clearance needn't ask: that covers it.
	popupWaiting := ac.KeyUp.Popup.Requested && !ac.KeyUp.Popup.Cleared
	if withHuman && ac.IsAssociated() && !popupWaiting && (!cb.Asked ||
		!cb.AskedAgain && !cb.AskedAt.IsZero() && s.State.SimTime.Sub(cb.AskedAt) > keyUpClassBAskAgain) {
		cb.AskedAgain = cb.Asked
		cb.Asked, cb.AskedAt = true, s.State.SimTime
		s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionClassBRequest)
	}
	if time.Duration(t)*time.Second > keyUpClassBAct {
		return
	}

	// Keep clear: under the shelf if it can stay VFR there, else turn. The
	// pilot's own doing, so at once (vice delays what a controller says).
	now := s.State.SimTime.NavTime()
	if ac.Nav.DeferredNavHeading != nil {
		return // a turn is coming
	}
	// Level off where it is (stop a climb), or lower.
	for below := float32(int(alt) / 100 * 100); below >= keyUpClassBMinAltitude; below -= 200 {
		if _, in := s.keyUpBravoEntry(ac, course, below, false); !in && alt-below < 2000 {
			// Low enough soon enough: about 700 ft/min, half the time ahead.
			if (alt-below)/700*60 < float32(t)/2 {
				ac.Nav.AssignAltitude(below, false, now, time.Minute)
				cb.Avoiding = true
				return
			}
			break
		}
	}
	magvar := ac.MagneticVariation()
	for _, d := range []float32{30, 60, 90, 120, 150, 180} {
		for _, sign := range []float32{1, -1} {
			hdg := math.TrueHeading(math.NormalizeHeading(float32(course) + sign*d))
			if _, in := s.keyUpBravoEntry(ac, hdg, alt, true); !in {
				ac.Nav.AssignHeading(math.TrueToMagnetic(hdg, magvar), av.TurnClosest, now, time.Minute)
				cb.Avoiding = true
				return
			}
		}
	}
}

// keyUpClassBResume puts an aircraft that kept clear of the Class B back on
// its way once it no longer has to: direct to its destination.
func (s *Sim) keyUpClassBResume(ac *Aircraft) {
	cb := &ac.KeyUp.ClassB
	dest := ac.ArrivalAirport
	if dest == "" {
		cb.Avoiding = false
		return
	}
	loc := ac.ArrivalAirportLocation()
	if _, in := s.keyUpBravoEntry(ac, math.Heading2LL(ac.Position(), loc), ac.Altitude(), true); in && !cb.Cleared {
		return // still in the way: keep flying the heading it has
	}
	cb.Avoiding = false
	s.keyUpDirectDestination(ac)
}

// keyUpDirectDestination sends an aircraft direct to its destination, or
// toward it if it is not a fix it can go direct to.
func (s *Sim) keyUpDirectDestination(ac *Aircraft) {
	now := s.State.SimTime.NavTime()
	if _, unable := ac.Nav.DirectFix(string(ac.ArrivalAirport), av.TurnClosest, now, time.Minute).(speech.UnableIntent); unable {
		hdg := math.TrueToMagnetic(math.Heading2LL(ac.Position(), ac.ArrivalAirportLocation()), ac.MagneticVariation())
		ac.Nav.AssignHeading(hdg, av.TurnClosest, now, time.Minute)
	}
}

// keyUpClassBRequestTransmission is the pilot asking for the clearance.
func (s *Sim) keyUpClassBRequestTransmission(ac *Aircraft) *speech.RadioTransmission {
	if ac.KeyUp.ClassB.AskedAgain {
		return speech.MakeContactTransmission("[still holding clear of the Bravo, any chance of that clearance?|" +
			"still waiting on the Bravo clearance]")
	}
	return speech.MakeContactTransmission("[request clearance into the Bravo|we'll need a Class Bravo clearance, " +
		"we'll stay clear until then|request Bravo clearance, holding clear of the Bravo for now]")
}

// keyUpClassBCommand handles "cleared into the Class Bravo airspace" (CLB)
// and "remain outside the Class Bravo airspace" (ROB).
func (s *Sim) keyUpClassBCommand(ac *Aircraft, command string) (speech.CommandIntent, bool) {
	if command != "CLB" && command != "ROB" {
		return nil, false
	}
	if ac.FlightRules != av.FlightRulesVFR {
		if command == "CLB" {
			return keyUpSayIntent{Text: "[we're IFR|roger, we're IFR]"}, true
		}
		return keyUpSayIntent{Text: "[remain outside the Bravo|roger, remain outside the Bravo]"}, true
	}
	cb := &ac.KeyUp.ClassB
	cb.Asked, cb.AskedAgain = true, true
	if command == "ROB" {
		cb.Cleared = false
		return keyUpSayIntent{Text: "[remain outside the Bravo|remain clear of the Bravo|we'll stay outside the Bravo]"}, true
	}
	cb.Cleared = true
	if cb.Avoiding {
		cb.Avoiding = false
		s.keyUpDirectDestination(ac)
	}
	return keyUpSayIntent{Text: "[cleared into the Bravo|cleared into the Class Bravo|into the Bravo]"}, true
}

// keyUpClassBRequestStill reports whether the request still applies.
func (ac *Aircraft) keyUpClassBRequestStill() bool {
	return ac.IsAirborne() && ac.FlightRules == av.FlightRulesVFR && !ac.KeyUp.ClassB.Cleared
}
