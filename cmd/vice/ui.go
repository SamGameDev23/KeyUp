// cmd/vice/ui.go
// Copyright(c) vice contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

import (
	"bytes"
	_ "embed"
	"image/png"
	"runtime"
	"sync"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/pkg/browser"
)

var (
	ui struct {
		font           *gui.Font
		fixedFont      *gui.Font
		aboutFont      *gui.Font
		aboutFontSmall *gui.Font

		menuBarHeight float32

		showAboutDialog bool

		iconTextureID uint32

		newReleaseDialogChan chan *NewReleaseModalClient

		launchControlWindow *LaunchControlWindow

		// Scenario routes to draw on the scope
		showSettings      bool
		showScenarioInfo  bool
		showLaunchControl bool
		showMessages      bool
		showFlightStrips  bool

		brief gui.Brief

		// STT state
		pttRecording              bool
		pttGarbling               bool      // true if PTT pressed while audio was playing (no recording)
		pttMicFailed              bool      // true if mic open failed this press; cleared on release
		pttCapture                bool      // capturing new PTT key assignment
		keyUpLandlineCapture      bool      // KeyUp: capturing the landline PTT key
		keyUpLandlineHeld         bool      // KeyUp: the landline PTT key is down, or its recording not over
		keyUpLandlineTX           bool      // KeyUp: the recording is one on the landline
		pttPressTime              time.Time // for latency logging
		pttReleaseTime            time.Time // when the key went up during a recording; zero while it is down
		audioCaptureWarningLogged bool      // only log audio capture failure once

		// Cached microphone list; SDL's docs warn against enumerating
		// devices every frame, but we re-check periodically so that a
		// device that shows up while the menu is open is offered.
		micDevices     []string
		micDevicesTime time.Time

		// Test PTT state
		testPTTActive   bool
		testPTTLevelMu  sync.Mutex
		testPTTLevels   [6]float32 // ring buffer of ~50ms RMS values
		testPTTLevelIdx int
	}

	//go:embed icons/generic/vice-icon-256.png
	iconPNG string
)

func imguiInit() *imgui.Context {
	context := imgui.CreateContext()
	imgui.CurrentIO().SetIniFilename("")

	// Enable multi-viewport support so imgui windows can float outside the main window.
	io := imgui.CurrentIO()
	io.SetConfigFlags(io.ConfigFlags() | imgui.ConfigFlagsViewportsEnable)

	// Disable imgui's "helpful" reporting of control key presses as super (aka command) and
	// super/command as control (and a few other things we don't care about.)
	io.SetConfigMacOSXBehaviors(false)

	// Disable the nav windowing popup (Ctrl+Tab/Cmd+Tab window switcher) by
	// clearing the shortcut keys that trigger it.
	context.SetConfigNavWindowingKeyNext(imgui.KeyChord(imgui.KeyNone))
	context.SetConfigNavWindowingKeyPrev(imgui.KeyChord(imgui.KeyNone))

	// Only allow dragging windows by their title bars, not by clicking content.
	io.SetConfigWindowsMoveFromTitleBarOnly(true)

	// General imgui styling
	style := imgui.CurrentStyle()
	style.SetFrameRounding(2.)
	style.SetWindowRounding(4.)
	style.SetPopupRounding(4.)
	style.SetScrollbarSize(6.)
	style.ScaleAllSizes(1.25)

	return context
}

func uiInit(r renderer.Renderer, p platform.Platform, config *Config, lg *log.Logger) {
	if runtime.GOOS == "windows" {
		imgui.CurrentStyle().ScaleAllSizes(p.DPIScale())
	}

	ui.font = gui.GetFont(gui.Fonts.RobotoRegular, config.UIFontSize)
	ui.fixedFont = gui.GetFont(gui.Fonts.RobotoMono, gui.FixedFontSize(config.UIFontSize))
	ui.aboutFont = gui.GetFont(gui.Fonts.RobotoRegular, 18)
	ui.aboutFontSmall = gui.GetFont(gui.Fonts.RobotoRegular, 14)

	if iconImage, err := png.Decode(bytes.NewReader([]byte(iconPNG))); err != nil {
		lg.Errorf("Unable to decode icon PNG: %v", err)
	} else {
		ui.iconTextureID = r.CreateTextureFromImage(iconImage, false)
	}

	dialogsInit(r, lg)

	// Do this asynchronously since it involves network traffic and may
	// take some time (or may even time out, etc.)
	// KeyUp: make the messages and coach windows smaller, once.
	if !config.KeyUpSmallWindows {
		keyUpPendingSizes["Messages"] = imgui.Vec2{X: 380, Y: 150}
		keyUpPendingSizes[keyUpCoachWindowTitle] = imgui.Vec2{X: 380, Y: 150}
		config.KeyUpSmallWindows = true
	}

	// KeyUp: vice's own startup dialogs (a new vice release, what's new in
	// vice, the Discord opt-in, the typed-command mode) are about vice, so
	// they are not shown (Sam, 14-12: no vice in KeyUp's screens).
	if keyUpViceDialogs {
		ui.newReleaseDialogChan = make(chan *NewReleaseModalClient)
		go checkForNewRelease(ui.newReleaseDialogChan, lg)

		if config.WhatsNewIndex < len(whatsNew) {
			uiShowModalDialog(gui.NewModalDialog(&WhatsNewModalClient{config: config}, p), false)
		}
		if !config.AskedDiscordOptIn {
			uiShowDiscordOptInDialog(p, config)
		}
		if !config.NotifiedTargetGenMode {
			uiShowTargetGenCommandModeDialog(p, config)
		}
	}

	// Restore which child windows were open in the previous session.
	ui.showSettings = config.ShowSettings
	ui.showLaunchControl = config.ShowLaunchCtrl
	ui.showScenarioInfo = config.ShowScenarioInfo
	ui.showMessages = config.ShowMessages
	ui.showFlightStrips = config.ShowFlightStrips
}

func uiDraw(mgr *client.ConnectionManager, config *Config, p platform.Platform, r renderer.Renderer,
	controlClient *client.ControlClient, activeRadarScope scope.Scope, events []sim.Event, lg *log.Logger) renderer.Stats {
	if ui.newReleaseDialogChan != nil {
		select {
		case release, ok := <-ui.newReleaseDialogChan:
			if ok {
				uiShowModalDialog(gui.NewModalDialog(release, p), false)
			} else {
				// channel was closed
				ui.newReleaseDialogChan = nil
			}
		default:
			// don't block on the chan if there's nothing there and it's still open...
		}
	}

	gui.PushFont(ui.font)
	// KeyUp: no menu bar (Sam, 14-12). Pause is Ctrl+P, fast forward
	// Ctrl+F, full screen Alt+Enter; the rest is on the pause screen, the
	// home screen and in Settings (keyup_shell.go, keyup_pause.go).
	uiHandlePTTKey(p, controlClient, config, lg)
	keyUpHotkeys(mgr, controlClient, p)
	keyUpDrawTXPill()
	ui.menuBarHeight = 0

	activeModal := hasActiveModalDialogs()
	if controlClient != nil {
		// Keep the Messages pane current even when modal dialogs suppress normal window drawing.
		config.MessagesWindow.ProcessEvents((ui.showMessages || keyUpDocked(displayMessages)) && !activeModal, config.DisplaySimLogs,
			events, controlClient, p, lg)
		keyUpCoachProcessEvents(events, controlClient)                 // KeyUp
		keyUpLOSProcessEvents(events, controlClient, activeRadarScope) // KeyUp
	}
	keyUpSessionTrack(mgr, controlClient, events) // KeyUp: for the debrief

	// KeyUp: the home screen (or the debrief) while no sim runs, and the
	// settings menu over whatever is shown.
	keyUpDrawHome(mgr, controlClient, config, p, lg)
	if !activeModal {
		uiDrawSettingsWindow(controlClient, config, activeRadarScope, p, lg)
	}

	if controlClient != nil && !activeModal {

		if ui.showScenarioInfo {
			ui.showScenarioInfo = drawScenarioInfoWindow(mgr, config, controlClient, activeRadarScope, p, lg)
		}

		if ui.showLaunchControl {
			if ui.launchControlWindow == nil {
				ui.launchControlWindow = MakeLaunchControlWindow(controlClient, lg)
			}
			ui.launchControlWindow.Draw(p, config)
		}

		if !keyUpArrange.shown { // KeyUp: that has its own picture of them
			if ui.showMessages && !keyUpDocked(displayMessages) {
				applyPinWindowClass("Messages", config, p)
				keyUpCabWindowPos(14, 330) // KeyUp
			}
			config.MessagesWindow.DrawWindow(&ui.showMessages, p, config.UnpinnedWindows)

			if ui.showFlightStrips && !keyUpCabActive(controlClient) { // KeyUp: the tower has none yet
				applyPinWindowClass("Flight Strips", config, p)
				config.FlightStripWindow.DrawWindow(&ui.showFlightStrips, controlClient, p, config.UnpinnedWindows, lg)
			}

			keyUpDrawFlightPlanWindow(controlClient, config, p) // KeyUp
			keyUpDrawCoachWindow(config, p)                     // KeyUp
			keyUpDrawControllerList(controlClient, config, p)   // KeyUp
		}
		keyUpDrawPauseScreen(mgr, controlClient, config, p, lg) // KeyUp
		keyUpArrange.draw(mgr, controlClient, config, p)        // KeyUp
		keyUpDrawMulti(mgr, controlClient, config, p, lg)       // KeyUp
		keyUpDrawLobby(mgr, controlClient, config, p, lg)       // KeyUp
		keyUpDrawLOS(controlClient, activeRadarScope)           // KeyUp
		keyUpDrawSessionMusicCredit(controlClient)              // KeyUp
	}

	for _, event := range events {
		if event.Type == sim.ServerBroadcastMessageEvent {
			uiShowModalDialog(gui.NewModalDialog(&BroadcastModalDialog{Message: event.WrittenText}, p), false)
		}
	}

	drawActiveDialogBoxes()

	gui.PopFont()

	p.RenderImgui()

	return renderer.Stats{}
}

func uiResetControlClient(c *client.ControlClient, config *Config, p platform.Platform, lg *log.Logger) {
	ui.launchControlWindow = nil
	ui.showScenarioInfo = config.KeyUpBriefAtStart // KeyUp: off unless turned on
	clear(acknowledgedATIS)
}

///////////////////////////////////////////////////////////////////////////
// "about" dialog box

func showAboutDialog() {
	flags := imgui.WindowFlagsAlwaysAutoResize | imgui.WindowFlagsNoSavedSettings
	imgui.BeginV("About KeyUp", &ui.showAboutDialog, flags)

	imgui.Image(*imgui.NewTextureRefTextureID(imgui.TextureID(ui.iconTextureID)), imgui.Vec2{256, 256})

	center := func(s string) {
		// https://stackoverflow.com/a/67855985
		ww := imgui.WindowSize().X
		tw := imgui.CalcTextSize(s).X
		imgui.SetCursorPos(imgui.Vec2{(ww - tw) * 0.5, imgui.CursorPosY()})
		imgui.Text(s)
	}

	gui.PushFont(ui.aboutFont)
	center("KeyUp")
	center("An ATC training tool, a modified version of vice")
	center("vice " + gui.Icons.Copyright + "2023-2026 Matt Pharr and the vice contributors")
	center("Licensed under the GPL, Version 3")
	if imgui.IsItemHovered() && imgui.IsMouseClickedBool(imgui.MouseButton(0)) {
		browser.OpenURL("https://www.gnu.org/licenses/gpl-3.0.html")
	}
	center("KeyUp source code: " + gui.Icons.Github)
	if imgui.IsItemHovered() && imgui.IsMouseClickedBool(imgui.MouseButton(0)) {
		browser.OpenURL("https://github.com/SamGameDev23/KeyUp")
	}
	center("Original vice source code: " + gui.Icons.Github)
	if imgui.IsItemHovered() && imgui.IsMouseClickedBool(imgui.MouseButton(0)) {
		browser.OpenURL("https://github.com/mmp/vice")
	}
	gui.PopFont()

	imgui.Separator()

	gui.PushFont(ui.aboutFontSmall)
	credits := `Additional credits:
- Software Development: Xavier Caldwell, Artem Dorofeev, Adam E, Dennis Graiani, Michael Knight, Ethan Malimon, Neel P, Makoto Sakaguchi, Michael Trokel, radarcontacto, Shane, Rick R, Logan S, Samuel Valencia, Jordan Williams, and Yi Zhang.
- Timely feedback: radarcontacto.
- Facility engineering: Gus Agostinho, Alex L, AsianEvxn, Connor Allen, anguse, Elliot B, Jeffory B, boganbruce, Adam Bolek, Ryan C, Brody Carty, Lucas Chan, CiceroIsBack, Crepe, Aaron Flett, Mike Fries, Ryan G, Gecko, Giovanni, Ryan H, Thomas Halpin, Ethan Hawes, Jason Helkenberg, Trey Hensley, Noah Hunt, Elijah J, Jake, Austin Jahner, Austin Jenkins, Ketan K, Mike K, Allison L, Josh Lambert, Kayden Lambert, Mike LeGall, Jonah Lefkoff, Jud Lopez, Jake Magee, Ethan Malimon, manaphy, McNugget, Jace Martin, Michael McConnell, Merry, Yahya Nazimuddin, Justin Nguyen, obamna, Peyton, Grandpa Rex, rome, Alexander Rueffer, Seth, Shane, Andrew S, Logan S, Zach Styka, Arya T, Nelson T, Tyler Temerowski, Eli Thompson, Michael Trokel, Samuel Valencia, Gavin Velicevic, and Jackson Verdoorn.
- Video maps: thanks to all of the VATSIM ARTCCs and to the FAA, from whence the original maps came.
- Additionally: OpenScope for the aircraft performance and airline databases, ourairports.com for the airport database, and for the FAA for being awesome about providing the CIFP, MVA specifications, and other useful aviation data digitally.
- One more thing: see the file CREDITS.txt in the vice source code distribution for third-party software, fonts, sounds, etc.`

	imgui.PushTextWrapPos()
	imgui.Text(credits)
	imgui.PopTextWrapPos()

	gui.PopFont()

	imgui.End()
}

///////////////////////////////////////////////////////////////////////////

// applyPinWindowClass sets the imgui WindowClass for the next window so
// that its viewport is always-on-top when pinned. Must be called before
// imgui.BeginV().
func applyPinWindowClass(windowTitle string, config *Config, p platform.Platform) {
	_, unpinned := config.UnpinnedWindows[windowTitle]
	appFocused := p.IsAppFocused()

	wc := imgui.NewWindowClass()
	// KeyUp: windows stay inside the main window, as in CRC; one dragged
	// out of it (to another monitor) becomes its own window, without a
	// taskbar button of its own.
	setFlags := imgui.ViewportFlagsNoTaskBarIcon
	clearFlags := imgui.ViewportFlagsNoAutoMerge
	if !unpinned && appFocused {
		setFlags |= imgui.ViewportFlagsTopMost
	} else {
		clearFlags |= imgui.ViewportFlagsTopMost
	}
	wc.SetViewportFlagsOverrideSet(setFlags)
	wc.SetViewportFlagsOverrideClear(clearFlags)
	imgui.SetNextWindowClass(wc)
}

// drawPinButton draws a thumbtack toggle in the title bar of the current
// window. Uses the draw list so it doesn't affect auto-resize layout.
// Call immediately after imgui.BeginV().
func drawPinButton(windowTitle string, unpinnedWindows map[string]struct{}, p platform.Platform) {
	_, unpinned := unpinnedWindows[windowTitle]
	pinned := !unpinned

	icon := gui.Icons.Thumbtack
	iconSize := imgui.CalcTextSize(icon)

	style := imgui.CurrentStyle()
	windowPos := imgui.WindowPos()
	windowW := imgui.WindowWidth()
	titleBarH := imgui.FrameHeight() + style.FramePadding().Y

	// Position to the left of the close button. The close button occupies
	// roughly titleBarH from the right edge.
	btnX := windowPos.X + windowW - titleBarH - iconSize.X - style.FramePadding().X
	btnY := windowPos.Y + (titleBarH-iconSize.Y)*0.5

	var color imgui.Vec4
	if pinned {
		color = style.Colors()[imgui.ColText]
	} else {
		color = imgui.Vec4{X: 0.5, Y: 0.5, Z: 0.5, W: 1}
	}

	// KeyUp: drawn on the window itself (with its title bar inside the
	// clip), so that a window behind KeyUp's pause screen is dimmed with
	// it; vice drew it on top of everything.
	dl := imgui.WindowDrawList()
	dl.PushClipRectV(windowPos, imgui.Vec2{X: windowPos.X + windowW, Y: windowPos.Y + imgui.WindowHeight()}, false)
	dl.AddTextVec2(imgui.Vec2{X: btnX, Y: btnY}, imgui.ColorU32Vec4(color), icon)
	dl.PopClipRect()

	// Hit-test for click and tooltip.
	pad := float32(2)
	btnMin := imgui.Vec2{X: btnX - pad, Y: btnY - pad}
	btnMax := imgui.Vec2{X: btnX + iconSize.X + pad, Y: btnY + iconSize.Y + pad}
	mouse := imgui.MousePos()
	if mouse.X >= btnMin.X && mouse.X <= btnMax.X &&
		mouse.Y >= btnMin.Y && mouse.Y <= btnMax.Y &&
		imgui.IsWindowHoveredV(imgui.HoveredFlagsRootAndChildWindows) { // KeyUp: not through a window over it
		if imgui.IsMouseClickedBool(0) && !imgui.IsPopupOpenStr("") {
			if pinned {
				unpinnedWindows[windowTitle] = struct{}{}
			} else {
				delete(unpinnedWindows, windowTitle)
			}
		}
		imgui.SetTooltip(util.Select(pinned, "Unpin window (allow behind main window)", "Pin window (always on top)"))
	}

	// Sync the OS-level floating attribute for this window's viewport.
	// Only applies to secondary viewports (windows dragged outside main).
	vp := imgui.WindowViewport()
	mainVP := imgui.MainViewport()
	if vp != nil && vp.ID() != mainVP.ID() {
		appFocused := p.IsAppFocused()
		p.SetViewportFloating(vp.PlatformHandle(), pinned && appFocused)
	}
}

// pttSpeechGraceWindow lets the controller key up at the very tail of a
// pilot transmission without being treated as a step-on. Real-world
// technique is to claim the frequency as the pilot is finishing; if there
// is less than this much pilot audio left when PTT is pressed, accept the
// instruction normally instead of entering garble mode.
const pttSpeechGraceWindow = 750 * time.Millisecond

// Controllers release the PTT key on or before their last syllable, and the
// audio device delivers the end of the transmission a little late, so
// recording continues after the release until the controller stops talking.
// It ends at once if they already had.
const (
	// pttEndSilence is how much silence ends a transmission. Few
	// transmissions pause for this long shortly before they end.
	pttEndSilence = 160 * time.Millisecond
	// pttMaxReleaseTail limits how long recording continues after the
	// release if there is no silence, as with a loud background.
	pttMaxReleaseTail = 600 * time.Millisecond
)

// uiHandlePTTKey handles push-to-talk key or mouse button input for STT
// recording.
func uiHandlePTTKey(p platform.Platform, controlClient *client.ControlClient, config *Config, lg *log.Logger) {
	pttKey := config.UserPTTKey
	// KeyUp: the PTT keys do nothing else on the scope (platform/keymouse.go).
	platform.KeyUpPTTKeys = []imgui.Key{pttKey, config.KeyUpLandlineKey}
	if pttKey == imgui.KeyNone {
		return
	}

	// Ensure background capture is running for preroll buffer.
	// This captures audio continuously so we don't lose the start of transmissions.
	if !p.IsAudioCapturing() {
		if err := p.StartAudioCaptureWithDevice(config.SelectedMicrophone); err != nil {
			// Log but don't block - recording will still work, just without preroll
			if !ui.audioCaptureWarningLogged {
				lg.Warnf("Failed to start background audio capture: %v", err)
				ui.audioCaptureWarningLogged = true
			}
		}
	}

	// KeyUp: the landline PTT records the same way; while it is down the
	// pilots wait to call (the hold of a garble), as on a real landline.
	landKey := config.KeyUpLandlineKey
	landDown := landKey != imgui.KeyNone && imgui.IsKeyDown(landKey)
	// The line is held until the recording is over, a moment after the key:
	// else a pilot comes in between, and TX shows as if it were the radio.
	landHeld := landDown || ui.pttRecording && ui.keyUpLandlineTX
	if landHeld != ui.keyUpLandlineHeld && controlClient != nil {
		if landHeld {
			controlClient.BeginGarble()
		} else {
			controlClient.EndGarble()
		}
	}
	ui.keyUpLandlineHeld = landHeld
	keyDown := imgui.IsKeyDown(pttKey) || landDown
	if !keyDown && (ui.pttRecording || ui.pttGarbling) && p.KeyUpFocusMoved() {
		keyDown = true // KeyUp: a click in another window, with the key held
	}

	// A key that goes down again during the release tail continues the
	// same transmission.
	if keyDown {
		ui.pttReleaseTime = time.Time{}
	}

	// Start on initial press (ignore repeats by checking our own flags)
	// KeyUp: only in a session; on the home screens PTT does nothing (Sam,
	// 15-12: TX showed there).
	if keyDown && !ui.pttRecording && !ui.pttGarbling && !ui.pttMicFailed && !ui.testPTTActive &&
		controlClient != nil && controlClient.Connected() {
		if p.IsPlayingSpeech() && p.RemainingSpeechDuration() > pttSpeechGraceWindow {
			// Audio is playing - garble it instead of recording
			p.SetSpeechGarbled(true)
			ui.pttGarbling = true
			if controlClient != nil {
				// Hold further pilot transmissions so queued items don't
				// start playing while the user is holding PTT.
				controlClient.BeginGarble()
			}
			lg.Infof("Push-to-talk: Garbling audio (pressed during playback)")
		} else {
			ui.pttPressTime = time.Now()
			if controlClient != nil {
				controlClient.SetKeyUpLandline(landDown) // KeyUp
			}

			// Get preroll samples before starting recording (if capture is active)
			preroll := p.GetAudioPreroll()

			// No audio playing - start recording
			if err := p.StartAudioRecordingWithDevice(config.SelectedMicrophone); err != nil {
				var hint string
				switch runtime.GOOS {
				case "darwin":
					hint = "Please check System Settings -> Privacy & Security -> Microphone and ensure KeyUp has permission."
				case "windows":
					hint = `Please check Settings -> Privacy & Security -> Microphone and ensure "Let desktop apps access your microphone" is enabled.`
				default:
					hint = "Please check your system's audio settings and ensure microphone access is permitted."
				}
				ShowErrorDialog(p, lg, "Unable to access microphone: %v\n\n%s", err, hint)
				ui.pttMicFailed = true
			} else {
				ui.pttRecording, ui.keyUpLandlineTX = true, landDown
				if controlClient != nil {
					// Start streaming transcription
					if err := controlClient.StartStreamingSTT(lg); err != nil {
						lg.Errorf("Failed to start streaming STT: %v", err)
					} else {
						// Feed preroll samples to transcriber first (audio from before PTT press)
						if len(preroll) > 0 {
							controlClient.FeedAudioToStreaming(preroll)
							lg.Debugf("Fed %d preroll samples to transcriber", len(preroll))
						}
						// Set up audio streaming callback to feed new samples to transcriber
						p.SetAudioStreamCallback(func(samples []int16) {
							controlClient.FeedAudioToStreaming(samples)
						})
					}
				}
				lg.Infof("Push-to-talk: Started recording (streaming)")
			}
		}
	}

	// Detect release
	if !keyDown {
		ui.pttMicFailed = false
		if ui.pttGarbling {
			// Was garbling - stop garbling
			p.SetSpeechGarbled(false)
			ui.pttGarbling = false
			if controlClient != nil {
				controlClient.EndGarble()
			}
			lg.Infof("Push-to-talk: Stopped garbling")
		}
		if ui.pttRecording && ui.pttReleaseTime.IsZero() {
			ui.pttReleaseTime = time.Now()
			if controlClient != nil {
				controlClient.MarkPTTRelease()
			}
		}
		if ui.pttRecording && (time.Since(ui.pttReleaseTime) >= pttMaxReleaseTail || p.RecordingEndsInSilence(pttEndSilence)) {
			// Clear streaming callback first
			p.SetAudioStreamCallback(nil)

			// Stop SDL audio device
			if p.IsAudioRecording() {
				p.StopAudioRecording()
			}

			// Stop streaming and process final result (synchronous to avoid race
			// if user quickly presses PTT again)
			if controlClient != nil {
				controlClient.StopStreamingSTT(lg)
			}

			ui.pttRecording = false
			ui.pttReleaseTime = time.Time{}
			lg.Infof("Push-to-talk: Stopped recording, processing streaming result...")
		}
	}
}
