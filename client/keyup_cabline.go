// client/keyup_cabline.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

// KeyUp: what is said on the landline in the tower cab, between ground,
// local and departure (MEM ATCT SOP 3-1-1, 4-1-3), turned into what
// sim/keyup_cabline.go understands: LL/REQ/27/B/1 for "Local, Ground, one to
// cross runway 27 at Bravo".

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mmp/vice/log"
	"github.com/mmp/vice/server"
)

var keyUpLetterWords = map[string]string{
	"alpha": "A", "alfa": "A", "bravo": "B", "charlie": "C", "charley": "C", "delta": "D", "echo": "E",
	"foxtrot": "F", "fox": "F", "golf": "G", "hotel": "H", "india": "I", "juliet": "J", "juliett": "J", "juliette": "J",
	"kilo": "K", "lima": "L", "mike": "M", "november": "N", "oscar": "O", "papa": "P", "poppa": "P", "quebec": "Q", "romeo": "R",
	"sierra": "S", "tango": "T", "uniform": "U", "victor": "V", "whiskey": "W", "whisky": "W", "xray": "X", "x-ray": "X",
	"yankee": "Y", "zulu": "Z"}

var (
	// The runways of Memphis and Nashville. A 2 on its own is a number of
	// aircraft.
	keyUpCabRunwayRe = regexp.MustCompile(`\b(0?9|2 ?7|1 ?8|3 ?6|2 ?0|3 ?1|1 ?3|0?2(?: ?(?:left|right|center|centre|l|r|c)\b))`)
	keyUpCabSideRe   = regexp.MustCompile(`^ ?(left|right|center|centre|l|r|c)\b`)
	keyUpCabTwyRe    = regexp.MustCompile(`\b(?:at|on|and|via|taxiway)\s+(?:taxiway\s+)?([a-z][a-z-]*)(?:\s+(\d{1,2})\b)?`)
	keyUpCabCountRe  = regexp.MustCompile(`\b(\d)\s+(?:aircraft |airplanes? |planes? |more )?(?:to cross|crossing|across|for)`)
)

// keyUpM03Re is the TRACON's name.
var keyUpM03Re = regexp.MustCompile(` (?:m|em|mike|memphis) ?(?:0|o|oh|zero)[ -]?(?:3|three) | m03 `)

// keyUpCabLineWords reports whether a call on the landline is about the
// runways, and not about the releases of the satellites: with the TRACON
// and the cab on one controller both are on the line.
func keyUpCabLineWords(said string) bool {
	for _, w := range []string{"cross", "ground", "going around", "go around", "missed"} {
		if strings.Contains(said, w) {
			return true
		}
	}
	return false
}

// KeyUpParseCabLine is the command for what was said on the landline, or ""
// if there is nothing in it that the other positions could answer.
func KeyUpParseCabLine(text string) string {
	said := strings.ToLower(text)
	said = strings.Map(func(r rune) rune {
		if strings.ContainsRune(".,;:!?", r) {
			return ' '
		}
		return r
	}, said)
	words := strings.Fields(said)
	// "One to cross" and "won to cross"; "to" is only the number 2 before "to
	// cross".
	for i, w := range words {
		if (w == "to" || w == "too") && i+2 < len(words) && words[i+1] == "to" && strings.HasPrefix(words[i+2], "cross") {
			words[i] = "two"
		}
		if w == "won" {
			words[i] = "one"
		}
	}
	said = strings.Join(words, " ")
	spoken := keyUpNumberWords(said)
	has := func(ws ...string) bool {
		return slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(" "+spoken+" ", w) })
	}

	// Departure at Memphis is M03: "M zero three", "em oh three", "mike 0 3".
	m03 := keyUpM03Re.MatchString(" " + spoken + " ")
	dep := m03 || has("departure", "approach")
	if m03 {
		spoken = strings.TrimSpace(keyUpM03Re.ReplaceAllString(" "+spoken+" ", " departure "))
	}

	if has("going around", "go around", "goes around", "went around", "on the go", "missed") {
		if m := regexp.MustCompile(`\d{2,4}`).FindString(spoken); m != "" {
			return "LL/GA/" + keyUpGoAroundDigits(spoken)
		} else if dep && !has("runway heading", "heading") {
			return "LL/DEP" // "Departure, Local, go around": the call
		}
		return "LL/GA/"
	}

	switch {
	case has("request release", "request a release", "requesting release", "like a release", "need a release", "release on", "release for", "for release"):
		if !has("hold for release", "holding for release") {
			return "LL/REL/" + regexp.MustCompile(`\d+`).FindString(strings.ReplaceAll(spoken, "departure", ""))
		}
		return "LL/ROGER"
	case has("releases", "released", "hold for release", "holding for release", "hold departures", "holding departures", "hold the departures", "departures on hold"):
		return "LL/ROGER" // the readback
	}

	runway, rest := "", spoken
	at := max(strings.Index(spoken, "runway"), 0)
	loc := keyUpCabRunwayRe.FindStringIndex(spoken[at:])
	if loc == nil && at > 0 {
		at, loc = 0, keyUpCabRunwayRe.FindStringIndex(spoken)
	}
	if loc != nil {
		from, to := at+loc[0], at+loc[1]
		if side := keyUpCabSideRe.FindString(spoken[to:]); side != "" {
			to += len(side)
		}
		for i, r := range strings.ReplaceAll(spoken[from:to], " ", "") {
			if r >= '0' && r <= '9' && !(r == '0' && i == 0) {
				runway += string(r)
			} else if r > '9' {
				runway += strings.ToUpper(string(r))
				break
			}
		}
		rest = spoken[:from] + "| " + spoken[to:]
	}
	// "At Papa and Sierra three"; the letters after "approved" are the
	// controller's initials.
	var twys []string
	for _, m := range keyUpCabTwyRe.FindAllStringSubmatch(rest, -1) {
		t := ""
		if l, ok := keyUpLetterWords[m[1]]; ok {
			t = l + m[2]
		} else if len(m[1]) == 1 && m[1] != "a" {
			t = strings.ToUpper(m[1]) + m[2]
		}
		if t != "" && !slices.Contains(twys, t) {
			twys = append(twys, t)
		}
	}
	twy := strings.Join(twys, ".")
	if twy == "" {
		// "Cross 27 Bravo."
		short := rest[strings.Index(rest, "|")+1:]
		for _, w := range []string{"approve", "standby", "stand by", "roger"} {
			short, _, _ = strings.Cut(short, w)
		}
		for _, w := range strings.Fields(short) {
			if l, ok := keyUpLetterWords[w]; ok {
				twy = l
				break
			}
		}
	}

	cross := has("cross", "across")
	switch {
	case has("complete", "completed", " all across", "clear of", "are across", "is across"):
		return "LL/DONE/" + runway
	case has("stand by", "standby", "call you back", "call you right back", "i'll call you", "i will call you"):
		return "LL/STANDBY/" + runway
	case has("unable", "hold short", "holding short", "hold them", "hold him", "disapproved", "not approved", " negative"):
		return "LL/NO/" + runway
	case has("approved", "approve", "go ahead and cross", "affirm"):
		return "LL/OK/" + runway + "/" + twy
	case cross:
		n := 1
		if m := keyUpCabCountRe.FindStringSubmatch(spoken); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		if n == 0 {
			n = 1
		}
		// The sim takes it as a question from ground or as an instruction from
		// local, whichever the controller is.
		return "LL/ASK/" + runway + "/" + twy + "/" + strconv.Itoa(n)
	case dep:
		return "LL/DEP"
	case has("roger", "copy", "wilco", "thank"):
		return "LL/ROGER"
	case has("local", "tower", "ground", "go ahead"):
		return "LL/CALL"
	}
	return ""
}

// keyUpGoAroundDigits is the flight number in a go-around call: the first
// digits said, not the altitude or the heading.
func keyUpGoAroundDigits(spoken string) string {
	for _, end := range []string{"going around", "go around", "goes around", "went around", "on the go", "missed"} {
		if i := strings.Index(spoken, end); i > 0 {
			if m := regexp.MustCompile(`\d+`).FindAllString(spoken[:i], -1); m != nil {
				return m[len(m)-1]
			}
		}
	}
	return regexp.MustCompile(`\d+`).FindString(spoken)
}

// keyUpCabLandline sends what was said on the landline to the sim.
func (c *ControlClient) keyUpCabLandline(text, timing string, lg *log.Logger) {
	command := KeyUpParseCabLine(text)
	c.postSTTEvent(text, strings.TrimSpace("LANDLINE "+strings.TrimPrefix(command, "LL/")), timing)
	if command == "" {
		lg.Infof("KeyUp landline: nothing to do for %q", text)
		return
	}
	args := &server.KeyUpCabLineArgs{ControllerToken: c.controllerToken, Command: command}
	c.addCall(makeRPCCall(c.client.Go(server.KeyUpCabLineRPC, args, nil, nil), nil))
}
