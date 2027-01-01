// cmd/vice/keyup_pause.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp pause screen (Sam, 14-12, design "Pauzescherm v2"): while the
// sim is paused, a see-through screen over the scope with PAUSED large on
// the left, Resume / New simulation / End session under it, and this
// session's numbers on the right. In the corners: Settings at the top left,
// the fold button at the top right (it folds the screen up out of sight and
// stays there, its arrow turned down, with a PAUSED tag beside it), the
// windows to show at the bottom left, and Scenario briefing and Launch
// control at the bottom right. Speech stops when the sim pauses
// (client/transmissions.go).

import (
	"fmt"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/util"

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
	// A friend's menu is another one: the clock is the host's.
	paused := c != nil && c.Connected() && c.State.Paused && !keyUpGuest(mgr) && !keyUpMulti.open && !keyUpArrange.shown
	if !paused {
		ps.folded, ps.shown = false, 0
		return
	}
	// Folded for a loss of separation and after a rewind, so that the
	// traffic can be seen (keyup_los.go).
	if keyUpLOSPauseFold() {
		ps.folded = true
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

	if ps.shown > 0 {
		bg := imgui.Vec4{X: 0.055, Y: 0.059, Z: 0.063, W: 0.93}
		// The window itself never reaches above the work area: it grows down
		// from the top and its contents are shifted up by what is not shown
		// yet.
		dy := -(1 - ease) * size.Y
		imgui.SetNextWindowPos(pos)
		imgui.SetNextWindowSize(imgui.Vec2{X: size.X, Y: max(1, ease*size.Y)})
		imgui.PushStyleColorVec4(imgui.ColWindowBg, bg)
		imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
		imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
		imgui.BeginV("##keyuppause", nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|
			imgui.WindowFlagsNoSavedSettings|imgui.WindowFlagsNoNav|imgui.WindowFlagsNoScrollWithMouse|
			imgui.WindowFlagsNoBringToFrontOnFocus)
		// In front of the windows (those turned on here stay behind it until
		// the sim goes on), except the ones opened from it: Settings, the
		// scenario briefing and launch control.
		imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
		for _, name := range []string{"Settings###keyupsettings", "###ScenarioInfo", "Launch Control"} {
			if w := imgui.InternalFindWindowByName(name); w != nil && w.CData != nil {
				imgui.InternalBringWindowToDisplayFront(w)
			}
		}

		card := float32(340)
		left := size.X * 0.09
		colW := size.X - 2*left - card - 80
		top := size.Y*0.5 - 150 + dy

		// PAUSED, its label and line.
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top})
		dl := imgui.WindowDrawList()
		cur := imgui.CursorScreenPos()
		dl.AddRectFilled(imgui.Vec2{X: cur.X, Y: cur.Y + 7}, imgui.Vec2{X: cur.X + 40, Y: cur.Y + 9}, keyUpU32(keyUpAccent))
		imgui.SetCursorPos(imgui.Vec2{X: left + 52, Y: top})
		keyUpSpacedLabel("Simulation paused", keyUpAccent)

		imgui.SetCursorPos(imgui.Vec2{X: left - 6, Y: top + 24})
		gui.PushFont(keyUpBoldFont(120))
		imgui.TextUnformatted("PAUSED")
		bigH := imgui.ItemRectSize().Y
		gui.PopFont()

		gui.PushFont(keyUpFont(18))
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top + 30 + bigH})
		imgui.PushTextWrapPosV(left + min(colW, 560))
		imgui.TextColored(keyUpMuted, "Traffic, pilots and the landline are on hold. Press Ctrl+P or Resume to go on.")
		imgui.PopTextWrapPos()
		gui.PopFont()

		// The buttons.
		shared := keyUpShared(mgr)
		bw := float32(200)
		n := float32(util.Select(shared, 4, 3))
		bw = min(bw, max((colW-12*(n-1))/n, 150))
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: top + 30 + bigH + 64})
		gui.PushFont(keyUpBoldFont(17))
		if keyUpButton(gui.Icons.PlayCircle+"  Resume", keyUpPrimary, bw, 52) {
			c.ToggleSimPause()
		}
		gui.PopFont()
		gui.PushFont(keyUpFont(16))
		if shared {
			imgui.SameLineV(0, 12)
			if keyUpButton("Positions", keyUpSecondary, bw, 52) {
				keyUpMulti.open = true
			}
		}
		imgui.SameLineV(0, 12)
		if keyUpButton("New simulation", keyUpSecondary, bw, 52) {
			uiShowConnectDialog(mgr, true, config, p, lg)
		}
		imgui.SameLineV(0, 12)
		if keyUpButton(util.Select(shared, "End game", "End session"), keyUpDanger, bw, 52) {
			keyUpEndSession(mgr, c, config, p, lg)
		}
		gui.PopFont()

		// This session.
		imgui.SetCursorPos(imgui.Vec2{X: size.X - left - card, Y: top + 10})
		keyUpRowsCard("##keyupsession", "This session", keyUpPauseRows(c), card)

		// Top left: Settings and Arrange screens (Sam, 1-1: not in the row).
		gui.PushFont(keyUpFont(15))
		imgui.SetCursorPos(imgui.Vec2{X: 20, Y: 20 + dy})
		roomy := func(s string) float32 { return imgui.CalcTextSize(s).X + 32 }
		if s := gui.Icons.Cog + "  Settings"; keyUpButton(s, keyUpSecondary, roomy(s), 44) {
			ui.showSettings = true
		}
		if keyUpCab != nil && keyUpCab.client == c {
			imgui.SameLineV(0, 10)
			if s := gui.Icons.ExpandAlt + "  Arrange screens"; keyUpButton(s, keyUpSecondary, roomy(s), 44) {
				keyUpArrange.open(keyUpCab, false)
			}
		}

		// Bottom left: the windows to show.
		imgui.SetCursorPos(imgui.Vec2{X: 20, Y: size.Y - 20 - 34 - 26 + dy})
		keyUpSpacedLabel("Windows", keyUpLabel)
		imgui.SetCursorPos(imgui.Vec2{X: 20, Y: size.Y - 20 - 34 + dy})
		coach := !config.KeyUpHideCoach
		for i, w := range []struct {
			label string
			on    *bool
		}{
			{"Messages", &ui.showMessages},
			{"Coach", &coach},
			{"Controllers", &config.KeyUpShowControllers},
			{"Flight strips", &ui.showFlightStrips},
		} {
			if w.on == &ui.showFlightStrips && keyUpCabActive(c) {
				continue // the tower has none yet
			}
			if i > 0 {
				imgui.SameLineV(0, 8)
			}
			if keyUpDocked(w.label) {
				keyUpChip(w.label, true)
				if imgui.IsItemHovered() {
					imgui.SetTooltip("In a box: change it in Arrange screens.")
				}
			} else if keyUpChip(w.label, *w.on) {
				*w.on = !*w.on
			}
		}
		config.KeyUpHideCoach = !coach

		// Bottom right: the scenario briefing and launch control.
		bw = imgui.CalcTextSize("Scenario briefing").X + 32
		lw := imgui.CalcTextSize("Launch control").X + 32
		imgui.SetCursorPos(imgui.Vec2{X: size.X - 20 - lw - 10 - bw, Y: size.Y - 20 - 38 + dy})
		// On and off (Sam, 14-12: a second click left them open).
		if keyUpChipButton("Scenario briefing", ui.showScenarioInfo, bw) {
			ui.showScenarioInfo = !ui.showScenarioInfo
		}
		imgui.SameLineV(0, 10)
		if keyUpChipButton("Launch control", ui.showLaunchControl, lw) {
			ui.showLaunchControl = !ui.showLaunchControl
		}
		gui.PopFont()

		imgui.End()
		imgui.PopStyleVarV(2)
		imgui.PopStyleColor()
	}

	// The fold button, top right, with PAUSED beside it while folded.
	imgui.SetNextWindowPosV(imgui.Vec2{X: pos.X + size.X - 20, Y: pos.Y + 20}, imgui.CondAlways, imgui.Vec2{X: 1, Y: 0})
	// Folded, on a solid panel, so that it stands out from the scope's
	// green text under it (Sam, 14-12).
	foldBg := imgui.Vec4{}
	if ps.folded {
		foldBg = imgui.Vec4{X: 0.055, Y: 0.065, Z: 0.085, W: 0.97}
	}
	imgui.PushStyleColorVec4(imgui.ColWindowBg, foldBg)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 10)
	imgui.BeginV("##keyuppausefold", nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|
		imgui.WindowFlagsNoSavedSettings|imgui.WindowFlagsAlwaysAutoResize|imgui.WindowFlagsNoFocusOnAppearing|
		imgui.WindowFlagsNoNav)
	// Kept in front of the pause screen every frame: when that screen comes
	// back down, or is clicked, it could otherwise end up behind it.
	imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	gui.PushFont(keyUpFont(16))
	if ps.folded {
		imgui.PushStyleColorVec4(imgui.ColButton, keyUpAlpha(keyUpAccent, 0.32))
		imgui.PushStyleColorVec4(imgui.ColButtonHovered, keyUpAlpha(keyUpAccent, 0.32))
		imgui.PushStyleColorVec4(imgui.ColButtonActive, keyUpAlpha(keyUpAccent, 0.32))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.93, Y: 0.96, Z: 1, W: 1})
		imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 6)
		imgui.ButtonV(gui.Icons.PauseCircle+" PAUSED", imgui.Vec2{Y: 44})
		imgui.PopStyleVar()
		imgui.PopStyleColorV(4)
		imgui.SameLineV(0, 8)
	}
	arrow := gui.Icons.ArrowUp
	tip := "Fold the pause screen away"
	if ps.folded {
		arrow, tip = gui.Icons.ArrowDown, "Show the pause screen"
	}
	if keyUpButton(arrow+"##keyupfold", keyUpSecondary, 44, 44) {
		ps.folded = !ps.folded
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip(tip)
	}
	gui.PopFont()
	imgui.End()
	imgui.PopStyleVar()
	imgui.PopStyleColor()
}

// keyUpChip is a round on/off button, as for the windows on the pause
// screen.
func keyUpChip(label string, on bool) bool {
	bg, border, text := imgui.Vec4{}, keyUpEdge, keyUpMuted
	if on {
		bg, border, text = keyUpAlpha(keyUpAccent, 0.18), keyUpAccent, imgui.Vec4{X: 0.812, Y: 0.886, Z: 0.98, W: 1}
	}
	imgui.PushStyleColorVec4(imgui.ColButton, bg)
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, keyUpAlpha(keyUpAccent, 0.28))
	imgui.PushStyleColorVec4(imgui.ColButtonActive, keyUpAlpha(keyUpAccent, 0.28))
	imgui.PushStyleColorVec4(imgui.ColText, text)
	imgui.PushStyleColorVec4(imgui.ColBorder, border)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 17)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 1)
	pressed := imgui.ButtonV(label, imgui.Vec2{X: imgui.CalcTextSize(label).X + 28, Y: 34})
	imgui.PopStyleVarV(2)
	imgui.PopStyleColorV(5)
	return pressed
}

// keyUpChipButton is a square on/off button for the pause screen's bottom
// right: quiet while off, blue while its window is open.
func keyUpChipButton(label string, on bool, width float32) bool {
	if !on {
		return keyUpButton(label, keyUpQuiet, width, 38)
	}
	imgui.PushStyleColorVec4(imgui.ColButton, keyUpAlpha(keyUpAccent, 0.18))
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, keyUpAlpha(keyUpAccent, 0.28))
	imgui.PushStyleColorVec4(imgui.ColButtonActive, keyUpAlpha(keyUpAccent, 0.28))
	imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.812, Y: 0.886, Z: 0.98, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, keyUpAccent)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 6)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 1)
	pressed := imgui.ButtonV(label, imgui.Vec2{X: width, Y: 38})
	imgui.PopStyleVarV(2)
	imgui.PopStyleColorV(5)
	return pressed
}

// keyUpPauseRows are the session's numbers for the pause screen.
func keyUpPauseRows(c *client.ControlClient) []keyUpRow {
	now := c.State.SimTime.Time()
	rows := []keyUpRow{
		{label: "Scenario", value: c.State.ScenarioName},
		{label: "Sim time", value: now.UTC().Format("1504") + "z"},
	}
	if start := c.SessionStats.SignOnTime; !start.IsZero() && now.After(start) {
		rows = append(rows, keyUpRow{label: "Running for", value: keyUpDuration(now.Sub(start).Round(time.Minute))})
	}
	if cab := c.State.KeyUpCab; cab != nil {
		return append(rows, keyUpRow{label: "Landings", value: fmt.Sprint(cab.Counts.Landed)},
			keyUpRow{label: "Departures", value: fmt.Sprint(cab.Counts.Departed)},
			keyUpRow{label: "Go-arounds", value: fmt.Sprint(cab.Counts.GoArounds)},
			keyUpRow{label: "Coach hints", value: fmt.Sprint(len(keyUpCoachMessages)),
				color: util2(len(keyUpCoachMessages) > 0, keyUpWarn, keyUpText)})
	}
	mine := 0
	for _, trk := range c.State.Tracks {
		if trk.FlightPlan != nil && c.State.UserControlsPosition(trk.FlightPlan.TrackingController) {
			mine++
		}
	}
	rows = append(rows, keyUpRow{label: "Your aircraft", value: fmt.Sprint(mine)})
	n := len(keyUpCoachMessages)
	rows = append(rows, keyUpRow{label: "Coach hints", value: fmt.Sprint(n), color: util2(n > 0, keyUpWarn, keyUpText)})
	return rows
}
