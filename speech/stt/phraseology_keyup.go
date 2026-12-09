// speech/stt/phraseology_keyup.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

import (
	"fmt"
	"strconv"
)

// defineKeyUpRules adds KeyUp's phraseology for IFR arrivals to airports
// without a tower: the change to the advisory frequency (7110.65 4-8-8),
// how to cancel IFR and its acknowledgment (4-2-10), and the traffic
// statement that goes with them.
func (p *phraseology) defineKeyUpRules() {
	advisory := func(captured) string { return "ADV" }
	p.command("change to advisory [frequency] [approved]", advisory).in(categoryContact)
	p.command("advisory frequency [change] approved", advisory).in(categoryContact)
	p.command("frequency change approved", advisory).in(categoryContact)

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
	p.command("cleared [to] [the] {airport} [airport]", func(c captured) string { return "CLRT" + fmt.Sprint(c.values[0]) })
	// The destination not understood: the flight plan's is meant.
	p.command("cleared [to] [the] {misheard_words} airport", cmd("CLRT"))
	expect := func(c captured) string { return "EXP" + strconv.Itoa(c.int(0)) }
	p.command("expect {altitude} [in] [{minutes}] [minutes] after departure", expect)
	p.command("expect {altitude} {misheard_words} after departure", expect)
	p.command("[then] as filed", cmd("ASF"))
	p.command("[via] radar vectors [to] {fix} [vor] [via] [vor] [then] [as filed]", func(c captured) string { return "RVF" + c.str(0) })
	p.command("departure [is] [on] this frequency", cmd("DTF"))
	p.command("departure frequency [is] [on] this frequency", cmd("DTF"))
	p.command("departure frequency [is] {frequency}", cmd("DTF"))
	p.command("hold for release", cmd("HFR"))
	p.command("advise ready [to go] [and] [number one] [for departure]", cmd("ADVRDY"))
	p.command("advise [when] ready for departure [and] [number one]", cmd("ADVRDY"))
	p.command("released [for] [departure]", cmd("REL"))
	void := func(c captured) string { return "VOID" + strconv.Itoa(c.int(0)) }
	p.command("[clearance] void [if] [it] [is] not off [by|in] {minutes} minutes", void)
	// "Void" misheard ("clearance for it is not off by five minutes").
	p.command("[clearance] {misheard_words} [if] [it] [is] not off [by|in] {minutes} minutes", void)
	p.command("[clearance] void if not off by {misheard_words}", cmd("VOID0"))
	p.remark(kindInformational, "advise {misheard_words} intentions")
	p.remark(kindInformational, "within {misheard_words} minutes [of intentions]")
	p.remark(kindInformational, "if not off [in] [{minutes}] [minutes] advise {misheard_words} intentions [within {minutes} minutes]")
	p.remark(kindInformational, "if not off [in] [{minutes}] [minutes] advise {misheard_words} within {minutes} minutes [of intentions]")
	p.remark(kindInformational, "time [now] {misheard_words}")
	p.command("upon entering controlled airspace [fly] heading {heading}", func(c captured) string { return "UECA" + strconv.Itoa(c.int(0)) })
	p.command("upon entering controlled airspace turn left [heading] {heading}", func(c captured) string { return "UECA" + strconv.Itoa(c.int(0)) + "L" })
	p.command("upon entering controlled airspace turn right [heading] {heading}", func(c captured) string { return "UECA" + strconv.Itoa(c.int(0)) + "R" })
	p.command("upon entering controlled airspace [fly] runway heading", cmd("UECAR"))
	p.remark(kindInformational, "call me when airborne")
	p.remark(kindInformational, "[call|report] [me] airborne")
	p.remark(kindInformational, "readback correct")

	// "Direct Shelbyville VOR": the name with "VOR" after it (heard as
	// "vfr" too).
	p.command("direct|proceed [direct] [to] {fix_direct} vor|vfr", func(c captured) string { return "D" + c.str(0) }).in(categoryRoute)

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

	// "Nashville Approach" heard as another word: "departing approach",
	// "national approach".
	p.remark(kindPositionID, "departing|national|natural|nationals approach|departure")
	p.command("that is correct", affirm)

	// The purpose of a vector, given when the pilot asks for it.
	reason := func(captured) string { return "VR" }
	p.command("[it's|that's|it|that] [is] [a] vector|vectors for spacing|sequencing|sequence|traffic|weather|delay", reason)
	p.command("[it's|that's] for spacing|sequencing|sequence|weather|delay", reason)
}
