// cmd/vice/keyup_traffic.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp's training traffic panel, at the top of the new-sim dialog's
// traffic rates and of the launch control window: one place to set each
// kind of traffic Sam practices, and two presets. "OTS settings" has the
// scenario's own departure rates, most of them from the main airport (BNA)
// and a few from the satellites, two pop-up IFR requests and one flight
// following request an hour, as in a ZME consolidated OTS; "Satellite
// training" keeps the main airport as it is and has three times the
// satellites' departures and VFR traffic, with more pop-ups and flight
// following. vice's own rate tables below still set each airport and
// runway.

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

// keyUpBaseRates are a scenario's own rates, kept the first time the
// panel sees it (by facility and scenario name), for the presets.
type keyUpBaseRates struct {
	departures map[av.ICAOAirportCode]map[av.RunwayID]map[string]float32
	vfr        map[av.ICAOAirportCode]float32
}

var keyUpBases = map[string]*keyUpBaseRates{}

func keyUpSnapshot(cfg *sim.LaunchConfig, key string) *keyUpBaseRates {
	if b, ok := keyUpBases[key]; ok {
		return b
	}
	b := &keyUpBaseRates{
		departures: make(map[av.ICAOAirportCode]map[av.RunwayID]map[string]float32),
		vfr:        make(map[av.ICAOAirportCode]float32),
	}
	for ap, rwys := range cfg.DepartureRates {
		b.departures[ap] = make(map[av.RunwayID]map[string]float32)
		for rwy, cats := range rwys {
			b.departures[ap][rwy] = make(map[string]float32)
			for cat, rate := range cats {
				b.departures[ap][rwy][cat] = rate
			}
		}
	}
	for ap, rate := range cfg.VFRAirportRates {
		b.vfr[ap] = rate
	}
	keyUpBases[key] = b
	return b
}

// keyUpIsMain reports whether ap is the facility's main airport.
func keyUpIsMain(ap av.ICAOAirportCode, facility string) bool {
	id := string(ap)
	if len(id) == 4 && id[0] == 'K' {
		id = id[1:]
	}
	return id == facility
}

// keyUpDepartureTotal is an airport's IFR departures per hour.
func keyUpDepartureTotal(cfg *sim.LaunchConfig, ap av.ICAOAirportCode) float32 {
	var sum float32
	for _, cats := range cfg.DepartureRates[ap] {
		for _, rate := range cats {
			sum += rate
		}
	}
	return sum
}

// keyUpSetDepartureTotal sets an airport's IFR departures per hour,
// keeping how they are spread over its runways and categories (evenly if
// there are none yet).
func keyUpSetDepartureTotal(cfg *sim.LaunchConfig, ap av.ICAOAirportCode, total float32) {
	sum := keyUpDepartureTotal(cfg, ap)
	n := 0
	for _, cats := range cfg.DepartureRates[ap] {
		n += len(cats)
	}
	if n == 0 {
		return
	}
	for _, cats := range cfg.DepartureRates[ap] {
		for cat, rate := range cats {
			if sum > 0 {
				cats[cat] = total * rate / sum
			} else {
				cats[cat] = total / float32(n)
			}
		}
	}
}

// keyUpTrafficPanel draws the panel for the scenario named key; it reports
// whether the launch configuration changed.
func keyUpTrafficPanel(cfg *sim.LaunchConfig, facility, key string) bool {
	base := keyUpSnapshot(cfg, key)
	changed := false

	if !imgui.CollapsingHeaderBoolPtr("KeyUp training traffic###keyup_traffic", nil) {
		return false
	}

	// Presets.
	satelliteFactor := float32(0)
	if imgui.Button("OTS settings") {
		satelliteFactor = 1
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip("As in a ZME consolidated OTS: BNA as in the scenario, a few satellite departures,\n2 pop-up IFR and 1 flight following request an hour")
	}
	imgui.SameLine()
	if imgui.Button("Satellite training") {
		satelliteFactor = 3
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip("BNA as in the scenario, three times the satellite departures and VFR traffic,\n4 pop-ups and 3 flight following requests an hour")
	}
	if satelliteFactor != 0 {
		for ap, rwys := range base.departures {
			factor := satelliteFactor
			if keyUpIsMain(ap, facility) {
				factor = 1
			}
			for rwy, cats := range rwys {
				for cat, rate := range cats {
					if cfg.DepartureRates[ap] != nil && cfg.DepartureRates[ap][rwy] != nil {
						cfg.DepartureRates[ap][rwy][cat] = rate * factor
					}
				}
			}
		}
		for ap, rate := range base.vfr {
			if !keyUpIsMain(ap, facility) {
				cfg.VFRAirportRates[ap] = rate * satelliteFactor
			} else {
				cfg.VFRAirportRates[ap] = rate
			}
		}
		if satelliteFactor == 1 {
			cfg.KeyUpPopupRate, cfg.VFFRequestRate = 2, 1
		} else {
			cfg.KeyUpPopupRate, cfg.VFFRequestRate = 4, 3
		}
		if r, ok := cfg.InboundFlowRates[keyUpCenterVFRFlow]; ok {
			r["overflights"] = util.Select(satelliteFactor == 1, float32(0.5), float32(2))
		}
		changed = true
	}

	// Each kind of traffic on its own, per hour.
	imgui.PushItemWidth(200)
	var mainAP []av.ICAOAirportCode
	var sats []av.ICAOAirportCode
	for ap := range cfg.DepartureRates {
		if keyUpIsMain(ap, facility) {
			mainAP = append(mainAP, ap)
		} else {
			sats = append(sats, ap)
		}
	}
	for _, ap := range mainAP {
		total := keyUpDepartureTotal(cfg, ap)
		if imgui.SliderFloatV(fmt.Sprintf("%s IFR departures / hour", ap), &total, 0, 60, "%.0f", imgui.SliderFlagsNone) {
			keyUpSetDepartureTotal(cfg, ap, total)
			changed = true
		}
	}
	if len(sats) > 0 {
		var avg float32
		for _, ap := range sats {
			avg += keyUpDepartureTotal(cfg, ap)
		}
		avg /= float32(len(sats))
		if imgui.SliderFloatV("Satellite IFR departures / hour, each field", &avg, 0, 20, "%.1f", imgui.SliderFlagsNone) {
			for _, ap := range sats {
				keyUpSetDepartureTotal(cfg, ap, avg)
			}
			changed = true
		}
	}

	var satVFR []av.ICAOAirportCode
	for ap := range cfg.VFRAirportRates {
		if keyUpIsMain(ap, facility) {
			rate := cfg.VFRAirportRates[ap]
			if imgui.SliderFloatV(fmt.Sprintf("%s VFR departures / hour", ap), &rate, 0, 20, "%.0f", imgui.SliderFlagsNone) {
				cfg.VFRAirportRates[ap] = rate
				changed = true
			}
		} else {
			satVFR = append(satVFR, ap)
		}
	}
	if len(satVFR) > 0 {
		var avg float32
		for _, ap := range satVFR {
			avg += cfg.VFRAirportRates[ap]
		}
		avg /= float32(len(satVFR))
		if imgui.SliderFloatV("Satellite VFR departures / hour, each field", &avg, 0, 20, "%.1f", imgui.SliderFlagsNone) {
			for _, ap := range satVFR {
				cfg.VFRAirportRates[ap] = avg
			}
			changed = true
		}
	}

	if !cfg.HaveVFRReportingRegions {
		imgui.BeginDisabled()
	}
	ff := cfg.VFFRequestRate
	if imgui.SliderIntV("Flight following requests / hour", &ff, 0, 30, "%d", imgui.SliderFlagsNone) {
		cfg.VFFRequestRate = ff
		changed = true
	}
	if r, ok := cfg.InboundFlowRates[keyUpCenterVFRFlow]; ok {
		rate := r["overflights"]
		if imgui.SliderFloatV("Center VFR on flight following / hour", &rate, 0, 10, "%.1f", imgui.SliderFlagsNone) {
			r["overflights"] = rate
			changed = true
		}
	}
	popup := cfg.KeyUpPopupRate
	if imgui.SliderIntV("Pop-up IFR requests / hour", &popup, 0, 30, "%d", imgui.SliderFlagsNone) {
		cfg.KeyUpPopupRate = popup
		changed = true
	}
	if !cfg.HaveVFRReportingRegions {
		imgui.EndDisabled()
	}
	imgui.PopItemWidth()
	imgui.Separator()
	return changed
}
