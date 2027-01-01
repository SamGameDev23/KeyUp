// client/keyup_landline.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

// KeyUp: the landline. What the controller says with the landline
// push-to-talk key goes to the tower of a satellite that asked for a
// release, not through the pilots' speech recognition: "released" or
// "hold for release", with the callsign or without it when only one
// request is waiting. What is said to center (its name, "APREQ", "point
// out") goes to center (sim/keyup_center.go).

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/util"
)

// SetKeyUpLandline marks the transmission being recorded as one on the
// landline.
func (c *ControlClient) SetKeyUpLandline(landline bool) {
	c.mu.Lock()
	c.keyUpLandline = landline
	c.mu.Unlock()
}

// KeyUpLandline reports whether the transmission is one on the landline.
func (c *ControlClient) KeyUpLandline() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keyUpLandline
}

var keyUpDigitWords = map[string]string{"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "niner": "9", "tree": "3", "fife": "5"}

func (c *ControlClient) keyUpHandleLandline(text, timing string, lg *log.Logger) {
	c.transmissions.Unhold()
	said := strings.ToLower(text)
	if c.State.KeyUpWorksCab() && (!c.State.KeyUpWorksTRACON() || keyUpCabLineWords(said)) {
		c.keyUpCabLandline(text, timing, lg)
		return
	}
	if c.keyUpLandlineForCenter(said) {
		c.keyUpCenterLandline(text, timing, lg)
		return
	}

	command := ""
	switch {
	case strings.Contains(said, "hold"):
		command = "HFR"
	case strings.Contains(said, "releas"):
		command = "REL"
	}

	// The digits said, to tell the requests apart.
	var digits strings.Builder
	for _, w := range strings.Fields(said) {
		if d, ok := keyUpDigitWords[w]; ok {
			digits.WriteString(d)
		} else if strings.Trim(w, "0123456789") == "" {
			digits.WriteString(w)
		}
	}

	var waiting []av.ADSBCallsign
	for callsign, trk := range util.SortedMap(c.State.Tracks) {
		if trk.KeyUpTowerRequest {
			waiting = append(waiting, callsign)
		}
	}
	callsign := av.ADSBCallsign("")
	if len(waiting) == 1 {
		callsign = waiting[0]
	} else {
		for _, cs := range waiting {
			csDigits := strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, string(cs))
			if csDigits != "" && strings.Contains(digits.String(), csDigits) {
				callsign = cs
				break
			}
		}
		if callsign == "" && len(waiting) > 0 {
			callsign = waiting[0] // the first that asked
		}
	}

	decoded := "LANDLINE"
	if callsign != "" && command != "" {
		decoded += " " + string(callsign) + " " + command
	}
	c.postSTTEvent(text, decoded, timing)
	if callsign == "" || command == "" {
		lg.Infof("KeyUp landline: nothing to do for %q (waiting: %v)", text, waiting)
		return
	}
	c.RunAircraftCommands(AircraftCommandRequest{
		Callsign: callsign,
		Commands: command,
	}, func(err error, remainingInput string) {
		if err != nil {
			lg.Infof("KeyUp landline: %v", err)
		}
	})
}

// keyUpCompact is s with only its letters and digits: "a-preq" → "apreq".
func keyUpCompact(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// keyUpSaysAPREQ reports whether "APREQ" is in what was said, as speech
// recognition may write it.
func keyUpSaysAPREQ(said string) bool {
	c := keyUpCompact(said)
	for _, w := range []string{"apreq", "aprec", "aprek", "appreq", "apprec", "approvalrequest", "apeq", "aprick", "apric", "april", "airbreak", "ahbreak", "ibreak", "abreak"} {
		if strings.Contains(c, w) {
			return true
		}
	}
	return false
}

func keyUpSaysPointOut(said string) bool {
	return strings.Contains(keyUpCompact(said), "pointout")
}

// keyUpForCenter reports whether what was said on the landline names
// center: its name, "APREQ" or "point out".
func keyUpForCenter(said string) bool {
	c := keyUpCompact(said)
	return strings.Contains(c, "razorback") || strings.Contains(c, "center") || strings.Contains(c, "memphis") ||
		keyUpSaysAPREQ(said) || keyUpSaysPointOut(said)
}

// keyUpLandlineForCenter reports whether what was said on the landline
// goes to center (Sam, 12-12): what names center always does; "released",
// "hold" or a tower's name go to a tower that asked for a release; while a
// tower's request has had no answer, what is said answers it; anything
// else is the controller calling, and that is center.
func (c *ControlClient) keyUpLandlineForCenter(said string) bool {
	if keyUpForCenter(said) {
		return true
	}
	var waiting, unanswered bool
	for _, trk := range c.State.Tracks {
		waiting = waiting || trk.KeyUpTowerRequest
		unanswered = unanswered || trk.KeyUpTowerUnanswered
	}
	if !waiting {
		return true
	}
	for _, w := range []string{"releas", "hold", "tower", "smyrna", "tune", "olive", "branch", "millington", "rolling"} {
		if strings.Contains(said, w) {
			return false
		}
	}
	if strings.Contains(said, "approach") {
		return true // "(Razorback), Memphis Approach": the controller calls
	}
	return !unanswered
}

// keyUpDigits is the digits in what was said, words and numerals both:
// "november one two three alpha bravo, 15 miles" → "12315".
func keyUpDigits(said string) string {
	var digits strings.Builder
	for _, w := range strings.Fields(strings.ToLower(said)) {
		w = strings.Trim(w, ".,;:!?")
		if d, ok := keyUpDigitWords[w]; ok {
			digits.WriteString(d)
			continue
		}
		for _, r := range w {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			}
		}
	}
	return digits.String()
}

var (
	keyUpFLRe     = regexp.MustCompile(`(?:flight level|fl)\s*(\d{3})\b`)
	keyUpAltRe    = regexp.MustCompile(`\b(\d{1,2})[,.]?(\d{3})\b`)
	keyUpThouRe   = regexp.MustCompile(`\b(\d{1,2}) thousand\b`)
	keyUpDirectRe = regexp.MustCompile(`(?i)\bdirect(?: to)? ([A-Za-z]{2,5})\b`)
)

// keyUpAPREQRequest is the request in an APREQ, for center to restate:
// "/C110" (climb to 11,000), "/E080" (descend), "/A110" (an altitude),
// "/DSYI" (direct SYI, when written as a fix: all capitals).
func keyUpAPREQRequest(text string) string {
	said := keyUpNumberWords(strings.ToLower(text))
	req := ""
	alt := 0
	if m := keyUpFLRe.FindStringSubmatch(said); m != nil {
		alt, _ = strconv.Atoi(m[1])
	} else if m := keyUpThouRe.FindStringSubmatch(said); m != nil {
		n, _ := strconv.Atoi(m[1])
		alt = n * 10
	} else if ms := keyUpAltRe.FindAllStringSubmatch(said, -1); ms != nil {
		m := ms[len(ms)-1]
		n, _ := strconv.Atoi(m[1] + m[2])
		if n >= 1000 && n <= 45000 && n%100 == 0 {
			alt = n / 100
		}
	}
	if alt > 0 {
		verb := "A"
		if strings.Contains(said, "climb") {
			verb = "C"
		} else if strings.Contains(said, "descen") {
			verb = "E"
		}
		req += fmt.Sprintf("/%s%03d", verb, alt)
	}
	if m := keyUpDirectRe.FindStringSubmatch(text); m != nil && m[1] == strings.ToUpper(m[1]) {
		req += "/D" + m[1]
	}
	if m := keyUpApproachRe.FindStringSubmatch(said); m != nil {
		rwy := m[2]
		if len(rwy) == 1 {
			rwy = "0" + rwy
		}
		req += "/P" + strings.ToUpper(m[1]) + "." + rwy + strings.ToUpper(m[3][:min(1, len(m[3]))])
	}
	return req
}

var keyUpApproachRe = regexp.MustCompile(`\b(rnav|gps|ils|vor|loc|localizer|visual)\b(?: [yz])?(?: approach)?(?: (?:to |for )?runway)? (\d{1,2})(?: (left|right|center))?`)

// keyUpNumberWords writes digits said as words as numerals, joined: "climb
// to one six thousand" → "climb to 16 thousand", "runway three six" →
// "runway 36".
func keyUpNumberWords(said string) string {
	var out []string
	digits := ""
	for _, w := range strings.Fields(said) {
		t := strings.Trim(w, ".,;:!?")
		if d, ok := keyUpDigitWords[t]; ok {
			digits += d
			continue
		}
		if digits != "" {
			out = append(out, digits)
			digits = ""
		}
		out = append(out, w)
	}
	if digits != "" {
		out = append(out, digits)
	}
	return strings.Join(out, " ")
}

// keyUpCenterLandline sends what was said to center: the call ("Razorback,
// Nashville Approach, APREQ"), an APREQ or a point out about one of the
// controller's aircraft, named by its callsign.
func (c *ControlClient) keyUpCenterLandline(text, timing string, lg *log.Logger) {
	digits := keyUpDigits(text)

	// The controller's aircraft; the one whose callsign digits are said
	// (the longest, if more than one fits).
	var mine []av.ADSBCallsign
	callsign := av.ADSBCallsign("")
	best := 0
	for cs, trk := range util.SortedMap(c.State.Tracks) {
		if trk.FlightPlan == nil || !c.State.UserControlsPosition(trk.FlightPlan.TrackingController) &&
			!c.State.UserControlsPosition(trk.ControllerFrequency) {
			continue
		}
		mine = append(mine, cs)
		csDigits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, string(cs))
		if csDigits != "" && len(csDigits) > best && strings.Contains(digits, csDigits) {
			callsign, best = cs, len(csDigits)
		}
	}

	command := ""
	switch {
	case callsign != "" && keyUpSaysPointOut(text):
		command = "ZLPO"
	case callsign != "":
		command = "ZLAPREQ" + keyUpAPREQRequest(text)
	case len(mine) == 0:
	case digits != "" && (keyUpSaysAPREQ(text) || keyUpSaysPointOut(text) || strings.Contains(strings.ToLower(text), "request")):
		// A callsign was said, but not one of the controller's.
		command, callsign = "ZLSAY", mine[0]
	case strings.Contains(strings.ToLower(text), "approach") || keyUpForCenter(strings.ToLower(text)):
		// The call ("Razorback, Nashville Approach", however the name was
		// heard): center answers "go for Razorback". The answer goes out
		// with one of the controller's aircraft; it does not name it.
		command, callsign = "ZLCALL", mine[0]
	}

	decoded := "LANDLINE CENTER"
	if command != "" && command != "ZLCALL" && command != "ZLSAY" {
		decoded += " " + string(callsign) + " " + command
	}
	c.postSTTEvent(text, decoded, timing)
	if command == "" {
		lg.Infof("KeyUp landline: nothing to do for center for %q", text)
		return
	}
	c.RunAircraftCommands(AircraftCommandRequest{
		Callsign: callsign,
		Commands: command,
	}, func(err error, remainingInput string) {
		if err != nil {
			lg.Infof("KeyUp landline (center): %v", err)
		}
	})
}
