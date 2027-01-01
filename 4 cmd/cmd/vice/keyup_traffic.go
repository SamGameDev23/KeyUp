// cmd/vice/keyup_traffic.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp's traffic panel, in the new-sim dialog and the launch control
// window: every kind of traffic Sam practices on a line of its own, in
// aircraft per hour, with a checkbox to switch it off and on (Sam, 10-12).
// Each line sets exactly one thing; vice's own tables, per airport, runway
// and flow, are below it under "Advanced".
//
//	BNA (MEM)    IFR departures, arrivals
//	Satellites   IFR departures, IFR arrivals, VFR departures
//	VFR services flight following, center VFR on flight following, pop-up IFR
//	(and center overflights, if the scenario has them)
//
// A line's total is spread over its airports, runways and flows the way
// the scenario spreads it (evenly if the scenario has none of it). The
// buttons: "Reset" puts back the rates the dialog or the sim started with;
// "Only BNA" (or MEM) leaves only the main airport's IFR traffic; "OTS" and
// "Satellite training" set the satellites and the VFR work to so many
// aircraft an hour (keyUpTrafficPanel).

import (
	"fmt"
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpCenterVFRFlow is the inbound flow of VFR aircraft on flight
// following that center hands off (sim/keyup_centervfr.go).
const keyUpCenterVFRFlow = "VFRFF"

// keyUpRate is one rate of a launch configuration.
type keyUpRate struct {
	get func() float32
	set func(float32)
}

// keyUpTrafficLine is a line of the panel: the rates it sets, and the
// scale vice multiplies them by.
type keyUpTrafficLine struct {
	id, label string
	max       float32
	rates     []keyUpRate
	base      []float32 // the rates when the panel first saw them
	scale     *float32
}

func (l *keyUpTrafficLine) scaleValue() float32 {
	if l.scale == nil {
		return 1
	}
	return *l.scale
}

func (l *keyUpTrafficLine) total() float32 {
	var sum float32
	for _, r := range l.rates {
		sum += r.get()
	}
	return sum * l.scaleValue()
}

func (l *keyUpTrafficLine) baseTotal() float32 {
	var sum float32
	for _, b := range l.base {
		sum += b
	}
	return sum * l.scaleValue()
}

// setTotal sets the line's rates so that they come to total an hour,
// spread the way they are now, else the way they started, else evenly.
func (l *keyUpTrafficLine) setTotal(total float32) {
	if len(l.rates) == 0 {
		return
	}
	total = max(total, 0)
	if l.scale != nil && *l.scale <= 0 {
		*l.scale = 1
	}
	raw := total / l.scaleValue()
	var cur, base float32
	for i, r := range l.rates {
		cur += r.get()
		base += l.base[i]
	}
	for i, r := range l.rates {
		switch {
		case cur > 0:
			r.set(r.get() * raw / cur)
		case base > 0:
			r.set(l.base[i] * raw / base)
		default:
			r.set(raw / float32(len(l.rates)))
		}
	}
	// No satellite VFR departures: no pattern traffic at the satellites
	// either, which vice runs by the VFR scale alone (Sam, 15-12).
	if l.id == "satvfr" && total == 0 && l.scale != nil {
		*l.scale = 0
	}
}

// keyUpTrafficState is what the panel keeps of a scenario (or a running
// sim), by key: the rates it started with, and what a line was at when its
// checkbox was cleared.
type keyUpTrafficState struct {
	preset    string // the preset last chosen (keyUpPreset*)
	level     int    // its difficulty (keyUpLevels)
	base      map[string][]float32
	ff, popup int32
	offAt     map[string]float32
	offInt    map[string]int32
}

var keyUpTrafficStates = map[string]*keyUpTrafficState{}

// keyUpTrafficLines makes the panel's lines for a launch configuration.
func keyUpTrafficLines(cfg *sim.LaunchConfig, facility string, st *keyUpTrafficState) []*keyUpTrafficLine {
	main := func(ap string) bool { return keyUpIsMain(av.ICAOAirportCode(ap), facility) }
	var bnaDep, satDep, satDepU, bnaArr, satArr, satArrU, satVFR, centerVFR, overflights []keyUpRate
	// The props apart (Sam, 17-12: too many props, to the facility's
	// airport and the uncontrolled fields; about one an hour on an OTS).
	var bnaProp, satArrUProp []keyUpRate
	unc := func(ap string) bool { return sim.KeyUpIsUncontrolledAirport(av.ICAOAirportCode(ap)) }

	for _, ap := range util.SortedMapKeys(cfg.DepartureRates) {
		for _, rwy := range util.SortedMapKeys(cfg.DepartureRates[ap]) {
			cats := cfg.DepartureRates[ap][rwy]
			for _, cat := range util.SortedMapKeys(cats) {
				r := keyUpRate{get: func() float32 { return cats[cat] }, set: func(v float32) { cats[cat] = v }}
				switch {
				case main(string(ap)):
					bnaDep = append(bnaDep, r)
				case unc(string(ap)):
					satDepU = append(satDepU, r)
				default:
					satDep = append(satDep, r)
				}
			}
		}
	}
	for _, flow := range util.SortedMapKeys(cfg.InboundFlowRates) {
		rates := cfg.InboundFlowRates[flow]
		for _, key := range util.SortedMapKeys(rates) {
			r := keyUpRate{get: func() float32 { return rates[key] }, set: func(v float32) { rates[key] = v }}
			switch {
			case key == "overflights" && flow == keyUpCenterVFRFlow:
				centerVFR = append(centerVFR, r)
			case key == "overflights":
				overflights = append(overflights, r)
			case main(key) && keyUpPropFlow(flow):
				bnaProp = append(bnaProp, r)
			case main(key):
				bnaArr = append(bnaArr, r)
			case unc(key) && keyUpPropFlow(flow):
				satArrUProp = append(satArrUProp, r)
			case unc(key):
				satArrU = append(satArrU, r)
			default:
				satArr = append(satArr, r)
			}
		}
	}
	for _, ap := range util.SortedMapKeys(cfg.VFRAirportRates) {
		if !main(string(ap)) {
			satVFR = append(satVFR, keyUpRate{get: func() float32 { return cfg.VFRAirportRates[ap] },
				set: func(v float32) { cfg.VFRAirportRates[ap] = v }})
		}
	}

	name := string(sim.KeyUpMainAirport(facility))
	lines := []*keyUpTrafficLine{
		{id: "bnadep", label: name + " IFR departures", max: 60, rates: bnaDep, scale: &cfg.DepartureRateScale},
		{id: "bnaarr", label: name + " arrivals", max: 80, rates: bnaArr, scale: &cfg.InboundFlowRateScale},
		{id: "bnaprop", label: name + " prop arrivals", max: 10, rates: bnaProp, scale: &cfg.InboundFlowRateScale},
		{id: "satdep", label: "Satellite IFR departures, towered fields", max: 40, rates: satDep, scale: &cfg.DepartureRateScale},
		{id: "satdepu", label: "Satellite IFR departures, uncontrolled fields", max: 40, rates: satDepU, scale: &cfg.DepartureRateScale},
		{id: "satarr", label: "Satellite IFR arrivals, towered fields", max: 40, rates: satArr, scale: &cfg.InboundFlowRateScale},
		{id: "satarru", label: "Satellite IFR arrivals, uncontrolled fields", max: 40, rates: satArrU, scale: &cfg.InboundFlowRateScale},
		{id: "satarrup", label: "Satellite prop arrivals, uncontrolled fields", max: 20, rates: satArrUProp, scale: &cfg.InboundFlowRateScale},
		{id: "satvfr", label: "Satellite VFR departures (all fields)", max: 40, rates: satVFR, scale: &cfg.VFRDepartureRateScale},
		{id: "centervfr", label: "Center VFR on flight following", max: 10, rates: centerVFR, scale: &cfg.InboundFlowRateScale},
		{id: "overflights", label: "Center overflights", max: 30, rates: overflights, scale: &cfg.InboundFlowRateScale},
	}
	lines = util.FilterSlice(lines, func(l *keyUpTrafficLine) bool { return len(l.rates) > 0 })

	// The rates the panel first saw are a line's base; a line whose number
	// of rates changed since starts over.
	for _, l := range lines {
		if b, ok := st.base[l.id]; ok && len(b) == len(l.rates) {
			l.base = b
		} else {
			l.base = util.MapSlice(l.rates, func(r keyUpRate) float32 { return r.get() })
			st.base[l.id] = l.base
		}
	}
	return lines
}

// keyUpPropFlow reports whether an inbound flow is one of props (the
// scenario names them so: "PROPS", "SATPROP.S").
func keyUpPropFlow(flow string) bool {
	return strings.Contains(strings.ToUpper(flow), "PROP")
}

// keyUpIsMain reports whether ap is the facility's main airport (KMEM for
// M03).
func keyUpIsMain(ap av.ICAOAirportCode, facility string) bool {
	return ap == sim.KeyUpMainAirport(facility)
}

// keyUpMainID is the main airport's ID without the K: "MEM" for M03.
func keyUpMainID(facility string) string {
	return strings.TrimPrefix(string(sim.KeyUpMainAirport(facility)), "K")
}

// keyUpPresetNumbers are a facility's preset numbers at Hard (the main
// airport's arrivals also at Medium, the OTS pace).
type keyUpPresetNumbers struct {
	arrMedium, arrHard, dep float32
	// The satellites on an OTS: towered and uncontrolled departures,
	// towered and uncontrolled arrivals, props to the uncontrolled fields.
	satDepT, satDepU, satArrT, satArrU, satArrUP float32
}

// keyUpPresetNums are the presets' numbers by facility (Sam, 17-12 for
// BNA; 18-12 for M03: the OTS file has some 30 MEM arrivals and 13
// satellite aircraft an hour on Medium, half of them departures, and MEM
// departures as at BNA).
var keyUpPresetNums = map[string]keyUpPresetNumbers{
	"BNA": {arrMedium: 52, arrHard: 65, dep: 33, satDepT: 5, satDepU: 4, satArrT: 10, satArrU: 0, satArrUP: 1},
	"M03": {arrMedium: 30, arrHard: 40, dep: 20, satDepT: 5, satDepU: 4, satArrT: 5, satArrU: 2, satArrUP: 2},
}

// keyUpPresetNumsFor is a facility's preset numbers (BNA's if it has none
// of its own).
func keyUpPresetNumsFor(facility string) keyUpPresetNumbers {
	if n, ok := keyUpPresetNums[facility]; ok {
		return n
	}
	return keyUpPresetNums["BNA"]
}

// The traffic presets (Sam, 14-12: in the new-sim dialog as cards, and
// "Custom" for rates of your own). keyUpPresetOnly is "Only " plus the
// facility; the others are named as they are shown.
const (
	keyUpPresetOnly     = "Only"
	keyUpPresetOTS      = "OTS"
	keyUpPresetSats     = "Satellite training"
	keyUpPresetVFR      = "Pop-up & VFR practice"
	keyUpPresetCustom   = "Custom"
	keyUpPresetScenario = "" // the rates the scenario (or sim) started with
)

// keyUpPresetLabel is how a preset is shown for a facility.
func keyUpPresetLabel(preset, facility string) string {
	switch preset {
	case keyUpPresetOnly:
		return "Only " + keyUpMainID(facility)
	case keyUpPresetScenario:
		return "As the scenario has it"
	}
	return preset
}

// The kinds of scenario, by name, as step 1 groups them
// (keyUpScenarioKind): the presets that make sense differ (Sam, 16-12). A
// finals scenario has only the facility's own arrivals; a SATS scenario
// only the satellites; the full TRACON ones everything, and only they have
// diversions.
const (
	keyUpKindConsolidated = 0
	keyUpKindSats         = 1
	keyUpKindFinals       = 2
	keyUpKindCab          = 3 // keyup_cabtraffic.go
	keyUpKindBoth         = 4 // the TRACON and the tower of its main airport
)

// keyUpKindOf is the kind of the scenario a traffic key is for: its name
// is what follows the last "/".
func keyUpKindOf(key string) int {
	k, _ := keyUpScenarioKind(key[strings.LastIndex(key, "/")+1:])
	return k
}

// keyUpPresetsFor is the presets offered for a scenario; every kind has
// Custom (Sam, 16-12), with only the rates the scenario uses
// (keyUpLineUsed).
func keyUpPresetsFor(key string) []string {
	switch keyUpKindOf(key) {
	case keyUpKindCab:
		return []string{keyUpPresetCab9, keyUpPresetCab8, keyUpPresetCab7, keyUpPresetCustom}
	case keyUpKindFinals:
		return []string{keyUpPresetOnly, keyUpPresetCustom}
	case keyUpKindSats:
		return []string{keyUpPresetSats, keyUpPresetVFR, keyUpPresetCustom}
	}
	return []string{keyUpPresetOnly, keyUpPresetOTS, keyUpPresetSats, keyUpPresetVFR, keyUpPresetCustom}
}

// keyUpLineUsed reports whether Custom shows a rate for a scenario: one
// the scenario has traffic for, and for its kind: a finals scenario only
// the facility's own IFR traffic, a SATS scenario none of it.
func keyUpLineUsed(key string, l *keyUpTrafficLine) bool {
	own := l.id == "bnaarr" || l.id == "bnadep" || l.id == "bnaprop"
	switch keyUpKindOf(key) {
	case keyUpKindFinals:
		if !own {
			return false
		}
	case keyUpKindSats:
		if own {
			return false
		}
	}
	return l.baseTotal() > 0 || l.total() > 0
}

// keyUpPresetInfo is the line under a preset's name. The numbers are
// those at Hard; the difficulty makes them lighter or heavier.
func keyUpPresetInfo(preset, facility string) string {
	n := keyUpPresetNumsFor(facility)
	main := string(sim.KeyUpMainAirport(facility))
	med := func(v float32) int { return int(v*keyUpLevelFactor[1] + 0.5) }
	switch preset {
	case keyUpPresetOnly:
		return fmt.Sprintf("IFR to and from %s: %.0f arrivals and %d departures an hour on Medium (%.0f and %.0f on Hard), "+
			"1 prop arrival. No satellites, VFR or pop-ups.", main, n.arrMedium, med(n.dep), n.arrHard, n.dep)
	case keyUpPresetOTS:
		return fmt.Sprintf("Medium is the pace of a ZME consolidated OTS: %s %.0f arrivals and %d departures, 1 prop arrival, "+
			"satellites %d IFR in and %d out (towered and uncontrolled), %d prop to the uncontrolled fields, 4 VFR departures, "+
			"1 pop-up and 1 flight following request an hour. Hard: %.0f arrivals, the rest a third more.", main, n.arrMedium,
			med(n.dep), med(n.satArrT+n.satArrU), med(n.satDepT+n.satDepU), max(1, med(n.satArrUP)), n.arrHard)
	case keyUpPresetSats:
		return "Only the satellites, no " + main + " traffic: 12 IFR in and 3 props to the uncontrolled fields, 10 IFR out and 10 VFR out an hour, " +
			"3 flight following requests and 3 pop-ups on Hard."
	case keyUpPresetVFR:
		return "Only the VFR work: 8 pop-ups and 8 flight following requests an hour on Hard, with VFR traffic around them."
	case keyUpPresetCustom:
		return "Set every rate yourself."
	}
	return ""
}

// The difficulties of a preset (Sam, 15-12), and what they multiply the
// preset's numbers (those at Hard) by.
var (
	keyUpLevels      = []string{"Easy", "Medium", "Hard", "Very hard", "Extreme"}
	keyUpLevelFactor = []float32{0.5, 0.75, 1, 1.3, 1.6}
)

const keyUpLevelHard = 2

// keyUpLevelIndex is a difficulty by name; Hard if unknown.
func keyUpLevelIndex(name string) int {
	for i, l := range keyUpLevels {
		if l == name {
			return i
		}
	}
	return keyUpLevelHard
}

// keyUpTrafficLevel is the difficulty chosen for key.
func keyUpTrafficLevel(key string) int {
	if st, ok := keyUpTrafficStates[key]; ok {
		return st.level
	}
	return keyUpLevelHard
}

// keyUpTrafficSetup finds (or starts) what the panel keeps of the scenario
// or sim named key, and its lines.
func keyUpTrafficSetup(cfg *sim.LaunchConfig, facility, key string) (*keyUpTrafficState, []*keyUpTrafficLine) {
	st, ok := keyUpTrafficStates[key]
	if !ok {
		st = &keyUpTrafficState{level: keyUpLevelHard, base: map[string][]float32{}, ff: cfg.VFFRequestRate, popup: cfg.KeyUpPopupRate,
			offAt: map[string]float32{}, offInt: map[string]int32{}}
		keyUpTrafficStates[key] = st
	}
	return st, keyUpTrafficLines(cfg, facility, st)
}

// keyUpTrafficPreset returns the preset last chosen for key ("" if none).
func keyUpTrafficPreset(key string) string {
	if st, ok := keyUpTrafficStates[key]; ok {
		return st.preset
	}
	return keyUpPresetScenario
}

// keyUpHasMainTraffic reports whether the scenario has IFR traffic of its
// own at the facility's main airport (else "Only BNA" has nothing).
func keyUpHasMainTraffic(cfg *sim.LaunchConfig, facility, key string) bool {
	_, lines := keyUpTrafficSetup(cfg, facility, key)
	for _, l := range lines {
		if l.id == "bnadep" || l.id == "bnaarr" || l.id == "bnaprop" {
			return true
		}
	}
	return false
}

// keyUpOTSVFR is the satellite VFR departures an hour of the OTS preset on
// Hard (Sam, 16-12: 4 on Medium, 6 on Hard; 9 had about four in the air
// at once, headless).
const keyUpOTSVFR = 6

// keyUpApplyPreset sets the rates of a preset at a difficulty. The
// presets set aircraft an hour, not multiples of the scenario's rates (Sam,
// 10-12: "Satellite training" came to 150 an hour). Their numbers are those
// at Hard (Sam, 15-12); the difficulty multiplies them, and what is at
// least one an hour on Hard stays at least one. Custom changes nothing,
// the rates stay as they are.
func keyUpApplyPreset(cfg *sim.LaunchConfig, facility, key, preset string, level int) {
	st, lines := keyUpTrafficSetup(cfg, facility, key)
	level = max(0, min(level, len(keyUpLevels)-1))
	if keyUpKindOf(key) == keyUpKindCab {
		if r, ok := keyUpCabPresetRates(preset); ok || cfg.KeyUpCab == (sim.KeyUpCabRates{}) {
			cfg.KeyUpCab = r
		}
		st.preset, st.level = preset, level
		return
	}
	f := keyUpLevelFactor[level]
	scaled := func(v float32) float32 {
		if v >= 1 {
			return max(1, v*f)
		}
		return v * f
	}
	byID := func(id string) *keyUpTrafficLine {
		for _, l := range lines {
			if l.id == id {
				return l
			}
		}
		return nil
	}
	reset := func() {
		for _, l := range lines {
			for i, r := range l.rates {
				r.set(l.base[i])
			}
		}
		cfg.VFFRequestRate, cfg.KeyUpPopupRate, cfg.KeyUpDiversionRate = st.ff, st.popup, 0
		clear(st.offAt)
		clear(st.offInt)
	}
	set := func(id string, v float32) {
		if l := byID(id); l != nil {
			l.setTotal(scaled(v))
		}
	}
	// pair sets a towered and an uncontrolled line; if the facility has
	// only one of them, that one gets both.
	pair := func(towered, uncontrolled string, t, u float32) {
		switch {
		case byID(towered) == nil:
			set(uncontrolled, t+u)
		case byID(uncontrolled) == nil:
			set(towered, t+u)
		default:
			set(towered, t)
			set(uncontrolled, u)
		}
	}
	// split sets a towered and an uncontrolled line to total between
	// them, spread as the scenario has them.
	split := func(towered, uncontrolled string, total float32) {
		lt, lu := byID(towered), byID(uncontrolled)
		var bt, bu float32
		if lt != nil {
			bt = lt.baseTotal()
		}
		if lu != nil {
			bu = lu.baseTotal()
		}
		if bt+bu <= 0 {
			bt, bu = 1, 1
		}
		pair(towered, uncontrolled, total*bt/(bt+bu), total*bu/(bt+bu))
	}
	// The requests an hour, whole numbers: rounded a little down, so that
	// 2 on Hard is 1 on Medium (Sam, 16-12), and at least 1.
	round := func(v int32) int32 {
		if v <= 0 {
			return 0
		}
		return max(1, int32(scaled(float32(v))+0.25))
	}
	ints := func(ff, popup int32) {
		cfg.VFFRequestRate, cfg.KeyUpPopupRate = round(ff), round(popup)
	}
	// Diversions: two an hour on Hard (one on Medium) with the facility's
	// own traffic, in the full TRACON scenarios only (Sam, 16-12).
	diversions := func() {
		if k := keyUpKindOf(key); k == keyUpKindConsolidated || k == keyUpKindBoth {
			cfg.KeyUpDiversionRate = round(2)
		}
	}
	// bnaArrivals sets the facility's arrivals at the OTS pace: 52 on
	// Medium, 65 on Hard (Sam, 17-12), the other difficulties from Hard.
	nums := keyUpPresetNumsFor(facility)
	bnaArrivals := func() {
		if l := byID("bnaarr"); l != nil {
			l.setTotal(util.Select(level == 1, nums.arrMedium, scaled(nums.arrHard)))
		}
	}
	// exact sets a line to a rate whatever the difficulty.
	exact := func(id string, v float32) {
		if l := byID(id); l != nil {
			l.setTotal(v)
		}
	}
	scaleBase := func(id string) {
		if l := byID(id); l != nil {
			l.setTotal(scaled(l.baseTotal()))
		}
	}

	reset()
	switch preset {
	case keyUpPresetOnly:
		if keyUpKindOf(key) == keyUpKindFinals {
			// A finals scenario: the final busy (Sam, 16-12: about 65
			// arrivals an hour on Hard).
			set("bnaarr", 65)
			scaleBase("bnadep")
			break
		}
		// The OTS pace at the facility's airport (Sam, 17-12: 50 to 55
		// arrivals an hour; Medium 52, Hard 65), one prop an hour.
		bnaArrivals()
		set("bnadep", nums.dep)
		set("bnaprop", 1)
		diversions()
		for _, id := range []string{"satdep", "satdepu", "satarr", "satarru", "satarrup", "satvfr", "centervfr", "overflights"} {
			set(id, 0)
		}
		ints(0, 0)
	case keyUpPresetOTS:
		// The OTS files' pace is Medium (Sam, 16-12: a file is about 40
		// minutes; its 22 arrivals to the facility's airport and 9 to the
		// satellites, 2 or 3 departures at MQY and JWN, at most 2 at the
		// airports without a tower, and some 25 departures an hour that
		// the trainer adds): 33 arrivals and 25 departures at the
		// facility's airport, satellites 7-8 towered and 6 uncontrolled
		// arrivals, 4 towered and 3 uncontrolled departures, 4 VFR, a
		// pop-up, a flight following request and a diversion an hour.
		// Hard is a third more, two of each request.
		// Sam, 17-12: the facility's arrivals at the OTS pace, 52 on Medium
		// and 65 on Hard; one prop an hour to it and one to the uncontrolled
		// fields, no other arrivals there.
		bnaArrivals()
		set("bnadep", nums.dep)
		set("bnaprop", 1)
		diversions()
		pair("satdep", "satdepu", nums.satDepT, nums.satDepU)
		set("satarr", nums.satArrT)
		set("satarru", nums.satArrU)
		set("satarrup", nums.satArrUP)
		set("satvfr", keyUpOTSVFR)
		exact("centervfr", 1) // one an hour at every difficulty
		scaleBase("overflights")
		ints(2, 2)
	case keyUpPresetSats:
		set("bnaarr", 0)
		set("bnaprop", 0)
		set("bnadep", 0)
		split("satdep", "satdepu", 10)
		split("satarr", "satarru", 12)
		set("satarrup", 3) // a few more props than on an OTS (Sam, 17-12)
		set("satvfr", 10)
		set("centervfr", 1)
		scaleBase("overflights")
		ints(3, 3)
	case keyUpPresetVFR:
		// Only the VFR work (Sam, 12-12 and 15-12).
		for _, id := range []string{"bnaarr", "bnaprop", "bnadep", "satdep", "satdepu", "satarr", "satarru", "satarrup", "overflights"} {
			set(id, 0)
		}
		set("satvfr", 8)
		set("centervfr", 3)
		ints(8, 8)
	}
	st.preset, st.level = preset, level
}

// keyUpTrafficTotal is how much traffic the launch configuration makes,
// in aircraft an hour: what a personal best compares.
func keyUpTrafficTotal(cfg *sim.LaunchConfig, facility, key string) float32 {
	if keyUpKindOf(key) == keyUpKindCab {
		return keyUpCabTotal(cfg.KeyUpCab)
	}
	_, lines := keyUpTrafficSetup(cfg, facility, key)
	total := float32(cfg.VFFRequestRate + cfg.KeyUpPopupRate)
	for _, l := range lines {
		total += l.total()
	}
	return total
}

// keyUpTrafficPanel draws the panel for the scenario or sim named key. It
// reports whether the launch configuration changed, and whether the
// caller should draw vice's own tables below it (they are open under
// "Advanced"). With presets false it leaves out the header and the preset
// buttons: the new-sim dialog shows those as cards (keyUpTrafficCards).
func keyUpTrafficPanel(cfg *sim.LaunchConfig, facility, key string, presets bool) (changed, advanced bool) {
	st, lines := keyUpTrafficSetup(cfg, facility, key)
	presetClicked := false
	defer func() {
		if changed && !presetClicked {
			st.preset = keyUpPresetCustom
		}
	}()

	if keyUpKindOf(key) == keyUpKindCab {
		if presets {
			if !imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Traffic (about %.0f aircraft an hour)###keyup_traffic", keyUpCabTotal(cfg.KeyUpCab)),
				imgui.TreeNodeFlagsDefaultOpen) {
				return false, false
			}
			for i, pre := range []string{keyUpPresetCab9, keyUpPresetCab8, keyUpPresetCab7} {
				if i > 0 {
					imgui.SameLine()
				}
				if imgui.Button(pre) {
					keyUpApplyPreset(cfg, facility, key, pre, st.level)
					changed, presetClicked = true, true
				}
			}
		}
		if cab := sim.KeyUpCabFor(facility); cab != nil && keyUpCabTrafficPanel(cfg, cab, st) {
			changed, presetClicked = true, false
		}
		return changed, false
	}

	var ifr, vfr float32
	for _, l := range lines {
		if l.id == "satvfr" || l.id == "centervfr" {
			vfr += l.total()
		} else {
			ifr += l.total()
		}
	}
	vfr += float32(cfg.VFFRequestRate)
	ifr += float32(cfg.KeyUpPopupRate)
	if presets {
		if !imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Traffic (about %.0f IFR and %.0f VFR an hour)###keyup_traffic", ifr, vfr),
			imgui.TreeNodeFlagsDefaultOpen) {
			return false, false
		}

		button := func(preset, tip string) {
			if imgui.Button(keyUpPresetLabel(preset, facility)) {
				keyUpApplyPreset(cfg, facility, key, preset, st.level)
				changed, presetClicked = true, true
			}
			if imgui.IsItemHovered() {
				imgui.SetTooltip(tip)
			}
		}
		button(keyUpPresetScenario, "The rates this scenario (or this sim) started with")
		imgui.SameLine()
		haveMain := keyUpHasMainTraffic(cfg, facility, key)
		if !haveMain {
			imgui.BeginDisabled()
		}
		button(keyUpPresetOnly, keyUpPresetInfo(keyUpPresetOnly, facility))
		if !haveMain {
			imgui.EndDisabled()
		}
		for _, p := range []string{keyUpPresetOTS, keyUpPresetSats, keyUpPresetVFR} {
			if !slices.Contains(keyUpPresetsFor(key), p) {
				continue
			}
			imgui.SameLine()
			button(p, keyUpPresetInfo(p, facility))
		}
	} else {
		imgui.TextColored(keyUpMuted, fmt.Sprintf("About %.0f IFR and %.0f VFR an hour", ifr, vfr))
	}

	// The lines: a checkbox, the total an hour, what it is.
	if imgui.BeginTableV("keyup_traffic_lines", 3, imgui.TableFlagsSizingFixedFit, imgui.Vec2{}, 0) {
		row := func(id, label string, on bool, slider func() bool, toggle func(bool)) {
			imgui.TableNextRow()
			imgui.TableNextColumn()
			imgui.PushIDStr(id)
			if imgui.Checkbox("##on", &on) {
				toggle(on)
				changed = true
			}
			imgui.TableNextColumn()
			imgui.SetNextItemWidth(180)
			if !on {
				imgui.BeginDisabled()
			}
			if slider() {
				changed = true
			}
			if !on {
				imgui.EndDisabled()
			}
			imgui.TableNextColumn()
			imgui.Text(label)
			imgui.PopID()
		}
		for _, l := range lines {
			if !keyUpLineUsed(key, l) {
				continue
			}
			total := l.total()
			row(l.id, l.label+" / hour", total > 0,
				func() bool {
					v := total
					if imgui.SliderFloatV("##rate", &v, 0, max(l.max, total), "%.1f", imgui.SliderFlagsNone) {
						l.setTotal(v)
						return true
					}
					return false
				},
				func(on bool) {
					if !on {
						st.offAt[l.id] = total
						l.setTotal(0)
						return
					}
					v := st.offAt[l.id]
					if v <= 0 {
						v = l.baseTotal()
					}
					if v <= 0 {
						v = 1
					}
					l.setTotal(v)
					delete(st.offAt, l.id)
				})
		}
		intRow := func(id, label string, v *int32) {
			row(id, label+" / hour", *v > 0,
				func() bool { return imgui.SliderIntV("##rate", v, 0, max(20, *v), "%d", imgui.SliderFlagsNone) },
				func(on bool) {
					if !on {
						st.offInt[id] = *v
						*v = 0
						return
					}
					*v = max(st.offInt[id], 1)
					delete(st.offInt, id)
				})
		}
		if cfg.HaveVFRReportingRegions && keyUpKindOf(key) != keyUpKindFinals {
			intRow("ff", "Flight following requests", &cfg.VFFRequestRate)
			intRow("popup", "Pop-up IFR requests", &cfg.KeyUpPopupRate)
		}
		if k := keyUpKindOf(key); k == keyUpKindConsolidated || k == keyUpKindBoth {
			intRow("div", "Diversions", &cfg.KeyUpDiversionRate)
		}
		imgui.EndTable()
	}

	// vice's own tables, for one airport, runway or flow at a time and for
	// manual launches.
	imgui.Indent()
	advanced = imgui.CollapsingHeaderBoolPtr("Advanced: per airport, runway and flow###keyup_advanced", nil)
	imgui.Unindent()
	return changed, advanced
}
