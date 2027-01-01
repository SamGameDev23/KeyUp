// sim/keyup_separation.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: loss of separation (Sam, 15-12). Checked once a second for each
// two aircraft of which at least one is the controller's, with the minima
// of FAA JO 7110.65 as it is now (7110.65BB with its changes, and notice
// N JO 7110.803 of 28 October 2026). A loss lasting five seconds pauses
// the sim and tells the client (KeyUpLossOfSeparationEvent), which shows
// it and offers to rewind (keyup_rewind.go). Not the conflict alert:
// that predicts, and has its own limits.
//
// What separation is required:
//
//   - IFR and IFR: 3 NM or 1,000 ft (5-5-4, the fusion target; 4-5-1).
//     Instead, with both established on the final approach course of the
//     same runway within 10 NM of it: 2.5 NM (5-5-4, reduced separation on
//     final). Both established on the finals of parallel runways: none
//     laterally when the runways are 3,600 ft or more apart (simultaneous
//     independent approaches, 5-9-7: the final monitor keeps them out of
//     the no transgression zone); 1 NM diagonally when 2,500 to 3,600 ft
//     apart (dependent, 5-9-6); during the turn on, and for converging
//     finals, the 3 NM or 1,000 ft. Two departures from one airport, both
//     on their SIDs (not vectored), within 5 NM of it or getting apart on
//     courses 10 degrees or more apart: only that the targets do not touch
//     (5-8-3, 5-5-7); vectored, within 5 NM of it on courses diverging by
//     15 degrees or more: 1 NM (5-8-3).
//   - IFR and a VFR aircraft getting radar service from the controller
//     (flight following, a pop-up, practice approaches): visual
//     separation, 500 ft, or target resolution (7-6-2 since N JO 7110.803,
//     everywhere; 7-8-2 in Class C; 7-9-4 in Class B). Target resolution
//     is taken as 0.5 NM, about where the targets on the scope would touch.
//   - Two VFR aircraft getting service, both in Class B: target resolution
//     or 500 ft (7-9-4, for aircraft of 19,000 pounds or less).
//   - None for a VFR aircraft not talking to the controller.
//
// And none when: visual separation was applied between the two (the pilot
// was told to maintain visual separation from the other, or to follow it on
// a visual approach, 7-2-1, 7-4-1); one of them is on the tower's frequency
// or no longer on a controller's at all (radar service terminated); or one
// is still on the ground.
//
// Wake turbulence separation (5-5-4 g, h) is not checked (later: the ATPA
// cones show it on final).

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

const (
	keyUpLOSPersist       = 5 * time.Second // how long it must last to count
	keyUpTargetResolution = 0.5             // NM
)

// keyUpSepPair is what is kept about the separation of two aircraft.
type keyUpSepPair struct {
	since    Time // since when they are not separated (zero when they are)
	reported bool // the loss was reported; again only once they were separated again
	seen     Time
	lastDist float32 // NM, a second ago: whether they are getting apart
}

// KeyUpLOS is a loss of separation as the client shows it.
type KeyUpLOS struct {
	A, B     string
	Dist     float32 // NM
	Vert     float32 // ft
	Required string  // "3 NM or 1,000 ft"
	Rule     string  // "7110.65 5-5-4"
	Kind     string  // "IFR/IFR"
	When     string  // "1432:10z"
	RewindTo float32 // how far back the sim can be rewound, seconds

	// In the tower cab (keyup_cabcoach.go): the title, if it is not a loss
	// of separation, what happened, what Continue does, and whether it is
	// on the surface.
	Title, Detail, Go string
	Surface           bool
}

// keyUpSepMinima is what separation a and b need: lateral NM, and vertical
// ft (0: none), what to say about it, and whether any applies at all.
type keyUpSepMinima struct {
	lat, vert      float32
	required, rule string
	kind           string
}

// keyUpSeparationCheck runs once a second (keyUpUpdate).
func (s *Sim) keyUpSeparationCheck() {
	if s.prespawn || s.State.Paused || s.keyUpLOSActive || s.IsCab() { // the cab: keyup_cabcoach.go
		return
	}
	now := s.State.SimTime
	if s.keyUpSep == nil {
		s.keyUpSep = make(map[string]*keyUpSepPair)
	}

	var mine, all []*Aircraft
	tcps := map[*Aircraft]TCP{}
	for _, ac := range util.SortedMap(s.Aircraft) {
		if !ac.IsAirborne() {
			continue
		}
		all = append(all, ac)
		if tcp, ok := s.keyUpRubricMine(ac); ok {
			mine = append(mine, ac)
			tcps[ac] = tcp
		}
	}

	for _, a := range mine {
		for _, b := range all {
			if a == b {
				continue
			}
			if _, bMine := tcps[b]; bMine && b.ADSBCallsign < a.ADSBCallsign {
				continue // each of the controller's own pairs once
			}
			dist := math.NMDistance2LL(a.Position(), b.Position())
			if dist > 6 {
				continue
			}
			key := string(a.ADSBCallsign) + "|" + string(b.ADSBCallsign)
			pr := s.keyUpSep[key]
			if pr == nil {
				pr = &keyUpSepPair{}
				s.keyUpSep[key] = pr
			}
			pr.seen = now
			diverging := pr.lastDist > 0 && dist > pr.lastDist
			pr.lastDist = dist

			m, ok := s.keyUpSepMinimaFor(a, b, diverging)
			vert := math.Abs(a.Altitude() - b.Altitude())
			lost := ok && dist < m.lat-0.05 && (m.vert == 0 || vert < m.vert-50)
			if !lost {
				pr.since = Time{}
				pr.reported = false
				continue
			}
			if pr.since.IsZero() {
				pr.since = now
			}
			if pr.reported || now.Sub(pr.since) < keyUpLOSPersist {
				continue
			}
			pr.reported = true
			s.keyUpReportLOS(a, b, tcps[a], dist, vert, m)
			return // one at a time: the sim is paused now
		}
	}

	for k, pr := range s.keyUpSep {
		if now.Sub(pr.seen) > 2*time.Minute {
			delete(s.keyUpSep, k)
		}
	}
}

// keyUpReportLOS pauses the sim and tells the client about the loss.
func (s *Sim) keyUpReportLOS(a, b *Aircraft, tcp TCP, dist, vert float32, m keyUpSepMinima) {
	los := KeyUpLOS{
		A: string(a.ADSBCallsign), B: string(b.ADSBCallsign),
		Dist: dist, Vert: vert,
		Required: m.required, Rule: m.rule, Kind: m.kind,
		When:     s.State.SimTime.Time().UTC().Format("1504:05") + "z",
		RewindTo: float32(s.KeyUpRewindAvailable(2*time.Minute) / time.Second),
	}
	if s.KeyUpShared {
		s.keyUpLOSHint(tcp, los)
		return
	}
	text, _ := json.Marshal(los)
	s.State.Paused = true
	s.keyUpLOSActive = true
	s.eventStream.Post(Event{
		Type:         KeyUpLossOfSeparationEvent,
		ADSBCallsign: a.ADSBCallsign,
		ToController: tcp,
		WrittenText:  string(text),
		WaypointInfo: []math.Point2LL{a.Position(), b.Position()},
	})
	s.publish()
}

// KeyUpLOSDone is the controller going on after a loss of separation,
// without rewinding: the sim runs again.
func (s *Sim) KeyUpLOSDone() {
	if !s.keyUpLOSActive {
		return
	}
	s.keyUpLOSActive = false
	s.State.Paused = false
	s.cabResolve()
	s.lastSimUpdateTime = time.Now()
	s.publish()
}

// keyUpReceivingService reports whether VFR aircraft ac gets radar service
// from the controller: tracked by, or talking to, a human position.
func (s *Sim) keyUpReceivingService(ac *Aircraft) bool {
	if _, ok := s.keyUpRubricMine(ac); ok {
		return true
	}
	pos := TCP(ac.ControllerFrequency)
	_, ok := s.ControlPositions[pos]
	return ok && !s.isVirtualController(pos)
}

// keyUpOnTowerOrNone reports whether ac is on a tower's frequency, or on
// no controller's at all.
func (s *Sim) keyUpOnTowerOrNone(ac *Aircraft) bool {
	f := ac.ControllerFrequency
	if f == "" || f == "_TOWER" {
		return true
	}
	if ctrl, ok := s.ControlPositions[TCP(f)]; ok && ctrl != nil {
		cs := ctrl.Callsign
		return strings.HasSuffix(cs, "_TWR") || strings.HasSuffix(cs, "_GND") || strings.HasSuffix(cs, "_DEL")
	}
	return false
}

// keyUpVisualSeparated reports whether visual separation was applied
// between a and b.
func keyUpVisualSeparated(a, b *Aircraft) bool {
	for _, pair := range [2][2]*Aircraft{{a, b}, {b, a}} {
		for _, seen := range pair[0].SeenTraffic {
			if seen.Callsign == pair[1].ADSBCallsign && (seen.MaintainingVisualSeparation || seen.FollowingOnVisualApproach) {
				return true
			}
		}
	}
	return false
}

// keyUpSepMinimaFor is the separation a and b need, if any.
func (s *Sim) keyUpSepMinimaFor(a, b *Aircraft, diverging bool) (keyUpSepMinima, bool) {
	if s.keyUpOnTowerOrNone(a) || s.keyUpOnTowerOrNone(b) || keyUpVisualSeparated(a, b) {
		return keyUpSepMinima{}, false
	}
	aIFR, bIFR := a.FlightRules == av.FlightRulesIFR, b.FlightRules == av.FlightRulesIFR

	switch {
	case aIFR && bIFR:
		return s.keyUpIFRMinima(a, b, diverging), true

	case aIFR && s.keyUpReceivingService(b), bIFR && s.keyUpReceivingService(a):
		return keyUpSepMinima{lat: keyUpTargetResolution, vert: 500,
			required: "target resolution or 500 ft", rule: "7110.65 7-6-2, 7-8-2", kind: "IFR/VFR"}, true

	case !aIFR && !bIFR && s.keyUpReceivingService(a) && s.keyUpReceivingService(b) &&
		s.keyUpInClassB(a) && s.keyUpInClassB(b):
		return keyUpSepMinima{lat: keyUpTargetResolution, vert: 500,
			required: "target resolution or 500 ft", rule: "7110.65 7-9-4", kind: "VFR/VFR, Class B"}, true
	}
	return keyUpSepMinima{}, false
}

func (s *Sim) keyUpInClassB(ac *Aircraft) bool {
	return s.bravoAirspace != nil && s.bravoAirspace.Inside(ac.Position(), int(ac.Altitude()))
}

// keyUpIFRMinima is the separation two IFR aircraft need.
func (s *Sim) keyUpIFRMinima(a, b *Aircraft, diverging bool) keyUpSepMinima {
	standard := keyUpSepMinima{lat: 3, vert: 1000, required: "3 NM or 1,000 ft", rule: "7110.65 5-5-4", kind: "IFR/IFR"}

	// Visual approaches to parallel runways 2,500 ft or more apart (7110.65
	// 7-4-4c): once both are on an intercept of their own extended
	// centerline of 30 degrees or less, one cleared for a visual and the
	// other for a visual or an instrument approach, the targets just must
	// not touch (Sam, 21-12). Closer runways need visual separation, which
	// keyUpSepMinimaFor has already let through.
	if a.ArrivalAirport == b.ArrivalAirport && (keyUpVisualApproach(a) || keyUpVisualApproach(b)) {
		ia, aOK := keyUpOnIntercept(a)
		ib, bOK := keyUpOnIntercept(b)
		if aOK && bOK && ia.runway != ib.runway && math.HeadingDifference(ia.course, ib.course) <= 5 &&
			keyUpRunwaySpacing(ia, ib) >= 2500 {
			return keyUpSepMinima{lat: keyUpTargetResolution, vert: 1000,
				required: "visual approaches to parallel runways, targets not touching", rule: "7110.65 7-4-4", kind: "IFR/IFR"}
		}
	}

	fa, aOK := keyUpEstablishedOnFinal(a)
	fb, bOK := keyUpEstablishedOnFinal(b)
	if aOK && bOK && a.ArrivalAirport == b.ArrivalAirport {
		if fa.runway == fb.runway {
			if fa.out <= 10 && fb.out <= 10 {
				return keyUpSepMinima{lat: 2.5, required: "2.5 NM on final", rule: "7110.65 5-5-4", kind: "IFR/IFR"}
			}
			return standard
		}
		if math.HeadingDifference(fa.course, fb.course) <= 5 {
			spacing := keyUpRunwaySpacing(fa, fb)
			switch {
			case spacing >= 3600:
				// Simultaneous independent approaches: no lateral minimum
				// once both are established.
				return keyUpSepMinima{}
			case spacing >= 2500:
				return keyUpSepMinima{lat: 1, required: "1 NM diagonal", rule: "7110.65 5-9-6", kind: "IFR/IFR"}
			}
		}
		return standard // converging finals, or runways too close for parallel approaches
	}

	// Departures from one airport, diverging right after takeoff.
	if a.IsDeparture() && b.IsDeparture() && a.DepartureAirport == b.DepartureAirport {
		apt := a.DepartureAirportLocation()
		near := math.NMDistance2LL(a.Position(), apt) < 5 && math.NMDistance2LL(b.Position(), apt) < 5
		apart := math.HeadingDifference(a.Heading(), b.Heading())
		if keyUpOnSID(a) && keyUpOnSID(b) && (near || diverging && apart >= 10) {
			// Both still flying their SIDs, not vectored: the SIDs keep
			// them apart (5-8-3: parallel runways 2,500 ft or more apart,
			// RNAV SIDs diverging by 10 degrees or more), for as long as
			// they keep getting apart; the targets must not touch (5-5-7).
			// Not only within 5 NM (Sam, 17-12: two departures on their
			// RNAV SIDs, 2.9 NM apart and diverging, were a loss).
			return keyUpSepMinima{lat: keyUpTargetResolution, vert: 1000, required: "diverging SIDs, targets not touching",
				rule: "7110.65 5-8-3, 5-5-7", kind: "IFR/IFR"}
		}
		if near && apart >= 15 {
			return keyUpSepMinima{lat: 1, vert: 1000, required: "1 NM diverging, or 1,000 ft",
				rule: "7110.65 5-8-3", kind: "IFR/IFR"}
		}
	}
	return standard
}

// keyUpOnSID reports whether a departure is flying its SID as published:
// it has one, and was given no heading.
func keyUpOnSID(ac *Aircraft) bool {
	return ac.SID != "" && ac.Nav.Heading.Assigned == nil
}

// keyUpFinal is where an aircraft is established on a final approach
// course: the runway, its course, its threshold, how far out it is.
type keyUpFinal struct {
	runway    string
	course    math.TrueHeading // inbound
	threshold math.Point2LL
	out       float32 // NM from the threshold
}

// keyUpEstablishedOnFinal reports whether ac is cleared for an approach and
// established on its final approach course: within half a mile of the
// extended runway centerline, heading within 20 degrees of it, inbound,
// and within 25 NM.
func keyUpEstablishedOnFinal(ac *Aircraft) (keyUpFinal, bool) {
	f, off, hdgDiff, ok := keyUpFinalGeometry(ac)
	if !ok || off > 0.5 || hdgDiff > 20 {
		return keyUpFinal{}, false
	}
	return f, true
}

// keyUpFinalGeometry is where ac, cleared for an approach, is relative to
// its runway's extended centerline: the final (if it is inbound, within 25
// NM), how far off the centerline it is in NM, and how far its heading is
// from the final approach course. ok is false if it is not cleared, the
// runway is unknown, or it is not within 25 NM out on the final's side.
func keyUpFinalGeometry(ac *Aircraft) (f keyUpFinal, off float32, hdgDiff float32, ok bool) {
	appr := ac.Nav.Approach.Assigned
	if !ac.Nav.Approach.Cleared || appr == nil || appr.Runway == "" {
		return
	}
	rwy, found := av.LookupRunway(db.Lookups{}, ac.ArrivalAirport, appr.Runway)
	if !found {
		return
	}
	course := math.MagneticToTrue(rwy.Heading, ac.MagneticVariation())
	nmPerLong := math.NMPerLongitudeAt(rwy.Threshold)
	t := math.LL2NM(rwy.Threshold, nmPerLong)
	outward := math.LL2NM(math.Offset2LL(rwy.Threshold, course+180, 10), nmPerLong)
	p := math.LL2NM(ac.Position(), nmPerLong)
	// Along the final, outward from the threshold.
	dx, dy := outward[0]-t[0], outward[1]-t[1]
	along := ((p[0]-t[0])*dx + (p[1]-t[1])*dy) / 10
	if along < 0 || along > 25 {
		return
	}
	hdg := math.MagneticToTrue(ac.Heading(), ac.MagneticVariation())
	return keyUpFinal{runway: rwy.Id, course: course, threshold: rwy.Threshold, out: along},
		math.PointLineDistance(p, t, outward), math.HeadingDifference(hdg, course), true
}

// keyUpVisualApproach reports whether ac is cleared for a visual approach.
func keyUpVisualApproach(ac *Aircraft) bool {
	appr := ac.Nav.Approach.Assigned
	return ac.Nav.Approach.Cleared && appr != nil &&
		(strings.HasPrefix(ac.Nav.Approach.AssignedId, "_VIS") || appr.Type == av.VisualApproach || appr.Type == av.ChartedVisualApproach)
}

// keyUpOnIntercept reports whether ac, cleared for an approach, is on an
// intercept of its runway's extended centerline of 30 degrees or less: on
// the centerline or closing on it, inbound, within 25 NM (7110.65 7-4-4c).
func keyUpOnIntercept(ac *Aircraft) (keyUpFinal, bool) {
	f, off, hdgDiff, ok := keyUpFinalGeometry(ac)
	if !ok || hdgDiff > 30 {
		return keyUpFinal{}, false
	}
	if off > 0.5 {
		// Off the centerline: it has to be getting closer to it.
		nmPerLong := math.NMPerLongitudeAt(f.threshold)
		t := math.LL2NM(f.threshold, nmPerLong)
		outward := math.LL2NM(math.Offset2LL(f.threshold, f.course+180, 10), nmPerLong)
		hdg := math.MagneticToTrue(ac.Heading(), ac.MagneticVariation())
		ahead := math.LL2NM(math.Offset2LL(ac.Position(), hdg, 0.5), nmPerLong)
		if math.PointLineDistance(ahead, t, outward) >= off {
			return keyUpFinal{}, false
		}
	}
	return f, true
}

// keyUpRunwaySpacing is how far apart the centerlines of two parallel
// runways are, in feet.
func keyUpRunwaySpacing(a, b keyUpFinal) float32 {
	nmPerLong := math.NMPerLongitudeAt(a.threshold)
	t := math.LL2NM(a.threshold, nmPerLong)
	out := math.LL2NM(math.Offset2LL(a.threshold, a.course+180, 10), nmPerLong)
	return math.PointLineDistance(math.LL2NM(b.threshold, nmPerLong), t, out) * 6076
}

// String is a loss of separation in a line, for the debrief.
func (l KeyUpLOS) String() string {
	return fmt.Sprintf("%s and %s, %.1f NM and %.0f ft apart (%s, %s)", l.A, l.B, l.Dist, l.Vert, l.Required, l.Rule)
}
