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
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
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
	VoidMinutes int
	HasVoid     bool
	// What was in the clearance, for the coach's CRAFT check.
	HasRoute, HasFrequency, HasSquawk bool

	ReadyAt     Time // when the pilot calls ready, once taxiing
	ReleasedAt  Time
	HeadingDone bool
	// ReportedAltitude is set if the pilot gave the altitude on the
	// airborne call (the readout is verified).
	ReportedAltitude bool
}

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
	return ac.KeyUp.Dep.Phase >= depCalled && ac.KeyUp.Dep.Phase <= depReleased && !ac.IsAirborne()
}

// keyUpClearanceTransmission is the pilot's call for the clearance.
func (s *Sim) keyUpClearanceTransmission(ac *Aircraft) *speech.RadioTransmission {
	dest := ac.ArrivalAirport
	if ac.FlightPlan != nil && ac.FlightPlan.ArrivalAirport != "" {
		dest = ac.FlightPlan.ArrivalAirport
	}
	return speech.MakeContactTransmission(
		"[on the ground at {airport}, IFR to {airport}, ready to copy|at {airport}, request IFR clearance to {airport}|"+
			"we're at {airport}, IFR to {airport}, ready to copy our clearance|on the ground at {airport} with a request for IFR to {airport}]",
		ac.DepartureAirport, dest)
}

// keyUpReadyTransmission is the pilot's call that it is ready to go.
func (s *Sim) keyUpReadyTransmission(ac *Aircraft) *speech.RadioTransmission {
	rwy := string(ac.DepartureRunway)
	return speech.MakeContactTransmission(
		"[ready for departure runway {rwy} at {airport}, number one|holding short runway {rwy} at {airport}, ready to go, number one|"+
			"number one runway {rwy} at {airport}, ready for release]",
		rwy, ac.DepartureAirport)
}

// keyUpAirborneTransmission is the departure's call once airborne: with
// its altitude most of the time, as vice's departures give it.
func (s *Sim) keyUpAirborneTransmission(ac *Aircraft) *speech.RadioTransmission {
	d := &ac.KeyUp.Dep
	if s.Rand.Float32() < 0.65 {
		d.ReportedAltitude = true
		alt := int(ac.Altitude()+50) / 100 * 100
		target := d.Altitude
		if target <= alt {
			return speech.MakeContactTransmission("[airborne {airport}, passing {alt}|off {airport}, climbing through {alt}]",
				ac.DepartureAirport, alt)
		}
		return speech.MakeContactTransmission(
			"[airborne {airport}, passing {alt} for {alt}|off {airport}, climbing through {alt} for {alt}|just departed {airport}, {alt} climbing {alt}]",
			ac.DepartureAirport, alt, target)
	}
	return speech.MakeContactTransmission("[airborne {airport}|off {airport}|just departed {airport}]", ac.DepartureAirport)
}

// keyUpDepartureCommand handles a command to an aircraft on the ground
// for its clearance or release. handled is false for anything else.
func (s *Sim) keyUpDepartureCommand(tcw TCW, callsign av.ADSBCallsign, command string) (intent speech.CommandIntent, handled bool, err error) {
	ac, ok := s.Aircraft[callsign]
	if !ok || !ac.keyUpOnGroundForClearance() {
		return nil, false, nil
	}
	d := &ac.KeyUp.Dep
	say := func(text string, args ...any) speech.CommandIntent { return keyUpSayIntent{Text: text, Args: args} }

	switch {
	case command == "CORQ":
		if d.Phase == depCalled {
			d.Phase = depStandby
		}
		return say("[standing by|roger, standing by|standing by for the clearance]"), true, nil

	case strings.HasPrefix(command, "CLRT"):
		d.ClearedTo = av.ICAOAirportCode(strings.TrimPrefix(command, "CLRT"))
		if d.ClearedTo == "" && ac.FlightPlan != nil {
			d.ClearedTo = ac.FlightPlan.ArrivalAirport
		}
		d.HasRoute, d.HasFrequency, d.HasSquawk = false, false, false
		if d.Phase < depCleared {
			d.Phase = depCleared
		}
		return say("[cleared to {airport}|cleared to the {airport} airport]", d.ClearedTo), true, nil

	case command == "ASF":
		d.HasRoute = true
		return say("as filed"), true, nil

	case strings.HasPrefix(command, "RVF"):
		d.HasRoute = true
		return say("radar vectors {fix}", strings.TrimPrefix(command, "RVF")), true, nil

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

	case command == "HFR":
		return say("hold for release"), true, nil

	case command == "ADVRDY":
		return say("[wilco|we'll advise ready|will call ready]"), true, nil

	case command == "FC" || command == "ADV":
		// To the advisory frequency: to taxi, or to depart.
		switch d.Phase {
		case depCleared, depStandby:
			d.Phase = depTaxiing
			d.ReadyAt = s.State.SimTime.Add(s.Rand.DurationRange(60*time.Second, 180*time.Second))
		}
		s.setControllerFrequency(ac, advisoryFrequency)
		return say("[frequency change approved|switching to advisory|over to advisory]"), true, nil

	case command == "REL":
		if err := s.ReleaseDeparture(tcw, callsign); err != nil {
			return nil, true, err
		}
		d.Phase, d.ReleasedAt = depReleased, s.State.SimTime
		return say("[released for departure|released]"), true, nil

	case strings.HasPrefix(command, "VOID"):
		d.HasVoid = true
		d.VoidMinutes = keyUpCommandNumber(strings.TrimPrefix(command, "VOID"))
		if d.VoidMinutes > 0 {
			return say("[void if not off in {num} minutes|clearance void in {num} minutes]", d.VoidMinutes), true, nil
		}
		return say("[understand the void time|copy the void time]"), true, nil

	case strings.HasPrefix(command, "UECA"):
		if h := strings.TrimPrefix(command, "UECA"); h == "R" {
			d.Heading = -1
			return say("[runway heading upon entering controlled airspace|runway heading entering controlled airspace]"), true, nil
		} else {
			d.Heading = keyUpCommandNumber(h)
			return say("[heading {hdg} upon entering controlled airspace|fly heading {hdg} entering controlled airspace]", d.Heading), true, nil
		}

	case command == "ID":
		return say("ident"), true, nil
	}
	return nil, false, nil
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
	switch d.Phase {
	case depTaxiing:
		if !d.ReadyAt.IsZero() && now.After(d.ReadyAt) {
			d.Phase = depReadyCalled
			s.setControllerFrequency(ac, d.TCP)
			s.enqueuePilotTransmission(ac.ADSBCallsign, d.TCP, PendingTransmissionReadyForDeparture)
		}

	case depReleased:
		if !ac.IsAirborne() {
			return
		}
		d.Phase = depAirborne
		fallthrough

	case depAirborne:
		// "Upon entering controlled airspace": a few hundred feet up, the
		// shortest way to the heading, and the cleared altitude.
		if d.HeadingDone || ac.Altitude() < s.airportElevation(ac.DepartureAirport)+600 {
			return
		}
		d.HeadingDone = true
		if d.Heading > 0 {
			ac.AssignHeading(d.Heading, av.TurnClosest, now, 0)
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
	if d := &ac.KeyUp.Dep; d.Phase >= depReleased && d.Phase < depRadarContact {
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
	if has("CLRT") {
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
