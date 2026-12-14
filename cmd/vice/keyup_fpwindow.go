// cmd/vice/keyup_fpwindow.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp flight plan window, laid out like CRC's Flight Plan Editor:
// Ctrl+click on a track opens it for that aircraft. There is one window;
// opening another aircraft's plan switches it. AID, CID and BCN can't be
// edited (the button next to BCN reshuffles the code); everything else can.
// Amend changes ATC's flight plan (the strip) only, not what the pilot
// flies. An aircraft without a flight plan (a VFR) gets an empty one to
// fill in and create. The window can be resized: the RTE and RMK boxes
// grow with it, the text stays the same size.

import (
	"hash/fnv"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"

	"github.com/AllenDang/cimgui-go/imgui"
)

type keyUpFlightPlanWindow struct {
	open     bool
	callsign av.ADSBCallsign
	acid     sim.ACID // of the plan shown; "" when there is none yet
	cid      string
	bcn      string

	typ, eqp, dep, dest, spd, alt, rte, rmk string

	// The plan as loaded: Update toggles the rules when they are set to
	// the current ones, and resets the count when the type is set.
	loadedRules         av.FlightRules
	loadedTyp, loadedEq string
	loadedCount         int

	// An error from the last Amend/Create/reshuffle, shown on the button.
	errorText  string
	errorUntil time.Time

	// newCode is set while a new beacon code is on its way; the window
	// picks it up once the sim state has it.
	newCode bool

	// editing is the field being typed in (its box is blue); focus is a
	// field whose box was clicked, to get the keyboard.
	editing, focus string
}

var (
	keyUpFP          keyUpFlightPlanWindow
	keyUpFPFont      *gui.Font // title, labels, Amend
	keyUpFPValueFont *gui.Font // what is in the fields

	// The routes and altitudes the window made up for aircraft whose plan
	// lacks them, so they stay the same when it is opened again.
	keyUpGeneratedRoutes    = make(map[av.ADSBCallsign]string)
	keyUpGeneratedAltitudes = make(map[av.ADSBCallsign]int)
)

// The window's font sizes, measured from CRC's (its digits are 10 px
// tall in the fields, its labels and title 8 px): the title, labels and
// Amend, and the fields' text. The layout is measured in the first.
const (
	keyUpFPFontSize      = 12
	keyUpFPValueFontSize = 14
	keyUpFPLayoutSize    = 12
	// keyUpFPFieldH is a field's height, borders included (CRC: 18 px
	// inside), and keyUpFPTextY where its text starts in it.
	keyUpFPFieldH = 20
	keyUpFPTextY  = -1 // centered: 4 px above and below the digits (Sam)
)

// The colors of CRC's window, measured from it.
var (
	keyUpFPBlack  = imgui.Vec4{X: 0, Y: 0, Z: 0, W: 1}
	keyUpFPWindow = imgui.Vec4{X: 0.035, Y: 0.035, Z: 0.035, W: 1}
	keyUpFPTitle  = imgui.Vec4{X: 0.075, Y: 0.075, Z: 0.075, W: 1}
	keyUpFPBorder = imgui.Vec4{X: 0.20, Y: 0.20, Z: 0.20, W: 1}
	keyUpFPLabel  = imgui.Vec4{X: 0.85, Y: 0.85, Z: 0.85, W: 1}
	keyUpFPValue  = imgui.Vec4{X: 126.0 / 255, Y: 180.0 / 255, Z: 234.0 / 255, W: 1} // CRC's
	keyUpFPActive = keyUpFPValue                                                     // border of the field typed in: the same blue as the text
	keyUpFPNone   = imgui.Vec4{}
	keyUpFPButton = imgui.Vec4{X: 0.24, Y: 0.42, Z: 0.70, W: 1}
	keyUpFPDim    = imgui.Vec4{X: 0.70, Y: 0.70, Z: 0.70, W: 1}
	keyUpFPError  = imgui.Vec4{X: 0.95, Y: 0.40, Z: 0.35, W: 1}
)

// load fills the window from the aircraft's flight plan.
func (w *keyUpFlightPlanWindow) load(c *client.ControlClient, callsign av.ADSBCallsign) {
	*w = keyUpFlightPlanWindow{open: true, callsign: callsign}
	fp := keyUpFindFlightPlan(c, callsign, sim.ACID(callsign))
	if fp == nil {
		return
	}
	trk := c.State.Tracks[callsign]

	w.acid = fp.ACID
	w.cid = fp.CID
	if fp.AssignedSquawk != 0 {
		w.bcn = fp.AssignedSquawk.String()
	}
	w.typ = fp.AircraftType
	w.eqp = fp.EquipmentSuffix
	if w.eqp == "" && fp.AircraftType != "" {
		w.eqp = keyUpEquipmentSuffix(fp.AircraftType)
	}
	w.dep = string(fp.DepartureAirport)
	w.dest = string(fp.ArrivalAirport)
	if fp.CruiseSpeed > 0 {
		w.spd = strconv.Itoa(fp.CruiseSpeed)
	}
	w.alt = keyUpFormatAltitude(fp.Rules, keyUpFiledAltitude(callsign, fp, trk))
	w.rte = keyUpDisplayRoute(callsign, fp, trk)
	w.rmk = fp.Remarks
	w.loadedRules, w.loadedTyp, w.loadedEq, w.loadedCount = fp.Rules, fp.AircraftType, fp.EquipmentSuffix, fp.AircraftCount
}

// keyUpFindFlightPlan returns the aircraft's flight plan: the one of its
// track, or else an unassociated one with the ACID.
func keyUpFindFlightPlan(c *client.ControlClient, callsign av.ADSBCallsign, acid sim.ACID) *sim.FlightPlan {
	if trk, ok := c.State.Tracks[callsign]; ok && trk.FlightPlan != nil {
		return trk.FlightPlan
	}
	for _, fp := range c.State.UnassociatedFlightPlans {
		if fp.ACID == acid {
			return fp
		}
	}
	return nil
}

// keyUpEquipmentSuffix is the suffix a flight plan without one shows: L
// (RNAV, RVSM) for jets and turboprops, G (GPS) for pistons.
func keyUpEquipmentSuffix(aircraftType string) string {
	if perf, ok := db.DB.AircraftPerformance[aircraftType]; ok && perf.Engine.AircraftType == "P" {
		return "G"
	}
	return "L"
}

// keyUpDisplayRoute is the route the window shows. vice gives many IFR
// flights only "/. STAR" (from present position, then the STAR); those get
// a made-up route that looks filed: a VOR or two between the departure
// and destination airports, the fix the aircraft comes in over, the STAR.
// Never for a pop-up, whose plan is the controller's own, and never from
// the fixes of an approach the aircraft was given (Sam, 10-12: N4744L
// showed UROGE JOGUB WEPKA, the RNAV 1 approach at M54).
func keyUpDisplayRoute(callsign av.ADSBCallsign, fp *sim.FlightPlan, trk *sim.Track) string {
	route := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(fp.Route), "/."))
	if fp.Rules != av.FlightRulesIFR || trk == nil || trk.KeyUpPopup || len(strings.Fields(route)) > 1 {
		return route
	}
	if r, ok := keyUpGeneratedRoutes[callsign]; ok {
		return r
	}

	var fixes []string
	for _, fix := range trk.RouteFixes {
		if trk.Approach != "" {
			break // the route fixes are the approach's now
		}
		if fix == "" || strings.HasPrefix(fix, "_") || fix == string(fp.ArrivalAirport) ||
			fix == string(fp.DepartureAirport) || fix == route {
			continue
		}
		fixes = append(fixes, fix)
	}
	var words []string
	switch {
	case route != "" || trk.STAR != "":
		star := keyUpOr(route, trk.STAR)
		entry := ""
		if len(fixes) > 0 {
			entry = fixes[0]
		}
		words = append(words, keyUpEnrouteVORs(trk.DepartureAirportLocation, trk.ArrivalAirportLocation, entry)...)
		if entry != "" {
			words = append(words, entry)
		}
		words = append(words, star)
	case trk.SID != "":
		words = append(words, trk.SID)
		words = append(words, fixes[:min(len(fixes), 4)]...)
	default:
		words = append(words, keyUpEnrouteVORs(trk.DepartureAirportLocation, trk.ArrivalAirportLocation, "")...)
		words = append(words, fixes[:min(len(fixes), 3)]...)
	}
	r := strings.Join(words, " ")
	if r == "" {
		return route
	}
	keyUpGeneratedRoutes[callsign] = r
	return r
}

// keyUpEnrouteVORs returns VORs near the line between two airports, in
// order: none for a short flight, one or two for longer ones.
func keyUpEnrouteVORs(from, to math.Point2LL, skip string) []string {
	if from.IsZero() || to.IsZero() {
		return nil
	}
	dist := math.NMDistance2LL(from, to)
	var at []float32
	switch {
	case dist < 100:
		return nil
	case dist < 300:
		at = []float32{0.5}
	default:
		at = []float32{0.3, 0.65}
	}
	var vors []string
	for _, t := range at {
		p := math.Point2LL(math.Lerp2f(t, from, to))
		best, bestDist := "", float32(45) // nm
		for id, nav := range db.DB.Navaids {
			if nav.Type != "VOR" || len(id) != 3 || id == skip {
				continue
			}
			if d := math.NMDistance2LL(p, nav.Location); d < bestDist {
				best, bestDist = id, d
			}
		}
		if best != "" && (len(vors) == 0 || vors[len(vors)-1] != best) {
			vors = append(vors, best)
		}
	}
	return vors
}

// keyUpFiledAltitude is the altitude the window shows as filed. vice gives
// arrivals the altitude they come in at, which isn't what a pilot files;
// they get a cruise altitude for their type and the distance they fly, by
// the hemispheric rule (eastbound odd, westbound even thousands).
func keyUpFiledAltitude(callsign av.ADSBCallsign, fp *sim.FlightPlan, trk *sim.Track) int {
	if fp.Rules != av.FlightRulesIFR || fp.TypeOfFlight != av.FlightTypeArrival || trk == nil ||
		trk.DepartureAirportLocation.IsZero() || trk.ArrivalAirportLocation.IsZero() {
		return fp.RequestedAltitude
	}
	if alt, ok := keyUpGeneratedAltitudes[callsign]; ok {
		return alt
	}

	h := fnv.New64a()
	h.Write([]byte(callsign))
	r := rand.New(rand.NewPCG(h.Sum64(), 1))
	pick := func(lo, hi int) int { return lo + r.IntN(hi-lo+1) } // thousands of feet

	dist := math.NMDistance2LL(trk.DepartureAirportLocation, trk.ArrivalAirportLocation)
	engine := "J"
	if perf, ok := db.DB.AircraftPerformance[fp.AircraftType]; ok {
		engine = perf.Engine.AircraftType
	}
	var k int
	switch engine {
	case "P":
		switch {
		case dist < 60:
			k = pick(3, 5)
		case dist < 150:
			k = pick(5, 9)
		default:
			k = pick(7, 12)
		}
	case "T":
		switch {
		case dist < 100:
			k = pick(9, 15)
		default:
			k = pick(17, 25)
		}
	default:
		switch {
		case dist < 150:
			k = pick(20, 26)
		case dist < 300:
			k = pick(27, 33)
		default:
			k = pick(33, 39)
		}
	}
	// Magnetic course near enough: true course plus the variation is not
	// needed for picking odd or even.
	course := math.Heading2LL(trk.DepartureAirportLocation, trk.ArrivalAirportLocation)
	eastbound := float32(course) < 180
	if (k%2 == 1) != eastbound {
		k++
	}
	alt := k * 1000
	keyUpGeneratedAltitudes[callsign] = alt
	return alt
}

// keyUpFormatAltitude writes a filed altitude as CRC does: "110" for IFR,
// "VFR/025" for VFR, in hundreds of feet.
func keyUpFormatAltitude(rules av.FlightRules, alt int) string {
	if rules == av.FlightRulesVFR {
		if alt == 0 {
			// Empty, not "VFR": a plan a started track made has no
			// altitude yet, and an empty field is VFR anyway (Sam).
			return ""
		}
		return "VFR/" + keyUpLeftPad(strconv.Itoa(alt/100), 3)
	}
	if alt == 0 {
		return ""
	}
	return keyUpLeftPad(strconv.Itoa(alt/100), 3)
}

func keyUpLeftPad(s string, n int) string {
	for len(s) < n {
		s = "0" + s
	}
	return s
}

// keyUpParseAltitude reads an altitude as CRC writes it: "VFR/025" or "VFR"
// is VFR, a number of hundreds of feet is IFR.
func keyUpParseAltitude(s string) (av.FlightRules, int, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	rules := av.FlightRulesIFR
	if rest, ok := strings.CutPrefix(s, "VFR"); ok {
		rules = av.FlightRulesVFR
		s = strings.TrimPrefix(rest, "/")
	}
	if s == "" {
		return rules, 0, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 600 {
		return rules, 0, false
	}
	return rules, n * 100, true
}

// keyUpLimitAltitude keeps what is typed in ALT to what CRC takes: up to
// three digits of hundreds of feet, or VFR with up to three after "VFR/".
func keyUpLimitAltitude(s string) string {
	digits := func(t string) string {
		var d []byte
		for i := 0; i < len(t) && len(d) < 3; i++ {
			if t[i] >= '0' && t[i] <= '9' {
				d = append(d, t[i])
			}
		}
		return string(d)
	}
	// How much of "VFR/" it starts with. Typed before an altitude that is
	// already there ("030" → "V030" → ... → "VFR/030") the altitude stays
	// (Sam, 12-12: the V was taken away).
	n := 0
	for n < len(s) && n < 4 && s[n] == "VFR/"[n] {
		n++
	}
	switch {
	case n == 0:
		return digits(s)
	case n == 4:
		return "VFR/" + digits(s[4:])
	case n == 3 && digits(s[3:]) != "":
		// No "/" put in for the controller: the cursor would jump (Sam,
		// 12-12). "VFR070" is read as VFR/070.
		return "VFR" + digits(s[3:])
	default:
		return s[:n] + digits(s[n:]) // V, VF, VFR: on the way to VFR/
	}
}

func keyUpUpper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// keyUpOneLine makes the text of a multi-line box one line.
func keyUpOneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// keyUpOr returns s, or alt if s is empty.
func keyUpOr(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// spec returns the flight plan the window's fields give.
func (w *keyUpFlightPlanWindow) spec() (sim.FlightPlanSpecifier, string) {
	var spec sim.FlightPlanSpecifier
	creating := w.acid == ""
	if creating {
		spec.ACID.Set(sim.ACID(w.callsign))
	}
	if creating && keyUpUpper(w.typ) == "" {
		// An empty plan, to fill in later: nothing about the aircraft.
	} else if creating || keyUpUpper(w.typ) != w.loadedTyp || keyUpUpper(w.eqp) != w.loadedEq {
		spec.AircraftType.Set(keyUpUpper(w.typ))
		spec.EquipmentSuffix.Set(keyUpUpper(w.eqp))
		if !creating && w.loadedCount > 1 {
			spec.AircraftCount.Set(w.loadedCount)
		}
	}
	spec.DepartureAirport.Set(av.ICAOAirportCode(keyUpUpper(w.dep)))
	spec.ArrivalAirport.Set(av.ICAOAirportCode(keyUpUpper(w.dest)))
	if s := strings.TrimSpace(w.spd); s != "" {
		spd, err := strconv.Atoi(s)
		if err != nil || spd < 0 {
			return spec, "SPD must be a number"
		}
		spec.CruiseSpeed.Set(spd)
	}
	rules, alt, ok := keyUpParseAltitude(w.alt)
	if !ok {
		return spec, "ALT: hundreds of feet (110) or VFR/025"
	}
	if strings.TrimSpace(w.alt) == "" {
		// Without an altitude a new plan is VFR, and gets a VFR code; an
		// existing plan keeps its rules (a VFR plan shows an empty ALT).
	} else if creating || rules != w.loadedRules {
		spec.Rules.Set(rules)
	}
	spec.RequestedAltitude.Set(alt)
	spec.Route.Set(keyUpUpper(keyUpOneLine(w.rte)))
	spec.Remarks.Set(keyUpOneLine(w.rmk))
	return spec, ""
}

// saved notes that the fields are now the flight plan. (The sim state
// that the window loads from may not have the change yet.)
func (w *keyUpFlightPlanWindow) saved() {
	if strings.TrimSpace(w.alt) != "" {
		w.loadedRules, _, _ = keyUpParseAltitude(w.alt)
	}
	if w.acid == "" {
		if strings.TrimSpace(w.alt) == "" {
			w.loadedRules = av.FlightRulesVFR // as spec() left it
		}
		w.acid = sim.ACID(w.callsign)
		w.newCode = true // pick up the code it got
	}
	w.loadedTyp, w.loadedEq = keyUpUpper(w.typ), keyUpUpper(w.eqp)
	w.errorText = ""
}

// showError makes the Amend/Create button red for a moment, with the
// error as its tooltip.
func (w *keyUpFlightPlanWindow) showError(text string) {
	w.errorText, w.errorUntil = text, time.Now().Add(6*time.Second)
}

// keyUpIsWarning reports whether err only warns: vice saves the flight
// plan and then reports an aircraft type it doesn't know.
func keyUpIsWarning(err error) bool {
	return err.Error() == sim.ErrIllegalACType.Error()
}

// keyUpDrawFlightPlanWindow draws the flight plan window, if it is open.
func keyUpDrawFlightPlanWindow(c *client.ControlClient, config *Config, p platform.Platform) {
	if cs := scope.KeyUpTakeFlightPlanRequest(); cs != "" {
		keyUpFP.load(c, cs)
	}
	w := &keyUpFP
	if !w.open {
		return
	}
	if w.newCode {
		if fp := keyUpFindFlightPlan(c, w.callsign, w.acid); fp != nil && fp.AssignedSquawk != 0 && fp.AssignedSquawk.String() != w.bcn {
			w.bcn = fp.AssignedSquawk.String()
			w.cid = fp.CID
			w.newCode = false
		}
	}
	if keyUpFPFont == nil {
		// Segoe UI on Windows, as CRC.
		if keyUpFPFont = gui.GetFont(gui.KeyUpUIFont, keyUpFPFontSize); keyUpFPFont == nil {
			keyUpFPFont = gui.GetFont(gui.Fonts.RobotoRegular, keyUpFPFontSize)
		}
		if keyUpFPValueFont = gui.GetFont(gui.KeyUpUIFont, keyUpFPValueFontSize); keyUpFPValueFont == nil {
			keyUpFPValueFont = gui.GetFont(gui.Fonts.RobotoRegular, keyUpFPValueFontSize)
		}
	}

	gui.PushFont(keyUpFPFont)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 6, Y: 5})
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 3, Y: 3})
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.Vec2{X: 4, Y: 3})
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 1)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 1)
	const styleVars = 7
	colors := []struct {
		c imgui.Col
		v imgui.Vec4
	}{
		{imgui.ColText, keyUpFPLabel},
		{imgui.ColWindowBg, keyUpFPWindow},
		{imgui.ColTitleBg, keyUpFPTitle},
		{imgui.ColTitleBgActive, keyUpFPTitle},
		{imgui.ColBorder, keyUpFPBorder},
		{imgui.ColFrameBg, keyUpFPBlack},
		{imgui.ColFrameBgHovered, keyUpFPBlack},
		{imgui.ColFrameBgActive, keyUpFPBlack},
		{imgui.ColButton, keyUpFPBlack},
		{imgui.ColButtonHovered, imgui.Vec4{X: 0.07, Y: 0.11, Z: 0.17, W: 1}},
		{imgui.ColButtonActive, imgui.Vec4{X: 0.11, Y: 0.17, Z: 0.27, W: 1}},
		{imgui.ColScrollbarBg, keyUpFPBlack},
		{imgui.ColResizeGrip, imgui.Vec4{X: 0.25, Y: 0.25, Z: 0.25, W: 1}},
		{imgui.ColResizeGripHovered, imgui.Vec4{X: 0.45, Y: 0.45, Z: 0.45, W: 1}},
		{imgui.ColResizeGripActive, keyUpFPActive},
	}
	for _, col := range colors {
		imgui.PushStyleColorVec4(col.c, col.v)
	}

	// Column widths, in font sizes, measured from CRC's window (16 px
	// text): AID CID BCN TYP EQ DEP DEST SPD ALT. The row stays as it is
	// when the window is made wider; the Amend button and the RTE and RMK
	// boxes take the rest.
	// The layout keeps CRC's sizes (16 px text) with the larger font.
	em := imgui.FontSize() * keyUpFPLayoutSize / keyUpFPFontSize
	cw := func(n float32) float32 { return float32(int(n * em)) }
	gap := float32(int(0.57 * em))
	cols := []float32{cw(4.4), cw(2.0), cw(2.7), cw(3.3), cw(1.3), cw(3.3), cw(3.3), cw(3.3), cw(5.2)} // KeyUp: ALT fits "VFR/070" while typing
	names := []string{"AID", "CID", "BCN", "TYP", "EQ", "DEP", "DEST", "SPD", "ALT"}
	labelW := float32(int(imgui.CalcTextSize("RMK").X + 8))
	minButtonW := cw(4.75)
	rowW := 6 + labelW + minButtonW + 6 + 8
	for _, width := range cols {
		rowW += width + gap
	}
	rowW += cw(1.2) // after BCN, for the reshuffle button
	// As small as CRC's window gets: RTE and RMK two lines each.
	minH := imgui.FrameHeightWithSpacing() + imgui.TextLineHeight() + keyUpFPFieldH + 6 +
		2*(2*keyUpFPValueFontSize*4/3+2*3) + 4 + 2*6

	applyPinWindowClass("Flight Plan", config, p)
	if pos := config.KeyUpFlightPlanWindowPos; pos != [2]float32{} {
		imgui.SetNextWindowPosV(imgui.Vec2{X: pos[0], Y: pos[1]}, imgui.CondAppearing, imgui.Vec2{})
	}
	// No smaller than CRC's window gets: the row and a small Amend.
	imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: rowW, Y: minH}, imgui.Vec2{X: 4000, Y: 2000})
	if size := config.KeyUpFlightPlanWindowSize; size != [2]float32{} {
		imgui.SetNextWindowSizeV(imgui.Vec2{X: size[0], Y: size[1]}, imgui.CondAppearing)
	} else {
		imgui.SetNextWindowSizeV(imgui.Vec2{X: rowW + 20, Y: minH + 30}, imgui.CondAppearing)
	}

	title := "Flight Plan Editor"
	if w.acid != "" {
		title = string(w.acid)
	}
	open := true
	imgui.BeginV(title+"###KeyUpFlightPlan", &open,
		imgui.WindowFlagsNoCollapse|imgui.WindowFlagsNoSavedSettings|imgui.WindowFlagsNoScrollbar)

	start := imgui.CursorPos()
	labelY := start.Y
	fieldY := start.Y + imgui.TextLineHeight() + 3
	const framePadY = 3

	centered := func(x, width, y float32, text string, color imgui.Vec4) {
		tw := imgui.CalcTextSize(text).X
		imgui.SetCursorPos(imgui.Vec2{X: float32(int(x + (width-tw)/2)), Y: y})
		imgui.TextColored(color, text)
	}
	// value is centered, for the text in the fields.
	value := func(x, width float32, text string, nudge float32) {
		gui.PushFont(keyUpFPValueFont)
		centered(x+nudge, width, fieldY+keyUpFPTextY, text, keyUpFPValue)
		gui.PopFont()
	}
	submit := false
	input := func(x, width float32, id string, value *string, flags imgui.InputTextFlags, limit func(string) string) {
		// The box is drawn here; in it a text field just as wide as its
		// text, so that the text is centered as in CRC while imgui does
		// the caret, the selection and Ctrl+C. A click anywhere in the box
		// goes to the field.
		const frameH = keyUpFPFieldH
		imgui.SetCursorPos(imgui.Vec2{X: x, Y: fieldY})
		boxMin := imgui.CursorScreenPos()
		boxMax := imgui.Vec2{X: boxMin.X + width, Y: boxMin.Y + frameH}
		border := keyUpFPBorder
		if w.editing == id {
			border = keyUpFPActive
		}
		dl := imgui.WindowDrawList()
		dl.AddRectFilled(boxMin, boxMax, imgui.ColorU32Vec4(keyUpFPBlack))
		dl.AddRect(boxMin, boxMax, imgui.ColorU32Vec4(border))
		imgui.SetNextItemAllowOverlap()
		imgui.InvisibleButton("##box"+id, imgui.Vec2{X: width, Y: frameH})
		if imgui.IsItemClicked() {
			w.focus = id
		}

		gui.PushFont(keyUpFPValueFont)
		defer gui.PopFont()
		const pad = 3
		tw := imgui.CalcTextSize(*value).X
		room := 2 * imgui.CalcTextSize("W").X
		left := float32(int(x + (width-tw)/2 - pad))
		left = max(left, x+1)
		fw := min(tw+room+2*pad, x+width-1-left)
		imgui.SetCursorPos(imgui.Vec2{X: left, Y: fieldY + keyUpFPTextY})
		imgui.SetNextItemWidth(fw)
		imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: pad, Y: 0})
		imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 0)
		imgui.PushStyleColorVec4(imgui.ColFrameBg, keyUpFPNone)
		imgui.PushStyleColorVec4(imgui.ColFrameBgHovered, keyUpFPNone)
		imgui.PushStyleColorVec4(imgui.ColFrameBgActive, keyUpFPNone)
		imgui.PushStyleColorVec4(imgui.ColText, keyUpFPValue)
		if w.focus == id {
			imgui.SetKeyboardFocusHere()
			w.focus = ""
		}
		// What may be typed is limited while it is typed, as in CRC.
		enforce := func(data imgui.InputTextCallbackData) int {
			if text := data.Buf(); limit(strings.ToUpper(text)) != text {
				data.DeleteChars(0, data.BufTextLen())
				data.InsertChars(0, limit(strings.ToUpper(text)))
			}
			return 0
		}
		if imgui.InputTextWithHint("##"+id, "", value, flags|imgui.InputTextFlagsEnterReturnsTrue|
			imgui.InputTextFlagsCallbackEdit, enforce) {
			submit = true // Enter amends
		}
		if imgui.IsItemActive() {
			w.editing = id
		} else if w.editing == id {
			w.editing = ""
		}
		imgui.PopStyleColorV(4)
		imgui.PopStyleVarV(2)
	}
	maxLen := func(n int) func(string) string {
		return func(s string) string {
			if len(s) > n {
				return s[:n]
			}
			return s
		}
	}
	upper := imgui.InputTextFlagsCharsUppercase

	x := start.X + labelW
	for i, name := range names {
		width := cols[i]
		centered(x, width, labelY, name, keyUpFPLabel)
		switch name {
		case "AID":
			value(x, width, keyUpOr(string(w.callsign), "---"), 0)
		case "CID":
			value(x, width, keyUpOr(w.cid, "---"), 0)
		case "BCN":
			// Under the "BCN" label's letters, as AID and CID: measured
			// 3 px left of them when centered on the column.
			value(x, width, keyUpOr(w.bcn, "----"), 3)
			w.drawReshuffle(c, float32(int(x+(width+imgui.CalcTextSize(name).X)/2+3)), labelY)
		case "TYP":
			input(x, width, "typ", &w.typ, upper, maxLen(4))
		case "EQ":
			input(x, width, "eqp", &w.eqp, upper, maxLen(1))
		case "DEP":
			input(x, width, "dep", &w.dep, upper, maxLen(4))
		case "DEST":
			input(x, width, "dest", &w.dest, upper, maxLen(4))
		case "SPD":
			input(x, width, "spd", &w.spd, imgui.InputTextFlagsCharsDecimal, maxLen(3))
		case "ALT":
			input(x, width, "alt", &w.alt, upper, keyUpLimitAltitude)
		}
		x += width + gap
		if name == "BCN" {
			x += cw(1.2) // room for the reshuffle button, as in CRC
		}
	}

	// Amend / Create, as tall as the labels and the fields together.
	label, textColor := "Amend", keyUpFPDim
	if w.acid == "" {
		label = "Create"
	}
	if w.errorText != "" && time.Now().Before(w.errorUntil) {
		label, textColor = "Error", keyUpFPError
	} else {
		w.errorText = ""
	}
	winSize := imgui.WindowSize()
	right := winSize.X - 6 // where the boxes end
	imgui.SetCursorPos(imgui.Vec2{X: x + 2, Y: start.Y})
	imgui.PushStyleColorVec4(imgui.ColBorder, keyUpFPButton)
	imgui.PushStyleColorVec4(imgui.ColText, textColor)
	clicked := imgui.ButtonV(label+"###amend", imgui.Vec2{X: max(right-x-2, minButtonW), Y: fieldY + keyUpFPFieldH - start.Y})
	imgui.PopStyleColorV(2)
	if w.errorText != "" && imgui.IsItemHovered() {
		imgui.SetTooltip(strings.ReplaceAll(w.errorText, "%", "%%"))
	}
	if clicked {
		submit = true
	}

	// RTE and RMK: label left, the boxes take the rest of the window.
	boxY := fieldY + keyUpFPFieldH + 6
	boxW := right - start.X - labelW
	boxH := max((winSize.Y-boxY-6-4)/2, keyUpFPFieldH)
	box := func(y float32, name, id string, value *string, flags imgui.InputTextFlags) {
		imgui.SetCursorPos(imgui.Vec2{X: start.X, Y: y + framePadY})
		imgui.TextColored(keyUpFPLabel, name)
		imgui.SetCursorPos(imgui.Vec2{X: start.X + labelW, Y: y})
		border := keyUpFPBorder
		if w.editing == id {
			border = keyUpFPActive
		}
		imgui.PushStyleColorVec4(imgui.ColBorder, border)
		imgui.PushStyleColorVec4(imgui.ColText, keyUpFPValue)
		gui.PushFont(keyUpFPValueFont)
		defer gui.PopFont()
		// The route 5 px under the box's top, as in CRC, level with the
		// label (measured: it was 3 px lower).
		imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 4, Y: 0})
		defer imgui.PopStyleVar()
		if imgui.InputTextMultiline("##"+id, value, imgui.Vec2{X: boxW, Y: boxH}, flags|imgui.InputTextFlagsEnterReturnsTrue, nil) {
			submit = true // Enter amends; Ctrl+Enter is a new line
		}
		if imgui.IsItemActive() {
			w.editing = id
		} else if w.editing == id {
			w.editing = ""
		}
		imgui.PopStyleColorV(2)
	}
	box(boxY, "RTE", "rte", &w.rte, upper|imgui.InputTextFlagsCtrlEnterForNewLine)
	box(boxY+boxH+4, "RMK", "rmk", &w.rmk, imgui.InputTextFlagsCtrlEnterForNewLine)

	if submit {
		w.submit(c)
	}

	pos, size := imgui.WindowPos(), imgui.WindowSize()
	config.KeyUpFlightPlanWindowPos = [2]float32{pos.X, pos.Y}
	config.KeyUpFlightPlanWindowSize = [2]float32{size.X, size.Y}
	imgui.End()

	imgui.PopStyleColorV(int32(len(colors)))
	imgui.PopStyleVarV(styleVars)
	gui.PopFont()

	if !open {
		w.open = false
	}
}

// drawReshuffle draws the button next to the BCN label that gives the
// flight plan a new beacon code, as CRC's.
func (w *keyUpFlightPlanWindow) drawReshuffle(c *client.ControlClient, x, y float32) {
	imgui.SetCursorPos(imgui.Vec2{X: x, Y: y})
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{})
	imgui.PushStyleVarFloat(imgui.StyleVarFrameBorderSize, 0)
	imgui.PushStyleColorVec4(imgui.ColText, keyUpFPDim)
	disabled := w.acid == ""
	if disabled {
		imgui.BeginDisabled()
	}
	if imgui.Button(gui.Icons.Redo + "##reshuffle") {
		var spec sim.FlightPlanSpecifier
		spec.ReassignSquawk.Set(true) // a new code from the pool
		callsign := w.callsign
		c.ModifyFlightPlan(w.acid, spec, func(err error) {
			if keyUpFP.callsign != callsign {
				return
			}
			if err != nil {
				keyUpFP.showError(err.Error())
			} else {
				keyUpFP.newCode = true
			}
		})
	}
	if disabled {
		imgui.EndDisabled()
	} else if imgui.IsItemHovered() {
		imgui.SetTooltip("New beacon code")
	}
	imgui.PopStyleColor()
	imgui.PopStyleVarV(2)
}

// submit amends the flight plan, or creates it if there is none.
func (w *keyUpFlightPlanWindow) submit(c *client.ControlClient) {
	if w.acid == "" {
		// A plan may have come since the window opened (a track started
		// with Ctrl+Shift+click makes one): fill that one in rather than
		// make a second with the same ACID.
		if fp := keyUpFindFlightPlan(c, w.callsign, sim.ACID(w.callsign)); fp != nil {
			w.acid, w.loadedRules = fp.ACID, fp.Rules
			w.loadedTyp, w.loadedEq, w.loadedCount = fp.AircraftType, fp.EquipmentSuffix, fp.AircraftCount
			if w.bcn == "" && fp.AssignedSquawk != 0 {
				w.bcn, w.cid = fp.AssignedSquawk.String(), fp.CID
			}
		}
	}
	spec, problem := w.spec()
	if problem != "" {
		w.showError(problem)
		return
	}
	callsign := w.callsign
	done := func(err error) {
		if keyUpFP.callsign != callsign {
			return
		}
		if err != nil && !keyUpIsWarning(err) {
			keyUpFP.showError(err.Error())
		} else {
			keyUpFP.saved()
		}
	}
	if w.acid == "" {
		c.CreateFlightPlan(spec, done)
	} else {
		c.ModifyFlightPlan(w.acid, spec, done)
	}
}
