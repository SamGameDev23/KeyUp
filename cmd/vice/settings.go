// cmd/vice/settings.go
// Copyright(c) vice contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

import (
	_ "embed"
	"fmt"
	gomath "math"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/platform/audio"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/speech/tts"
	"github.com/mmp/vice/util"
)

// uiAudioInputDevices returns the available microphones, re-enumerating them
// no more than once a second: SDL may redetect the audio hardware for each
// query, but a device that is turned on while the menu is open should still
// show up.
func uiAudioInputDevices(p platform.Platform) []string {
	if time.Since(ui.micDevicesTime) > time.Second {
		ui.micDevices = p.GetAudioInputDevices()
		ui.micDevicesTime = time.Now()
	}
	return ui.micDevices
}

// KeyUp: the settings menu (Sam, 14-12, design "Settings-menu"): a window
// in the middle of the screen with the categories on the left and their
// settings on the right, from the pause screen and the home screen.
var keyUpSettingsPage = "Display"

var keyUpSettingsPages = []string{"Display", "Scope", "Audio", "Push-to-talk & mic", "Simulation", "Keys", "Advanced"}

func uiDrawSettingsWindow(c *client.ControlClient, config *Config, activeRadarScope scope.Scope, p platform.Platform, lg *log.Logger) {
	if !ui.showSettings {
		return
	}
	vp := imgui.MainViewport()
	pos, size := vp.WorkPos(), vp.WorkSize()
	w, h := min(size.X-60, float32(960)), min(size.Y-60, float32(640))
	imgui.SetNextWindowPosV(imgui.Vec2{X: pos.X + size.X/2, Y: pos.Y + size.Y/2}, imgui.CondAppearing, imgui.Vec2{X: 0.5, Y: 0.5})
	imgui.SetNextWindowSizeV(imgui.Vec2{X: w, Y: h}, imgui.CondAppearing)
	keyUpPushDialogStyle()
	imgui.BeginV("Settings###keyupsettings", &ui.showSettings, imgui.WindowFlagsNoCollapse|imgui.WindowFlagsNoSavedSettings)
	keyUpPopDialogStyle()

	avail := imgui.ContentRegionAvail()
	footer := float32(48)

	// The categories.
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0.078, Y: 0.086, Z: 0.094, W: 1})
	imgui.BeginChildStrV("##keyupsettingspages", imgui.Vec2{X: 220, Y: avail.Y - footer}, imgui.ChildFlagsBorders, 0)
	gui.PushFont(keyUpFont(16))
	for _, page := range keyUpSettingsPages {
		if page == "Advanced" {
			imgui.Dummy(imgui.Vec2{Y: max(0, imgui.ContentRegionAvail().Y-46)})
			imgui.Separator()
		}
		sel := page == keyUpSettingsPage
		if sel {
			imgui.PushStyleColorVec4(imgui.ColHeader, imgui.Vec4{X: 0.165, Y: 0.290, Z: 0.447, W: 1})
		}
		if imgui.SelectableBoolV(page, sel, 0, imgui.Vec2{Y: 32}) {
			keyUpSettingsPage = page
		}
		if sel {
			imgui.PopStyleColor()
		}
	}
	gui.PopFont()
	imgui.EndChild()
	imgui.PopStyleColor()

	// The settings of the category.
	imgui.SameLineV(0, 16)
	imgui.BeginChildStrV("##keyupsettingsbody", imgui.Vec2{X: 0, Y: avail.Y - footer}, 0, 0)
	gui.PushFont(keyUpBoldFont(20))
	imgui.TextUnformatted(keyUpSettingsPage)
	gui.PopFont()
	imgui.Spacing()
	switch keyUpSettingsPage {
	case "Display":
		keyUpSettingsDisplay(config, p)
	case "Scope":
		sc := activeRadarScope
		if sc == nil {
			sc = config.ActiveRadarScope(true)
		}
		if draw, ok := sc.(scope.UIDrawer); ok {
			draw.DrawUI(p, &config.Config)
		}
	case "Audio":
		keyUpSettingsAudio(config, p)
	case "Push-to-talk & mic":
		if client.IsSTTAvailable() {
			keyUpSettingsPTT(c, config, p, lg)
		} else {
			imgui.TextColored(keyUpWarn, "Speech recognition is not available on this computer.")
		}
	case "Simulation":
		keyUpSettingsSimulation(c, config)
	case "Keys":
		keyUpDrawKeysPage(config)
	case "Advanced":
		keyUpSettingsAdvanced(config, p, lg)
	}
	imgui.EndChild()

	// Done.
	imgui.SetCursorPosX(imgui.CursorPosX() + imgui.ContentRegionAvail().X - 110)
	imgui.SetCursorPosY(imgui.CursorPosY() + 8)
	if keyUpButton("Done", keyUpPrimary, 110, 34) {
		ui.showSettings = false
	}
	imgui.End()
}

func keyUpSettingsDisplay(config *Config, p platform.Platform) {
	if imgui.BeginComboV("UI font size", strconv.Itoa(config.UIFontSize), imgui.ComboFlagsHeightLarge) {
		sizes := gui.AvailableFontSizes(gui.Fonts.RobotoRegular)
		for _, size := range sizes {
			if imgui.SelectableBoolV(strconv.Itoa(size), size == config.UIFontSize, 0, imgui.Vec2{}) {
				config.UIFontSize = size
				ui.font = gui.GetFont(gui.Fonts.RobotoRegular, config.UIFontSize)
				ui.fixedFont = gui.GetFont(gui.Fonts.RobotoMono, gui.FixedFontSize(config.UIFontSize))
			}
		}
		imgui.EndCombo()
	}

	fs := p.IsFullScreen()
	if imgui.Checkbox("Full screen (Alt+Enter)", &fs) {
		p.EnableFullScreen(fs)
	}
	imgui.Checkbox("Start in full screen", &config.StartInFullScreen)

	monitorNames := p.GetAllMonitorNames()
	if len(monitorNames) == 0 {
		imgui.TextDisabled("Monitor information unavailable")
	} else {
		if config.FullScreenMonitor >= len(monitorNames) {
			config.FullScreenMonitor = 0
		}
		if imgui.BeginComboV("Monitor", monitorNames[config.FullScreenMonitor], imgui.ComboFlagsHeightLarge) {
			for index, monitor := range monitorNames {
				label := fmt.Sprintf("%s##monitor%d", monitor, index)
				if imgui.SelectableBoolV(label, monitor == monitorNames[config.FullScreenMonitor], 0, imgui.Vec2{}) {
					config.FullScreenMonitor = index
					p.EnableFullScreen(p.IsFullScreen())
				}
			}
			imgui.EndCombo()
		}
	}

	if imgui.Checkbox("Anti-aliasing (takes effect after a restart)", &config.EnableMSAA) {
		uiShowModalDialog(gui.NewModalDialog(&MessageModalClient{
			title:   "Restart KeyUp",
			message: "Restart KeyUp for the anti-aliasing change to take effect.",
		}, p), true)
	}

	imgui.Spacing()
	keyUpSpacedLabel("Flight strips", keyUpLabel)
	config.FlightStripWindow.DrawUI(p, &config.Config)
}

func keyUpSettingsAudio(config *Config, p platform.Platform) {
	keyUpSpacedLabel("Pilot voices", keyUpLabel)
	noAudio := p.AudioPlaybackError() != nil
	if noAudio {
		imgui.TextColored(keyUpWarn, "Audio playback is unavailable on this computer.")
		imgui.BeginDisabled()
	}
	voices := !config.DisableTextToSpeech
	if imgui.Checkbox("Pilots speak", &voices) {
		config.DisableTextToSpeech = !voices
	}
	if imgui.SliderFloatV("Speaking speed", &config.TTSPlaybackSpeed, 1.0, 2.5, "%.2fx", 0) {
		tts.SetPlaybackSpeed(config.TTSPlaybackSpeed)
	}
	// The pauses before the next pilot calls (Sam, 17-12).
	a := imgui.SliderFloatV("Pause after a readback", &config.KeyUpPauseAfterReadback, 0.5, 3, "%.1f s", 0)
	b := imgui.SliderFloatV("Pause after a pilot call", &config.KeyUpPauseAfterPilotCall, 2, 8, "%.1f s", 0)
	if a || b {
		keyUpApplyPauses(config)
	}
	if noAudio {
		imgui.EndDisabled()
	}
	imgui.Spacing()
	keyUpSpacedLabel("Music", keyUpLabel)
	if noAudio {
		imgui.BeginDisabled()
	}
	imgui.SliderIntV("Menu music volume", &config.KeyUpMenuMusicVolume, 0, 100, "%d%%", 0)
	imgui.Checkbox("Music while controlling", &config.KeyUpMusicWhileControlling)
	if !config.KeyUpMusicWhileControlling {
		imgui.BeginDisabled()
	}
	imgui.SliderIntV("Music volume while controlling", &config.KeyUpSessionMusicVolume, 0, 100, "%d%%", 0)
	if !config.KeyUpMusicWhileControlling {
		imgui.EndDisabled()
	}
	if noAudio {
		imgui.EndDisabled()
	}
	imgui.Spacing()
	keyUpSpacedLabel("Sounds", keyUpLabel)
	config.MessagesWindow.DrawUI(p, &config.Config)
}

func keyUpSettingsSimulation(c *client.ControlClient, config *Config) {
	if c != nil {
		if imgui.SliderFloatV("Simulation speed", &c.State.SimRate, 1, 20, "%.1fx", 0) {
			c.SetSimRate(c.State.SimRate)
		}
	}
	if imgui.Checkbox("Tower sends aircraft around when they are too close", &config.EnableTowerGoArounds) && c != nil {
		c.State.LaunchConfig.EnableTowerGoArounds = config.EnableTowerGoArounds
		c.SetLaunchConfig(c.State.LaunchConfig)
	}
	imgui.Checkbox("Show the scenario briefing when a scenario starts", &config.KeyUpBriefAtStart)
	imgui.Checkbox("Controller list (Ctrl+L)", &config.KeyUpShowControllers)
	if look := !config.KeyUpNoUpdateCheck; imgui.Checkbox("Look for a new version when KeyUp starts", &look) {
		config.KeyUpNoUpdateCheck = !look
	}
	imgui.Checkbox("Tower: show the RNAV off the ground fix of departures in scratchpad 1", &config.KeyUpROTGFix)
	if imgui.IsItemHovered() {
		imgui.SetTooltip("On the ASDE-X and the SAID, when you work the tower and the computer works ground.\nAircraft that monitor the tower then have MON in scratchpad 2.")
	}
	if imgui.Checkbox("Show scenarios KeyUp is not made for (KeyUp is made for BNA and M03)", &config.KeyUpShowUnsupportedScenarios) {
		client.KeyUpShowUnsupported = config.KeyUpShowUnsupportedScenarios
	}
}

func keyUpSettingsAdvanced(config *Config, p platform.Platform, lg *log.Logger) {
	keyUpSpacedLabel("Overlay folder", keyUpLabel)
	imgui.PushTextWrapPos()
	imgui.TextColored(keyUpMuted, "For testing scenarios: files in the overlay folder replace or add to KeyUp's "+
		"resource files at the same paths (scenarios/bna.json replaces KeyUp's). Restart KeyUp after changing them.")
	imgui.PopTextWrapPos()
	if changed, err := gui.DrawDirectoryPicker("Overlay folder", "overlay", &config.OverlayDir); err != nil {
		lg.Errorf("Error selecting overlay directory: %v", err)
	} else if changed {
		mirrorOverlayDir(config.OverlayDir, p, lg)
	}
	imgui.Spacing()
	keyUpSpacedLabel("Logging", keyUpLabel)
	imgui.Checkbox("Show simulation logging in Messages", &config.DisplaySimLogs)
}

func keyUpSettingsPTT(c *client.ControlClient, config *Config, p platform.Platform, lg *log.Logger) {
	// Push-to-talk key
	if config.UserPTTKey == imgui.KeyNone {
		config.UserPTTKey = imgui.KeySemicolon
	}
	keyName := platform.GetImGuiKeyName(config.UserPTTKey)

	imgui.Text("Radio (pilots): ")
	imgui.SameLine()
	imgui.TextColored(imgui.Vec4{0, 1, 1, 1}, keyName)

	if ui.pttCapture {
		imgui.TextColored(imgui.Vec4{1, 1, 0, 1}, "Press any key or side mouse button for Push-to-Talk...")
		if kb := p.GetKeyboard(); kb != nil {
			for key := range kb.Pressed {
				config.UserPTTKey = key
				ui.pttCapture = false
				break
			}
		}
		// The left, right, and middle buttons are reserved for the scopes.
		for _, b := range []imgui.Key{imgui.KeyMouseX1, imgui.KeyMouseX2} {
			if imgui.IsKeyPressedBool(b) {
				config.UserPTTKey = b
				ui.pttCapture = false
			}
		}
	} else {
		imgui.SameLine()
		if imgui.Button("Change") {
			ui.pttCapture = true
		}
		imgui.SameLine()
		if imgui.Button("Clear") {
			config.UserPTTKey = imgui.KeyNone
		}
	}

	// KeyUp: push-to-talk for the landline.
	imgui.Text("Landline (tower, center): ")
	imgui.SameLine()
	landName := "none"
	if config.KeyUpLandlineKey != imgui.KeyNone {
		landName = platform.GetImGuiKeyName(config.KeyUpLandlineKey)
	}
	imgui.TextColored(imgui.Vec4{0, 1, 1, 1}, landName)
	if ui.keyUpLandlineCapture {
		imgui.TextColored(imgui.Vec4{1, 1, 0, 1}, "Press any key or side mouse button for the landline...")
		if kb := p.GetKeyboard(); kb != nil {
			for key := range kb.Pressed {
				config.KeyUpLandlineKey = key
				ui.keyUpLandlineCapture = false
				break
			}
		}
		for _, b := range []imgui.Key{imgui.KeyMouseX1, imgui.KeyMouseX2} {
			if imgui.IsKeyPressedBool(b) {
				config.KeyUpLandlineKey = b
				ui.keyUpLandlineCapture = false
			}
		}
	} else {
		imgui.SameLine()
		if imgui.Button("Change##landline") {
			ui.keyUpLandlineCapture = true
		}
		imgui.SameLine()
		if imgui.Button("Clear##landline") {
			config.KeyUpLandlineKey = imgui.KeyNone
		}
	}

	// Microphone selection
	imgui.Text("Microphone:")
	imgui.SameLine()
	micName := config.SelectedMicrophone
	cleanMic := func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' {
			return r
		}
		return -1
	}
	if micName == "" {
		micName = "Default"
	}
	micName = strings.Map(cleanMic, micName)
	if imgui.BeginComboV("##microphone", micName, 0) {
		if imgui.SelectableBoolV("Default", config.SelectedMicrophone == "", 0, imgui.Vec2{}) {
			config.SelectedMicrophone = ""
		}
		for i, mic := range uiAudioInputDevices(p) {
			micFormatted := fmt.Sprintf("%s##mic%d", strings.Map(cleanMic, mic), i)
			if imgui.SelectableBoolV(micFormatted, mic == config.SelectedMicrophone, 0, imgui.Vec2{}) {
				config.SelectedMicrophone = mic
			}
		}
		imgui.EndCombo()
	}

	// Test PTT button
	if ui.testPTTActive {
		imgui.PushStyleColorVec4(imgui.ColButton, imgui.Vec4{0.8, 0.2, 0.2, 1})
	}
	imgui.Button("Hold to test")
	if ui.testPTTActive {
		imgui.PopStyleColor()
	}

	// Handle Test PTT press (click starts, mouse-up ends)
	if imgui.IsItemClicked() && !ui.testPTTActive && !ui.pttRecording {
		ui.testPTTActive = true
		ui.testPTTLevelMu.Lock()
		ui.testPTTLevels = [6]float32{}
		ui.testPTTLevelIdx = 0
		ui.testPTTLevelMu.Unlock()

		if err := p.StartAudioRecordingWithDevice(config.SelectedMicrophone); err != nil {
			lg.Errorf("Test PTT: failed to start recording: %v", err)
			ui.testPTTActive = false
		} else {
			p.SetAudioStreamCallback(func(samples []int16) {
				// Update level meter
				ui.testPTTLevelMu.Lock()
				const windowSize = 800 // ~50ms at 16kHz
				for offset := 0; offset < len(samples); offset += windowSize {
					end := min(offset+windowSize, len(samples))
					window := samples[offset:end]
					sumSq := util.ReduceSlice(window, 0, func(s int16, sum float64) float64 {
						f := float64(s) / 32768.0
						return sum + f*f
					})
					rms := float32(gomath.Sqrt(sumSq / float64(len(window))))
					ui.testPTTLevels[ui.testPTTLevelIdx%len(ui.testPTTLevels)] = rms
					ui.testPTTLevelIdx++
				}
				ui.testPTTLevelMu.Unlock()

				// Resample and play back in real time
				resampled := resample16kTo44k(samples)
				p.AppendSpeechPCM(resampled)
			})
		}
	}

	// Handle Test PTT release (any mouse-up ends it)
	if ui.testPTTActive && !imgui.IsMouseDown(0) {
		ui.testPTTActive = false
		p.SetAudioStreamCallback(nil)

		if p.IsAudioRecording() {
			p.StopAudioRecording()
		}
	}

	// Sound meter and recording indicator (shown while Test PTT is held)
	if ui.testPTTActive {
		imgui.SameLine()
		uiDrawAudioMeter()
		imgui.SameLine()
		imgui.TextColored(imgui.Vec4{1, 0, 0, 1}, "Recording...")
	}

	if client.IsSTTModelLoading() {
		imgui.Text("Loading the speech recognition model...")
	}

	if p.IsAudioRecording() && !ui.testPTTActive {
		imgui.TextColored(imgui.Vec4{1, 0, 0, 1}, "Recording...")
	} else if !p.IsAudioRecording() && c != nil {
		if transcription := c.GetLastTranscription(); transcription != "" {
			durationMs := c.GetLastSTTDurationMs()
			imgui.TextColored(keyUpMuted, fmt.Sprintf("Heard (%d ms):", durationMs))
			imgui.TextWrapped(transcription)
		}
		if lastCmd := c.GetLastCommand(); lastCmd != "" {
			imgui.TextColored(keyUpMuted, "Understood as:")
			imgui.TextWrapped(lastCmd)
		}
	}
}

// uiDrawAudioMeter draws a horizontal audio level meter using the current
// test PTT level data. During recording, levels come from the live stream
// callback. During playback, levels are read from pre-computed data
// advancing in real time.
func uiDrawAudioMeter() {
	ui.testPTTLevelMu.Lock()
	var currentRMS, peakRMS float32
	if ui.testPTTLevelIdx > 0 {
		currentRMS = ui.testPTTLevels[(ui.testPTTLevelIdx-1)%len(ui.testPTTLevels)]
		// Peak: max of last 5 entries (~250ms at 50ms per entry)
		count := min(ui.testPTTLevelIdx, 5)
		for i := range count {
			rms := ui.testPTTLevels[(ui.testPTTLevelIdx-1-i)%len(ui.testPTTLevels)]
			if rms > peakRMS {
				peakRMS = rms
			}
		}
	}
	ui.testPTTLevelMu.Unlock()

	currentNorm := rmsToNormalized(currentRMS)
	peakNorm := rmsToNormalized(peakRMS)

	meterWidth := float32(200)
	meterHeight := float32(14)
	cursor := imgui.CursorScreenPos()
	// Vertically center the meter within the line
	yOffset := (imgui.FrameHeight() - meterHeight) / 2
	cursor.Y += yOffset
	drawList := imgui.WindowDrawList()

	pMax := imgui.Vec2{X: cursor.X + meterWidth, Y: cursor.Y + meterHeight}

	// Background
	drawList.AddRectFilled(cursor, pMax,
		imgui.ColorU32Vec4(imgui.Vec4{0.15, 0.15, 0.15, 1}))

	// Current level bar (green)
	if currentNorm > 0 {
		drawList.AddRectFilled(cursor,
			imgui.Vec2{X: cursor.X + meterWidth*currentNorm, Y: cursor.Y + meterHeight},
			imgui.ColorU32Vec4(imgui.Vec4{0.2, 0.8, 0.2, 1}))
	}

	// Peak marker (yellow vertical line)
	if peakNorm > 0 {
		peakX := cursor.X + meterWidth*peakNorm
		drawList.AddLineV(
			imgui.Vec2{X: peakX, Y: cursor.Y},
			imgui.Vec2{X: peakX, Y: cursor.Y + meterHeight},
			imgui.ColorU32Vec4(imgui.Vec4{1, 1, 0, 1}), 2)
	}

	// Border
	drawList.AddRect(cursor, pMax,
		imgui.ColorU32Vec4(imgui.Vec4{0.4, 0.4, 0.4, 1}))

	imgui.Dummy(imgui.Vec2{X: meterWidth, Y: meterHeight})
}

// rmsToNormalized converts an RMS amplitude (0-1 range) to a normalized
// 0-1 value using a dB scale, mapping -60dB..0dB to 0..1.
func rmsToNormalized(rms float32) float32 {
	if rms < 1e-6 {
		return 0
	}
	db := 20 * gomath.Log10(float64(rms))
	normalized := float32((db + 60) / 60)
	if normalized < 0 {
		return 0
	}
	if normalized > 1 {
		return 1
	}
	return normalized
}

// resample16kTo44k resamples int16 PCM audio from 16kHz to 44.1kHz using
// linear interpolation.
func resample16kTo44k(input []int16) []int16 {
	ratio := float64(audio.SampleRate) / float64(audio.InputSampleRate)
	outputLen := int(float64(len(input)) * ratio)
	output := make([]int16, outputLen)
	for i := range output {
		srcPos := float64(i) / ratio
		idx := int(srcPos)
		frac := srcPos - float64(idx)
		if idx+1 < len(input) {
			output[i] = int16(float64(input[idx])*(1-frac) + float64(input[idx+1])*frac)
		} else if idx < len(input) {
			output[i] = input[idx]
		}
	}
	return output
}

// keyUpApplyPauses sets the pauses before the next pilot calls from the
// settings, the defaults where they were never set.
func keyUpApplyPauses(config *Config) {
	if config.KeyUpPauseAfterReadback == 0 {
		config.KeyUpPauseAfterReadback = float32(client.KeyUpDefaultPauseAfterReadback.Seconds())
	}
	if config.KeyUpPauseAfterPilotCall == 0 {
		config.KeyUpPauseAfterPilotCall = float32(client.KeyUpDefaultPauseAfterPilotCall.Seconds())
	}
	client.KeyUpSetPauses(time.Duration(config.KeyUpPauseAfterReadback*float32(time.Second)),
		time.Duration(config.KeyUpPauseAfterPilotCall*float32(time.Second)))
}
