// cmd/vice/keyup_traffic.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp's traffic mix presets in the launch control window: "OTS
// realistic" has the scenario's own departure rates, most of them from the
// facility's main airport (BNA) and a few from the satellites, as in a ZME
// consolidated OTS; "Satellite training" keeps the main airport as it is
// and has the satellites' departures and VFR traffic three times as often,
// to practice clearances, releases and pop-ups under load. The sliders
// below set each airport's rate as before.

import (
	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"

	"github.com/AllenDang/cimgui-go/imgui"
)

var (
	keyUpBaseDepartureRates map[av.ICAOAirportCode]map[av.RunwayID]map[string]float32
	keyUpBaseVFRRates       map[av.ICAOAirportCode]float32
)

// keyUpTrafficPresets draws the preset buttons; it reports whether the
// launch configuration changed.
func keyUpTrafficPresets(lc *LaunchControlWindow) bool {
	cfg := &lc.client.State.LaunchConfig
	if keyUpBaseDepartureRates == nil {
		// The scenario's own rates, the first time.
		keyUpBaseDepartureRates = make(map[av.ICAOAirportCode]map[av.RunwayID]map[string]float32)
		for ap, rwys := range cfg.DepartureRates {
			keyUpBaseDepartureRates[ap] = make(map[av.RunwayID]map[string]float32)
			for rwy, cats := range rwys {
				keyUpBaseDepartureRates[ap][rwy] = make(map[string]float32)
				for cat, rate := range cats {
					keyUpBaseDepartureRates[ap][rwy][cat] = rate
				}
			}
		}
		keyUpBaseVFRRates = make(map[av.ICAOAirportCode]float32)
		for ap, rate := range cfg.VFRAirportRates {
			keyUpBaseVFRRates[ap] = rate
		}
	}

	satelliteFactor := float32(0)
	imgui.Text("Traffic mix:")
	imgui.SameLine()
	if imgui.Button("OTS realistic") {
		satelliteFactor = 1
	}
	imgui.SameLine()
	if imgui.Button("Satellite training") {
		satelliteFactor = 3
	}
	if satelliteFactor == 0 {
		return false
	}

	isMain := func(ap av.ICAOAirportCode) bool {
		id := string(ap)
		if len(id) == 4 && id[0] == 'K' {
			id = id[1:]
		}
		return id == lc.client.State.Facility || db.DB.IsTRACON(id) && id == lc.client.State.Facility
	}
	for ap, rwys := range keyUpBaseDepartureRates {
		factor := satelliteFactor
		if isMain(ap) {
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
	for ap, rate := range keyUpBaseVFRRates {
		if !isMain(ap) {
			cfg.VFRAirportRates[ap] = rate * satelliteFactor
		}
	}
	// Per hour: in an OTS about two pop-ups and one flight following
	// request (Sam); more to practice them.
	if satelliteFactor == 1 {
		cfg.KeyUpPopupRate, cfg.VFFRequestRate = 2, 1
	} else {
		cfg.KeyUpPopupRate, cfg.VFFRequestRate = 4, 3
	}
	return true
}
