// cmd/vice/keyup_asdex.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the ASDE-X display, after CRC's (its documentation, and Sam's
// screenshots and recordings of 31-12). At an airport with a SAID (Nashville;
// Saab's) it is that: the same display without the safety logic and without
// primary targets, and with range rings and labels that move out of each
// other's way.

import (
	"fmt"
	gomath "math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// asdexPrefs is what an ASDE-X display keeps from one session to the next.
type asdexPrefs struct {
	Range    float32 // the width of the display in hundreds of feet
	Rotate   int
	Center   sim.FeetPt
	Night    bool
	Brite    [asdexNumBrite]int
	Chars    [asdexNumChars]int
	Vector   bool
	VectorS  int
	History  bool
	HistoryN int
	Leader   int // length
	LeadDir  int // as on the keypad, 5 for none
	NoDB     bool
	Partial  bool
	Altitude bool
	Type     bool
	Sensors  bool
	Cat      bool
	Fix      bool
	Velocity bool
	Scratch  bool
	NoDCB    bool
	WindOnly bool // time, wind and altimeter instead of the METAR

	// SAID only.
	Rings   bool
	RingNM  int
	Overlap bool // LABEL DE-CNFLT off
}

const (
	briteHoldBars = iota
	briteMovement
	briteBackground
	briteTrack
	briteDataBlocks
	briteLists
	briteTempAreas
	briteTempText
	briteDCB
	asdexNumBrite
)

const (
	charsDataBlock = iota
	charsDCB
	charsCoast
	charsTempData
	charsPreview
	asdexNumChars
)

// The range, the center and the rotation come from fit, once the size of the
// display is known.
func defaultASDEXPrefs() asdexPrefs {
	p := asdexPrefs{VectorS: 5, HistoryN: 7, Leader: 2, LeadDir: 9,
		Type: true, Fix: true, Scratch: true}
	for i := range p.Brite {
		p.Brite[i] = 95
	}
	for i := range p.Chars {
		p.Chars[i] = 2
	}
	return p
}

// fit shows the whole airport, turned as its map is in the real system, in a
// display from p0 to p1.
func (pr *asdexPrefs) fit(m *cabMaps, p0, p1 imgui.Vec2) {
	lo, hi := sim.FeetPt{1e9, 1e9}, sim.FeetPt{-1e9, -1e9}
	for _, t := range m.asdex {
		for _, p := range t.p {
			lo = sim.FeetPt{min(lo[0], p[0]), min(lo[1], p[1])}
			hi = sim.FeetPt{max(hi[0], p[0]), max(hi[1], p[1])}
		}
	}
	w, h := max(p1.X-p0.X, 1), max(p1.Y-p0.Y, 1)
	ftPx := max((hi[0]-lo[0])/(w*0.9), (hi[1]-lo[1])/(h*0.9))
	pr.Range = float32(int(ftPx*w/100 + 0.5))
	pr.Center = sim.FeetPt{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2}
	pr.Rotate = m.sf.ASDEXRotate
}

// asdexTag is what the controller did with one target.
type asdexTag struct {
	hidden, shown  bool // its data block, against DB ON/OFF
	dir, length    int
	suspended      bool
	terminated     bool
	sp1, sp2       string
	acid, typ, fix string // when tagged by hand
}

// asdexSpinner is a value that the wheel changes while its button is active.
type asdexSpinner struct {
	name   string
	get    func() int
	set    func(int)
	step   int
	lo, hi int
	wrap   bool
}

type asdexView struct {
	prefs asdexPrefs
	view  cabViewport
	menu  string // "", or the submenu
	// How far the DCB is scrolled where it does not fit, and for which menu.
	dcbScroll float32
	dcbMenu   string
	spin      *asdexSpinner
	spinAt    imgui.Vec2 // where the cursor was
	command   string     // MAP RPOS, TRK SUSP, TERM CNTL, INIT CNTL, or an inhibit
	typed     string
	response  string
	respAt    time.Time
	tags      map[av.ADSBCallsign]*asdexTag
	edit      av.ADSBCallsign
	editRow   int
	editSP    [2]string
	undo      []asdexPrefs
	panning   bool
	panned    float32
}

func makeASDEXView(p asdexPrefs) *asdexView {
	if p.Chars[0] == 0 {
		p = defaultASDEXPrefs()
	}
	return &asdexView{prefs: p, tags: make(map[av.ADSBCallsign]*asdexTag)}
}

func (a *asdexView) tag(cs av.ADSBCallsign) *asdexTag {
	t := a.tags[cs]
	if t == nil {
		t = &asdexTag{}
		a.tags[cs] = t
	}
	return t
}

// The colors at brightness 95.
var (
	asdexDay   = [4]rgb8{asdexTaxiway: {45, 45, 45}, asdexApron: {70, 70, 70}, asdexStructure: {96, 96, 96}, asdexRunway: {0, 0, 0}}
	asdexNite  = [4]rgb8{asdexTaxiway: {16, 37, 76}, asdexApron: {17, 52, 93}, asdexStructure: {32, 60, 98}, asdexRunway: {0, 0, 0}}
	asdexDayBg = rgb8{0, 92, 115}
	asdexNiBg  = rgb8{57, 57, 57}

	asdexGreen   = rgb8{0, 255, 0}
	asdexStatus  = rgb8{0, 248, 0} // the line at the top
	asdexList    = rgb8{0, 238, 0}
	asdexBlock   = rgb8{0, 199, 0}
	asdexWhite   = rgb8{238, 238, 238}
	asdexText    = rgb8{244, 244, 244}
	asdexOrange  = rgb8{238, 122, 0}
	asdexCyan    = rgb8{0, 244, 244}
	asdexRed     = rgb8{255, 0, 0}
	asdexButton  = rgb8{53, 53, 53}
	asdexMenuBtn = rgb8{76, 76, 76}
	asdexBorder  = rgb8{96, 96, 96}
	asdexActive  = rgb8{244, 211, 38}
)

func (a *asdexView) respond(s string) { a.response, a.respAt = s, time.Now() }

func (a *asdexView) pushUndo() {
	a.undo = append(a.undo, a.prefs)
	if len(a.undo) > 20 {
		a.undo = a.undo[1:]
	}
}

// asdexKnown reports whether the target squawks the code of its flight
// plan.
func asdexKnown(t sim.CabTarget) bool {
	return !t.Standby && t.Assigned != 0 && t.Squawk == t.Assigned
}

func (a *asdexView) draw(d *cabDisplays, c *client.ControlClient, p platform.Platform, dl *imgui.DrawList, p0, p1 imgui.Vec2, hovered, focused bool) {
	pr := &a.prefs
	ft := d.asdexFont(pr.Chars[charsDataBlock])
	list := d.asdexFont(pr.Chars[charsPreview])
	coast := d.asdexFont(pr.Chars[charsCoast])
	mouse := imgui.MousePos()

	dcbH := a.dcbHeight(p1.X - p0.X)
	map0 := imgui.Vec2{X: p0.X, Y: p0.Y + dcbH}
	if pr.NoDCB {
		map0 = p0
	}
	if pr.Range == 0 {
		pr.fit(d.maps, map0, p1)
	}
	v := &a.view
	v.Center, v.Rot, v.FtPx = pr.Center, float32(pr.Rotate), pr.Range*100/max(p1.X-p0.X, 1)
	v.begin(map0, p1)

	dl.PushClipRectV(p0, p1, true)
	defer dl.PopClipRect()

	// The map.
	colors, bg := asdexDay, asdexDayBg
	if pr.Night {
		colors, bg = asdexNite, asdexNiBg
	}
	dl.AddRectFilledV(map0, p1, bg.lit(pr.Brite[briteBackground]), 0, 0)
	var cols []uint32
	for i, col := range colors {
		cols = append(cols, col.lit(util.Select(i == asdexTaxiway || i == asdexRunway, pr.Brite[briteMovement], pr.Brite[briteBackground])))
	}
	drawCabTriangles(dl, v, d.maps.asdex, cols)

	if d.maps.sf.SAID && pr.Rings {
		// Range rings, around the middle of the airport.
		at, step := v.screen(sim.FeetPt{}), float32(max(pr.RingNM, 1))*6076/v.FtPx
		for r := step; r < (p1.X-p0.X)*1.5 && step > 8; r += step {
			dl.AddCircleV(at, r, rgb8{110, 110, 110}.lit(pr.Brite[briteBackground]), 0, 1)
		}
	}

	// Hold bars.
	bar := asdexGreen.lit(pr.Brite[briteHoldBars])
	lineFlags := dl.Flags()
	dl.SetFlags(lineFlags &^ imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedLines|imgui.DrawListFlagsAntiAliasedLinesUseTex))
	for i, hb := range d.maps.holdBars {
		if d.safety.bars[i] {
			dl.AddLineV(v.screen(hb.a), v.screen(hb.b), bar, 1)
		}
	}
	dl.SetFlags(lineFlags)

	hover := a.drawTargets(d, dl, ft, mouse, hovered && mouse.Y > map0.Y, c.State.Paused)

	a.drawLists(d, c, dl, list, coast, p0, map0, p1)
	dcbHover := false
	if pr.NoDCB {
		dcbHover = a.drawSmallDCB(d, dl, p0, p1, mouse, hovered)
	} else {
		dcbHover = a.drawDCB(d, c, p, dl, p0, imgui.Vec2{X: p1.X, Y: p0.Y + dcbH}, mouse, hovered)
	}
	// The border of the window.
	for _, x := range []float32{p0.X + 0.5, p1.X - 1.5} {
		dl.AddLineV(imgui.Vec2{X: x, Y: map0.Y}, imgui.Vec2{X: x, Y: p1.Y}, asdexGreen.u32(1), 2)
	}
	dl.AddLineV(imgui.Vec2{X: p0.X, Y: p1.Y - 1.5}, imgui.Vec2{X: p1.X, Y: p1.Y - 1.5}, asdexGreen.u32(1), 2)

	if hovered && !dcbHover {
		a.mouse(d, c, p, dl, mouse, map0, hover)
	}
	if focused {
		a.keys(d, c, p)
	}
	if a.spin != nil {
		imgui.SetMouseCursor(imgui.MouseCursorNone)
	}
}

// drawTargets draws the aircraft and their data blocks and returns the one
// under the cursor.
func (a *asdexView) drawTargets(d *cabDisplays, dl *imgui.DrawList, ft cabFont, mouse imgui.Vec2, hovered, paused bool) *sim.CabTarget {
	pr, v := &a.prefs, &a.view
	flags := dl.Flags()
	dl.SetFlags(flags &^ imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedLines|imgui.DrawListFlagsAntiAliasedLinesUseTex))
	defer dl.SetFlags(flags)
	blink := time.Now().UnixMilli()/500%2 == 0
	alternate := time.Now().UnixMilli()/1500%2 == 1
	alerting := len(d.safety.alerts) > 0
	var over *sim.CabTarget
	overDist := float32(15)
	said := d.maps.sf.SAID
	var taken []imgui.Vec4 // the data blocks so far, for the label de-conflict
	targets := d.asdexTargets()
	for i := range targets {
		t := targets[i]
		at := v.screen(t.P)
		if at.X < v.min.X-150 || at.X > v.max.X+150 || at.Y < v.min.Y-60 || at.Y > v.max.Y+60 {
			continue
		}
		if dist := float32(gomath.Hypot(float64(at.X-mouse.X), float64(at.Y-mouse.Y))); hovered && dist < overDist {
			over, overDist = &targets[i], dist
		}
	}
	for i := range targets {
		t := targets[i]
		at := v.screen(t.P)
		if at.X < v.min.X-150 || at.X > v.max.X+150 || at.Y < v.min.Y-60 || at.Y > v.max.Y+60 {
			continue
		}
		tag := a.tags[t.Callsign]
		if tag == nil {
			tag = &asdexTag{}
		}
		known := asdexKnown(t) && !tag.terminated
		heavy := known && cabHeavy(t)
		size := util.Select(heavy, float32(asdexHeavyFeet), asdexTargetFeet) / v.FtPx
		involved := d.safety.involved(t.Callsign)

		if pr.History {
			h := d.targets.history[t.Callsign]
			for j := max(0, len(h)-1-pr.HistoryN); j < len(h)-1; j++ {
				// Squares that fade, the older the darker.
				g := uint8(max(168-22*(len(h)-2-j), 62))
				q := v.screen(h[j])
				q = imgui.Vec2{X: float32(int(q.X)) - 2, Y: float32(int(q.Y)) - 2}
				dl.AddRectFilledV(q, imgui.Vec2{X: q.X + 4, Y: q.Y + 4}, rgb8{g, g, g}.lit(pr.Brite[briteTrack]), 0, 0)
			}
		}
		if pr.Vector && t.GS > 3 {
			ahead := t.GS * 1.68781 * float32(pr.VectorS)
			sn, cs := gomath.Sincos(float64(t.Hdg) * gomath.Pi / 180)
			dl.AddLineV(at, v.screen(sim.FeetPt{t.P[0] + ahead*float32(sn), t.P[1] + ahead*float32(cs)}), rgb8{170, 170, 170}.lit(pr.Brite[briteTrack]), 1)
		}

		// The data block. Its leader goes under the target, from the middle, so
		// that it meets the aircraft whatever its heading.
		show := !t.Standby && !tag.suspended && (pr.NoDB == tag.shown || involved)
		if tag.hidden && !involved {
			show = false
		}
		var lines []string
		end := at
		dir, length := pr.LeadDir, pr.Leader
		if show {
			if tag.dir != 0 {
				dir = tag.dir
			}
			if tag.length != 0 {
				length = tag.length
			}
			lines = a.block(d, t, tag, known, involved, alerting, alternate)
			if said && !known && tag.acid == "" {
				lines = []string{string(t.Callsign)} // what its ADS-B says
			}
			if said && !pr.Overlap && pr.Range <= 500 {
				dir, taken = deconflict(ft, at, dir, length, lines, taken)
			}
			end = drawLeader(dl, at, dir, length, asdexBlock.lit(pr.Brite[briteDataBlocks]))
		}

		col := asdexWhite
		switch {
		case involved && blink:
			col = asdexRed
		case tag.suspended:
			col = rgb8{150, 150, 150}
		case t.Standby:
			col = asdexCyan
		case heavy:
			col = asdexOrange
		}
		hdg := v.heading(t.Hdg)
		if t.Standby {
			drawASDEXUnknown(dl, at, asdexUnknownFeet/v.FtPx, hdg, col.lit(pr.Brite[briteTrack]))
		} else {
			cabSymbols.asdex.drawCrisp(dl, at, size, hdg, col.lit(pr.Brite[briteTrack]))
		}
		if involved || keyUpLOSShows(t.Callsign) {
			dl.AddCircleV(at, max(size*0.62, 9), asdexRed.lit(pr.Brite[briteTrack]), 8, 1.5)
		}
		if over != nil && over.Callsign == t.Callsign {
			// The one a click is for: just around it.
			smooth := dl.Flags()
			dl.SetFlags(smooth | imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedLines))
			dl.AddCircleV(at, max(size*0.5, 6)+1, asdexWhite.u32(0.75), 0, 1)
			dl.SetFlags(smooth)
		}
		if show {
			drawBlock(dl, ft, end, dir, lines, asdexBlock.lit(pr.Brite[briteDataBlocks]))
		}
	}
	return over
}

// The length of the targets, whatever the type of the aircraft: they are to
// scale at any range. Below asdexCrispSize pixels they have hard edges, as in
// CRC; closer by they are smooth.
const (
	asdexTargetFeet  = 113
	asdexHeavyFeet   = 167
	asdexUnknownFeet = 104
	asdexCrispSize   = 16
)

// drawASDEXUnknown draws a target without a beacon code: a kite.
func drawASDEXUnknown(dl *imgui.DrawList, at imgui.Vec2, size, hdg float32, col uint32) {
	sn, cs := gomath.Sincos(float64(hdg) * gomath.Pi / 180)
	pt := func(x, y float32) imgui.Vec2 {
		x, y = x*size, y*size
		return imgui.Vec2{X: at.X + x*float32(cs) + y*float32(sn), Y: at.Y - (-x*float32(sn) + y*float32(cs))}
	}
	pts := []imgui.Vec2{pt(0, 0.61), pt(0.255, 0), pt(0, -0.39), pt(-0.255, 0)}
	flags := dl.Flags()
	if size < asdexCrispSize {
		dl.SetFlags(flags &^ imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedFill))
	}
	dl.AddConvexPolyFilled(&pts[0], int32(len(pts)), col)
	dl.SetFlags(flags)
}

// block is the text of a data block.
func (a *asdexView) block(d *cabDisplays, t sim.CabTarget, tag *asdexTag, known, involved, alerting, alternate bool) []string {
	pr := &a.prefs
	if !known {
		if tag.acid == "" {
			return []string{t.Squawk.String()}
		}
	}
	id := string(t.Callsign)
	if tag.acid != "" {
		id = tag.acid
	}
	line1 := []string{id}
	if pr.Altitude && t.Airborne {
		line1 = append(line1, fmt.Sprintf("%03d", int(t.Alt/100+0.5)))
	}
	if pr.Sensors {
		line1 = append(line1, "FUS")
	}
	partial := pr.Partial || alerting
	if partial && !involved {
		return []string{strings.Join(line1, " ")}
	}
	var line2 []string
	if pr.Type {
		line2 = append(line2, util.Select(tag.typ != "", tag.typ, t.Type))
	}
	if pr.Cat && t.CWT != "" {
		line2 = append(line2, t.CWT)
	}
	if pr.Fix && (t.Fix != "" || tag.fix != "") {
		line2 = append(line2, util.Select(tag.fix != "", tag.fix, t.Fix))
	}
	if pr.Velocity {
		line2 = append(line2, fmt.Sprintf("%02d", int(t.GS/10+0.5)))
	}
	if sp1, sp2 := d.scratchpads(t, tag); pr.Scratch && alternate && (sp1 != "" || sp2 != "") {
		line2 = []string{strings.TrimSpace(sp1 + " " + sp2)}
	}
	return []string{strings.Join(line1, " "), strings.Join(line2, " ")}
}

// scratchpads are what the scratchpads of a target show: what was typed for
// it, or else what the tower wants to know of a departure (Sam, 1-1): MON for
// one that only monitors the tower, and, if the controller asked for it in
// the settings, the fix to clear an RNAV departure to off the ground. That
// one goes first. It is for a tower controller with the sim on ground, who
// has nobody to fill them in.
func (d *cabDisplays) scratchpads(t sim.CabTarget, tag *asdexTag) (string, string) {
	sp1, sp2 := tag.sp1, tag.sp2
	var auto []string
	if st := d.targets.state; d.rotg && st != nil && st.Tower && !st.Ground && t.FirstFix != "" {
		auto = append(auto, t.FirstFix)
	}
	if t.Monitors {
		auto = append(auto, "MON")
	}
	for _, s := range auto {
		if sp1 == "" {
			sp1 = s
		} else if sp2 == "" {
			sp2 = s
		}
	}
	return sp1, sp2
}

// keypadVector is the direction of a keypad digit on the screen.
func keypadVector(dir int) (float32, float32) {
	x, y := float32((dir-1)%3-1), -float32((dir-1)/3-1)
	return x, y
}

// deconflict picks the direction of a data block: the one asked for, or, if
// another block is there already, the first one around the target that is
// free.
func deconflict(ft cabFont, at imgui.Vec2, dir, length int, lines []string, taken []imgui.Vec4) (int, []imgui.Vec4) {
	w := float32(0)
	for _, l := range lines {
		w = max(w, ft.width(l))
	}
	box := func(dir int) imgui.Vec4 {
		dx, dy := keypadVector(dir)
		n := float32(length) * 9.5
		x, y := at.X+dx*n+2, at.Y+dy*n-ft.cap/2
		if dx < 0 {
			x = at.X + dx*n - 2 - w
		}
		return imgui.Vec4{X: x, Y: y, Z: x + w, W: y + float32(len(lines))*ft.line}
	}
	free := func(b imgui.Vec4) bool {
		for _, o := range taken {
			if b.X < o.Z && o.X < b.Z && b.Y < o.W && o.Y < b.W {
				return false
			}
		}
		return true
	}
	best := dir
	if dir != 5 && !free(box(dir)) {
		around := []int{9, 6, 3, 2, 1, 4, 7, 8}
		i := slices.Index(around, dir)
		for _, k := range []int{1, 7, 2, 6, 3, 5, 4} {
			if d := around[(i+k)%8]; free(box(d)) {
				best = d
				break
			}
		}
	}
	return best, append(taken, box(best))
}

// drawLeader draws the leader line of a data block and returns its end.
func drawLeader(dl *imgui.DrawList, at imgui.Vec2, dir, length int, col uint32) imgui.Vec2 {
	dx, dy := keypadVector(dir)
	if dir == 5 || length == 0 {
		return at
	}
	n := float32(length) * 9.5
	end := imgui.Vec2{X: at.X + dx*n, Y: at.Y + dy*n}
	flags := dl.Flags()
	if dx != 0 && dy != 0 {
		dl.SetFlags(flags | imgui.DrawListFlags(imgui.DrawListFlagsAntiAliasedLines))
	}
	dl.AddLineV(at, end, col, 1)
	dl.SetFlags(flags)
	return end
}

// drawBlock draws the text of a data block at the end of its leader.
func drawBlock(dl *imgui.DrawList, ft cabFont, at imgui.Vec2, dir int, lines []string, col uint32) {
	dx, _ := keypadVector(dir)
	w := float32(0)
	for _, l := range lines {
		w = max(w, ft.width(l))
	}
	x := at.X + 2
	if dx < 0 {
		x = at.X - 2 - w
	}
	y := at.Y - ft.cap/2
	for _, l := range lines {
		ft.draw(dl, x, y, l, col)
		y += ft.line
	}
}

///////////////////////////////////////////////////////////////////////////
// Lists

func (d *cabDisplays) wxLine(c *client.ControlClient, windOnly bool) string {
	m, ok := c.State.METAR[d.maps.sf.Airport]
	if !ok {
		return ""
	}
	if !windOnly {
		return strings.TrimPrefix(m.Raw, "METAR ")
	}
	wind := "/////KT"
	for _, f := range strings.Fields(m.Raw) {
		if strings.HasSuffix(f, "KT") {
			wind = f
			break
		}
	}
	return wind + "   " + fmt.Sprintf("%.2f", m.Altimeter_inHg())
}

func (a *asdexView) drawLists(d *cabDisplays, c *client.ControlClient, dl *imgui.DrawList, ft, coast cabFont, p0, map0, p1 imgui.Vec2) {
	pr := &a.prefs
	col := asdexList.lit(pr.Brite[briteLists])
	now := d.simClock(c)
	clock := now.Format("1504/05")
	ft.draw(dl, map0.X+3, map0.Y+5, clock+"   "+d.wxLine(c, pr.WindOnly), asdexStatus.lit(pr.Brite[briteLists]))

	// At the same place in the window with and without the DCB.
	top := map0.Y + max(151-(map0.Y-p0.Y), 40)
	x, y := map0.X+49, top
	line := func(s string) { ft.draw(dl, x, y, s, col); y += ft.line + 1 }
	if !d.maps.sf.SAID {
		line("RWY CFG: " + safetyConfigs[d.safety.config])
		line("TWR CFG:" + util.Select(d.safety.towerOn, "MONITOR,TOWER", "MONITOR"))
		line("")
	}
	switch {
	case a.edit != "":
		a.drawEdit(d, line)
	default:
		if a.command != "" {
			line(a.command)
		} else if a.menu != "" && a.menu != "BRITE" {
			line(a.menu)
		}
		if a.typed != "" {
			line(a.typed + "_")
		}
	}
	if a.response != "" && time.Since(a.respAt) < 6*time.Second {
		line(a.response)
	}

	// Alerts.
	y = max(y+ft.line, map0.Y+178)
	for _, al := range d.safety.alerts {
		w := float32(0)
		for _, s := range al.lines() {
			w = max(w, ft.width(s))
		}
		h := 3*ft.line + 6
		dl.AddRectV(imgui.Vec2{X: x - 8, Y: y - 6}, imgui.Vec2{X: x + w + 2, Y: y + h - 2}, asdexRed.u32(1), 0, 0, 1.6)
		for i, s := range al.lines() {
			ft.draw(dl, x-4, y+float32(i)*ft.line, s, col)
		}
		y += h + 10
	}

	// The coast and suspend list. Nothing coasts here: the sim's sensors
	// never lose a target.
	rx := p1.X - 252
	y = top
	coast.draw(dl, rx, y, now.Format("01/02/06"), col)
	coast.draw(dl, rx+coast.advance, y+coast.line+3, clock, col)
	y += 2 * (coast.line + 3)
	for _, cs := range util.SortedMapKeys(a.tags) {
		if a.tags[cs].suspended {
			coast.draw(dl, rx, y+coast.line, string(cs)+" SUS", col)
			y += coast.line
		}
	}
}

var asdexEditRows = []string{"A/C: ", "BCN: ", "CAT: ", "TYP: ", "FIX: ", "SP1: ", "SP2: "}

func (a *asdexView) drawEdit(d *cabDisplays, line func(string)) {
	t, ok := d.targets.cur[a.edit]
	if !ok {
		a.edit = ""
		return
	}
	values := []string{string(t.Callsign), t.Assigned.String(), t.CWT, t.Type, t.Fix, a.editSP[0], a.editSP[1]}
	if t.Assigned == 0 {
		values[1] = t.Squawk.String()
	}
	for i, r := range asdexEditRows {
		s := r + values[i]
		if i == a.editRow {
			s += "_"
		}
		line(s)
	}
}

///////////////////////////////////////////////////////////////////////////
// Mouse and keys

func (a *asdexView) mouse(d *cabDisplays, c *client.ControlClient, p platform.Platform, dl *imgui.DrawList, mouse, map0 imgui.Vec2, over *sim.CabTarget) {
	pr, v := &a.prefs, &a.view
	io := imgui.CurrentIO()
	wheel := io.MouseWheel()
	if wheel == 0 {
		wheel = io.MouseWheelH() // shift turns it into this on some systems
	}

	if a.spin == nil {
		// A white cross, as on the real one.
		imgui.SetMouseCursor(imgui.MouseCursorNone)
		w := asdexWhite.u32(1)
		dl.AddLineV(imgui.Vec2{X: mouse.X - 11, Y: mouse.Y}, imgui.Vec2{X: mouse.X + 11, Y: mouse.Y}, w, 2)
		dl.AddLineV(imgui.Vec2{X: mouse.X, Y: mouse.Y - 11}, imgui.Vec2{X: mouse.X, Y: mouse.Y + 11}, w, 2)
	}
	click := imgui.IsMouseClickedBool(platform.MouseButtonPrimary)
	if a.spin != nil {
		if wheel != 0 {
			a.turnSpinner(wheel)
		}
		if click || imgui.IsMouseClickedBool(platform.MouseButtonSecondary) {
			a.endSpin(p)
		}
		return
	}
	if wheel != 0 {
		if a.edit != "" {
			a.moveEdit(util.Select(wheel > 0, -1, 1))
		} else if io.KeyShift() {
			pr.Rotate = (pr.Rotate + util.Select(wheel > 0, 1, 359)) % 360
		} else {
			f := util.Select(wheel > 0, float32(0.94), 1/0.94)
			if io.KeyAlt() {
				v.zoomAt(f, 300/max(v.max.X-v.min.X, 1), 60800/max(v.max.X-v.min.X, 1), &mouse)
				pr.Center, pr.Range = v.Center, v.FtPx*(v.max.X-v.min.X)/100
			} else {
				a.setRange(pr.Range * f)
			}
		}
	}

	// Dragging with the right button moves the map; a click of it edits a
	// target.
	if imgui.IsMouseClickedBool(platform.MouseButtonSecondary) {
		a.panning, a.panned = true, 0
	}
	if a.panning || a.command == "MAP RPOS" {
		dm := io.MouseDelta()
		if dm.X != 0 || dm.Y != 0 {
			from, to := v.feet(imgui.Vec2{X: mouse.X - dm.X, Y: mouse.Y - dm.Y}), v.feet(mouse)
			if a.panned += cabAbs32(dm.X) + cabAbs32(dm.Y); a.panned > 4 || a.command == "MAP RPOS" {
				pr.Center[0] += from[0] - to[0]
				pr.Center[1] += from[1] - to[1]
			}
		}
	}
	if a.panning && imgui.IsMouseReleased(platform.MouseButtonSecondary) {
		a.panning = false
		if a.panned <= 4 && over != nil {
			a.startEdit(*over)
		} else if a.panned <= 4 {
			a.edit = ""
		}
	}
	if !click {
		return
	}
	if mouse.Y < map0.Y+22 && mouse.X < map0.X+900 {
		pr.WindOnly = !pr.WindOnly
		return
	}
	if a.command == "MAP RPOS" {
		a.command = ""
		return
	}
	if over == nil {
		if a.command != "" {
			a.respond("NO TARGET")
		}
		return
	}
	if io.KeyCtrl() {
		// As on STARS and in CRC.
		scope.KeyUpRequestFlightPlanWindow(over.Callsign)
		return
	}
	if a.command == cabDeleteCommand {
		cabDelete(c, over.Callsign)
		a.command = ""
		return
	}
	tag := a.tag(over.Callsign)
	switch a.command {
	case "TRK SUSP":
		tag.suspended = !tag.suspended
	case "TERM CNTL":
		tag.terminated = true
	case "INIT CNTL":
		tag.terminated, tag.suspended, tag.hidden = false, false, false
	case "TRACK ALERT INHIB":
		d.safety.inhibit[over.Callsign] = !d.safety.inhibit[over.Callsign]
		a.respond(string(over.Callsign) + util.Select(d.safety.inhibit[over.Callsign], " INHIBITED", " ENABLED"))
	default:
		if a.typed != "" {
			a.leader(tag, a.typed)
			a.typed = ""
			return
		}
		// Shows or hides its data block.
		if pr.NoDB {
			tag.shown = !tag.shown
		} else {
			tag.hidden = !tag.hidden
		}
	}
	a.command = ""
}

func cabAbs32(x float32) float32 { return float32(gomath.Abs(float64(x))) }

func (a *asdexView) setRange(r float32) { a.prefs.Range = min(max(r, 3), 608) }

// leader carries out what was typed for a target, or for all with a nil
// tag: a keypad digit for the direction, / and a number for the length.
func (a *asdexView) leader(tag *asdexTag, s string) bool {
	if n, ok := strings.CutPrefix(s, "/"); ok {
		l, err := strconv.Atoi(n)
		if err != nil || l < 0 || l > 15 {
			a.respond("INVALID ENTRY")
			return false
		}
		if tag != nil {
			tag.length = max(l, 1)
		} else {
			a.prefs.Leader = max(l, 1)
			for _, t := range a.tags {
				t.length = 0
			}
		}
		return true
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		if tag != nil {
			tag.dir = int(s[0] - '0')
		} else {
			a.prefs.LeadDir = int(s[0] - '0')
			for _, t := range a.tags {
				t.dir = 0
			}
		}
		return true
	}
	a.respond("INVALID ENTRY")
	return false
}

func (a *asdexView) startEdit(t sim.CabTarget) {
	if !asdexKnown(t) {
		a.respond("INVALID TRACK")
		return
	}
	tag := a.tag(t.Callsign)
	a.edit, a.editRow, a.editSP = t.Callsign, 0, [2]string{tag.sp1, tag.sp2}
	a.menu, a.command, a.typed, a.response = "", "", "", ""
}

func (a *asdexView) moveEdit(by int) {
	a.editRow = (a.editRow + by + len(asdexEditRows)) % len(asdexEditRows)
}

func (a *asdexView) keys(d *cabDisplays, c *client.ControlClient, p platform.Platform) {
	ks := p.GetKeyboard()
	pressed := func(k imgui.Key) bool { return imgui.IsKeyPressedBoolV(k, true) }
	io := imgui.CurrentIO()
	if io.KeyCtrl() {
		return
	}
	enter := pressed(imgui.KeyEnter) || pressed(imgui.KeyKeypadEnter)
	esc := pressed(imgui.KeyEscape)

	if a.spin != nil {
		if esc || enter {
			a.endSpin(p)
		} else if pressed(imgui.KeyUpArrow) {
			a.turnSpinner(1)
		} else if pressed(imgui.KeyDownArrow) {
			a.turnSpinner(-1)
		}
		return
	}
	if a.edit != "" {
		switch {
		case esc:
			a.edit = ""
		case pressed(imgui.KeyUpArrow):
			a.moveEdit(-1)
		case pressed(imgui.KeyDownArrow):
			a.moveEdit(1)
		case enter:
			if a.editRow == len(asdexEditRows)-1 {
				tag := a.tag(a.edit)
				tag.sp1, tag.sp2 = a.editSP[0], a.editSP[1]
				a.edit = ""
			} else {
				a.moveEdit(1)
			}
		default:
			if a.editRow < 5 {
				if ks != nil && ks.Input != "" || pressed(imgui.KeyBackspace) {
					a.respond("INVALID ENTRY")
				}
				return
			}
			sp := &a.editSP[a.editRow-5]
			if pressed(imgui.KeyBackspace) && *sp != "" {
				*sp = (*sp)[:len(*sp)-1]
			}
			if ks != nil {
				for _, ch := range strings.ToUpper(ks.Input) {
					if ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
						if len(*sp) >= 7 {
							a.respond("INVALID ENTRY")
							break
						}
						*sp += string(ch)
					}
				}
			}
		}
		return
	}

	for i, f := range []func(){
		func() { a.respond("FEATURE NOT ADDED") },
		func() { a.menu = "RWY CONFIG" },
		func() { a.command = "INIT CNTL" },
		func() { a.command = "TRK SUSP" },
		func() { a.command = "TERM CNTL" },
		func() { a.prefs.NoDB = !a.prefs.NoDB; a.clearShown() },
		func() { a.respond("FEATURE NOT ADDED") },
		func() { a.pushUndo(); a.command = "MAP RPOS" },
		func() { a.undoView() },
		func() { a.prefs.Night = !a.prefs.Night },
		nil,
		func() { d.safety.silence() },
	} {
		if f != nil && pressed(imgui.KeyF1+imgui.Key(i)) {
			f()
		}
	}
	switch {
	case esc:
		if a.typed != "" || a.command != "" {
			a.typed, a.command = "", ""
		} else {
			a.menu = asdexParent[a.menu]
		}
		a.response = ""
	case cabDeletePressed():
		a.typed, a.menu, a.command, a.response = "", "", cabDeleteCommand, ""
	case enter && a.typed != "":
		if a.leader(nil, a.typed) {
			a.response = ""
		}
		a.typed = ""
	case pressed(imgui.KeyBackspace) && a.typed != "":
		a.typed = a.typed[:len(a.typed)-1]
	default:
		if ks != nil {
			for _, ch := range strings.ToUpper(ks.Input) {
				if (ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch == '/') && len(a.typed) < 12 {
					a.typed += string(ch)
				}
			}
		}
	}
}

func (a *asdexView) clearShown() {
	for _, t := range a.tags {
		t.hidden, t.shown = false, false
	}
}

func (a *asdexView) undoView() {
	if n := len(a.undo); n > 0 {
		u := a.undo[n-1]
		a.undo = a.undo[:n-1]
		a.prefs.Range, a.prefs.Center, a.prefs.Rotate = u.Range, u.Center, u.Rotate
	}
}

///////////////////////////////////////////////////////////////////////////
// The DCB

func (a *asdexView) startSpin(s asdexSpinner) {
	a.pushUndo()
	a.spin, a.spinAt = &s, imgui.MousePos()
}

func (a *asdexView) turnSpinner(wheel float32) {
	s := a.spin
	step := s.step
	if s.name == "RANGE" {
		step = max(1, int(a.prefs.Range/30))
		wheel = -wheel // up zooms in, as without the button
	}
	n := s.get() + util.Select(wheel > 0, step, -step)
	if s.wrap {
		n = (n + s.hi + 1) % (s.hi + 1)
	}
	s.set(min(max(n, s.lo), s.hi))
}

// endSpin ends it, with the cursor back where it was.
func (a *asdexView) endSpin(p platform.Platform) {
	a.spin = nil
	mv := imgui.MainViewport().Pos()
	p.SetMousePosition([2]float32{a.spinAt.X - mv.X, a.spinAt.Y - mv.Y})
}

var asdexParent = map[string]string{"RWY CONFIG": "SAFETY LOGIC", "TOWER CONFIG": "SAFETY LOGIC", "CLOSED RWY": "SAFETY LOGIC",
	"ARR ALERTS": "SAFETY LOGIC"}

// asdexButton is a button of the DCB in a column, 0 to 13, over both rows
// or in one of them.
type asdexBtn struct {
	col, row int // row 0 or 1, 2 for both
	text     string
	menu     bool // lighter: opens a menu
	on       int  // for "X/Y" on the last line: 1 if X is the active one, 2 if Y, 0 for neither
	do       func()
}

func (a *asdexView) dcbHeight(width float32) float32 {
	return float32(2*asdexDCBSizes[a.dcbSize(width)].row + 3)
}

// The DCB's sizes: how wide a button is, the height of a row, and the font.
// It takes the largest that fits the window, up to its character size.
var asdexDCBSizes = []struct{ w, row, font int }{{84, 30, 1}, {84, 30, 1}, {114, 40, 2}, {140, 50, 3}}

func (a *asdexView) dcbSize(width float32) int {
	size := min(max(a.prefs.Chars[charsDCB], 1), 3)
	for size > 1 && float32(14*asdexDCBSizes[size].w+3) > width {
		size--
	}
	return size
}

func (a *asdexView) drawDCB(d *cabDisplays, c *client.ControlClient, p platform.Platform, dl *imgui.DrawList, p0, p1, mouse imgui.Vec2, hovered bool) bool {
	pr := &a.prefs
	size := asdexDCBSizes[a.dcbSize(p1.X-p0.X)]
	brite := pr.Brite[briteDCB]
	dl.AddRectFilledV(p0, p1, asdexButton.lit(brite), 0, 0)
	w, row0 := float32(size.w), float32(size.row)
	x0 := p0.X + max(float32(int((p1.X-p0.X-14*w-3)/2)), 0)
	ft := d.asdexFont(size.font)
	ft.line = util.Select(size.font == 1, float32(13), ft.line+2)
	inside := hovered && mouse.Y >= p0.Y && mouse.Y < p1.Y && mouse.X >= p0.X && mouse.X < p1.X

	// The outside of a button's border; it shares its lines with the next.
	rect := func(col, row int) (imgui.Vec2, imgui.Vec2) {
		y0, y1 := p0.Y, p0.Y+2*row0+3
		if row == 0 {
			y1 = p0.Y + row0 + 3
		} else if row == 1 {
			y0 = p0.Y + row0
		}
		x := x0 + float32(col)*w
		return imgui.Vec2{X: x, Y: y0}, imgui.Vec2{X: x + w + 3, Y: y1}
	}
	buttons := a.buttons(d, p)
	taken, last := [14]bool{}, 0
	for _, b := range buttons {
		taken[b.col] = true
		last = max(last, b.col)
	}
	// Where it does not fit, the wheel goes along it, a button at a time, as
	// in CRC (Sam, 1-1) and in the same way as on STARS (stars/dcb.go).
	if a.menu != a.dcbMenu {
		a.dcbMenu, a.dcbScroll = a.menu, 0
	}
	most := max(float32(last+1)*w+3-(p1.X-p0.X), 0)
	if wheel := imgui.CurrentIO().MouseWheel(); wheel != 0 && inside && a.spin == nil {
		a.dcbScroll -= math32Clamp(wheel, -1, 1) * w // down goes to the right
	}
	a.dcbScroll = math32Clamp(a.dcbScroll, 0, most)
	x0 -= a.dcbScroll
	for i, t := range taken {
		if !t {
			buttons = append(buttons, asdexBtn{col: i, row: 2})
		}
	}
	border := asdexBorder.lit(brite)
	for _, b := range buttons {
		q0, q1 := rect(b.col, b.row)
		if b.menu {
			dl.AddRectFilledV(q0, q1, asdexMenuBtn.lit(brite), 0, 0)
		}
		dl.AddRectFilledV(q0, imgui.Vec2{X: q1.X, Y: q0.Y + 3}, border, 0, 0)
		dl.AddRectFilledV(imgui.Vec2{X: q0.X, Y: q1.Y - 3}, q1, border, 0, 0)
		dl.AddRectFilledV(q0, imgui.Vec2{X: q0.X + 3, Y: q1.Y}, border, 0, 0)
		dl.AddRectFilledV(imgui.Vec2{X: q1.X - 3, Y: q0.Y}, q1, border, 0, 0)
	}
	for _, b := range buttons {
		q0, q1 := rect(b.col, b.row)
		over := inside && a.spin == nil && mouse.X >= q0.X && mouse.X < q1.X && mouse.Y >= q0.Y && mouse.Y < q1.Y && b.do != nil
		active := a.spin != nil && strings.HasPrefix(strings.ReplaceAll(b.text, "\n", " "), a.spin.name)
		a.drawButton(dl, ft, q0, q1, b, over || active, brite)
		if over && imgui.IsMouseClickedBool(platform.MouseButtonPrimary) {
			a.command, a.typed, a.response = "", "", ""
			b.do()
			return true
		}
	}
	// A small arrow where there is more.
	mid := (p0.Y + p1.Y) / 2
	for _, side := range []struct {
		more bool
		x, d float32
	}{{a.dcbScroll > 0, p0.X + 3, 7}, {a.dcbScroll < most, p1.X - 3, -7}} {
		if side.more {
			dl.AddTriangleFilled(imgui.Vec2{X: side.x, Y: mid}, imgui.Vec2{X: side.x + side.d, Y: mid - 7}, imgui.Vec2{X: side.x + side.d, Y: mid + 7}, asdexActive.lit(95))
		}
	}
	if a.spin != nil && inside {
		if wheel := imgui.CurrentIO().MouseWheel(); wheel != 0 {
			a.turnSpinner(wheel)
		}
		if imgui.IsMouseClickedBool(platform.MouseButtonPrimary) || imgui.IsMouseClickedBool(platform.MouseButtonSecondary) {
			a.endSpin(p)
		}
	}
	return inside
}

func (a *asdexView) drawButton(dl *imgui.DrawList, ft cabFont, q0, q1 imgui.Vec2, b asdexBtn, over bool, brite int) {
	if b.text == "" {
		return
	}
	white, yellow, green := asdexText.lit(brite), asdexActive.lit(brite), asdexGreen.lit(brite)
	lines := strings.Split(b.text, "\n")
	y := (q0.Y+q1.Y)/2 - (float32(len(lines)-1)*ft.line+ft.cap)/2
	for i, l := range lines {
		x := (q0.X+q1.X)/2 - ft.width(l)/2 - 0.5
		if first, second, ok := strings.Cut(l, "/"); ok && b.on != 0 && i == len(lines)-1 {
			c1, c2 := white, white
			if b.on == 1 {
				c1 = yellow
			} else {
				c2 = yellow
			}
			slash := white
			if over {
				slash = green
				if b.on == 1 {
					c2 = green
				} else {
					c1 = green
				}
			}
			ft.draw(dl, x, y, first, c1)
			ft.draw(dl, x+ft.width(first), y, "/", slash)
			ft.draw(dl, x+ft.width(first+"/"), y, second, c2)
		} else {
			col := white
			if b.on == 1 && !ok {
				col = util.Select(i == len(lines)-1, yellow, white)
			}
			if over {
				col = green
			}
			ft.draw(dl, x, y, l, col)
		}
		y += ft.line
	}
}

// drawSmallDCB is what is left with the DCB off.
func (a *asdexView) drawSmallDCB(d *cabDisplays, dl *imgui.DrawList, p0, p1, mouse imgui.Vec2, hovered bool) bool {
	ft := d.asdexFont(1)
	q0, q1 := imgui.Vec2{X: p1.X - 88, Y: p0.Y + 2}, imgui.Vec2{X: p1.X - 3, Y: p0.Y + 34}
	dl.AddRectFilledV(q0, q1, asdexButton.lit(95), 0, 0)
	dl.AddRectV(q0, q1, asdexBorder.lit(95), 0, 0, 3)
	over := hovered && mouse.X >= q0.X && mouse.X < q1.X && mouse.Y >= q0.Y && mouse.Y < q1.Y
	a.drawButton(dl, ft, q0, q1, asdexBtn{text: "DCB\nON/OFF", on: 2}, over, 95)
	if over && imgui.IsMouseClickedBool(platform.MouseButtonPrimary) {
		a.prefs.NoDCB = false
	}
	return over
}

func (a *asdexView) buttons(d *cabDisplays, p platform.Platform) []asdexBtn {
	pr := &a.prefs
	notAdded := func() { a.respond("FEATURE NOT ADDED") }
	menu := func(m string) func() { return func() { a.menu = m; a.edit = "" } }
	onOff := func(b bool) int { return util.Select(b, 1, 2) }
	flip := func(b *bool) func() { return func() { *b = !*b } }
	spinner := func(name string, v *int, step, lo, hi int) func() {
		return func() {
			a.startSpin(asdexSpinner{name: name, get: func() int { return *v }, set: func(n int) { *v = n }, step: step, lo: lo, hi: hi})
		}
	}
	command := func(s string) func() { return func() { a.command = s } }
	sl := d.safety

	switch a.menu {
	case "BRITE":
		names := []string{"HOLD BARS", "MVMENT\nAREA", "BAKGND", "TRACK", "DATA\nBLOCKS", "LISTS", "TEMP MAP\nAREAS", "TEMP MAP\nTEXT", "DCB"}
		var bs []asdexBtn
		for i, n := range names {
			bs = append(bs, asdexBtn{col: i + 2, row: 2, text: n + "\n" + strconv.Itoa(pr.Brite[i]),
				do: spinner(strings.ReplaceAll(n, "\n", " "), &pr.Brite[i], 5, 5, 99)})
		}
		return append(bs, asdexBtn{col: 11, row: 2, text: "DONE", do: menu("")})

	case "CHAR SIZE":
		names := []string{"DATA\nBLOCK", "DCB", "COAST\nSUSPEND", "TEMP DATA", "PREVIEW\nAREA"}
		var bs []asdexBtn
		for i, n := range names {
			bs = append(bs, asdexBtn{col: i + 4, row: 2, text: n + "\n" + strconv.Itoa(pr.Chars[i]),
				do: spinner(strings.ReplaceAll(n, "\n", " "), &pr.Chars[i], 1, 1, util.Select(i == charsDCB, 3, 6))})
		}
		return append(bs, asdexBtn{col: 9, row: 2, text: "DONE", do: menu("")})

	case "SAFETY LOGIC":
		return []asdexBtn{
			{col: 2, row: 2, text: "CLOSED\nRWY", menu: true, do: menu("CLOSED RWY")},
			{col: 3, row: 2, text: "RWY\nCONFIG", menu: true, do: menu("RWY CONFIG")},
			{col: 4, row: 2, text: "TOWER\nCONFIG", menu: true, do: menu("TOWER CONFIG")},
			{col: 5, row: 2, text: "ARR\nALERTS", menu: true, do: menu("ARR ALERTS")},
			{col: 6, row: 2, text: "TRACK\nALERT\nINHIB", do: command("TRACK ALERT INHIB")},
			{col: 7, row: 2, text: "ALL\nTRACKS\nENABLE", do: func() { clear(sl.inhibit) }},
			{col: 8, row: 2, text: "ALERT\nRPOS", do: notAdded},
			{col: 9, row: 2, text: "VOL\n" + strconv.Itoa(sl.volume), do: spinner("VOL", &sl.volume, 5, 1, 99)},
			{col: 10, row: 2, text: "VOL\nTEST", do: func() { sl.tone(p) }},
			{col: 11, row: 2, text: "DONE", do: menu("")},
		}

	case "TOWER CONFIG":
		return []asdexBtn{
			{col: 2, row: 0, text: "MONITOR\nON", on: 1, do: func() {}},
			{col: 2, row: 1, text: "TOWER\nON/OFF", on: onOff(sl.towerOn), do: flip(&sl.towerOn)},
			{col: 10, row: 2, text: "DONE", do: menu("SAFETY LOGIC")},
		}

	case "RWY CONFIG":
		var bs []asdexBtn
		for i := range 20 {
			b := asdexBtn{col: 1 + i/2, row: i % 2, text: strconv.Itoa(i + 1)}
			if i < len(safetyConfigs) {
				b.text += "\n" + safetyConfigs[i]
				b.do = func() { sl.config = i; a.menu = "SAFETY LOGIC" }
				if i == sl.config {
					b.on = 1
				}
			}
			bs = append(bs, b)
		}
		return append(bs, asdexBtn{col: 12, row: 2, text: "DONE", do: menu("SAFETY LOGIC")})

	case "CLOSED RWY", "ARR ALERTS":
		var bs []asdexBtn
		for i, rw := range d.maps.sf.Runways {
			m, words := sl.closed, "OPN/CLSD"
			if a.menu == "ARR ALERTS" {
				m, words = sl.arrOff, "ON/OFF"
			}
			bs = append(bs, asdexBtn{col: i / 2, row: i % 2, text: strings.ReplaceAll(rw.ID, "/", " - ") + "\n" + words, on: onOff(!m[rw.ID]),
				do: func() { m[rw.ID] = !m[rw.ID] }})
		}
		return append(bs, asdexBtn{col: 13, row: 2, text: "DONE", do: menu("SAFETY LOGIC")})

	case "DB EDIT":
		return []asdexBtn{
			{col: 4, row: 2, text: "FULL/PART", on: onOff(!pr.Partial), do: flip(&pr.Partial)},
			{col: 5, row: 0, text: "ALTITUDE\nON/OFF", on: onOff(pr.Altitude), do: flip(&pr.Altitude)},
			{col: 5, row: 1, text: "TYPE\nON/OFF", on: onOff(pr.Type), do: flip(&pr.Type)},
			{col: 6, row: 0, text: "SENSORS\nON/OFF", on: onOff(pr.Sensors), do: flip(&pr.Sensors)},
			{col: 6, row: 1, text: "CAT\nON/OFF", on: onOff(pr.Cat), do: flip(&pr.Cat)},
			{col: 7, row: 0, text: "FIX\nON/OFF", on: onOff(pr.Fix), do: flip(&pr.Fix)},
			{col: 7, row: 1, text: "VELOCITY\nON/OFF", on: onOff(pr.Velocity), do: flip(&pr.Velocity)},
			{col: 8, row: 2, text: "SCRATCH\nPAD\nON/OFF", on: onOff(pr.Scratch), do: flip(&pr.Scratch)},
			{col: 9, row: 2, text: "DONE", do: menu("")},
		}

	case "TOOLS":
		tools := []asdexBtn{
			{col: 1, row: 2, text: "RANGE\n" + strconv.Itoa(int(pr.Range+0.5)), do: a.rangeSpinner},
			{col: 2, row: 0, text: "MAP\nRPOS", do: func() { a.pushUndo(); a.command = "MAP RPOS" }},
			{col: 2, row: 1, text: "ROTATE", do: a.rotateSpinner},
			{col: 3, row: 0, text: "NEW\nWINDOW", do: notAdded},
			{col: 3, row: 1, text: "RESIZE\nWINDOW", do: notAdded},
			{col: 4, row: 0, text: "DELETE\nWINDOW", do: notAdded},
			{col: 4, row: 1, text: "WINDOW\nRPOS", do: notAdded},
			{col: 5, row: 0, text: "HISTORY\nON/OFF", on: onOff(pr.History), do: flip(&pr.History)},
			{col: 5, row: 1, text: "HISTORY\n" + strconv.Itoa(pr.HistoryN), do: spinner("HISTORY", &pr.HistoryN, 1, 1, 7)},
			{col: 6, row: 0, text: "COAST\nON/OFF", on: 1, do: notAdded},
			{col: 6, row: 1, text: "COAST\nRPOS", do: notAdded},
			{col: 7, row: 0, text: "PREVIEW\nRPOS", do: notAdded},
			{col: 7, row: 1, text: "CSR SPD\n1", do: notAdded},
			{col: 8, row: 2, text: "CSR\nHOME\nON/OFF", on: 2, do: notAdded},
			{col: 9, row: 0, text: "DCB\nTOP", do: notAdded},
			{col: 9, row: 1, text: "DCB\nLEFT", do: notAdded},
			{col: 10, row: 0, text: "DCB\nRIGHT", do: notAdded},
			{col: 10, row: 1, text: "DCB\nBOTTOM", do: notAdded},
			{col: 11, row: 0, text: "CHG\nPWD", menu: true, do: notAdded},
			{col: 11, row: 1, text: "PLAY\nBACK", menu: true, do: notAdded},
		}
		if d.maps.sf.SAID {
			pr.RingNM = max(pr.RingNM, 1)
			return append(tools,
				asdexBtn{col: 12, row: 0, text: "RNG RNG\nON/OFF", on: onOff(pr.Rings), do: flip(&pr.Rings)},
				asdexBtn{col: 12, row: 1, text: "RNG RING\nSCALE\n" + strconv.Itoa(pr.RingNM), do: spinner("RNG RING SCALE", &pr.RingNM, 1, 1, 50)},
				asdexBtn{col: 13, row: 0, text: "LABEL\nDE-CNFLT\nON/OFF", on: onOff(!pr.Overlap), do: flip(&pr.Overlap)},
				asdexBtn{col: 13, row: 1, text: "DONE", do: menu("")})
		}
		return append(tools, asdexBtn{col: 12, row: 2, text: "DONE", do: menu("")})
	}

	logic := asdexBtn{col: 5, row: 2, text: "SAFETY\nLOGIC\n" + safetyConfigs[sl.config], menu: true, do: menu("SAFETY LOGIC")}
	if d.maps.sf.SAID {
		logic = asdexBtn{col: 5, row: 2, text: "ONLINE", on: 1, do: func() {}}
	}
	return []asdexBtn{
		{col: 0, row: 2, text: "RANGE\n" + strconv.Itoa(int(pr.Range+0.5)), do: a.rangeSpinner},
		{col: 1, row: 0, text: "MAP\nRPOS", do: func() { a.pushUndo(); a.command = "MAP RPOS" }},
		{col: 1, row: 1, text: "ROTATE", do: a.rotateSpinner},
		{col: 2, row: 0, text: "UNDO", do: a.undoView},
		{col: 2, row: 1, text: "DEFAULT", do: func() {
			a.pushUndo()
			pr.Range = 0 // draw fits it
		}},
		{col: 3, row: 0, text: "PREF", menu: true, do: notAdded},
		{col: 3, row: 1, text: "DAY/NITE", on: onOff(!pr.Night), do: flip(&pr.Night)},
		{col: 4, row: 0, text: "BRITE", menu: true, do: menu("BRITE")},
		{col: 4, row: 1, text: "CHAR\nSIZE", menu: true, do: menu("CHAR SIZE")},
		logic,
		{col: 6, row: 2, text: "TOOLS", menu: true, do: menu("TOOLS")},
		{col: 7, row: 0, text: "VECTOR\nON/OFF", on: onOff(pr.Vector), do: flip(&pr.Vector)},
		{col: 7, row: 1, text: "VECTOR\n" + strconv.Itoa(pr.VectorS), do: spinner("VECTOR", &pr.VectorS, 1, 1, 20)},
		{col: 8, row: 0, text: "TEMP\nDATA", menu: true, do: notAdded},
		{col: 8, row: 1, text: "LDR LNG\n" + strconv.Itoa(pr.Leader), do: spinner("LDR LNG", &pr.Leader, 1, 1, 15)},
		{col: 9, row: 0, text: "LOCAL\n101-188", menu: true, do: notAdded},
		{col: 9, row: 1, text: "LOCAL\n189-276", menu: true, do: notAdded},
		{col: 10, row: 0, text: "DB\nAREA", menu: true, do: notAdded},
		{col: 10, row: 1, text: "DB EDIT", menu: true, do: menu("DB EDIT")},
		{col: 11, row: 0, text: "DB\nON/OFF", on: onOff(!pr.NoDB), do: func() { pr.NoDB = !pr.NoDB; a.clearShown() }},
		{col: 11, row: 1, text: "INIT\nCNTL", do: command("INIT CNTL")},
		{col: 12, row: 0, text: "TRK\nSUSP", do: command("TRK SUSP")},
		{col: 12, row: 1, text: "TERM\nCNTL", do: command("TERM CNTL")},
		{col: 13, row: 0, text: "DCB\nON/OFF", on: 1, do: flip(&pr.NoDCB)},
		{col: 13, row: 1, text: "OPER\nMODE", menu: true, do: notAdded},
	}
}

func (a *asdexView) rangeSpinner() {
	a.startSpin(asdexSpinner{name: "RANGE", get: func() int { return int(a.prefs.Range + 0.5) }, set: func(n int) { a.setRange(float32(n)) },
		step: 5, lo: 3, hi: 608})
}

func (a *asdexView) rotateSpinner() {
	a.startSpin(asdexSpinner{name: "ROTATE", get: func() int { return a.prefs.Rotate }, set: func(n int) { a.prefs.Rotate = n }, step: 1, lo: 0, hi: 359, wrap: true})
}

// asdexTargets are the targets the surface sensors see: everything on the
// airport, and aircraft in the air below the ceiling near it.
func (d *cabDisplays) asdexTargets() []sim.CabTarget {
	var out []sim.CabTarget
	if d.targets.state == nil {
		return nil
	}
	for _, t := range d.targets.state.Targets {
		if d.maps.sf.SAID && t.Standby {
			continue // it only hears transponders
		}
		if t.Airborne && (t.Alt > d.maps.sf.Elevation+1150 || feetDist(t.P, sim.FeetPt{}) > 15*6076) {
			continue
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b sim.CabTarget) int { return strings.Compare(string(a.Callsign), string(b.Callsign)) })
	return out
}
