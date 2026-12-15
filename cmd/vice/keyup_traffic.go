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
	adjusted  bool   // its rates were changed since (keyup_newsim.go)
	base      map[string][]float32
	ff, popup int32
	offAt     map[string]float32
	offInt    map[string]int32
}

var keyUpTrafficStates = map[string]*keyUpTrafficState{}

// keyUpTrafficLines makes the panel's lines for a launch configuration.
func keyUpTrafficLines(cfg *sim.LaunchConfig, facility string, st *keyUpTrafficState) []*keyUpTrafficLine {
	main := func(ap string) bool { return keyUpIsMain(av.ICAOAirportCode(ap), facility) }
	var bnaDep, satDep, bnaArr, satArr, satVFR, centerVFR, overflights []keyUpRate

	for _, ap := range util.SortedMapKeys(cfg.DepartureRates) {
		for _, rwy := range util.SortedMapKeys(cfg.DepartureRates[ap]) {
			cats := cfg.DepartureRates[ap][rwy]
			for _, cat := range util.SortedMapKeys(cats) {
				r := keyUpRate{get: func() float32 { return cats[cat] }, set: func(v float32) { cats[cat] = v }}
				if main(string(ap)) {
					bnaDep = append(bnaDep, r)
				} else {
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
		{id: "satdep", label: "Satellite IFR departures (all fields)", max: 40, rates: satDep, scale: &cfg.DepartureRateScale},
		{id: "satarr", label: "Satellite IFR arrivals (all fields)", max: 40, rates: satArr, scale: &cfg.InboundFlowRateScale},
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

// keyUpPresetInfo is the line under a preset's name.
func keyUpPresetInfo(preset, facility string) string {
	switch preset {
	case keyUpPresetOnly:
		return "IFR to and from K" + facility + " as the scenario has it. No satellites, VFR or pop-ups."
	case keyUpPresetOTS:
		return "As in a ZME consolidated OTS: satellites 6 IFR in, 6 IFR out and 6 VFR out an hour, 1 flight following request and 2 pop-ups."
	case keyUpPresetSats:
		return "Busier satellites: 10 IFR in, 10 IFR out and 10 VFR out an hour, 3 flight following requests and 3 pop-ups."
	case keyUpPresetVFR:
		return "Only the VFR work: 6 pop-ups, 6 flight following requests and 3 center VFRs an hour, with VFR traffic around them."
	case keyUpPresetCustom:
		return "Set every rate yourself."
	}
	return ""
}

// keyUpTrafficSetup finds (or starts) what the panel keeps of the scenario
// or sim named key, and its lines.
func keyUpTrafficSetup(cfg *sim.LaunchConfig, facility, key string) (*keyUpTrafficState, []*keyUpTrafficLine) {
	st, ok := keyUpTrafficStates[key]
	if !ok {
		st = &keyUpTrafficState{base: map[string][]float32{}, ff: cfg.VFFRequestRate, popup: cfg.KeyUpPopupRate,
			offAt: map[string]float32{}, offInt: map[string]int32{}}
		keyUpTrafficStates[key] = st
	}
	return st, keyUpTrafficLines(cfg, facility, st)
}

// keyUpTrafficPreset returns the preset last chosen for key ("" if none).
func keyUpTrafficPreset(key string) string {
	if st, ok := keyUpTrafficStates[key]; ok {
		if st.adjusted {
			return keyUpPresetCustom // a preset made heavier or lighter
		}
		return st.preset
	}
	return keyUpPresetScenario
}

// keyUpTrafficCard is the preset card shown as chosen: the preset, even
// once it was made heavier or lighter.
func keyUpTrafficCard(key string) string {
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

// keyUpApplyPreset sets the rates of a preset. The modes set aircraft an
// hour, not multiples of the scenario's rates (Sam, 10-12: "Satellite
// training" came to 150 an hour); the main airport's traffic stays as the
// scenario has it. Custom changes nothing, the rates stay as they are.
func keyUpApplyPreset(cfg *sim.LaunchConfig, facility, key, preset string) {
	st, lines := keyUpTrafficSetup(cfg, facility, key)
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
		cfg.VFFRequestRate, cfg.KeyUpPopupRate = st.ff, st.popup
		clear(st.offAt)
		clear(st.offInt)
	}
	mode := func(satDep, satArr, satVFR, center float32, ff, popup int32) {
		reset()
		for id, v := range map[string]float32{"satdep": satDep, "satarr": satArr, "satvfr": satVFR, "centervfr": center} {
			if l := byID(id); l != nil {
				l.setTotal(v)
			}
		}
		if l := byID("overflights"); l != nil && satDep == 0 && satArr == 0 {
			l.setTotal(0)
		}
		cfg.VFFRequestRate, cfg.KeyUpPopupRate = ff, popup
	}
	switch preset {
	case keyUpPresetScenario:
		reset()
	case keyUpPresetOnly:
		mode(0, 0, 0, 0, 0, 0)
	case keyUpPresetOTS:
		mode(6, 6, 6, 0.5, 1, 2)
	case keyUpPresetSats:
		mode(10, 10, 10, 1, 3, 3)
	case keyUpPresetVFR:
		// Only the VFR work (Sam, 12-12): about ten requests an hour, at
		// least two minutes apart, and some VFR traffic around them.
		mode(0, 0, 8, 3, 6, 6) // raised 14-12: room for more on the frequency
		for _, id := range []string{"bnadep", "bnaarr", "overflights"} {
			if l := byID(id); l != nil {
				l.setTotal(0)
			}
		}
	}
	st.preset, st.adjusted = preset, false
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
				keyUpApplyPreset(cfg, facility, key, preset)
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
		imgui.EndTable()
	}

	// vice's own tables, for one airport, runway or flow at a time and for
	// manual launches.
	imgui.Indent()
	advanced = imgui.CollapsingHeaderBoolPtr("Advanced: per airport, runway and flow###keyup_advanced", nil)
	imgui.Unindent()
	return changed, advanced
}
