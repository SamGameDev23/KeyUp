// speech/stt/phraseology_keyup.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

import (
	"fmt"
	"strconv"
	"strings"
)

// defineKeyUpRules adds KeyUp's phraseology for IFR arrivals to airports
// without a tower: the change to the advisory frequency (7110.65 4-8-8),
// how to cancel IFR and its acknowledgment (4-2-10), and the traffic
// statement that goes with them.
func (p *phraseology) defineKeyUpRules() {
	// The expect further clearance time with a hold (7110.65 4-6-4): the
	// pilot reads it back (Sam, 10-12, build C).
	p.slot("efc_time", (*decoding).readEFCTime)
	efc := func(c captured) string { return "EFC" + c.str(0) }
	p.command("expect further clearance [at] [time] {efc_time} [zulu]", efc)
	p.command("expect further [clearance] [at] [time] {efc_time} [zulu]", efc)
	p.command("further clearance [at] [time] {efc_time} [zulu]", efc)
	p.command("efc [at] {efc_time} [zulu]", efc)
	// Low altitude alert (7110.65 2-1-6), noted by the coach; "traffic
	// alert" vice knows already (IMMEDIATE), and the coach reads it.
	p.command("low altitude alert [check] [your] [altitude] [immediately]", func(captured) string { return "LAA" })
	p.command("low altitude [check] [your] altitude [immediately]", func(captured) string { return "LAA" })
	// "The MVA in your area is 3,000": information, not an altitude to fly.
	p.remark(kindInformational, "[the] mva|m v a [in] [your] [the] area is {altitude}")
	p.remark(kindInformational, "[the] minimum vectoring altitude [in] [your] [the] area is {altitude}")
	p.remark(kindInformational, "[the] mva|m v a is {altitude}")
	// In minutes from now (Sam, 12-12: "expect further clearance in 10
	// minutes").
	efcIn := func(c captured) string { return fmt.Sprintf("EFC+%d", c.int(0)) }
	p.command("expect further clearance [time] in {minutes} minute|minutes", efcIn)
	p.command("expect further [clearance] [time] in {minutes} minute|minutes", efcIn)
	p.command("further clearance [time] in {minutes} minute|minutes", efcIn)
	p.command("efc in {minutes} minute|minutes", efcIn)

	// A visual approach to an airport without a tower, as ZME trains it
	// (Sam, 15-12): "cleared visual approach at the Lebanon airport", no
	// runway. A bare CVA is the runway of the approach it expects.
	cva := func(captured) string { return "CVA" }
	p.command("cleared|clear [for] [the] visual approach at|to|into [the] {airport} [airport]", cva).in(categoryApproachClearance)
	p.command("cleared|clear [for] [the] visual approach at|to|into [the] {misheard_words} airport", cva).in(categoryApproachClearance)

	advisory := func(captured) string { return "ADV" }
	p.command("change to advisory [frequency] [approved]", advisory).in(categoryContact)
	p.command("advisory frequency [change] approved", advisory).in(categoryContact)
	p.command("frequency change approved", advisory).in(categoryContact)
	// "Change" lost ("... departure frequency approved").
	p.command("frequency approved", advisory).in(categoryContact)
	// Radar service terminated, as it is often heard (vice knows "radar
	// services terminated").
	rst := func(captured) string { return "RST" }
	p.command("radar service|services [are] terminated|terminate|terminal|terminating", rst)
	p.command("radar [service|services] terminated", rst)
	// How speech recognition hears it (Sam, 12-12: "radio stern", "res
	// your terminal", "rate zero stream", "radar service two minutes").
	p.command("radar service|services", rst)
	p.command("radio|radar|rate|raider|rater|ray|rest stern|stream|terminal|terminated", rst)
	p.command("rate zero stream|stern", rst)
	p.command("res|rest|race your|yer terminal|terminated", rst)
	p.command("radio service|services [terminated|terminal]", rst)
	// "Frequency change approved" misheard.
	p.command("for|four|free|fresh exchange approved", advisory).in(categoryContact)
	p.command("frequency exchange approved", advisory).in(categoryContact)
	p.command("for|fresh change approved", advisory).in(categoryContact)

	atFix := func(c captured) string { return "A" + c.str(0) + "/ADV" }
	p.command("change to advisory [frequency] [approved] at {contact_fix}", atFix).in(categoryContact)
	p.command("at {contact_fix} change to advisory [frequency] [approved]", atFix).in(categoryContact)
	p.command("frequency change approved at {contact_fix}", atFix).in(categoryContact)
	p.command("at {contact_fix} frequency change approved", atFix).in(categoryContact)

	// "No traffic observed between you and the Lebanon airport."
	p.remark(kindInformational, "no [known] traffic observed")
	p.remark(kindInformational, "no [known] traffic observed between you and [the] {airport} [airport]")
	p.remark(kindInformational, "no [known] traffic observed between you and [the] {misheard_words} [airport]")

	// Or, when there is traffic, a traffic advisory about the airport
	// instead (7110.65 2-1-21): "traffic in the left pattern runway one
	// niner", "traffic is a Cessna on left downwind runway three two",
	// "departure holding short runway two".
	where := "[in|on] [the] left|right [hand] [traffic] pattern|downwind|base|crosswind|upwind [for] [runway {runway_number}]"
	p.remark(kindInformational, "traffic [is] "+where)
	p.remark(kindInformational, "traffic [is] [a|an] {aircraft_type} "+where)
	p.remark(kindInformational, "traffic [is] [in|on] [the] pattern [for] [runway {runway_number}]")
	p.remark(kindInformational, "[traffic] [is] [a|an] [{aircraft_type}] [ifr|vfr] departure holding short [of] [runway {runway_number}]")
	p.remark(kindInformational, "[traffic] [is] [a|an] [{aircraft_type}] [ifr|vfr] departure [off|from] runway {runway_number}")

	// "Report cancellation of IFR in the air or on the ground on this
	// frequency."
	p.remark(kindInformational, "report cancellation [of] ifr [in the air or on the ground] [on] [this] [frequency]")
	p.remark(kindInformational, "report [your] ifr cancellation [in the air or on the ground] [on] [this] [frequency]")

	cancelReceived := func(captured) string { return "CXLR" }
	p.command("[ifr] cancellation received", cancelReceived)

	// "Advise when you have the weather and approach request (at the
	// Portland airport)": the pilot calls back with both.
	weather := func(captured) string { return "ADVWX" }
	request := "[and] [the] [notams] [and] [your] [approach] [request]"
	p.command("advise [when] [you] [have] [the] weather "+request, weather)
	p.command("advise [when] [you] [have] [the] weather "+request+" at|for [the] {airport} [airport]", weather)
	p.command("advise [when] [you] [have] [the] weather "+request+" at|for [the] {misheard_words} [airport]", weather)
	p.command("advise [when] [you] [have] [the] {airport} weather "+request, weather)
	// "Cancellation" not understood: "I fellation received".
	p.command("[ifr|i] {misheard_words} received", cancelReceived)
	p.command("radar service terminated", func(captured) string { return "RST" })

	// Class B (sim/keyup_classb.go): "cleared into the Memphis Class Bravo
	// airspace", "remain outside (of) the Class Bravo airspace".
	bravo := "[memphis|{facility_word}] [class] bravo [airspace]"
	p.command("cleared into|in [the] "+bravo, func(captured) string { return "CLB" })
	p.command("cleared to enter [the] "+bravo, func(captured) string { return "CLB" })
	p.command("remain outside|clear [of] [the] "+bravo, func(captured) string { return "ROB" })
	p.command("stay outside|clear [of] [the] "+bravo, func(captured) string { return "ROB" })

	// "Affirmative, you're talking to Nashville Approach", to a pilot who
	// asked whether this is the facility.
	affirm := func(captured) string { return "AFF" }
	p.command("[affirm|affirmative|yes] [you're|you are] talking|talk|speaking to [the] {any_word} approach|departure", affirm)
	p.command("affirm|affirmative [this is] [the] {any_word} approach|departure", affirm)
	// Just "affirm(ative)" answers the pilot's "confirm this is ... Approach?".
	// It does nothing if the pilot didn't ask.
	p.command("affirm|affirmative|affirmed", affirm)
	p.command("that's correct", affirm)

	// IFR departures from airports without a tower (sim/keyup_departure.go):
	// the clearance on the ground, and the release.
	cmd := func(code string) func(captured) string { return func(captured) string { return code } }
	p.command("[standby] clearance on request [standby] [number {digit}]", cmd("CORQ"))
	clrt := func(c captured) string { return "CLRT" + fmt.Sprint(c.values[0]) }
	p.command("cleared [to] [the] {airport} [airport|field]", clrt)
	// "Cleared to X via ..." is a clearance limit, never a direct to X,
	// even when X is also a VOR (Nashville); "cleared direct X" and
	// "direct X" stay directs (Sam, 10-12).
	p.command("cleared [to] [the] {airport} [airport|field] via", clrt)
	// The destination not understood: the flight plan's is meant.
	p.command("cleared [to] [the] {misheard_words} airport|field", cmd("CLRT"))
	p.command("cleared [to] [the] {misheard_words} [airport|field] via", cmd("CLRT"))
	// ...also when the name came out as a word the decoder knows
	// ("cleared to london airport via": Lebanon, Sam 10-12).
	p.command("cleared [to] [the] {any_word} airport|field [via]", cmd("CLRT"))
	expect := func(c captured) string { return "EXP" + strconv.Itoa(c.int(0)) }
	p.command("expect {altitude} [in] [{minutes}] [minutes] after departure", expect)
	p.command("expect {altitude} {misheard_words} after departure", expect)
	p.command("[then] as filed", cmd("ASF"))
	// Build B: pop-up IFR and flight following (sim/keyup_popup.go).
	ga := func(captured) string { return "GA" }
	p.command("go ahead [with] [a|the|your] [vfr|ifr|pop up|popup|pop-up] request", ga)
	p.command("go ahead with [a|the|your] {misheard_words} request", ga)
	p.command("say [your] request", ga)
	p.command("say [your] intentions", ga)
	p.command("[are] [you] able to maintain [your] own terrain [and] [obstruction] [clearance] [until] [reaching] {altitude}",
		func(c captured) string { return "TOC" + strconv.Itoa(c.int(0)) })
	p.command("[maintain] vfr at or above {altitude}", func(c captured) string { return "VFR/A" + strconv.Itoa(c.int(0)) + "+" }).in(categoryAltitude)
	p.command("advise [upon|when] reaching {altitude}", func(c captured) string { return "ADVR" + strconv.Itoa(c.int(0)) })
	p.command("via [fly] heading {heading}", func(c captured) string { return "H" + strconv.Itoa(c.int(0)) })

	// "Say altitude passing" as it is often heard ("say out your passing",
	// "out of passing").
	p.command("say out [of|your] [altitude] passing", cmd("SA"))
	p.command("[say] out of passing", cmd("SA"))
	p.command("say altitude passing", cmd("SA"))

	// "/ASF": "then as filed" was said too, and is read back.
	rvf := func(c captured) string { return "RVF" + c.str(0) }
	rvfASF := func(c captured) string { return "RVF" + c.str(0) + "/ASF" }
	p.command("[via] radar vectors [to] {fix} [vor] [via] [vor]", rvf)
	p.command("[via] radar vectors [to] {fix} [vor] [via] [vor] [then|than] as filed", rvfASF)
	p.command("[via] radar vectors [to] {fix} v o r", rvf)
	p.command("[via] radar vectors [to] {fix} v o r [then|than] as filed", rvfASF)
	// "Stand by": the pilot waits and says nothing (Sam, 10-12).
	p.remark(kindInformational, "[please] stand by|standby [one|for now]")

	// Where the field is, as controllers say it to a VFR aircraft: "the
	// field is now at your nine o'clock, about a mile, report it in sight"
	// (vice's rules in phraseology_radio.go miss "now", "about" and "a
	// mile").
	fieldAt := func(c captured) string { return fmt.Sprintf("AP/%d/%d", c.int(0), c.int(1)) }
	fieldAtMile := func(c captured) string { return fmt.Sprintf("AP/%d/1", c.int(0)) }
	// (Only with "about": the rest is vice's rule, which keeps a landmark
	// from being taken for the field; "now" or "a mile" alone matched one.)
	fieldReport := " [report] [it|the] [field|airport] [in sight]"
	p.command("[the] field|airport [is] [now] [at] [your] {clock} o'clock [and] about|approximately|around {miles} [miles|mile]"+fieldReport,
		fieldAt).in(categoryLandmark)
	p.command("[the] field|airport [is] [now] [at] [your] {clock} o'clock [and] about|approximately|around a|one mile"+fieldReport,
		fieldAtMile).in(categoryLandmark)

	// Pattern entries for a VFR aircraft to an airport with a tower (Sam,
	// 10-12): "enter left downwind runway three two", "make straight in
	// runway two" → PE/<side><leg>/<runway>, side L, R or none, leg D
	// (downwind), B (base), T (traffic) or S (straight in).
	pe := func(leg string) func(captured) string {
		return func(c captured) string {
			side := ""
			if c.said("left") {
				side = "L"
			} else if c.said("right") {
				side = "R"
			}
			rwy := ""
			if c.has(0) {
				rwy = fmt.Sprint(c.int(0))
			}
			return "PE/" + side + leg + "/" + rwy
		}
	}
	p.command("enter [the] [left|right] downwind [for|to] [runway {runway_number}]", pe("D"))
	p.command("enter [the] [left|right] base [for|to] [runway {runway_number}]", pe("B"))
	p.command("make [a] left|right traffic [for|to] [runway {runway_number}]", pe("T"))
	p.command("make [a] straight in [for|to] [runway {runway_number}]", pe("S"))

	// The fix after "radar vectors" not understood: the pilot asks for the
	// routing again instead of leaving it out of the readback.
	p.command("[via] radar vectors [to] {misheard_words}", cmd("RVF?"))
	p.command("[via] radar vectors [to] {misheard_words} [then|than] as filed", cmd("RVF?/ASF"))
	p.command("[via] radar vectors [then|than] as filed", cmd("RVF?/ASF"))
	p.command("departure [is] [on] this frequency", cmd("DTF"))
	p.command("departure frequency [is] [on] this frequency", cmd("DTF"))
	p.command("departure frequency [is] {frequency}", cmd("DTF"))
	p.command("hold for release", cmd("HFR"))
	p.command("advise ready [to go] [and] [number one] [for departure]", cmd("ADVRDY"))
	p.command("advise [when] ready for departure [and] [number one]", cmd("ADVRDY"))
	// "Advise when" lost ("... flight number one and ready for departure").
	p.command("[advise] [when] number one and ready [for departure]", cmd("ADVRDY"))
	p.command("[advise] [when] [you're|you are] number one [and] ready [for departure]", cmd("ADVRDY"))
	p.command("released [for] [departure]", cmd("REL"))
	p.command("release|releases for departure", cmd("REL"))
	// A release time, the earliest the aircraft may go (7110.65 4-3-4c), in
	// minutes or as a UTC time (Sam, 15-12, as in Matt Pharr's vice).
	relIn := func(c captured) string { return "RELIN" + strconv.Itoa(c.int(0)) }
	relAt := func(c captured) string { return "RELAT" + c.str(0) }
	p.command("[you're|you are] released [for] [departure] in {minutes} minute|minutes", relIn)
	p.command("[you're|you are] released [for] [departure] at {efc_time} [zulu]", relAt)
	p.command("release|releases for departure in {minutes} minute|minutes", relIn)
	p.command("release|releases for departure at {efc_time} [zulu]", relAt)
	// A void time as a UTC time: "void if not off by 1550".
	voidAt := func(c captured) string { return "VOIDZ" + c.str(0) }
	p.command("[clearance] void [if] [it] [is] not off|up|of|all by|at {efc_time} [zulu]", voidAt)
	p.command("[clearance] void time {efc_time} [zulu]", voidAt)
	p.command("[clearance] for|four [if] [it] [is] not off|up|of|all by|at {efc_time} [zulu]", voidAt)
	// Standby or hold for release with the delay: the pilot calls again
	// after it.
	stby := func(prefix string) func(c captured) string {
		return func(c captured) string { return prefix + strconv.Itoa(c.int(0)) }
	}
	p.command("standby|stand by [for] [your] [release] [expect] {minutes} minute|minutes [departure] [delay]", stby("STBY"))
	p.command("hold for release [expect] {minutes} minute|minutes [departure] [delay]", stby("HFR"))
	p.command("hold for release [expect] [departure] delay [of] {minutes} minute|minutes", stby("HFR"))
	void := func(c captured) string { return "VOID" + strconv.Itoa(c.int(0)) }
	// "Off" is often heard as "up", "of" or "all" (Sam, 18-12).
	notOff := "not off|up|of|all [by|in|within]"
	p.command("[clearance] void [if] [it] [is] "+notOff+" {minutes} minutes", void)
	// "Void" misheard ("clearance for it is not off by five minutes").
	p.command("[clearance] {misheard_words} [if] [it] [is] "+notOff+" {minutes} minutes", void)
	p.command("[clearance] void if not off|up|of|all by {misheard_words}", cmd("VOID0"))
	// "Void" heard as "for" or "four", which are no misheard words.
	p.command("[clearance] for|four [if] [it] [is] not off|up|of|all|above [by|in|within] {minutes} minutes", void)
	p.command("[clearance] [void] [if] [it] [is] not above [by|in|within] {minutes} minutes", void)
	// What to do if not off, after the void time: nothing for the pilot to
	// do but read it back.
	advise := "advise|advice|advised|advising"
	p.remark(kindInformational, advise+" {misheard_words} intentions")
	p.remark(kindInformational, "within {misheard_words} minutes [of intentions]")
	p.remark(kindInformational, "[if] [it] [is] "+notOff+" [{minutes}] [minutes] "+advise+" {misheard_words} intentions [within|in {minutes} minutes]")
	p.remark(kindInformational, "[if] [it] [is] "+notOff+" [{minutes}] [minutes] "+advise+" {misheard_words} within|in {minutes} minutes [of] [intentions]")
	p.remark(kindInformational, "[if] [it] [is] "+notOff+" [{minutes}] [minutes] "+advise+" {misheard_words} [no] later than|then {minutes} minutes [of] [intentions]")
	p.remark(kindInformational, advise+" {misheard_words} [no] later than|then {minutes} minutes [of] [intentions]")
	p.remark(kindInformational, "[no] later than|then {minutes} minutes [of] [intentions]")
	p.remark(kindInformational, "time [now] {misheard_words}")
	// The time check that goes with a UTC void or release time.
	p.remark(kindInformational, "[time check] time [now] {efc_time} [zulu]")
	p.remark(kindInformational, "time check {efc_time} [zulu]")
	// The heading upon entering controlled airspace ("control airspace"
	// as often as not), with or without "heading".
	ueca := "upon|on entering control|controlled airspace"
	heading := func(suffix string) func(captured) string {
		return func(c captured) string { return "UECA" + strconv.Itoa(c.int(0)) + suffix }
	}
	p.command(ueca+" [fly] [heading] {heading}", heading(""))
	// Said at once, "... airspace two seven zero frequency change approved"
	// was heard as the heading alone.
	p.command(ueca+" [fly] [heading] {heading} [change to advisory] frequency [change] approved",
		func(c captured) string { return "UECA" + strconv.Itoa(c.int(0)) + " ADV" })
	p.command(ueca+" turn left [heading] {heading}", heading("L"))
	p.command(ueca+" turn right [heading] {heading}", heading("R"))
	p.command(ueca+" [fly] [maintain] runway heading", cmd("UECAR"))
	p.command("on|after departure [fly] heading {heading}", heading(""))
	p.command("on|after departure turn left [heading] {heading}", heading("L"))
	p.command("on|after departure turn right [heading] {heading}", heading("R"))
	p.command("on|after departure [fly] [maintain] runway heading", cmd("UECAR"))
	p.remark(kindInformational, "call me when airborne")
	p.remark(kindInformational, "[call|report] [me] airborne")
	p.remark(kindInformational, "readback correct")
	p.remark(kindInformational, "read back|readback correct")

	// "Direct Shelbyville VOR": the name with "VOR" after it (heard as
	// "vfr" too).
	// Also after "cleared direct", "VOR" written as its letters, and heard
	// as "for" ("direct Shelby for VOR").
	direct := func(c captured) string { return "D" + c.str(0) }
	p.command("direct|proceed [direct] [to] {fix_direct} vor|vfr", direct).in(categoryRoute)
	p.command("cleared direct [to] {fix_direct} vor|vfr", direct).in(categoryRoute)
	p.command("direct|proceed [direct] [to] {fix_direct} v o r", direct).in(categoryRoute)
	p.command("cleared direct [to] {fix_direct} v o r", direct).in(categoryRoute)
	p.command("direct|proceed [direct] [to] {fix_direct} for [vor]", direct).in(categoryRoute)

	// "Radar contact" is a command (RCT) rather than a remark: a departure
	// from an airport without a tower frees its airport with it.
	p.command("radar contact", cmd("RCT"))

	// An altimeter setting: "Kennedy altimeter three zero one two", "the
	// altimeter is three zero one two", "altimeter for Music City three
	// zero one two". ALTM does nothing for the pilot but answer a question
	// for it; the coach reads the setting from the transcript. A command
	// rather than a remark, so that it is heard when said alone.
	altimeter := func(captured) string { return "ALTM" }
	p.command("[the] [{facility_word}] altimeter [for] [{airport}] [is] {altimeter}", altimeter)
	p.command("[the] altimeter [setting] [is] {altimeter_setting}", altimeter)
	// "Nashville two niner niner seven" with "altimeter" lost, the name
	// misheard too ("national"; Sam, 12-12): not a direct to Nashville.
	// A rule needs a word to anchor on; slots alone are never read (Sam,
	// 14-12: "nashville ah three zero one four" gave nothing).
	p.command("nashville|national|nash|nashfield|natal|nato [ah|uh|um] [altimeter] {altimeter_setting}", altimeter)
	// The same for Memphis ("memphis three zero one two").
	p.command("memphis|members|member|memphys [ah|uh|um] [altimeter] {altimeter_setting}", altimeter)
	p.command("altimeters|altimeter's|meter|setting [ah|uh|um] {altimeter_setting}", altimeter)

	// "Nashville Approach" heard as another word: "departing approach",
	// "national approach".
	p.remark(kindPositionID, "departing|national|natural|nationals approach|departure")
	p.remark(kindPositionID, "members|member|memphys approach|departure")
	p.command("that is correct", affirm)

	// The purpose of a vector, given when the pilot asks for it.
	reason := func(captured) string { return "VR" }
	p.command("[it's|that's|it|that] [is] [a] vector|vectors for spacing|sequencing|sequence|traffic|weather|delay", reason)
	p.command("[it's|that's] for spacing|sequencing|sequence|weather|delay", reason)
}

// readEFCTime reads an expect further clearance time: four digits that
// make a time of day, "one five three zero".
func (d *decoding) readEFCTime(pos int) []match {
	var ms []match
	for _, r := range d.readNumbers(pos) {
		if len(r.digits) != 4 {
			continue
		}
		if v := r.value(); v/100 < 24 && v%100 < 60 {
			ms = append(ms, match{end: r.end, evidence: r.evidence, values: []any{r.digits}})
		}
	}
	return ms
}

// keyUpHoldSpec makes vice's hold options of a hold_spec: "F270/1M/L" (the
// 270 radial, from the fix) or "I090/1M/L" (inbound course 090) become
// "/R090/1M/L", R being the inbound course. When the direction from the fix
// was said and the number does not fit it, the number was said as the
// other kind: "hold west on the 090 radial" means the course inbound.
func keyUpHoldSpec(side, spec string) string {
	kind, rest := spec[:1], spec[1:]
	i := strings.IndexByte(rest, '/')
	if i == -1 {
		i = len(rest)
	}
	n, err := strconv.Atoi(rest[:i])
	if err != nil {
		return "/R" + rest
	}
	inbound := n
	if kind == "F" {
		inbound = n + 180
	}
	if deg, ok := map[string]int{"north": 360, "northeast": 45, "east": 90, "southeast": 135, "south": 180,
		"southwest": 225, "west": 270, "northwest": 315}[side]; ok {
		// The holding side is opposite the inbound course.
		diff := (inbound+180-deg)%360 + 360
		if diff%360 > 90 && diff%360 < 270 {
			inbound += 180
		}
	}
	inbound = (inbound+359)%360 + 1
	return fmt.Sprintf("/R%d", inbound) + rest[i:]
}
