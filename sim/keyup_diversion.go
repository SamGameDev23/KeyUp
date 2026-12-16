// sim/keyup_diversion.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: diversions (Sam, 16-12). An ordinary IFR arrival to or departure
// from the facility's airport, on its STAR or SID like any other, now and
// then has an engine failure or a medical emergency and asks to divert to
// an airport of the facility (most often Nashville or one of the
// satellites, never where it was going anyway). The controller clears it:
//
//	"AAL123, cleared to the Smyrna airport via fly heading 240, descend and
//	maintain 3,000, expect the ILS runway 32 approach"
//
// or, instead of the approach, "advise when you have the weather and
// approach request" (vice's ADVWX), which has the pilot call back with the
// approach it wants; "say approach request" (SAYAPP) has it say so at once. From the clearance
// on it is an arrival to that airport, worked like any other. No emergency
// services and nothing else around it.
//
// The rate, an hour, is LaunchConfig.KeyUpDiversionRate; New simulation
// offers it only in the consolidated scenarios.

import (
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/nav"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// KeyUpDiversion is an aircraft's diversion.
type KeyUpDiversion struct {
	// WithUserSince is when it was first on a human controller's frequency
	// and track; it asks no sooner than a while after.
	WithUserSince Time
	// Requested is set once it asked, Airport where to and Reason why.
	Requested bool
	Airport   av.ICAOAirportCode
	Reason    string
	// Cleared once the controller cleared it there; ConfirmLimit is a
	// clearance limit other than the one it asked for, which it had the
	// controller confirm: said again, it takes it.
	Cleared      bool
	ConfirmLimit av.ICAOAirportCode
	// WeatherCallAt is when the pilot calls back with the weather and the
	// approach it wants, if the controller asked for that.
	WeatherCallAt Time
}

// The airports a diversion goes to most often (Sam, 16-12), and how often
// it is one of them rather than another airport of the facility.
var keyUpDiversionPreferred = []av.ICAOAirportCode{"KJWN", "KBNA", "KMQY", "KXNX", "KMBT"}

const keyUpDiversionPreferredShare = 0.8

// keyUpDiversionSpawn asks for a diversion now and then.
func (s *Sim) keyUpDiversionSpawn() {
	rate := float32(s.State.LaunchConfig.KeyUpDiversionRate)
	if rate <= 0 || s.State.LaunchConfig.KeyUpAutoControl || s.prespawn {
		return
	}
	now := s.State.SimTime
	interval := func(lo, hi float32) time.Duration {
		minutes := 60 / rate * (lo + (hi-lo)*s.Rand.Float32())
		return time.Duration(minutes * float32(time.Minute))
	}
	if s.KeyUpNextDiversion.IsZero() {
		// Not in the first minutes of the session.
		s.KeyUpNextDiversion = now.Add(max(5*time.Minute, interval(0.4, 1)))
		return
	}
	if now.Before(s.KeyUpNextDiversion) {
		return
	}
	ac := s.keyUpDiversionCandidate()
	if ac == nil {
		s.KeyUpNextDiversion = now.Add(30 * time.Second)
		return
	}
	d := &ac.KeyUp.Div
	d.Requested, d.Airport = true, s.keyUpDiversionAirport(ac)
	reasons := []string{"[we're having|we've got] an engine failure", "we have a medical emergency on board",
		"we have a passenger with a medical emergency", "we've got an engine problem"}
	if ac.TypeOfFlight == av.FlightTypeDeparture {
		reasons = []string{"[we've had|we've got] an engine failure", "we've got an engine problem"}
	}
	d.Reason = reasons[s.Rand.Intn(len(reasons))]
	s.enqueuePilotTransmission(ac.ADSBCallsign, TCP(ac.ControllerFrequency), PendingTransmissionDiversionRequest)
	s.KeyUpNextDiversion = now.Add(interval(0.6, 1.4))
}

// keyUpDiversionCandidate picks an aircraft to divert: an IFR arrival to
// or departure from the facility's airport, with a human controller for a
// while, an arrival not yet cleared for an approach and not close in, a
// departure off the ground and climbing out.
func (s *Sim) keyUpDiversionCandidate() *Aircraft {
	var candidates []*Aircraft
	now := s.State.SimTime
	for _, callsign := range util.SortedMapKeys(s.Aircraft) {
		ac := s.Aircraft[callsign]
		d := &ac.KeyUp.Div
		if d.Requested || ac.FlightRules != av.FlightRulesIFR || !ac.IsAirborne() || ac.FlightPlan == nil ||
			d.WithUserSince.IsZero() || now.Sub(d.WithUserSince) < 90*time.Second {
			continue
		}
		if TCP(ac.ControllerFrequency) != TCP(ac.FlightPlan.TrackingController) {
			continue
		}
		switch {
		case ac.TypeOfFlight == av.FlightTypeArrival && s.isMainAirport(ac.ArrivalAirport):
			if ac.Nav.Approach.Cleared || math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) < 15 {
				continue
			}
		case ac.TypeOfFlight == av.FlightTypeDeparture && s.isMainAirport(ac.DepartureAirport):
			if ac.Altitude() < ac.DepartureAirportElevation()+2500 {
				continue
			}
		default:
			continue
		}
		candidates = append(candidates, ac)
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[s.Rand.Intn(len(candidates))]
}

// keyUpDiversionUpdate runs once a second for each aircraft.
func (s *Sim) keyUpDiversionUpdate(ac *Aircraft) {
	d := &ac.KeyUp.Div
	if d.WithUserSince.IsZero() && ac.FlightPlan != nil && ac.IsAirborne() &&
		TCP(ac.ControllerFrequency) == TCP(ac.FlightPlan.TrackingController) {
		if _, ok := s.keyUpWithHuman(ac); ok {
			d.WithUserSince = s.State.SimTime
		}
	}
	if !d.WeatherCallAt.IsZero() && s.State.SimTime.After(d.WeatherCallAt) {
		d.WeatherCallAt = Time{}
		if tcp, ok := s.keyUpWithHuman(ac); ok {
			s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionDiversionWeather)
		}
	}
}

// keyUpDiversionAirport picks where an aircraft diverts to: most often
// one of the preferred airports, else any other airport of the facility
// with an instrument approach; never where it was going.
func (s *Sim) keyUpDiversionAirport(ac *Aircraft) av.ICAOAirportCode {
	usable := func(icao av.ICAOAirportCode) bool {
		if icao == ac.ArrivalAirport {
			return false
		}
		ap, ok := s.State.Airports[icao]
		return ok && ap != nil && s.keyUpDiversionApproach(icao) != ""
	}
	var preferred, others []av.ICAOAirportCode
	for _, icao := range keyUpDiversionPreferred {
		if usable(icao) {
			preferred = append(preferred, icao)
		}
	}
	for _, icao := range util.SortedMapKeys(s.State.Airports) {
		if usable(icao) && !slices.Contains(keyUpDiversionPreferred, icao) {
			others = append(others, icao)
		}
	}
	if len(preferred) > 0 && (len(others) == 0 || s.Rand.Float32() < keyUpDiversionPreferredShare) {
		return preferred[s.Rand.Intn(len(preferred))]
	}
	if len(others) > 0 {
		return others[s.Rand.Intn(len(others))]
	}
	return ac.DepartureAirport
}

// keyUpDiversionApproach is the approach a diverting pilot asks for at an
// airport: to a runway in use there if the scenario has one, else to the
// runway closest to the facility's flow (the wind); an ILS before an RNAV
// before the rest.
func (s *Sim) keyUpDiversionApproach(icao av.ICAOAirportCode) string {
	ap, ok := s.State.Airports[icao]
	if !ok || ap == nil {
		return ""
	}
	var inUse []string
	flow := float32(-1)
	for _, ar := range s.State.ArrivalRunways {
		if ar.Airport == icao {
			inUse = append(inUse, ar.Runway.Base())
		}
		if s.isMainAirport(ar.Airport) && flow < 0 {
			flow = keyUpRunwayHeading(ar.Runway.Base())
		}
	}
	rank := func(appr *av.Approach) int {
		switch appr.Type {
		case av.ILSApproach:
			return 0
		case av.RNAVApproach:
			return 1
		}
		return 2
	}
	best, bestScore := "", float32(1e9)
	for _, id := range util.SortedMapKeys(ap.Approaches) {
		appr := ap.Approaches[id]
		if appr.Type == av.VisualApproach || appr.Type == av.ChartedVisualApproach {
			continue
		}
		var score float32
		switch {
		case len(inUse) > 0:
			if !slices.Contains(inUse, appr.Runway) {
				score = 1000
			}
		case flow >= 0:
			score = math.HeadingDifference(keyUpRunwayHeading(appr.Runway), flow)
		}
		score += float32(rank(appr)) * 10
		if score < bestScore {
			best, bestScore = id, score
		}
	}
	return best
}

// keyUpRunwayHeading is a runway's heading from its number: "19" is 190.
func keyUpRunwayHeading(rwy string) float32 {
	n := keyUpCommandNumber(strings.TrimRight(rwy, "LRC"))
	return float32((n%36)*10 + util.Select(n%36 == 0, 360, 0))
}

// keyUpDiversionTransmission renders the diverting pilot's calls.
func (s *Sim) keyUpDiversionTransmission(ac *Aircraft, t PendingTransmissionType) *speech.RadioTransmission {
	d := &ac.KeyUp.Div
	switch t {
	case PendingTransmissionDiversionRequest:
		rt := speech.MakeContactTransmission(d.Reason+", "+
			"[request diversion to|we'd like to divert to|request to divert to] {airport}", d.Airport)
		rt.Type = speech.RadioTransmissionContact
		return rt
	case PendingTransmissionDiversionWeather:
		return speech.MakeContactTransmission("[we have the weather at {airport}|we've got the {airport} weather], "+
			s.keyUpDiversionRequestText(d.Airport), d.Airport)
	}
	return nil
}

// keyUpDiversionRequestText is "request the ILS runway 32 approach".
func (s *Sim) keyUpDiversionRequestText(icao av.ICAOAirportCode) string {
	id := s.keyUpDiversionApproach(icao)
	ap := s.State.Airports[icao]
	if id == "" || ap == nil || ap.Approaches[id] == nil {
		return "[request vectors for the visual|we'd like a visual approach]"
	}
	name := ap.Approaches[id].FullName
	return "[request the " + name + " approach|we'd like the " + name + " approach|request " + name + "]"
}

// keyUpDiversionCommand handles the controller's side of a diversion.
func (s *Sim) keyUpDiversionCommand(ac *Aircraft, command string) (speech.CommandIntent, bool) {
	d := &ac.KeyUp.Div
	if !d.Requested || !ac.IsAirborne() {
		return nil, false
	}
	say := func(text string, args ...any) speech.CommandIntent { return keyUpSayIntent{Text: text, Args: args} }

	switch {
	case strings.HasPrefix(command, "CLRT") && !d.Cleared:
		limit := av.ICAOAirportCode(strings.TrimPrefix(command, "CLRT"))
		if limit == "" {
			limit = d.Airport // the name not understood: the one asked for
		}
		if limit != d.Airport && limit != d.ConfirmLimit {
			if _, ok := s.State.Airports[limit]; !ok {
				return say("[say again the clearance limit|say again, cleared to which airport?]"), true
			}
			// Not where it asked to go: the pilot checks; said again, it
			// goes there.
			d.ConfirmLimit = limit
			return say("[confirm cleared to {airport}? we requested {airport}|"+
				"say again, did you say {airport}? we asked for {airport}]", limit, d.Airport), true
		}
		d.Airport, d.Cleared = limit, true
		s.keyUpDivert(ac, limit)
		return say("[cleared to {airport}|cleared to {airport}, thanks]", limit), true

	case command == "ADVWX": // "advise when you have the weather and approach request"
		d.WeatherCallAt = s.State.SimTime.Add(s.Rand.DurationRange(30*time.Second, 75*time.Second))
		return say("[wilco|will do|wilco, we'll get the weather]"), true

	case command == "SAYAPP": // "say approach request"
		return say(s.keyUpDiversionRequestText(d.Airport)), true
	}
	return nil, false
}

// keyUpDivert makes ac an arrival to airport: off its STAR or SID and its
// old approach, the flight plan's destination changed.
func (s *Sim) keyUpDivert(ac *Aircraft, airport av.ICAOAirportCode) {
	ac.DivertToAirport(airport)
	ac.STAR, ac.STARRunwayWaypoints, ac.SID = "", nil, ""
	ac.Nav.Approach = nav.Approach{}
	ac.Nav.FlightState.InitialDepartureClimb = false
	if fp := ac.FlightPlan; fp != nil {
		old := fp.ArrivalAirport
		if fp.ExitFix == string(old) || fp.ExitFix == faaID(old) || fp.TypeOfFlight == av.FlightTypeDeparture {
			fp.ExitFix = faaID(airport)
		}
		fp.ArrivalAirport = airport
		fp.TypeOfFlight = av.FlightTypeArrival
	}
}
