// cmd/vice/keyup_pause.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp pause screen (Sam, 14-12, design "variant B" in vice's own
// colors): while the sim is paused, a see-through screen over the scope
// with PAUSED large on the left, Resume / New simulation / Home under it
// (Home does nothing yet), and this session's numbers on the right. A
// button at the top right folds it up out of sight; it stays there, its
// arrow turned down, with a PAUSED tag beside it, and brings the screen
// back down from the top. Speech stops when the sim pauses
// (client/transmissions.go).

import (
	"fmt"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"

	"github.com/AllenDang/cimgui-go/imgui"
)

var keyUpPause struct {
	folded bool
	// shown is how far the screen is down, 0 (out of sight) to 1.
	shown float32
}

func keyUpDrawPauseScreen(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform,
	lg *log.Logger) {
	ps := &keyUpPause
	paused := c != nil && c.Connected() && c.State.Paused
	if !paused {
		ps.folded, ps.shown = false, 0
		return
	}

	// Slide toward where it should be, in about a third of a second.
	target := float32(1)
	if ps.folded {
		target = 0
	}
	step := imgui.CurrentIO().DeltaTime() / 0.3
	if ps.shown < target {
		ps.shown = min(target, ps.shown+step)
	} else if ps.shown > target {
		ps.shown = max(target, ps.shown-step)
	}
	ease := 1 - (1-ps.shown)*(1-ps.shown)*(1-ps.shown)

	vp := imgui.MainViewport()
	pos, size := vp.WorkPos(), vp.WorkSize()
	accent := *imgui.StyleColorVec4(imgui.ColCheckMark)
	muted := imgui.Vec4{X: 0.62, Y: 0.66, Z: 0.70, W: 1}

	if ps.shown > 0 {
		bg := *imgui.StyleColorVec4(imgui.ColWindowBg)
		bg.W = 0.86
		// The window itself never reaches above the work area, so it cannot
		// cover the menu bar while it slides: it grows down from the top
		// and its contents are shifted up by what is not shown yet.
		dy := -(1 - ease) * size.Y
		imgui.SetNextWindowPos(pos)
		imgui.SetNextWindowSize(imgui.Vec2{X: size.X, Y: max(1, ease*size.Y)})
		imgui.PushStyleColorVec4(imgui.ColWindowBg, bg)
		imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
		imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
		imgui.BeginV("##keyuppause", nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|
			imgui.WindowFlagsNoSavedSettings|imgui.WindowFlagsNoNav|imgui.WindowFlagsNoScrollWithMouse)

		big := gui.GetFont(gui.Fonts.RobotoRegular, 96)
		body := gui.GetFont(gui.Fonts.RobotoRegular, 16)
		label := gui.GetFont(gui.Fonts.RobotoRegular, 13)
		button := gui.GetFont(gui.Fonts.RobotoRegular, 17)
		card := float32(340)
		left := size.X * 0.09
		colW := size.X - 2*left - card - 80
		top := size.Y*0.5 - 150 + dy

		// PAUSED, its label and line.
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top})
		dl := imgui.WindowDrawList()
		cur := imgui.CursorScreenPos()
		dl.AddRectFilled(imgui.Vec2{X: cur.X, Y: cur.Y + 8}, imgui.Vec2{X: cur.X + 36, Y: cur.Y + 10},
			imgui.ColorConvertFloat4ToU32(accent))
		imgui.SetCursorPos(imgui.Vec2{X: left + 48, Y: top})
		gui.PushFont(label)
		imgui.TextColored(accent, "S I M U L A T I O N   P A U S E D")
		gui.PopFont()

		imgui.SetCursorPos(imgui.Vec2{X: left - 4, Y: top + 26})
		gui.PushFont(big)
		cur = imgui.CursorScreenPos()
		white := imgui.ColorConvertFloat4ToU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 1})
		// Drawn twice, a pixel apart: bold.
		dl.AddTextVec2(imgui.Vec2{X: cur.X + 1.5, Y: cur.Y}, white, "PAUSED")
		imgui.TextUnformatted("PAUSED")
		bigH := imgui.ItemRectSize().Y
		gui.PopFont()

		gui.PushFont(body)
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top + 34 + bigH})
		imgui.PushTextWrapPosV(left + min(colW, 560))
		imgui.TextColored(muted, "Traffic, pilots and the landline are on hold. Nothing moves until you resume.")
		imgui.PopTextWrapPos()
		gui.PopFont()

		// The buttons.
		gui.PushFont(button)
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top + 34 + bigH + 64})
		imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 22, Y: 14})
		imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 6)
		imgui.PushStyleColorVec4(imgui.ColButton, *imgui.StyleColorVec4(imgui.ColButtonActive))
		if imgui.Button(gui.Icons.PlayCircle + "  Resume") {
			c.ToggleSimPause()
		}
		imgui.PopStyleColor()
		imgui.SameLineV(0, 12)
		if imgui.Button(gui.Icons.Redo + "  New simulation") {
			uiShowConnectDialog(mgr, true, config, p, lg)
		}
		imgui.SameLineV(0, 12)
		imgui.BeginDisabled()
		imgui.Button(gui.Icons.Home + "  Home")
		imgui.EndDisabled()
		if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
			imgui.SetTooltip("Coming later")
		}
		imgui.PopStyleVarV(2)
		gui.PopFont()

		// This session.
		imgui.SetCursorPos(imgui.Vec2{X: size.X - left - card, Y: top + 10})
		imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0, Y: 0, Z: 0, W: 0.35})
		imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 8)
		gui.PushFont(body)
		rows := keyUpPauseRows(c)
		rowH := imgui.TextLineHeightWithSpacing() + 12
		imgui.BeginChildStrV("##keyupsession", imgui.Vec2{X: card, Y: 52 + rowH*float32(len(rows))},
			imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
		imgui.SetCursorPos(imgui.Vec2{X: 20, Y: 18})
		gui.PushFont(label)
		imgui.TextColored(muted, "T H I S   S E S S I O N")
		gui.PopFont()
		y := float32(52)
		for _, r := range rows {
			cdl := imgui.WindowDrawList()
			wp := imgui.WindowPos()
			cdl.AddLine(imgui.Vec2{X: wp.X + 1, Y: wp.Y + y - 6}, imgui.Vec2{X: wp.X + card - 1, Y: wp.Y + y - 6},
				imgui.ColorConvertFloat4ToU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.08}))
			imgui.SetCursorPos(imgui.Vec2{X: 20, Y: y})
			imgui.TextColored(muted, r[0])
			w := imgui.CalcTextSize(r[1]).X
			imgui.SetCursorPos(imgui.Vec2{X: card - 20 - w, Y: y})
			imgui.TextUnformatted(r[1])
			y += rowH
		}
		imgui.EndChild()
		gui.PopFont()
		imgui.PopStyleVar()
		imgui.PopStyleColor()

		imgui.End()
		imgui.PopStyleVarV(2)
		imgui.PopStyleColor()
	}

	// The fold button, top right, with PAUSED beside it while folded.
	imgui.SetNextWindowPosV(imgui.Vec2{X: pos.X + size.X - 16, Y: pos.Y + 16}, imgui.CondAlways, imgui.Vec2{X: 1, Y: 0})
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{})
	imgui.BeginV("##keyuppausefold", nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|
		imgui.WindowFlagsNoSavedSettings|imgui.WindowFlagsAlwaysAutoResize|imgui.WindowFlagsNoFocusOnAppearing|
		imgui.WindowFlagsNoNav)
	// Kept in front of the pause screen every frame: when that screen comes
	// back down, or is clicked, imgui brings it to the front, and the button
	// ended up behind it where it could not be clicked.
	imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	gui.PushFont(gui.GetFont(gui.Fonts.RobotoRegular, 16))
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 14, Y: 10})
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 6)
	if ps.folded {
		imgui.PushStyleColorVec4(imgui.ColButton, imgui.Vec4{X: accent.X, Y: accent.Y, Z: accent.Z, W: 0.18})
		imgui.PushStyleColorVec4(imgui.ColButtonHovered, imgui.Vec4{X: accent.X, Y: accent.Y, Z: accent.Z, W: 0.18})
		imgui.PushStyleColorVec4(imgui.ColButtonActive, imgui.Vec4{X: accent.X, Y: accent.Y, Z: accent.Z, W: 0.18})
		imgui.PushStyleColorVec4(imgui.ColText, accent)
		imgui.Button(gui.Icons.PauseCircle + " PAUSED")
		imgui.PopStyleColorV(4)
		imgui.SameLineV(0, 8)
	}
	arrow := gui.Icons.ArrowUp
	tip := "Fold the pause screen away"
	if ps.folded {
		arrow, tip = gui.Icons.ArrowDown, "Show the pause screen"
	}
	if imgui.Button(arrow + "##keyupfold") {
		ps.folded = !ps.folded
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip(tip)
	}
	imgui.PopStyleVarV(2)
	gui.PopFont()
	imgui.End()
	imgui.PopStyleColor()
}

// keyUpPauseRows are the session's numbers for the pause screen.
func keyUpPauseRows(c *client.ControlClient) [][2]string {
	now := c.State.SimTime.Time()
	rows := [][2]string{
		{"Scenario", c.State.ScenarioName},
		{"Sim time", now.UTC().Format("1504") + "z"},
	}
	if start := c.SessionStats.SignOnTime; !start.IsZero() && now.After(start) {
		d := now.Sub(start).Round(time.Minute)
		rows = append(rows, [2]string{"Running for", fmt.Sprintf("%d:%02d", int(d.Hours()), int(d.Minutes())%60)})
	}
	mine := 0
	for _, trk := range c.State.Tracks {
		if trk.FlightPlan != nil && c.State.UserControlsPosition(trk.FlightPlan.TrackingController) {
			mine++
		}
	}
	rows = append(rows, [2]string{"Your aircraft", fmt.Sprint(mine)})
	rows = append(rows, [2]string{"Coach hints", fmt.Sprint(len(keyUpCoachMessages))})
	return rows
}
