// stars/keyup_tower.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// KeyUp: STARS in the tower, the TDW. It is the TRACON's, with yellow maps
// and with preferences of its own: at first only the map of the flow and
// every track quick looked, [MF]Q ALL+.

import (
	"strings"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
)

// keyUpPrefsKey is the key of the preferences in
// Scope.TRACONPreferenceSets.
func keyUpPrefsKey(ss client.SimState) string {
	if ss.KeyUpTowerScope() {
		return ss.Facility + "-TWR"
	}
	return ss.Facility
}

// keyUpTowerDefaults sets up the preferences the first time the tower's
// STARS is used.
func (p *Preferences) keyUpTowerDefaults(ss client.SimState) {
	// Fused, with the round targets (Sam, 1-1), and everything bright.
	p.RadarSiteSelected, p.FusedRadarMode = "", true
	p.LeaderLineLength = 2
	b := &p.Brightness
	b.FullDatablocks, b.LimitedDatablocks, b.OtherTracks, b.Positions = 100, 100, 100, 100
	b.PrimarySymbols, b.BeaconSymbols = 100, 100
	b.RangeRings = 15
	p.DisplayDCB = false
	p.RangeRingRadius = 5
	p.TABList.Visible = false
	p.VFRList.Visible = false
	p.SignOnList.Visible = false
	f := &p.SSAList.Filter
	f.All = false
	f.Status, f.Time, f.Altimeter, f.QuickLookPositions = true, true, true, true
	p.QuickLookAll, p.QuickLookAllIsPlus = true, true
}

// keyUpMapColor is the color of a video map; those of the tower are
// yellow.
func keyUpMapColor(ctx *scope.Context, c renderer.RGB) renderer.RGB {
	if !ctx.Client.State.KeyUpTowerScope() {
		return c
	}
	v := min(max(c.R, c.G, c.B)*1.43, 1)
	return renderer.RGB{R: v, G: v}
}

// keyUpSymbolColor is the color of the position symbol: in the tower, whose
// quick look has everybody's data blocks white, the symbols of the others
// stay green.
func keyUpSymbolColor(ctx *scope.Context, trk sim.Track, color renderer.RGB) renderer.RGB {
	if !ctx.Client.State.KeyUpTowerScope() || !trk.IsAssociated() || ctx.UserOwnsFlightPlan(trk.FlightPlan) || color.R < 0.9 || color.G < 0.9 {
		return color
	}
	return renderer.RGB{R: 50. / 255, G: 205. / 255, B: 50. / 255}
}

// KeyUpQuickLookAll reports whether all tracks are quick looked.
func (sp *Scope) KeyUpQuickLookAll() bool {
	return sp.prefSet != nil && sp.currentPrefs().QuickLookAll
}

// KeyUpSetQuickLookAll does what [MF]Q ALL+ and [MF]Q do.
func (sp *Scope) KeyUpSetQuickLookAll(on bool) {
	if sp.prefSet != nil {
		ps := sp.currentPrefs()
		ps.QuickLookAll, ps.QuickLookAllIsPlus = on, on
	}
}

// keyUpEmptyCoastList reports whether to leave out the coast list, which in
// the tower only shows with something in it.
func keyUpEmptyCoastList(ctx *scope.Context) bool {
	if !ctx.Client.State.KeyUpTowerScope() {
		return false
	}
	for _, t := range ctx.Client.State.Tracks {
		if t.IsAssociated() && t.FlightPlan.Suspended {
			return false
		}
	}
	return true
}

// keyUpSSAWind is the wind at the tower's airport, between the time and the
// altimeter setting of the SSA (Sam, 1-1); "" on the TRACON's scope.
func keyUpSSAWind(ctx *scope.Context) string {
	ss := &ctx.Client.State
	if !ss.KeyUpTowerScope() || ss.KeyUpCab == nil {
		return ""
	}
	if m, ok := ss.METAR[ss.KeyUpCab.Airport]; ok {
		for _, f := range strings.Fields(m.Raw) {
			if strings.HasSuffix(f, "KT") {
				return f + " "
			}
		}
	}
	return ""
}
