// cmd/vice/keyup_los.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: a loss of separation (Sam, 15-12). The sim finds it and pauses
// (sim/keyup_separation.go); here the scope glides in to the two aircraft
// (stars/keyup_los.go) and a panel at the bottom says what happened, with
// "Rewind" (about two minutes back, still paused, so that the controller
// can look at the traffic first) and "Continue". It goes into the coach
// window and the debrief as a loss of separation.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/stars"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

var keyUpLOS struct {
	client    *client.ControlClient
	active    bool // the panel is up
	los       sim.KeyUpLOS
	rewinding bool
	err       string
	shownAt   time.Time
	// foldPause has the pause screen folded once, for the loss of
	// separation and after a rewind, so that the scope can be seen.
	foldPause bool
}

// keyUpLOSProcessEvents picks up a loss of separation from the sim.
func keyUpLOSProcessEvents(events []sim.Event, c *client.ControlClient, sc scope.Scope) {
	l := &keyUpLOS
	if c != l.client {
		l.client, l.active, l.rewinding, l.err = c, false, false, ""
	}
	if c == nil {
		return
	}
	for _, e := range events {
		if e.Type != sim.KeyUpLossOfSeparationEvent {
			continue
		}
		var los sim.KeyUpLOS
		if err := json.Unmarshal([]byte(e.WrittenText), &los); err != nil {
			continue
		}
		l.los, l.active, l.rewinding, l.err, l.shownAt = los, true, false, "", time.Now()
		l.foldPause = true

		// Centered between the two, with room around them.
		if sp, ok := sc.(*stars.Scope); ok && !los.Surface && len(e.WaypointInfo) == 2 {
			a, b := e.WaypointInfo[0], e.WaypointInfo[1]
			mid := math.Point2LL{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}
			sp.KeyUpFocusLOS(av.ADSBCallsign(los.A), av.ADSBCallsign(los.B), mid, max(5, los.Dist*2+3),
				fmt.Sprintf("%.1f NM  %s FT", los.Dist, keyUpFeet(los.Vert)))
		}

		if los.Title != "" { // the tower: a runway or the taxiways
			keyUpCoachAdd(fmt.Sprintf("%s and %s: %s. %s (%s)", los.A, los.B, strings.ToLower(los.Title[:1])+los.Title[1:], los.Detail, los.Rule))
			continue
		}

		// For the coach window and the debrief ("loss of separation").
		keyUpCoachAdd(fmt.Sprintf("%s and %s: loss of separation, %.1f NM and %s ft apart (%s, %s)",
			los.A, los.B, los.Dist, keyUpFeet(los.Vert), los.Required, los.Rule))
	}
}

// keyUpLOSShows reports whether the panel is about this aircraft; the ASDE-X
// and the tower cab circle it.
func keyUpLOSShows(cs av.ADSBCallsign) bool {
	l := &keyUpLOS
	return l.active && l.los.Title != "" && (string(cs) == l.los.A || string(cs) == l.los.B)
}

func keyUpFeet(ft float32) string {
	return fmt.Sprintf("%d", int(ft+50)/100*100)
}

// keyUpLOSPauseFold reports, once, that the pause screen should fold.
func keyUpLOSPauseFold() bool {
	if keyUpLOS.foldPause {
		keyUpLOS.foldPause = false
		return true
	}
	return false
}

// keyUpDrawLOS draws the panel.
func keyUpDrawLOS(c *client.ControlClient, sc scope.Scope) {
	l := &keyUpLOS
	if !l.active || c == nil {
		return
	}
	end := func() {
		l.active = false
		if sp, ok := sc.(*stars.Scope); ok {
			sp.KeyUpEndLOS()
		}
	}
	if !c.State.Paused && !l.rewinding && time.Since(l.shownAt) > 2*time.Second {
		end() // resumed with Ctrl+P: the same as Continue
		return
	}

	vp := imgui.MainViewport()
	pos, size := vp.WorkPos(), vp.WorkSize()
	const w = 560
	imgui.SetNextWindowPosV(imgui.Vec2{X: pos.X + size.X/2, Y: pos.Y + size.Y - 40}, imgui.CondAlways, imgui.Vec2{X: 0.5, Y: 1})
	imgui.SetNextWindowSize(imgui.Vec2{X: w, Y: 0})
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{X: 0.055, Y: 0.059, Z: 0.063, W: 0.96})
	imgui.PushStyleColorVec4(imgui.ColBorder, keyUpAlpha(keyUpBad, 0.6))
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 10)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 1)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 22, Y: 18})
	flags := imgui.WindowFlagsNoDecoration | imgui.WindowFlagsNoMove | imgui.WindowFlagsNoSavedSettings |
		imgui.WindowFlagsAlwaysAutoResize | imgui.WindowFlagsNoFocusOnAppearing
	imgui.BeginV("###keyuplos", nil, flags)

	gui.PushFont(keyUpBoldFont(20))
	imgui.TextColored(keyUpBad, util.Select(l.los.Title != "", l.los.Title, "Loss of separation"))
	gui.PopFont()
	gui.PushFont(keyUpFont(15))
	imgui.TextColored(keyUpText, fmt.Sprintf("%s and %s  ·  %s", l.los.A, l.los.B, l.los.When))
	imgui.Spacing()
	if l.los.Title != "" {
		imgui.PushTextWrapPosV(w - 24)
		imgui.PushStyleColorVec4(imgui.ColText, keyUpMuted)
		imgui.TextUnformatted(l.los.Detail)
		if l.los.Go != "" {
			imgui.TextUnformatted(l.los.Go + ".")
		}
		imgui.PopStyleColor()
		imgui.PopTextWrapPos()
	} else {
		imgui.TextColored(keyUpMuted, fmt.Sprintf("Required %s — they were %.1f NM and %s ft apart.",
			l.los.Required, l.los.Dist, keyUpFeet(l.los.Vert)))
	}
	imgui.TextColored(keyUpLabel, l.los.Kind+"  ·  "+l.los.Rule)
	imgui.Spacing()
	imgui.Spacing()

	rewindLabel := "Rewind"
	if l.los.RewindTo > 0 {
		rewindLabel = fmt.Sprintf("Rewind %s", keyUpMinSec(l.los.RewindTo))
	}
	switch {
	case l.rewinding:
		imgui.TextColored(keyUpMuted, "Rewinding...")
	case l.los.RewindTo > 0:
		if keyUpButton(rewindLabel, keyUpPrimary, 200, 44) {
			l.rewinding = true
			c.KeyUpRewind(func(back float32, err error) {
				l.rewinding = false
				if err != nil {
					l.err = err.Error()
					return
				}
				end()
				l.foldPause = true // paused: look at the traffic first
				keyUpCoachAmendLast(fmt.Sprintf(" (rewound %s)", keyUpMinSec(back)))
			})
		}
		imgui.SameLineV(0, 12)
	}
	if !l.rewinding {
		if keyUpButton("Continue", keyUpSecondary, 160, 44) {
			c.KeyUpLOSDone()
			end()
		}
	}
	if l.err != "" {
		imgui.TextColored(keyUpWarn, "Could not rewind: "+l.err)
	}
	gui.PopFont()
	imgui.End()
	imgui.PopStyleVarV(3)
	imgui.PopStyleColorV(2)
}

// keyUpMinSec is seconds as "2:00".
func keyUpMinSec(secs float32) string {
	s := int(secs + 0.5)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
