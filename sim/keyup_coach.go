// sim/keyup_coach.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp coach: checks of the controller's transmissions against 7110.65.
// A pilot asks about what was left out at the end of the readback, and a
// hint goes to the messages window. The checks look at what the controller
// said, so they apply to spoken transmissions only, not typed commands.
//
//   - The purpose of the first vector off the aircraft's route (5-6-2).
//   - The facility's name on the first transmission to an aircraft (2-4-8).
//   - For an approach clearance to an aircraft on a vector: its position
//     from a fix on the final approach course, and an altitude to maintain
//     until established (5-9-4).
//   - The destination's altimeter setting for an arrival that did not
//     report the ATIS (4-7-10); see keyup_altimeter.go.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
)

// KeyUpCoach is what the coach keeps about an aircraft.
type KeyUpCoach struct {
	// IdentifiedTo is the position whose first transmission to the
	// aircraft has been checked.
	IdentifiedTo TCP
	// Vectored is set once the first vector off the route was checked.
	Vectored bool

	// AskedFacility is set while the pilot waits for the controller to
	// confirm the facility.
	AskedFacility bool
	// AskedReason is set while the pilot waits for the purpose of the
	// vector they asked about.
	AskedReason bool

	// AltimeterDone is set once the arrival's altimeter setting has been
	// checked, or was not needed; AskedAltimeter while the pilot waits for
	// it.
	AltimeterDone  bool
	AskedAltimeter bool
	// altimeterReadback is the setting the pilot reads back when there is
	// nothing else to read back.
	altimeterReadback int

	// questions are what the pilot asks after the callsign at the end of
	// the readback being rendered.
	questions []coachQuestionIntent
}

// keyUpCoachState is what the coach notes about an aircraft before a
// transmission's commands run.
type keyUpCoachState struct {
	active       bool
	onHeading    bool
	firstContact bool
	tcp          TCP
	altitude     float32
	// associated is set when the aircraft had a track (flight
	// following).
	associated bool
}

var keyUpVectorRe = regexp.MustCompile(`^(H[0-9]{0,3}|[LR][0-9]{1,3}D?)$`)

// keyUpVectorWords are words that give the purpose of a vector.
var keyUpVectorWords = []string{"vector", "spacing", "sequenc", "traffic", "final", "downwind", "base",
	"approach", "localizer", "intercept", "join", "weather", "deviation", "delay", "airspace", "climb",
	"descent", "departure", "for the", "to the", "around", "conflict", "terrain"}

// keyUpCoachBefore notes the aircraft's state before a transmission's
// commands run.
func (s *Sim) keyUpCoachBefore(tcw TCW, callsign av.ADSBCallsign, transcript string) keyUpCoachState {
	ac, ok := s.Aircraft[callsign]
	if !ok || strings.TrimSpace(transcript) == "" || !s.TCWControlsPosition(tcw, ac.ControllerFrequency) {
		return keyUpCoachState{}
	}
	_, onHeading := ac.Nav.AssignedHeading()
	tcp := s.State.PrimaryPositionForTCW(tcw)
	return keyUpCoachState{
		active:       true,
		onHeading:    onHeading,
		firstContact: ac.KeyUp.Coach.IdentifiedTo != tcp,
		tcp:          tcp,
		altitude:     ac.Altitude(),
		associated:   ac.IsAssociated(),
	}
}

// keyUpCoach checks a spoken transmission whose commands have run. What
// the pilot asks about it goes at the end of the readback; it reports
// whether there is anything.
func (s *Sim) keyUpCoach(callsign av.ADSBCallsign, before keyUpCoachState, executed []string,
	transcript string) bool {
	ac, ok := s.Aircraft[callsign]
	if !ok || !before.active || ac.KeyUp.Dep.TowerRequested && !ac.IsAirborne() {
		// KeyUp: a departure the tower asked about is the tower's, on the
		// landline.
		return false
	}
	said := strings.ToLower(transcript)
	c := &ac.KeyUp.Coach
	var questions []coachQuestionIntent
	c.altimeterReadback = 0
	if len(executed) == 0 {
		// Only the altimeter setting can be given without an instruction.
		s.keyUpCheckAltimeter(ac, before, executed, said, &questions)
		c.questions = questions
		return len(questions) > 0 || c.altimeterReadback != 0
	}

	// The facility's name on the first transmission (2-4-8).
	if before.firstContact {
		c.IdentifiedTo = before.tcp
		if ctrl := s.State.Controllers[before.tcp]; ctrl != nil && ctrl.RadioName != "" {
			if !keyUpSaysFacility(said, ctrl.RadioName) {
				// The name as the pilot says it ({actrl} makes "Departure"
				// "Approach").
				name := strings.Replace(ctrl.RadioName, "Departure", "Approach", 1)
				s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: on the first transmission to an aircraft, say \"%s\" (7110.65 2-4-8)",
					callsign, name))
				// Only in the coach window: the pilot does not ask (Sam).
			}
		}
	}

	// The altimeter setting for an arrival without the ATIS (4-7-10).
	s.keyUpCheckAltimeter(ac, before, executed, said, &questions)

	// CRAFT in a clearance, the void time in a release; altitude and route
	// once airborne.
	s.keyUpClearanceQuestions(ac, executed, &questions)
	s.keyUpDepartureCoach(ac, before.tcp, executed)
	s.keyUpPopupCoach(ac, before.tcp, executed, before.altitude)
	s.keyUpFlightFollowingCoach(ac, before, executed)

	// The purpose of the first vector off the route (5-6-2).
	clearance := slices.ContainsFunc(executed, func(c string) bool { return strings.HasPrefix(c, "CLRT") })
	if !before.onHeading && !c.Vectored && !clearance && slices.ContainsFunc(executed, keyUpVectorRe.MatchString) {
		c.Vectored = true
		if !slices.ContainsFunc(keyUpVectorWords, func(w string) bool { return strings.Contains(said, w) }) {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: give the purpose of the first vector, e.g. \"vector for spacing\" (7110.65 5-6-2)", callsign))
			// Only in the coach window: the pilot does not ask (Sam).
		}
	}

	// An approach clearance to an aircraft on a vector (5-9-4).
	cleared := slices.ContainsFunc(executed, func(cmd string) bool {
		_, _, ok := s.parseApproachClearance(cmd)
		return ok
	})
	if cleared && before.onHeading {
		if !strings.Contains(said, "mile") {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: give the position from a fix on the final approach course, e.g. \"5 miles from JOPIV\" (7110.65 5-9-4)", callsign))
		}
		if !slices.ContainsFunc(executed, isAltitudeAssignment) && !strings.Contains(said, "until established") {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: on a vector, assign an altitude to maintain until established (7110.65 5-9-4)", callsign))
			questions = append(questions, coachQuestionIntent{Text: "[what altitude until established?|say altitude until we're established?]"})
		}
	}
	c.questions = questions
	return len(questions) > 0
}

// keyUpAppendQuestions adds what the pilot asks to the end of the readback
// tr, after the callsign: "descend and maintain three thousand, right
// heading one one zero, November 3AB, and what's the vector for?"
func (s *Sim) keyUpAppendQuestions(callsign av.ADSBCallsign, tr *speech.RadioTransmission) {
	ac, ok := s.Aircraft[callsign]
	if !ok || len(ac.KeyUp.Coach.questions) == 0 {
		return
	}
	for _, q := range ac.KeyUp.Coach.questions {
		q.Render(tr, s.textRand)
	}
	ac.KeyUp.Coach.questions = nil
}

// keyUpSaysFacility reports whether the transmission names the facility:
// the city of its radio name, or "approach", "departure" or "center" as the
// name of a facility, which the recognizer may have heard without the
// city. "Expect the RNAV runway one approach" does not name one.
func keyUpSaysFacility(said, radioName string) bool {
	city := strings.ToLower(strings.Fields(radioName + " x")[0])
	notFacility := map[string]bool{"the": true, "rnav": true, "ils": true, "visual": true, "localizer": true,
		"gps": true, "vor": true, "cleared": true, "runway": true, "missed": true, "straight-in": true}
	words := strings.Fields(said)
	for i, w := range words {
		if w == city {
			return true
		}
		if (w == "approach" || w == "departure" || w == "center") && i > 0 {
			prev := words[i-1]
			if slices.Contains(keyUpFacilityMisheard[city], prev) {
				return true // "nine approach": Nashville as speech recognition often writes it
			}
			if !notFacility[prev] && !strings.ContainsAny(prev, "0123456789") && !keyUpNumberWords[prev] {
				return true
			}
		}
	}
	return false
}

// keyUpFacilityMisheard are words speech recognition writes for a
// facility's name (Sam, 10-12).
var keyUpFacilityMisheard = map[string][]string{"nashville": {"nine", "niner", "nash", "national", "nashfield"}}

var keyUpNumberWords = map[string]bool{"zero": true, "one": true, "two": true, "three": true, "four": true,
	"five": true, "six": true, "seven": true, "eight": true, "nine": true, "niner": true, "left": true,
	"right": true, "center": true, "alpha": true, "bravo": true, "x-ray": true, "yankee": true, "zulu": true}

// VectorReason is the controller's answer to a pilot who asked for the
// purpose of a vector: the pilot acknowledges it. Given unasked, it is part
// of the vector and gets no answer of its own.
func (s *Sim) VectorReason(tcw TCW, callsign av.ADSBCallsign) (speech.CommandIntent, error) {
	return s.dispatchControlledAircraftCommand(tcw, callsign,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			if !ac.KeyUp.Coach.AskedReason {
				return nil
			}
			ac.KeyUp.Coach.AskedReason = false
			return speech.RogerIntent{}
		})
}

// ConfirmFacility is the controller's "affirmative" to a pilot who asked
// whether this is the facility; the pilot acknowledges it.
func (s *Sim) ConfirmFacility(tcw TCW, callsign av.ADSBCallsign) (speech.CommandIntent, error) {
	return s.dispatchControlledAircraftCommand(tcw, callsign,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			if !ac.KeyUp.Coach.AskedFacility {
				return nil
			}
			ac.KeyUp.Coach.AskedFacility = false
			return speech.RogerIntent{}
		})
}

// keyUpCoachHint posts a coach hint to the controller at tcp.
func (s *Sim) keyUpCoachHint(tcp TCP, text string) {
	s.eventStream.Post(Event{
		Type:         StatusMessageEvent,
		ToController: tcp,
		WrittenText:  "KeyUp coach: " + text,
	})
}

// coachQuestionIntent is a pilot's question at the end of a readback about
// something the controller left out.
type coachQuestionIntent struct {
	Text    string
	Ctrl    *av.Controller
	Airport av.ICAOAirportCode // for {airport}
}

func (q coachQuestionIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	switch {
	case q.Ctrl != nil:
		rt.Add(q.Text, q.Ctrl)
	case q.Airport != "":
		rt.Add(q.Text, q.Airport)
	default:
		rt.Add(q.Text)
	}
}
