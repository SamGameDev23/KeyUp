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
//   - VFR aircraft on flight following to an airport with a tower (Smyrna,
//     John Tune, Nashville) ask to go to the tower a few miles out; the
//     coach says so if they are still on the approach frequency close in.
//   - VFR overflights (the center ones and pop-ups that stayed VFR) come
//     down to the field once they are off the frequency, and leave the sim
//     there, as they fly no pattern of their own.

import (
	"fmt"
	"slices"
	"strings"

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
	hintPatternEntry
)

// keyUpTowerFrequencies are the satellites' tower frequencies, for the
// coach (Sam, 10-12); the tower names are keyUpTowerName's.
var keyUpTowerFrequencies = map[av.ICAOAirportCode]string{"KMQY": "118.5", "KJWN": "119.45"}

// keyUpCenterVFR makes an overflight of the center VFR flow a VFR aircraft
// on flight following, once it has spawned.
func (s *Sim) keyUpCenterVFR(ac *Aircraft, group string) {
	if group != keyUpCenterVFRFlow {
		return
	}
	ac.FlightRules = av.FlightRulesVFR
	if ac.FlightPlan != nil {
		ac.FlightPlan.Rules = av.FlightRulesVFR
	}
	if fp := s.STARSComputer.lookupFlightPlanByACID(ACID(ac.ADSBCallsign)); fp != nil {
		fp.Rules = av.FlightRulesVFR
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
	// miles out, and the coach reminds the controller close in.
	if withHuman && ac.IsAssociated() && !ac.GotContactTower && !isUncontrolledAirport(ac.ArrivalAirport) {
		if dist < 8 && !k.TowerSwitchAsked {
			k.TowerSwitchAsked = true
			s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionTowerSwitch)
		}
		if dist < 4 {
			text := fmt.Sprintf("%s is %.0f miles from %s on your frequency: switch it to %s", ac.ADSBCallsign, dist,
				db.AirportDisplayId(ac.ArrivalAirport), keyUpTowerName(ac.ArrivalAirport)+" Tower")
			if f, ok := keyUpTowerFrequencies[ac.ArrivalAirport]; ok {
				text += " " + f
			}
			s.keyUpHint(ac, tcp, hintTowerSwitch, text+" before its airspace")
		}
	}

	// The rest is for VFR overflights, which fly no pattern of their own.
	if ac.TypeOfFlight != av.FlightTypeOverflight {
		return
	}
	if withHuman && dist < 2 {
		// Never let go: the coach says so, and the pilot leaves anyway.
		what := "\"radar service terminated, squawk VFR, frequency change approved\""
		if !isUncontrolledAirport(ac.ArrivalAirport) {
			what = "a switch to " + keyUpTowerName(ac.ArrivalAirport) + " Tower"
		}
		s.keyUpHint(ac, tcp, hintVFRNotTerminated, fmt.Sprintf("%s reached %s still on your frequency: it needed %s",
			ac.ADSBCallsign, db.AirportDisplayId(ac.ArrivalAirport), what))
		withHuman = false
	}
	if withHuman {
		return
	}
	// Off the frequency, a KeyUp VFR aircraft flies to its field itself,
	// even if it was left on a heading or sent somewhere else (a vector
	// for traffic, a direct for a pop-up that went back to VFR).
	if k.CenterVFR || k.Popup.Planned || k.Popup.Requested {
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
// speech/stt/phraseology_keyup.go), and gives the coach's tip when a VFR
// aircraft goes to the tower of its airport without one. The pilot flies
// no pattern: it comes down to the field and leaves the sim there.
func (s *Sim) keyUpPatternEntry(tcw TCW, ac *Aircraft, command string) (speech.CommandIntent, bool) {
	vfrToTower := ac.FlightRules == av.FlightRulesVFR && ac.IsAirborne() && ac.ArrivalAirport != "" &&
		!isUncontrolledAirport(ac.ArrivalAirport)
	if _, ok := s.State.Airports[ac.ArrivalAirport]; !ok {
		vfrToTower = false
	}

	if strings.HasPrefix(command, "TO") && vfrToTower && !ac.KeyUp.PatternEntry {
		if tcp, ok := s.keyUpWithHuman(ac); ok {
			s.keyUpHint(ac, tcp, hintPatternEntry, fmt.Sprintf("Tip: you can give %s a pattern entry before the switch "+
				"to %s Tower (\"enter left downwind runway ...\")", ac.ADSBCallsign, keyUpTowerName(ac.ArrivalAirport)))
		}
		return nil, false // vice switches it to the tower
	}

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
