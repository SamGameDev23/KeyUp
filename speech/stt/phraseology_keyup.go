// speech/stt/phraseology_keyup.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stt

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

	// The altimeter setting the pilot asked for: "the altimeter is three
	// zero one two", "altimeter for Music City three zero one two". The
	// coach reads it from the transcript.
	p.remark(kindInformational, "[the] [{facility_word}] altimeter [for] [{airport}] [is] {altimeter}")
	p.remark(kindInformational, "[the] altimeter [setting] [is] {altimeter_setting}")

	// "Nashville Approach" heard as another word: "departing approach",
	// "national approach".
	p.remark(kindPositionID, "departing|national|natural|nationals approach|departure")
	p.command("that is correct", affirm)

	// The purpose of a vector, given when the pilot asks for it.
	reason := func(captured) string { return "VR" }
	p.command("[it's|that's|it|that] [is] [a] vector|vectors for spacing|sequencing|sequence|traffic|weather|delay", reason)
	p.command("[it's|that's] for spacing|sequencing|sequence|weather|delay", reason)
}
