// stars/keyup_los.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// KeyUp: a loss of separation on the scope (Sam, 15-12; the sim finds it,
// sim/keyup_separation.go). The scope glides in to the two aircraft, rings
// them, and draws a line between them with how far apart they are; when
// the controller goes on or rewinds, it glides back to where it was.

import (
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/util"
)

// keyUpLOSGlide is how long the glide in takes: slow enough to see it
// coming (Sam, 15-12). Back out is quicker.
const (
	keyUpLOSGlide     = 2500 * time.Millisecond
	keyUpLOSGlideBack = 1200 * time.Millisecond
)

type keyUpLOSView struct {
	active bool
	a, b   av.ADSBCallsign
	label  string

	// The view the controller had, to go back to.
	savedCenter    math.Point2LL
	savedUseCenter bool
	savedRange     float32
	saved          bool

	// The glide: from where to where, since when.
	fromCenter, toCenter math.Point2LL
	fromRange, toRange   float32
	start                time.Time
	gliding, restoring   bool
}

// KeyUpFocusLOS glides the scope in to the two aircraft of a loss of
// separation, centered between them.
func (sp *Scope) KeyUpFocusLOS(a, b av.ADSBCallsign, center math.Point2LL, rangeNM float32, label string) {
	if sp.prefSet == nil {
		return
	}
	ps := sp.currentPrefs()
	v := &sp.keyUpLOS
	if !v.saved {
		v.savedCenter, v.savedUseCenter, v.savedRange = ps.UserCenter, ps.UseUserCenter, float32(ps.Range)
		v.saved = true
	}
	v.active, v.a, v.b, v.label = true, a, b, label
	v.fromCenter = sp.keyUpCurrentCenter()
	v.fromRange = float32(ps.Range)
	v.toCenter, v.toRange = center, rangeNM
	v.start, v.gliding, v.restoring = time.Now(), true, false
}

// KeyUpEndLOS takes the marks away and glides back to the controller's own
// view.
func (sp *Scope) KeyUpEndLOS() {
	v := &sp.keyUpLOS
	if !v.saved || sp.prefSet == nil {
		v.active = false
		return
	}
	ps := sp.currentPrefs()
	v.active = false
	v.fromCenter, v.fromRange = sp.keyUpCurrentCenter(), float32(ps.Range)
	v.toCenter, v.toRange = v.savedCenter, v.savedRange
	if !v.savedUseCenter {
		v.toCenter = ps.DefaultCenter
	}
	v.start, v.gliding, v.restoring = time.Now(), true, true
}

func (sp *Scope) keyUpCurrentCenter() math.Point2LL {
	ps := sp.currentPrefs()
	if ps.UseUserCenter {
		return ps.UserCenter
	}
	return ps.DefaultCenter
}

// keyUpLOSGlideStep moves the view along the glide; called each frame
// before the scope is drawn.
func (sp *Scope) keyUpLOSGlideStep() {
	v := &sp.keyUpLOS
	if !v.gliding || sp.prefSet == nil {
		return
	}
	ps := sp.currentPrefs()
	glide := util.Select(v.restoring, keyUpLOSGlideBack, keyUpLOSGlide)
	t := min(float32(time.Since(v.start))/float32(glide), 1)
	// Ease in and out: it starts slowly, as if the camera finds them.
	e := t * t * (3 - 2*t)
	e = e * e * (3 - 2*e)
	ps.UserCenter = math.Point2LL{
		v.fromCenter[0] + (v.toCenter[0]-v.fromCenter[0])*e,
		v.fromCenter[1] + (v.toCenter[1]-v.fromCenter[1])*e,
	}
	ps.UseUserCenter = true
	ps.Range = v.fromRange + (v.toRange-v.fromRange)*e
	if t >= 1 {
		v.gliding = false
		if v.restoring {
			ps.UserCenter, ps.UseUserCenter, ps.Range = v.savedCenter, v.savedUseCenter, v.savedRange
			v.saved, v.restoring = false, false
		}
	}
}

// keyUpDrawLOS rings the two aircraft and draws the line between them.
func (sp *Scope) keyUpDrawLOS(ctx *scope.Context, transforms scope.Transformations, cb *renderer.CommandBuffer) {
	v := &sp.keyUpLOS
	if !v.active {
		return
	}
	ta, okA := ctx.GetTrackByCallsign(v.a)
	tb, okB := ctx.GetTrackByCallsign(v.b)
	if !okA || !okB {
		return
	}
	pa := transforms.WindowFromLatLongP(ta.Location)
	pb := transforms.WindowFromLatLongP(tb.Location)

	ld := renderer.GetLinesDrawBuilder()
	defer renderer.ReturnLinesDrawBuilder(ld)
	td := renderer.GetTextDrawBuilder()
	defer renderer.ReturnTextDrawBuilder(td)

	// Rings that pulse slowly.
	pulse := float32(time.Since(v.start).Seconds())
	r := 18 + 4*math.Sin(pulse*3)
	ld.AddCircle(pa, r, 32)
	ld.AddCircle(pb, r, 32)
	ld.AddCircle(pa, r+5, 32)
	ld.AddCircle(pb, r+5, 32)
	ld.AddDashedLine(pa, pb, 6, 10)

	// The distance in a dark box under the pair, clear of the targets,
	// their rings and (most often above them) their datablocks (Sam,
	// 15-12: on the line it ran through the callsigns).
	ps := sp.currentPrefs()
	font := sp.systemFont(ctx, ps.CharSize.Datablocks)
	red := renderer.RGB{R: 1, G: 0.35, B: 0.3}
	style := renderer.TextStyle{Font: font, Color: red}
	ext := font.LayoutBounds(v.label, style.LineSpacing)
	tw, th := ext.Width(), ext.Height()
	low := min(pa[1], pb[1]) - r - 14 // window y goes up
	x := (pa[0]+pb[0])/2 - tw/2
	const pad = 5
	box := [4][2]float32{
		{x - pad, low + pad}, {x + tw + pad, low + pad},
		{x + tw + pad, low - th - pad}, {x - pad, low - th - pad},
	}
	trid := renderer.GetTrianglesDrawBuilder()
	defer renderer.ReturnTrianglesDrawBuilder(trid)
	trid.AddQuad(box[0], box[1], box[2], box[3])
	ld.AddLineLoop(box[:])
	td.AddText(v.label, [2]float32{x, low}, style)

	transforms.LoadWindowViewingMatrices(cb)
	cb.SetRGB(renderer.RGB{R: 0.04, G: 0.02, B: 0.02})
	trid.GenerateCommands(cb)
	cb.SetRGB(red)
	cb.LineWidth(2, ctx.DPIScale)
	ld.GenerateCommands(cb)
	cb.LineWidth(1, ctx.DPIScale)
	td.GenerateCommands(cb)
}
