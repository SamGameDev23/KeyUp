// stars/keyup_tdm.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// KeyUp's top-down mode, as CRC's (docs.virtualnas.net/crc/stars, "Top-Down
// Mode"): Ctrl+T, or the setting in the Settings window, shows the
// aircraft on the ground at satellites that are talking to the controller
// about their clearance or release, and IFR arrivals that landed there and
// have not cancelled yet (sim.Track.KeyUpGround). Each is a data
// block only, without a target: the aircraft ID, then the destination (or
// beacon code) and the aircraft type, in the list color, with a leader
// line to where the aircraft is. Holding the left button on a data block
// drags it anywhere; Ctrl+click on it opens the flight plan window. "TDM"
// in the SSA shows that the mode is on.

import (
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
)

// KeyUpTopDown is whether top-down mode is on; the Settings window sets it
// too.
var KeyUpTopDown bool

var (
	// keyUpTDMOffsets is where each data block is, from its aircraft, in
	// window pixels.
	keyUpTDMOffsets = make(map[av.ADSBCallsign][2]float32)
	// keyUpTDMBoxes are the data blocks drawn this frame, for the mouse.
	keyUpTDMBoxes = make(map[av.ADSBCallsign]math.Extent2D)
	// keyUpTDMDrag is the data block being dragged, and where in it it
	// was taken hold of.
	keyUpTDMDrag     av.ADSBCallsign
	keyUpTDMDragGrab [2]float32
)

var keyUpTDMDefaultOffset = [2]float32{18, 18}

// keyUpTDMLines returns a ground target's data block: its flight plan's,
// associated or waiting with the same ACID or beacon code, if it has one.
func keyUpTDMLines(ctx *scope.Context, trk *sim.Track) string {
	id, second, actype := string(trk.ADSBCallsign), "", ""
	fp := trk.FlightPlan
	if fp == nil {
		for _, ufp := range ctx.Client.State.UnassociatedFlightPlans {
			if string(ufp.ACID) == string(trk.ADSBCallsign) || (trk.Squawk != 0 && ufp.AssignedSquawk == trk.Squawk) {
				fp = ufp
				break
			}
		}
	}
	if fp != nil {
		id, actype = string(fp.ACID), fp.AircraftType
		second = string(fp.ArrivalAirport)
		if second == "" && fp.AssignedSquawk != 0 {
			second = fp.AssignedSquawk.String()
		}
	} else if trk.Squawk != 0 {
		second = trk.Squawk.String()
	}
	if second != "" && actype != "" {
		second += " "
	}
	return id + "\n" + second + actype
}

// keyUpDrawTDM draws the ground targets' data blocks in top-down mode.
func (sp *Scope) keyUpDrawTDM(ctx *scope.Context, transforms scope.Transformations, cb *renderer.CommandBuffer) {
	clear(keyUpTDMBoxes)
	if !KeyUpTopDown {
		return
	}
	ps := sp.currentPrefs()
	style := renderer.TextStyle{
		Font:  sp.systemFont(ctx, ps.CharSize.Datablocks),
		Color: ps.Brightness.Lists.ScaleRGB(sp.Colors.List),
	}
	td := renderer.GetTextDrawBuilder()
	defer renderer.ReturnTextDrawBuilder(td)
	ld := renderer.GetLinesDrawBuilder()
	defer renderer.ReturnLinesDrawBuilder(ld)

	for callsign, trk := range ctx.Client.State.Tracks {
		if !trk.KeyUpGround {
			continue
		}
		pos := transforms.WindowFromLatLongP(trk.Location)
		off, ok := keyUpTDMOffsets[callsign]
		if !ok {
			off = keyUpTDMDefaultOffset
		}
		p := math.Add2f(pos, off)
		text := keyUpTDMLines(ctx, trk)
		ink := style.Font.InkBounds(text, style.LineSpacing)
		box := math.Extent2D{P0: math.Add2f(p, ink.P0), P1: math.Add2f(p, ink.P1)}
		keyUpTDMBoxes[callsign] = box
		td.AddText(text, p, style)

		// The leader line, from the aircraft to the nearest point of the
		// data block.
		end := [2]float32{math.Clamp(pos[0], box.P0[0], box.P1[0]), math.Clamp(pos[1], box.P0[1], box.P1[1])}
		if math.Distance2f(pos, end) > 3 {
			ld.AddLine(pos, end)
		}
	}

	transforms.LoadWindowViewingMatrices(cb)
	cb.SetRGB(style.Color)
	ld.GenerateCommands(cb)
	td.GenerateCommands(cb)
}

// keyUpTDMMouse handles the mouse on the ground targets' data blocks: it
// reports whether it used the event.
func (sp *Scope) keyUpTDMMouse(ctx *scope.Context, transforms scope.Transformations) bool {
	mouse := ctx.Mouse
	if !KeyUpTopDown || mouse == nil {
		keyUpTDMDrag = ""
		return false
	}
	if keyUpTDMDrag != "" {
		trk, ok := ctx.Client.State.Tracks[keyUpTDMDrag]
		if !ok || !mouse.Down[platform.MouseButtonPrimary] {
			keyUpTDMDrag = ""
			return true
		}
		pos := transforms.WindowFromLatLongP(trk.Location)
		keyUpTDMOffsets[keyUpTDMDrag] = math.Sub2f(math.Sub2f(mouse.Pos, keyUpTDMDragGrab), pos)
		return true
	}
	if !mouse.Clicked[platform.MouseButtonPrimary] {
		return false
	}
	for callsign, box := range keyUpTDMBoxes {
		if !box.Expand(2).Inside(mouse.Pos) {
			continue
		}
		if ctx.Keyboard != nil && ctx.Keyboard.KeyControl() {
			scope.KeyUpRequestFlightPlanWindow(callsign)
			return true
		}
		trk, ok := ctx.Client.State.Tracks[callsign]
		if !ok {
			return false
		}
		pos := transforms.WindowFromLatLongP(trk.Location)
		off, ok := keyUpTDMOffsets[callsign]
		if !ok {
			off = keyUpTDMDefaultOffset
		}
		keyUpTDMDrag = callsign
		keyUpTDMDragGrab = math.Sub2f(mouse.Pos, math.Add2f(pos, off))
		return true
	}
	return false
}

// keyUpStartTrack starts a track on the target, as CRC's Ctrl+Shift+click:
// with the flight plan of the same ACID that is waiting for one (made in
// the flight plan window, say), or with a new one.
func (sp *Scope) keyUpStartTrack(ctx *scope.Context, trk *sim.Track) {
	if trk.IsAssociated() {
		return
	}
	var spec sim.FlightPlanSpecifier
	spec.TrackingController.Set(ctx.UserPrimaryPosition())
	spec.CoordinationTime.Set(ctx.InterpolatedSimTime)
	for _, fp := range ctx.Client.State.UnassociatedFlightPlans {
		if string(fp.ACID) == string(trk.ADSBCallsign) {
			ctx.Client.ActivateFlightPlan(trk.ADSBCallsign, fp.ACID, spec, func(err error) {
				if err != nil {
					sp.displayError(err, ctx, "")
				}
			})
			return
		}
	}
	spec.ACID.Set(sim.ACID(trk.ADSBCallsign))
	associateFlightPlan(sp, ctx, trk.ADSBCallsign, spec)
}

// keyUpMVAMapIndex is the index in allVideoMaps of the facility's MVA map
// (its name ends in "MVA", as "BNA_MVA"), or -1.
func (sp *Scope) keyUpMVAMapIndex() int {
	return slices.IndexFunc(sp.allVideoMaps, func(m scope.Map) bool {
		return strings.HasSuffix(strings.ToUpper(m.Name), "MVA") || strings.HasSuffix(strings.ToUpper(m.Label), "MVA")
	})
}

// keyUpToggleMVAMap shows the MVA map if it is hidden and hides it if it
// is shown (Ctrl+M).
func (sp *Scope) keyUpToggleMVAMap() {
	idx := sp.keyUpMVAMapIndex()
	if idx < 0 || sp.prefSet == nil {
		return
	}
	ps := sp.currentPrefs()
	id := sp.allVideoMaps[idx].Id
	if _, ok := ps.VideoMapVisible[id]; ok {
		delete(ps.VideoMapVisible, id)
	} else {
		ps.VideoMapVisible[id] = nil
	}
}
