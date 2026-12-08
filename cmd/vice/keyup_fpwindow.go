// cmd/vice/keyup_fpwindow.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The KeyUp flight plan window, as CRC's: Ctrl+click on a track opens it
// for that aircraft. There is one window; opening another aircraft's plan
// switches it. Amend changes ATC's flight plan (the strip) only, not what
// the pilot flies. An aircraft without a flight plan (a VFR) gets an empty
// one to fill in and create.

import (
	"strconv"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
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

	aid, bcn, typ, eqp, dep, dest, spd, alt, rte, rmk string
	loadedBcn                                         string

	// The plan as loaded: Update toggles the rules when they are set to
	// the current ones, and resets the count when the type is set.
	loadedRules         av.FlightRules
	loadedTyp, loadedEq string
	loadedCount         int

	message string
	isError bool

	// newCode is set while a new beacon code (the BCN assign button) is on
	// its way; the window picks it up once the sim state has it.
	newCode bool
}

var keyUpFP keyUpFlightPlanWindow

// load fills the window from the aircraft's flight plan.
func (w *keyUpFlightPlanWindow) load(c *client.ControlClient, callsign av.ADSBCallsign) {
	*w = keyUpFlightPlanWindow{open: true, callsign: callsign, aid: string(callsign)}
	fp := keyUpFindFlightPlan(c, callsign, sim.ACID(callsign))
	if fp == nil {
		return
	}
	w.acid = fp.ACID
	w.aid = string(fp.ACID)
	w.cid = fp.CID
	if fp.AssignedSquawk != 0 {
		w.bcn = fp.AssignedSquawk.String()
		w.loadedBcn = w.bcn
	}
	w.typ = fp.AircraftType
	w.eqp = fp.EquipmentSuffix
	w.loadedRules, w.loadedTyp, w.loadedEq, w.loadedCount = fp.Rules, fp.AircraftType, fp.EquipmentSuffix, fp.AircraftCount
	w.dep = string(fp.DepartureAirport)
	w.dest = string(fp.ArrivalAirport)
	if fp.CruiseSpeed > 0 {
		w.spd = strconv.Itoa(fp.CruiseSpeed)
	}
	w.alt = keyUpFormatAltitude(fp.Rules, fp.RequestedAltitude)
	w.rte = fp.Route
	w.rmk = fp.Remarks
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

// keyUpFormatAltitude writes a filed altitude as CRC does: "110" for IFR,
// "VFR/025" for VFR, in hundreds of feet.
func keyUpFormatAltitude(rules av.FlightRules, alt int) string {
	if rules == av.FlightRulesVFR {
		if alt == 0 {
			return "VFR"
		}
		return "VFR/" + leftPad(strconv.Itoa(alt/100), 3)
	}
	if alt == 0 {
		return ""
	}
	return leftPad(strconv.Itoa(alt/100), 3)
}

func leftPad(s string, n int) string {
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

// spec returns the flight plan the window's fields give.
func (w *keyUpFlightPlanWindow) spec() (sim.FlightPlanSpecifier, string) {
	var spec sim.FlightPlanSpecifier
	up := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

	aid := up(w.aid)
	if aid == "" {
		return spec, "AID is required"
	}
	if w.acid == "" || sim.ACID(aid) != w.acid {
		spec.ACID.Set(sim.ACID(aid))
	}
	if bcn := up(w.bcn); bcn != "" && bcn != w.loadedBcn {
		if _, err := av.ParseSquawk(bcn); err != nil {
			return spec, "BCN must be a four-digit beacon code"
		}
		spec.SquawkAssignment.Set(bcn)
	}
	if creating := w.acid == ""; creating || up(w.typ) != w.loadedTyp || up(w.eqp) != w.loadedEq {
		spec.AircraftType.Set(up(w.typ))
		spec.EquipmentSuffix.Set(up(w.eqp))
		if !creating && w.loadedCount > 1 {
			spec.AircraftCount.Set(w.loadedCount)
		}
	}
	spec.DepartureAirport.Set(av.ICAOAirportCode(up(w.dep)))
	spec.ArrivalAirport.Set(av.ICAOAirportCode(up(w.dest)))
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
	if w.acid == "" || rules != w.loadedRules {
		spec.Rules.Set(rules)
	}
	spec.RequestedAltitude.Set(alt)
	spec.Route.Set(up(w.rte))
	spec.Remarks.Set(strings.TrimSpace(w.rmk))
	return spec, ""
}

// saved notes that the fields are now the flight plan. (The sim state
// that the window loads from may not have the change yet.)
func (w *keyUpFlightPlanWindow) saved(message string) {
	up := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	w.acid = sim.ACID(up(w.aid))
	w.aid = string(w.acid)
	w.loadedBcn = up(w.bcn)
	w.loadedRules, _, _ = keyUpParseAltitude(w.alt)
	w.loadedTyp, w.loadedEq = up(w.typ), up(w.eqp)
	w.message, w.isError = message, false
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
		if fp := keyUpFindFlightPlan(c, w.callsign, w.acid); fp != nil && fp.AssignedSquawk != 0 && fp.AssignedSquawk.String() != w.loadedBcn {
			w.bcn = fp.AssignedSquawk.String()
			w.loadedBcn = w.bcn
			w.newCode = false
			w.message, w.isError = "New code "+w.bcn, false
		}
	}

	applyPinWindowClass("Flight Plan", config, p)
	if pos := config.KeyUpFlightPlanWindowPos; pos != [2]float32{} {
		imgui.SetNextWindowPosV(imgui.Vec2{X: pos[0], Y: pos[1]}, imgui.CondAppearing, imgui.Vec2{})
	}

	// A plain, compact window: square corners, dark grey, small padding.
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 8, Y: 6})
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 4, Y: 2})
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.Vec2{X: 6, Y: 4})
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 0)
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{X: 0.17, Y: 0.18, Z: 0.19, W: 1})
	imgui.PushStyleColorVec4(imgui.ColTitleBg, imgui.Vec4{X: 0.11, Y: 0.12, Z: 0.13, W: 1})
	imgui.PushStyleColorVec4(imgui.ColTitleBgActive, imgui.Vec4{X: 0.11, Y: 0.12, Z: 0.13, W: 1})
	imgui.PushStyleColorVec4(imgui.ColFrameBg, imgui.Vec4{X: 0.08, Y: 0.09, Z: 0.10, W: 1})
	imgui.PushStyleColorVec4(imgui.ColButton, imgui.Vec4{X: 0.26, Y: 0.28, Z: 0.30, W: 1})
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, imgui.Vec4{X: 0.32, Y: 0.34, Z: 0.37, W: 1})
	imgui.PushStyleColorVec4(imgui.ColButtonActive, imgui.Vec4{X: 0.38, Y: 0.40, Z: 0.43, W: 1})

	title := "Flight Plan"
	if w.acid != "" {
		title += " - " + string(w.acid)
	} else {
		title += " - " + string(w.callsign) + " (none)"
	}
	open := true
	imgui.BeginV(title+"###KeyUpFlightPlan", &open,
		imgui.WindowFlagsAlwaysAutoResize|imgui.WindowFlagsNoCollapse|imgui.WindowFlagsNoSavedSettings)

	label := imgui.Vec4{X: 0.62, Y: 0.65, Z: 0.69, W: 1}
	upper := imgui.InputTextFlagsCharsUppercase
	field := func(name, id string, value *string, width float32, flags imgui.InputTextFlags) {
		imgui.BeginGroup()
		imgui.TextColored(label, name)
		imgui.SetNextItemWidth(width)
		imgui.InputTextWithHint("##"+id, "", value, flags, nil)
		imgui.EndGroup()
	}

	field("AID", "aid", &w.aid, 80, upper)
	imgui.SameLine()
	imgui.BeginGroup()
	imgui.TextColored(label, "CID")
	imgui.SetNextItemWidth(40)
	cid := w.cid
	imgui.InputTextWithHint("##cid", "", &cid, imgui.InputTextFlagsReadOnly, nil)
	imgui.EndGroup()
	imgui.SameLine()
	field("BCN", "bcn", &w.bcn, 48, imgui.InputTextFlagsCharsDecimal)
	if w.acid != "" {
		// Assign a new code from the pool, as CRC's button next to BCN.
		imgui.SameLine()
		imgui.BeginGroup()
		imgui.TextColored(label, " ")
		if imgui.Button("Assign") {
			var spec sim.FlightPlanSpecifier
			spec.SquawkAssignment.Set("")
			callsign := w.callsign
			c.ModifyFlightPlan(w.acid, spec, func(err error) {
				if err != nil {
					keyUpFP.message, keyUpFP.isError = err.Error(), true
				} else if keyUpFP.callsign == callsign {
					keyUpFP.newCode = true
				}
			})
		}
		imgui.EndGroup()
	}
	imgui.SameLine()
	field("TYP", "typ", &w.typ, 52, upper)
	imgui.SameLine()
	field("EQP", "eqp", &w.eqp, 28, upper)
	imgui.SameLine()
	field("DEP", "dep", &w.dep, 48, upper)
	imgui.SameLine()
	field("DEST", "dest", &w.dest, 48, upper)
	imgui.SameLine()
	field("SPD", "spd", &w.spd, 36, imgui.InputTextFlagsCharsDecimal)
	imgui.SameLine()
	field("ALT", "alt", &w.alt, 64, upper)

	field("RTE", "rte", &w.rte, 560, upper)
	field("RMK", "rmk", &w.rmk, 560, 0)

	if w.message != "" {
		color := keyUpMessageColor(w.isError)
		imgui.TextColored(color, strings.ReplaceAll(w.message, "%", "%%"))
	}

	button := keyUpMainButtonLabel(w.acid == "")
	if imgui.Button(button) {
		spec, problem := w.spec()
		if problem != "" {
			w.message, w.isError = problem, true
		} else if w.acid == "" {
			callsign := w.callsign
			c.CreateFlightPlan(spec, func(err error) {
				if err != nil {
					keyUpFP.message, keyUpFP.isError = err.Error(), true
				} else if keyUpFP.callsign == callsign {
					keyUpFP.saved("Created")
					keyUpFP.newCode = true // pick up the code it got
				}
			})
		} else {
			callsign := w.callsign
			c.ModifyFlightPlan(w.acid, spec, func(err error) {
				if err != nil {
					keyUpFP.message, keyUpFP.isError = err.Error(), true
				} else if keyUpFP.callsign == callsign {
					keyUpFP.saved("Amended")
				}
			})
		}
	}
	imgui.SameLine()
	if imgui.Button("Cancel") {
		w.load(c, w.callsign)
	}

	pos := imgui.WindowPos()
	config.KeyUpFlightPlanWindowPos = [2]float32{pos.X, pos.Y}
	imgui.End()

	imgui.PopStyleColorV(7)
	imgui.PopStyleVarV(5)

	if !open {
		w.open = false
	}
}

// keyUpMessageColor is the color of the window's message line.
func keyUpMessageColor(isError bool) imgui.Vec4 {
	if isError {
		return imgui.Vec4{X: 0.95, Y: 0.45, Z: 0.40, W: 1}
	}
	return imgui.Vec4{X: 0.55, Y: 0.80, Z: 0.55, W: 1}
}

// keyUpMainButtonLabel is the label of the window's main button.
func keyUpMainButtonLabel(create bool) string {
	if create {
		return "Create"
	}
	return "Amend"
}
