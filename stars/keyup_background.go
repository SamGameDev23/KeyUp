// stars/keyup_background.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// The home screen's background (Sam, 14-12): a STARS scope of a sim nobody
// works (cmd/vice/keyup_background.go), dimmed. Only the scenario's main
// video map, faint range rings, no DCB, no lists and no sound.

import (
	"slices"

	"github.com/mmp/vice/math"
	"github.com/mmp/vice/scope"
)

// KeyUpBackgroundView sets the scope up for the background, looking at
// center with the given range in nautical miles.
func (sp *Scope) KeyUpBackgroundView(defaultMaps []string, center math.Point2LL, rangeNM float32) {
	if sp.prefSet == nil {
		return
	}
	sp.keyUpBackground = true
	ps := sp.currentPrefs()
	ps.DisplayDCB = false
	ps.DisableCAWarnings, ps.DisableMCIWarnings, ps.DisableMSAW = true, true, true
	for i := range ps.DisplayWeatherLevel {
		ps.DisplayWeatherLevel[i] = false
	}
	for i := range ps.AudioEffectEnabled {
		ps.AudioEffectEnabled[i] = false
	}
	ps.UserCenter, ps.UseUserCenter = center, true
	ps.Range = rangeNM
	ps.RangeRingsUserCenter, ps.UseUserRangeRingsCenter = center, true
	ps.RangeRingRadius = 10

	// Only the main map: the first of the scenario's default maps.
	ps.VideoMapVisible = make(map[int]any)
	if len(defaultMaps) > 0 {
		if idx := slices.IndexFunc(sp.allVideoMaps, func(v scope.Map) bool { return v.Name == defaultMaps[0] }); idx != -1 {
			ps.VideoMapVisible[sp.allVideoMaps[idx].Id] = nil
		}
	}

	b := &ps.Brightness
	b.VideoGroupA, b.VideoGroupB = 55, 0
	b.RangeRings = 12
	b.Compass = 0
	b.Lists = 0
	b.Weather = 0
	b.FullDatablocks, b.LimitedDatablocks, b.OtherTracks = 70, 60, 60
	b.Positions, b.BeaconSymbols, b.PrimarySymbols, b.History = 70, 60, 60, 50
	b.Lines = 40
	ps.DisplayEmptyCoordinationLists = false
}
