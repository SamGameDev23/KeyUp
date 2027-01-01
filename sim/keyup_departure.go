// sim/keyup_departure.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: IFR departures from airports without a tower, as in a ZME OTS
// (see "KeyUp - OTS gesprekken en specificatie", gesprek 1).
//
// A departure that vice holds for release asks the controller for its IFR
// clearance on the ground instead of appearing in a list:
//
//	P: "Nashville Departure, N512CJ, on the ground at Lebanon, IFR to
//	    Memphis, ready to copy."
//	C: ("Clearance on request, standby.")
//	C: "N512CJ, cleared to Memphis airport via radar vectors BNA then as
//	    filed, maintain 3000, departure on this frequency, squawk 4512,
//	    hold for release."                       → readback
//	C: "Readback correct, advise ready to go and number one for
//	    departure, frequency change approved."   → the pilot taxies on the
//	                                               advisory frequency
//	P: "Ready for departure runway 19 at Lebanon, number one."
//	C: "Released for departure, clearance void if not off in 5 minutes,
//	    if not off in 5 minutes advise Nashville Departure of intentions
//	    within 10 minutes, upon entering controlled airspace fly heading
//	    220, frequency change approved, call me when airborne."
//	P: (takes off within the void time, turns the short way to 220)
//	P: "Nashville Departure, N512CJ, airborne Lebanon(, passing 1,400 for
//	    3,000)."
//
// Clearance commands to such an aircraft on the ground (CLRT, ASF, RVF,
// D, A/C, DTF, SQ, HFR, ADVRDY, REL, VOID, UECA, FC, CORQ) are read back
// and remembered here rather than flown. The release is vice's
// (ReleaseDeparture), so one in, one out still applies.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// The steps of a departure from an airport without a tower.
const (
	depNone         = iota
	depCalled       // asked for its clearance
	depStandby      // told "clearance on request"
	depCleared      // has its clearance, holds for release
	depTaxiing      // told to advise ready; on the advisory frequency
	depReadyCalled  // called ready for departure
	depReleased     // released; takes off within the void time
	depAirborne     // airborne, flying the release heading
	depRadarContact // the controller has radar contact
)

// KeyUpDeparture is the state of an IFR departure from an airport without
// a tower.
type KeyUpDeparture struct {
	Phase int
	TCP   TCP

	ClearedTo   av.ICAOAirportCode
	Altitude    int // cleared altitude, feet
	Heading     int // upon entering controlled airspace; -1: runway heading
	HeadingTurn av.TurnDirection
	Expect      int // "expect ... after departure", feet
	Contacted   bool
	VoidMinutes int
	HasVoid     bool
	// VoidAt is when the release is void if the aircraft is not off, and
	// ReleaseAt the earliest it may go (7110.65 4-3-4; Matt Pharr's vice
	// release times, typed into KeyUp's flow). Zero if none was given.
	VoidAt, ReleaseAt Time
	// VoidChecked is set once it is decided whether the pilot misses the
	// void time (now and then, keyUpMissVoidChance); MissedVoid while the
	// pilot calls for a new release.
	VoidChecked, MissedVoid bool
	// RecallAt is when a pilot told to stand by or hold for release at the
	// runway calls ready again.
	RecallAt Time
	// CalledAt is when the clearance request was said and not answered
	// yet; Recalls how often the pilot asked again (Sam, 17-12).
	CalledAt Time
	Recalls  int
	// What was in the clearance, for the coach's CRAFT check.
	HasRoute, HasFrequency, HasSquawk bool

	ReadyAt     Time // when the pilot calls ready, once taxiing
	ReleasedAt  Time
	HeadingDone bool
	// ReportedAltitude is set if the pilot gave the altitude on the
	// airborne call (the readout is verified).
	ReportedAltitude bool

	// For a satellite with a tower: the tower asked for the release, its
	// operating initials, and what it is to say next on the landline.
	TowerRequested bool
	TowerInitials  string
	TowerReply     int

	// RadarContactAt is when the controller said "radar contact" (coach).
	RadarContactAt Time
	// For the coach, once airborne.
	AskedAltitude, ClimbHinted, OnItsWay, NavHinted bool
	// ArrivalChecked is set on an arrival once the one-in-one-out check
	// of its approach clearance is done.
	ArrivalChecked bool

	// AirborneAt is when the departure was first airborne; DirectAsked is
	// set once the pilot asked for a direct after a long time on a
	// heading.
	AirborneAt  Time
	DirectAsked bool
	// CenterAsked is set once a departure still not handed off to center
	// at the top of the TRACON's airspace asked about it.
	CenterAsked bool

	// For the transmission being run (keyUpDepartureTransmission):
	// holdFrequency keeps the pilot on the frequency; freqPending is set
	// when it stayed although the change was approved, and switchAfter
	// has it change after batchLast, the transmission's last command.
	holdFrequency, freqPending, switchAfter, addClearedTo bool
	batchFirst, batchLast                                 string
}

// keyUpClearanceRecall is how long a pilot waits for an answer to the
// clearance request before asking again.
const keyUpClearanceRecall = 150 * time.Second

// keyUpRequestClearance has a departure from an airport without a tower
// ask the controller for its IFR clearance, in place of vice's release
// request. It reports whether it did.
func (s *Sim) keyUpRequestClearance(ac *Aircraft, fp *FlightPlan) bool {
	if ac.FlightRules != av.FlightRulesIFR || !isUncontrolledAirport(ac.DepartureAirport) || fp == nil {
		return false
	}
	tcp := fp.InboundHandoffController
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return false
	}
	d := &ac.KeyUp.Dep
	if d.Phase != depNone {
		return true
	}
	d.Phase, d.TCP = depCalled, tcp
	s.setControllerFrequency(ac, tcp)
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionClearanceRequest)
	return true
}

// keyUpOnGroundForClearance reports whether the aircraft is on the ground
// at an airport without a tower, talking to the controller about its
// clearance and release.
func (ac *Aircraft) keyUpOnGroundForClearance() bool {
	if ac.IsAirborne() {
		return false
	}
	return ac.KeyUp.Dep.Phase >= depCalled && ac.KeyUp.Dep.Phase <= depReleased || ac.KeyUp.Dep.TowerRequested
}

// keyUpClearanceTransmission is the pilot's call for the clearance.
func (s *Sim) keyUpClearanceTransmission(ac *Aircraft) *speech.RadioTransmission {
	dest := ac.ArrivalAirport
	if ac.FlightPlan != nil && ac.FlightPlan.ArrivalAirport != "" {
		dest = ac.FlightPlan.ArrivalAirport
	}
	if ac.KeyUp.Dep.Recalls > 0 {
		// Asking again after no answer (Sam, 17-12).
		return speech.MakeContactTransmission(
			"[still on the ground at {airport}, waiting on our IFR clearance to {airport}|"+
				"we're still waiting on our IFR clearance at {airport}, IFR to {airport}|"+
				"at {airport}, request IFR to {airport}, ready to copy]",
			ac.DepartureAirport, dest)
	}
	return speech.MakeContactTransmission(
		"[on the ground at {airport}, IFR to {airport}, ready to copy|at {airport}, request IFR clearance to {airport}|"+
			"we're at {airport}, IFR to {airport}, ready to copy our clearance|on the ground at {airport} with a request for IFR to {airport}]",
		ac.DepartureAirport, dest)
}

// keyUpReadyTransmission is the pilot's call that it is ready to go.
func (s *Sim) keyUpReadyTransmission(ac *Aircraft) *speech.RadioTransmission {
	rwy := string(ac.DepartureRunway)
	if ac.KeyUp.Dep.MissedVoid {
		return speech.MakeContactTransmission(
			"[we didn't make our void time at {airport}, request a new release|"+
				"we weren't able to get off by the void time, request another release at {airport}|"+
				"we missed our void time at {airport}, still holding short runway {rwy}, request new release]",
			ac.DepartureAirport, ac.DepartureAirport, rwy)
	}
	return speech.MakeContactTransmission(
		"[ready for departure runway {rwy} at {airport}, number one|holding short runway {rwy} at {airport}, ready to go, number one|"+
			"number one runway {rwy} at {airport}, ready for release]",
		rwy, ac.DepartureAirport)
}

// keyUpAirborneTransmission is the departure's call once airborne: with
// its altitude most of the time, as vice's departures give it.
func (s *Sim) keyUpAirborneTransmission(ac *Aircraft, id uint64) *speech.RadioTransmission {
	d := &ac.KeyUp.Dep
	rt := speech.MakeContactTransmission("[airborne {airport}|off {airport}|just departed {airport}]", ac.DepartureAirport)
	// The heading it flies (Sam, 15-12, as in Matt Pharr's vice).
	switch {
	case d.Heading > 0:
		rt.Add("[heading {hdg}|turning heading {hdg}|on a {hdg} heading]", d.Heading)
	case d.Heading == -1:
		rt.Add("runway heading")
	}
	if keyUpAirborneWithAltitude(id) {
		alt := int(ac.Altitude()+50) / 100 * 100
		if target := d.Altitude; target > alt {
			rt.Add("[passing {alt} for {alt}|climbing through {alt} for {alt}|{alt} climbing {alt}]", alt, target)
		} else {
			rt.Add("[passing {alt}|climbing through {alt}]", alt)
		}
	}
	return rt
}

// keyUpDepartureCommand handles a command to an aircraft on the ground
// for its clearance or release. handled is false for anything else.
func (s *Sim) keyUpDepartureCommand(tcw TCW, callsign av.ADSBCallsign, command string) (intent speech.CommandIntent, handled bool, err error) {
	ac, ok := s.Aircraft[callsign]
	if !ok || !ac.keyUpOnGroundForClearance() {
		return nil, false, nil
	}
	if handled, err := s.keyUpTowerCommand(tcw, ac, command); handled || ac.KeyUp.Dep.TowerRequested {
		return nil, handled, err
	}
	d := &ac.KeyUp.Dep
	command, known := keyUpGroundCommand(command)
	if !known {
		// Not for an aircraft on the ground waiting for its clearance or
		// release: it is not flown.
		return keyUpSayIntent{Text: "[say again?|say again, we're still on the ground]"}, true, nil
	}
	var clearedTo speech.CommandIntent
	if d.addClearedTo && command == d.batchFirst {
		d.addClearedTo = false
		clearedTo, _, _ = s.keyUpRunGroundCommand(tcw, ac, "CLRT")
	}
	intent, handled, err = s.keyUpRunGroundCommand(tcw, ac, command)
	if clearedTo != nil && handled && err == nil {
		intent = keyUpIntents{clearedTo, intent}
	}
	if handled && err == nil && d.switchAfter && command == d.batchLast {
		// The transmission settled what was missing from the one that
		// approved the frequency change: the pilot changes now.
		d.switchAfter, d.freqPending = false, false
		s.keyUpToAdvisory(ac)
		intent = keyUpIntents{intent, keyUpSayIntent{Text: "[frequency change approved|switching to advisory]"}}
	}
	return intent, handled, err
}

// keyUpRunGroundCommand runs a clearance or release command to an
// aircraft on the ground (keyUpGroundCommand's form of it).
func (s *Sim) keyUpRunGroundCommand(tcw TCW, ac *Aircraft, command string) (intent speech.CommandIntent, handled bool, err error) {
	callsign := ac.ADSBCallsign
	d := &ac.KeyUp.Dep
	say := func(text string, args ...any) speech.CommandIntent { return keyUpSayIntent{Text: text, Args: args} }

	switch {
	case command == "CORQ":
		if d.Phase == depCalled {
			d.Phase = depStandby
		}
		return say("[standing by|roger, standing by|standing by for the clearance]"), true, nil

	case strings.HasPrefix(command, "CLRT"):
		limit := av.ICAOAirportCode(strings.TrimPrefix(command, "CLRT"))
		filed := ac.ArrivalAirport
		if fp := s.aircraftFlightPlan(ac); fp != nil && fp.ArrivalAirport != "" {
			filed = fp.ArrivalAirport
		}
		if limit != "" && filed != "" && limit != filed {
			// Another airport than the one filed: most likely a name the
			// speech recognition got wrong, so the pilot asks (Sam, 10-12).
			return say("[confirm cleared to the {airport} airport? we filed to {airport}|"+
				"say again the clearance limit, did you say {airport}? we're filed to {airport}]", limit, filed), true, nil
		}
		d.ClearedTo = util.Select(limit != "", limit, filed)
		d.HasRoute, d.HasFrequency, d.HasSquawk = false, false, false
		if d.Phase < depCleared {
			d.Phase = depCleared
		}
		return say("[cleared to {airport}|cleared to the {airport} airport]", d.ClearedTo), true, nil

	case command == "ASF":
		if d.Phase >= depCleared && d.HasRoute {
			// "As filed" again after the clearance (or heard in "advise
			// when", Sam 16-12): nothing new, nothing to read back.
			return nil, true, nil
		}
		d.HasRoute = true
		return say("as filed"), true, nil

	case strings.HasPrefix(command, "RVF?"):
		// The fix was not understood (speech/stt/phraseology_keyup.go).
		return say("[say again the routing|say again the route after radar vectors|I missed the fix after radar vectors, say again]"), true, nil

	case strings.HasPrefix(command, "RVF"):
		d.HasRoute = true
		fix, asFiled := strings.CutSuffix(strings.TrimPrefix(command, "RVF"), "/ASF")
		if asFiled {
			return say("radar vectors {fix}, then as filed", fix), true, nil
		}
		return say("radar vectors {fix}", fix), true, nil

	case strings.HasPrefix(command, "D") && len(command) > 1 && command != "DTF":
		// "Direct BNA, then as filed" in the clearance.
		d.HasRoute = true
		return say("direct {fix}", strings.TrimPrefix(command, "D")), true, nil

	case (strings.HasPrefix(command, "A") || strings.HasPrefix(command, "C")) && keyUpCommandNumber(command[1:]) > 0:
		d.Altitude = keyUpCommandNumber(command[1:]) * 100
		return say("[maintain {alt}|climb and maintain {alt}]", d.Altitude), true, nil

	case command == "DTF":
		d.HasFrequency = true
		return say("[departure this frequency|departure on this frequency]"), true, nil

	case strings.HasPrefix(command, "SQ"):
		code, err := av.ParseSquawk(strings.TrimPrefix(command, "SQ"))
		if err != nil {
			return nil, true, err
		}
		d.HasSquawk = true // the pilot squawks it once airborne, as vice's departures do
		return say("squawk {beacon}", code), true, nil

	case strings.HasPrefix(command, "HFR") || strings.HasPrefix(command, "STBY"):
		// At the runway: the pilot waits and calls again after the delay
		// given, or after five minutes (Sam, 15-12, as in Matt Pharr's
		// vice). In the clearance it is just part of it.
		hfr := strings.HasPrefix(command, "HFR")
		n := keyUpCommandNumber(strings.TrimPrefix(strings.TrimPrefix(command, "HFR"), "STBY"))
		if d.Phase == depReadyCalled || d.Phase == depReleased && ac.WaitingForLaunch {
			if d.Phase == depReleased {
				// A release taken back before the takeoff roll.
				ac.ReleaseTime = s.State.SimTime.Add(24 * time.Hour)
				d.Phase = depReadyCalled
				s.setControllerFrequency(ac, d.TCP)
			}
			d.RecallAt = s.State.SimTime.Add(time.Duration(util.Select(n > 0, n, 5)) * time.Minute)
			s.dropPendingContacts(ac.ADSBCallsign, PendingTransmissionReadyForDeparture)
		}
		switch {
		case n > 0 && hfr:
			m := keyUpMinutesWords(n)
			return say("[hold for release, expect " + m + "|holding for release, " + m + "]"), true, nil
		case n > 0:
			m := keyUpMinutesWords(n)
			return say("[standing by, " + m + "|roger, we'll wait " + m + "]"), true, nil
		case hfr:
			return say("hold for release"), true, nil
		}
		return say("[standing by|roger, standing by]"), true, nil

	case command == "ADVRDY":
		return say("[wilco|we'll advise ready|will call ready]"), true, nil

	case command == "FC" || command == "ADV":
		if d.Phase == depCalled || d.Phase == depStandby {
			// No clearance yet: the pilot does not leave without it (Sam,
			// 17-12: a pilot sent to advisory by mistake called ready
			// without one).
			return say("[we haven't received our IFR clearance yet|we still need our IFR clearance|" +
				"negative, we don't have our clearance yet]"), true, nil
		}
		if d.holdFrequency {
			// Part of the transmission was not understood, or the release
			// has no void time: the pilot stays to sort it out rather
			// than leave with half of it.
			d.freqPending = true
			return nil, true, nil
		}
		d.freqPending = false
		s.keyUpToAdvisory(ac)
		return say("[frequency change approved|switching to advisory|over to advisory]"), true, nil

	case command == "REL" || strings.HasPrefix(command, "RELIN") || strings.HasPrefix(command, "RELAT"):
		now := s.State.SimTime
		var at Time
		readback := say("[released for departure|released]")
		if n := keyUpCommandNumber(strings.TrimPrefix(command, "RELIN")); strings.HasPrefix(command, "RELIN") && n > 0 {
			at = now.Add(time.Duration(n) * time.Minute)
			m := keyUpMinutesWords(n)
			readback = say("[released in " + m + "|released for departure in " + m + "]")
		} else if hhmm := strings.TrimPrefix(command, "RELAT"); strings.HasPrefix(command, "RELAT") && len(hhmm) == 4 {
			at = keyUpNextZulu(now, keyUpCommandNumber(hhmm))
			z := keyUpSpokenZulu(hhmm)
			readback = say("[released at " + z + "|released for departure at " + z + "]")
		}
		if !at.IsZero() && !d.VoidAt.IsZero() && !d.VoidAt.After(at) {
			return say("[unable, the void time is before our release time|say again, the void time is before the release time]"), true, nil
		}
		if ac.Released {
			// Released again, after a missed void time or a release taken
			// back: the pilot goes now (or at the release time).
			ac.ReleaseTime = now
		} else if err := s.ReleaseDeparture(tcw, callsign); err != nil {
			return nil, true, err
		}
		if !at.IsZero() {
			// Not before the release time: vice launches it its usual
			// short while after ReleaseTime.
			ac.ReleaseTime = at
		}
		d.Phase, d.ReleasedAt, d.ReleaseAt = depReleased, now, at
		d.MissedVoid, d.VoidChecked, d.RecallAt = false, false, Time{}
		if !d.HasVoid {
			d.VoidAt = Time{}
		}
		return readback, true, nil

	case strings.HasPrefix(command, "VOIDZ"):
		hhmm := strings.TrimPrefix(command, "VOIDZ")
		d.HasVoid, d.VoidMinutes = true, 0
		d.VoidAt = keyUpNextZulu(s.State.SimTime, keyUpCommandNumber(hhmm))
		z := keyUpSpokenZulu(hhmm)
		return say("[void if not off by " + z + "|clearance void " + z + "|void time " + z + "]"), true, nil

	case strings.HasPrefix(command, "VOID"):
		d.HasVoid = true
		d.VoidMinutes = keyUpCommandNumber(strings.TrimPrefix(command, "VOID"))
		if d.VoidMinutes > 0 {
			d.VoidAt = s.State.SimTime.Add(time.Duration(d.VoidMinutes) * time.Minute)
			return say("[void if not off in {num} minutes|clearance void in {num} minutes]", d.VoidMinutes), true, nil
		}
		return say("[understand the void time|copy the void time]"), true, nil

	case strings.HasPrefix(command, "UECA"):
		h := strings.TrimPrefix(command, "UECA")
		if h == "R" {
			d.Heading = -1
			return say("[runway heading upon entering controlled airspace|runway heading entering controlled airspace]"), true, nil
		}
		d.Heading, d.HeadingTurn = keyUpCommandNumber(h), av.TurnClosest
		switch {
		case strings.HasSuffix(h, "L"):
			d.HeadingTurn = av.TurnLeft
			return say("[left heading {hdg} upon entering controlled airspace|turn left {hdg} entering controlled airspace]", d.Heading), true, nil
		case strings.HasSuffix(h, "R"):
			d.HeadingTurn = av.TurnRight
			return say("[right heading {hdg} upon entering controlled airspace|turn right {hdg} entering controlled airspace]", d.Heading), true, nil
		}
		return say("[heading {hdg} upon entering controlled airspace|fly heading {hdg} entering controlled airspace]", d.Heading), true, nil

	case strings.HasPrefix(command, "EXP"):
		d.Expect = keyUpCommandNumber(strings.TrimPrefix(command, "EXP")) * 100
		return say("[expect {alt} after departure|expect {alt} in ten]", d.Expect), true, nil

	case command == "ID":
		return say("ident"), true, nil

	}
	// AFF, ALTM, RCT, VR, SA: as for any aircraft.
	return nil, false, nil
}

// keyUpGroundCommand returns the form in which a command to an aircraft
// on the ground for its clearance or release is run, and whether it is
// one for such an aircraft at all. A heading ("fly heading 280" with the
// release) is the heading upon entering controlled airspace, and an
// altitude after "then" ("then as filed, maintain 3000") the one to
// maintain.
func keyUpGroundCommand(command string) (string, bool) {
	if command == "" {
		return command, false
	}
	digits := func(s string) bool {
		return len(s) == 3 && strings.Trim(s, "0123456789") == ""
	}
	switch {
	case len(command) == 4 && digits(command[1:]) && command[0] == 'H':
		return "UECA" + command[1:], true
	case len(command) == 4 && digits(command[1:]) && (command[0] == 'L' || command[0] == 'R'):
		return "UECA" + command[1:] + command[:1], true
	case (strings.HasPrefix(command, "TA") || strings.HasPrefix(command, "TC")) && keyUpCommandNumber(command[2:]) > 0:
		return command[1:], true
	}
	for _, c := range []string{"CORQ", "ASF", "DTF", "ADVRDY", "FC", "ADV", "REL", "ID",
		"AFF", "ALTM", "RCT", "VR", "SA"} {
		if command == c {
			return command, true
		}
	}
	for _, prefix := range []string{"CLRT", "RVF", "SQ", "VOID", "UECA", "EXP", "HFR", "STBY", "RELIN", "RELAT"} {
		if strings.HasPrefix(command, prefix) {
			return command, true
		}
	}
	if (command[0] == 'A' || command[0] == 'C') && keyUpCommandNumber(command[1:]) > 0 {
		return command, true
	}
	if command[0] == 'D' && len(command) > 1 && !strings.HasPrefix(command, "SAYAGAIN") {
		return command, true
	}
	return command, false
}

// keyUpDepartureTransmission looks at a whole transmission to an aircraft
// on the ground for its clearance or release before it is run: whether
// the pilot stays on the frequency for now, as it does when part of it
// was not understood or a release has no void time, and whether it
// changes frequency at the end of it because it settles what a
// transmission before it left open.
func (s *Sim) keyUpDepartureTransmission(callsign av.ADSBCallsign, commands []string) {
	ac, ok := s.Aircraft[callsign]
	if !ok || !ac.keyUpOnGroundForClearance() || ac.KeyUp.Dep.TowerRequested || len(commands) == 0 {
		return
	}
	d := &ac.KeyUp.Dep
	d.CalledAt = Time{} // the controller answered the clearance request
	problem, release, void, frequency := false, false, d.HasVoid, false
	clearance, clearedTo := false, false
	for _, c := range commands {
		c, known := keyUpGroundCommand(c)
		switch {
		case !known:
			problem = true
		case strings.HasPrefix(c, "CLRT"):
			clearedTo = true
		case c == "ASF" || strings.HasPrefix(c, "RVF") || c == "DTF" || (c == "HFR" && d.Phase < depReadyCalled) ||
			strings.HasPrefix(c, "SQ") || strings.HasPrefix(c, "EXP"):
			clearance = true
		case c == "REL" || strings.HasPrefix(c, "RELIN") || strings.HasPrefix(c, "RELAT"):
			release = true
		case strings.HasPrefix(c, "VOID"):
			void = true
		case c == "FC" || c == "ADV":
			frequency = true
		}
	}
	if release && !void {
		problem = true
	}
	d.holdFrequency = problem
	d.switchAfter = !problem && !frequency && d.freqPending
	d.batchLast, _ = keyUpGroundCommand(commands[len(commands)-1])
	// A clearance always starts with its limit: "cleared to <destination>"
	// is read back first even when it was not understood, from the flight
	// plan (Sam).
	d.batchFirst, _ = keyUpGroundCommand(commands[0])
	// Not once cleared: an "as filed" after the clearance is not a new one
	// (Sam, 16-12: it reset the frequency and squawk already given).
	d.addClearedTo = clearance && !clearedTo && d.Phase < depCleared
}

// keyUpToAdvisory sends the pilot to the advisory frequency: to taxi
// after the clearance, or to depart after the release.
func (s *Sim) keyUpToAdvisory(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	switch d.Phase {
	case depCalled, depCleared, depStandby:
		d.Phase = depTaxiing
		d.ReadyAt = s.State.SimTime.Add(s.Rand.DurationRange(60*time.Second, 180*time.Second))
	}
	s.setControllerFrequency(ac, advisoryFrequency)
}

// keyUpIntents is several readbacks of one command, in order.
type keyUpIntents []speech.CommandIntent

func (k keyUpIntents) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	for _, intent := range k {
		if intent != nil {
			intent.Render(rt, r)
		}
	}
}

// keyUpCommandNumber returns the leading digits of a command's argument, or
// 0.
func keyUpCommandNumber(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// keyUpDepartureUpdate moves a departure from an airport without a tower
// along: the ready call after taxiing, and the turn to the release heading
// once airborne.
func (s *Sim) keyUpDepartureUpdate(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	now := s.State.SimTime
	s.keyUpOneInOneOutHint(ac)
	if d.AirborneAt.IsZero() && ac.IsAirborne() && (d.Phase >= depReleased || d.TowerRequested) {
		d.AirborneAt = now
	}
	s.keyUpDepartureNavHint(ac)
	s.keyUpDirectRequest(ac)
	s.keyUpHandoffRequest(ac)
	switch d.Phase {
	case depCalled:
		// The clearance request not answered: the pilot asks again, at
		// most twice (Sam, 17-12).
		if !d.CalledAt.IsZero() && now.Sub(d.CalledAt) > keyUpClearanceRecall && d.Recalls < 2 {
			d.CalledAt = Time{}
			d.Recalls++
			s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionClearanceRequest)
		}

	case depTaxiing:
		if !d.ReadyAt.IsZero() && now.After(d.ReadyAt) {
			d.Phase = depReadyCalled
			s.setControllerFrequency(ac, d.TCP)
			s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionReadyForDeparture)
		}

	case depReadyCalled:
		// Told to stand by or hold for release: ready again after the
		// delay.
		if !d.RecallAt.IsZero() && now.After(d.RecallAt) {
			d.RecallAt = Time{}
			s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionReadyForDeparture)
		}

	case depReleased:
		if !ac.IsAirborne() {
			s.keyUpVoidTime(ac)
			return
		}
		d.Phase = depAirborne
		fallthrough

	case depAirborne, depRadarContact:
		if !d.Contacted && ac.Altitude() >= s.airportElevation(ac.DepartureAirport)+300 {
			d.Contacted = true
			if ac.DepartureContactAltitude != -1 {
				if fp := s.STARSComputer.lookupFlightPlanByACID(ACID(ac.ADSBCallsign)); fp != nil {
					s.contactDeparture(ac, fp)
				}
			}
		}
		// "Upon entering controlled airspace": a few hundred feet up, the
		// shortest way to the heading, and the cleared altitude.
		if d.HeadingDone || ac.Altitude() < s.airportElevation(ac.DepartureAirport)+600 {
			return
		}
		d.HeadingDone = true
		if d.Heading > 0 {
			turn := d.HeadingTurn
			if turn != av.TurnLeft && turn != av.TurnRight {
				turn = av.TurnClosest
			}
			ac.AssignHeading(d.Heading, turn, now, 0)
		}
		if d.Altitude > 0 {
			ac.AssignAltitude(d.Altitude, false, now, 0)
		}
	}
}

// airportElevation returns the field elevation, or 0 if unknown.
func (s *Sim) airportElevation(icao av.ICAOAirportCode) float32 {
	if ap, ok := db.DB.Airports[icao]; ok {
		return float32(ap.Elevation)
	}
	return 0
}

// keyUpSayIntent is a readback of words given as they are, for the
// clearance commands.
type keyUpSayIntent struct {
	Text string
	Args []any
}

func (k keyUpSayIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	rt.Add(k.Text, k.Args...)
}

// keyUpDepartureRadarContact notes the controller's radar contact with a
// departure from an airport without a tower: its airport is free for the
// next IFR operation.
func (s *Sim) keyUpDepartureRadarContact(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	if d.RadarContactAt.IsZero() {
		d.RadarContactAt = s.State.SimTime
	}
	if d.Phase >= depReleased && d.Phase < depRadarContact {
		d.Phase = depRadarContact
	}
}

// keyUpClearanceQuestions has the pilot ask for what a clearance or a
// release left out: CRAFT (the clearance limit is the command itself) and
// the void time.
func (s *Sim) keyUpClearanceQuestions(ac *Aircraft, executed []string, questions *[]coachQuestionIntent) {
	d := &ac.KeyUp.Dep
	has := func(prefix string) bool {
		return slices.ContainsFunc(executed, func(c string) bool { return strings.HasPrefix(c, prefix) })
	}
	// On the ground only: a pop-up's clearance in the air has no squawk,
	// departure frequency or "as filed" to ask for.
	if (has("CLRT") && !ac.IsAirborne()) || (ac.keyUpOnGroundForClearance() && !ac.KeyUp.Dep.TowerRequested &&
		(has("ASF") || has("RVF") || has("DTF") || has("HFR"))) {
		if !d.HasRoute {
			*questions = append(*questions, coachQuestionIntent{Text: "[confirm as filed?|and the route, as filed?]"})
		}
		if d.Altitude == 0 {
			*questions = append(*questions, coachQuestionIntent{Text: "[and what altitude?|say altitude to maintain?]"})
		}
		if !d.HasFrequency {
			*questions = append(*questions, coachQuestionIntent{Text: "[say departure frequency?|and the departure frequency?]"})
		}
		if !d.HasSquawk {
			*questions = append(*questions, coachQuestionIntent{Text: "[and the squawk?|say squawk code?]"})
		}
	}
	if has("REL") && !d.HasVoid {
		*questions = append(*questions, coachQuestionIntent{Text: "[say void time?|and the void time?]"})
	}
}

// KeyUp: releases asked for by the tower of a satellite (MQY, JWN) over
// the landline (gesprek 2):
//
//	T: "Nashville, Smyrna Tower, request release, N512CJ, runway 32."
//	C: "N512CJ released(, initials)" / "hold for release"
//	T: "512CJ released, rolling(, initials)." / "Holding N512CJ."
//
// The tower speaks in its own voice. The aircraft is shown in top-down
// mode from the request on; the controller radar identifies it off the
// runway.

// keyUpTowerRequestsRelease has the tower of a satellite ask for the
// release; it reports whether it did.
func (s *Sim) keyUpTowerRequestsRelease(ac *Aircraft, fp *FlightPlan) bool {
	if fp == nil || ac.Released || isUncontrolledAirport(ac.DepartureAirport) ||
		s.isMainAirport(ac.DepartureAirport) {
		return false
	}
	tcp := fp.InboundHandoffController
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return false
	}
	d := &ac.KeyUp.Dep
	if d.TowerRequested {
		return true
	}
	d.TowerRequested, d.TCP = true, tcp
	// On the controller's frequency so that the speech recognition knows
	// the callsign; the pilot has nothing to say until airborne.
	s.setControllerFrequency(ac, tcp)
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionTowerRelease)
	return true
}

// keyUpTowerVoice is the voice of the tower at the aircraft's departure
// airport.
func (s *Sim) keyUpTowerVoice(ac *Aircraft) string {
	return s.VoiceAssigner.GetVoice(av.ADSBCallsign("KEYUP_TWR_"+string(ac.DepartureAirport)), s.textRand)
}

// keyUpTowerTransmission is what the tower says on the landline.
func (s *Sim) keyUpTowerTransmission(ac *Aircraft, reply int) *speech.RadioTransmission {
	cs := speech.CallsignArg{Callsign: ac.ADSBCallsign}
	switch reply {
	case keyUpTowerReleased:
		return speech.MakeContactTransmission("[{callsign} released, rolling|released {callsign}, rolling|rolling {callsign}], "+
			ac.KeyUp.Dep.TowerInitials, cs)
	case keyUpTowerHolding:
		return speech.MakeContactTransmission("[holding {callsign}|roger, holding {callsign}|{callsign} holding], "+
			ac.KeyUp.Dep.TowerInitials, cs)
	}
	city := s.keyUpCity()
	return speech.MakeContactTransmission("["+city+"|"+city+" Approach], "+keyUpTowerName(ac.DepartureAirport)+
		" Tower, [request release|release request], {callsign}, runway {rwy}", cs, string(ac.DepartureRunway))
}

const (
	keyUpTowerRequest = iota
	keyUpTowerReleased
	keyUpTowerHolding
)

// keyUpTowerCommand handles "released" and "hold for release" for a
// departure the tower asked about.
func (s *Sim) keyUpTowerCommand(tcw TCW, ac *Aircraft, command string) (handled bool, err error) {
	d := &ac.KeyUp.Dep
	if !d.TowerRequested || ac.IsAirborne() {
		return false, nil
	}
	if d.TowerInitials == "" {
		letters := "ABCDEFGHJKLMNPRSTW"
		d.TowerInitials = string(letters[s.Rand.Intn(len(letters))]) + string(letters[s.Rand.Intn(len(letters))])
	}
	switch {
	case strings.HasPrefix(command, "RELIN") || strings.HasPrefix(command, "RELAT"):
		command = "REL" // a release time is the tower's to keep
	case strings.HasPrefix(command, "HFR"):
		command = "HFR"
	}
	switch command {
	case "REL":
		if ac.Released {
			return true, nil // already released and answered
		}
		if err := s.ReleaseDeparture(tcw, ac.ADSBCallsign); err != nil {
			return true, err
		}
		d.TowerReply = keyUpTowerReleased
	case "HFR":
		d.TowerReply = keyUpTowerHolding
	default:
		return false, nil
	}
	s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionTowerReply)
	return true, nil
}

// keyUpTower reports whether the transmission is a tower's, on the landline.
func (t PendingTransmissionType) keyUpTower() bool {
	return t == PendingTransmissionTowerRelease || t == PendingTransmissionTowerReply || t == PendingTransmissionCenterLine ||
		t == PendingTransmissionCabLine
}

// keyUpDepartureCoach checks what the controller says to a departure from
// an airport without a tower once it is airborne:
//   - asking its altitude when it already gave it (frequency time);
//   - a climb before its Mode C readout was verified, by its report or
//     by asking (no vertical separation on an unverified readout);
//   - whether it was put on its way (a direct, own navigation, on course
//     or a vector), checked a while after radar contact in the update.
func (s *Sim) keyUpDepartureCoach(ac *Aircraft, tcp TCP, executed []string) {
	d := &ac.KeyUp.Dep
	if !ac.IsAirborne() || ac.TypeOfFlight != av.FlightTypeDeparture {
		return
	}
	for _, cmd := range executed {
		switch {
		case cmd == "SA":
			if d.ReportedAltitude && !d.AskedAltitude {
				s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": already reported its altitude on the airborne call (unneeded frequency time)")
			}
			d.AskedAltitude = true
		case strings.HasPrefix(cmd, "C") && keyUpCommandNumber(cmd[1:]) > 0:
			if !d.ReportedAltitude && !d.AskedAltitude && !d.ClimbHinted {
				d.ClimbHinted = true
				s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": climb given before the Mode C readout was verified (ask \"say altitude\" first)")
			}
		case cmd == "RON" || cmd == "POC" || strings.HasPrefix(cmd, "D") && cmd != "DTF" ||
			(cmd[0] == 'H' || cmd[0] == 'L' || cmd[0] == 'R') && keyUpCommandNumber(cmd[1:]) > 0:
			d.OnItsWay = true
		}
	}
}

// keyUpDepartureNavHint is the hint for a departure still on its release
// heading a couple of minutes after radar contact.
func (s *Sim) keyUpDepartureNavHint(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	if d.OnItsWay || d.NavHinted || d.RadarContactAt.IsZero() || !ac.IsAirborne() ||
		ac.TypeOfFlight != av.FlightTypeDeparture || s.State.SimTime.Sub(d.RadarContactAt) < 2*time.Minute ||
		!s.keyUpOffRouteDeparture(ac) {
		return
	}
	hdg, onHeading := ac.Nav.AssignedHeading()
	if !onHeading {
		return // on its route
	}
	d.NavHinted = true
	s.keyUpCoachHint(TCP(ac.ControllerFrequency), string(ac.ADSBCallsign)+" is still on heading "+
		strconv.Itoa(int(hdg+0.5))+" since radar contact: a direct, own navigation, or a vector?")
}

// keyUpOffRouteDeparture reports whether a departure is one whose release
// heading leaves it off its route until the controller sends it on its
// way: from a satellite or an airport without a tower, without a SID. A
// departure on a SID (the facility's own, TAZMO5, KRSTA4...) flies the SID
// and gets neither the hint nor the request for a direct (Sam, 15-12).
func (s *Sim) keyUpOffRouteDeparture(ac *Aircraft) bool {
	return ac.SID == "" && !s.isMainAirport(ac.DepartureAirport)
}

// keyUpDirectRequestAfter is how long a departure flies its release
// heading before the pilot asks for a direct, if the controller has not
// sent it on its way.
const keyUpDirectRequestAfter = 2 * time.Minute

// keyUpDirectRequest has a departure from a satellite or an airport
// without a tower that is still on a heading a while after takeoff ask
// for a direct to the next fix of its route, as a pilot would.
func (s *Sim) keyUpDirectRequest(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	// Counted from radar contact, as agreed (and so that fast-forwarding
	// before the departure call doesn't set it off).
	if d.DirectAsked || d.OnItsWay || d.RadarContactAt.IsZero() || !ac.IsAirborne() ||
		ac.TypeOfFlight != av.FlightTypeDeparture || s.State.SimTime.Sub(d.RadarContactAt) < keyUpDirectRequestAfter ||
		!s.keyUpOffRouteDeparture(ac) {
		return
	}
	tcp := TCP(ac.ControllerFrequency)
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return // not talking to the user
	}
	// Still on a heading: not flying toward its next fix (an assigned
	// heading, or the heading the tower or the departure route gave it).
	fix := s.keyUpNextRouteFix(ac)
	loc, ok := db.DB.LookupWaypoint(fix)
	if fix == "" || !ok {
		return
	}
	course := math.TrueToMagnetic(math.Heading2LL(ac.Position(), loc), ac.Nav.FlightState.MagneticVariation)
	if math.HeadingDifference(course, ac.Nav.FlightState.Heading) < 15 {
		return
	}
	d.DirectAsked = true
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionDirectRequest)
	if !d.NavHinted {
		d.NavHinted = true
		s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+" asked for a direct after "+
			strconv.Itoa(int(keyUpDirectRequestAfter.Minutes()))+" minutes on its heading: send it on its way (a direct, own navigation, or a vector with its purpose)")
	}
}

// keyUpHandoffRequest has a departure the user still has at the top of
// the TRACON's airspace (keyUpTopAltitude) without a handoff ask about center, once, with a
// coach tip.
func (s *Sim) keyUpHandoffRequest(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	if d.CenterAsked || ac.TypeOfFlight != av.FlightTypeDeparture || !ac.IsAirborne() ||
		ac.Altitude() < float32(s.keyUpTopAltitude()-100) || !ac.IsAssociated() || ac.FlightPlan == nil {
		return
	}
	fp := ac.FlightPlan
	tcp := TCP(fp.TrackingController)
	if fp.HandoffController != "" || TCP(ac.ControllerFrequency) != tcp {
		return // handed off, or not on the frequency of who tracks it
	}
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return // not the user's
	}
	d.CenterAsked = true
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionCenterRequest)
	s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": at "+strconv.Itoa(s.keyUpTopAltitude())+
		" and not handed off to center yet: hand off before it leaves your airspace, and transfer communications once center has it")
}

// keyUpCenterRequestTransmission is the pilot asking about center.
func (s *Sim) keyUpCenterRequestTransmission(_ *Aircraft) *speech.RadioTransmission {
	return speech.MakeContactTransmission("[when can we expect center?|are we going to center soon?|any word on center?]")
}

// keyUpNextRouteFix is the first fix of the departure's route ahead.
func (s *Sim) keyUpNextRouteFix(ac *Aircraft) string {
	for _, wp := range ac.Nav.AssignedWaypoints() {
		if av.IsNamedFix(wp.Fix) && wp.Fix != string(ac.DepartureAirport) && wp.Fix != faaID(ac.DepartureAirport) {
			return wp.Fix
		}
	}
	if fp := s.aircraftFlightPlan(ac); fp != nil {
		for _, tok := range strings.Fields(fp.Route) {
			if av.IsNamedFix(tok) {
				if _, ok := db.DB.LookupWaypoint(tok); ok {
					return tok
				}
			}
		}
	}
	return ""
}

// keyUpDirectRequestTransmission is the pilot's request for a direct.
func (s *Sim) keyUpDirectRequestTransmission(ac *Aircraft) *speech.RadioTransmission {
	fix := s.keyUpNextRouteFix(ac)
	hdg, ok := ac.Nav.AssignedHeading()
	if !ok {
		hdg = ac.Nav.FlightState.Heading
	}
	h := (int(hdg+2.5) / 5) * 5 // as the pilot reads it off
	if h <= 0 {
		h += 360
	}
	// Each alternative names the heading first and then the fix: the
	// arguments are taken in the order the placeholders come.
	return speech.MakeContactTransmission("[still on heading {hdg}, request direct {fix}|"+
		"on heading {hdg}, request direct {fix} when able|heading {hdg}, any chance of direct {fix}?]", h, fix)
}

// keyUpOneInOneOutHint: an arrival to an airport without a tower cleared
// for its approach while a departure from it is released but not yet
// radar identified.
func (s *Sim) keyUpOneInOneOutHint(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	if d.ArrivalChecked || ac.FlightRules != av.FlightRulesIFR || !ac.Nav.Approach.Cleared ||
		!isUncontrolledAirport(ac.ArrivalAirport) {
		return
	}
	d.ArrivalChecked = true
	for _, callsign := range util.SortedMapKeys(s.Aircraft) {
		dep := s.Aircraft[callsign]
		if dep.DepartureAirport == ac.ArrivalAirport && dep.KeyUp.Dep.Phase >= depReleased &&
			dep.KeyUp.Dep.Phase < depRadarContact {
			s.keyUpCoachHint(TCP(ac.ControllerFrequency), string(ac.ADSBCallsign)+" cleared for the approach while "+
				string(callsign)+", released from "+faaID(ac.ArrivalAirport)+", is not radar identified yet (one in, one out)")
			return
		}
	}
}

// keyUpTowerName is how a satellite's tower is called.
func keyUpTowerName(ap av.ICAOAirportCode) string {
	if t, ok := keyUpTowerOf(ap); ok {
		return t.Name
	}
	if a, ok := db.DB.Airports[ap]; ok && a.Name != "" {
		return a.Name
	}
	return faaID(ap)
}

// keyUpAirborneWithAltitude reports whether the airborne call with the
// contact's ID gives the altitude: the same each time it is rendered.
func keyUpAirborneWithAltitude(id uint64) bool {
	return rand.New(id).Float32() < 0.65
}

// keyUpMissVoidChance is how often a pilot misses the void time of a
// release (Sam, 15-12: now and then, rare).
const keyUpMissVoidChance = 1.0 / 15

// keyUpVoidTime handles the void time of a released departure still on
// the ground: now and then the pilot doesn't make it, and once the void
// time has passed without the aircraft rolling, the pilot calls for a new
// release (7110.65 4-3-4; as in Matt Pharr's vice).
func (s *Sim) keyUpVoidTime(ac *Aircraft) {
	d := &ac.KeyUp.Dep
	now := s.State.SimTime
	if d.VoidAt.IsZero() || !ac.WaitingForLaunch {
		return // no void time, or already rolling
	}
	if !d.VoidChecked {
		d.VoidChecked = true
		if s.Rand.Float32() < keyUpMissVoidChance {
			// It won't make it: it goes only once released again.
			ac.ReleaseTime = d.VoidAt.Add(24 * time.Hour)
		}
	}
	if now.Before(d.VoidAt.Add(45 * time.Second)) {
		return
	}
	// The void time has passed: the release is void.
	ac.ReleaseTime = now.Add(24 * time.Hour)
	d.Phase, d.MissedVoid = depReadyCalled, true
	d.HasVoid, d.VoidAt, d.VoidMinutes, d.ReleaseAt = false, Time{}, 0, Time{}
	s.setControllerFrequency(ac, d.TCP)
	s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionReadyForDeparture)
}

// keyUpNextZulu returns the soonest UTC time hhmm after now, allowing for
// one that has just passed.
func keyUpNextZulu(now Time, hhmm int) Time {
	t := now.Time().UTC()
	z := time.Date(t.Year(), t.Month(), t.Day(), hhmm/100, hhmm%100, 0, 0, time.UTC)
	if z.Before(t.Add(-time.Hour)) {
		z = z.Add(24 * time.Hour)
	} else if z.After(t.Add(23 * time.Hour)) {
		z = z.Add(-24 * time.Hour)
	}
	return now.Add(z.Sub(t))
}

// keyUpDigitWords are the digits as a pilot says them.
var keyUpDigitWords = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "niner"}

// keyUpSpokenZulu is a time as the pilot reads it back: "one five four
// five".
func keyUpSpokenZulu(hhmm string) string {
	var spoken []string
	for _, c := range hhmm {
		if c >= '0' && c <= '9' {
			spoken = append(spoken, keyUpDigitWords[c-'0'])
		}
	}
	return strings.Join(spoken, " ")
}

// keyUpMinutesWords is "1 minute" or "5 minutes".
func keyUpMinutesWords(n int) string {
	if n == 1 {
		return "1 minute"
	}
	return strconv.Itoa(n) + " minutes"
}

// keyUpRouteWithSID puts the SID at the start of a departure's route, once:
// a filed route that already starts with it, or with another number of it
// ("TAZMO4"), had it twice ("TAZMO5 TAZMO5 BURME ...", Sam, 15-12).
func keyUpRouteWithSID(sid, route string) string {
	letters := func(s string) string { return strings.TrimRight(s, "0123456789") }
	fields := strings.Fields(route)
	for len(fields) > 0 && letters(fields[0]) == letters(sid) {
		fields = fields[1:]
	}
	return strings.Join(append([]string{sid}, fields...), " ")
}

// keyUpNotApproach reports whether a command that starts with C is one of
// KeyUp's and not an approach clearance, which the approach parser would
// take it for: "cleared to the X airport" (CLRT), "clearance on request"
// (CORQ), "cancel" (CXLR). Taken for an approach, the altitude in a
// clearance ran as one before an approach clearance and skipped KeyUp's
// own (Sam, 16-12: "climb and maintain 9,000" read back, then "and what
// altitude?").
func keyUpNotApproach(command string) bool {
	return strings.HasPrefix(command, "CLRT") || command == "CORQ" || command == "CXLR"
}

// keyUpNoAutoTrack reports whether a departure stays untracked until the
// controller starts its track: its airport is not one of the autotracked ones
// (Sam, 31-12). What a virtual controller works is always tracked. fp is its
// flight plan, or nil to have it looked up.
func (s *Sim) keyUpNoAutoTrack(ac *Aircraft, fp *FlightPlan) bool {
	if !s.State.LaunchConfig.KeyUpNoAutoTrack[ac.DepartureAirport] || !ac.IsDeparture() || ac.IsAssociated() {
		return false
	}
	if fp == nil {
		fp = s.STARSComputer.lookupFlightPlanBySquawk(ac.Squawk)
	}
	return fp == nil || !s.isVirtualController(ControlPosition(fp.TrackingController))
}
