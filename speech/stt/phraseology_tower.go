// speech/stt/phraseology_tower.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// KeyUp: the words of ground and local control (7110.65 3-7, 3-8, 3-9,
// 3-10), for an aircraft of the tower cab (sim/keyup_cab.go). They are a
// phraseology of their own: "taxi via Juliet" or "cross runway 27" mean
// nothing to an aircraft a TRACON works, and approach clearances nothing to
// one here. The commands are TW/<what>/<arguments>, which
// sim/keyup_cabradio.go carries out.

var towerPhraseology = sync.OnceValue(func() *phraseology {
	p := &phraseology{grammar: newGrammar()}
	p.defineSlots()
	p.defineSpeedRules()
	p.defineAltitudeRules()
	p.defineHeadingRules()
	p.defineRadioRules()
	p.defineKeyUpRules()
	p.defineAdvisoryRules()
	p.defineDiscourseRules()
	// Frequency changes and go-arounds have the tower's own words below.
	p.rules = slices.DeleteFunc(p.rules, func(r *rule) bool {
		switch r.category {
		case categoryContact, categoryTraffic, categoryLandmark, categoryApproachClearance, categoryApproachExpect:
			return true
		}
		return strings.HasPrefix(r.template, "go around") || slices.ContainsFunc([]string{"clearance on request", "{fix_direct}",
			"downwind", "pattern", "{aircraft_type}", "stand by", "traffic", "resume own navigation"},
			func(s string) bool { return strings.Contains(r.template, s) })
	})
	p.defineTowerRules()
	return p
})

// phraseologyFor is the phraseology for instructions to an aircraft.
func phraseologyFor(ac *Aircraft) *phraseology {
	if ac != nil && ac.Tower {
		return towerPhraseology()
	}
	return thePhraseology()
}

// readTaxiways reads the taxiways of a route: "juliet, romeo", "november,
// mike one". A letter that the airport does not have is only taken when it
// was said as a word.
func (d *decoding) readTaxiways(pos int) []match {
	one := func(pos int) (name string, end int, evidence float32) {
		letter, next, ev, ok := d.letterAt(pos)
		if slices.Contains(towerSierra, d.text(pos)) && slices.Contains(d.aircraft.Taxiways, "S") && (ok || d.holdShortAt(pos+1)) {
			// "Taxi short hold short of Bravo" (Sam, 1-1).
			letter, next, ev, ok = "S", pos+1, d.tokens[pos].sounds.weight(), true
		}
		if !ok {
			return "", 0, 0
		}
		best, bestEnd, bestEv := "", 0, float32(0)
		if slices.Contains(d.aircraft.Taxiways, letter) {
			best, bestEnd, bestEv = letter, next, ev
		}
		for _, r := range d.readNumbers(next) {
			if n := letter + strconv.Itoa(r.value()); slices.Contains(d.aircraft.Taxiways, n) && r.end > bestEnd {
				best, bestEnd, bestEv = n, r.end, ev+r.evidence
			}
		}
		if best == "" && len(d.text(pos)) > 2 {
			// "Foxtrot" at an airport without one: the pilot has to say so.
			return letter, next, ev * 0.8
		}
		return best, bestEnd, bestEv
	}
	var ms []match
	var names []string
	total := float32(0)
	for p := pos; p < len(d.tokens) && len(names) < 14; {
		if t := d.text(p); len(names) > 0 && (t == "and" || t == "then" || t == "taxiway") {
			p++
			continue
		}
		if d.holdShortAt(p) {
			break // "Sierra, hotel short of Bravo"
		}
		name, end, ev := one(p)
		if name == "" {
			break
		}
		names = append(names, name)
		total += ev
		p = end
		ms = append(ms, match{end: end, evidence: total, values: []any{strings.Join(names, ".")}})
	}
	return ms
}

// towerSierra is what speech recognition makes of "Sierra".
var towerSierra = []string{"share", "short", "sure", "sara", "sarah", "sera", "sierras", "shiera", "ciara", "cierra", "siera", "sears"}

// holdShortAt reports whether "hold short" is at pos, as it is heard: "hotel
// short".
func (d *decoding) holdShortAt(pos int) bool {
	return pos+1 < len(d.tokens) && slices.Contains([]string{"hold", "holds", "hole", "hotel", "whole", "old", "holt"}, d.text(pos)) &&
		slices.Contains([]string{"short", "shirt", "sort", "sure", "shore"}, d.text(pos+1))
}

// towerTraffic are the words traffic is described by, with what the sim
// matches (cabTypeMatches): a type, a maker, or an airline.
var towerTraffic = map[string]string{
	"cessna": "CESSNA", "skyhawk": "SKYHAWK", "skylane": "SKYLANE", "cherokee": "CHEROKEE", "piper": "PIPER", "warrior": "WARRIOR",
	"archer": "ARCHER", "seminole": "SEMINOLE", "cirrus": "CIRRUS", "bonanza": "BONANZA", "baron": "BARON", "beech": "BEECH",
	"beechcraft": "BEECH", "diamond": "DIAMOND", "boeing": "BOEING", "airbus": "AIRBUS", "embraer": "EMBRAER", "crj": "CRJ",
	"c r j": "CRJ", "erj": "EMBRAER", "e r j": "EMBRAER", "regional": "REGIONAL", "regional jet": "REGIONAL", "r j": "REGIONAL", "rj": "REGIONAL",
	"helicopter": "HELICOPTER", "helo": "HELO", "caravan": "CARAVAN", "heavy": "HEAVY", "m d": "MD", "md": "MD",
	"fedex": "FDX", "southwest": "SWA", "delta": "DAL", "american": "AAL", "united": "UAL", "skywest": "SKW", "envoy": "ENY",
	"brickyard": "RPA", "endeavor": "EDV", "allegiant": "AAY", "frontier": "FFT", "frontier flight": "FFT", "spirit": "NKS", "ups": "UPS",
	"u p s": "UPS", "jetblue": "JBU", "jet blue": "JBU", "alaska": "ASA", "blue streak": "JIA", "bluestreak": "JIA", "piedmont": "PDT",
	"breeze": "MXY", "moxy": "MXY", "air canada": "ACA", "west jet": "WJA", "westjet": "WJA", "speedbird": "BAW", "sun country": "SCX",
	"atlas": "GTI", "giant": "GTI", "company": "COMPANY",
}

// readTowerTraffic reads what the controller calls the other aircraft: "the
// CRJ", "the Southwest seven thirty seven", "Allegiant four thirty two". What
// was said of it is joined by dots.
func (d *decoding) readTowerTraffic(pos int) []match {
	var ms []match
	var desc []string
	var ev float32
	for p := pos; p < len(d.tokens) && len(desc) < 3; {
		word, end, ok := "", 0, false
		for n := min(3, len(d.tokens)-p); n > 0 && !ok; n-- {
			var said []string
			for _, tok := range d.tokens[p : p+n] {
				said = append(said, tok.text)
			}
			if word, ok = towerTraffic[strings.Join(said, " ")]; ok {
				end = p + n
			}
		}
		if ok {
			for ; p < end; p++ {
				ev += d.tokens[p].sounds.weight()
			}
			if !slices.Contains(desc, word) {
				desc = append(desc, word)
			}
			ms = append(ms, match{end: end, evidence: ev, values: []any{strings.Join(desc, ".")}})
			continue
		}
		if slices.Contains([]string{"jet", "aircraft"}, d.tokens[p].text) && len(desc) > 0 {
			p++
			ms = append(ms, match{end: p, evidence: ev, values: []any{strings.Join(desc, ".")}})
			continue
		}
		// "Seven thirty seven", "A320": the number of the type or the flight.
		best := match{}
		for _, r := range d.readNumbers(p) {
			if d.tokens[r.end-1].text == "on" && r.end-1 > p {
				continue // "the 737 on your right"
			}
			if next := d.text(min(r.end, len(d.tokens)-1)); r.end < len(d.tokens) && r.end-1 > p && (next == "mile" || next == "miles") {
				continue // "the Cessna 172, one mile final"
			}
			if v := r.value(); (v >= 100 && v <= 999 || v >= 1700 && v <= 1900 || v == 11 || len(desc) > 0 && len(desc[len(desc)-1]) == 3 && v > 9) && r.end > best.end {
				best = match{end: r.end, evidence: ev + r.evidence, values: []any{strings.Join(append(slices.Clone(desc), strconv.Itoa(v)), ".")}}
			}
		}
		if best.end == 0 {
			break
		}
		return append(ms, best)
	}
	return ms
}

func (p *phraseology) defineTowerRules() {
	p.slot("taxiways", (*decoding).readTaxiways)
	p.slot("tower_traffic", (*decoding).readTowerTraffic)
	p.define("taxiway", "{taxiways}", func(c captured) any {
		if s := c.str(0); !strings.Contains(s, ".") {
			return s
		}
		return nil
	})

	// A runway the airport has.
	runway := func(c captured) any {
		n := strconv.Itoa(c.int(0))
		for word, letter := range map[string]string{"left": "L", "right": "R", "center": "C", "centre": "C"} {
			if c.said(word) {
				n += letter
			}
		}
		if len(c.d.aircraft.TowerRunways) > 0 && !slices.Contains(c.d.aircraft.TowerRunways, n) {
			return nil
		}
		return n
	}
	p.define("rwy", "[runway|runways] {runway_number}", runway)
	p.define("rwy", "[runway|runways] {runway_number} left|right|center|centre", runway)
	p.define("the_rwy", "runway {runway_number}", runway)
	p.define("the_rwy", "runway {runway_number} left|right|center|centre", runway)

	p.define("via", "[taxi] via [taxiway|taxiways] {taxiways}", func(c captured) any { return c.str(0) })
	p.define("at_twy", "at|on [taxiway] [intersection] {taxiway} [intersection]", func(c captured) any { return c.str(0) })
	p.define("side", "left", func(captured) any { return "L" })
	p.define("side", "right", func(captured) any { return "R" })
	p.define("full", "[full] length", func(captured) any { return "" })

	cmd := func(code string) func(captured) string { return func(captured) string { return "TW/" + code } }
	str := func(c captured, i int) string {
		if i < len(c.values) && c.has(i) {
			return c.str(i)
		}
		return ""
	}

	///////////////////////////////////////////////////////////////////////
	// Ground
	p.command("push|pushback|pushing [back] approved", cmd("PUSH"))
	p.command("push back approved", cmd("PUSH"))
	p.command("cleared|clear to push [back]", cmd("PUSH"))
	p.command("push|pushback [back] at your discretion", cmd("PUSH"))
	p.command("push|pushback [back] [is] approved [advise|call] [when] [ready] [to|for] [taxi]", cmd("PUSH"))
	// "Push and start onto November approved, face south."
	for _, w := range [][3]string{{"north", "@N", "@S"}, {"south", "@S", "@N"}, {"east", "@E", "@W"}, {"west", "@W", "@E"},
		{"northeast", "@NE", "@SW"}, {"northwest", "@NW", "@SE"}, {"southeast", "@SE", "@NW"}, {"southwest", "@SW", "@NE"},
		{"north east", "@NE", "@SW"}, {"north west", "@NW", "@SE"}, {"south east", "@SE", "@NW"}, {"south west", "@SW", "@NE"}} {
		p.define("face", "face|facing|nose [to] [the] "+w[0], func(captured) any { return w[1] })
		p.define("face", "tail [to] [the] "+w[0], func(captured) any { return w[2] })
	}
	p.define("face", "face|facing [taxiway] {taxiway}", func(c captured) any { return c.str(0) })
	const push = "push|pushback|pushing [back] [and] [start]"
	for _, f := range []string{"", " {face}"} {
		face := func(i int) func(captured) string { return func(c captured) string { return "TW/PUSH//" + str(c, i) } }
		p.command(push+" approved"+f, face(0))
		p.command(push+" on|onto|to [taxiway] {taxiway} approved"+f, face(1))
		p.command(push+" approved on|onto|to [taxiway] {taxiway}"+f, face(1))
	}
	p.command("standby|stand by", cmd("STANDBY"))

	// Class B: "cleared through the Bravo at or below 2,500".
	for _, f := range []string{"cleared|clear through|into|in|via [the] [memphis|nashville] [class] bravo|charlie [airspace]",
		"cleared|clear to enter|transition [through] [the] [memphis|nashville] [class] bravo|charlie [airspace]",
		"bravo transition approved", "transition approved", "[class] bravo clearance approved",
		"transition [through] [the] [class] bravo|charlie approved"} {
		p.command(f, cmd("BRAVO"))
		p.command(f+" [maintain] [vfr] at [or] [below] {altitude}", func(c captured) string { return fmt.Sprintf("TW/BRAVO/%d", c.int(0)) })
		p.command(f+" [and] maintain [vfr] [at] [or] [below] {altitude}", func(c captured) string { return fmt.Sprintf("TW/BRAVO/%d", c.int(0)) })
	}

	p.command("{the_rwy} {via}", func(c captured) string { return "TW/TAXI/" + str(c, 0) + "/" + str(c, 1) })
	// "Runway three six left, taxi November, Mike one."
	p.command("{the_rwy} taxi [on] [taxiway|taxiways] {taxiways}", func(c captured) string { return "TW/TAXI/" + str(c, 0) + "/" + str(c, 1) })
	p.command("taxi [to] {the_rwy} [on] [taxiway|taxiways] {taxiways}", func(c captured) string { return "TW/TAXI/" + str(c, 0) + "/" + str(c, 1) })
	p.command("{the_rwy} {at_twy} {via}", func(c captured) string {
		return "TW/TAXI/" + str(c, 0) + "/" + str(c, 2) + "." + str(c, 1)
	})
	p.command("{the_rwy} intersection {taxiway} {via}", func(c captured) string {
		return "TW/TAXI/" + str(c, 0) + "/" + str(c, 2) + "." + str(c, 1)
	})
	p.command("taxi [to] {the_rwy}", func(c captured) string { return "TW/TAXI/" + str(c, 0) + "/" })
	p.command("taxi [to] {the_rwy} {via}", func(c captured) string { return "TW/TAXI/" + str(c, 0) + "/" + str(c, 1) })
	p.command("taxi [to] {the_rwy} {at_twy} {via}", func(c captured) string {
		return "TW/TAXI/" + str(c, 0) + "/" + str(c, 2) + "." + str(c, 1)
	})
	p.command("taxi via [taxiway|taxiways] {taxiways} to {the_rwy}", func(c captured) string {
		return "TW/TAXI/" + str(c, 1) + "/" + str(c, 0)
	})
	p.command("taxi via [taxiway|taxiways] {taxiways}", func(c captured) string { return "TW/TAXI//" + str(c, 0) })
	p.command("[continue] taxi [straight] [ahead] [on] {taxiways}", func(c captured) string { return "TW/TAXI//" + str(c, 0) })
	const parking = "ramp|parking|gate|terminal|spot|stand|fbo|apron|hangar|area"
	to := "[the] [your|fedex|ups|north|south|terminal|satellite|gate|guard|east|west|general|signature|atlantic] [cargo|aviation] " + parking
	p.command("taxi [to] signature|atlantic", cmd("RAMP//"))
	p.command("taxi [to] signature|atlantic {via}", func(c captured) string { return "TW/RAMP//" + str(c, 0) })
	p.command("taxi [to] "+to, cmd("RAMP//"))
	p.command("taxi [to] "+to+" {via}", func(c captured) string { return "TW/RAMP//" + str(c, 0) })
	p.command("taxi via [taxiway|taxiways] {taxiways} to "+to, func(c captured) string { return "TW/RAMP//" + str(c, 0) })
	p.command("taxi [to] parking", cmd("RAMP//"))

	p.command("hotel|hole|whole|old short|shirt|sort [of] {rwy}", func(c captured) string { return "TW/HS/" + str(c, 0) })
	p.command("hotel|hole|whole|old short|shirt|sort [of] [taxiway] {taxiway}", func(c captured) string { return "TW/HST/" + str(c, 0) })
	p.command("hold short [of] {rwy}", func(c captured) string { return "TW/HS/" + str(c, 0) })
	p.command("hold short [of] {rwy} {at_twy}", func(c captured) string { return "TW/HS/" + str(c, 0) })
	p.command("hold short [of] [taxiway] {taxiway}", func(c captured) string { return "TW/HST/" + str(c, 0) })
	p.command("cross {rwy}", func(c captured) string { return "TW/X/" + str(c, 0) })
	p.command("cross {rwy} {at_twy}", func(c captured) string { return "TW/X/" + str(c, 0) + "/" + str(c, 1) })
	p.command("cleared|clear to cross {rwy}", func(c captured) string { return "TW/X/" + str(c, 0) })
	p.command("cross {the_rwy} and {the_rwy}", func(c captured) string { return "TW/X/" + str(c, 0) + " TW/X/" + str(c, 1) })
	p.command("hold position", cmd("HOLD"))
	p.command("hold your position", cmd("HOLD"))
	p.command("stop", cmd("HOLD"))
	p.command("continue [taxi|taxiing]", cmd("CONT"))
	p.command("continue [your] taxi", cmd("CONT"))
	p.command("proceed", cmd("CONT"))
	const tail = " [on] [your] [the] [the|a|an] [from|to|ahead|taxiway] [your|the] [left|right]"
	p.command("give way to [the|a] {tower_traffic}"+tail, func(c captured) string { return "TW/GIVE/" + str(c, 0) })
	p.command("give way to [the] traffic|aircraft|company"+tail, cmd("GIVE/"))
	p.command("give way [to]", cmd("GIVE/")).scaled(incompleteScale)
	p.command("behind [the|a] {tower_traffic}", func(c captured) string { return "TW/GIVE/" + str(c, 0) })

	///////////////////////////////////////////////////////////////////////
	// Frequencies
	for _, w := range [][2]string{{"tower", "T"}, {"ground", "G"}, {"departure", "D"}, {"approach", "D"}} {
		p.command("contact [memphis|nashville] "+w[0]+" [on|at] [{frequency}]", cmd("CTC/"+w[1]))
		p.command("contact [memphis|nashville] "+w[0]+" [on|at] point {digit}", cmd("CTC/"+w[1]))
		p.command("monitor [memphis|nashville] "+w[0]+" [on|at] [{frequency}]", cmd("MON/"+w[1]))
		p.command("monitor [memphis|nashville] "+w[0]+" [on|at] point {digit}", cmd("MON/"+w[1]))
	}
	// "Cross 36C at Papa, contact ground on the other side", "contact ground
	// when you hold short".
	p.define("later", "on|at [the] other|opposite side", func(captured) any { return "" })
	p.define("later", "[when|once|after] [you|you're] [are] across|clear|crossing|crossed|over [of] [the] [runway]", func(captured) any { return "" })
	p.define("later", "[when|once|after] [you|you're] [are] across|clear|crossing|crossed [of] {the_rwy}", func(captured) any { return "" })
	p.define("later", "when|once [you|you're] [are] hold|holding short [there]", func(captured) any { return "" })
	p.define("later", "when|once [you|you're] [are] hold|holding short of {taxiway}", func(captured) any { return "" })
	for _, f := range []string{"", " [on|at] {frequency}", " [on|at] point {digit}"} {
		p.command("contact [memphis|nashville] ground"+f+" {later}", cmd("CTC/G/AFTER"))
		p.command("{later} contact [memphis|nashville] ground"+f, cmd("CTC/G/AFTER"))
		p.command("contact [memphis|nashville] ground {later}"+f, cmd("CTC/G/AFTER"))
	}
	p.command("frequency change approved", cmd("FCA"))

	///////////////////////////////////////////////////////////////////////
	// Departures
	const go1 = "[immediate|the]"
	p.command("line up and wait", cmd("LUAW/"))
	p.command("{the_rwy} line up and wait", func(c captured) string { return "TW/LUAW/" + str(c, 0) })
	p.command("{the_rwy} {at_twy} line up and wait", func(c captured) string { return "TW/LUAW/" + str(c, 0) })
	p.command("{the_rwy} [full] length line up and wait", func(c captured) string { return "TW/LUAW/" + str(c, 0) })
	p.command("line up and wait {the_rwy}", func(c captured) string { return "TW/LUAW/" + str(c, 0) })
	p.command("cleared|clear for "+go1+" takeoff", cmd("TKO/"))
	p.command("cleared|clear for "+go1+" take off", cmd("TKO/"))
	for _, t := range []string{"takeoff", "take off"} {
		p.command("{the_rwy} cleared|clear for "+go1+" "+t, func(c captured) string { return "TW/TKO/" + str(c, 0) })
		p.command("{the_rwy} [full] length cleared|clear for "+go1+" "+t, func(c captured) string { return "TW/TKO/" + str(c, 0) })
		p.command("{the_rwy} {at_twy} cleared|clear for "+go1+" "+t, func(c captured) string { return "TW/TKO/" + str(c, 0) })
		p.command("cleared|clear for "+go1+" "+t+" {the_rwy}", func(c captured) string { return "TW/TKO/" + str(c, 0) })
		p.command("cancel "+t+" [clearance]", cmd("CXL"))
		p.command("hold in position cancel "+t+" [clearance]", cmd("CXL"))
	}
	p.command("[fly] runway heading", cmd("RH"))
	p.command("[proceed|resume] on course [approved]", cmd("ONC"))
	p.command("resume own navigation", cmd("ONC"))
	const dirs = "[north|south|east|west|northbound|southbound|eastbound|westbound|northeastbound|northwestbound|southeastbound|southwestbound]"
	p.command("left|right turn "+dirs+" [on] [course] [departure] approved", cmd("ONC"))
	p.command("[straight] [out] "+dirs+" departure approved", cmd("ONC"))
	p.command("[straight] out [departure] approved", cmd("ONC"))
	// RNAV off the ground (7110.65 5-8-2): "RNAV to FRNCS, runway two left,
	// cleared for takeoff". "To" is often heard as the number; that it is not
	// the RNAV approach to runway 2 shows from the fix after it.
	for _, r := range []string{"rnav", "r|are|our|air nav"} {
		p.command(r+" to|2 {fix}", func(c captured) string { return "TW/RNAV/" + str(c, 0) })
		p.command(r+" to {unknown_name}", cmd("RNAV/?")).scaled(0.9)
		p.command("{the_rwy} "+r+" to|2 {fix} cleared|clear for "+go1+" takeoff", func(c captured) string {
			return "TW/RNAV/" + str(c, 1) + " TW/TKO/" + str(c, 0)
		})
	}
	p.remark(kindInformational, "no|without delay")
	p.remark(kindInformational, "[on] [the] roll")

	///////////////////////////////////////////////////////////////////////
	// Arrivals
	for _, l := range [][2]string{{"to land", "LAND"}, {"touch and go", "TNG"}, {"for touch and go", "TNG"}, {"stop and go", "SNG"},
		{"low approach", "LOW"}, {"for [a] low approach", "LOW"}, {"for the option", "OPT"}, {"the option", "OPT"}} {
		code := "TW/" + l[1] + "/"
		p.command("cleared|clear "+l[0], cmd(l[1]+"/"))
		p.command("{the_rwy} cleared|clear "+l[0], func(c captured) string { return code + str(c, 0) })
		p.command("cleared|clear "+l[0]+" {the_rwy}", func(c captured) string { return code + str(c, 0) })
	}
	p.command("{the_rwy} number {digit} cleared|clear to land", func(c captured) string {
		return fmt.Sprintf("TW/SEQ/%d TW/LAND/%s", c.int(1), str(c, 0))
	})
	p.command("cleared|clear to land [at] [the] ramp|fbo|pad|helipad|spot", cmd("RHELI TW/LAND/"))
	// A ramp is not a movement area (7110.65 3-11-2, 3-11-6).
	const ramps = "[the] [signature|atlantic|east|west|general] [aviation|fbo] [ramp|apron|fbo|pad|helipad|spot]"
	ownRisk := func(way string) func(captured) string {
		return func(c captured) string {
			switch {
			case c.said("signature"):
				return "TW/OWNRISK/" + way + "/SIGNATURE"
			case c.said("atlantic"):
				return "TW/OWNRISK/" + way + "/ATLANTIC"
			}
			return "TW/OWNRISK/" + way
		}
	}
	for _, r := range [][2]string{{"departure|departing|takeoff from|off ", "T"}, {"landing at|on|to ", "L"}} {
		for _, be := range []string{" will|is|at", " will be at", " is at"} {
			p.command(r[0]+ramps+be+" [your] own risk [use] [caution]", ownRisk(r[1]))
		}
	}
	p.command("cleared|clear to land {rwy}", func(c captured) string { return "TW/LAND/" + str(c, 0) })
	p.command("cancel landing [clearance]", cmd("CXLLAND"))
	p.command("continue [approach|inbound|straight|final] [for] [{the_rwy}]", cmd("CONTAPP")).scaled(0.98)
	p.command("continue approach [{the_rwy}]", cmd("CONTAPP"))
	p.command("go around|round", cmd("GA"))
	p.command("[change] [to] sidestep|side [step] [to] {the_rwy}", func(c captured) string { return "TW/CHG/" + str(c, 0) })
	p.command("change to {the_rwy}", func(c captured) string { return "TW/CHG/" + str(c, 0) })
	p.command("change runway to {the_rwy}", func(c captured) string { return "TW/CHG/" + str(c, 0) })
	p.command("turn {side} [at|on|onto] [the] [taxiway] {taxiway}", func(c captured) string { return "TW/EXIT/" + str(c, 0) + "/" + str(c, 1) })
	p.command("exit [{side}] [at|on|onto] [taxiway] {taxiway}", func(c captured) string { return "TW/EXIT/" + str(c, 0) + "/" + str(c, 1) })
	// "Welcome to Memphis, left when able": without a verb, and as it is heard.
	for _, able := range []string{"when|one|than|went able", "unable", "enable", "less when|than able", "when available"} {
		p.command("{side} "+able, func(c captured) string { return "TW/EXIT/" + str(c, 0) })
		p.command("welcome|walk|welcomed [to] memphis|nashville {side} "+able, func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	}
	p.command("turn {side} when able", func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	p.command("turn {side} [at] [the] next available [taxiway|intersection]", func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	p.command("turn {side} [at] [the] next taxiway|intersection", func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	p.command("vacate [to] [the] {side} [when] [able]", func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	p.command("vacate [{side}] [at|on|onto|via] [taxiway] {taxiway}", func(c captured) string { return "TW/EXIT/" + str(c, 0) + "/" + str(c, 1) })
	p.command("vacate [the] runway [when] [able]", cmd("EXIT/"))
	p.command("exit [to] [the] {side} [when] [able]", func(c captured) string { return "TW/EXIT/" + str(c, 0) })
	p.command("exit [the] runway [when] [able]", cmd("EXIT/"))
	p.command("number {digit}", func(c captured) string { return fmt.Sprintf("TW/SEQ/%d", c.int(0)) })
	p.command("you're|you|your [are] number {digit}", func(c captured) string { return fmt.Sprintf("TW/SEQ/%d", c.int(0)) })

	///////////////////////////////////////////////////////////////////////
	// The traffic pattern
	p.define("leg", "downwind|downwinds", func(captured) any { return "DW" })
	p.define("leg", "down wind", func(captured) any { return "DW" })
	p.define("leg", "base", func(captured) any { return "BASE" })
	p.define("leg", "crosswind", func(captured) any { return "XW" })
	const enter = "enter|join|make|expect"
	p.command(enter+" [a|the] [midfield] {side} {leg} [for|to|leg] [{the_rwy}]", func(c captured) string {
		return "TW/PAT/" + str(c, 1) + "/" + str(c, 0) + "/" + str(c, 2)
	})
	p.command("{side} {leg} [for|to] {the_rwy}", func(c captured) string {
		return "TW/PAT/" + str(c, 1) + "/" + str(c, 0) + "/" + str(c, 2)
	})
	p.command("{side} {leg} [entry] approved [for|to] [{the_rwy}]", func(c captured) string {
		return "TW/PAT/" + str(c, 1) + "/" + str(c, 0) + "/" + str(c, 2)
	})
	p.command("[make|enter] [a] straight in [approach|for|to] [approved] [{the_rwy}]", func(c captured) string { return "TW/PAT/STR//" + str(c, 0) })
	p.command("[make|enter] [a] straight in {the_rwy} approved", func(c captured) string { return "TW/PAT/STR//" + str(c, 0) })
	p.command("make {side} [closed] traffic [approved] [{the_rwy}]", func(c captured) string { return "TW/TFC/" + str(c, 0) + "/" + str(c, 1) })
	p.command("{side} [closed] traffic approved [{the_rwy}]", func(c captured) string { return "TW/TFC/" + str(c, 0) + "/" + str(c, 1) })
	p.command("{side} closed traffic [approved] [{the_rwy}]", func(c captured) string { return "TW/TFC/" + str(c, 0) + "/" + str(c, 1) })
	p.define("ext", "downwind", func(captured) any { return "DW" })
	p.define("ext", "down wind", func(captured) any { return "DW" })
	p.define("ext", "upwind", func(captured) any { return "UP" })
	p.define("ext", "crosswind", func(captured) any { return "XW" })
	p.command("extend|continue [your|the] [{side}] {ext}", func(c captured) string { return "TW/EXT/" + str(c, 1) })
	p.command("i'll|i|will call [your] base", cmd("EXT/DW"))
	p.command("tower will call [your] base", cmd("EXT/DW"))
	p.command("turn [your] [{side}] base [now]", cmd("TB"))
	p.command("[you] [are] [cleared] [to] turn base", cmd("TB"))
	p.command("turn [your] [{side}] crosswind [now]", cmd("TX"))
	p.command("[turn] crosswind approved", cmd("TX"))
	p.command("[make] [a] short approach [approved]", cmd("SHORT"))
	for _, w := range []string{"360", "three sixty", "three six zero", "three hundred sixty", "300 60", "3 60"} {
		p.command("[make] [a] {side} "+w+" [degree|degrees] [turn] [for] [spacing]", func(c captured) string { return "TW/CIRC/" + str(c, 0) + "/360" })
	}
	for _, w := range []string{"270", "two seventy", "two seven zero"} {
		p.command("make [a] {side} "+w+" [degree|degrees] [turn] [to] [base|final]", func(c captured) string { return "TW/CIRC/" + str(c, 0) + "/270" })
	}
	p.command("[make] s turns [approved] [for] [spacing]", cmd("STURN"))
	p.command("[make] s turn [approved]", cmd("STURN"))
	p.command("reduce|slow to [your] final approach speed", cmd("SLOW"))
	p.command("reduce|slow [to] slowest|minimum practical|safe speed", cmd("SLOW"))
	p.command("maintain maximum|best forward speed", cmd("FAST"))
	p.command("keep your speed up", cmd("FAST"))

	// "Follow the Cessna on two mile final".
	p.define("where", "[on|at] [a] {miles} mile|miles [final]", func(captured) any { return "" })
	p.define("where", "[on] [a] [the] [left|right] [short] final|downwind|base", func(captured) any { return "" })
	p.define("where", "ahead [of] [you]", func(captured) any { return "" })
	p.define("where", "[on|to|off] your left|right", func(captured) any { return "" })
	p.command("follow [the|a] {tower_traffic} [traffic] [{where}]", func(c captured) string { return "TW/FOL/" + str(c, 0) })
	p.command("follow [the|that|company] [traffic|aircraft] [{where}]", cmd("FOL/"))
	p.command("following [the|a] {tower_traffic} [traffic] [{where}]", func(c captured) string { return "TW/FOL/" + str(c, 0) })
	p.command("traffic [is|to] [follow] [the|a] {tower_traffic} [{where}] [report] [it|traffic|them] [in] [sight]", func(c captured) string {
		if c.said("follow") {
			return "TW/FOL/" + str(c, 0)
		}
		return "TW/TRF/" + str(c, 0)
	})
	p.command("traffic [is] [{where}] report [it|traffic|them] in sight", cmd("TRF/"))
	p.command("report [the] traffic in sight", cmd("TRF/"))
	// "Traffic, ten o'clock, one zero miles, an Embraer on final for three
	// six right, report in sight": by the clock, as the TRACON does it.
	p.command("traffic [is] [at|to] [your] {traffic}", func(c captured) string { return c.str(0) }).in(categoryTraffic)
	p.command("traffic [is] {traffic_in_sight}", func(captured) string { return "TRAFFIC/INSIGHT" }).in(categoryTraffic)

	p.command("report [{side}] [midfield] [{side}] downwind", cmd("RPT/DOWNWIND"))
	p.command("report midfield [{side}] [downwind]", cmd("RPT/DOWNWIND"))
	p.command("report [{side}] [turning] base", cmd("RPT/BASE"))
	p.command("report [a] [{miles}] [mile|miles] final", cmd("RPT/FINAL"))
	p.command("say intentions|request", cmd("INTENT"))
	p.command("say your intentions|request", cmd("INTENT"))

	///////////////////////////////////////////////////////////////////////
	// Information
	p.remark(kindInformational, "[the] wind [is] {full_heading} at {miles} [knots]")
	p.remark(kindInformational, "[the] wind [is] {full_heading} at {miles} gust|gusts|gusting [to] {miles} [knots]")
	p.remark(kindInformational, "[the] wind [is] calm")
	p.remark(kindInformational, "wind variable at {miles}")
	p.remark(kindInformational, "caution wake turbulence [from] [the] [departing|arriving|landing] [{tower_traffic}] [{where}]")
	p.remark(kindInformational, "traffic [is] [a|an|the] [{tower_traffic}] holding|landing|departing|crossing [short|in] [position] [of] [the] [{rwy}]")
	p.remark(kindInformational, "traffic [is] [a|an|the] [{tower_traffic}] on [a] {miles} mile|miles final")
	p.remark(kindInformational, "[landing|departure] [will] [be] [is] at|on your own risk")
	p.remark(kindInformational, "traffic [a|an|the] {tower_traffic} [on] [a] {miles} mile|miles final [{rwy}]")
	p.remark(kindInformational, "welcome [to|back] [to] memphis|nashville")
	p.remark(kindInformational, "information {letter} [is] [now] current")
	p.remark(kindInformational, "advise [you] [have] [information] {letter}")
	p.remark(kindAcknowledgment, "good day|night|evening|morning")
}
