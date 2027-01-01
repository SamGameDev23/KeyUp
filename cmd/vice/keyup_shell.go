// cmd/vice/keyup_shell.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp's own screens around the scope (Sam, 14-12; designs "KeyUp Home,
// Debrief en Settings"): there is no menu bar any more. KeyUp starts on
// the home screen (KEYUP, Continue, Start simulation, Settings, Quit, the
// last session and the personal best); "End session" on the pause screen
// ends the sim and shows the debrief (stats, then where to improve, from
// the coach's hints). Pause is Ctrl+P, fast forward Ctrl+F, full screen
// Alt+Enter; a TX tag shows while the push-to-talk key is down.
//
// Behind the home screen runs a live, dimmed STARS sim that nobody works
// (keyup_background.go).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

// KeyUp's colors, the same as in the designs.
var (
	keyUpAccent = imgui.Vec4{X: 0.184, Y: 0.502, Z: 0.878, W: 1} // #2f80e0
	keyUpLink   = imgui.Vec4{X: 0.435, Y: 0.690, Z: 0.961, W: 1} // #6fb0f5
	keyUpText   = imgui.Vec4{X: 0.902, Y: 0.914, Z: 0.925, W: 1}
	keyUpMuted  = imgui.Vec4{X: 0.604, Y: 0.639, Z: 0.667, W: 1}
	keyUpLabel  = imgui.Vec4{X: 0.541, Y: 0.580, Z: 0.608, W: 1}
	keyUpWarn   = imgui.Vec4{X: 0.941, Y: 0.706, Z: 0.298, W: 1}
	keyUpBad    = imgui.Vec4{X: 0.937, Y: 0.416, Z: 0.353, W: 1}
	keyUpCardBg = imgui.Vec4{X: 0.063, Y: 0.075, Z: 0.086, W: 0.9}
	keyUpLine   = imgui.Vec4{X: 0.118, Y: 0.145, Z: 0.165, W: 1}
	keyUpEdge   = imgui.Vec4{X: 0.204, Y: 0.251, Z: 0.290, W: 1}
)

func keyUpU32(v imgui.Vec4) uint32 { return imgui.ColorConvertFloat4ToU32(v) }

func keyUpAlpha(v imgui.Vec4, a float32) imgui.Vec4 { v.W = a; return v }

func keyUpFont(size int) *gui.Font     { return gui.GetFont(gui.Fonts.RobotoRegular, size) }
func keyUpBoldFont(size int) *gui.Font { return gui.GetFont(gui.Fonts.RobotoBold, size) }

// keyUpButton kinds.
const (
	keyUpPrimary = iota
	keyUpSecondary
	keyUpDanger
	keyUpQuiet
)

// keyUpButton draws a button in KeyUp's style; width 0 fits the label.
func keyUpButton(label string, kind int, width, height float32) bool {
	bg, hover, text, border := keyUpAccent, keyUpAccent, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 1}, imgui.Vec4{}
	hover.X, hover.Y, hover.Z = hover.X*1.12, hover.Y*1.12, min(1, hover.Z*1.08)
	switch kind {
	case keyUpSecondary:
		bg, hover, text, border = imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.04}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.1}, keyUpText, keyUpEdge
	case keyUpDanger:
		bg, hover, text, border = keyUpAlpha(keyUpBad, 0.08), keyUpAlpha(keyUpBad, 0.18),
			imgui.Vec4{X: 0.949, Y: 0.647, Z: 0.604, W: 1}, imgui.Vec4{X: 0.353, Y: 0.227, Z: 0.212, W: 1}
	case keyUpQuiet:
		bg, hover, text, border = imgui.Vec4{}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.06}, imgui.Vec4{X: 0.788, Y: 0.816, Z: 0.835, W: 1},
			imgui.Vec4{X: 0.184, Y: 0.212, Z: 0.235, W: 1}
	}
	imgui.PushStyleColorVec4(imgui.ColButton, bg)
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, hover)
	imgui.PushStyleColorVec4(imgui.ColButtonActive, hover)
	imgui.PushStyleColorVec4(imgui.ColText, text)
	imgui.PushStyleColorVec4(imgui.ColBorder, border)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 6)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, util1(border.W > 0))
	pressed := imgui.ButtonV(label, imgui.Vec2{X: width, Y: height})
	imgui.PopStyleVarV(2)
	imgui.PopStyleColorV(5)
	return pressed
}

func util1(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// keyUpSpacedLabel draws a small spaced-out heading, as "T H I S".
func keyUpSpacedLabel(text string, color imgui.Vec4) {
	gui.PushFont(keyUpFont(13))
	imgui.TextColored(color, strings.Join(strings.Split(strings.ToUpper(text), ""), " "))
	gui.PopFont()
}

// keyUpRow is a line of a card: a label, its value and the value's color
// (the text color if zero).
type keyUpRow struct {
	label, value string
	color        imgui.Vec4
}

// keyUpRowsCard draws a card of rows with a heading, width wide, at the
// cursor, and returns its height.
func keyUpRowsCard(id, title string, rows []keyUpRow, width float32) float32 {
	gui.PushFont(keyUpFont(16))
	defer gui.PopFont()
	rowH := imgui.TextLineHeightWithSpacing() + 12
	h := 52 + rowH*float32(len(rows))
	imgui.PushStyleColorVec4(imgui.ColChildBg, keyUpCardBg)
	imgui.PushStyleColorVec4(imgui.ColBorder, keyUpLine)
	imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 8)
	imgui.BeginChildStrV(id, imgui.Vec2{X: width, Y: h}, imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar|imgui.WindowFlagsNoScrollWithMouse)
	imgui.SetCursorPos(imgui.Vec2{X: 20, Y: 18})
	keyUpSpacedLabel(title, keyUpLabel)
	y := float32(52)
	dl := imgui.WindowDrawList()
	wp := imgui.WindowPos()
	for _, r := range rows {
		dl.AddLine(imgui.Vec2{X: wp.X + 1, Y: wp.Y + y - 6}, imgui.Vec2{X: wp.X + width - 1, Y: wp.Y + y - 6}, keyUpU32(keyUpLine))
		imgui.SetCursorPos(imgui.Vec2{X: 20, Y: y})
		imgui.TextColored(keyUpMuted, r.label)
		w := imgui.CalcTextSize(r.value).X
		imgui.SetCursorPos(imgui.Vec2{X: width - 20 - w, Y: y})
		c := r.color
		if c.W == 0 {
			c = keyUpText
		}
		imgui.TextColored(c, r.value)
		y += rowH
	}
	imgui.EndChild()
	imgui.PopStyleVar()
	imgui.PopStyleColorV(2)
	return h
}

// keyUpPanel starts a full-viewport window for one of KeyUp's screens; it
// stays behind the dialogs and windows that open over it.
func keyUpPanel(id string, pos, size imgui.Vec2, bg imgui.Vec4) {
	imgui.SetNextWindowPos(pos)
	imgui.SetNextWindowSize(size)
	imgui.PushStyleColorVec4(imgui.ColWindowBg, bg)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
	imgui.BeginV(id, nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|imgui.WindowFlagsNoSavedSettings|
		imgui.WindowFlagsNoNav|imgui.WindowFlagsNoBringToFrontOnFocus|imgui.WindowFlagsNoFocusOnAppearing|
		imgui.WindowFlagsNoScrollWithMouse)
}

func keyUpEndPanel() {
	imgui.End()
	imgui.PopStyleVarV(2)
	imgui.PopStyleColor()
}

// keyUpPushDialogStyle gives the window begun next KeyUp's dialog look: a
// blue title bar over a dark panel (the New simulation and Settings
// windows); keyUpPopDialogStyle undoes it right after the Begin.
func keyUpPushDialogStyle() {
	title := imgui.Vec4{X: 0.165, Y: 0.322, Z: 0.533, W: 1}
	imgui.PushStyleColorVec4(imgui.ColTitleBg, title)
	imgui.PushStyleColorVec4(imgui.ColTitleBgActive, title)
	imgui.PushStyleColorVec4(imgui.ColTitleBgCollapsed, title)
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{X: 0.106, Y: 0.114, Z: 0.122, W: 1})
	imgui.PushStyleColorVec4(imgui.ColPopupBg, imgui.Vec4{X: 0.106, Y: 0.114, Z: 0.122, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.227, Y: 0.255, Z: 0.282, W: 1})
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 6)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 18, Y: 14})
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 10, Y: 6})
}

func keyUpPopDialogStyle() {
	imgui.PopStyleVarV(3)
	imgui.PopStyleColorV(6)
}

///////////////////////////////////////////////////////////////////////////
// Keys and the TX tag

// keyUpHotkeys handles Ctrl+P (pause), Ctrl+F (fast forward 15 seconds)
// and Alt+Enter (full screen).
func keyUpHotkeys(mgr *client.ConnectionManager, c *client.ControlClient, p platform.Platform) {
	io := imgui.CurrentIO()
	if io.WantTextInput() || hasActiveModalDialogs() {
		return
	}
	if io.KeyCtrl() && !io.KeyShift() && !io.KeyAlt() && c != nil && c.Connected() {
		guest := keyUpGuest(mgr)
		if imgui.IsKeyPressedBoolV(imgui.KeyP, false) {
			if keyUpArrange.shown {
				keyUpArrange.done()
			} else if keyUpMulti.open {
				keyUpMulti.open = false
			} else if guest {
				keyUpMulti.menu = !keyUpMulti.menu // the clock is the host's
			} else {
				c.ToggleSimPause()
			}
		}
		if imgui.IsKeyPressedBoolV(imgui.KeyF, false) && !c.State.Paused && !guest {
			c.FastForward()
		}
	}
	if io.KeyAlt() && (imgui.IsKeyPressedBoolV(imgui.KeyEnter, false) || imgui.IsKeyPressedBoolV(imgui.KeyKeypadEnter, false)) {
		keyUpToggleFullScreen(p, c)
	}
}

// keyUpDrawTXPill shows TX at the top of the screen while the push-to-talk
// key is down: red while recording, yellow while a pilot was still talking
// (the transmission is garbled).
func keyUpDrawTXPill() {
	if !ui.pttRecording && !ui.pttGarbling {
		return
	}
	col := util2(ui.pttGarbling, imgui.Vec4{X: 0.95, Y: 0.8, Z: 0.2, W: 1}, imgui.Vec4{X: 0.9, Y: 0.2, Z: 0.2, W: 1})
	label := util3(ui.pttGarbling, "TX  (blocked)", "TX")
	if ui.keyUpLandlineHeld {
		label = "TX  landline"
	}
	vp := imgui.MainViewport()
	pos, size := vp.WorkPos(), vp.WorkSize()
	font := keyUpBoldFont(16)
	gui.PushFont(font)
	ts := imgui.CalcTextSize(label)
	gui.PopFont()
	w, h := ts.X+36, ts.Y+14
	x, y := pos.X+size.X/2-w/2, pos.Y+12
	dl := imgui.ForegroundDrawListViewportPtr()
	// Nothing shows through: it is over a DCB or a map.
	dl.AddRectFilledV(imgui.Vec2{X: x, Y: y}, imgui.Vec2{X: x + w, Y: y + h}, keyUpU32(imgui.Vec4{X: col.X * 0.16, Y: col.Y * 0.16, Z: col.Z * 0.16, W: 1}), h/2, 0)
	dl.AddRectV(imgui.Vec2{X: x, Y: y}, imgui.Vec2{X: x + w, Y: y + h}, keyUpU32(col), h/2, 0, 1.5)
	dl.AddCircleFilled(imgui.Vec2{X: x + 14, Y: y + h/2}, 4, keyUpU32(col))
	gui.PushFont(font) // the draw list writes in the current font
	dl.AddTextVec2(imgui.Vec2{X: x + 24, Y: y + 7}, keyUpU32(col), label)
	gui.PopFont()
}

func util2(b bool, a, c imgui.Vec4) imgui.Vec4 {
	if b {
		return a
	}
	return c
}

func util3(b bool, a, c string) string {
	if b {
		return a
	}
	return c
}

///////////////////////////////////////////////////////////////////////////
// The session: what the debrief shows

// KeyUpSessionSummary is a session as the debrief and the home screen show
// it; the last one is kept in the config.
type KeyUpSessionSummary struct {
	Scenario, Facility string
	Ended              time.Time
	RanFor             time.Duration
	Preset             string
	Level              string  // the preset's difficulty ("Hard"); "" for Custom
	Rate               float32 // aircraft an hour
	Aircraft           int
	Arrivals           int
	Departures         int
	Handoffs           int
	PointOuts          int
	CoachHints         int
	LossOfSeparation   int
	MostAtOnce         int
	Improve            []KeyUpImprovement
	NewBest            bool
	Cab                *sim.CabCounts // of a tower session
	RunwayAlerts       int
}

// KeyUpImprovement is a kind of coach hint, with how often it came and
// for which aircraft.
type KeyUpImprovement struct {
	Title, Ref string
	Count      int
	Callsigns  []string
	Bad        bool // a safety matter (loss of separation, below the MVA)
}

// KeyUpBest is a scenario's personal best: the busiest traffic held for
// at least an hour.
type KeyUpBest struct {
	Preset string
	Level  string
	Rate   float32
	RanFor time.Duration
	Date   time.Time
}

const keyUpBestMinimum = time.Hour

// keyUpViceDialogs turns vice's own startup dialogs back on (ui.go).
const keyUpViceDialogs = false

// keyUpSession is what is counted of the running sim.
var keyUpSession struct {
	client              *client.ControlClient
	preset              string
	level               string
	rate                float32
	handoffs, pointOuts int
	mostAtOnce          int
	pendingPreset       string // set when the new-sim dialog starts a sim
	pendingLevel        string
	pendingRate         float32
	pendingSet          bool
	debrief             *KeyUpSessionSummary // shown after End session
	saved               bool                 // a saved sim is waiting (Continue)
	savedScenario       string
	savedTime           string
	resume              func()
	carry               keyUpCarry // counted before a Continue (keyup_sessionsave.go)
}

// keyUpNoteStart remembers the traffic the new-sim dialog starts a sim
// with, for the debrief and the personal best.
func keyUpNoteStart(preset string, level int, rate float32) {
	ks := &keyUpSession
	ks.pendingPreset, ks.pendingRate, ks.pendingSet = preset, rate, true
	ks.pendingLevel = ""
	if preset != keyUpPresetCustom && preset != keyUpPresetScenario {
		ks.pendingLevel = keyUpLevels[max(0, min(level, len(keyUpLevels)-1))]
	}
}

// keyUpSessionTrack counts this frame's events of the running sim.
func keyUpSessionTrack(mgr *client.ConnectionManager, c *client.ControlClient, events []sim.Event) {
	ks := &keyUpSession
	if c == nil {
		ks.client = nil
		return
	}
	if c != ks.client {
		ks.client = c
		ks.handoffs, ks.pointOuts, ks.mostAtOnce = 0, 0, 0
		ks.carry = keyUpCarry{}
		if ks.pendingSet {
			ks.preset, ks.level, ks.rate, ks.pendingSet = ks.pendingPreset, ks.pendingLevel, ks.pendingRate, false
		} else {
			// A sim picked up again: its traffic as it stands.
			ks.preset, ks.level = keyUpPresetCustom, ""
			ks.rate = keyUpTrafficTotal(&c.State.LaunchConfig, c.State.Facility, fmt.Sprintf("session %p", c))
		}
		ks.debrief = nil
		c.PostEvent(sim.Event{Type: sim.StatusMessageEvent, WrittenText: util.Select(keyUpGuest(mgr), "Press Ctrl+P for the menu.", "Press Ctrl+P to pause the scenario.")})
	}
	for _, e := range events {
		switch e.Type {
		case sim.OfferedHandoffEvent:
			if c.State.UserControlsPosition(e.FromController) {
				ks.handoffs++
			}
		case sim.AcknowledgedPointOutEvent, sim.RejectedPointOutEvent:
			if c.State.UserControlsPosition(e.ToController) {
				ks.pointOuts++
			}
		case sim.STTCommandEvent:
			if strings.Contains(e.STTCommand, "ZLAPREQ") {
				ks.pointOuts++
			}
		}
	}
	mine := 0
	for _, trk := range c.State.Tracks {
		if trk.FlightPlan != nil && c.State.UserControlsTrack(trk) {
			mine++
		}
	}
	ks.mostAtOnce = max(ks.mostAtOnce, mine)
}

// keyUpHintKinds sorts the coach's hints for the debrief, by what they
// say.
var keyUpHintKinds = []struct {
	re         *regexp.Regexp
	title, ref string
	bad        bool
}{
	{regexp.MustCompile(`runway \S+ occupied`), "Runway not clear for an arrival", "3-10-3", true},
	{regexp.MustCompile("collision on the ground"), "Collision on the ground", "3-7-1", true},
	{regexp.MustCompile("head to head"), "Head to head on a taxiway", "", true},
	{regexp.MustCompile("line up and wait without"), "Line up and wait without traffic", "3-9-4", false},
	{regexp.MustCompile("minutes behind .* for wake"), "Wake turbulence on departure", "3-9-6", true},
	{regexp.MustCompile("go-around runway heading|tell departure about"), "Go-around coordination", "", false},
	{regexp.MustCompile("crossing runway .* coordinated|crossing is complete"), "Runway crossings with Local", "3-1-3", false},
	{regexp.MustCompile(`loss of separation`), "Loss of separation", "5-5-4", true},
	{regexp.MustCompile(`conflict alert|safety alert`), "Safety alerts (conflict alert)", "2-1-6", true},
	{regexp.MustCompile(`low altitude alert|below the MVA`), "Below the MVA / low altitude alert", "5-6-1, 2-1-6", true},
	{regexp.MustCompile(`first transmission to an aircraft`), "Self-identify on first contact", "2-4-8", false},
	{regexp.MustCompile(`purpose of the first vector`), "Purpose of the first vector", "5-6-2", false},
	{regexp.MustCompile(`final approach course|until established|cleared for the approach while`), "Approach clearance", "5-9-4", false},
	{regexp.MustCompile(`traffic advisory`), "Traffic advisories", "2-1-21", false},
	{regexp.MustCompile(`altimeter`), "Altimeter settings", "4-7-10", false},
	{regexp.MustCompile(`left your airspace|before the handoff was accepted|flash the handoff`), "Handoffs and point outs", "5-4", false},
	{regexp.MustCompile(`hold`), "Holding instructions", "4-6-4", false},
	{regexp.MustCompile(`visual approach to an airport without a tower`), "Visual approach to an uncontrolled field", "ZME", false},
	{regexp.MustCompile(`radar service terminated|IFR cancellation|advisory frequency|flight following ends`), "Ending radar service", "4-8-8, 5-1-9", false},
	{regexp.MustCompile(`flight plan`), "Flight plans", "", false},
	{regexp.MustCompile(`vectored off the procedure|altitude: assign`), "Altitude with a vector off a procedure", "4-5-7", false},
}

var keyUpCallsignRe = regexp.MustCompile(`^([A-Z0-9]{2,8})\b`)

// keyUpImprovements groups the coach's hints by kind, most often first.
func keyUpImprovements(hints []string) ([]KeyUpImprovement, int) {
	byTitle := map[string]*KeyUpImprovement{}
	var order []string
	los := 0
	for _, h := range hints {
		title, ref, bad := "Other hints", "", false
		for _, k := range keyUpHintKinds {
			if k.re.MatchString(h) {
				title, ref, bad = k.title, k.ref, k.bad
				break
			}
		}
		if title == "Loss of separation" {
			los++
		}
		imp, ok := byTitle[title]
		if !ok {
			imp = &KeyUpImprovement{Title: title, Ref: ref, Bad: bad}
			byTitle[title] = imp
			order = append(order, title)
		}
		imp.Count++
		if m := keyUpCallsignRe.FindStringSubmatch(h); m != nil && !slices.Contains(imp.Callsigns, m[1]) {
			imp.Callsigns = append(imp.Callsigns, m[1])
		}
	}
	var out []KeyUpImprovement
	for _, t := range order {
		out = append(out, *byTitle[t])
	}
	slices.SortStableFunc(out, func(a, b KeyUpImprovement) int {
		if a.Bad != b.Bad {
			return util4(a.Bad, -1, 1)
		}
		return b.Count - a.Count
	})
	return out, los
}

func util4(b bool, x, y int) int {
	if b {
		return x
	}
	return y
}

// keyUpSummarize sums up the running session.
func keyUpSummarize(c *client.ControlClient) KeyUpSessionSummary {
	ks := &keyUpSession
	s := KeyUpSessionSummary{
		Scenario:   c.State.ScenarioName,
		Facility:   c.State.Facility,
		Ended:      time.Now(),
		Preset:     ks.preset,
		Level:      ks.level,
		Rate:       ks.rate,
		Handoffs:   ks.handoffs,
		PointOuts:  ks.pointOuts,
		MostAtOnce: ks.mostAtOnce,
	}
	st := c.SessionStats
	s.Arrivals, s.Departures = st.Arrivals, st.Departures
	s.Aircraft = st.Arrivals + st.Departures + st.IntraFacility + st.Overflights
	if start, now := st.SignOnTime, c.State.SimTime.Time(); !start.IsZero() && now.After(start) {
		s.RanFor = now.Sub(start)
	}
	// What a continued session counted before it was saved.
	s.RanFor += ks.carry.ranFor
	s.Arrivals += ks.carry.arrivals
	s.Departures += ks.carry.departures
	s.Aircraft += ks.carry.aircraft
	hints := make([]string, len(keyUpCoachMessages))
	for i, m := range keyUpCoachMessages {
		hints[i] = m.text
	}
	s.CoachHints = len(hints)
	if cab := c.State.KeyUpCab; cab != nil {
		s.Cab = &cab.Counts
		s.Aircraft = cab.Counts.Landed + cab.Counts.Departed
		s.Arrivals, s.Departures = cab.Counts.Landed, cab.Counts.Departed
		if keyUpCab != nil && keyUpCab.client == c {
			s.RunwayAlerts = keyUpCab.safety.count
		}
	}
	s.Improve, s.LossOfSeparation = keyUpImprovements(hints)
	return s
}

// keyUpRecordBest makes the session the scenario's personal best if it
// held busier traffic than the best so far for at least an hour.
func keyUpRecordBest(config *Config, s *KeyUpSessionSummary) {
	if s.RanFor < keyUpBestMinimum || s.Rate <= 0 {
		return
	}
	if config.KeyUpBests == nil {
		config.KeyUpBests = map[string]KeyUpBest{}
	}
	if b, ok := config.KeyUpBests[s.Scenario]; ok && b.Rate >= s.Rate {
		return
	}
	config.KeyUpBests[s.Scenario] = KeyUpBest{Preset: s.Preset, Level: s.Level, Rate: s.Rate, RanFor: s.RanFor, Date: s.Ended}
	s.NewBest = true
}

// keyUpBestLabel is how a best (or a session's traffic) is named.
func keyUpBestLabel(preset, level, facility string, rate float32) string {
	if preset == keyUpPresetCustom || preset == keyUpPresetScenario {
		return fmt.Sprintf("Custom, %.0f an hour", rate)
	}
	if _, cab := keyUpCabPresetRates(preset); level != "" && !cab {
		return keyUpPresetLabel(preset, facility) + " · " + level
	}
	return keyUpPresetLabel(preset, facility)
}

// keyUpEndSession asks, then ends the sim and shows the debrief.
func keyUpEndSession(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform,
	lg *log.Logger) {
	uiShowModalDialog(gui.NewModalDialog(&YesOrNoModalClient{
		title: util.Select(keyUpGuest(mgr), "Leave game", "End session"),
		query: util.Select(keyUpGuest(mgr), "Leave the game and see the debrief? Your positions go to the host.",
			util.Select(keyUpShared(mgr), "End the game for everybody and see the debrief?", "End this session and see the debrief?")),
		ok: func() {
			s := keyUpSummarize(c)
			keyUpRecordBest(config, &s)
			config.KeyUpLastSession = &s
			keyUpSession.debrief = &s
			keyUpSession.saved = false
			if err := writeSavedSim(savedSimFilePath(lg), nil); err != nil {
				lg.Errorf("removing the saved sim: %v", err)
			}
			keyUpRemoveSavedSession(lg)
			if err := config.Save(lg); err != nil {
				lg.Errorf("saving the configuration: %v", err)
			}
			keyUpMulti.hosting = false
			mgr.Disconnect()
		},
	}, p), true)
}

// keyUpNoteSavedSim looks at the sim saved when KeyUp was last closed: the
// home screen offers to continue it.
func keyUpNoteSavedSim(lg *log.Logger) {
	s, err := readSavedSim(savedSimFilePath(lg))
	if err != nil || s == nil || s.State == nil {
		return
	}
	keyUpSession.saved = true
	keyUpSession.savedScenario = s.State.ScenarioName
	keyUpSession.savedTime = s.State.SimTime.Time().UTC().Format("1504") + "z"
}

///////////////////////////////////////////////////////////////////////////
// The home screen and the debrief

// keyUpDrawPlaceholderBackground is the background while the live one
// (keyup_background.go) is not there yet: a dark scope with faint range
// rings.
func keyUpDrawPlaceholderBackground(dl *imgui.DrawList, pos, size imgui.Vec2) {
	dl.AddRectFilled(pos, imgui.Vec2{X: pos.X + size.X, Y: pos.Y + size.Y}, keyUpU32(imgui.Vec4{W: 1}))
	center := imgui.Vec2{X: pos.X + size.X*0.62, Y: pos.Y + size.Y*0.52}
	step := size.Y * 0.13
	for i := 1; i <= 8; i++ {
		dl.AddCircleV(center, step*float32(i), keyUpU32(imgui.Vec4{X: 0.085, Y: 0.085, Z: 0.085, W: 1}), 128, 1)
	}
}

// keyUpDrawBackdrop draws what goes behind KeyUp's screens: the live
// background (or the placeholder), darkened toward the left where the
// menu is, and black while the background changes scene.
func keyUpDrawBackdrop(dl *imgui.DrawList, pos, size imgui.Vec2, left, right float32) {
	if !keyUpBackgroundShowing() {
		keyUpDrawPlaceholderBackground(dl, pos, size)
	}
	end := imgui.Vec2{X: pos.X + size.X, Y: pos.Y + size.Y}
	// The darkening is pure black, so that it only dims what is under it:
	// a tint in it fell into bands across the screen (Sam, 14-12). The
	// faint radar green (Sam, 14-12) is one even layer on top instead,
	// the same everywhere and so without bands, and the black is made a
	// little lighter for it, so that the scope is as bright as before.
	const tint = 0.05 // (Sam, 15-12 evening: a good deal less green)
	lighter := func(a float32) float32 { return max(0, 1-(1-a)/(1-tint)) }
	left, right = lighter(left), lighter(right)
	dark := func(a float32) uint32 { return keyUpU32(imgui.Vec4{W: a}) }
	mid := imgui.Vec2{X: pos.X + size.X*0.45, Y: end.Y}
	dl.AddRectFilledMultiColor(pos, mid, dark(left), dark((left+right)/2), dark((left+right)/2), dark(left))
	dl.AddRectFilledMultiColor(imgui.Vec2{X: mid.X, Y: pos.Y}, end, dark((left+right)/2), dark(right), dark(right), dark((left+right)/2))
	if f := keyUpBackgroundFade(); f > 0 {
		dl.AddRectFilled(pos, end, keyUpU32(imgui.Vec4{W: f}))
	}
	// After the fade, so that it stays the same while scenes change.
	// (Sam, 15-12: a little less green, toward black.)
	dl.AddRectFilled(pos, end, keyUpU32(imgui.Vec4{X: 0.03, Y: 0.16, Z: 0.10, W: tint}))
}

// keyUpHomeAnim holds the home screen's small animations: how far each
// menu item is lit (0 to 1), and how far the screen has come in.
var keyUpHomeAnim struct {
	items  map[string]float32
	appear float32
}

// keyUpAnimate moves v toward target, a full step taking secs.
func keyUpAnimate(v *float32, target, secs float32) {
	step := imgui.CurrentIO().DeltaTime() / secs
	if *v < target {
		*v = min(target, *v+step)
	} else {
		*v = max(target, *v-step)
	}
}

// keyUpMenuItem draws a line of the home menu: text that lights up, with a
// blue bar sliding in at its left, when the mouse is on it (or it is the
// first line and the mouse is on none). sub, if given, is a small line
// under it.
func keyUpMenuItem(label, sub string, x, y, scale float32, first bool, alpha float32) bool {
	a := &keyUpHomeAnim
	if a.items == nil {
		a.items = map[string]float32{}
	}
	font := keyUpBoldFont(int(26 * scale))
	gui.PushFont(font)
	ts := imgui.CalcTextSize(label)
	gui.PopFont()
	h := ts.Y + 16*scale
	if sub != "" {
		h += 20 * scale
	}
	w := float32(400) * scale

	imgui.SetCursorPos(imgui.Vec2{X: x, Y: y})
	clicked := imgui.InvisibleButton("##home"+label, imgui.Vec2{X: w, Y: h})
	hovered := imgui.IsItemHovered()
	if hovered {
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	lit := a.items[label]
	keyUpAnimate(&lit, util5(hovered || (first && !keyUpHomeAnyHovered), 1, 0), 0.15)
	a.items[label] = lit

	dl := imgui.WindowDrawList()
	wp := imgui.WindowPos()
	top := imgui.Vec2{X: wp.X + x, Y: wp.Y + y}
	bar := keyUpAlpha(keyUpAccent, lit*alpha)
	dl.AddRectFilled(imgui.Vec2{X: top.X, Y: top.Y + 6*scale}, imgui.Vec2{X: top.X + 3*scale, Y: top.Y + h - 6*scale}, keyUpU32(bar))

	grey := imgui.Vec4{X: 0.68, Y: 0.71, Z: 0.74, W: alpha}
	white := imgui.Vec4{X: 1, Y: 1, Z: 1, W: alpha}
	col := imgui.Vec4{X: grey.X + (white.X-grey.X)*lit, Y: grey.Y + (white.Y-grey.Y)*lit, Z: grey.Z + (white.Z-grey.Z)*lit, W: alpha}
	tx := top.X + (18+6*lit)*scale
	gui.PushFont(font)
	dl.AddTextVec2(imgui.Vec2{X: tx, Y: top.Y + 8*scale}, keyUpU32(col), label)
	gui.PopFont()
	if sub != "" {
		gui.PushFont(gui.GetFont(gui.Fonts.RobotoMono, int(13*scale)))
		dl.AddTextVec2(imgui.Vec2{X: tx, Y: top.Y + 8*scale + ts.Y + 4*scale},
			keyUpU32(imgui.Vec4{X: 0.56, Y: 0.63, Z: 0.67, W: alpha}), sub)
		gui.PopFont()
	}
	if hovered {
		keyUpHomeAnyHoveredNext = true
	}
	return clicked
}

// Whether the mouse is on any menu item, as of the last frame (so that the
// first item lights up only when the mouse is on none).
var keyUpHomeAnyHovered, keyUpHomeAnyHoveredNext bool

func util5(b bool, x, y float32) float32 {
	if b {
		return x
	}
	return y
}

// keyUpDrawHome draws the home screen, or the debrief after End session,
// whenever no sim is running (design "Home v2").
func keyUpDrawHome(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform,
	lg *log.Logger) {
	a := &keyUpHomeAnim
	if c != nil && c.Connected() {
		a.appear = 0
		return
	}
	if mgr.KeyUpEnded != "" && !hasActiveModalDialogs() {
		uiShowModalDialog(gui.NewModalDialog(&keyUpEndedDialog{mgr.KeyUpEnded}, p), true)
		mgr.KeyUpEnded = ""
	}
	if keyUpDrawLobby(mgr, c, config, p, lg) {
		a.appear = 0
		return
	}
	vp := imgui.MainViewport()
	pos, size := vp.Pos(), vp.Size()
	keyUpPanel("##keyuphome", pos, size, imgui.Vec4{})
	defer keyUpEndPanel()
	dl := imgui.WindowDrawList()

	if keyUpSession.debrief != nil {
		keyUpDrawBackdrop(dl, pos, size, 0.82, 0.62)
		keyUpDrawDebrief(mgr, config, p, lg, size)
		return
	}
	keyUpDrawBackdrop(dl, pos, size, 0.9, 0.3)

	scale := math.Clamp(size.Y/1000, 0.75, 1.25)
	margin := 64 * scale

	// The bottom corners: the credits and where the background looks.
	gui.PushFont(keyUpFont(int(13 * scale)))
	imgui.SetCursorPos(imgui.Vec2{X: 20, Y: size.Y - 20 - imgui.TextLineHeight()})
	imgui.TextColored(imgui.Vec4{X: 0.40, Y: 0.44, Z: 0.47, W: 1}, "KeyUp · based on vice by Matt Pharr and the vice contributors ·")
	imgui.SameLine()
	imgui.TextColored(imgui.Vec4{X: 0.56, Y: 0.63, Z: 0.67, W: 1}, "About")
	if imgui.IsItemHovered() {
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	if imgui.IsItemClicked() {
		ui.showAboutDialog = true
	}
	gui.PopFont()
	// Bottom right: where the background looks, and under it the music
	// playing (Sam, 14-12: small, fading over when the track changes).
	{
		gui.PushFont(gui.GetFont(gui.Fonts.RobotoMono, int(12*scale)))
		lh := imgui.TextLineHeightWithSpacing()
		y := size.Y - 20 - imgui.TextLineHeight()
		if music, alpha := keyUpMusicNowPlaying(); music != "" {
			if alpha > 0 {
				w := imgui.CalcTextSize(music).X
				imgui.SetCursorPos(imgui.Vec2{X: size.X - 20 - w, Y: y})
				imgui.TextColored(imgui.Vec4{X: 0.34, Y: 0.38, Z: 0.41, W: alpha}, music)
			}
			y -= lh
		}
		if label := keyUpBackgroundLabel(); label != "" {
			w := imgui.CalcTextSize(label).X
			imgui.SetCursorPos(imgui.Vec2{X: size.X - 20 - w, Y: y})
			imgui.TextColored(imgui.Vec4{X: 0.40, Y: 0.44, Z: 0.47, W: 1}, label)
		}
		gui.PopFont()
	}

	// While a dialog is up (New simulation), only the background shows.
	if hasActiveModalDialogs() {
		a.appear = 0
		return
	}
	keyUpAnimate(&a.appear, 1, 0.45)
	alpha := a.appear
	rise := (1 - alpha) * 12 * scale

	// Top left: the logo and the name.
	logo := 56 * scale
	imgui.SetCursorPos(imgui.Vec2{X: margin, Y: 56*scale + rise})
	imgui.ImageWithBgV(*imgui.NewTextureRefTextureID(imgui.TextureID(ui.iconTextureID)), imgui.Vec2{X: logo, Y: logo},
		imgui.Vec2{}, imgui.Vec2{X: 1, Y: 1}, imgui.Vec4{}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: alpha})
	gui.PushFont(keyUpBoldFont(int(34 * scale)))
	imgui.SetCursorPos(imgui.Vec2{X: margin + logo + 16*scale, Y: 56*scale + rise + 4*scale})
	imgui.TextColored(imgui.Vec4{X: 1, Y: 1, Z: 1, W: alpha}, "KEYUP")
	nameH := imgui.ItemRectSize().Y
	gui.PopFont()
	gui.PushFont(gui.GetFont(gui.Fonts.RobotoMono, int(12*scale)))
	imgui.SetCursorPos(imgui.Vec2{X: margin + logo + 18*scale, Y: 56*scale + rise + 4*scale + nameH})
	imgui.TextColored(imgui.Vec4{X: 0.49, Y: 0.54, Z: 0.58, W: alpha}, "ATC TRAINER · ZME")
	gui.PopFont()

	// The menu.
	keyUpHomeAnyHovered, keyUpHomeAnyHoveredNext = keyUpHomeAnyHoveredNext, false
	y := size.Y*0.36 + rise
	first := true
	item := func(label, sub string) bool {
		clicked := keyUpMenuItem(label, sub, margin, y, scale, first, alpha)
		first = false
		y += imgui.ItemRectSize().Y + 6*scale
		return clicked
	}
	// Continue picks up a session that was not ended (KeyUp was closed in
	// it); after End session there is Play again instead: the same
	// scenario and traffic, set up in New simulation's second step
	// (Sam, 14-12).
	if keyUpSession.saved && keyUpSession.resume != nil {
		if item("Continue", keyUpSession.savedScenario+" · "+keyUpSession.savedTime) {
			keyUpSession.resume()
		}
	} else if s := config.KeyUpLastSession; s != nil && s.Scenario != "" {
		if item("Play again", s.Scenario+" · "+keyUpBestLabel(s.Preset, s.Level, s.Facility, s.Rate)) {
			keyUpPlayAgain(mgr, config, p, lg, s)
		}
	}
	if item("New simulation", "") {
		uiShowConnectDialog(mgr, true, config, p, lg)
	}
	if item("Multiplayer", "") {
		uiShowMultiplayerDialog(mgr, config, p, lg)
	}
	if item("Settings", "") {
		ui.showSettings = true
	}
	if item("Quit", "") {
		p.KeyUpRequestStop()
	}

	// Top right: the last session.
	if s := config.KeyUpLastSession; s != nil {
		keyUpDrawLastSession(s, config, size.X-margin-300*scale, 64*scale+rise, scale, alpha)
	}
}

// keyUpPlayAgain opens New simulation on its second step with the last
// session's scenario and traffic preset chosen.
func keyUpPlayAgain(mgr *client.ConnectionManager, config *Config, p platform.Platform, lg *log.Logger,
	s *KeyUpSessionSummary) {
	facility := s.Facility
	cfg := MakeNewSimConfiguration(mgr, &facility, lg)
	cfg.SetScenarioByName(s.Facility, s.Scenario)
	if cfg.ScenarioName != s.Scenario || cfg.ScenarioSpec == nil {
		uiShowConnectDialog(mgr, true, config, p, lg)
		return
	}
	switch s.Preset {
	case keyUpPresetOnly, keyUpPresetOTS, keyUpPresetSats, keyUpPresetVFR:
		keyUpApplyPreset(&cfg.ScenarioSpec.LaunchConfig, cfg.Facility, keyUpNewSimKey(cfg), s.Preset, keyUpLevelIndex(s.Level))
		config.KeyUpLastPreset, config.KeyUpLastLevel = s.Preset, keyUpLevels[keyUpLevelIndex(s.Level)]
	}
	uiShowModalDialog(gui.NewModalDialog(&ConfigurationModalClient{
		mgr:         mgr,
		lg:          lg,
		simConfig:   cfg,
		allowCancel: true,
		platform:    p,
		config:      config,
	}, p), false)
}

// keyUpDrawLastSession draws the small panel of the last session at the
// top right of the home screen.
func keyUpDrawLastSession(s *KeyUpSessionSummary, config *Config, x, y, scale, alpha float32) {
	w := 300 * scale
	dl := imgui.WindowDrawList()
	wp := imgui.WindowPos()
	mono := gui.GetFont(gui.Fonts.RobotoMono, int(12*scale))
	monoBig := gui.GetFont(gui.Fonts.RobotoMono, int(18*scale))
	label := imgui.Vec4{X: 0.49, Y: 0.54, Z: 0.58, W: alpha}
	line := keyUpU32(keyUpAlpha(keyUpLine, alpha))

	best, haveBest := config.KeyUpBests[s.Scenario]
	h := 186 * scale
	if haveBest {
		h += 36 * scale
	}
	top := imgui.Vec2{X: wp.X + x, Y: wp.Y + y}
	dl.AddRectFilled(top, imgui.Vec2{X: top.X + w, Y: top.Y + h}, keyUpU32(imgui.Vec4{X: 0.04, Y: 0.047, Z: 0.055, W: 0.8 * alpha}))
	dl.AddRectFilled(top, imgui.Vec2{X: top.X + w, Y: top.Y + 2*scale}, keyUpU32(keyUpAlpha(keyUpAccent, alpha)))

	pad := 16 * scale
	gui.PushFont(mono)
	imgui.SetCursorPos(imgui.Vec2{X: x + pad, Y: y + 12*scale})
	imgui.TextColored(label, "LAST SESSION")
	gui.PopFont()
	gui.PushFont(keyUpBoldFont(int(18 * scale)))
	imgui.SetCursorPos(imgui.Vec2{X: x + pad, Y: y + 32*scale})
	imgui.TextColored(imgui.Vec4{X: 1, Y: 1, Z: 1, W: alpha}, s.Scenario)
	gui.PopFont()

	gy := y + 66*scale
	dl.AddLine(imgui.Vec2{X: top.X, Y: wp.Y + gy}, imgui.Vec2{X: top.X + w, Y: wp.Y + gy}, line)
	cells := []struct {
		v, l string
		c    imgui.Vec4
	}{
		{keyUpDuration(s.RanFor), "ran for", keyUpText},
		{fmt.Sprint(s.Aircraft), "aircraft", keyUpText},
		{fmt.Sprint(s.CoachHints), "hints", util2(s.CoachHints > 0, keyUpWarn, keyUpText)},
	}
	for i, cell := range cells {
		cx := x + pad + float32(i)*(w-2*pad)/3
		gui.PushFont(monoBig)
		imgui.SetCursorPos(imgui.Vec2{X: cx, Y: gy + 10*scale})
		imgui.TextColored(keyUpAlpha(cell.c, alpha), cell.v)
		gui.PopFont()
		gui.PushFont(keyUpFont(int(12 * scale)))
		imgui.SetCursorPos(imgui.Vec2{X: cx, Y: gy + 36*scale})
		imgui.TextColored(label, cell.l)
		gui.PopFont()
	}
	ly := gy + 62*scale
	if haveBest {
		dl.AddLine(imgui.Vec2{X: top.X, Y: wp.Y + ly}, imgui.Vec2{X: top.X + w, Y: wp.Y + ly}, line)
		gui.PushFont(keyUpFont(int(13 * scale)))
		imgui.SetCursorPos(imgui.Vec2{X: x + pad, Y: ly + 10*scale})
		imgui.TextColored(imgui.Vec4{X: 0.56, Y: 0.63, Z: 0.67, W: alpha},
			"Best: "+keyUpBestLabel(best.Preset, best.Level, s.Facility, best.Rate)+", "+keyUpDuration(best.RanFor))
		gui.PopFont()
		ly += 36 * scale
	}
	dl.AddLine(imgui.Vec2{X: top.X, Y: wp.Y + ly}, imgui.Vec2{X: top.X + w, Y: wp.Y + ly}, line)
	gui.PushFont(keyUpFont(int(14 * scale)))
	imgui.SetCursorPos(imgui.Vec2{X: x + pad, Y: ly + 12*scale})
	imgui.TextColored(imgui.Vec4{X: 0.9, Y: 0.91, Z: 0.93, W: alpha}, "Open debrief  ›")
	if imgui.IsItemHovered() {
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	if imgui.IsItemClicked() {
		keyUpSession.debrief = s
	}
	gui.PopFont()
}

func keyUpDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	return fmt.Sprintf("%d:%02d", int(d.Hours()), int(d.Minutes())%60)
}

// keyUpDrawDebrief draws the debrief window over the home screen's
// background.
func keyUpDrawDebrief(mgr *client.ConnectionManager, config *Config, p platform.Platform, lg *log.Logger, size imgui.Vec2) {
	s := keyUpSession.debrief
	w, h := min(size.X-80, float32(1040)), min(size.Y-80, float32(660))
	x0, y0 := (size.X-w)/2, (size.Y-h)/2
	imgui.SetCursorPos(imgui.Vec2{X: x0, Y: y0})
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0.106, Y: 0.114, Z: 0.122, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.227, Y: 0.255, Z: 0.282, W: 1})
	imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 6)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{})
	imgui.BeginChildStrV("##keyupdebrief", imgui.Vec2{X: w, Y: h}, imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
	imgui.PopStyleVar()
	cdl := imgui.WindowDrawList()
	cp := imgui.WindowPos()
	// Title bar.
	cdl.AddRectFilledV(cp, imgui.Vec2{X: cp.X + w, Y: cp.Y + 36}, keyUpU32(imgui.Vec4{X: 0.165, Y: 0.322, Z: 0.533, W: 1}), 6, imgui.DrawFlagsRoundCornersTop)
	gui.PushFont(keyUpFont(16))
	imgui.SetCursorPos(imgui.Vec2{X: 16, Y: 9})
	imgui.TextUnformatted("Debrief · " + s.Scenario)
	gui.PopFont()

	pad := float32(26)
	inner := w - 2*pad

	// The numbers.
	tiles := []struct {
		label, value string
		color        imgui.Vec4
	}{
		{"Ran for", keyUpDuration(s.RanFor), keyUpText},
		{"Aircraft worked", fmt.Sprint(s.Aircraft), keyUpText},
		{"Handoffs", fmt.Sprint(s.Handoffs), keyUpText},
		{"APREQs / point outs", fmt.Sprint(s.PointOuts), keyUpText},
		{"Coach hints", fmt.Sprint(s.CoachHints), util2(s.CoachHints > 0, keyUpWarn, keyUpText)},
		{"Loss of separation", fmt.Sprint(s.LossOfSeparation), util2(s.LossOfSeparation > 0, keyUpBad, keyUpText)},
	}
	if cab := s.Cab; cab != nil {
		tiles = tiles[:1]
		for _, t := range []struct {
			label string
			n     int
			bad   bool
		}{
			{"Landings", cab.Landed, false}, {"Departures", cab.Departed, false}, {"Touch-and-goes", cab.TouchGoes, false},
			{"Go-arounds", cab.GoArounds, true}, {"Runway alerts", s.RunwayAlerts, true},
		} {
			tile := tiles[0]
			tile.label, tile.value, tile.color = t.label, fmt.Sprint(t.n), util2(t.bad && t.n > 0, keyUpWarn, keyUpText)
			tiles = append(tiles, tile)
		}
	}
	tw := (inner - 10*float32(len(tiles)-1)) / float32(len(tiles))
	for i, t := range tiles {
		tx := pad + float32(i)*(tw+10)
		ty := float32(58)
		cdl.AddRectFilledV(imgui.Vec2{X: cp.X + tx, Y: cp.Y + ty}, imgui.Vec2{X: cp.X + tx + tw, Y: cp.Y + ty + 74},
			keyUpU32(imgui.Vec4{X: 0.078, Y: 0.086, Z: 0.094, W: 1}), 6, 0)
		cdl.AddRectV(imgui.Vec2{X: cp.X + tx, Y: cp.Y + ty}, imgui.Vec2{X: cp.X + tx + tw, Y: cp.Y + ty + 74},
			keyUpU32(imgui.Vec4{X: 0.173, Y: 0.196, Z: 0.220, W: 1}), 6, 0, 1)
		gui.PushFont(keyUpFont(13))
		imgui.SetCursorPos(imgui.Vec2{X: tx + 14, Y: ty + 12})
		imgui.TextColored(keyUpMuted, t.label)
		gui.PopFont()
		gui.PushFont(keyUpBoldFont(26))
		imgui.SetCursorPos(imgui.Vec2{X: tx + 14, Y: ty + 32})
		imgui.TextColored(t.color, t.value)
		gui.PopFont()
	}

	// Where to improve, and the traffic.
	colY := float32(58 + 74 + 22)
	colH := h - colY - 70
	leftW := inner*0.58 - 10
	rightW := inner - leftW - 20

	gui.PushFont(keyUpFont(16))
	imgui.SetCursorPos(imgui.Vec2{X: pad, Y: colY})
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0.078, Y: 0.086, Z: 0.094, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.173, Y: 0.196, Z: 0.220, W: 1})
	imgui.BeginChildStrV("##keyupimprove", imgui.Vec2{X: leftW, Y: colH}, imgui.ChildFlagsBorders, 0)
	keyUpSpacedLabel("Where you can improve", keyUpLabel)
	imgui.Spacing()
	if len(s.Improve) == 0 {
		imgui.TextColored(keyUpLink, gui.Icons.CheckSquare+"  No coach hints this session.")
	}
	for _, imp := range s.Improve {
		imgui.Separator()
		imgui.Spacing()
		imgui.TextColored(util2(imp.Bad, keyUpBad, keyUpWarn), fmt.Sprintf("%dx", imp.Count))
		imgui.SameLineV(52, 0)
		imgui.BeginGroup()
		imgui.TextUnformatted(imp.Title)
		var sub []string
		if len(imp.Callsigns) > 0 {
			cs := imp.Callsigns
			if len(cs) > 6 {
				cs = append(slices.Clone(cs[:6]), "…")
			}
			sub = append(sub, strings.Join(cs, ", "))
		}
		if imp.Ref != "" {
			sub = append(sub, "7110.65 "+imp.Ref)
		}
		if len(sub) > 0 {
			imgui.PushTextWrapPosV(leftW - 20)
			imgui.TextColored(keyUpMuted, strings.Join(sub, " · "))
			imgui.PopTextWrapPos()
		}
		imgui.EndGroup()
		imgui.Spacing()
	}
	imgui.EndChild()

	imgui.SetCursorPos(imgui.Vec2{X: pad + leftW + 20, Y: colY})
	imgui.BeginGroup()
	traffic := []keyUpRow{
		{label: "Level", value: keyUpBestLabel(s.Preset, s.Level, s.Facility, s.Rate)},
		{label: "Most at once", value: fmt.Sprintf("%d aircraft", s.MostAtOnce)},
		{label: "Arrivals / departures", value: fmt.Sprintf("%d / %d", s.Arrivals, s.Departures)},
	}
	if s.Cab != nil {
		traffic = slices.Delete(traffic, 1, 2)
	}
	keyUpRowsCard("##keyuptraffic", "Traffic", traffic, rightW)
	imgui.Spacing()
	imgui.Spacing()
	if s.NewBest {
		imgui.PushStyleColorVec4(imgui.ColChildBg, keyUpAlpha(keyUpAccent, 0.1))
		imgui.PushStyleColorVec4(imgui.ColBorder, keyUpAccent)
		imgui.BeginChildStrV("##keyupnewbest", imgui.Vec2{X: rightW, Y: 128}, imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
		keyUpSpacedLabel("New personal best", keyUpLink)
		gui.PushFont(keyUpBoldFont(18))
		imgui.TextUnformatted(keyUpBestLabel(s.Preset, s.Level, s.Facility, s.Rate) + " for " + keyUpDuration(s.RanFor))
		gui.PopFont()
		imgui.PushTextWrapPosV(rightW - 16)
		imgui.TextColored(keyUpMuted, "Busier than your last best. A level counts once you hold it for at least an hour.")
		imgui.PopTextWrapPos()
		imgui.EndChild()
		imgui.PopStyleColorV(2)
	} else if s.RanFor < keyUpBestMinimum {
		imgui.PushTextWrapPosV(imgui.CursorPosX() + rightW)
		imgui.TextColored(keyUpMuted, "A personal best counts once you hold a traffic level for at least an hour.")
		imgui.PopTextWrapPos()
	}
	imgui.EndGroup()
	imgui.PopStyleColorV(2)
	gui.PopFont()

	// Buttons.
	gui.PushFont(keyUpFont(16))
	imgui.SetCursorPos(imgui.Vec2{X: w - pad - 180 - 10 - 170, Y: h - 54})
	if keyUpButton("Return to Home", keyUpSecondary, 170, 38) {
		keyUpSession.debrief = nil
	}
	imgui.SameLineV(0, 10)
	if keyUpButton("New simulation", keyUpPrimary, 180, 38) {
		keyUpSession.debrief = nil
		uiShowConnectDialog(mgr, true, config, p, lg)
	}
	gui.PopFont()

	imgui.EndChild()
	imgui.PopStyleVar()
	imgui.PopStyleColorV(2)
}
