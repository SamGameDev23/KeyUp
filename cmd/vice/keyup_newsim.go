// cmd/vice/keyup_newsim.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The New simulation window in KeyUp's style (Sam, 14-12, designs "New
// simulation, stap 1 en 2"). Step 1, the scenario: the facility on the
// left, its scenarios grouped (full TRACON, satellites, finals) in the
// middle, and what the chosen one is on the right. Step 2, the setup: the
// traffic presets as cards on the left (and "Custom" for rates of your
// own), and the session's settings on the right. Only local sims: the
// public vice server is not offered.

import (
	"fmt"
	"maps"
	"math"
	"runtime"
	"slices"
	"sort"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpNewSimSize is the size of both steps' window: most of the screen,
// up to 1500 by 860 (before the dialog scales it for the screen).
func keyUpNewSimSize(p platform.Platform) [2]float32 {
	vp := imgui.MainViewport().Size()
	dpi := util.Select(runtime.GOOS == "windows", p.DPIScale(), float32(1))
	return [2]float32{max(900, min(vp.X*0.8, 1500*dpi)/dpi), max(600, min(vp.Y*0.82, 860*dpi)/dpi)}
}

func (c *ScenarioSelectionModalClient) FixedSize() [2]float32 { return keyUpNewSimSize(c.platform) }
func (c *ScenarioSelectionModalClient) Centered() bool        { return true }
func (c *ScenarioSelectionModalClient) PushStyle()            { keyUpPushDialogStyle() }
func (c *ScenarioSelectionModalClient) PopStyle()             { keyUpPopDialogStyle() }
func (c *ConfigurationModalClient) FixedSize() [2]float32     { return keyUpNewSimSize(c.platform) }
func (c *ConfigurationModalClient) Centered() bool            { return true }
func (c *ConfigurationModalClient) PushStyle()                { keyUpPushDialogStyle() }
func (c *ConfigurationModalClient) PopStyle()                 { keyUpPopDialogStyle() }

// keyUpScenarioKind sorts a scenario into the groups of step 1 by its name.
func keyUpScenarioKind(name string) (int, string) {
	switch u := strings.ToUpper(name); {
	case strings.Contains(u, "TRACON + ATCT"):
		return keyUpKindBoth, "TRACON and tower"
	case strings.Contains(u, " TWR ") || strings.Contains(u, " TOWER ") || strings.Contains(u, " GROUND "):
		return keyUpKindCab, "Tower and ground"
	case strings.Contains(u, "SATS") || strings.Contains(u, "SATELLITE"):
		return 1, "Satellites"
	case strings.Contains(u, "FINAL"):
		return 2, "Finals"
	}
	return 0, "Full TRACON"
}

// keyUpBodyHeight is the height left for a step's contents above the
// dialog's buttons.
func keyUpBodyHeight() float32 {
	return imgui.ContentRegionAvail().Y - 84
}

// keyUpColumnHeader draws the grey header across the top of a column,
// and leaves the cursor under it.
func keyUpColumnHeader(text string) {
	wp, ws := imgui.WindowPos(), imgui.WindowSize()
	h := imgui.TextLineHeight() + 14
	imgui.WindowDrawList().AddRectFilledV(wp, imgui.Vec2{X: wp.X + ws.X, Y: wp.Y + h},
		keyUpU32(imgui.Vec4{X: 0.141, Y: 0.161, Z: 0.180, W: 1}), 6, imgui.DrawFlagsRoundCornersTop)
	imgui.SetCursorPos(imgui.Vec2{X: 14, Y: 7})
	imgui.TextColored(imgui.Vec4{X: 0.788, Y: 0.816, Z: 0.835, W: 1}, text)
	imgui.SetCursorPos(imgui.Vec2{X: 8, Y: h + 6})
}

// keyUpBeginColumn begins a bordered column of a step: its rows are inset
// from the border, and their text is in the middle of them.
func keyUpBeginColumn(id string, w, h float32) {
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0.086, Y: 0.094, Z: 0.098, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.173, Y: 0.196, Z: 0.220, W: 1})
	imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 6)
	imgui.PushStyleVarVec2(imgui.StyleVarSelectableTextAlign, imgui.Vec2{X: 0, Y: 0.5})
	// Pushed last, so that it is the one taken off again here (the text
	// alignment was, and so never applied; Sam, 15-12).
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 8, Y: 0})
	imgui.BeginChildStrV(id, imgui.Vec2{X: w, Y: h}, imgui.ChildFlagsBorders, 0)
	imgui.PopStyleVar()
}

func keyUpEndColumn() {
	imgui.EndChild()
	imgui.PopStyleVarV(2)
	imgui.PopStyleColorV(2)
}

// keyUpDrawScenarioStep draws step 1. It returns true when a scenario was
// double-clicked (go on to step 2).
func keyUpDrawScenarioStep(c *NewSimConfiguration) (enter bool) {
	if c.displayError != nil {
		imgui.TextColored(keyUpBad, c.displayError.Error())
	}
	h := keyUpBodyHeight()

	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X)
	imgui.InputTextWithHint("##keyupfilter", "Search scenarios, airports, positions…", &c.filterText, 0, nil)
	imgui.Spacing()
	h -= imgui.FrameHeightWithSpacing() + 8

	catalogs := c.selectedServer.GetScenarioCatalogs()
	matches := map[string]bool{}
	for facility, groups := range catalogs {
		for _, catalog := range groups {
			artcc := getARTCCForFacility(facility, catalog)
			for name, spec := range catalog.Scenarios {
				if scenarioMatchesFilter(c.filterText, artcc, facility, name, spec) {
					matches[facility] = true
				}
			}
		}
	}
	if len(matches) > 0 && !matches[c.Facility] {
		c.SetFacility(util.SortedMapKeys(matches)[0])
	}

	// The facilities.
	avail := imgui.ContentRegionAvail().X
	keyUpBeginColumn("##keyupfacilities", avail*0.2, h)
	keyUpColumnHeader("Facility")
	for _, facility := range util.SortedMapKeys(matches) {
		label := formatFacilityLabel(facility)
		if imgui.SelectableBoolV("  "+label+"##fac"+facility, facility == c.Facility, 0, imgui.Vec2{Y: 32}) &&
			facility != c.Facility {
			c.SetFacility(facility)
		}
	}
	keyUpEndColumn()

	// The facility's scenarios, grouped.
	imgui.SameLineV(0, 14)
	keyUpBeginColumn("##keyupscenarios", avail*0.3, h)
	keyUpColumnHeader("Scenario")
	type entry struct {
		group, name string
		kind        int
		kindName    string
	}
	var entries []entry
	for group, catalog := range c.selectedFacilityCatalogs {
		artcc := getARTCCForFacility(c.Facility, catalog)
		for name, spec := range catalog.Scenarios {
			if scenarioMatchesFilter(c.filterText, artcc, c.Facility, name, spec) {
				k, kn := keyUpScenarioKind(name)
				entries = append(entries, entry{group: group, name: name, kind: k, kindName: kn})
			}
		}
	}
	// The tower's first.
	order := func(kind int) int {
		switch kind {
		case keyUpKindCab:
			return -2
		case keyUpKindBoth:
			return -1
		}
		return kind
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].kind != entries[j].kind {
			return order(entries[i].kind) < order(entries[j].kind)
		}
		return entries[i].name < entries[j].name
	})
	lastKind := -1
	for _, e := range entries {
		if e.kind != lastKind {
			if lastKind != -1 {
				imgui.Spacing()
			}
			lastKind = e.kind
			imgui.SetCursorPosX(14)
			gui.PushFont(keyUpFont(12))
			imgui.TextColored(keyUpLabel, strings.ToUpper(e.kindName))
			gui.PopFont()
		}
		sel := e.group == c.GroupName && e.name == c.ScenarioName
		if imgui.SelectableBoolV("  "+e.name+"##scn"+e.group+"/"+e.name, sel, imgui.SelectableFlagsAllowDoubleClick,
			imgui.Vec2{Y: 30}) {
			if !sel {
				c.SetScenario(e.group, e.name)
			}
			if imgui.IsMouseDoubleClicked(imgui.MouseButtonLeft) {
				enter = true
			}
		}
	}
	keyUpEndColumn()

	// What the scenario is.
	imgui.SameLineV(0, 14)
	keyUpBeginColumn("##keyupscenarioinfo", 0, h)
	imgui.SetCursorPos(imgui.Vec2{X: 18, Y: 16})
	imgui.BeginGroup()
	w := imgui.ContentRegionAvail().X - 18
	gui.PushFont(keyUpBoldFont(22))
	imgui.TextUnformatted(c.ScenarioName)
	gui.PopFont()
	imgui.Spacing()
	if spec := c.ScenarioSpec; spec != nil {
		if spec.Description != "" {
			imgui.PushTextWrapPosV(imgui.CursorPosX() + w)
			imgui.TextColored(keyUpMuted, spec.Description)
			imgui.PopTextWrapPos()
			imgui.Spacing()
		}
		runways := func(label string, rwys []string) {
			if len(rwys) == 0 {
				return
			}
			sort.Strings(rwys)
			imgui.Separator()
			imgui.TextColored(keyUpMuted, label)
			imgui.PushTextWrapPosV(imgui.CursorPosX() + w)
			imgui.TextUnformatted(strings.Join(rwys, ", "))
			imgui.PopTextWrapPos()
			imgui.Spacing()
		}
		var arr, dep []string
		for _, r := range spec.ArrivalRunways {
			arr = append(arr, string(r.Airport)+" "+string(r.Runway))
		}
		seen := map[string]bool{}
		for _, r := range spec.DepartureRunways {
			if s := string(r.Airport) + " " + string(r.Runway); !seen[s] {
				seen[s] = true
				dep = append(dep, s)
			}
		}
		runways("Landing", arr)
		runways("Departing", dep)
	}
	imgui.EndGroup()
	keyUpEndColumn()
	return enter
}

// keyUpPresetCard draws a traffic preset as a card the width of the column
// and reports whether it was clicked.
func keyUpPresetCard(id, title, info, badge string, selected bool) bool {
	w := imgui.ContentRegionAvail().X
	start := imgui.CursorScreenPos()
	var infoH float32
	if info != "" {
		gui.PushFont(keyUpFont(14))
		infoH = imgui.CalcTextSizeV(info, false, w-28).Y + 4
		gui.PopFont()
	}
	titleH := float32(20)
	h := 12 + titleH + infoH + 12

	clicked := imgui.InvisibleButton(id, imgui.Vec2{X: w, Y: h})
	hovered := imgui.IsItemHovered()
	bg, border := imgui.Vec4{X: 0.086, Y: 0.094, Z: 0.098, W: 1}, imgui.Vec4{X: 0.173, Y: 0.196, Z: 0.220, W: 1}
	if selected {
		bg, border = keyUpAlpha(keyUpAccent, 0.12), keyUpAccent
	} else if hovered {
		bg = imgui.Vec4{X: 0.118, Y: 0.129, Z: 0.137, W: 1}
	}
	dl := imgui.WindowDrawList()
	end := imgui.Vec2{X: start.X + w, Y: start.Y + h}
	dl.AddRectFilledV(start, end, keyUpU32(bg), 6, 0)
	dl.AddRectV(start, end, keyUpU32(border), 6, 0, 1)

	imgui.SetCursorScreenPos(imgui.Vec2{X: start.X + 14, Y: start.Y + 12})
	gui.PushFont(keyUpBoldFont(16))
	imgui.TextUnformatted(title)
	gui.PopFont()
	if badge != "" {
		gui.PushFont(keyUpFont(12))
		bw := imgui.CalcTextSize(badge).X
		imgui.SetCursorScreenPos(imgui.Vec2{X: end.X - 14 - bw, Y: start.Y + 15})
		imgui.TextColored(keyUpLink, badge)
		gui.PopFont()
	}
	if info != "" {
		imgui.SetCursorScreenPos(imgui.Vec2{X: start.X + 14, Y: start.Y + 12 + titleH + 4})
		gui.PushFont(keyUpFont(14))
		imgui.PushTextWrapPosV(imgui.CursorPosX() + w - 28)
		imgui.TextColored(keyUpMuted, info)
		imgui.PopTextWrapPos()
		gui.PopFont()
	}

	imgui.SetCursorScreenPos(imgui.Vec2{X: start.X, Y: end.Y + 8})
	imgui.Dummy(imgui.Vec2{})
	return clicked
}

// keyUpLevelSlider draws the difficulty slider of a preset; it reports
// the difficulty chosen, if it changed.
func keyUpLevelSlider(level int) (int, bool) {
	l := int32(level)
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X)
	imgui.PushStyleColorVec4(imgui.ColSliderGrab, keyUpAccent)
	imgui.PushStyleColorVec4(imgui.ColSliderGrabActive, keyUpLink)
	changed := imgui.SliderIntV("##keyuplevel", &l, 0, int32(len(keyUpLevels)-1), keyUpLevels[l],
		imgui.SliderFlagsNoInput|imgui.SliderFlagsAlwaysClamp)
	imgui.PopStyleColorV(2)
	return int(l), changed && int(l) != level
}

// keyUpDrawSetupStep draws step 2.
func keyUpDrawSetupStep(c *NewSimConfiguration, p platform.Platform, config *Config) {
	key := keyUpNewSimKey(c)
	lc := &c.ScenarioSpec.LaunchConfig
	if _, seen := keyUpTrafficStates[key]; !seen {
		// The preset chosen last time, else OTS.
		// Only the presets this kind of scenario has (Sam, 16-12).
		allowed := keyUpPresetsFor(key)
		pre := config.KeyUpLastPreset
		if pre == keyUpPresetCustom || !slices.Contains(allowed, pre) {
			pre = util.Select(slices.Contains(allowed, keyUpPresetOTS), keyUpPresetOTS, allowed[0])
		}
		if pre == keyUpPresetOnly && !keyUpHasMainTraffic(lc, c.Facility, key) && slices.Contains(allowed, keyUpPresetOTS) {
			pre = keyUpPresetOTS
		}
		keyUpApplyPreset(lc, c.Facility, key, pre, keyUpLevelIndex(config.KeyUpLastLevel))
	}

	if c.displayError != nil {
		imgui.TextColored(keyUpBad, c.displayError.Error())
	}
	h := keyUpBodyHeight()
	leftW := (imgui.ContentRegionAvail().X - 18) * 0.6

	// The traffic.
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 2, Y: 2})
	imgui.BeginChildStrV("##keyuptrafficcol", imgui.Vec2{X: leftW, Y: h}, 0, 0)
	keyUpSpacedLabel("Traffic", keyUpLabel)
	imgui.Spacing()
	current := keyUpTrafficPreset(key)
	level := keyUpTrafficLevel(key)
	best, haveBest := config.KeyUpBests[c.ScenarioName]
	presets := keyUpPresetsFor(key)
	for _, pre := range presets {
		if pre == keyUpPresetOnly && !keyUpHasMainTraffic(lc, c.Facility, key) && len(presets) > 1 {
			continue
		}
		badge := ""
		if haveBest && best.Preset == pre {
			badge = "YOUR BEST"
		}
		// With Custom chosen the cards are short, so its rates show.
		info := keyUpPresetInfo(pre, c.Facility)
		switch {
		case keyUpKindOf(key) == keyUpKindCab:
			info = keyUpCabPresetInfo(pre)
		case keyUpKindOf(key) == keyUpKindFinals && pre == keyUpPresetOnly:
			info = "The final at " + string(sim.KeyUpMainAirport(c.Facility)) + ": about 65 arrivals an hour on Hard."
		case (keyUpKindOf(key) == keyUpKindConsolidated || keyUpKindOf(key) == keyUpKindBoth) && (pre == keyUpPresetOnly || pre == keyUpPresetOTS):
			info += " With diversions: 1 an hour on Medium, 2 on Hard."
		}
		if current == keyUpPresetCustom && pre != keyUpPresetCustom {
			info = ""
		}
		if keyUpPresetCard("##preset"+pre, keyUpPresetLabel(pre, c.Facility), info, badge, current == pre) {
			keyUpApplyPreset(lc, c.Facility, key, pre, level)
			config.KeyUpLastPreset = pre
		}
		// The difficulty, under the chosen preset (Sam, 15-12).
		if pre == current && pre != keyUpPresetCustom {
			if keyUpKindOf(key) == keyUpKindCab {
				imgui.Spacing()
				continue
			}
			if l, ok := keyUpLevelSlider(level); ok {
				keyUpApplyPreset(lc, c.Facility, key, pre, l)
				config.KeyUpLastLevel = keyUpLevels[l]
			}
			imgui.TextColored(keyUpMuted, fmt.Sprintf("About %.0f aircraft an hour", keyUpTrafficTotal(lc, c.Facility, key)))
			imgui.Spacing()
			imgui.Spacing()
		}
	}
	if !lc.CheckRateLimits() {
		lc.ClampRates()
		imgui.TextColored(keyUpBad, gui.Icons.ExclamationTriangle+" Rates reduced to stay within limits")
	}
	// The rates themselves, only under Custom (Sam, 15-12: the presets
	// have the difficulty instead).
	if current == keyUpPresetCustom || keyUpKindOf(key) == keyUpKindCab {
		imgui.Spacing()
		_, advanced := keyUpTrafficPanel(lc, c.Facility, key, false)
		if advanced {
			keyUpDrawViceRateTables(lc, p)
		}
	}
	imgui.EndChild()
	imgui.PopStyleVar()

	// The session.
	imgui.SameLineV(0, 18)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 2, Y: 2})
	imgui.BeginChildStrV("##keyupsessioncol", imgui.Vec2{X: 0, Y: h}, 0, 0)
	keyUpSpacedLabel("Session", keyUpLabel)
	imgui.Spacing()

	imgui.TextUnformatted("Initials")
	imgui.SameLineV(170, 0)
	imgui.SetNextItemWidth(60)
	initialsFlags := imgui.InputTextFlagsCharsUppercase | imgui.InputTextFlagsCallbackCharFilter | imgui.InputTextFlagsCallbackEdit
	imgui.InputTextWithHint("##initials", "XX", &config.ControllerInitials, initialsFlags,
		func(input imgui.InputTextCallbackData) int {
			if input.EventFlag()&imgui.InputTextFlagsCallbackCharFilter != 0 {
				if ch := input.EventChar(); ch < 'A' || ch > 'Z' {
					return 1
				}
			}
			if input.EventFlag()&imgui.InputTextFlagsCallbackEdit != 0 {
				if input.BufTextLen() > 2 {
					input.DeleteChars(2, input.BufTextLen()-2)
				}
			}
			return 0
		})
	if len(config.ControllerInitials) < 2 {
		imgui.SameLine()
		imgui.TextColored(keyUpBad, gui.Icons.ExclamationTriangle+" Two letters")
	}

	// Readback errors an hour: never at the left, more to the right (Sam,
	// 18-12: as minutes between errors, just right of "never" was an error
	// every 0.2 minutes). The sim still takes the minutes between them.
	imgui.TextUnformatted("Readback errors")
	imgui.SameLineV(170, 0)
	imgui.SetNextItemWidth(-1)
	perHour := int32(0)
	if c.PilotErrorInterval > 0 {
		perHour = int32(math.Round(60 / float64(c.PilotErrorInterval)))
	}
	if imgui.SliderIntV("##errorRate", &perHour, 0, 20, util.Select(perHour == 0, "never", "%d an hour"), imgui.SliderFlagsNone) {
		c.PilotErrorInterval = util.Select(perHour == 0, float32(0), 60/float32(perHour))
	}

	if keyUpKindOf(key) != keyUpKindCab { // there are none in the cab yet
		imgui.TextUnformatted("Emergencies")
		imgui.SameLineV(170, 0)
		imgui.SetNextItemWidth(-1)
		imgui.SliderFloatV("##emergencyRate", &lc.EmergencyAircraftRate, 0, 20,
			util.Select(lc.EmergencyAircraftRate == 0, "never", "%.1f an hour"), imgui.SliderFlagsNone)
	}

	if keyUpKindOf(key) != keyUpKindCab {
		imgui.TextUnformatted("Autotrack departures")
		imgui.SameLineV(170, 0)
		keyUpDrawAutoTrack(lc)
	}

	if strings.Contains(c.ScenarioName, "Tower") || keyUpKindOf(key) == keyUpKindBoth {
		// The same as in Settings.
		imgui.TextUnformatted("RNAV fix in SP1")
		imgui.SameLineV(170, 0)
		imgui.Checkbox("##rotg", &config.KeyUpROTGFix)
		if imgui.IsItemHovered() {
			imgui.SetTooltip("Where each RNAV departure goes off the ground, in scratchpad 1 of the surface display.\nFor the tower with the computer on ground.")
		}
	}

	imgui.TextUnformatted("Pilot reply delay")
	for i, ch := range []struct {
		label  string
		choice pilotDelayChoice
	}{
		{"Short", pilotDelaysBrief},
		{"Realistic", pilotDelaysRealistic},
		{"Custom", pilotDelaysCustom},
	} {
		imgui.SameLineV(util.Select(i == 0, float32(170), 0), 0)
		if imgui.RadioButtonBool(ch.label+"##pilotDelays", config.PilotDelayChoice == ch.choice) {
			config.PilotDelayChoice = ch.choice
		}
	}
	if config.PilotDelayChoice == pilotDelaysCustom {
		imgui.Indent()
		drawPilotDelayEditor(&config.CustomPilotDelays)
		imgui.Unindent()
	}

	imgui.Spacing()
	imgui.Spacing()
	keyUpSpacedLabel("Weather and time", keyUpLabel)
	imgui.Spacing()
	c.mu.Lock(c.lg)
	if c.fetchMETARError != nil {
		imgui.TextColored(keyUpBad, "Error: "+c.fetchMETARError.Error())
	} else if len(c.airportMETAR) > 0 {
		c.drawWeatherFilterUI()
	} else if c.weatherFilterError != "" {
		imgui.TextColored(keyUpBad, gui.Icons.ExclamationTriangle+" "+c.weatherFilterError)
		if !c.NewSimRequest.StartTime.IsZero() {
			clock := makeScenarioClock(c.ScenarioSpec)
			imgui.Text("Start time: " + clock.format(c.NewSimRequest.StartTime, "2006-01-02 15:04"))
			imgui.SameLine()
			TimeSlider(&c.NewSimRequest.StartTime, clock, timeSliderWidth)
		}
	} else {
		imgui.TextColored(keyUpMuted, "Getting the weather…")
	}
	c.mu.Unlock(c.lg)

	imgui.Spacing()
	if imgui.CollapsingHeaderBoolPtr("More###keyupmore", nil) {
		c.drawTrafficSourceUI(c.ScenarioSpec, p)
		if c.ScenarioSpec.LaunchConfig.TrafficSource == sim.TrafficSourceScenario {
			imgui.Checkbox("Ensure unique callsign suffixes", &c.NewSimRequest.EnforceUniqueCallsignSuffix)
		} else {
			c.NewSimRequest.EnforceUniqueCallsignSuffix = false
		}
	}
	imgui.EndChild()
	imgui.PopStyleVar()
}

// keyUpNewSimKey names the scenario's traffic state in the new-sim dialog.
func keyUpNewSimKey(c *NewSimConfiguration) string {
	return "new " + c.Facility + "/" + c.GroupName + "/" + c.ScenarioName
}

// keyUpNoteNewSim remembers the traffic a sim is started with, for the
// debrief and the personal best.
func keyUpNoteNewSim(c *NewSimConfiguration) {
	key := keyUpNewSimKey(c)
	keyUpNoteStart(keyUpTrafficPreset(key), keyUpTrafficLevel(key), keyUpTrafficTotal(&c.ScenarioSpec.LaunchConfig, c.Facility, key))
}

// keyUpDrawViceRateTables draws vice's own rate tables, per airport,
// runway and flow, under the Custom traffic.
func keyUpDrawViceRateTables(lc *sim.LaunchConfig, p platform.Platform) {
	imgui.Indent()
	if lc.HaveWorkedDepartures() {
		headerText := "Departures###departures"
		if lc.TrafficSource == sim.TrafficSourceScenario {
			headerText = fmt.Sprintf("Departures (Total: %d/hr)###departures", int(lc.WorkedDepartureRate()+0.5))
		}
		if imgui.CollapsingHeaderBoolPtr(headerText, nil) {
			drawDepartureUI(lc, p)
			imgui.Spacing()
		}
	}
	if lc.HaveWorkedArrivals() {
		headerText := "Arrivals###arrivals"
		if lc.TrafficSource == sim.TrafficSourceScenario {
			headerText = fmt.Sprintf("Arrivals (Total: %d/hr)###arrivals", int(lc.WorkedArrivalRate()+0.5))
		}
		if imgui.CollapsingHeaderBoolPtr(headerText, nil) {
			drawArrivalUI(lc, p)
			imgui.Spacing()
		}
	}
	if len(lc.VFRAirportRates) > 0 {
		vfrRate := util.ReduceSeq(util.SortedMapValues(lc.VFRAirportRates), 0, func(rate, sum float32) float32 {
			return sum + max(rate*lc.VFRDepartureRateScale, 0)
		})
		if imgui.CollapsingHeaderBoolPtr(fmt.Sprintf("VFR Departures (%d/hr)###vfrdepartures", int(vfrRate+0.5)), nil) {
			drawVFRDepartureUI(lc, p)
			imgui.Spacing()
		}
	}
	if lc.HaveWorkedOverflights() {
		if imgui.CollapsingHeaderBoolPtr(fmt.Sprintf("Overflights (%d/hr)###overflights", int(lc.WorkedOverflightRate()+0.5)), nil) {
			drawOverflightUI(lc, p)
			imgui.Spacing()
		}
	}
	imgui.Unindent()
}

// keyUpDrawAutoTrack picks the airports whose departures are tracked by
// themselves, as with CRC's .autotrack (Sam, 31-12), and reports whether that
// changed.
func keyUpDrawAutoTrack(lc *sim.LaunchConfig) bool {
	var airports []av.ICAOAirportCode
	on := 0
	for ap := range util.SortedMap(lc.DepartureRates) {
		if sim.KeyUpUncontrolled(ap) {
			continue // there the controller always starts the track
		}
		airports = append(airports, ap)
		if !lc.KeyUpNoAutoTrack[ap] {
			on++
		}
	}
	short := func(ap av.ICAOAirportCode) string { return strings.TrimPrefix(string(ap), "K") }
	label := "all airports"
	if on == 0 {
		label = "none"
	} else if on < len(airports) {
		var names []string
		for _, ap := range airports {
			if !lc.KeyUpNoAutoTrack[ap] {
				names = append(names, short(ap))
			}
		}
		label = strings.Join(names, ", ")
	}
	changed := false
	set := func(ap av.ICAOAirportCode, track bool) {
		// A new map: the sim may hold the old one.
		m := maps.Clone(lc.KeyUpNoAutoTrack)
		if m == nil {
			m = make(map[av.ICAOAirportCode]bool)
		}
		if track {
			delete(m, ap)
		} else {
			m[ap] = true
		}
		lc.KeyUpNoAutoTrack, changed = m, true
	}
	imgui.SetNextItemWidth(-1)
	if imgui.BeginComboV("##autotrack", label, imgui.ComboFlagsHeightLarge) {
		all := on == len(airports)
		if imgui.Checkbox("All airports", &all) {
			for _, ap := range airports {
				set(ap, all)
			}
		}
		imgui.Separator()
		for _, ap := range airports {
			track := !lc.KeyUpNoAutoTrack[ap]
			if imgui.Checkbox(short(ap), &track) {
				set(ap, track)
			}
		}
		imgui.EndCombo()
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip("Departures from the other airports show up untracked: start the track yourself with Ctrl+Shift+click.")
	}
	return changed
}
