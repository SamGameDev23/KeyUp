// sim/keyup_rubric.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: coach checks from Sam's S3 OTS rubric (12-12), as hints in the
// coach window:
//
//   - Safety alerts (B1, 7110.65 2-1-6): a low altitude alert (an IFR
//     aircraft below the MVA, or about to be) or a conflict alert (two IFR
//     aircraft about to come within 3 NM and 1,000 ft) not issued within
//     20 seconds with "low altitude alert" / "traffic alert".
//   - An altitude below the MVA assigned to an IFR aircraft (B11b).
//   - A vector off a climb via or descend via without an altitude (B11c).
//   - Loss of separation between IFR aircraft, 3 NM or 1,000 ft (B8).
//   - Traffic that is converging with one of the controller's aircraft and
//     was not called (B8b), and traffic at an airport without a tower when
//     an IFR arrival there is cleared for the approach (B19).
//   - An aircraft leaving the controller's airspace without a handoff or
//     point out (B3), and communications transferred before the handoff
//     was accepted (B7, 5-4-5).

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

// KeyUpRubric is what the rubric checks keep about an aircraft.
type KeyUpRubric struct {
	// When the controller last said "low altitude alert", "traffic
	// alert", or gave a traffic advisory to it.
	LowAltSaidAt, TrafficAlertSaidAt, TrafficCalledAt Time
	// VisualSepAt is when it was told to maintain visual separation.
	VisualSepAt Time
	// LAStart is when its low altitude alert started (zero when there is
	// none); LAHinted once the hint for it was given.
	LAStart  Time
	LAHinted bool
	// InAirspace once it was inside the controller's airspace; ExitHinted
	// once a hint about it leaving was given; PointedOut once it was
	// pointed out to center.
	InAirspace, ExitHinted, PointedOut bool
	// ApprTrafficChecked once its approach clearance was checked for
	// traffic at its airport.
	ApprTrafficChecked bool
}

// keyUpPair is what the rubric checks keep about two aircraft.
type keyUpPair struct {
	CAStart    Time
	CAHinted   bool
	SepHintAt  Time
	TAHinted   bool
	LastActive Time
}

// keyUpRubricMine is the controller's position that tracks ac, if a human
// one does and ac is flying.
func (s *Sim) keyUpRubricMine(ac *Aircraft) (TCP, bool) {
	if ac.FlightPlan == nil || !ac.IsAirborne() {
		return "", false
	}
	tcp := TCP(ac.FlightPlan.TrackingController)
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return "", false
	}
	return tcp, true
}

// keyUpAhead is where ac will be in secs seconds, and at what altitude, if
// it keeps its heading, speed and climb or descent.
func (s *Sim) keyUpAhead(ac *Aircraft, secs float32) (math.Point2LL, float32) {
	hdg := math.MagneticToTrue(ac.Heading(), ac.Nav.FlightState.MagneticVariation)
	p := math.Offset2LL(ac.Position(), hdg, ac.GS()*secs/3600)
	return p, ac.Altitude() + ac.Nav.FlightState.AltitudeRate*secs/60
}

// keyUpOnApproach reports whether ac is on an approach: cleared for one,
// a visual included, or with a visual assigned (Sam, 14-12: a low
// altitude alert on a visual approach).
func keyUpOnApproach(ac *Aircraft) bool {
	return ac.Nav.Approach.Cleared || strings.HasPrefix(ac.Nav.Approach.AssignedId, "_VIS")
}

// keyUpNearField reports whether ac is taking off or landing: low near its
// departure or arrival airport.
func keyUpNearField(ac *Aircraft) bool {
	if math.NMDistance2LL(ac.Position(), ac.DepartureAirportLocation()) < 5 &&
		ac.Altitude() < ac.DepartureAirportElevation()+1500 {
		return true
	}
	return math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) < 5 &&
		ac.Altitude() < ac.ArrivalAirportElevation()+1500
}

// keyUpRubricCoach checks a transmission that ran; called from keyUpCoach.
func (s *Sim) keyUpRubricCoach(ac *Aircraft, before keyUpCoachState, executed []string, said string) {
	r := &ac.KeyUp.Rubric
	now := s.State.SimTime
	has := func(prefix string) bool {
		return slices.ContainsFunc(executed, func(c string) bool { return strings.HasPrefix(c, prefix) })
	}
	if strings.Contains(said, "low altitude") || has("LAA") {
		r.LowAltSaidAt = now
	}
	if strings.Contains(said, "traffic alert") || has("TAL") {
		r.TrafficAlertSaidAt = now
	}
	if has("TRAFFIC") || has("TAL") {
		r.TrafficCalledAt = now
	}
	if has("VISSEP") {
		r.VisualSepAt = now
	}
	callsign := ac.ADSBCallsign
	vector := slices.ContainsFunc(executed, keyUpVectorRe.MatchString)
	altIdx := slices.IndexFunc(executed, isAltitudeAssignment)

	if ac.FlightRules == av.FlightRulesIFR && ac.IsAirborne() {
		// An altitude below the MVA (B11b).
		if altIdx >= 0 {
			if alt, err := assignedAltitude(executed[altIdx]); err == nil {
				ahead, _ := s.keyUpAhead(ac, 60)
				mva := max(s.keyUpMVA(ac.Position()), s.keyUpMVA(ahead))
				if mva > 0 && alt < mva && !ac.Nav.Approach.Cleared {
					s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: %s is below the MVA there (%s): keep IFR aircraft "+
						"you vector at or above the MVA", callsign, keyUpAltitudeText(alt), keyUpAltitudeText(mva)))
				}
			}
		}
		// A vector off a climb via or descend via without an altitude
		// (B11c).
		if vector && before.onVia && !before.onHeading && altIdx < 0 && !strings.Contains(said, "maintain") {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: vectored off the procedure without an altitude: assign one "+
				"to maintain with the vector (\"... climb and maintain 9,000\")", callsign))
		}
	}

	// Communications transferred before the handoff was accepted (B7).
	if (has("FC") || has("CT")) && strings.Contains(said, "contact") && ac.FlightPlan != nil &&
		ac.FlightPlan.HandoffController != "" {
		s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: switched before the handoff was accepted: transfer "+
			"communications once the next controller has the track (7110.65 5-4-5)", callsign))
	}

	// Traffic at an airport without a tower when an IFR arrival there is
	// cleared for the approach (B19).
	if ac.Nav.Approach.Cleared && !r.ApprTrafficChecked && ac.FlightRules == av.FlightRulesIFR &&
		isUncontrolledAirport(ac.ArrivalAirport) {
		r.ApprTrafficChecked = true
		if other := s.keyUpTrafficAtField(ac); other != "" && !has("TRAFFIC") && !strings.Contains(said, "traffic") {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: %s: tell the arrival about it with the approach clearance",
				callsign, other))
		}
	}
}

// keyUpTrafficAtField describes other traffic at ac's arrival airport, an
// airport without a tower: a departure waiting for its release, or an
// aircraft low nearby; "" if there is none.
func (s *Sim) keyUpTrafficAtField(ac *Aircraft) string {
	field := ac.ArrivalAirport
	loc := ac.ArrivalAirportLocation()
	for _, o := range util.SortedMap(s.Aircraft) {
		if o == ac {
			continue
		}
		if !o.IsAirborne() && o.DepartureAirport == field && o.KeyUp.Dep.Phase > 0 {
			return fmt.Sprintf("%s is waiting to depart %s", o.ADSBCallsign, faaID(field))
		}
		if o.IsAirborne() && math.NMDistance2LL(o.Position(), loc) < 5 && o.Altitude() < ac.ArrivalAirportElevation()+3000 {
			return fmt.Sprintf("%s is near %s, %d miles %s of the field", o.ADSBCallsign, faaID(field),
				int(math.NMDistance2LL(o.Position(), loc)+0.5),
				strings.ToLower(math.Compass(math.Heading2LL(loc, o.Position()))))
		}
	}
	return ""
}

// keyUpRubricUpdate runs once a second: the checks that watch the traffic
// rather than a transmission.
func (s *Sim) keyUpRubricUpdate() {
	if s.prespawn {
		return
	}
	now := s.State.SimTime
	var mine, others []*Aircraft
	tcps := map[*Aircraft]TCP{}
	for _, ac := range util.SortedMap(s.Aircraft) {
		if !ac.IsAirborne() {
			continue
		}
		if tcp, ok := s.keyUpRubricMine(ac); ok {
			mine = append(mine, ac)
			tcps[ac] = tcp
		}
		others = append(others, ac)
	}

	for _, ac := range mine {
		s.keyUpLowAltitudeCheck(ac, tcps[ac])
		s.keyUpAirspaceCheck(ac, tcps[ac])
	}

	if s.keyUpPairs == nil {
		s.keyUpPairs = make(map[string]*keyUpPair)
	}
	for _, a := range mine {
		for _, b := range others {
			if a == b {
				continue
			}
			if _, bMine := tcps[b]; bMine && b.ADSBCallsign < a.ADSBCallsign {
				continue // each pair of the controller's own aircraft once
			}
			key := string(a.ADSBCallsign) + "|" + string(b.ADSBCallsign)
			pr := s.keyUpPairs[key]
			if pr == nil {
				pr = &keyUpPair{}
				s.keyUpPairs[key] = pr
			}
			s.keyUpPairCheck(a, b, tcps[a], pr)
		}
	}
	// Forget pairs not seen for a while.
	for k, pr := range s.keyUpPairs {
		if !pr.LastActive.IsZero() && now.Sub(pr.LastActive) > 10*time.Minute {
			delete(s.keyUpPairs, k)
		}
	}
}

// keyUpLowAltitudeCheck is the low altitude alert (B1).
func (s *Sim) keyUpLowAltitudeCheck(ac *Aircraft, tcp TCP) {
	r := &ac.KeyUp.Rubric
	now := s.State.SimTime
	alert := false
	mva := s.keyUpMVA(ac.Position())
	if ac.FlightRules == av.FlightRulesIFR && !keyUpOnApproach(ac) && !keyUpNearField(ac) && ac.Mode == av.TransponderModeAltitude {
		ahead, altAhead := s.keyUpAhead(ac, 30)
		mvaAhead := s.keyUpMVA(ahead)
		climbing := ac.Nav.FlightState.AltitudeRate > 300
		if mva > 0 && ac.Altitude() < float32(mva)-100 && !climbing {
			alert = true
		} else if mvaAhead > 0 && altAhead < float32(mvaAhead)-100 && ac.Nav.FlightState.AltitudeRate < -200 {
			alert = true
			mva = mvaAhead
		}
	}
	switch {
	case !alert:
		r.LAStart, r.LAHinted = Time{}, false
	case r.LAStart.IsZero():
		r.LAStart = now
	case !r.LAHinted && now.Sub(r.LAStart) > 20*time.Second && r.LowAltSaidAt.Before(r.LAStart):
		r.LAHinted = true
		s.keyUpCoachHint(tcp, fmt.Sprintf("%s: low altitude alert, issue it: \"%s, low altitude alert, check your "+
			"altitude immediately, the MVA in your area is %s\" (7110.65 2-1-6)", ac.ADSBCallsign, ac.ADSBCallsign,
			keyUpAltitudeText(mva)))
	}
}

// keyUpAirspaceCheck is an aircraft leaving the controller's airspace
// without a handoff or point out (B3).
func (s *Sim) keyUpAirspaceCheck(ac *Aircraft, tcp TCP) {
	r := &ac.KeyUp.Rubric
	fp := ac.FlightPlan
	if r.ExitHinted || r.PointedOut || fp.HandoffController != "" || ac.Nav.Approach.Cleared ||
		ac.TypeOfFlight == av.FlightTypeDeparture && ac.Altitude() > keyUpHandoffAltitude-1000 {
		return
	}
	var vols []av.ControllerAirspaceVolume
	for _, pos := range s.GetPositionsForTCW(s.tcwForPosition(ControlPosition(tcp))) {
		for _, v := range util.SortedMap(s.State.Airspace[ControlPosition(pos)]) {
			vols = append(vols, v...)
		}
	}
	var inside bool
	if len(vols) > 0 {
		inside, _ = av.InAirspace(ac.Position(), ac.Altitude(), vols)
	} else {
		// No airspace shapes for the facility (BNA has none): the flight
		// following area (40 NM around BNA) up to the handoff altitude.
		covered := false
		for _, cc := range s.State.FacilityAdaptation.Positions {
			for i := range cc.FlightFollowingAirspace {
				covered = covered || cc.FlightFollowingAirspace[i].Covers(ac.Position())
			}
		}
		if !covered && !r.InAirspace && len(s.State.FacilityAdaptation.Positions) == 0 {
			return
		}
		inside = covered && ac.Altitude() < keyUpHandoffAltitude+500
	}
	if inside {
		r.InAirspace = true
		return
	}
	if r.InAirspace && !keyUpNearField(ac) {
		r.ExitHinted = true
		s.keyUpCoachHint(tcp, fmt.Sprintf("%s: left your airspace without a handoff or point out: hand off (or "+
			"point out) before it enters another controller's airspace", ac.ADSBCallsign))
	}
}

// keyUpPairCheck is the conflict alert, the separation check and the
// traffic advisory check for a, the controller's, and b.
func (s *Sim) keyUpPairCheck(a, b *Aircraft, tcp TCP, pr *keyUpPair) {
	now := s.State.SimTime
	dist := math.NMDistance2LL(a.Position(), b.Position())
	if dist > 12 {
		return
	}
	pr.LastActive = now
	bothIFR := a.FlightRules == av.FlightRulesIFR && b.FlightRules == av.FlightRulesIFR && b.IsAssociated()
	bModeC := b.Mode == av.TransponderModeAltitude
	vert := math.Abs(a.Altitude() - b.Altitude())

	// The closest the two come in the next 90 seconds.
	cpaDist, cpaVert, cpaT := dist, vert, float32(0)
	for t := float32(5); t <= 90; t += 5 {
		pa, aa := s.keyUpAhead(a, t)
		pb, ab := s.keyUpAhead(b, t)
		if d := math.NMDistance2LL(pa, pb); d < cpaDist {
			cpaDist, cpaVert, cpaT = d, math.Abs(aa-ab), t
		}
	}

	visual := a.KeyUp.Rubric.VisualSepAt.After(now.Add(-10*time.Minute)) ||
		b.KeyUp.Rubric.VisualSepAt.After(now.Add(-10*time.Minute))
	approach := keyUpOnApproach(a) && keyUpOnApproach(b) && a.ArrivalAirport == b.ArrivalAirport
	exempt := visual || approach || keyUpNearField(a) || keyUpNearField(b)

	if bothIFR && !exempt {
		// Loss of separation (B8).
		if dist < 2.9 && vert < 900 && (pr.SepHintAt.IsZero() || now.Sub(pr.SepHintAt) > 3*time.Minute) {
			pr.SepHintAt = now
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s and %s: loss of separation, %.1f NM and %s ft apart "+
				"(3 NM or 1,000 ft)", a.ADSBCallsign, b.ADSBCallsign, dist, strconv.Itoa(int(vert+50)/100*100)))
		}
		// Conflict alert (B1): about to lose separation within 30 seconds.
		ca := false
		for t := float32(0); t <= 30; t += 5 {
			pa, aa := s.keyUpAhead(a, t)
			pb, ab := s.keyUpAhead(b, t)
			if math.NMDistance2LL(pa, pb) < 3 && math.Abs(aa-ab) < 800 {
				ca = true
				break
			}
		}
		switch {
		case !ca:
			pr.CAStart, pr.CAHinted = Time{}, false
		case pr.CAStart.IsZero():
			pr.CAStart = now
		case !pr.CAHinted && now.Sub(pr.CAStart) > 20*time.Second &&
			a.KeyUp.Rubric.TrafficAlertSaidAt.Before(pr.CAStart) && b.KeyUp.Rubric.TrafficAlertSaidAt.Before(pr.CAStart):
			pr.CAHinted = true
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s and %s: conflict alert, issue a safety alert: \"%s, traffic alert, %s, "+
				"advise you turn ... / climb ... immediately\" (7110.65 2-1-6)", a.ADSBCallsign, b.ADSBCallsign,
				a.ADSBCallsign, s.keyUpTrafficCall(a, b)))
		}
		return
	}

	// A traffic advisory (B8b): converging, within 2 NM and 1,000 ft in
	// the next minute and a half, and not called.
	if pr.TAHinted || visual || keyUpNearField(a) || keyUpNearField(b) || b.Mode == av.TransponderModeStandby {
		return
	}
	near := cpaDist < 2 && cpaT > 0 && cpaT <= 60 && (!bModeC || cpaVert < 1000)
	if !near || a.KeyUp.Rubric.TrafficCalledAt.After(now.Add(-2*time.Minute)) {
		return
	}
	pr.TAHinted = true
	s.keyUpCoachHint(tcp, fmt.Sprintf("%s: traffic, give a traffic advisory: \"%s, traffic %s\" (7110.65 2-1-21)",
		a.ADSBCallsign, a.ADSBCallsign, s.keyUpTrafficCall(a, b)))
}

// keyUpTrafficCall is how b is called as traffic to a: "2 o'clock, 4
// miles, eastbound, altitude indicates 3,500".
func (s *Sim) keyUpTrafficCall(a, b *Aircraft) string {
	rel := float32(a.bearingTo(b.Position())) - float32(a.Heading())
	for rel < 0 {
		rel += 360
	}
	oclock := int(rel/30+0.5) % 12
	if oclock == 0 {
		oclock = 12
	}
	miles := int(math.NMDistance2LL(a.Position(), b.Position()) + 0.5)
	dist := strconv.Itoa(miles) + " miles"
	if miles <= 1 {
		dist = "one mile"
	}
	dir := strings.ToLower(math.Compass(b.Heading())) + "bound"
	alt := "altitude unknown"
	if b.Mode == av.TransponderModeAltitude {
		alt = "altitude indicates " + av.FormatAltitude(float32(int(b.Altitude()+50)/100*100))
	}
	return fmt.Sprintf("%d o'clock, %s, %s, %s", oclock, dist, dir, alt)
}

// keyUpMVAStated drops an altitude that was only the MVA stated in a low
// altitude alert ("the MVA in your area is 3,000"), not an altitude to
// fly: one said without "climb", "descend" or "maintain".
func keyUpMVAStated(commands []string, transcript string) []string {
	said := strings.ToLower(transcript)
	if !strings.Contains(said, "mva") && !strings.Contains(said, "m v a") && !strings.Contains(said, "minimum vectoring") {
		return commands
	}
	if strings.Contains(said, "climb") || strings.Contains(said, "descend") || strings.Contains(said, "maintain") {
		return commands
	}
	return slices.DeleteFunc(commands, isAltitudeAssignment)
}
