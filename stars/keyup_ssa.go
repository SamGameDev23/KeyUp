// stars/keyup_ssa.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

import (
	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/util"
	"github.com/mmp/vice/wx"
)

// keyUpMaxAltimeterDistance is how far away, in nautical miles, an airport
// may be whose altimeter setting stands in for one with no weather report.
const keyUpMaxAltimeterDistance = 30

// keyUpAltimeterMETAR returns the weather the SSA altimeter list shows for
// the airport: its own, or, when the weather data has none for it, that of
// the nearest airport within keyUpMaxAltimeterDistance that has some.
func keyUpAltimeterMETAR(ctx *scope.Context, icao av.ICAOAirportCode) (wx.METAR, bool) {
	if metar, ok := ctx.Client.State.METAR[icao]; ok {
		return metar, true
	}
	ap, ok := db.DB.Airports[icao]
	if !ok {
		return wx.METAR{}, false
	}
	var nearest wx.METAR
	found := false
	best := float32(keyUpMaxAltimeterDistance)
	for other, metar := range util.SortedMap(ctx.Client.State.METAR) {
		if oap, ok := db.DB.Airports[other]; ok {
			if d := math.NMDistance2LL(ap.Location, oap.Location); d < best {
				nearest, best, found = metar, d, true
			}
		}
	}
	return nearest, found
}
