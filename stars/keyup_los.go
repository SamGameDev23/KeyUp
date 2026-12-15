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
)

const keyUpLOSGlide = time.Second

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
	t := min(float32(time.Since(v.start))/float32(keyUpLOSGlide), 1)
	e := 1 - (1-t)*(1-t)*(1-t) // ease out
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

	ps := sp.currentPrefs()
	style := renderer.TextStyle{Font: sp.systemFont(ctx, ps.CharSize.Datablocks), Color: renderer.RGB{R: 1, G: 0.35, B: 0.3}}
	mid := math.Add2f(math.Scale2f(math.Add2f(pa, pb), 0.5), [2]float32{12, -12})
	td.AddText(v.label, mid, style)

	transforms.LoadWindowViewingMatrices(cb)
	cb.SetRGB(renderer.RGB{R: 1, G: 0.35, B: 0.3})
	cb.LineWidth(2, ctx.DPIScale)
	ld.GenerateCommands(cb)
	cb.LineWidth(1, ctx.DPIScale)
	td.GenerateCommands(cb)
}
