// sim/keyup_autocontrol.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// The background controller (Sam, 14-12): KeyUp's home screen shows a live,
// dimmed STARS scope of a sim that nobody works. vice's routes only carry
// altitudes, headings, speeds and handoffs, so departures and center
// traffic look after themselves, but arrivals into a TRACON that nobody
// works would never be cleared for an approach. With
// LaunchConfig.KeyUpAutoControl set, the sim works the human positions
// itself, simply:
//
//   - it accepts handoffs and takes the pilots' calls;
//   - an arrival flies its STAR first (BNA's downwind at 8000, say), is told
//     to expect the approach of the runway in use, descends toward the
//     approach's first altitude, and once its STAR is done or it is close,
//     goes direct to the intermediate fix and is cleared for the approach;
//     all of an airport's arrivals land on one runway, cleared one by one
//     about 5 NM apart; one that has to wait flies
//     out parallel to the final, like an extended downwind, until it is
//     its turn; one close behind another slows to the speed of the one
//     ahead (and a bit more when close);
//     on short final it goes to tower;
//   - a departure climbs, and away from the airport it is handed off to
//     center and switched.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

// keyUpAutoAircraft is what the background controller keeps of an
// aircraft.
type keyUpAutoAircraft struct {
	approach  string // the approach it was told to expect
	descended bool
	cleared   bool
	extended  bool // waiting for its turn, it was sent out parallel to the final
	speed     int  // the speed it was given to keep behind another, if any
	toTower   bool
	climbed   bool
	handoffTo TCP
	switched  bool
	failedAt  Time // the last command it would not take; tried again later
}

const keyUpAutoInterval = 2 * time.Second

// keyUpAutoTrace, if set, is told each command the background controller
// gives (for tests).
var keyUpAutoTrace func(ac *Aircraft, cmd string, err error)

func (s *Sim) keyUpAutoControl() {
	if !s.State.LaunchConfig.KeyUpAutoControl {
		return
	}
	now := s.State.SimTime
	if now.Before(s.keyUpAutoNext) {
		return
	}
	s.keyUpAutoNext = now.Add(keyUpAutoInterval)
	if s.keyUpAuto == nil {
		s.keyUpAuto = make(map[av.ADSBCallsign]*keyUpAutoAircraft)
	}

	tcw := TCW(s.ScenarioRootPosition())
	ours := func(pos ControlPosition) bool {
		return pos != "" && s.ScenarioDefaultConsolidation.IsHumanPosition(pos) && (s.KeyUpCab == nil || !s.KeyUpCab.isCabPos(pos))
	}

	// Nobody listens: take every pilot's call.
	for range 20 {
		pt := s.NextPilotTransmission(tcw)
		if pt == nil || !s.TakePilotTransmission(tcw, *pt) {
			break
		}
	}

	run := func(ac *Aircraft, st *keyUpAutoAircraft, cmd string) bool {
		res := s.RunControlCommands(tcw, ac.ADSBCallsign, cmd, 0, 0, "", false)
		if keyUpAutoTrace != nil {
			keyUpAutoTrace(ac, cmd, res.Error)
		}
		if res.Error != nil {
			st.failedAt = now
			return false
		}
		return true
	}

	for _, callsign := range util.SortedMapKeys(s.Aircraft) {
		ac := s.Aircraft[callsign]
		if ac == nil || ac.Cab != nil {
			continue
		}
		fp := s.aircraftFlightPlan(ac)
		st, ok := s.keyUpAuto[callsign]
		if !ok {
			st = &keyUpAutoAircraft{}
			s.keyUpAuto[callsign] = st
		}
		if fp == nil {
			continue
		}

		// Handoffs to us are taken at once.
		if ours(fp.HandoffController) && !ours(fp.TrackingController) {
			_ = s.AcceptHandoff(tcw, fp.ACID)
			continue
		}
		// Handed off to center: switch it once center has it.
		if st.handoffTo != "" && !st.switched && ours(ac.ControllerFrequency) &&
			TCP(fp.TrackingController) == st.handoffTo {
			run(ac, st, "FC")
			st.switched = true
			continue
		}
		if !ours(fp.TrackingController) || !ours(ac.ControllerFrequency) {
			continue
		}
		// A command it would not take is tried again in a while.
		if !st.failedAt.IsZero() && now.Sub(st.failedAt) < 20*time.Second {
			continue
		}

		switch ac.TypeOfFlight {
		case av.FlightTypeArrival:
			s.keyUpAutoArrival(ac, st, run)
		case av.FlightTypeDeparture, av.FlightTypeOverflight:
			s.keyUpAutoOutbound(ac, fp, st, run, tcw)
		}
	}

	// Forget the aircraft that are gone.
	for callsign := range s.keyUpAuto {
		if _, ok := s.Aircraft[callsign]; !ok {
			delete(s.keyUpAuto, callsign)
		}
	}
}

// keyUpAutoArrival works an arrival on our frequency.
func (s *Sim) keyUpAutoArrival(ac *Aircraft, st *keyUpAutoAircraft, run func(*Aircraft, *keyUpAutoAircraft, string) bool) {
	ap := s.State.Airports[ac.ArrivalAirport]
	if ap == nil {
		return
	}
	dist := math.NMDistance2LL(ac.Position(), ap.Location)

	if st.approach == "" {
		// One runway for all of an airport's arrivals: on parallel
		// runways two streams met side by side at the fixes (Sam, 15-12:
		// spacing; and a fuller final box). An arrival expecting a
		// crossing runway (Memphis 27 with 36L/36R) keeps its own: a
		// stream per runway direction.
		if s.keyUpAutoStream == nil {
			s.keyUpAutoStream = make(map[string]string)
		}
		stream := string(ac.ArrivalAirport)
		if a := ap.Approaches[ac.Nav.Approach.AssignedId]; a != nil {
			stream += "/" + strings.TrimRight(a.Runway, "LCR")
		}
		id := s.keyUpAutoStream[stream]
		if id == "" {
			id = ac.Nav.Approach.AssignedId
		}
		if id == "" {
			id = s.choosePilotsApproach(ac, "", "")
		}
		if id == "" {
			id = s.keyUpAutoPickApproach(ac, ap)
		}
		if id == "" {
			return
		}
		s.keyUpAutoStream[stream] = id
		if ac.Nav.Approach.AssignedId != id && !run(ac, st, "E"+id) {
			return
		}
		st.approach = id
		return
	}
	appr := ap.Approaches[st.approach]
	if appr == nil {
		return
	}
	fix, fixAlt := keyUpAutoIntermediateFix(appr)
	if fix == nil {
		return
	}

	// Down toward the approach's first altitude.
	if !st.descended && dist < 45 {
		alt := fixAlt
		if alt <= 0 {
			alt = float32(db.Lookups{}.AirportElevation(ac.ArrivalAirport)) + 3000
		}
		alt = math.Clamp(float32(int(alt+99)/100*100), 2000, 10000)
		if cur, ok := ac.Nav.AssignedAltitude(); !ok || cur > alt {
			if !run(ac, st, "D"+strconv.Itoa(int(alt)/100)) {
				return
			}
		}
		st.descended = true
		return
	}

	// Cleared once its STAR is done or it is close in.
	// (A STAR that ends on a downwind may end well past the field, so the
	// last fix or two of it count as done.)
	_, onHeading := ac.Nav.AssignedHeading()
	routeDone := len(ac.Nav.Waypoints) <= 2 || onHeading
	fixDist := math.NMDistance2LL(ac.Position(), fix.Location)
	if !st.cleared && st.descended && (routeDone || dist < 20 || fixDist < 8) {
		// Not while it would join within 5 NM of one already cleared for
		// the airport, ahead or behind, on any of its approaches: one
		// stream, parallel runways too (Sam, 14-12: on HSV's parallels and
		// at the fix they came too close). Meanwhile it flies out parallel
		// to the final, and the gap opens (Sam, 15-12: they flew off at
		// 3000 in whatever direction they had).
		// Already inside the intermediate fix, it joins at the final
		// approach fix rather than turning back out to the IF, head on into
		// the others (Sam, 15-12).
		join := fix
		if faf := keyUpAutoFAF(appr); faf != nil && dist < math.NMDistance2LL(fix.Location, ap.Location)-0.5 &&
			dist > math.NMDistance2LL(faf.Location, ap.Location)+1 {
			join = faf
		}
		joinDist := math.NMDistance2LL(ac.Position(), join.Location)
		mine := joinDist + math.NMDistance2LL(join.Location, ap.Location)
		wait := false
		for cs, other := range s.keyUpAuto {
			o := s.Aircraft[cs]
			if o == nil || o == ac || !other.cleared || o.ArrivalAirport != ac.ArrivalAirport {
				continue
			}
			if d := mine - keyUpAutoToGo(o, other.approach, ap); d > -5 && d < 5 {
				wait = true // (it still gets the speed below)
				break
			}
		}
		if !wait {
			if run(ac, st, "D"+join.Fix+" CSI"+st.approach) {
				st.cleared = true
			}
			return
		}
		if !st.extended {
			out := math.TrueToMagnetic(math.Heading2LL(ap.Location, fix.Location), ac.MagneticVariation())
			hdg := (int(float32(out)+0.5)+359)%360 + 1
			if run(ac, st, fmt.Sprintf("H%03d", hdg)) {
				st.extended = true
			}
		}
	}

	// Space it behind the arrival ahead to the same airport, by how much
	// further it has to fly (so also when they come from either side):
	// at most 180 kt inside 25 NM; less than 6 NM behind, no faster than
	// the one ahead, and less than 4 NM behind, slower still; back up to
	// 180 once the gap has opened to 7 NM (Sam, 14/15-12).
	if st.descended && dist > 5 {
		var lead *Aircraft
		gap := float32(1e9)
		if st.cleared {
			mine := keyUpAutoToGo(ac, st.approach, ap)
			for cs, other := range s.keyUpAuto {
				o := s.Aircraft[cs]
				if o == nil || o == ac || !other.cleared || o.ArrivalAirport != ac.ArrivalAirport {
					continue
				}
				if g := mine - keyUpAutoToGo(o, other.approach, ap); g > 0 && g < gap {
					lead, gap = o, g
				}
			}
		}
		spd := 180
		if lead != nil && gap < 7 {
			spd = st.speed // between 6 and 7 NM: as it is
			if gap < 6 || spd == 0 {
				spd = min(180, int(lead.Nav.FlightState.IAS)/10*10)
			}
			if gap < 4 {
				spd -= 20
			}
		}
		spd = max(spd, 130)
		// Not faster than it flies now, unless it was slowed down before
		// (a slow airplane is not sped up).
		faster := float32(spd) > ac.Nav.FlightState.IAS+5
		if (dist < 25 || lead != nil) && (!faster || st.speed != 0) {
			if st.speed == 0 || spd <= st.speed-10 || spd >= st.speed+10 {
				if run(ac, st, "S"+strconv.Itoa(spd)) {
					st.speed = spd
				}
			}
		}
	}

	// Tower on short final.
	if st.cleared && !st.toTower && dist < 8 {
		run(ac, st, "TO")
		st.toTower = true // once is enough, whether or not there is a tower
	}
}

// keyUpAutoToGo is about how far an arrival cleared for an approach has
// still to fly to the airport: by way of the approach's intermediate fix
// if it has not passed it, else straight there.
func keyUpAutoToGo(ac *Aircraft, approach string, ap *av.Airport) float32 {
	var fix *av.Waypoint
	if appr := ap.Approaches[approach]; appr != nil {
		fix, _ = keyUpAutoIntermediateFix(appr)
	}
	if fix == nil {
		return math.NMDistance2LL(ac.Position(), ap.Location)
	}
	for _, wp := range ac.Nav.Waypoints {
		if wp.Fix == fix.Fix {
			return math.NMDistance2LL(ac.Position(), fix.Location) + math.NMDistance2LL(fix.Location, ap.Location)
		}
	}
	return math.NMDistance2LL(ac.Position(), ap.Location)
}

// keyUpAutoFAF is the approach's final approach fix, if it has one.
func keyUpAutoFAF(appr *av.Approach) *av.Waypoint {
	for i := range appr.Waypoints {
		for j := range appr.Waypoints[i] {
			if appr.Waypoints[i][j].FAF() {
				return &appr.Waypoints[i][j]
			}
		}
	}
	return nil
}

// keyUpAutoPickApproach picks an approach for an arrival whose route feeds
// none (its STAR ends in vectors): an ILS, else another instrument
// approach, to a runway in use, the one whose intermediate fix is nearest.
func (s *Sim) keyUpAutoPickApproach(ac *Aircraft, ap *av.Airport) string {
	inUse := func(rwy string) bool {
		for _, ar := range s.State.ArrivalRunways {
			if ar.Airport == ac.ArrivalAirport && ar.Runway.Base() == rwy {
				return true
			}
		}
		return false
	}
	best, bestILS, bestDist := "", false, float32(1e9)
	for _, id := range util.SortedMapKeys(ap.Approaches) {
		appr := ap.Approaches[id]
		if appr.Type == av.VisualApproach || appr.Type == av.ChartedVisualApproach || !inUse(appr.Runway) {
			continue
		}
		fix, _ := keyUpAutoIntermediateFix(appr)
		if fix == nil {
			continue
		}
		ils := appr.Type == av.ILSApproach
		d := math.NMDistance2LL(ac.Position(), fix.Location)
		if (ils && !bestILS) || (ils == bestILS && d < bestDist) {
			best, bestILS, bestDist = id, ils, d
		}
	}
	return best
}

// keyUpAutoIntermediateFix is where an arrival joins the approach: the
// intermediate fix, else the fix before the final approach fix, else its
// first fix; with the altitude to be at there, if the chart gives one.
func keyUpAutoIntermediateFix(appr *av.Approach) (*av.Waypoint, float32) {
	var best *av.Waypoint
	for i := range appr.Waypoints {
		wps := appr.Waypoints[i]
		for j := range wps {
			if wps[j].IF() {
				best = &wps[j]
				break
			}
			if wps[j].FAF() && j > 0 && best == nil {
				best = &wps[j-1]
			}
		}
		if best != nil {
			break
		}
	}
	if best == nil {
		for i := range appr.Waypoints {
			if len(appr.Waypoints[i]) > 0 {
				best = &appr.Waypoints[i][0]
				break
			}
		}
	}
	if best == nil {
		return nil, 0
	}
	var alt float32
	if best.HasAltitudeRestriction() {
		// The lower bound ("at or above 3000" is 3000), else the upper.
		r := best.AltRestriction
		alt = util.Select(r.Range[0] > 0, r.Range[0], r.Range[1])
		if alt > 12000 {
			alt = 0
		}
	}
	return best, alt
}

// keyUpAutoOutbound works a departure (or an overflight) on our frequency:
// it climbs, and away from the airport goes to center.
func (s *Sim) keyUpAutoOutbound(ac *Aircraft, fp *FlightPlan, st *keyUpAutoAircraft,
	run func(*Aircraft, *keyUpAutoAircraft, string) bool, tcw TCW) {
	if !st.climbed {
		alt := min(max(fp.RequestedAltitude, 5000), 11000)
		if ac.TypeOfFlight == av.FlightTypeOverflight {
			alt = int(ac.Altitude())
		}
		if cur, ok := ac.Nav.AssignedAltitude(); !ok || int(cur) < alt {
			if !run(ac, st, "C"+strconv.Itoa(alt/100)) {
				return
			}
		}
		st.climbed = true
		return
	}

	ref := s.State.Airports[ac.DepartureAirport]
	far := ac.Altitude() > 9000
	if ref != nil && math.NMDistance2LL(ac.Position(), ref.Location) > 18 {
		far = true
	}
	if !far {
		return
	}

	if st.handoffTo == "" {
		to := s.keyUpAutoCenterFor(ac)
		if to == "" {
			return
		}
		if err := s.HandoffTrack(tcw, fp.ACID, to); err != nil {
			st.failedAt = s.State.SimTime
			return
		}
		st.handoffTo = to
	}
}

// keyUpAutoCenterFor is the center position an aircraft leaving goes to:
// the one its route hands it to, else the first center position.
func (s *Sim) keyUpAutoCenterFor(ac *Aircraft) TCP {
	for _, h := range ac.Nav.Waypoints.HandoffControllers() {
		if tcp := TCP(h); s.isVirtualController(ControlPosition(tcp)) {
			return tcp
		}
	}
	// A center position that is on (KeyUp's handoffs go only to those).
	for _, tcp := range s.VirtualControllers {
		if ctrl, ok := s.ControlPositions[tcp]; ok && ctrl.ERAMFacility {
			return tcp
		}
	}
	return ""
}

// KeyUpBackgroundTraffic sets a launch configuration up for the home
// screen's background: worked by the sim itself, only IFR traffic to and
// from the main airport (the one with the most arrivals), at a calm rate,
// and nothing that needs a human (no satellites, VFR, flight following,
// pop-ups, overflights, go-arounds or emergencies). The maps are changed in
// place, so give it a copy.
func KeyUpBackgroundTraffic(lc *LaunchConfig, arrivalsPerHour, departuresPerHour float32) {
	lc.KeyUpAutoControl = true
	lc.KeyUpPopupRate, lc.VFFRequestRate, lc.KeyUpDiversionRate = 0, 0, 0
	lc.EmergencyAircraftRate, lc.GoAroundRate = 0, 0
	lc.EnableTowerGoArounds = false
	// A few VFR targets around, no more.
	lc.DepartureRateScale, lc.InboundFlowRateScale, lc.VFRDepartureRateScale = 1, 1, 0.1

	// The main airport: the most arrivals.
	byAirport := map[string]float32{}
	for _, rates := range lc.InboundFlowRates {
		for ap, r := range rates {
			if ap != "overflights" {
				byAirport[ap] += r
			}
		}
	}
	main, most := "", float32(-1)
	for _, ap := range util.SortedMapKeys(byAirport) {
		if byAirport[ap] > most {
			main, most = ap, byAirport[ap]
		}
	}

	var arrTotal float32
	for _, rates := range lc.InboundFlowRates {
		for ap := range rates {
			if ap != main {
				rates[ap] = 0
			} else {
				arrTotal += rates[ap]
			}
		}
	}
	if arrTotal > 0 {
		for _, rates := range lc.InboundFlowRates {
			if r, ok := rates[main]; ok {
				rates[main] = r * arrivalsPerHour / arrTotal
			}
		}
	}

	var depTotal float32
	for ap, rwys := range lc.DepartureRates {
		for _, cats := range rwys {
			for cat, r := range cats {
				if string(ap) != main {
					cats[cat] = 0
				} else {
					depTotal += r
				}
			}
		}
	}
	if rwys, ok := lc.DepartureRates[av.ICAOAirportCode(main)]; ok && depTotal > 0 {
		for _, cats := range rwys {
			for cat, r := range cats {
				cats[cat] = r * departuresPerHour / depTotal
			}
		}
	}
}
