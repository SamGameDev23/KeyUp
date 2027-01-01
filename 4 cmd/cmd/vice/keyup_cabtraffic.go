// cmd/vice/keyup_cabtraffic.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the traffic of the tower cab scenarios (sim/keyup_cab.go), in the
// new-sim dialog and in the launch control window. A tower sees miles in
// trail, not arrivals an hour, so that is what is set (Sam, 31-12).

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// The presets: Sam's S2 sessions with arrivals and VFR, 9, 8 and 7 miles.
const (
	keyUpPresetCab9 = "ARR + VFR, 9 miles"
	keyUpPresetCab8 = "ARR + VFR, 8 miles"
	keyUpPresetCab7 = "ARR + VFR, 7 miles"
)

func keyUpCabPresetRates(preset string) (sim.KeyUpCabRates, bool) {
	r := sim.DefaultCabRates()
	switch preset {
	case keyUpPresetCab9:
		r.Spacing, r.Departures, r.VFRIn, r.VFROut = 9, 16, 2, 2
	case keyUpPresetCab8:
		r.Spacing, r.Departures, r.VFRIn, r.VFROut = 8, 20, 3, 2
	case keyUpPresetCab7:
	default:
		return r, false
	}
	return r, true
}

func keyUpCabPresetInfo(preset string) string {
	r, ok := keyUpCabPresetRates(preset)
	if !ok {
		return "Set the miles between the arrivals, the departures and the VFR yourself."
	}
	return fmt.Sprintf("Arrivals %.0f miles in trail on both finals, about %.0f an hour. %.0f IFR departures, %.0f VFR inbound, %.0f VFR outbound and %.0f VFR transitions an hour.",
		r.Spacing, keyUpCabArrivals(r), r.Departures, r.VFRIn, r.VFROut, r.Transitions)
}

// keyUpCabArrivals is about how many arrivals an hour the spacing gives on
// the two finals and on the crossing runway.
func keyUpCabArrivals(r sim.KeyUpCabRates) float32 {
	if r.Spacing <= 0 {
		return 0
	}
	const knots = 155 // over the ground, on the final
	n := 2 * knots / (r.Spacing * 1.05)
	if r.Runway27 > 0 {
		n += knots / (r.Spacing / max(r.Runway27, 0.05) * 0.9 * 1.05)
	}
	return n
}

func keyUpCabTotal(r sim.KeyUpCabRates) float32 {
	return keyUpCabArrivals(r) + r.Departures + r.VFRIn + r.VFROut + r.Transitions
}

// keyUpCabTrafficPanel draws the sliders and reports whether one changed.
func keyUpCabTrafficPanel(cfg *sim.LaunchConfig, cab *sim.KeyUpCabAirport, st *keyUpTrafficState) bool {
	r := &cfg.KeyUpCab
	changed := false
	if !imgui.BeginTableV("keyup_cab_lines", 3, imgui.TableFlagsSizingFixedFit, imgui.Vec2{}, 0) {
		return false
	}
	row := func(id, label string, v *float32, lo, hi, dflt, scale float32, format string) {
		imgui.TableNextRow()
		imgui.TableNextColumn()
		imgui.PushIDStr(id)
		on := *v > 0
		if imgui.Checkbox("##on", &on) {
			if on {
				if *v = st.offAt[id]; *v <= 0 {
					*v = dflt
				}
			} else {
				st.offAt[id], *v = *v, 0
			}
			changed = true
		}
		imgui.TableNextColumn()
		imgui.SetNextItemWidth(200)
		imgui.BeginDisabledV(!on)
		x := *v * scale
		if imgui.SliderFloatV("##rate", &x, lo, hi, format, imgui.SliderFlagsAlwaysClamp) {
			*v = x / scale
			changed = true
		}
		imgui.EndDisabled()
		imgui.TableNextColumn()
		imgui.TextUnformatted(label)
		imgui.PopID()
	}
	row("spacing", fmt.Sprintf("Between the arrivals on each final (about %.0f arrivals an hour)", keyUpCabArrivals(*r)), &r.Spacing, 3, 20, 7, 1, "%.1f miles")
	row("dep", "IFR departures", &r.Departures, 1, 50, 24, 1, "%.0f an hour")
	row("in", "VFR inbound", &r.VFRIn, 1, 20, 3, 1, "%.0f an hour")
	row("out", "VFR outbound", &r.VFROut, 1, 20, 3, 1, "%.0f an hour")
	row("transition", "VFR transitions through the "+util.Select(cab.ClassC, "Class C", "Bravo"), &r.Transitions, 1, 12, 2, 1, "%.0f an hour")
	row("pattern", "of the inbound VFR stay for touch-and-goes", &r.Pattern, 5, 100, 0.25, 100, "%.0f%%")
	row("heli", "of the VFR are helicopters", &r.Helicopters, 5, 100, 0.15, 100, "%.0f%%")
	row("27", "of the traffic on a final also comes in for "+cab.Crossing, &r.Runway27, 5, 60, 0.15, 100, "%.0f%%")
	imgui.EndTable()
	return changed
}
