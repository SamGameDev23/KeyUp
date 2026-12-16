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
//	BNA          IFR departures, arrivals
//	Satellites   IFR departures, IFR arrivals, VFR departures
//	VFR services flight following, center VFR on flight following, pop-up IFR
//	(and center overflights, if the scenario has them)
//
// A line's total is spread over its airports, runways and flows the way
// the scenario spreads it (evenly if the scenario has none of it). The
// buttons: "Reset" puts back the rates the dialog or the sim started with;
// "Only BNA" leaves only the main airport's IFR traffic; "OTS" and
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
			case main(key):
				bnaArr = append(bnaArr, r)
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

	name := "K" + facility
	lines := []*keyUpTrafficLine{
		{id: "bnadep", label: name + " IFR departures", max: 60, rates: bnaDep, scale: &cfg.DepartureRateScale},
		{id: "bnaarr", label: name + " arrivals", max: 60, rates: bnaArr, scale: &cfg.InboundFlowRateScale},
		{id: "satdep", label: "Satellite IFR departures, towered fields", max: 40, rates: satDep, scale: &cfg.DepartureRateScale},
		{id: "satdepu", label: "Satellite IFR departures, uncontrolled fields", max: 40, rates: satDepU, scale: &cfg.DepartureRateScale},
		{id: "satarr", label: "Satellite IFR arrivals, towered fields", max: 40, rates: satArr, scale: &cfg.InboundFlowRateScale},
		{id: "satarru", label: "Satellite IFR arrivals, uncontrolled fields", max: 40, rates: satArrU, scale: &cfg.InboundFlowRateScale},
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

// keyUpIsMain reports whether ap is the facility's main airport.
func keyUpIsMain(ap av.ICAOAirportCode, facility string) bool {
	id := string(ap)
	if len(id) == 4 && id[0] == 'K' {
		id = id[1:]
	}
	return id == facility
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
		return "Only " + facility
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
)

// keyUpKindOf is the kind of the scenario a traffic key is for: its name
// is what follows the last "/".
func keyUpKindOf(key string) int {
	k, _ := keyUpScenarioKind(key[strings.LastIndex(key, "/")+1:])
	return k
}

// keyUpPresetsFor is the presets offered for a scenario.
func keyUpPresetsFor(key string) []string {
	switch keyUpKindOf(key) {
	case keyUpKindFinals:
		return []string{keyUpPresetOnly}
	case keyUpKindSats:
		return []string{keyUpPresetSats, keyUpPresetVFR}
	}
	return []string{keyUpPresetOnly, keyUpPresetOTS, keyUpPresetSats, keyUpPresetVFR, keyUpPresetCustom}
}

// keyUpPresetInfo is the line under a preset's name. The numbers are
// those at Hard; the difficulty makes them lighter or heavier.
func keyUpPresetInfo(preset, facility string) string {
	switch preset {
	case keyUpPresetOnly:
		return "IFR to and from K" + facility + ": 40 arrivals and 40 departures an hour on Hard. No satellites, VFR or pop-ups."
	case keyUpPresetOTS:
		return "As in a ZME consolidated OTS: K" + facility + " 35-40 arrivals and 25-30 departures, satellites 4 IFR in and 4 out " +
			"(towered and uncontrolled), VFR around, 2 pop-ups and 1 flight following request an hour on Hard."
	case keyUpPresetSats:
		return "Only the satellites, no K" + facility + " traffic: 12 IFR in, 10 IFR out and 10 VFR out an hour, " +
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
		if l.id == "bnadep" || l.id == "bnaarr" {
			return true
		}
	}
	return false
}

// keyUpOTSVFR is the satellite VFR departures an hour of the OTS preset on
// Hard: about four VFRs in the air at once (Sam, 15-12; measured headless).
const keyUpOTSVFR = 9

// keyUpApplyPreset sets the rates of a preset at a difficulty. The
// presets set aircraft an hour, not multiples of the scenario's rates (Sam,
// 10-12: "Satellite training" came to 150 an hour). Their numbers are those
// at Hard (Sam, 15-12); the difficulty multiplies them, and what is at
// least one an hour on Hard stays at least one. Custom changes nothing,
// the rates stay as they are.
func keyUpApplyPreset(cfg *sim.LaunchConfig, facility, key, preset string, level int) {
	st, lines := keyUpTrafficSetup(cfg, facility, key)
	level = max(0, min(level, len(keyUpLevels)-1))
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
	ints := func(ff, popup int32) {
		round := func(v int32) int32 {
			if v <= 0 {
				return 0
			}
			return max(1, int32(scaled(float32(v))+0.5))
		}
		cfg.VFFRequestRate, cfg.KeyUpPopupRate = round(ff), round(popup)
	}
	// Diversions: three an hour on Hard with the facility's own traffic,
	// in the consolidated scenarios only (Sam, 16-12).
	diversions := func() {
		if keyUpKindOf(key) == keyUpKindConsolidated {
			cfg.KeyUpDiversionRate = max(1, int32(scaled(3)+0.5))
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
		set("bnaarr", 40)
		set("bnadep", 40)
		diversions()
		for _, id := range []string{"satdep", "satdepu", "satarr", "satarru", "satvfr", "centervfr", "overflights"} {
			set(id, 0)
		}
		ints(0, 0)
	case keyUpPresetOTS:
		set("bnaarr", 38) // 35-40
		set("bnadep", 28) // 25-30
		diversions()
		pair("satdep", "satdepu", 2, 2)
		pair("satarr", "satarru", 2, 2)
		set("satvfr", keyUpOTSVFR)
		set("centervfr", 0.5)
		scaleBase("overflights")
		ints(1, 2)
	case keyUpPresetSats:
		set("bnaarr", 0)
		set("bnadep", 0)
		split("satdep", "satdepu", 10)
		split("satarr", "satarru", 12)
		set("satvfr", 10)
		set("centervfr", 1)
		scaleBase("overflights")
		ints(3, 3)
	case keyUpPresetVFR:
		// Only the VFR work (Sam, 12-12 and 15-12).
		for _, id := range []string{"bnaarr", "bnadep", "satdep", "satdepu", "satarr", "satarru", "overflights"} {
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
		if cfg.HaveVFRReportingRegions {
			intRow("ff", "Flight following requests", &cfg.VFFRequestRate)
			intRow("popup", "Pop-up IFR requests", &cfg.KeyUpPopupRate)
		}
		if keyUpKindOf(key) == keyUpKindConsolidated {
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
