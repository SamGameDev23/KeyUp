// sim/keyup_altimeter.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp coach: the altimeter setting for arrivals (7110.65 4-7-10).
//
// An IFR arrival that reports the ATIS code on first contact has the
// altimeter setting; one that doesn't needs it from the controller: the
// setting of its destination. Airports without a tower have no ATIS, so
// their arrivals never report one; in ZME training they may be given the
// facility's main airport's setting (Nashville) as well as their own. An
// arrival that is to advise when it has the weather gets it that way.
//
// When the first transmission to such an arrival has no altimeter setting,
// the pilot asks for it at the end of the readback and a hint goes to the
// messages window; a setting that is not the destination's gets a hint.
// Arrivals report the ATIS 60% of the time (vice: 85%).

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// keyUpATISChance is how often an arrival to an airport with an ATIS
// reports it on first contact.
const keyUpATISChance = 0.6

// keyUpNoATIS reports whether the arrival has no ATIS to report: its
// destination has no tower.
func keyUpNoATIS(ac *Aircraft) bool {
	return isUncontrolledAirport(ac.ArrivalAirport)
}

// keyUpCheckAltimeter checks the altimeter setting in a transmission to an
// arrival, and gives a hint on the first transmission if it is needed and
// not there.
func (s *Sim) keyUpCheckAltimeter(ac *Aircraft, before keyUpCoachState, executed []string, said string) {
	c := &ac.KeyUp.Coach
	if ac.TypeOfFlight != av.FlightTypeArrival || ac.FlightRules != av.FlightRulesIFR || ac.ArrivalAirport == "" {
		return
	}
	// The pilot reported the ATIS, which has the altimeter setting: giving
	// it again is not needed (Sam, 15-12). Once a hint.
	saidSetting, saidOK := keyUpSaidAltimeter(said)
	if !saidOK && slices.Contains(executed, "ALTM") {
		// The recognizer heard an altimeter setting without the word
		// "altimeter" ("the national terminal is two nine eight nine";
		// Sam, 17-12): the setting is the digits in it.
		saidSetting, saidOK = keyUpLooseAltimeter(said), true
	}
	if ac.ReportedATIS != "" && !c.AskedAltimeter && !c.ATISAltimeterHinted {
		if saidOK {
			c.ATISAltimeterHinted, c.AltimeterDone = true, true
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s reported information %s: the altimeter is not needed, the ATIS has it (7110.65 4-7-10)",
				ac.ADSBCallsign, ac.ReportedATIS))
			return
		}
	}
	if c.AltimeterDone {
		return
	}
	dest := ac.ArrivalAirport
	name := faaID(dest)

	if setting, ok := saidSetting, saidOK; ok {
		c.AltimeterDone = true
		if c.AskedAltimeter && setting != 0 {
			c.altimeterReadback = setting
		}
		c.AskedAltimeter = false
		accepted := s.keyUpAcceptedAltimeters(dest)
		if len(accepted) > 0 && setting != 0 && !slices.ContainsFunc(accepted, func(a keyUpAltimeter) bool { return a.setting == setting }) {
			s.keyUpCoachHint(before.tcp, fmt.Sprintf("%s: the altimeter for %s is %s, not %s (7110.65 4-7-10)",
				ac.ADSBCallsign, name, keyUpListAltimeters(name, accepted), keyUpFormatAltimeter(setting)))
		}
		return
	}

	if !before.firstContact {
		return
	}
	if ac.ReportedATIS != "" || slices.Contains(executed, "ADVWX") {
		// The ATIS has it, or the pilot will get the weather.
		c.AltimeterDone = true
		return
	}
	accepted := s.keyUpAcceptedAltimeters(dest)
	hint := fmt.Sprintf("%s: no ATIS reported; give the altimeter for %s", ac.ADSBCallsign, name)
	if len(accepted) > 0 {
		hint += " (" + keyUpListAltimeters(name, accepted) + ")"
	}
	// Only the coach says so; the pilot does not ask (Sam, 17-12: on a busy
	// frequency the questions took too much time).
	s.keyUpCoachHint(before.tcp, hint+" (7110.65 4-7-10)")
}

type keyUpAltimeter struct {
	airport string
	setting int // hundredths of an inch: 3012
}

// keyUpAcceptedAltimeters returns the settings that may be given to an
// arrival to the airport: its own, or the nearest within 30 nm if it has
// none; for an airport without a tower also the facility airport's.
func (s *Sim) keyUpAcceptedAltimeters(icao av.ICAOAirportCode) []keyUpAltimeter {
	var accepted []keyUpAltimeter
	if a, ok := s.keyUpAltimeterFor(icao); ok {
		accepted = append(accepted, a)
	}
	if isUncontrolledAirport(icao) {
		for ap, metar := range util.SortedMap(s.State.METAR) {
			if faaID(ap) == s.State.Facility && ap != icao {
				a := keyUpAltimeter{airport: faaID(ap), setting: keyUpSetting(metar.Altimeter_inHg())}
				if !slices.Contains(accepted, a) { // the nearest may be it already
					accepted = append(accepted, a)
				}
			}
		}
	}
	return accepted
}

// keyUpAltimeterFor returns the airport's altimeter setting, or that of the
// nearest airport within 30 nm with weather if it has none (as the SSA's
// altimeter list).
func (s *Sim) keyUpAltimeterFor(icao av.ICAOAirportCode) (keyUpAltimeter, bool) {
	if metar, ok := s.State.METAR[icao]; ok {
		return keyUpAltimeter{airport: faaID(icao), setting: keyUpSetting(metar.Altimeter_inHg())}, true
	}
	ap, ok := db.DB.Airports[icao]
	if !ok {
		return keyUpAltimeter{}, false
	}
	var nearest keyUpAltimeter
	found, best := false, float32(30)
	for other, metar := range util.SortedMap(s.State.METAR) {
		if oap, ok := db.DB.Airports[other]; ok {
			if d := math.NMDistance2LL(ap.Location, oap.Location); d < best {
				nearest = keyUpAltimeter{airport: faaID(other), setting: keyUpSetting(metar.Altimeter_inHg())}
				best, found = d, true
			}
		}
	}
	return nearest, found
}

func keyUpSetting(inHg float32) int { return int(inHg*100 + 0.5) }

func keyUpFormatAltimeter(setting int) string {
	return fmt.Sprintf("%d.%02d", setting/100, setting%100)
}

// keyUpListAltimeters writes the settings for a hint: "30.12" for the
// destination's own, else with where they are from: "30.12 (M54) or 30.14
// (BNA)".
func keyUpListAltimeters(dest string, alts []keyUpAltimeter) string {
	if len(alts) == 1 && alts[0].airport == dest {
		return keyUpFormatAltimeter(alts[0].setting)
	}
	var parts []string
	for _, a := range alts {
		parts = append(parts, keyUpFormatAltimeter(a.setting)+" ("+a.airport+")")
	}
	return strings.Join(parts, " or ")
}

var keyUpDigitWords = map[string]string{"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "niner": "9", "tree": "3", "fife": "5"}

// keyUpLooseAltimeter finds an altimeter setting in what the controller
// said without the word "altimeter": four digits in a row that make a
// setting (27.50 to 31.50), the last such; 0 if there are none. A
// callsign's digits come first, and the setting after them.
func keyUpLooseAltimeter(said string) int {
	words := strings.Fields(strings.NewReplacer(",", " ", "?", " ", ".", " ").Replace(said))
	setting, digits := 0, ""
	check := func() {
		for i := 0; i+4 <= len(digits); i++ {
			if v, err := strconv.Atoi(digits[i : i+4]); err == nil && v >= 2750 && v <= 3150 {
				setting = v
			}
		}
	}
	for _, w := range words {
		if d, ok := keyUpDigitWords[w]; ok {
			digits += d
		} else if strings.Trim(w, "0123456789") == "" {
			digits += w
		} else {
			check()
			digits = ""
		}
	}
	check()
	return setting
}

// keyUpSaidAltimeter finds "altimeter" and the setting after it in what the
// controller said: "altimeter three zero one two", "altimeter 3012",
// "altimeter 30.12". ok is set if "altimeter" was said; the setting is 0
// if it wasn't understood.
func keyUpSaidAltimeter(said string) (setting int, ok bool) {
	words := strings.Fields(strings.NewReplacer(",", " ", "?", " ").Replace(said))
	i := slices.Index(words, "altimeter")
	if i == -1 {
		return 0, false
	}
	digits := ""
	for _, w := range words[i+1:] {
		w = strings.TrimSuffix(w, ".")
		if d, ok := keyUpDigitWords[w]; ok {
			digits += d
		} else if n := strings.ReplaceAll(w, ".", ""); n != "" && strings.Trim(n, "0123456789") == "" {
			digits += n
		} else {
			break
		}
		if len(digits) >= 4 {
			break
		}
	}
	if len(digits) != 4 {
		return 0, true
	}
	v, _ := strconv.Atoi(digits)
	return v, true
}

// keyUpAnswerIntents adds what the pilot says to what the coach answered:
// the altimeter setting the pilot asked for, read back (in place of a
// "roger"), or "roger" if there is nothing else to read back.
func (s *Sim) keyUpAnswerIntents(callsign av.ADSBCallsign, intents []speech.CommandIntent) []speech.CommandIntent {
	if ac, ok := s.Aircraft[callsign]; ok && ac.KeyUp.Coach.altimeterReadback != 0 {
		setting := ac.KeyUp.Coach.altimeterReadback
		ac.KeyUp.Coach.altimeterReadback = 0
		intents = slices.DeleteFunc(intents, func(i speech.CommandIntent) bool {
			_, roger := i.(speech.RogerIntent)
			return roger
		})
		return append(intents, altimeterReadbackIntent{Setting: setting})
	}
	if len(intents) == 0 {
		intents = append(intents, speech.RogerIntent{})
	}
	return intents
}

// altimeterReadbackIntent is the pilot reading back an altimeter setting.
type altimeterReadbackIntent struct {
	Setting int
}

func (a altimeterReadbackIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	names := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "niner"}
	var words []string
	for _, d := range fmt.Sprintf("%04d", a.Setting) {
		words = append(words, names[d-'0'])
	}
	rt.Add("[altimeter|] " + strings.Join(words, " "))
}
