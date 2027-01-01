// cmd/vice/keyup_coach.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp coach window: the coach's hints (sim/keyup_coach.go) in a
// window of their own rather than among the messages, so that they can
// be kept open while the messages window is closed. The pilots' questions
// about what a clearance left out stay where they are, in what the pilot
// says.

import (
	"strings"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpCoachPrefix starts every coach hint the sim posts.
const keyUpCoachPrefix = "KeyUp coach: "

const keyUpCoachWindowTitle = "KeyUp Coach"

type keyUpCoachMessage struct {
	text string
}

var (
	keyUpCoachMessages   []keyUpCoachMessage
	keyUpCoachClient     *client.ControlClient
	keyUpCoachAutoScroll bool
)

// keyUpIsCoachMessage reports whether a status message is a coach hint,
// which the coach window shows instead of the messages window.
func keyUpIsCoachMessage(text string) bool {
	return strings.HasPrefix(text, keyUpCoachPrefix)
}

// keyUpCoachProcessEvents collects the coach hints for the user's
// positions.
func keyUpCoachProcessEvents(events []sim.Event, c *client.ControlClient) {
	if c != keyUpCoachClient {
		// Another sim: start over.
		keyUpCoachClient, keyUpCoachMessages = c, nil
	}
	for _, event := range events {
		if event.Type != sim.StatusMessageEvent || !keyUpIsCoachMessage(event.WrittenText) {
			continue
		}
		if event.ToController != "" && !c.State.UserControlsPosition(event.ToController) &&
			!c.State.TCWIsPrivileged(c.State.UserTCW) {
			continue
		}
		text := strings.TrimPrefix(event.WrittenText, keyUpCoachPrefix)
		// The same hint twice in a row is shown once.
		if n := len(keyUpCoachMessages); n > 0 && keyUpCoachMessages[n-1].text == text {
			continue
		}
		keyUpCoachMessages = append(keyUpCoachMessages, keyUpCoachMessage{text: text})
		if n := len(keyUpCoachMessages); n > 200 {
			keyUpCoachMessages = keyUpCoachMessages[n-200:]
		}
		keyUpCoachAutoScroll = true
	}
}

// keyUpCoachAdd adds a line to the coach window that the client makes
// itself (a loss of separation, keyup_los.go).
func keyUpCoachAdd(text string) {
	keyUpCoachMessages = append(keyUpCoachMessages, keyUpCoachMessage{text: text})
	keyUpCoachAutoScroll = true
}

// keyUpCoachAmendLast adds to the last line of the coach window.
func keyUpCoachAmendLast(more string) {
	if n := len(keyUpCoachMessages); n > 0 {
		keyUpCoachMessages[n-1].text += more
	}
}

// keyUpDrawCoachWindow draws the coach window, if it is shown.
func keyUpDrawCoachWindow(config *Config, p platform.Platform) {
	if keyUpDocked(displayCoach) { // in a box
		gui.PushFont(keyUpWindowFont())
		if keyUpBeginDock(displayCoach) {
			keyUpDrawCoachNotes()
			keyUpEndDock()
		}
		gui.PopFont()
		return
	}
	if config.KeyUpHideCoach {
		return
	}
	show := true
	applyPinWindowClass(keyUpCoachWindowTitle, config, p)
	imgui.SetNextWindowSizeV(util.Select(keyUpCab != nil && keyUpCab.cabin, imgui.Vec2{X: 330, Y: 95}, imgui.Vec2{X: 420, Y: 160}), imgui.CondFirstUseEver)
	imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: 250, Y: 80}, imgui.Vec2{X: 4096, Y: 4096})
	keyUpApplyPendingSize(keyUpCoachWindowTitle)
	keyUpCabWindowPos(14, 160)
	keyUpPlaceSmall(displayCoach)
	if font := keyUpWindowFont(); font != nil {
		gui.PushFont(font)
		defer gui.PopFont()
	}
	imgui.BeginV(keyUpCoachWindowTitle, &show, 0)
	drawPinButton(keyUpCoachWindowTitle, config.UnpinnedWindows, p)
	keyUpDrawCoachNotes()
	imgui.End()
	if !show {
		config.KeyUpHideCoach = true
	}
}

// keyUpDrawCoachNotes draws the hints, in the window or in a box.
func keyUpDrawCoachNotes() {
	if imgui.BeginChildStrV("##keyup_coach_scroll", imgui.Vec2{}, 0, 0) {
		if len(keyUpCoachMessages) == 0 {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.55, Y: 0.55, Z: 0.55, W: 1})
			imgui.TextUnformatted("No coach notes yet.")
			imgui.PopStyleColor()
		}
		for i, m := range keyUpCoachMessages {
			if i > 0 {
				// A line between the hints, so that each is seen apart.
				imgui.Separator()
			}
			imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.98, Y: 0.80, Z: 0.30, W: 1})
			imgui.PushTextWrapPos()
			imgui.TextUnformatted(m.text)
			imgui.PopTextWrapPos()
			imgui.PopStyleColor()
		}
		if keyUpCoachAutoScroll {
			imgui.SetScrollHereYV(1.0)
			keyUpCoachAutoScroll = false
		}
	}
	imgui.EndChild()
}
