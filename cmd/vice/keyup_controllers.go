// cmd/vice/keyup_controllers.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp controller list, as CRC's "Controllers" window (Sam, 12-12):
// the controllers online, virtual ones included, grouped by facility under
// a cyan heading ("BNA - Nashville TRACON") that folds; on each line the
// handoff ID, the position name, a dotted line and the frequency. The
// user's own positions are blue. Ctrl+L shows and hides it, as in CRC.

import (
	"fmt"
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"

	"github.com/AllenDang/cimgui-go/imgui"
)

const keyUpControllersTitle = "Controllers"

// keyUpPositionNames are the vNAS position names of the facility's
// positions, by callsign (data-api.vnas.vatsim.net, ZME).
var keyUpPositionNames = map[string]string{
	"BNA_X_DEP": "Departure Radar West",
	"BNA_Y_DEP": "Departure Radar East",
	"BNA_E_APP": "Arrival Radar East",
	"BNA_W_APP": "Arrival Radar West",
	"BNA_F_APP": "Final Radar East",
	"BNA_B_APP": "Final Radar West",
	"BNA_S_APP": "Satellite Radar East",
	"BNA_G_APP": "Satellite Radar West",
	"BNA_TWR":   "Local 1",
	"BNA_1_TWR": "Local 1",
	"BNA_2_TWR": "Local 2",
	"BNA_GND":   "Ground",
	"BNA_DEL":   "Clearance",
	// M03 TRACON SOP 2-2-1, MEM ATCT SOP 2-1-1.
	"MEM_E_APP": "Arrival Radar East",
	"MEM_W_APP": "Arrival Radar West",
	"MEM_F_APP": "Final Radar West",
	"MEM_M_APP": "Final Radar East",
	"MEM_N_APP": "Final Radar 9/27",
	"MEM_V_DEP": "Departure Radar East",
	"MEM_A_DEP": "Departure Radar West",
	"MEM_1_TWR": "Local 1",
	"MEM_2_TWR": "Local 2",
	"MEM_3_TWR": "Local 3",
	"MEM_1_GND": "Ground 1",
	"MEM_2_GND": "Ground 2",
	"MEM_3_GND": "Ground 3",
	"MEM_DEL":   "Clearance",
}

// keyUpPositionSymbols are the STARS symbols of positions that share one
// with another position, and so go by another name in the sim: at Memphis
// ground and clearance have those of the tower (MEM ATCT SOP 2-1-1).
var keyUpPositionSymbols = map[string]string{
	"MEM_1_GND": "1T",
	"MEM_2_GND": "2T",
	"MEM_3_GND": "3T",
	"MEM_DEL":   "1T",
}

// keyUpFacilityNames are the names of the facilities as CRC heads them.
var keyUpFacilityNames = map[string]string{
	"BNA": "Nashville TRACON/ATCT",
	"ZME": "Memphis ARTCC",
	"HOP": "Campbell RAPCON",
	"MQY": "Smyrna ATCT",
	"JWN": "John Tune ATCT",
	"MEM": "Memphis ATCT",
	"M03": "Memphis TRACON",
	"OLV": "Olive Branch ATCT",
	"NQA": "Millington ATCT",
}

// keyUpTowerLines are the towers on the landline (KeyUp's own, not vice
// controllers), shown when their airport is in the scenario.
var keyUpTowerLines = []struct {
	airport  av.ICAOAirportCode
	facility string
	id, name string
	freq     string
}{
	{"KBNA", "BNA", "1T", "Local 1", "118.600"}, // in the BNA group, below the TRACON
	{"KMQY", "MQY", "", "Local", "118.500"},
	{"KJWN", "JWN", "", "Local", "119.450"},
	{"KOLV", "OLV", "", "Local", "125.720"},
	{"KNQA", "NQA", "", "Local", "120.250"},
}

type keyUpControllerLine struct {
	id, name, freq, tooltip string
	mine, secondary         bool
}

var (
	keyUpControllersFolded = map[string]bool{}
	keyUpControllersFont   *gui.Font // keyUpWindowFont
)

// keyUpControllerFacility is the facility a controller belongs to: the
// first part of its callsign ("BNA_X_DEP", "ZME 22 Razorback").
func keyUpControllerFacility(ctrl *av.Controller, facility string) string {
	f := strings.FieldsFunc(ctrl.Callsign, func(r rune) bool { return r == '_' || r == ' ' })
	if len(f) > 1 && f[0] == "MEM" && (f[len(f)-1] == "APP" || f[len(f)-1] == "DEP") {
		return "M03" // the TRACON, apart from the tower
	}
	if len(f) > 0 && len(f[0]) == 3 {
		return strings.ToUpper(f[0])
	}
	if ctrl.ERAMFacility {
		return "ZME"
	}
	return facility
}

// keyUpSameFacility reports whether two of the list's facilities work
// together as one: a TRACON and the tower below it.
func keyUpSameFacility(a, b string) bool {
	up := func(f string) string { return util.Select(f == "M03", "MEM", f) }
	return up(a) == up(b)
}

// keyUpControllerName is the position name: the vNAS name for the
// facility's positions, the sector name for center ("Razorback").
func keyUpControllerName(ctrl *av.Controller) string {
	if n, ok := keyUpPositionNames[ctrl.Callsign]; ok {
		return n
	}
	if f := strings.Fields(ctrl.Callsign); ctrl.ERAMFacility && len(f) >= 3 {
		return strings.Join(f[2:], " ")
	}
	if ctrl.RadioName != "" {
		return ctrl.RadioName
	}
	return ctrl.Callsign
}

// keyUpCombinedOn reports whether a position is worked at another one: each
// controller has one frequency, that of the highest position (Sam, 1-1),
// and one for the cab's other half: local and ground stay apart.
func keyUpCombinedOn(ss *client.SimState, pos sim.ControlPosition) bool {
	if ss.KeyUpCab != nil && ss.KeyUpCab.Cover[sim.TCP(pos)] == sim.TCP(pos) {
		return false
	}
	for _, cons := range ss.CurrentConsolidation {
		if cons.PrimaryTCP != pos && cons.ControlsPosition(pos) {
			return true
		}
	}
	return false
}

func keyUpDrawControllerList(c *client.ControlClient, config *Config, p platform.Platform) {
	io := imgui.CurrentIO()
	if io.KeyCtrl() && !io.KeyShift() && imgui.IsKeyPressedBool(imgui.KeyL) {
		config.KeyUpShowControllers = !config.KeyUpShowControllers
	}
	docked := keyUpDocked(displayControllers) // in a box
	if (!config.KeyUpShowControllers && !docked) || c == nil {
		return
	}

	// The lines, by facility.
	groups := map[string][]keyUpControllerLine{}
	var order []string
	add := func(fac string, l keyUpControllerLine) {
		if _, ok := groups[fac]; !ok {
			order = append(order, fac)
		}
		groups[fac] = append(groups[fac], l)
	}
	// Sam, 14-12: of the positions the user works, only the user's own
	// (primary) one; the ones consolidated into it are not listed. Listed
	// too: the online center, and the approach, departure and tower
	// positions of the user's own facility that someone else (the sim)
	// works, as the other finals in a finals scenario; not the satellite
	// airports' towers (Sam, 14-12).
	primary := c.State.PrimaryPositionForTCW(c.State.UserTCW)
	var ownFacility string
	if ctrl := c.State.Controllers[primary]; ctrl != nil {
		ownFacility = keyUpControllerFacility(ctrl, c.State.Facility)
	}
	var positions []sim.ControlPosition
	for pos, ctrl := range c.State.Controllers {
		switch {
		case pos == primary:
		case keyUpCombinedOn(&c.State, pos):
			continue // somebody has it with a position of their own (Sam, 1-1)
		case c.State.KeyUpCab != nil && c.State.KeyUpCab.Cover[sim.TCP(pos)] == sim.TCP(pos):
			// Ground and local, whoever works them.
		case c.State.KeyUpCab != nil && c.State.KeyUpCab.Cover[sim.TCP(pos)] != "":
			continue // combined with the one that is there
		case c.State.UserControlsPosition(pos):
			continue
		case slices.Contains(c.State.KeyUpVirtualOnline, pos):
		case ctrl != nil && !ctrl.ERAMFacility && ownFacility != "" &&
			keyUpSameFacility(keyUpControllerFacility(ctrl, c.State.Facility), ownFacility) &&
			(strings.HasSuffix(ctrl.Callsign, "_APP") || strings.HasSuffix(ctrl.Callsign, "_DEP") ||
				strings.HasSuffix(ctrl.Callsign, "_TWR")):
		default:
			continue
		}
		positions = append(positions, pos)
	}
	slices.Sort(positions)
	// The user's primary position first.
	if i := slices.Index(positions, primary); i > 0 {
		positions = append([]sim.ControlPosition{primary}, slices.Delete(positions, i, i+1)...)
	}
	for _, pos := range positions {
		ctrl := c.State.Controllers[pos]
		if ctrl == nil || ctrl.Frequency == 0 {
			continue
		}
		mine := c.State.UserControlsPosition(pos)
		add(keyUpControllerFacility(ctrl, c.State.Facility), keyUpControllerLine{
			id:        util.Select(keyUpPositionSymbols[ctrl.Callsign] != "", keyUpPositionSymbols[ctrl.Callsign], ctrl.ERAMID()),
			name:      keyUpControllerName(ctrl),
			freq:      fmt.Sprintf("%.3f", float32(ctrl.Frequency)/1000),
			tooltip:   ctrl.Callsign + " (" + ctrl.RadioName + ")",
			mine:      mine,
			secondary: false,
		})
	}
	for _, t := range keyUpTowerLines {
		if _, ok := c.State.Airports[t.airport]; !ok {
			continue
		}
		if t.id != "" && slices.ContainsFunc(groups[t.facility], func(l keyUpControllerLine) bool { return l.id == t.id }) {
			continue
		}
		add(t.facility, keyUpControllerLine{id: t.id, name: t.name, freq: t.freq, tooltip: t.facility + "_TWR"})
	}
	// Center first, then the user's facility, then the towers (Sam,
	// 14-12).
	rank := func(f string) int {
		switch {
		case f == "ZME":
			return 0
		case len(groups[f]) > 0 && groups[f][0].mine:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(order, func(a, b string) int { return rank(a) - rank(b) })

	// Small, as in CRC, so that more fits (Sam, 14-12).
	if font := keyUpWindowFont(); font != nil {
		gui.PushFont(font)
		defer gui.PopFont()
	}
	show := true
	if docked {
		if !keyUpBeginDock(displayControllers) {
			return
		}
	} else {
		applyPinWindowClass(keyUpControllersTitle, config, p)
		imgui.SetNextWindowSizeV(imgui.Vec2{X: 280, Y: 260}, imgui.CondFirstUseEver)
		keyUpCabWindowPos(-294, 300)
		keyUpPlaceSmall(displayControllers)
		imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: 200, Y: 60}, imgui.Vec2{X: 4096, Y: 4096})
		imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{X: 0, Y: 0, Z: 0, W: 1})
		defer imgui.PopStyleColor()
		imgui.BeginV(keyUpControllersTitle, &show, 0)
		drawPinButton(keyUpControllersTitle, config.UnpinnedWindows, p)
	}

	cyan := imgui.Vec4{X: 0.20, Y: 0.85, Z: 0.95, W: 1}
	white := imgui.Vec4{X: 0.92, Y: 0.92, Z: 0.92, W: 1}
	blue := imgui.Vec4{X: 0.35, Y: 0.65, Z: 1.0, W: 1}
	gray := imgui.Vec4{X: 0.45, Y: 0.45, Z: 0.45, W: 1}
	dl := imgui.WindowDrawList()
	// Close together, as in CRC (Sam, 14-12: lots of room between the
	// facilities, folded most of all); a little room after an open one.
	// (Taken off again before End: deferred, it came after End, and imgui
	// stops the program on that; Sam, 15-12.)
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.Vec2{X: imgui.CurrentStyle().ItemSpacing().X, Y: 1})
	for gi, fac := range order {
		if gi > 0 && !keyUpControllersFolded[order[gi-1]] {
			imgui.Dummy(imgui.Vec2{X: 1, Y: 3})
		}
		folded := keyUpControllersFolded[fac]
		head := "    " + fac
		if n, ok := keyUpFacilityNames[fac]; ok {
			head += " - " + n
		}
		if folded {
			head += fmt.Sprintf(" (%d)", len(groups[fac]))
		}
		imgui.PushStyleColorVec4(imgui.ColText, cyan)
		if imgui.SelectableBool(head + "##ctl" + fac) {
			keyUpControllersFolded[fac] = !folded
		}
		imgui.PopStyleColor()
		// The arrow: up while open, down while folded, as in CRC.
		{
			mn, mx := imgui.ItemRectMin(), imgui.ItemRectMax()
			h := mx.Y - mn.Y
			cx, cy, r := mn.X+h*0.45, mn.Y+h/2, h*0.22
			col := imgui.ColorConvertFloat4ToU32(cyan)
			if folded {
				dl.AddTriangleFilled(imgui.Vec2{X: cx - r, Y: cy - r*0.6}, imgui.Vec2{X: cx + r, Y: cy - r*0.6}, imgui.Vec2{X: cx, Y: cy + r*0.8}, col)
			} else {
				dl.AddTriangleFilled(imgui.Vec2{X: cx - r, Y: cy + r*0.6}, imgui.Vec2{X: cx, Y: cy - r*0.8}, imgui.Vec2{X: cx + r, Y: cy + r*0.6}, col)
			}
		}
		if folded {
			continue
		}
		for _, l := range groups[fac] {
			col := white
			if l.mine {
				col = blue
			}
			if l.secondary {
				col.W = 0.7
			}
			// The row is drawn, not laid out, so that a narrow window cuts
			// the name instead of pushing the frequency over it (Sam,
			// 14-12).
			rowMin := imgui.CursorScreenPos()
			right := rowMin.X + imgui.ContentRegionAvail().X
			lineH := imgui.TextLineHeight()
			ccol := imgui.ColorConvertFloat4ToU32(col)
			x := rowMin.X + 14
			dl.AddTextVec2(imgui.Vec2{X: x, Y: rowMin.Y}, ccol, l.id)
			x += imgui.CalcTextSize("WWW").X
			freqW := imgui.CalcTextSize(l.freq).X
			dl.AddTextVec2(imgui.Vec2{X: right - freqW, Y: rowMin.Y}, ccol, l.freq)
			name := l.name
			room := right - freqW - 8 - x
			for name != "" && imgui.CalcTextSize(name).X > room {
				name = strings.TrimSuffix(name[:len(name)-1], " ")
				if name != "" && imgui.CalcTextSize(name+"...").X <= room {
					name += "..."
					break
				}
			}
			dl.AddTextVec2(imgui.Vec2{X: x, Y: rowMin.Y}, ccol, name)
			nameEnd := x + imgui.CalcTextSize(name).X
			y := rowMin.Y + lineH - 3
			// The dotted line between the name and the frequency.
			for dx := nameEnd + 5; dx < right-freqW-5; dx += 3 {
				dl.AddRectFilled(imgui.Vec2{X: dx, Y: y}, imgui.Vec2{X: dx + 1, Y: y + 1}, imgui.ColorConvertFloat4ToU32(gray))
			}
			imgui.Dummy(imgui.Vec2{X: 1, Y: lineH})
			if l.tooltip != "" && imgui.IsWindowHovered() && imgui.IsMouseHoveringRect(rowMin, imgui.Vec2{X: right, Y: y + 3}) {
				imgui.SetTooltip(l.tooltip)
			}
		}
	}
	imgui.PopStyleVar()
	if docked {
		keyUpEndDock()
		return
	}
	imgui.End()
	if !show {
		config.KeyUpShowControllers = false
	}
}

// keyUpWindowFont is the font of KeyUp's small windows (the controller
// list, messages and the coach; Sam, 14-12: the same in all of them):
// Segoe UI 12, as in CRC.
func keyUpWindowFont() *gui.Font {
	if keyUpControllersFont == nil {
		if keyUpControllersFont = gui.GetFont(gui.KeyUpUIFont, 12); keyUpControllersFont == nil {
			keyUpControllersFont = gui.GetFont(gui.Fonts.RobotoRegular, 12)
		}
	}
	return keyUpControllersFont
}

// keyUpPendingSizes are window sizes to set once (the messages and coach
// windows were large; Sam, 14-12), by window title.
var keyUpPendingSizes = map[string]imgui.Vec2{}

// keyUpApplyPendingSize sets the size of the window begun next, if one is
// waiting for it.
func keyUpApplyPendingSize(title string) {
	if sz, ok := keyUpPendingSizes[title]; ok {
		imgui.SetNextWindowSize(sz)
		delete(keyUpPendingSizes, title)
	}
}
