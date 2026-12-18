// stars/keyup_centerlines.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// KeyUp: extended runway centerlines that the facility's video maps do not
// have, as a map of their own in the MAPS menu (Sam, 18-12: JWN 2, JWN 20
// and MQY 32 for BNA). Each line runs 10 NM out from the landing threshold,
// with a tick mark every NM.

import (
	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/videomaps"
)

// keyUpCenterlines are the runways that get one, by facility.
var keyUpCenterlines = map[string][]struct {
	airport av.ICAOAirportCode
	runway  string
}{
	"BNA": {{"KJWN", "2"}, {"KJWN", "20"}, {"KMQY", "32"}},
}

const (
	keyUpCenterlineLength = 10   // NM
	keyUpCenterlineTick   = 0.15 // NM each side of the line
)

// keyUpCenterlineMaps returns the facility's centerline map, if it has one.
func keyUpCenterlineMaps(facility string, magneticVariation float32) []scope.Map {
	runways, ok := keyUpCenterlines[facility]
	if !ok {
		return nil
	}
	m := scope.Map{
		STARSMap: videomaps.STARSMap{
			Name:     facility + "_SAT CENTERLINES",
			Label:    "SAT CL",
			Id:       600, // the first free number from here (makeMaps)
			Category: int(scope.VideoMapGeographicMaps),
			Color:    1,
		},
	}
	ld := renderer.GetLinesDrawBuilder()
	defer renderer.ReturnLinesDrawBuilder(ld)
	for _, r := range runways {
		rwy, ok := av.LookupRunway(db.Lookups{}, r.airport, r.runway)
		if !ok {
			continue
		}
		out := math.NormalizeHeading(math.MagneticToTrue(rwy.Heading, magneticVariation) + 180)
		thr := rwy.Threshold
		ld.AddLine(thr, math.Offset2LL(thr, out, keyUpCenterlineLength))
		for nm := 1; nm <= keyUpCenterlineLength; nm++ {
			p := math.Offset2LL(thr, out, float32(nm))
			ld.AddLine(math.Offset2LL(p, math.NormalizeHeading(out+90), keyUpCenterlineTick),
				math.Offset2LL(p, math.NormalizeHeading(out+270), keyUpCenterlineTick))
		}
	}
	ld.GenerateCommands(&m.CommandBuffer)
	return []scope.Map{m}
}
