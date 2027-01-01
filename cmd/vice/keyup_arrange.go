// cmd/vice/keyup_arrange.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: Arrange screens (Sam, 1-1). At the left is what there is: the
// displays and the small windows. At the right are the monitors as they stand
// on the desk, small, with what is on them. Everything goes by dragging: a
// display from the list to a monitor, next to or in place of another one, or
// as a tab; a display that is there already to somewhere else; the edges
// between them; and the small windows, which stay against each other and
// against the displays. What changes here changes at once on the monitors
// themselves. It comes up by itself the first time at a place, for each kind
// of scenario, and is on the pause screen after that.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

type arrangeDrag int

const (
	dragNone   arrangeDrag = iota
	dragItem               // a display
	dragEdge               // between boxes
	dragCorner             // of a box
	dragSmall              // a small window
	dragSmallSize
)

// arrangeCard is a monitor as it is drawn.
type arrangeCard struct {
	s        *cabScreen
	n        int // its number, from 1
	name     string
	whole    bool
	p0, p1   imgui.Vec2 // the monitor
	pos      imgui.Vec2 // the part with the boxes
	size     imgui.Vec2
	abs, asz imgui.Vec2 // that on the screen itself
}

func (k *arrangeCard) contains(p imgui.Vec2) bool {
	return p.X >= k.pos.X && p.X < k.pos.X+k.size.X && p.Y >= k.pos.Y && p.Y < k.pos.Y+k.size.Y
}

func (k *arrangeCard) part(p imgui.Vec2) (x, y float32) {
	return (p.X - k.pos.X) / k.size.X, (p.Y - k.pos.Y) / k.size.Y
}

// boxOf is a box on a card, in pixels.
func (k *arrangeCard) boxOf(r boxRect) (p0, p1 imgui.Vec2) { return boxPixels(r, k.pos, k.size) }

// dropZone is where a display goes that is let go over a box.
type dropZone int

const (
	dropNone dropZone = iota
	dropRoom          // in an empty part of a monitor
	dropFill          // in an empty box
	dropSwap          // in place of what is there
	dropTab
	dropLeft
	dropRight
	dropTop
	dropBottom
)

// arrangeDrop is where what is dragged would go now.
type arrangeDrop struct {
	zone dropZone
	s    *cabScreen
	box  *cabBox
	rect boxRect // that it would get
	say  string
}

type arrangeState struct {
	shown, first bool
	wantPause    bool // at the start: hold the traffic
	paused       bool // which was done
	resume       bool
	d            *cabDisplays
	before       []ScreenConfig // to go back to
	beforeSmall  map[string]*smallPlace
	beforeLayout *LayoutConfig
	choosing     bool          // between the layouts (keyup_layouts.go)
	remove       *LayoutConfig // asked whether to delete it
	screen       *cabScreen    // the one the presets are for

	kind arrangeDrag
	card *cabScreen // where the drag began
	box  *cabBox
	edge layoutEdge
	// What is dragged: a new display of a kind, one that is there, or all
	// that is in a box.
	mode  string
	tab   *cabTab
	all   bool
	was   *smallPlace
	press arrangeHot // what the drag began on
	sides [4]bool    // of a small window, that are dragged
	from  imgui.Vec2
	off   imgui.Vec2
	moved bool

	name      string // of the layout
	noName    bool   // one tried to go on without
	focusName bool
	note      string
	help      string // what a drag does now
}

var keyUpArrange arrangeState

// start brings it up at the start of a session, if there is something to do:
// the first time at a place, or to choose between layouts.
func (a *arrangeState) start(d *cabDisplays) {
	*a = arrangeState{}
	if n := len(d.saved.Layouts); n != 1 {
		a.open(d, true)
		a.choosing = n > 1
	}
}

// open brings the screen up.
func (a *arrangeState) open(d *cabDisplays, first bool) {
	if d == nil {
		return
	}
	d.save()
	*a = arrangeState{shown: true, first: first, wantPause: first, d: d, before: d.screenConfigs(), beforeLayout: d.layout}
	a.beforeSmall = d.smallNow()
	d.putSmall(a.beforeSmall) // from here on they are where this screen has them
	a.screen = d.screens[0]
	if d.layout != nil {
		a.name = d.layout.Name
	}
	keyUpMulti.menu = false
}

// done keeps the screens as they are, and goes on.
func (a *arrangeState) done() {
	if d := a.d; d != nil {
		// Boxes that nothing was put in.
		for _, s := range d.screens {
			for _, b := range slices.Clone(s.boxes) {
				if len(d.tabsOf(b)) == 0 {
					d.dropBox(s, b)
				}
			}
		}
		name := strings.TrimSpace(a.name)
		if name == "" {
			name = d.layoutName()
		}
		if d.layout == nil {
			d.layout = &LayoutConfig{}
			d.saved.Layouts = append(d.saved.Layouts, d.layout)
		}
		d.layout.Name = ""
		d.layout.Name = d.freeName(name)
		d.layout.Used = time.Now().Unix()
		d.saved.Last = d.layout.Name
		d.save()
	}
	a.shown, a.kind, a.resume = false, dragNone, a.paused
	a.d = nil
}

func (a *arrangeState) cancel() {
	d := a.d
	if d.layout = a.beforeLayout; a.beforeLayout != nil {
		d.saved.Last = a.beforeLayout.Name
	}
	small := d.smallSaved(a.beforeSmall)
	d.load(a.before)
	d.loading = small
	a.shown, a.kind, a.d = false, dragNone, nil
}

func (a *arrangeState) draw(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform) {
	if a.resume {
		if c == nil || !c.Connected() {
			a.resume = false
		} else if c.State.Paused {
			a.resume = false
			c.ToggleSimPause()
		}
	}
	if !a.shown {
		return
	}
	if c == nil || !c.Connected() || a.d != keyUpCab || a.d.client != c {
		a.shown, a.d = false, nil
		return
	}
	if a.wantPause {
		a.wantPause = false
		if !c.State.Paused && !keyUpShared(mgr) && !keyUpGuest(mgr) {
			c.ToggleSimPause()
			a.paused = true
		}
	}
	d := a.d
	if !slices.Contains(d.screens, a.screen) {
		a.screen = d.screens[0]
	}

	vp := imgui.MainViewport()
	pos, size := vp.Pos(), vp.Size()
	if size.X < 200 || size.Y < 200 {
		return
	}
	keyUpPanel("##keyuparrange", pos, size, imgui.Vec4{X: 0.043, Y: 0.051, Z: 0.059, W: 1})
	defer keyUpEndPanel()
	if !imgui.IsPopupOpenStr("##copylayout") { // that is in front of it
		imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	}
	scale := math32Clamp(min(size.X/1440, size.Y/900), 0.62, 1.7)
	u := &lobbyScreen{dl: imgui.WindowDrawList(), o: pos, s: scale, w: size.X / scale, h: size.Y / scale, mouse: imgui.MousePos(), frozen: hasActiveModalDialogs()}

	const margin = 40 // the title, the name and the buttons are in the corners
	w, x := u.w-2*margin, float32(margin)
	if a.choosing {
		w = min(w, 1280)
		a.chooseLayout(u, p, (u.w-w)/2, w)
		return
	}
	u.text(x, 46, 34, true, lobbyWhite, "Arrange screens", 0)
	sub := "For " + d.key() + ". KeyUp opens your screens like this every time."
	if a.first {
		sub += " You can change it or add another one later: Ctrl+P."
	}
	u.text(x, 82, 16, false, lobbySoft, sub, 0)
	a.nameField(u, x+w-300, 26, 300) // for who has more than one

	const listW, top = 222, 120
	rx, rw := x+listW+30, w-listW-30
	cards := a.cards(u, p, rx, top+108, rw, u.h-top-108-190)
	a.presets(u, cards, rx, top)

	// All of it below is one large button, so that a drag can begin in the
	// list and end on a monitor.
	a.help = ""
	a.list(u, x, top, listW, u.h-top-88)
	// What is under the monitors first: the area to drag in goes around all of
	// them, and with one that is taller it is over the buttons of the others.
	a.below(u, p, cards)
	a.preview(u, cards, x, top, listW)

	help := a.help
	if help == "" {
		help = "Drag a display from the left to a monitor. Drag one that is there to move it, or an edge to resize it."
	}
	by, bx := u.h-82, x
	u.text(u.w/2, by+22, 15, a.help != "", util2(a.help != "", lobbyWhite, lobbyGrey), help, 0.5)

	// The buttons.
	if len(d.saved.Layouts) > 0 {
		if u.button(bx, by, 160, 44, 16, "Other profiles...", lobbyPlain) {
			d.save()
			a.choosing = true
		}
		bx += 172
	}
	if u.button(bx, by, 130, 44, 16, "Start over", lobbyPlain) {
		d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool { d.park(t); return true })
		d.standard()
		if !d.cabin {
			d.putSmall(map[string]*smallPlace{displayMessages: d.smallStart(displayMessages), displayControllers: d.smallStart(displayControllers),
				displayCoach: d.smallStart(displayCoach)})
		}
		d.resolve(p)
		a.screen = d.screens[0]
	}
	label := "Done"
	if a.first {
		label = util.Select(a.paused, "Start", "Go")
	}
	finished := u.button(x+w-170, by, 170, 44, 18, label, lobbyMain)
	if !a.first && u.button(x+w-170-142, by, 130, 44, 16, "Cancel", lobbyPlain) {
		a.cancel()
	} else if finished && strings.TrimSpace(a.name) == "" {
		a.noName, a.focusName = true, true
	} else if finished {
		a.done()
	}
}

// presets are the layouts to start from, for the monitor that was clicked
// last.
func (a *arrangeState) presets(u *lobbyScreen, cards []*arrangeCard, x, y float32) {
	d := a.d
	heading := "Start from a preset"
	if len(cards) > 1 {
		for _, k := range cards {
			if k.s == a.screen {
				heading += fmt.Sprintf(" for monitor %d", k.n)
			}
		}
	}
	u.label(x, y+6, heading)
	on := presetOf(a.screen.rects())
	if a.screen != d.screens[0] && !a.screen.whole {
		on = -1
	}
	for i, pr := range screenPresets {
		const ph, bw, bh = 62, 62, 36
		pw := u.width(15, pr.name) + bw + 42
		hov, click := u.hit(x, y+20, pw, ph)
		sel := i == on
		u.rect(x, y+20, pw, ph, util2(sel, keyUpAlpha(lobbyBlue, 0.28), util2(hov, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.09}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.035})),
			util2(sel, keyUpLink, lobbyEdge), 8, util.Select(sel, float32(1.5), 1))
		for _, r := range pr.boxes {
			bx, by := x+14, y+20+(ph-bh)/2
			u.rect(bx+r[0]*bw+1, by+r[1]*bh+1, r.w()*bw-2, r.h()*bh-2, util2(sel, keyUpLink, imgui.Vec4{X: 0.47, Y: 0.52, Z: 0.56, W: 1}), imgui.Vec4{}, 1.5, 0)
		}
		u.text(x+bw+28, y+20+ph/2, 15, sel, util2(sel || hov, lobbyWhite, lobbySoft), pr.name, 0)
		if click && a.kind == dragNone {
			d.applyPresetChosen(a.screen, i)
		}
		x += pw + 12
	}
}

// label is a small heading, in spaced capitals.
func (u *lobbyScreen) label(x, y float32, s string) {
	u.text(x, y, 13, false, lobbyGrey, strings.Join(strings.Split(strings.ToUpper(s), ""), " "), 0)
}

// applyPresetChosen is for a click on a preset: another monitor becomes all
// KeyUp's with that.
func (d *cabDisplays) applyPresetChosen(s *cabScreen, preset int) {
	s.whole = true
	d.applyPreset(s, preset, true)
	if d.focus != nil {
		if _, _, t := d.find(d.focus.mode); t == nil {
			d.focusFirst()
		}
	}
}

// closeGap has the boxes that are left fill the place of one that went.
func (d *cabDisplays) closeGap(s *cabScreen, gap boxRect) {
	if s == d.screens[0] || s.whole {
		rects := s.rects()
		closeGap(rects, gap)
		s.setRects(rects)
	}
}

// cards works out where the monitors go, in an area in the design's units.
func (a *arrangeState) cards(u *lobbyScreen, p platform.Platform, x, y, w, h float32) []*arrangeCard {
	d := a.d
	vp := imgui.MainViewport()
	var out []*arrangeCard
	rect := func(s *cabScreen) platform.KeyUpMonitor {
		if s != d.screens[0] {
			return *s.now
		}
		if d.mainMon < len(d.monitors) {
			return d.monitors[d.mainMon]
		}
		return platform.KeyUpMonitor{Name: "Monitor", Size: [2]float32{vp.Size().X, vp.Size().Y}}
	}
	lo, hi := [2]float32{1e9, 1e9}, [2]float32{-1e9, -1e9}
	for _, s := range d.screens {
		if s != d.screens[0] && s.now == nil {
			continue
		}
		m := rect(s)
		for i := range 2 {
			lo[i], hi[i] = min(lo[i], m.Pos[i]), max(hi[i], m.Pos[i]+m.Size[i])
		}
	}
	k := min(w*u.s/max(hi[0]-lo[0], 1), h*u.s/max(hi[1]-lo[1], 1))
	o := imgui.Vec2{X: u.pt(x+w/2, 0).X - (hi[0]-lo[0])*k/2, Y: u.pt(0, y+h/2).Y - (hi[1]-lo[1])*k/2}
	many := slices.ContainsFunc(d.screens[1:], func(s *cabScreen) bool { return s.now != nil })
	gap := util.Select(many, 7*u.s, 0)
	for _, s := range d.screens {
		if s != d.screens[0] && s.now == nil {
			continue
		}
		m := rect(s)
		c := &arrangeCard{s: s, whole: s.whole, n: 1 + slices.IndexFunc(d.monitors, func(o platform.KeyUpMonitor) bool { return o == m })}
		c.n = max(c.n, 1)
		c.p0 = imgui.Vec2{X: float32(int(o.X + (m.Pos[0]-lo[0])*k + gap)), Y: float32(int(o.Y + (m.Pos[1]-lo[1])*k))}
		c.p1 = imgui.Vec2{X: float32(int(o.X + (m.Pos[0]+m.Size[0]-lo[0])*k - gap)), Y: float32(int(o.Y + (m.Pos[1]+m.Size[1]-lo[1])*k))}
		c.name = fmt.Sprintf("Monitor %d", c.n)
		if !many {
			c.name = "Your screen"
		}
		c.pos, c.size = c.p0, imgui.Vec2{X: c.p1.X - c.p0.X, Y: c.p1.Y - c.p0.Y}
		c.abs, c.asz = imgui.Vec2{X: m.Pos[0], Y: m.Pos[1]}, imgui.Vec2{X: m.Size[0], Y: m.Size[1]}
		if s == d.screens[0] {
			c.whole = p.IsFullScreen()
			c.abs, c.asz = vp.Pos(), vp.Size()
			if !c.whole { // KeyUp's window, with some of the desktop around it
				in, bar := c.size.X*0.05, 12*u.s
				c.pos = imgui.Vec2{X: float32(int(c.pos.X + in)), Y: float32(int(c.pos.Y + in*0.7 + bar))}
				c.size = imgui.Vec2{X: float32(int(c.size.X - 2*in)), Y: float32(int(c.size.Y - 1.4*in - bar))}
			}
		}
		out = append(out, c)
	}
	return out
}

// below draws what is under each monitor: its name, and what it is used for.
func (a *arrangeState) below(u *lobbyScreen, p platform.Platform, cards []*arrangeCard) {
	d := a.d
	for _, k := range cards {
		mx, my := ((k.p0.X+k.p1.X)/2-u.o.X)/u.s, (k.p1.Y-u.o.Y)/u.s
		u.text(mx, my+19, 15, true, lobbyWhite, k.name, 0.5)
		if k.s != d.screens[0] && len(k.s.boxes) == 0 {
			note := "Not used"
			for _, pl := range d.placing {
				if pl.s == k.s {
					note = "Only small windows"
				}
			}
			u.text(mx, my+46, 14, false, lobbyGrey, note, 0.5)
			continue
		}
		labels, sw := []string{"Whole monitor", "Loose windows"}, float32(118)
		if k.s == d.screens[0] {
			labels, sw = []string{"Full screen", "In a window"}, 104
		}
		if c := u.segments(mx-sw, my+34, sw, 30, 14, util.Select(k.whole, 0, 1), keyUpLink, labels...); c >= 0 && (c == 0) != k.whole && a.kind == dragNone {
			a.screen = k.s
			if k.s == d.screens[0] {
				p.EnableFullScreen(c == 0)
			} else {
				d.setWhole(k.s, c == 0)
			}
		}
	}
}

// The list at the left: cards with a picture for the displays, and lines for
// the small windows.
const listCardH, listRowH = 82, 40

func (a *arrangeState) large() []string {
	return slices.DeleteFunc(a.d.displays(), isSmallDisplay)
}

// listAt returns where each thing in the list is, in the design's units: its
// kind, and its top.
func (a *arrangeState) listAt(y float32) (large, small map[string]float32, smallY, end float32) {
	large, small = make(map[string]float32), make(map[string]float32)
	y += 20
	for _, mode := range a.large() {
		large[mode] = y
		y += listCardH + 8
	}
	smallY = y + 16
	y += 30
	for _, mode := range a.d.smallModes() {
		small[mode] = y
		y += listRowH + 6
	}
	return large, small, smallY, y
}

// list draws it. The drags begin in preview.
func (a *arrangeState) list(u *lobbyScreen, x, y, w, h float32) {
	d := a.d
	large, small, smallY, _ := a.listAt(y)
	in := func(y, h float32) bool {
		return a.kind == dragNone && !u.frozen && inside(u.mouse, u.pt(x, y), u.pt(x+w, y+h))
	}
	u.label(x, y+6, "Displays")
	for mode, cy := range util.SortedMap(large) {
		n := 0
		d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool { n += util.Select(t.mode == mode, 1, 0); return true })
		one := mode == displaySTARS && n > 0
		hot := in(cy, listCardH) && !one || a.kind == dragItem && a.tab == nil && !a.all && a.mode == mode
		u.rect(x, cy, w, listCardH, util2(hot, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.1}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.04}), util2(hot, keyUpLink, lobbyEdge), 8, 1)
		p0, p1 := u.pt(x+10, cy+10), u.pt(x+10+96, cy+listCardH-10)
		u.dl.PushClipRectV(p0, p1, true)
		a.picture(u.dl, &cabTab{mode: mode}, p0, p1)
		u.dl.PopClipRect()
		u.dl.AddRectV(p0, p1, keyUpU32(imgui.Vec4{X: 0.38, Y: 0.42, Z: 0.45, W: 1}), 0, 0, 1)
		u.text(x+118, cy+listCardH/2-10, 16, true, lobbyWhite, d.modeName(mode), 0)
		note, ink := "Not used", lobbyGrey
		switch {
		case one:
			note, ink = "In use", keyUpLink
		case n > 0:
			note, ink = fmt.Sprintf("%d in use", n), keyUpLink
		}
		u.text(x+118, cy+listCardH/2+12, 13, false, ink, note, 0)
	}
	u.label(x, smallY, "Small windows")
	for mode, cy := range util.SortedMap(small) {
		_, _, boxed := d.find(mode)
		on := d.smallShown(mode) || boxed != nil
		hot := in(cy, listRowH) || a.kind == dragSmall && a.mode == mode
		u.rect(x, cy, w, listRowH, util2(hot, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.1}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.04}), util2(hot, keyUpLink, lobbyEdge), 7, 1)
		u.text(x+14, cy+listRowH/2, 15, true, util2(on, lobbyWhite, lobbySoft), mode, 0)
		// A switch.
		sx, sy := x+w-48, cy+listRowH/2-9
		u.rect(sx, sy, 34, 18, util2(on, lobbyBlue, imgui.Vec4{X: 0.2, Y: 0.23, Z: 0.26, W: 1}), imgui.Vec4{}, 9, 0)
		u.dl.AddCircleFilled(u.pt(util.Select(on, sx+25, sx+9), sy+9), 6.5*u.s, keyUpU32(lobbyWhite))
	}
	// Anything let go here is taken away.
	if a.kind != dragNone && a.moved && (a.kind == dragItem && (a.tab != nil || a.all) || a.kind == dragSmall) && inside(u.mouse, u.pt(x, y), u.pt(x+w, y+h)) {
		u.rect(x-8, y-8, w+16, h+16, imgui.Vec4{X: 0.16, Y: 0.07, Z: 0.07, W: 0.93}, keyUpBad, 10, 1.5)
		u.text(x+w/2, y+h/2, 17, true, lobbyWhite, "Let go to take it away", 0.5)
	}
}

var (
	arrangeDesktop = imgui.Vec4{X: 0.165, Y: 0.208, Z: 0.255, W: 1}
	arrangeFrame   = imgui.Vec4{X: 0.42, Y: 0.46, Z: 0.5, W: 1}
)

func inside(m, p0, p1 imgui.Vec2) bool { return m.X >= p0.X && m.X < p1.X && m.Y >= p0.Y && m.Y < p1.Y }

// arrangeChip is the name of a display on the top of its box, with a cross.
type arrangeChip struct {
	b      *cabBox
	i      int // which tab
	p0, p1 imgui.Vec2
	cross  float32 // where the cross begins
}

// chips are the names along the top of a box.
func (a *arrangeState) chips(u *lobbyScreen, k *arrangeCard, b *cabBox) []arrangeChip {
	tabs := a.d.tabsOf(b)
	if len(tabs) == 0 {
		return nil
	}
	p0, p1 := k.boxOf(b.rect)
	h := min(24*u.s, (p1.Y-p0.Y)*0.4)
	each := (p1.X - p0.X) / float32(len(tabs))
	var out []arrangeChip
	x := p0.X
	for i, t := range tabs {
		w := each
		if len(tabs) > 1 {
			w = min(each, u.width(14, t.name())*u.s+46*u.s)
		}
		c := arrangeChip{b: b, i: i, p0: imgui.Vec2{X: x, Y: p0.Y}, p1: imgui.Vec2{X: x + w, Y: p0.Y + h}}
		c.cross = c.p1.X - min(24*u.s, w*0.4)
		out = append(out, c)
		x += w
	}
	return out
}

// preview draws the monitors, and has everything on them and in the list
// dragged.
func (a *arrangeState) preview(u *lobbyScreen, cards []*arrangeCard, lx, ly, lw float32) {
	d, dl, mouse := a.d, u.dl, u.mouse
	_, _, _, listEnd := a.listAt(ly)
	top, bot := u.pt(lx, ly), u.pt(lx+lw, listEnd)
	imgui.SetCursorScreenPos(top)
	imgui.InvisibleButton("##arrangelist", imgui.Vec2{X: bot.X - top.X, Y: bot.Y - top.Y})
	overList := imgui.IsItemHovered() && !u.frozen
	pressList := imgui.IsItemActivated() && !u.frozen

	p0, p1 := cards[0].p0, cards[0].p1
	for _, k := range cards {
		p0 = imgui.Vec2{X: min(p0.X, k.p0.X), Y: min(p0.Y, k.p0.Y)}
		p1 = imgui.Vec2{X: max(p1.X, k.p1.X), Y: max(p1.Y, k.p1.Y)}
	}
	imgui.SetCursorScreenPos(p0)
	imgui.InvisibleButton("##arrangepreview", imgui.Vec2{X: p1.X - p0.X, Y: p1.Y - p0.Y})
	hover := imgui.IsItemHovered() && !u.frozen
	press := imgui.IsItemActivated() && !u.frozen
	down := imgui.IsMouseDown(imgui.MouseButtonLeft)

	var at *arrangeCard // under the mouse
	for _, k := range cards {
		if k.contains(mouse) {
			at = k
		}
	}

	// What is under the mouse.
	var hot arrangeHot
	if a.kind == dragNone {
		if at != nil && hover {
			hot = a.hotAt(u, at, mouse)
		} else if overList {
			hot = a.hotList(u, ly, mouse)
		}
	}
	if (press || pressList) && a.kind == dragNone {
		a.begin(u, at, hot, mouse)
	}
	if dx, dy := mouse.X-a.from.X, mouse.Y-a.from.Y; a.kind != dragNone && dx*dx+dy*dy > 25 {
		a.moved = true
	}
	overAway := inside(mouse, u.pt(lx, ly), u.pt(lx+lw, u.h-88))

	// The drag.
	var mine *arrangeCard // the one it began on
	for _, k := range cards {
		if k.s == a.card {
			mine = k
		}
	}
	var drop arrangeDrop
	if a.kind != dragNone && a.moved {
		switch a.kind {
		case dragEdge, dragCorner:
			if mine != nil {
				a.dragBoxes(u, mine, mouse)
			}
		case dragItem:
			if at != nil {
				drop = a.dropAt(u, at, mouse)
			}
			if a.help = drop.say; a.help != "" {
				a.help += "."
			}
		case dragSmall:
			a.moveSmall(u, at, mouse)
		case dragSmallSize:
			if mine != nil {
				a.sizeSmall(u, mine, mouse)
			}
		}
	}

	// Let go.
	if a.kind != dragNone && !down {
		switch {
		case a.kind == dragItem && !a.moved:
			a.clicked(a.press)
		case a.kind == dragItem && overAway && (a.tab != nil || a.all):
			a.takeAway()
		case a.kind == dragItem && drop.zone != dropNone:
			a.put(drop)
		case a.kind == dragSmall && !a.moved && a.press.cross:
			d.hideSmall(a.mode)
		case a.kind == dragSmall && !a.moved && a.card == nil: // the switch
			if d.smallShown(a.mode) {
				d.hideSmall(a.mode)
			} else {
				d.putOneSmall(a.mode, d.smallStart(a.mode))
			}
		case a.kind == dragSmall && a.moved && !overAway && d.placing[a.mode] == nil && a.was != nil: // let go at nothing
			d.putOneSmall(a.mode, a.was)
		case a.kind == dragSmall && a.moved && (overAway || d.placing[a.mode] == nil):
			d.hideSmall(a.mode)
		}
		a.kind, a.tab, a.all, a.box = dragNone, nil, false, nil
		drop = arrangeDrop{}
		if d.focus != nil && d.screenOf(d.focusBox) == nil {
			d.focusFirst()
		}
	}

	for _, k := range cards {
		a.drawCard(u, k, hot, len(cards) > 1)
	}
	a.drawDrop(u, cards, drop)

	// The cursor, and what is in the hand.
	switch kind := util.Select(a.kind != dragNone, a.kind, hot.kind); kind {
	case dragEdge:
		e, k := hot.edge, at
		if a.kind == dragEdge {
			e, k = a.edge, mine
		}
		if k != nil {
			drawEdge(dl, &e, k.pos, k.size, keyUpU32(keyUpLink))
		}
		setEdgeCursor(e.axis)
	case dragCorner:
		imgui.SetMouseCursor(imgui.MouseCursorResizeNWSE)
	case dragSmallSize:
		s := util.Select(a.kind != dragNone, a.sides, hot.sides)
		switch {
		case s[0] && s[1] || s[2] && s[3]:
			imgui.SetMouseCursor(imgui.MouseCursorResizeNWSE)
		case s[0] && s[3] || s[2] && s[1]:
			imgui.SetMouseCursor(imgui.MouseCursorResizeNESW)
		default:
			setEdgeCursor(util.Select(s[0] || s[2], 0, 1))
		}
	case dragItem, dragSmall:
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	if a.moved && (a.kind == dragItem || a.kind == dragSmall && d.placing[a.mode] == nil) {
		label := d.modeName(a.mode)
		if a.all {
			label = a.label(a.box)
		}
		tw := u.width(15, label)*u.s + 24*u.s
		q := imgui.Vec2{X: mouse.X + 14*u.s, Y: mouse.Y + 14*u.s}
		dl.AddRectFilledV(q, imgui.Vec2{X: q.X + tw, Y: q.Y + 30*u.s}, keyUpU32(lobbyBlue), 5*u.s, 0)
		lobbyText(dl, imgui.Vec2{X: q.X + tw/2, Y: q.Y + 15*u.s}, 15*u.s, true, keyUpU32(lobbyWhite), label, 0.5)
	}
}

// arrangeHot is what is under the mouse, and what a drag of it would be.
type arrangeHot struct {
	kind  arrangeDrag
	box   *cabBox
	chip  int // the tab, from 1
	cross bool
	edge  layoutEdge
	small string
	sides [4]bool
	list  bool
	mode  string
}

func (a *arrangeState) hotList(u *lobbyScreen, y float32, mouse imgui.Vec2) arrangeHot {
	large, small, _, _ := a.listAt(y)
	my := (mouse.Y - u.o.Y) / u.s
	for mode, cy := range large {
		if my >= cy && my < cy+listCardH {
			return arrangeHot{kind: dragItem, list: true, mode: mode}
		}
	}
	for mode, cy := range small {
		if my >= cy && my < cy+listRowH {
			return arrangeHot{kind: dragSmall, list: true, small: mode, mode: mode}
		}
	}
	return arrangeHot{}
}

// smallPixels is where a small window is on a card.
func (k *arrangeCard) smallPixels(r boxRect) (p0, p1 imgui.Vec2) {
	return imgui.Vec2{X: k.pos.X + r[0]*k.size.X, Y: k.pos.Y + r[1]*k.size.Y}, imgui.Vec2{X: k.pos.X + r[2]*k.size.X, Y: k.pos.Y + r[3]*k.size.Y}
}

func (a *arrangeState) hotAt(u *lobbyScreen, k *arrangeCard, mouse imgui.Vec2) arrangeHot {
	d := a.d
	grip := 6 * u.s
	// The small windows are on top.
	for mode, pl := range util.SortedMap(d.placing) {
		if pl.s != k.s {
			continue
		}
		p0, p1 := k.smallPixels(pl.rect)
		if !inside(mouse, imgui.Vec2{X: p0.X - grip/2, Y: p0.Y - grip/2}, imgui.Vec2{X: p1.X + grip/2, Y: p1.Y + grip/2}) {
			continue
		}
		h := arrangeHot{kind: dragSmall, small: mode, mode: mode}
		if c0, c1 := smallCross(u, p0, p1); inside(mouse, c0, c1) {
			h.cross = true
			return h
		}
		h.sides = [4]bool{mouse.X < p0.X+grip, mouse.Y < p0.Y+grip, mouse.X > p1.X-grip, mouse.Y > p1.Y-grip}
		if h.sides != [4]bool{} {
			h.kind = dragSmallSize
		}
		return h
	}
	mx, my := k.part(mouse)
	loose := k.s != d.screens[0] && !k.s.whole
	var over *cabBox
	for i := len(k.s.boxes) - 1; i >= 0 && over == nil; i-- {
		if p0, p1 := k.boxOf(k.s.boxes[i].rect); inside(mouse, p0, p1) {
			over = k.s.boxes[i]
		}
	}
	if over != nil {
		for _, c := range a.chips(u, k, over) {
			if inside(mouse, c.p0, c.p1) && mouse.X >= c.cross && mouse.Y > c.p0.Y+grip/2 && c.i < len(over.tabs) {
				return arrangeHot{kind: dragItem, box: over, chip: c.i + 1, cross: true, mode: over.tabs[c.i].mode}
			}
		}
		if _, p1 := k.boxOf(over.rect); loose && mouse.X > p1.X-2*grip && mouse.Y > p1.Y-2*grip {
			return arrangeHot{kind: dragCorner, box: over}
		}
	}
	rects := k.s.rects()
	if loose && over != nil {
		rects = []boxRect{over.rect}
	}
	if e, ok := edgeAt(rects, mx, my, grip*0.8/k.size.X, grip*0.8/k.size.Y, true); ok && (over != nil || !loose) {
		if loose { // a window by itself
			i := slices.Index(k.s.boxes, over)
			fix := func(l []int) []int { return util.MapSlice(l, func(int) int { return i }) }
			e.before, e.after = fix(e.before), fix(e.after)
		}
		return arrangeHot{kind: dragEdge, edge: e, box: over}
	}
	if over == nil || len(over.tabs) == 0 {
		return arrangeHot{}
	}
	h := arrangeHot{kind: dragItem, box: over, mode: d.current(over).mode}
	for _, c := range a.chips(u, k, over) {
		if inside(mouse, c.p0, c.p1) && c.i < len(over.tabs) {
			h.chip, h.mode = c.i+1, over.tabs[c.i].mode
		}
	}
	return h
}

// begin starts a drag.
func (a *arrangeState) begin(u *lobbyScreen, at *arrangeCard, h arrangeHot, mouse imgui.Vec2) {
	d := a.d
	a.note = ""
	if at != nil && !h.list {
		a.screen = at.s
	}
	if h.kind == dragNone {
		return
	}
	a.kind, a.box, a.edge, a.from, a.moved, a.mode, a.sides = h.kind, h.box, h.edge, mouse, false, h.mode, h.sides
	a.card, a.tab, a.all, a.off, a.press = nil, nil, false, imgui.Vec2{}, h
	if !h.list {
		a.card = at.s
	}
	switch h.kind {
	case dragItem:
		switch {
		case h.list:
			if _, b, t := d.find(h.mode); t != nil && h.mode == displaySTARS { // there is one
				a.box, a.tab, a.card = b, t, d.screenOf(b)
			}
		case h.chip > 0 && len(h.box.tabs) > 1:
			a.tab = h.box.tabs[h.chip-1]
		default:
			a.all = true
		}
	case dragEdge:
		a.edge.limit(at.s.rects(), leastBox(at.asz))
		if at.s != d.screens[0] && !at.s.whole {
			a.edge.lo, a.edge.hi = a.looseLimits(at)
		}
	case dragSmall:
		a.was = nil
		if pl := d.placing[h.small]; pl != nil {
			a.was = &smallPlace{pl.s, pl.rect}
		}
		if !h.list {
			p0, _ := at.smallPixels(d.placing[h.small].rect)
			a.off = imgui.Vec2{X: mouse.X - p0.X, Y: mouse.Y - p0.Y}
		}
	}
}

// clicked is for a press on a display without a drag.
func (a *arrangeState) clicked(h arrangeHot) {
	d := a.d
	switch {
	case h.cross && h.box != nil && h.box == a.box:
		a.tab, a.all = h.box.tabs[h.chip-1], false
		a.takeAway()
	case h.chip > 0 && h.box != nil:
		h.box.active = h.chip - 1
	case h.list && a.tab == nil:
		// To the screen that is chosen: where there is room, or half of the
		// largest box.
		s := a.screen
		for _, b := range s.boxes {
			if len(d.tabsOf(b)) == 0 {
				a.put(arrangeDrop{zone: dropFill, s: s, box: b})
				return
			}
		}
		if len(s.boxes) == 0 {
			a.put(arrangeDrop{zone: dropRoom, s: s, rect: fullBox})
			return
		}
		rects := s.rects()
		r := splitLargest(rects, 1.6)
		s.setRects(rects)
		a.put(arrangeDrop{zone: dropRoom, s: s, rect: r})
	}
}

// takeAway takes what is dragged off the screens.
func (a *arrangeState) takeAway() {
	d, b := a.d, a.box
	s := d.screenOf(b)
	if s == nil {
		return
	}
	for _, t := range a.hand() {
		d.park(t)
		b.tabs = slices.DeleteFunc(b.tabs, func(o *cabTab) bool { return o == t })
	}
	b.active = 0
	if len(d.tabsOf(b)) == 0 {
		d.dropBox(s, b)
	}
}

// hand is what is dragged, if it is on a screen already.
func (a *arrangeState) hand() []*cabTab {
	switch {
	case a.all && a.box != nil:
		return slices.Clone(a.box.tabs)
	case a.tab != nil:
		return []*cabTab{a.tab}
	}
	return nil
}

// dropAt finds where a display would go that is let go here.
func (a *arrangeState) dropAt(u *lobbyScreen, k *arrangeCard, mouse imgui.Vec2) arrangeDrop {
	d := a.d
	mx, my := k.part(mouse)
	what := d.modeName(a.mode)
	if a.all {
		what = a.label(a.box)
	}
	alone := a.all || a.box != nil && len(a.box.tabs) == 1 // its box goes with it
	loose := k.s != d.screens[0] && !k.s.whole && len(k.s.boxes) > 0
	var b *cabBox
	for i := len(k.s.boxes) - 1; i >= 0 && b == nil; i-- {
		if p0, p1 := k.boxOf(k.s.boxes[i].rect); inside(mouse, p0, p1) {
			b = k.s.boxes[i]
		}
	}
	if loose {
		// A window of its own, or a tab of the one it is over.
		if b != nil && b != a.box && my < b.rect[1]+min(b.rect.h()*0.25, 0.1) {
			return arrangeDrop{zone: dropTab, s: k.s, box: b, rect: b.rect, say: what + " as a tab with " + a.label(b)}
		}
		w, h := float32(0.5), float32(0.5)
		if alone {
			w, h = min(a.box.rect.w(), 0.9), min(a.box.rect.h(), 0.9)
		}
		r := boxRect{mx - w/2, my - 0.03, mx + w/2, my - 0.03 + h}.pushedIn()
		return arrangeDrop{zone: dropRoom, s: k.s, rect: r, say: what + " in a window on " + k.name}
	}
	if b == nil {
		if len(k.s.boxes) == 0 {
			return arrangeDrop{zone: dropRoom, s: k.s, rect: fullBox, say: what + " on all of " + strings.ToLower(k.name[:1]) + k.name[1:]}
		}
		if r, ok := emptyRoom(k.s.rects(), mx, my, leastBox(k.asz)); ok {
			return arrangeDrop{zone: dropRoom, s: k.s, rect: r, say: what + " in this empty part"}
		}
		return arrangeDrop{}
	}
	if b == a.box && alone {
		return arrangeDrop{say: "Here it is now"}
	}
	if len(d.tabsOf(b)) == 0 {
		return arrangeDrop{zone: dropFill, s: k.s, box: b, rect: b.rect, say: what + " in this box"}
	}
	zone := zoneAt((mx-b.rect[0])/b.rect.w(), (my-b.rect[1])/b.rect.h())
	if b == a.box && (zone == dropSwap || zone == dropTab) {
		return arrangeDrop{say: "Here it is now"}
	}
	other := a.label(b)
	if b == a.box { // next to the tabs it comes from
		other = "the other tabs"
	}
	out := arrangeDrop{zone: zone, s: k.s, box: b, rect: b.rect}
	least := leastBox(k.asz)
	switch half := zone.half(b.rect); {
	case zone == dropTab:
		out.say = what + " as a tab with " + other
	case zone == dropSwap:
		out.say = what + util.Select(len(a.hand()) > 0, " and "+other+" change places", " in place of "+other)
	case half.w() < least[0] || half.h() < least[1]:
		return arrangeDrop{say: "There is no room to divide this one"}
	default:
		out.rect = half
		out.say = what + map[dropZone]string{dropLeft: " to the left of ", dropRight: " to the right of ", dropTop: " above ", dropBottom: " below "}[zone] + other
	}
	return out
}

// zoneAt is what a place in a box means, from 0 to 1 along both sides: near
// an edge next to what is there, and in the middle as a tab, in the upper
// half, or in place of it.
func zoneAt(x, y float32) dropZone {
	const edge = 0.25
	l, t, r, b := x, y, 1-x, 1-y
	if m := min(l, t, r, b); m < edge {
		switch m {
		case l:
			return dropLeft
		case r:
			return dropRight
		case t:
			return dropTop
		}
		return dropBottom
	}
	return util.Select(y < 0.5, dropTab, dropSwap)
}

// half is the part of a box that a zone at its edge is for.
func (z dropZone) half(r boxRect) boxRect {
	mx, my := (r[0]+r[2])/2, (r[1]+r[3])/2
	switch z {
	case dropLeft:
		r[2] = mx
	case dropRight:
		r[0] = mx
	case dropTop:
		r[3] = my
	case dropBottom:
		r[1] = my
	}
	return r
}

// put has what is dragged go where it was let go.
func (a *arrangeState) put(drop arrangeDrop) {
	d := a.d
	hand, from := a.hand(), a.box
	if len(hand) == 0 {
		t := d.newTab(a.mode)
		if t == nil {
			return
		}
		hand, from = []*cabTab{t}, nil
	}
	b := drop.box
	if drop.zone == dropSwap {
		if from != nil && a.all {
			from.tabs, b.tabs = b.tabs, from.tabs
			from.active, b.active = b.active, from.active
			return
		}
		old := b.tabs
		if from != nil { // one tab changes places with what is there
			i := slices.Index(from.tabs, hand[0])
			from.tabs = slices.Replace(from.tabs, i, i+1, old...)
			from.active = i
		} else {
			for _, t := range old {
				d.park(t)
			}
		}
		b.tabs, b.active = hand, 0
		return
	}
	// Out of where it is first: its neighbors take that place.
	if from != nil {
		s := d.screenOf(from)
		if alone := len(d.tabsOf(from)) == len(hand); alone && drop.zone == dropRoom && drop.s == s {
			// To an empty part of the same monitor: the box itself goes.
			was := from.rect
			from.rect, from.place = drop.rect, true
			rects := s.rects()
			closeGap(rects, was)
			i := slices.Index(s.boxes, from)
			if !slices.ContainsFunc(rects, func(r boxRect) bool { return r != rects[i] && r.overlaps(rects[i]) }) {
				s.setRects(rects)
			}
			return
		}
		from.tabs = slices.DeleteFunc(from.tabs, func(t *cabTab) bool { return slices.Contains(hand, t) })
		from.active = 0
		if len(d.tabsOf(from)) == 0 && s != nil {
			d.dropBox(s, from)
		}
	}
	switch drop.zone {
	case dropRoom:
		if len(drop.s.boxes) == 0 {
			drop.s.whole = true
		}
		n := d.newBox(drop.rect, nil)
		n.tabs = hand
		drop.s.boxes = append(drop.s.boxes, n)
	case dropFill, dropTab:
		b.tabs = append(b.tabs, hand...)
		b.active = len(b.tabs) - 1
	default:
		half := drop.zone.half(b.rect)
		rest := map[dropZone]dropZone{dropLeft: dropRight, dropRight: dropLeft, dropTop: dropBottom, dropBottom: dropTop}[drop.zone]
		b.rect, b.place = rest.half(b.rect), true
		n := d.newBox(half, nil)
		n.tabs = hand
		drop.s.boxes = append(drop.s.boxes, n)
	}
	a.screen = drop.s
	d.focusFirst()
}

// dragBoxes moves an edge or a corner.
func (a *arrangeState) dragBoxes(u *lobbyScreen, k *arrangeCard, mouse imgui.Vec2) {
	mx, my := k.part(mouse)
	tol := [2]float32{7 * u.s / k.size.X, 7 * u.s / k.size.Y}
	rects := k.s.rects()
	if a.kind == dragEdge {
		a.edge.move(rects, util.Select(a.edge.axis == 0, mx, my), tol[a.edge.axis])
		k.s.setRects(rects)
		return
	}
	i := slices.Index(k.s.boxes, a.box)
	if i < 0 {
		return
	}
	for axis, to := range [2]float32{mx, my} {
		rects := k.s.rects()
		e := layoutEdge{axis: axis, at: rects[i][axis+2], before: []int{i}}
		e.lo, e.hi = rects[i][axis]+leastBox(k.asz)[axis], 1
		e.move(rects, to, tol[axis])
		k.s.setRects(rects)
	}
}

// lines are what a small window stays against on a screen: its sides, the
// boxes, and the other small windows.
func (a *arrangeState) lines(s *cabScreen, mode string, axis int) []float32 {
	out := []float32{0, 1}
	for _, b := range s.boxes {
		out = append(out, b.rect[axis], b.rect[axis+2])
	}
	for m, p := range a.d.placing {
		if m != mode && p.s == s {
			out = append(out, p.rect[axis], p.rect[axis+2])
		}
	}
	return out
}

// moveSmall has a small window follow the mouse, against what is near.
func (a *arrangeState) moveSmall(u *lobbyScreen, k *arrangeCard, mouse imgui.Vec2) {
	d := a.d
	pl := d.placing[a.mode]
	if k == nil {
		if a.card == nil {
			delete(d.placing, a.mode) // not on a screen yet
		}
		return
	}
	sz := d.smallSize(k.s, smallWindows[a.mode].usual)
	if pl != nil {
		// The same size in pixels, on another monitor too.
		if _, was, ok := d.area(pl.s); ok {
			sz = d.smallSize(k.s, [2]float32{pl.rect.w() * was.X, pl.rect.h() * was.Y})
		}
	}
	off := a.off
	if a.card == nil {
		off = imgui.Vec2{X: sz[0] * k.size.X / 2, Y: 10 * u.s}
	}
	x, y := k.part(imgui.Vec2{X: mouse.X - off.X, Y: mouse.Y - off.Y})
	r := boxRect{x, y, x + sz[0], y + sz[1]}
	for axis, px := range [2]float32{k.size.X, k.size.Y} {
		r[axis], r[axis+2] = snapPair(r[axis], r[axis+2], a.lines(k.s, a.mode, axis), 8*u.s/px)
	}
	if a.card == nil && pl == nil {
		if _, b, t := d.find(a.mode); t != nil { // out of its box
			b.tabs = slices.DeleteFunc(b.tabs, func(o *cabTab) bool { return o == t })
			b.active = 0
			if s := d.screenOf(b); len(b.tabs) == 0 && s != nil {
				d.dropBox(s, b)
			}
		}
	}
	d.putOneSmall(a.mode, &smallPlace{k.s, r.pushedIn()})
	a.help = a.mode + " stays against what is next to it."
}

// snapPair moves a length so that one of its ends is at a line, if one is
// near.
func snapPair(lo, hi float32, lines []float32, tol float32) (float32, float32) {
	dl, dh := snapTo(lo, lines, tol)-lo, snapTo(hi, lines, tol)-hi
	by := dl
	if dl == 0 || dh != 0 && max(dh, -dh) < max(dl, -dl) {
		by = dh
	}
	return lo + by, hi + by
}

// sizeSmall moves the sides of a small window.
func (a *arrangeState) sizeSmall(u *lobbyScreen, k *arrangeCard, mouse imgui.Vec2) {
	d := a.d
	pl := d.placing[a.mode]
	if pl == nil {
		return
	}
	mx, my := k.part(mouse)
	least := d.smallSize(k.s, smallWindows[a.mode].least)
	for side, to := range [4]float32{mx, my, mx, my} {
		if !a.sides[side] {
			continue
		}
		axis := side % 2
		to = math32Clamp(snapTo(to, a.lines(k.s, a.mode, axis), 8*u.s/util.Select(axis == 0, k.size.X, k.size.Y)), 0, 1)
		if side < 2 {
			pl.rect[side] = max(min(to, pl.rect[axis+2]-least[axis]), 0)
		} else {
			pl.rect[side] = min(max(to, pl.rect[axis]+least[axis]), 1)
		}
	}
	a.help = a.mode + " stays against what is next to it."
}

func (a *arrangeState) looseLimits(k *arrangeCard) (lo, hi float32) {
	least := leastBox(k.asz)[a.edge.axis]
	for _, i := range a.edge.before {
		return k.s.boxes[i].rect[a.edge.axis] + least, 1
	}
	for _, i := range a.edge.after {
		return 0, k.s.boxes[i].rect[a.edge.axis+2] - least
	}
	return 0, 1
}

// label is what is in a box, in words.
func (a *arrangeState) label(b *cabBox) string {
	tabs := a.d.tabsOf(b)
	if len(tabs) == 0 {
		return "Empty"
	}
	return strings.Join(util.MapSlice(tabs, func(t *cabTab) string { return t.name() }), " + ")
}

///////////////////////////////////////////////////////////////////////////
// Drawing it

// drawCard draws a monitor with what is on it.
func (a *arrangeState) drawCard(u *lobbyScreen, k *arrangeCard, hot arrangeHot, many bool) {
	d, dl := a.d, u.dl
	used := k.s == d.screens[0] || len(k.s.boxes) > 0
	dl.AddRectFilled(k.p0, k.p1, keyUpU32(util2(k.whole && used, imgui.Vec4{W: 1}, arrangeDesktop)))
	if !k.whole && k.s == d.screens[0] { // KeyUp's window
		bar := 12 * u.s
		dl.AddRectFilled(imgui.Vec2{X: k.pos.X - 1, Y: k.pos.Y - bar}, imgui.Vec2{X: k.pos.X + k.size.X + 1, Y: k.pos.Y}, keyUpU32(imgui.Vec4{X: 0.3, Y: 0.34, Z: 0.38, W: 1}))
		dl.AddRectFilled(k.pos, imgui.Vec2{X: k.pos.X + k.size.X, Y: k.pos.Y + k.size.Y}, keyUpU32(imgui.Vec4{W: 1}))
	}
	if len(k.s.boxes) == 0 && !slices.ContainsFunc(util.MapSlice(d.smallModes(), func(m string) *smallPlace { return d.placing[m] }),
		func(p *smallPlace) bool { return p != nil && p.s == k.s }) {
		at := imgui.Vec2{X: (k.p0.X + k.p1.X) / 2, Y: (k.p0.Y + k.p1.Y) / 2}
		room := (k.p1.X - k.p0.X) * 0.9
		for i, t := range []string{util.Select(used, "Nothing here", "Your desktop"), "Drag a display here"} {
			px := util.Select(i == 0, float32(17), 14)
			for px > 8 && u.width(px, t)*u.s > room {
				px--
			}
			lobbyText(dl, imgui.Vec2{X: at.X, Y: at.Y + float32(i*24-12)*u.s}, px*u.s, i == 0, keyUpU32(util2(i == 0, lobbyWhite, lobbySoft)), t, 0.5)
		}
	}
	for _, b := range k.s.boxes {
		a.drawBox(u, k, b, hot)
	}
	for _, mode := range d.smallModes() {
		if pl := d.placing[mode]; pl != nil && pl.s == k.s {
			a.drawSmall(u, k, mode, pl.rect, hot)
		}
	}
	sel := many && k.s == a.screen
	dl.AddRectV(imgui.Vec2{X: k.p0.X - 2, Y: k.p0.Y - 2}, imgui.Vec2{X: k.p1.X + 2, Y: k.p1.Y + 2}, keyUpU32(util2(sel, keyUpLink, arrangeFrame)), 3, 0, util.Select(sel, float32(2.5), 2))
}

func drawCross(dl *imgui.DrawList, c imgui.Vec2, r float32, col uint32, width float32) {
	dl.AddLineV(imgui.Vec2{X: c.X - r, Y: c.Y - r}, imgui.Vec2{X: c.X + r, Y: c.Y + r}, col, width)
	dl.AddLineV(imgui.Vec2{X: c.X + r, Y: c.Y - r}, imgui.Vec2{X: c.X - r, Y: c.Y + r}, col, width)
}

// drawBox draws a box: a small picture of its display, and along the top the
// names of what is in it.
func (a *arrangeState) drawBox(u *lobbyScreen, k *arrangeCard, b *cabBox, hot arrangeHot) {
	d, dl := a.d, u.dl
	p0, p1 := k.boxOf(b.rect)
	over := hot.box == b && hot.kind == dragItem
	gone := a.kind == dragItem && a.moved && a.box == b && (a.all || len(b.tabs) == 1)
	dl.PushClipRectV(p0, p1, true)
	if t := d.current(b); t == nil {
		dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 0.06, Y: 0.07, Z: 0.08, W: 1}))
		lobbyText(dl, imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}, 13*u.s, false, keyUpU32(lobbySoft), "Drag a display here", 0.5)
	} else {
		a.picture(dl, t, p0, p1)
	}
	if over {
		dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.06}))
	}
	chips := a.chips(u, k, b)
	if len(chips) > 0 {
		dl.AddRectFilled(p0, imgui.Vec2{X: p1.X, Y: chips[0].p1.Y}, keyUpU32(imgui.Vec4{X: 0.07, Y: 0.08, Z: 0.09, W: 0.94}))
	}
	for _, c := range chips {
		t := d.tabsOf(b)[c.i]
		front := c.i == b.active
		if len(chips) > 1 && front {
			dl.AddRectFilled(c.p0, c.p1, keyUpU32(imgui.Vec4{X: 0.2, Y: 0.24, Z: 0.28, W: 1}))
		}
		if over && hot.chip == c.i+1 {
			dl.AddRectFilled(c.p0, c.p1, keyUpU32(keyUpAlpha(lobbyBlue, 0.7)))
		}
		room := c.cross - c.p0.X - 8*u.s
		px := 14 * u.s
		for px > 8 && u.width(px/u.s, t.name())*u.s > room {
			px--
		}
		dl.PushClipRectV(c.p0, imgui.Vec2{X: c.cross, Y: c.p1.Y}, true)
		lobbyText(dl, imgui.Vec2{X: c.p0.X + 8*u.s, Y: (c.p0.Y + c.p1.Y) / 2}, px, true, keyUpU32(util2(front || len(chips) == 1, lobbyWhite, lobbyGrey)), t.name(), 0)
		dl.PopClipRect()
		if c.i < len(b.tabs) {
			at := imgui.Vec2{X: (c.cross + c.p1.X) / 2, Y: (c.p0.Y + c.p1.Y) / 2}
			if over && hot.cross && hot.chip == c.i+1 {
				dl.AddRectFilled(imgui.Vec2{X: c.cross, Y: c.p0.Y}, c.p1, keyUpU32(imgui.Vec4{X: 0.66, Y: 0.18, Z: 0.14, W: 1}))
			}
			drawCross(dl, at, 4*u.s, keyUpU32(lobbySoft), 1.4)
		}
	}
	if gone {
		dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 0.03, Y: 0.04, Z: 0.05, W: 0.7}))
	}
	dl.PopClipRect()
	dl.AddRectV(p0, p1, keyUpU32(util2(over, keyUpLink, imgui.Vec4{X: 0.38, Y: 0.42, Z: 0.45, W: 1})), 0, 0, util.Select(over, float32(2), 1))
}

// smallCross is where the cross of a small window is.
func smallCross(u *lobbyScreen, p0, p1 imgui.Vec2) (c0, c1 imgui.Vec2) {
	s := min(18*u.s, (p1.X-p0.X)*0.4, (p1.Y-p0.Y)*0.6)
	in := 4 * u.s
	return imgui.Vec2{X: p1.X - s - in, Y: p0.Y + in}, imgui.Vec2{X: p1.X - in, Y: p0.Y + s + in}
}

func (a *arrangeState) drawSmall(u *lobbyScreen, k *arrangeCard, mode string, r boxRect, hot arrangeHot) {
	dl := u.dl
	p0, p1 := k.smallPixels(r)
	over := hot.small == mode && !hot.list || (a.kind == dragSmall || a.kind == dragSmallSize) && a.mode == mode
	dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 0.085, Y: 0.095, Z: 0.105, W: 0.97}))
	dl.PushClipRectV(p0, p1, true)
	bar := min(20*u.s, (p1.Y-p0.Y)*0.5)
	dl.AddRectFilled(p0, imgui.Vec2{X: p1.X, Y: p0.Y + bar}, keyUpU32(util2(over, keyUpAlpha(lobbyBlue, 0.75), imgui.Vec4{X: 0.17, Y: 0.19, Z: 0.21, W: 1})))
	px := 12 * u.s
	for px > 7 && u.width(px/u.s, mode)*u.s > p1.X-p0.X-26*u.s {
		px--
	}
	lobbyText(dl, imgui.Vec2{X: p0.X + 6*u.s, Y: p0.Y + bar/2}, px, true, keyUpU32(lobbyWhite), mode, 0)
	for i, w := range []float32{0.7, 0.5, 0.62, 0.4, 0.66, 0.55, 0.3, 0.6} {
		y := p0.Y + bar + 8*u.s + float32(i)*9*u.s
		dl.AddRectFilled(imgui.Vec2{X: p0.X + 7*u.s, Y: y}, imgui.Vec2{X: p0.X + 7*u.s + (p1.X-p0.X-14*u.s)*w, Y: y + 2.5*u.s}, rgb8{66, 73, 80}.u32(1))
	}
	c0, c1 := smallCross(u, p0, p1)
	if over && hot.cross {
		dl.AddRectFilled(c0, c1, keyUpU32(imgui.Vec4{X: 0.66, Y: 0.18, Z: 0.14, W: 1}))
	}
	drawCross(dl, imgui.Vec2{X: (c0.X + c1.X) / 2, Y: p0.Y + bar/2}, 3.5*u.s, keyUpU32(lobbySoft), 1.3)
	dl.PopClipRect()
	dl.AddRectV(p0, p1, keyUpU32(util2(over, keyUpLink, imgui.Vec4{X: 0.5, Y: 0.54, Z: 0.57, W: 1})), 0, 0, util.Select(over, float32(2), 1))
}

// drawDrop shows where what is dragged would go, and over a box what its
// parts mean.
func (a *arrangeState) drawDrop(u *lobbyScreen, cards []*arrangeCard, drop arrangeDrop) {
	if drop.zone == dropNone {
		return
	}
	dl := u.dl
	for _, k := range cards {
		if k.s != drop.s {
			continue
		}
		p0, p1 := k.boxOf(drop.rect)
		fill := keyUpU32(keyUpAlpha(lobbyBlue, 0.5))
		if drop.box == nil || drop.zone == dropFill || k.s != a.d.screens[0] && !k.s.whole {
			dl.AddRectFilled(p0, p1, fill)
			dl.AddRectV(p0, p1, keyUpU32(keyUpLink), 0, 0, 2)
			return
		}
		b0, b1 := k.boxOf(drop.box.rect)
		w, h := b1.X-b0.X, b1.Y-b0.Y
		dl.AddRectFilled(b0, b1, keyUpU32(imgui.Vec4{X: 0.02, Y: 0.03, Z: 0.04, W: 0.45}))
		m0, m1 := imgui.Vec2{X: b0.X + w*0.25, Y: b0.Y + h*0.25}, imgui.Vec2{X: b1.X - w*0.25, Y: b1.Y - h*0.25}
		my := (m0.Y + m1.Y) / 2
		line := keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.55})
		switch drop.zone {
		case dropTab:
			dl.AddRectFilled(m0, imgui.Vec2{X: m1.X, Y: my}, fill)
		case dropSwap:
			dl.AddRectFilled(imgui.Vec2{X: m0.X, Y: my}, m1, fill)
		default:
			dl.AddRectFilled(p0, p1, fill)
			dl.AddRectV(p0, p1, keyUpU32(keyUpLink), 0, 0, 2)
		}
		if drop.box == a.box {
			return // from its own tabs: only to the sides
		}
		dl.AddRectV(m0, m1, line, 0, 0, 1)
		dl.AddLineV(imgui.Vec2{X: m0.X, Y: my}, imgui.Vec2{X: m1.X, Y: my}, line, 1)
		for i, t := range []string{"Tab", util.Select(len(a.hand()) > 0, "Swap", "Replace")} {
			px := min(14*u.s, h*0.1)
			if px > 7 && u.width(px/u.s, t)*u.s < w*0.45 {
				lobbyText(dl, imgui.Vec2{X: (m0.X + m1.X) / 2, Y: m0.Y + h*(0.125+float32(i)*0.25)}, px, true, keyUpU32(lobbyWhite), t, 0.5)
			}
		}
	}
}

// picture draws what a display looks like, so that it can be told apart at a
// glance.
func (a *arrangeState) picture(dl *imgui.DrawList, t *cabTab, p0, p1 imgui.Vec2) {
	fill := func(c rgb8) { dl.AddRectFilled(p0, p1, c.u32(1)) }
	m := a.d.maps
	view := func() (*cabViewport, bool) {
		if m == nil || len(m.asdex) == 0 {
			return nil, false
		}
		lo, hi := m.asdex[0].p[0], m.asdex[0].p[0]
		for i := range m.asdex {
			for _, q := range m.asdex[i].p {
				lo = sim.FeetPt{min(lo[0], q[0]), min(lo[1], q[1])}
				hi = sim.FeetPt{max(hi[0], q[0]), max(hi[1], q[1])}
			}
		}
		v := &cabViewport{Center: sim.FeetPt{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2}}
		v.FtPx = max((hi[0]-lo[0])/(p1.X-p0.X), (hi[1]-lo[1])/(p1.Y-p0.Y)) * 1.12
		v.begin(p0, p1)
		return v, true
	}
	switch t.mode {
	case displayASDEX:
		fill(rgb8{0, 84, 106})
		if v, ok := view(); ok {
			drawCabTriangles(dl, v, m.asdex, []uint32{asdexTaxiway: rgb8{44, 50, 54}.u32(1), asdexApron: rgb8{70, 74, 78}.u32(1),
				asdexStructure: rgb8{98, 102, 106}.u32(1), asdexRunway: rgb8{0, 0, 0}.u32(1)})
		}
	case displayCab:
		fill(rgb8{44, 56, 42})
		if v, ok := view(); ok {
			drawCabTriangles(dl, v, m.asdex, []uint32{asdexTaxiway: rgb8{92, 94, 92}.u32(1), asdexApron: rgb8{118, 118, 112}.u32(1),
				asdexStructure: rgb8{150, 146, 138}.u32(1), asdexRunway: rgb8{58, 60, 62}.u32(1)})
		}
	case displaySTARS:
		fill(rgb8{0, 0, 0})
		mid := imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}
		step := min(p1.X-p0.X, p1.Y-p0.Y) / 7
		for i := 1; i < 9; i++ {
			dl.AddCircleV(mid, float32(i)*step, rgb8{46, 52, 46}.u32(1), 72, 1)
		}
		green := rgb8{70, 200, 90}.u32(1)
		for _, q := range [][2]float32{{-1.7, -1.2}, {0.9, -2.1}, {2.3, 0.7}, {-0.6, 1.9}, {-3.2, 1.3}, {3.9, -1.5}} {
			x, y := mid.X+q[0]*step, mid.Y+q[1]*step
			dl.AddCircleFilled(imgui.Vec2{X: x, Y: y}, 2.2, green)
			dl.AddLine(imgui.Vec2{X: x + 3, Y: y - 3}, imgui.Vec2{X: x + 8, Y: y - 8}, green)
			dl.AddRectFilled(imgui.Vec2{X: x + 9, Y: y - 11}, imgui.Vec2{X: x + 27, Y: y - 9}, green)
			dl.AddRectFilled(imgui.Vec2{X: x + 9, Y: y - 7}, imgui.Vec2{X: x + 22, Y: y - 5}, green)
		}
	default:
		fill(rgb8{13, 15, 17})
		for i, w := range []float32{0.7, 0.5, 0.62, 0.4, 0.66, 0.55} {
			y := p0.Y + 14 + float32(i)*12
			dl.AddRectFilled(imgui.Vec2{X: p0.X + 12, Y: y}, imgui.Vec2{X: p0.X + 12 + (p1.X-p0.X-24)*w, Y: y + 3}, rgb8{58, 64, 70}.u32(1))
		}
	}
}

// arrangeRow is a line of a menu, with a note at the right.
func arrangeRow(label, note string, on bool, w, h float32) bool {
	p0 := imgui.CursorScreenPos()
	hit := imgui.InvisibleButton("##row"+label, imgui.Vec2{X: w, Y: h})
	dl := imgui.WindowDrawList()
	p1 := imgui.Vec2{X: p0.X + w, Y: p0.Y + h}
	if imgui.IsItemHovered() {
		dl.AddRectFilledV(p0, p1, keyUpU32(keyUpAlpha(lobbyBlue, 0.55)), 5, 0)
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	} else if on {
		dl.AddRectFilledV(p0, p1, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}), 5, 0)
	}
	th := imgui.CalcTextSize(label).Y
	dl.AddTextVec2(imgui.Vec2{X: p0.X + 10, Y: p0.Y + (h-th)/2}, keyUpU32(lobbyWhite), label)
	if note != "" {
		dl.AddTextVec2(imgui.Vec2{X: p1.X - 10 - imgui.CalcTextSize(note).X, Y: p0.Y + (h-th)/2}, keyUpU32(keyUpMuted), note)
	}
	return hit
}
