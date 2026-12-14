// cmd/vice/keyboard.go
// Copyright(c) vice contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the keys page of the settings menu (Sam, 14-12). It lists KeyUp's
// own keys and the STARS keys KeyUp uses; vice's typed aircraft commands
// (typing instead of speaking) are not supported in KeyUp and not listed.

import (
	"github.com/mmp/vice/platform"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpKeys are KeyUp's own keys.
var keyUpKeys = [][2]string{
	{"Ctrl+P", "Pause and resume the simulation"},
	{"Ctrl+F", "Fast forward 15 seconds"},
	{"Alt+Enter", "Full screen on and off"},
	{"Ctrl+L", "Controller list"},
	{"Ctrl+T", "Top-down mode (the tower's view of departures on the ground)"},
	{"Ctrl+M", "MVA map on and off"},
	{"Ctrl+F8", "DCB on and off"},
	{"Ctrl+F9", "Range ring spacing"},
	{"Ctrl+click a target", "Flight plan window"},
	{"Ctrl+Shift+click a target", "Start a track (in top-down mode)"},
	{"Delete, then click a target", "Delete the aircraft"},
}

// keyUpSTARSKeys are the STARS keyboard commands KeyUp uses; @ is a click
// on the target.
var keyUpSTARSKeys = [][2]string{
	{"@", "Accept an inbound handoff; once a handoff you made is accepted, transfer control"},
	{"F3 @", "Start a track on an untracked aircraft"},
	{"<id> @", "Hand off to the controller <id>"},
	{"<id>* @", "Point out to the controller <id>"},
	{". @", "Clear the scratchpad"},
	{"F7 Y <scr> @", "Set the scratchpad (3 characters)"},
	{"+<alt> @", "Set the temporary altitude (3 digits, e.g. +040)"},
}

// keyUpDrawKeysPage draws the keys page.
func keyUpDrawKeysPage(config *Config) {
	table := func(id string, rows [][2]string) {
		if imgui.BeginTableV(id, 2, imgui.TableFlagsRowBg|imgui.TableFlagsSizingStretchProp, imgui.Vec2{}, 0) {
			imgui.TableSetupColumnV("Key", imgui.TableColumnFlagsWidthFixed, 230, 0)
			imgui.TableSetupColumn("What it does")
			for _, r := range rows {
				imgui.TableNextRow()
				imgui.TableNextColumn()
				imgui.TextColored(imgui.Vec4{X: 0.31, Y: 0.82, Z: 0.88, W: 1}, r[0])
				imgui.TableNextColumn()
				imgui.PushTextWrapPos()
				imgui.TextUnformatted(r[1])
				imgui.PopTextWrapPos()
			}
			imgui.EndTable()
		}
	}

	keyUpSpacedLabel("Push-to-talk", keyUpLabel)
	ptt, land := "none", "none"
	if config.UserPTTKey != imgui.KeyNone {
		ptt = platform.GetImGuiKeyName(config.UserPTTKey)
	}
	if config.KeyUpLandlineKey != imgui.KeyNone {
		land = platform.GetImGuiKeyName(config.KeyUpLandlineKey)
	}
	table("##keyuppttkeys", [][2]string{
		{ptt, "Talk to pilots (hold)"},
		{land, "Talk on the landline to tower and center (hold)"},
	})
	imgui.TextColored(keyUpMuted, "Change these under Push-to-talk & mic.")
	imgui.Spacing()
	imgui.Spacing()

	keyUpSpacedLabel("KeyUp", keyUpLabel)
	table("##keyupkeys", keyUpKeys)
	imgui.Spacing()
	imgui.Spacing()

	keyUpSpacedLabel("STARS", keyUpLabel)
	table("##keyupstarskeys", keyUpSTARSKeys)
}
