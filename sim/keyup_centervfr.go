// sim/keyup_centervfr.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// The rest of KeyUp's build B (project doc "KeyUp - bouw B gesprekken"):
//
//   - VFR aircraft on flight following with center (ZME), handed off to
//     the TRACON on the way to a satellite. They are the overflights of the
//     scenario's "VFRFF" inbound flow; KeyUp makes them VFR when they spawn.
//     They check in "Nashville Approach, N123AB, 5,500, VFR to Smyrna".
//   - VFR aircraft on flight following go to the tower of their airport
//     about 10 miles out, or, without a tower, get "radar service
//     terminated, squawk VFR, frequency change approved" then (Sam,
//     18-12; a field point out does as well). A pilot still on the
//     frequency at 8 miles asks for the tower himself; at 7 miles the
//     coach says so, for both.
//   - VFR overflights (the center ones and pop-ups that stayed VFR) come
//     down to the field once they are off the frequency, and leave the sim
//     there, as they fly no pattern of their own.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/speech"
)

// keyUpCenterVFRFlow is the inbound flow of VFR aircraft on flight
// following with center (the overlay's scenarios/bna.json).
const keyUpCenterVFRFlow = "VFRFF"

// More training hints about an aircraft (keyUpHint), after those of
// keyup_uncontrolled.go.
const (
	hintTowerSwitch uint8 = hintCancelUnanswered << (iota + 1)
	hintVFRNotTerminated
	hintPopupCancel
	hintClassB
)

// keyUpVFRSwitchHint is how far from its field (NM) a VFR aircraft still
// on the frequency gets the coach's hint: it should have gone to the
// tower, or had radar service terminated, about 10 miles out.
const keyUpVFRSwitchHint = 7

// keyUpCenterVFR makes an overflight of the center VFR flow a VFR aircraft
// on flight following, once it has spawned.
func (s *Sim) keyUpCenterVFR(ac *Aircraft, group string) {
	if group != keyUpCenterVFRFlow {
		return
	}
	ac.FlightRules = av.FlightRulesVFR
	route := keyUpCenterVFRRoute(ac)
	if ac.FlightPlan != nil {
		ac.FlightPlan.Rules = av.FlightRulesVFR
		ac.FlightPlan.Route = route
	}
	if fp := s.STARSComputer.lookupFlightPlanByACID(ACID(ac.ADSBCallsign)); fp != nil {
		fp.Rules = av.FlightRulesVFR
		fp.Route = route
	}
	// It is on flight following already: vice's own flight following and
	// KeyUp's pop-ups leave it alone.
	ac.RequestedFlightFollowing = true
	ac.KeyUp.CenterVFR = true
}

// keyUpCenterVFRCheckIn adds "VFR to Smyrna" to a center VFR aircraft's
// check-in.
func (s *Sim) keyUpCenterVFRCheckIn(ac *Aircraft, rt *speech.RadioTransmission) bool {
	if !ac.KeyUp.CenterVFR || ac.ArrivalAirport == "" {
		return false
	}
	rt.Add("[VFR to {airport}|VFR, landing {airport}|VFR, going to {airport}]", ac.ArrivalAirport)
	return true
}

// keyUpWithHuman reports whether a human controller is talking to the
// aircraft: it is on a human position's frequency.
func (s *Sim) keyUpWithHuman(ac *Aircraft) (TCP, bool) {
	tcp := TCP(ac.ControllerFrequency)
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		return "", false
	}
	return tcp, true
}

// keyUpVFRArrivalUpdate runs once a second for each aircraft; it may
// delete it.
func (s *Sim) keyUpVFRArrivalUpdate(ac *Aircraft) {
	if ac.FlightRules != av.FlightRulesVFR || !ac.IsAirborne() || ac.ArrivalAirport == "" {
		return
	}
	dest, ok := s.State.Airports[ac.ArrivalAirport]
	if !ok || dest == nil {
		return
	}
	dist := math.NMDistance2LL(ac.Position(), dest.Location)
	tcp, withHuman := s.keyUpWithHuman(ac)
	k := &ac.KeyUp

	// To an airport with a tower: the pilot asks to go to the tower a few
	// miles out, and the coach reminds the controller; without a tower the
	// coach reminds of radar service terminated.
	if withHuman && ac.IsAssociated() && !ac.WaitingForGoAhead {
		if k.FFSince.IsZero() {
			k.FFSince = s.State.SimTime
		}
	} else if !withHuman {
		k.FFSince = Time{}
	}
	popupWaiting := k.Popup.Requested && !k.Popup.Cleared
	established := !k.FFSince.IsZero() && s.State.SimTime.Sub(k.FFSince) >= time.Minute
	if withHuman && ac.IsAssociated() && established && !popupWaiting && !ac.GotContactTower &&
		!isUncontrolledAirport(ac.ArrivalAirport) {
		if dist < 8 && !k.TowerSwitchAsked {
			k.TowerSwitchAsked = true
			s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionTowerSwitch)
		}
		if dist < keyUpVFRSwitchHint {
			text := fmt.Sprintf("%s is %.0f miles from %s on your frequency: switch it to %s", ac.ADSBCallsign, dist,
				db.AirportDisplayId(ac.ArrivalAirport), keyUpTowerName(ac.ArrivalAirport)+" Tower")
			if f := keyUpTowerFrequency(ac.ArrivalAirport, ""); f != "" {
				text += " " + f
			}
			s.keyUpHint(ac, tcp, hintTowerSwitch, text+", about 10 miles out")
		}
	}
	if withHuman && ac.IsAssociated() && established && !popupWaiting && isUncontrolledAirport(ac.ArrivalAirport) &&
		dist < keyUpVFRSwitchHint {
		s.keyUpHint(ac, tcp, hintVFRNotTerminated, fmt.Sprintf("%s is %.0f miles from %s on your frequency: about 10 "+
			"miles out, \"radar service terminated, squawk VFR, frequency change approved\"", ac.ADSBCallsign, dist,
			db.AirportDisplayId(ac.ArrivalAirport)))
	}

	// The rest is for VFR overflights, which fly no pattern of their own.
	if ac.TypeOfFlight != av.FlightTypeOverflight {
		return
	}
	if withHuman && dist < 2 {
		// Never let go: the coach says so, and the pilot leaves anyway.
		what, hint := "\"radar service terminated, squawk VFR, frequency change approved\"", hintVFRNotTerminated
		if !isUncontrolledAirport(ac.ArrivalAirport) {
			what, hint = "a switch to "+keyUpTowerName(ac.ArrivalAirport)+" Tower", hintTowerSwitch
		}
		s.keyUpHint(ac, tcp, hint, fmt.Sprintf("%s reached %s still on your frequency: it needed %s",
			ac.ADSBCallsign, db.AirportDisplayId(ac.ArrivalAirport), what))
		withHuman = false
	}
	if withHuman {
		return
	}
	// Off the frequency, a KeyUp VFR aircraft flies to its field itself,
	// even if it was left on a heading or sent somewhere else (a vector
	// for traffic, a direct for a pop-up that went back to VFR).
	if (k.CenterVFR || k.Popup.Planned || k.Popup.Requested) && !k.ClassB.Avoiding {
		_, onHeading := ac.Nav.AssignedHeading()
		toDest := slices.ContainsFunc(ac.Nav.Waypoints, func(wp av.Waypoint) bool { return wp.Fix == string(ac.ArrivalAirport) })
		if onHeading || !toDest {
			hdg := math.TrueToMagnetic(math.Heading2LL(ac.Position(), dest.Location), ac.Nav.FlightState.MagneticVariation)
			if cur, ok := ac.Nav.AssignedHeading(); !ok || math.HeadingDifference(float32(cur), float32(hdg)) > 3 {
				ac.Nav.AssignHeading(hdg, av.TurnClosest, s.State.SimTime.NavTime(), 0)
			}
		}
	}
	if dist < 10 && !k.VFRDescending {
		k.VFRDescending = true
		alt := float32((db.DB.Airports[ac.ArrivalAirport].Elevation + 1500 + 50) / 100 * 100)
		if alt < ac.Altitude() {
			ac.Nav.AssignAltitude(alt, false, s.State.SimTime.NavTime(), 0)
		}
	}
	if dist < 1.5 {
		s.deleteAircraft(ac, DeleteLanded)
	}
}

// keyUpTowerSwitchTransmission is a VFR pilot's request to go to the
// tower.
func (s *Sim) keyUpTowerSwitchTransmission(ac *Aircraft) *speech.RadioTransmission {
	tower := keyUpTowerName(ac.ArrivalAirport) + " Tower"
	return speech.MakeContactTransmission("[request frequency change to " + tower + "|okay to switch to " + tower +
		"?|we'd like to go over to " + tower + "]")
}

// keyUpPatternEntry reads back a pattern entry ("PE/LD/32", from
// speech/stt/phraseology_keyup.go). A controller may give one, but needn't
// before a switch to the tower (Sam, 18-12). The pilot flies no pattern:
// it comes down to the field and leaves the sim there.
func (s *Sim) keyUpPatternEntry(_ TCW, ac *Aircraft, command string) (speech.CommandIntent, bool) {
	f := strings.Split(command, "/")
	if len(f) != 3 || f[0] != "PE" || len(f[1]) == 0 {
		return nil, false
	}
	if ac.FlightRules != av.FlightRulesVFR || !ac.IsAirborne() {
		return keyUpSayIntent{Text: "[unable, we're IFR|we're IFR, say again]"}, true
	}
	ac.KeyUp.PatternEntry = true
	side := map[byte]string{'L': "left ", 'R': "right "}[f[1][0]]
	var what string
	switch f[1][len(f[1])-1] {
	case 'D':
		what = "[enter " + side + "downwind|" + side + "downwind]"
	case 'B':
		what = "[enter " + side + "base|" + side + "base]"
	case 'T':
		what = "[make " + side + "traffic|" + side + "traffic]"
	default:
		what = "[straight in|make straight in]"
	}
	if f[2] == "" {
		return keyUpSayIntent{Text: what}, true
	}
	return keyUpSayIntent{Text: what + " runway {rwy}", Args: []any{f[2]}}, true
}

// keyUpVFROnCourse handles "proceed on course" and "resume own
// navigation" for a VFR aircraft going to one of the facility's airports:
// direct to it, which is its course (Sam, 10-12: N87V kept flying its
// heading).
func (s *Sim) keyUpVFROnCourse(ac *Aircraft, command string) (speech.CommandIntent, bool) {
	if command != "POC" && command != "RON" {
		return nil, false
	}
	if ac.FlightRules != av.FlightRulesVFR || !ac.IsAirborne() || ac.ArrivalAirport == "" {
		return nil, false
	}
	if _, ok := s.State.Airports[ac.ArrivalAirport]; !ok {
		return nil, false
	}
	if _, ok := s.keyUpWithHuman(ac); !ok {
		return nil, false
	}
	if _, unable := ac.Nav.DirectFix(string(ac.ArrivalAirport), av.TurnClosest, s.State.SimTime.NavTime(), 0).(speech.UnableIntent); unable {
		// Not a fix it can go to: fly toward it.
		hdg := math.TrueToMagnetic(math.Heading2LL(ac.Position(), ac.ArrivalAirportLocation()), ac.Nav.FlightState.MagneticVariation)
		ac.Nav.AssignHeading(hdg, av.TurnClosest, s.State.SimTime.NavTime(), 0)
	}
	if command == "RON" {
		return speech.NavigationIntent{Type: speech.NavResumeOwnNav}, true
	}
	return speech.NavigationIntent{Type: speech.NavProceedOnCourse}, true
}

// keyUpRequestSpacing is the least time between two requests KeyUp starts
// (a pop-up, a flight following request).
const keyUpRequestSpacing = 2 * time.Minute

// keyUpRequestMayCall reports whether a pilot may make a request now, and
// if so counts it.
func (s *Sim) keyUpRequestMayCall() bool {
	if !s.KeyUpLastRequest.IsZero() && s.State.SimTime.Sub(s.KeyUpLastRequest) < keyUpRequestSpacing || s.keyUpRequestWaiting() {
		return false
	}
	s.KeyUpLastRequest = s.State.SimTime
	return true
}

// keyUpRequestWaiting reports whether a request is queued and not said
// yet: the next one waits for it (Sam, 14-12: after a pause two came at
// once).
func (s *Sim) keyUpRequestWaiting() bool {
	for _, pcs := range s.PendingContacts {
		for _, pc := range pcs {
			switch pc.Type {
			case PendingTransmissionFlightFollowingReq, PendingTransmissionFlightFollowingFull, PendingTransmissionPopupRequest,
				PendingTransmissionClearanceRequest, PendingTransmissionTowerRelease, PendingTransmissionDiversionRequest:
				return true
			}
		}
	}
	return false
}

// keyUpRequestSaid starts the spacing to the next request when a request
// is said, not when it was queued.
func (s *Sim) keyUpRequestSaid(t PendingTransmissionType) {
	switch t {
	case PendingTransmissionFlightFollowingReq, PendingTransmissionFlightFollowingFull, PendingTransmissionPopupRequest,
		PendingTransmissionClearanceRequest, PendingTransmissionTowerRelease, PendingTransmissionDiversionRequest:
		s.KeyUpLastRequest = s.State.SimTime
	}
}

// keyUpFirstRequestWait is the wait for the first pop-up or flight
// following request after the start or a change of rate: soon, so the
// session does not start with minutes of nothing (Sam, 14-12).
func (s *Sim) keyUpFirstRequestWait(rate float32) time.Duration {
	w := randomInitialWait(rate, s.Rand)
	if rate > 0 {
		w = min(w, s.Rand.DurationRange(30*time.Second, 2*time.Minute))
	}
	return w
}

// keyUpRequestMinDistance is how far from its destination an aircraft must
// still be to ask for flight following or a pop-up clearance: closer in
// there is no time for the request (Sam, 10-12).
const keyUpRequestMinDistance = 20

// keyUpCenterVFRRoute is a center VFR aircraft's route as its flight plan
// shows it: the VOR nearest the middle of its trip, then its destination,
// not the scenario's spawn points.
func keyUpCenterVFRRoute(ac *Aircraft) string {
	dest := ac.ArrivalAirportLocation()
	from := ac.Position()
	mid := math.Point2LL{(from[0] + dest[0]) / 2, (from[1] + dest[1]) / 2}
	if vors := keyUpVORsNear(mid); len(vors) > 0 {
		return vors[0] + " " + string(ac.ArrivalAirport)
	}
	return string(ac.ArrivalAirport)
}
