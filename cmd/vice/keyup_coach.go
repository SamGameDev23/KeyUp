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
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpCoachPrefix starts every coach hint the sim posts.
const keyUpCoachPrefix = "KeyUp coach: "

const keyUpCoachWindowTitle = "KeyUp Coach"

type keyUpCoachMessage struct {
	at   time.Time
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
		keyUpCoachMessages = append(keyUpCoachMessages, keyUpCoachMessage{at: time.Now(), text: text})
		if n := len(keyUpCoachMessages); n > 200 {
			keyUpCoachMessages = keyUpCoachMessages[n-200:]
		}
		keyUpCoachAutoScroll = true
	}
}

// keyUpCoachButton is the menu bar button that shows and hides the coach
// window.
func keyUpCoachButton(config *Config) {
	if imgui.Button(gui.Icons.InfoCircle) {
		config.KeyUpHideCoach = !config.KeyUpHideCoach
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip("Toggle KeyUp coach window")
	}
}

// keyUpDrawCoachWindow draws the coach window, if it is shown.
func keyUpDrawCoachWindow(config *Config, p platform.Platform) {
	if config.KeyUpHideCoach {
		return
	}
	show := true
	applyPinWindowClass(keyUpCoachWindowTitle, config, p)
	imgui.SetNextWindowSizeV(imgui.Vec2{X: 420, Y: 160}, imgui.CondFirstUseEver)
	imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: 250, Y: 80}, imgui.Vec2{X: 4096, Y: 4096})
	if font := config.MessagesWindow.font; font != nil {
		gui.PushFont(font)
		defer gui.PopFont()
	}
	imgui.BeginV(keyUpCoachWindowTitle, &show, 0)
	drawPinButton(keyUpCoachWindowTitle, config.UnpinnedWindows, p)
	if imgui.BeginChildStrV("##keyup_coach_scroll", imgui.Vec2{}, 0, 0) {
		if len(keyUpCoachMessages) == 0 {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.55, Y: 0.55, Z: 0.55, W: 1})
			imgui.TextUnformatted("No coach notes yet.")
			imgui.PopStyleColor()
		}
		for _, m := range keyUpCoachMessages {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.Vec4{X: 0.55, Y: 0.55, Z: 0.55, W: 1})
			imgui.TextUnformatted(m.at.Format("15:04:05"))
			imgui.PopStyleColor()
			imgui.SameLine()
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
	imgui.End()
	if !show {
		config.KeyUpHideCoach = true
	}
}
