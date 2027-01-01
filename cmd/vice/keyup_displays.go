// cmd/vice/keyup_displays.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the display windows of the tower cab, as in CRC: windows with
// tabs, each an ASDE-X, a tower cab or a STARS display. The first window
// fills KeyUp's own; the others can go anywhere, also on another screen.
// The keys are CRC's: Ctrl+N a new window, Ctrl+Alt+N a new tab, Ctrl+W
// closes the tab, Ctrl+Tab goes to the next one.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

const (
	displaySTARS = "STARS"
	displayASDEX = "ASDE-X"
	displaySAID  = "SAID" // how the surface display goes by at an airport that has that
	displayCab   = "Tower Cab"
)

// CabTabConfig is a display tab as it is saved.
type CabTabConfig struct {
	Mode     string
	Facility string
	Position string // STARS
	ASDEX    *asdexPrefs
	Cab      *towerCabPrefs
}

// CabDisplayConfig is what is kept of the displays of an airport: the
// windows as they were left, and the setups the controller saved, by name.
type CabDisplayConfig struct {
	Windows []CabWindowConfig
	Setups  map[string][]CabWindowConfig
	Setup   string // the one opened or saved last
}

// CabWindowConfig is a display window as it is saved.
type CabWindowConfig struct {
	ID          int
	Tabs        []CabTabConfig
	Active      int
	HideTitle   bool
	Pos, Size   [2]float32
	PlacedByUse bool // Pos and Size are set
}

type cabTab struct {
	mode     string
	facility string
	position string
	said     bool // the surface display is a SAID
	asdex    *asdexView
	cab      *towerCabView
}

func (t *cabTab) title() string {
	switch t.mode {
	case displaySTARS:
		return "STARS : " + t.facility + "-" + t.position
	case displayASDEX:
		if t.said {
			return displaySAID + " : " + t.facility
		}
		return "ASDE-X : " + t.facility
	}
	return "Cab : " + t.facility
}

type cabWindow struct {
	id        int
	tabs      []*cabTab
	active    int
	hideTitle bool
	pos, size imgui.Vec2
	place     bool // set the position and size at the next frame
	closed    bool
}

// cabDisplays are the display windows of a cab session.
type cabDisplays struct {
	tracon   bool // the TRACON as well
	client   *client.ControlClient
	airport  av.ICAOAirportCode
	facility string
	maps     *cabMaps
	targets  cabTargets
	safety   *safetyLogic
	windows  []*cabWindow
	focus    *cabTab // the display the keys go to
	focusWin *cabWindow
	add      *addDisplay
	starsTex uint32
	starsSz  [2]float32
	drew     bool // STARS was drawn this frame
	inFront  bool // a window other than the first came to the front
	texts    map[string]cabFont

	saved     *CabDisplayConfig // what the config has for this airport
	pending   func()            // changes the windows once they are all drawn
	setupName string            // being typed
}

// What does not go with a session: the textures.
var cabShared struct {
	tiles *cabTileMap
	fonts *cabFonts
	maps  map[av.ICAOAirportCode]*cabMaps
}

// coversPause reports whether the window is partly over the first one, and
// partly out of it, while the pause screen shows. Such a window is one of the
// system's own, which would be in front of the pause screen: it goes away for
// as long. One that is on another monitor stays.
func (w *cabWindow) coversPause() bool {
	if keyUpPause.shown == 0 {
		return false
	}
	vp := imgui.MainViewport()
	p0, p1 := vp.Pos(), imgui.Vec2{X: vp.Pos().X + vp.Size().X, Y: vp.Pos().Y + vp.Size().Y}
	w1 := imgui.Vec2{X: w.pos.X + w.size.X, Y: w.pos.Y + w.size.Y}
	over := w.pos.X < p1.X && w1.X > p0.X && w.pos.Y < p1.Y && w1.Y > p0.Y
	inside := w.pos.X >= p0.X && w1.X <= p1.X && w.pos.Y >= p0.Y && w1.Y <= p1.Y
	return over && !inside
}

// pinnedToFront keeps the small windows that are pinned in front of a display
// window that was clicked.
func (d *cabDisplays) pinnedToFront(config *Config) {
	for _, name := range []string{"Messages", keyUpCoachWindowTitle, keyUpControllersTitle} {
		if _, unpinned := config.UnpinnedWindows[name]; unpinned {
			continue
		}
		if w := imgui.InternalFindWindowByName(name); w != nil && w.CData != nil {
			imgui.InternalBringWindowToDisplayFront(w)
		}
	}
}

func (d *cabDisplays) font(name string, advance, line float32) cabFont {
	key := fmt.Sprint(name, advance, line)
	f, ok := d.texts[key]
	if !ok {
		f = cabShared.fonts.get(name, advance, line)
		d.texts[key] = f
	}
	return f
}

// asdexFont is the ASDE-X's text at a character size of 1 to 6.
func (d *cabDisplays) asdexFont(size int) cabFont {
	size = min(max(size, 1), len(asdexFontSizes))
	return d.font(asdexFontName(size), 0, float32(asdexFontSizes[size-1].line))
}

// cabTextFont is the tower cab display's text at a size of 1 to 5.
func (d *cabDisplays) cabTextFont(size int) cabFont {
	switch size {
	case 1:
		return d.font("sddCharFontSetASize0", 0, 10)
	case 2:
		return d.font("sddCharFontSetASize1", 0, 13)
	case 3:
		return d.font("sddCharFontSetASize3", 0, 16)
	case 4:
		return d.font("sddCharFontSetASize4", 0, 18)
	}
	return d.font("sddCharFontSetASize5", 0, 21)
}

// simClock is the time in the sim, UTC.
func (d *cabDisplays) simClock(c *client.ControlClient) time.Time {
	return c.InterpolatedSimTime().Time().UTC()
}

var keyUpCab *cabDisplays

// keyUpCabActive reports whether the session is one of the tower cab, which
// has its own windows.
func keyUpCabActive(c *client.ControlClient) bool {
	return c != nil && c.State.KeyUpWorksCab()
}

// keyUpCabFrame draws the display windows, in place of the scope that fills
// the window otherwise. It is called once a frame, before the rest of the
// user interface.
func keyUpCabFrame(config *Config, p platform.Platform, r renderer.Renderer, c *client.ControlClient, sc scope.Scope,
	events []sim.Event, lg *log.Logger) renderer.Stats {
	clearFramebuffer(r, lg)
	d := keyUpCab
	if d == nil || d.client != c || d.tracon != c.State.KeyUpWorksTRACON() {
		if d != nil {
			d.save(config)
		}
		if d = makeCabDisplays(config, p, r, c, lg); d == nil {
			return renderer.Stats{}
		}
		keyUpCab = d
	}
	d.targets.update(c)
	cabShared.tiles.beginFrame(r)
	if d.targets.state != nil {
		var visible []sim.CabTarget
		for _, t := range d.asdexTargets() {
			visible = append(visible, t)
		}
		d.safety.update(d.maps, visible, time.Now(), d.targets.state.Tower)
		d.safety.ring(p, c.State.Paused)
	}
	d.drew = false
	modal := hasActiveModalDialogs()
	if !modal && !imgui.CurrentIO().WantTextInput() && d.add == nil {
		d.hotkeys(p)
	}
	var stats renderer.Stats
	for i, w := range slices.Clone(d.windows) {
		if i > 0 && w.coversPause() {
			continue
		}
		s := d.drawWindow(w, i == 0, config, p, r, c, sc, events, lg)
		stats.NDrawCalls += s.NDrawCalls
	}
	d.windows = slices.DeleteFunc(d.windows, func(w *cabWindow) bool { return w.closed })
	if d.pending != nil {
		d.pending() // another setup
		d.pending = nil
	}
	if !d.drew {
		// STARS is in no tab that shows: it keeps up all the same.
		size := d.starsSz
		if size[0] == 0 {
			size = [2]float32{800, 600}
		}
		scope.KeyUpDrawPane(sc, p, r, c, scope.KeyUpPane{Size: size}, events, lg)
		clearFramebuffer(r, lg)
	}
	d.drawAdd(p)
	if time.Now().Second()%20 == 0 {
		d.save(config)
	}
	return stats
}

func clearFramebuffer(r renderer.Renderer, lg *log.Logger) {
	cb := renderer.GetCommandBuffer(lg)
	defer renderer.ReturnCommandBuffer(cb)
	cb.ClearRGB(renderer.RGB{})
	r.RenderCommandBuffer(cb)
}

func makeCabDisplays(config *Config, p platform.Platform, r renderer.Renderer, c *client.ControlClient, lg *log.Logger) *cabDisplays {
	airport := c.State.KeyUpCab.Airport
	if cabShared.tiles == nil {
		cabShared.tiles = makeCabTileMap(lg)
		cabShared.fonts = loadCabFonts(r, p, lg)
		cabShared.maps = make(map[av.ICAOAirportCode]*cabMaps)
	}
	m := cabShared.maps[airport]
	if m == nil {
		sf := sim.LoadSurface(airport)
		if sf == nil {
			return nil
		}
		m = makeCabMaps(sf)
		cabShared.maps[airport] = m
	}
	d := &cabDisplays{client: c, airport: airport, facility: strings.TrimPrefix(string(airport), "K"), maps: m, safety: makeSafetyLogic(),
		texts: make(map[string]cabFont)}
	if i := slices.Index(safetyConfigs, c.State.KeyUpCab.RunwayConfig); i >= 0 {
		d.safety.config = i
	}
	if config.KeyUpCab == nil {
		config.KeyUpCab = make(map[av.ICAOAirportCode]*CabDisplayConfig)
	}
	// With the TRACON as well there is more to show: that is saved apart.
	key := airport
	if d.tracon = c.State.KeyUpWorksTRACON(); d.tracon {
		key += " TRACON"
	}
	first := config.KeyUpCab[key] == nil
	if first {
		// The first time at this airport: with the small windows, whatever
		// was closed elsewhere.
		config.KeyUpCab[key] = &CabDisplayConfig{}
		config.KeyUpHideCoach, config.KeyUpShowControllers = false, true
		ui.showMessages = true
	}
	d.saved = config.KeyUpCab[key]
	d.load(d.saved.Windows)
	return d
}

// towerSymbol is the position symbol of the tower that opens first.
func (d *cabDisplays) towerSymbol() string {
	return string(sim.KeyUpCabLocalOf(d.client.State.Facility, ""))
}

// initialPositions are the choices for the tower's STARS: local and ground
// go by the same symbol.
func (d *cabDisplays) initialPositions() []string {
	sym := d.towerSymbol()
	if d.facility == "MEM" {
		return []string{sym + " - Local 2", sym + " - Ground 2"}
	}
	return []string{sym + " - Local 1", sym + " - Ground"}
}

// defaultWindows is what the controller gets the first time: as a new
// profile in CRC, one window with one tab, the main display of the airport.
// That is the ASDE-X where there is one, or else the cab. The rest is up to
// the controller, who can save it as a setup.
//
// An airport with a SAID has that in the place of the ASDE-X (Sam, 31-12).
func (d *cabDisplays) defaultWindows() {
	mode := displayCab
	if len(d.maps.asdex) > 0 {
		mode = displayASDEX
	}
	d.windows = []*cabWindow{{id: 1}}
	if d.tracon {
		mode = displaySTARS // the TRACON's is the main one (Sam, 1-1)
	}
	d.windows[0].tabs = []*cabTab{d.makeTab(CabTabConfig{Mode: mode})}
}

// load puts up windows that were saved.
func (d *cabDisplays) load(windows []CabWindowConfig) {
	d.windows = nil
	for _, wc := range windows {
		w := &cabWindow{id: wc.ID, active: wc.Active, hideTitle: wc.HideTitle, pos: imgui.Vec2{X: wc.Pos[0], Y: wc.Pos[1]},
			size: imgui.Vec2{X: wc.Size[0], Y: wc.Size[1]}, place: wc.PlacedByUse}
		for _, tc := range wc.Tabs {
			if t := d.makeTab(tc); t != nil {
				w.tabs = append(w.tabs, t)
			}
		}
		if len(w.tabs) > 0 || len(d.windows) == 0 {
			d.windows = append(d.windows, w)
		}
	}
	if len(d.windows) == 0 {
		d.defaultWindows()
	}
	d.focusWin = d.windows[len(d.windows)-1]
	d.focus = d.focusWin.current()
}

func (d *cabDisplays) makeTab(tc CabTabConfig) *cabTab {
	t := &cabTab{mode: tc.Mode, facility: d.facility, position: tc.Position, said: d.maps.sf.SAID}
	switch tc.Mode {
	case displaySTARS:
		if t.position == "" {
			t.position = d.towerSymbol() // Sam: ground uses the tower's, too
		}
		if d.tracon { // the TRACON's own
			t.facility, t.position = d.client.State.Facility, string(d.client.State.PrimaryPositionForTCW(d.client.State.UserTCW))
		}
		for _, w := range d.windows {
			if slices.ContainsFunc(w.tabs, func(o *cabTab) bool { return o.mode == displaySTARS }) {
				return nil // there is one
			}
		}
	case displayASDEX:
		pr := asdexPrefs{}
		if tc.ASDEX != nil {
			pr = *tc.ASDEX
		}
		t.asdex = makeASDEXView(pr)
	case displayCab:
		pr := towerCabPrefs{}
		if tc.Cab != nil {
			pr = *tc.Cab
		}
		t.cab = makeTowerCabView(pr)
	default:
		return nil
	}
	return t
}

func (d *cabDisplays) save(config *Config) { d.saved.Windows = d.windowConfigs() }

// windowConfigs is what there is on the screen, to save.
func (d *cabDisplays) windowConfigs() []CabWindowConfig {
	var out []CabWindowConfig
	for i, w := range d.windows {
		wc := CabWindowConfig{ID: w.id, Active: w.active, HideTitle: w.hideTitle, Pos: [2]float32{w.pos.X, w.pos.Y},
			Size: [2]float32{w.size.X, w.size.Y}, PlacedByUse: i > 0 && w.size.X > 0}
		for _, t := range w.tabs {
			tc := CabTabConfig{Mode: t.mode, Facility: t.facility, Position: t.position}
			if t.asdex != nil {
				pr := t.asdex.prefs
				tc.ASDEX = &pr
			}
			if t.cab != nil {
				pr := t.cab.prefs
				tc.Cab = &pr
			}
			wc.Tabs = append(wc.Tabs, tc)
		}
		out = append(out, wc)
	}
	return out
}

func (w *cabWindow) current() *cabTab {
	if len(w.tabs) == 0 {
		return nil
	}
	w.active = min(max(w.active, 0), len(w.tabs)-1)
	return w.tabs[w.active]
}

func (d *cabDisplays) hotkeys(p platform.Platform) {
	io := imgui.CurrentIO()
	w := d.focusWin
	if !io.KeyCtrl() || w == nil {
		return
	}
	key := func(k imgui.Key) bool { return imgui.IsKeyPressedBoolV(k, false) }
	n := len(w.tabs)
	switch {
	case key(imgui.KeyN) && io.KeyAlt():
		d.add = &addDisplay{window: w}
	case key(imgui.KeyN):
		d.add = &addDisplay{}
	case key(imgui.KeyW) && n > 0:
		d.closeTab(w, w.active)
	case key(imgui.KeyTab) && n > 1:
		if io.KeyShift() {
			w.active = (w.active + n - 1) % n
		} else {
			w.active = (w.active + 1) % n
		}
		d.focus = w.current()
	case key(imgui.KeyPageUp) && io.KeyShift() && w.active > 0:
		w.tabs[w.active], w.tabs[w.active-1] = w.tabs[w.active-1], w.tabs[w.active]
		w.active--
	case key(imgui.KeyPageDown) && io.KeyShift() && w.active < n-1:
		w.tabs[w.active], w.tabs[w.active+1] = w.tabs[w.active+1], w.tabs[w.active]
		w.active++
	case key(imgui.KeyB):
		w.hideTitle = !w.hideTitle
	}
}

func (d *cabDisplays) closeTab(w *cabWindow, i int) {
	w.tabs = slices.Delete(w.tabs, i, i+1)
	if w.active >= i && w.active > 0 {
		w.active--
	}
	if len(w.tabs) == 0 && w != d.windows[0] {
		w.closed = true
		d.focusWin = d.windows[0]
	}
	d.focus = d.focusWin.current()
}

func (d *cabDisplays) nextID() int {
	id := 1
	for slices.ContainsFunc(d.windows, func(w *cabWindow) bool { return w.id == id }) {
		id++
	}
	return id
}

const cabTitleH, cabTabH = 25, 21

func (d *cabDisplays) drawWindow(w *cabWindow, main bool, config *Config, p platform.Platform, r renderer.Renderer, c *client.ControlClient, sc scope.Scope,
	events []sim.Event, lg *log.Logger) renderer.Stats {
	name := fmt.Sprintf("KeyUp : %d##cabwindow%d", w.id, w.id)
	flags := imgui.WindowFlagsNoTitleBar | imgui.WindowFlagsNoScrollbar | imgui.WindowFlagsNoScrollWithMouse | imgui.WindowFlagsNoCollapse |
		imgui.WindowFlagsNoSavedSettings
	if main {
		mv := imgui.MainViewport()
		imgui.SetNextWindowPos(mv.Pos())
		imgui.SetNextWindowSize(mv.Size())
		imgui.SetNextWindowViewport(mv.ID())
		flags |= imgui.WindowFlagsNoMove | imgui.WindowFlagsNoResize | imgui.WindowFlagsNoBringToFrontOnFocus
	} else if w.place {
		imgui.SetNextWindowPos(w.pos)
		imgui.SetNextWindowSize(w.size)
		w.place = false
	}
	imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: 320, Y: 220}, imgui.Vec2{X: 8000, Y: 8000})
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{})
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{X: 0, Y: 0, Z: 0, W: 1})
	imgui.BeginV(name, nil, flags)
	imgui.PopStyleColor()
	imgui.PopStyleVarV(3)

	wp, ws := imgui.WindowPos(), imgui.WindowSize()
	w.pos, w.size = wp, ws
	if imgui.IsWindowFocusedV(imgui.FocusedFlagsRootAndChildWindows) {
		d.focusWin = w
		if !d.inFront && !main {
			d.pinnedToFront(config)
		}
		d.inFront = !main
	} else if d.focusWin == w {
		d.inFront = false
	}
	dl := imgui.WindowDrawList()
	gui.PushFont(keyUpWindowFont())
	y := wp.Y
	if !main && !w.hideTitle {
		d.drawTitle(w, dl, wp, ws)
		y += cabTitleH
	}
	d.drawTabs(w, main, dl, imgui.Vec2{X: wp.X, Y: y}, ws.X)
	gui.PopFont()
	y += cabTabH

	p0, p1 := imgui.Vec2{X: wp.X, Y: y}, imgui.Vec2{X: wp.X + ws.X, Y: wp.Y + ws.Y}
	if !main {
		p1.X, p1.Y = p1.X-1, p1.Y-1
		dl.AddRectV(wp, imgui.Vec2{X: wp.X + ws.X, Y: wp.Y + ws.Y}, rgb8{60, 60, 60}.u32(1), 0, 0, 1)
	}
	var stats renderer.Stats
	if t := w.current(); t != nil && p1.X > p0.X+20 && p1.Y > p0.Y+20 {
		// A button over all of it, so that clicks don't move the window;
		// a few pixels stay free at the edges to resize it.
		edge := float32(5)
		if main {
			edge = 0
		}
		imgui.SetCursorScreenPos(imgui.Vec2{X: p0.X + edge, Y: p0.Y})
		imgui.InvisibleButtonV("##display", imgui.Vec2{X: p1.X - p0.X - 2*edge, Y: p1.Y - p0.Y - edge},
			imgui.ButtonFlagsMouseButtonLeft|imgui.ButtonFlagsMouseButtonRight|imgui.ButtonFlagsMouseButtonMiddle)
		hovered := imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenBlockedByActiveItem) && d.add == nil && !hasActiveModalDialogs()
		if imgui.IsItemActivated() {
			d.focus, d.focusWin = t, w
		}
		focused := d.focus == t && d.add == nil && !imgui.CurrentIO().WantTextInput() && !hasActiveModalDialogs()
		switch t.mode {
		case displayASDEX:
			t.asdex.draw(d, c, p, dl, p0, p1, hovered, focused)
		case displayCab:
			t.cab.draw(d, c, p, dl, p0, p1, hovered, focused)
		case displaySTARS:
			stats = d.drawSTARS(p, r, c, sc, dl, p0, p1, hovered, focused, events, lg)
		}
	} else if t == nil && len(d.windows) == 1 {
		imgui.SetCursorScreenPos(imgui.Vec2{X: p0.X + 20, Y: p0.Y + 20})
		imgui.TextDisabled("No displays. Ctrl+Alt+N adds one.")
	}
	imgui.End()

	for _, t := range w.tabs {
		if t.cab != nil {
			t.cab.drawSettings(fmt.Sprintf("%p", t))
		}
	}
	return stats
}

func (d *cabDisplays) drawTitle(w *cabWindow, dl *imgui.DrawList, wp, ws imgui.Vec2) {
	dl.AddRectFilledV(wp, imgui.Vec2{X: wp.X + ws.X, Y: wp.Y + cabTitleH}, rgb8{20, 20, 20}.u32(1), 0, 0)
	white := rgb8{225, 225, 225}.u32(1)
	d.menuButton(w, dl, imgui.Vec2{X: wp.X + 9, Y: wp.Y + 7})
	dl.AddTextVec2(imgui.Vec2{X: wp.X + 34, Y: wp.Y + 5}, white, fmt.Sprintf("KeyUp : %d", w.id))
	// Close.
	x := wp.X + ws.X - 24
	imgui.SetCursorScreenPos(imgui.Vec2{X: x - 6, Y: wp.Y})
	if imgui.InvisibleButton("##close", imgui.Vec2{X: 30, Y: cabTitleH}) {
		w.closed = true
		d.focusWin = d.windows[0]
		d.focus = d.focusWin.current()
	}
	if imgui.IsItemHovered() {
		dl.AddRectFilledV(imgui.Vec2{X: x - 6, Y: wp.Y}, imgui.Vec2{X: x + 24, Y: wp.Y + cabTitleH}, rgb8{196, 43, 28}.u32(1), 0, 0)
	}
	dl.AddLineV(imgui.Vec2{X: x + 4, Y: wp.Y + 8}, imgui.Vec2{X: x + 14, Y: wp.Y + 18}, white, 1.2)
	dl.AddLineV(imgui.Vec2{X: x + 14, Y: wp.Y + 8}, imgui.Vec2{X: x + 4, Y: wp.Y + 18}, white, 1.2)
}

// menuButton is the three lines that open the window's menu.
func (d *cabDisplays) menuButton(w *cabWindow, dl *imgui.DrawList, at imgui.Vec2) {
	imgui.SetCursorScreenPos(imgui.Vec2{X: at.X - 6, Y: at.Y - 5})
	id := fmt.Sprintf("##cabmenu%d", w.id)
	if imgui.InvisibleButton("##menu", imgui.Vec2{X: 24, Y: 22}) {
		imgui.OpenPopupStr(id)
	}
	col := rgb8{210, 210, 210}.u32(1)
	if imgui.IsItemHovered() {
		col = rgb8{255, 255, 255}.u32(1)
	}
	for i := range 3 {
		y := at.Y + 2 + float32(i)*4
		dl.AddLineV(imgui.Vec2{X: at.X, Y: y}, imgui.Vec2{X: at.X + 12, Y: y}, col, 1.3)
	}
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 8, Y: 8})
	gui.PushFont(keyUpFont(14))
	defer gui.PopFont()
	if imgui.BeginPopup(id) {
		if imgui.MenuItemBoolV("Add display window...", "Ctrl+N", false, true) {
			d.add = &addDisplay{}
		}
		if imgui.MenuItemBoolV("Add display tab...", "Ctrl+Alt+N", false, true) {
			d.add = &addDisplay{window: w}
		}
		t := w.current()
		if imgui.MenuItemBoolV("Close tab", "Ctrl+W", false, t != nil) {
			d.closeTab(w, w.active)
		}
		if t != nil && t.cab != nil {
			imgui.Separator()
			if imgui.MenuItemBoolV("Display settings...", "Ctrl+D", false, true) {
				t.cab.settings = true
			}
		}
		imgui.Separator()
		d.setupMenu()
		if w != d.windows[0] {
			imgui.Separator()
			if imgui.MenuItemBoolV("Hide title bar", "Ctrl+B", w.hideTitle, true) {
				w.hideTitle = !w.hideTitle
			}
		}
		imgui.EndPopup()
	}
	imgui.PopStyleVar()
}

// setupMenu is the part of the menu with the display setups: the windows,
// their tabs and the settings of each display, saved under a name.
func (d *cabDisplays) setupMenu() {
	var names []string
	for name := range util.SortedMap(d.saved.Setups) {
		names = append(names, name)
	}
	if imgui.BeginMenu("Open display setup") {
		if imgui.MenuItemBoolV("Default", "", false, true) {
			d.pending = func() { d.load(nil) }
		}
		if len(names) > 0 {
			imgui.Separator()
		}
		for _, name := range names {
			if imgui.MenuItemBoolV(name, "", name == d.saved.Setup, true) {
				d.pending = func() {
					d.saved.Setup = name
					d.load(d.saved.Setups[name])
				}
			}
		}
		imgui.EndMenu()
	}
	if name := d.saved.Setup; name != "" && slices.Contains(names, name) {
		if imgui.MenuItemBoolV("Save display setup \""+name+"\"", "", false, true) {
			d.saved.Setups[name] = d.windowConfigs()
		}
	}
	if imgui.BeginMenu("Save display setup as") {
		imgui.SetNextItemWidth(200)
		enter := imgui.InputTextWithHint("##setupname", "Name", &d.setupName, imgui.InputTextFlagsEnterReturnsTrue, nil)
		imgui.SameLine()
		name := strings.TrimSpace(d.setupName)
		imgui.BeginDisabledV(name == "" || name == "Default")
		if (imgui.Button("Save") || enter) && name != "" && name != "Default" {
			if d.saved.Setups == nil {
				d.saved.Setups = make(map[string][]CabWindowConfig)
			}
			d.saved.Setups[name] = d.windowConfigs()
			d.saved.Setup, d.setupName = name, ""
			imgui.CloseCurrentPopup()
		}
		imgui.EndDisabled()
		imgui.EndMenu()
	}
	if len(names) > 0 && imgui.BeginMenu("Delete display setup") {
		for _, name := range names {
			if imgui.MenuItemBoolV(name, "", false, true) {
				delete(d.saved.Setups, name)
			}
		}
		imgui.EndMenu()
	}
}

func (d *cabDisplays) drawTabs(w *cabWindow, main bool, dl *imgui.DrawList, at imgui.Vec2, width float32) {
	dl.AddRectFilledV(at, imgui.Vec2{X: at.X + width, Y: at.Y + cabTabH}, rgb8{0, 0, 0}.u32(1), 0, 0)
	dl.AddRectFilledV(imgui.Vec2{X: at.X, Y: at.Y + cabTabH - 1}, imgui.Vec2{X: at.X + width, Y: at.Y + cabTabH}, rgb8{51, 51, 51}.u32(1), 0, 0)
	x := at.X
	if main || w.hideTitle {
		d.menuButton(w, dl, imgui.Vec2{X: x + 8, Y: at.Y + 5})
		x += 28
	}
	closing, moving := -1, -1
	for i, t := range w.tabs {
		title := t.title()
		tw := float32(int(imgui.CalcTextSize(title).X + util.Select(i == w.active, float32(23), 42)))
		imgui.SetCursorScreenPos(imgui.Vec2{X: x, Y: at.Y})
		imgui.PushIDInt(int32(i))
		if imgui.InvisibleButton("##tab", imgui.Vec2{X: tw - util.Select(i == w.active, float32(0), 18), Y: cabTabH}) {
			w.active = i
		}
		if imgui.IsItemActivated() {
			w.active = i
			d.focus, d.focusWin = t, w
		}
		hot := imgui.IsItemHovered()
		imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 8, Y: 8})
		if imgui.BeginPopupContextItem() {
			if imgui.MenuItemBoolV("Move to a new window", "", false, len(w.tabs) > 1 || main) {
				moving = i
			}
			if imgui.MenuItemBoolV("Close", "", false, true) {
				closing = i
			}
			imgui.EndPopup()
		}
		imgui.PopStyleVar()
		hotX := false
		if i != w.active { // the one that shows has no cross, as in CRC
			imgui.SetCursorScreenPos(imgui.Vec2{X: x + tw - 22, Y: at.Y})
			if imgui.InvisibleButton("##x", imgui.Vec2{X: 18, Y: cabTabH}) {
				closing = i
			}
			hotX = imgui.IsItemHovered()
		}
		imgui.PopID()

		text, cross := rgb8{128, 128, 128}, rgb8{128, 128, 128}
		if i == w.active {
			text = rgb8{255, 255, 255}
		} else if hot || hotX {
			text = rgb8{215, 215, 215}
		}
		if hotX {
			cross = rgb8{255, 255, 255}
		}
		dl.AddRectFilledV(imgui.Vec2{X: x + tw - 1, Y: at.Y}, imgui.Vec2{X: x + tw, Y: at.Y + cabTabH}, rgb8{51, 51, 51}.u32(1), 0, 0)
		dl.AddTextVec2(imgui.Vec2{X: x + 11, Y: at.Y + 4}, text.u32(1), title)
		mx, my := float32(int(x+tw-14)), float32(int(at.Y+cabTabH/2))
		if i != w.active {
			dl.AddLineV(imgui.Vec2{X: mx - 3, Y: my - 3}, imgui.Vec2{X: mx + 4, Y: my + 4}, cross.u32(1), 1)
			dl.AddLineV(imgui.Vec2{X: mx + 3, Y: my - 3}, imgui.Vec2{X: mx - 4, Y: my + 4}, cross.u32(1), 1)
		}
		x += tw
	}
	if moving >= 0 {
		t := w.tabs[moving]
		d.closeTab(w, moving)
		mv := imgui.MainViewport()
		d.windows = append(d.windows, &cabWindow{id: d.nextID(), tabs: []*cabTab{t}, place: true,
			pos: imgui.Vec2{X: mv.Pos().X + mv.Size().X*0.3, Y: mv.Pos().Y + 60}, size: imgui.Vec2{X: mv.Size().X * 0.6, Y: mv.Size().Y * 0.7}})
	} else if closing >= 0 {
		d.closeTab(w, closing)
	}
}

// drawSTARS draws the radar scope in a tab.
func (d *cabDisplays) drawSTARS(p platform.Platform, r renderer.Renderer, c *client.ControlClient, sc scope.Scope, dl *imgui.DrawList,
	p0, p1 imgui.Vec2, hovered, focused bool, events []sim.Event, lg *log.Logger) renderer.Stats {
	copier, ok := r.(renderer.KeyUpFramebufferCopier)
	if !ok || d.drew {
		return renderer.Stats{}
	}
	// It is drawn in KeyUp's own window first, so it can't be larger.
	disp := p.DisplaySize()
	size := [2]float32{float32(int(min(p1.X-p0.X, disp[0]))), float32(int(min(p1.Y-p0.Y, disp[1])))}
	if size[0] < 10 || size[1] < 10 {
		return renderer.Stats{}
	}
	d.drew, d.starsSz = true, size
	stats := scope.KeyUpDrawPane(sc, p, r, c, scope.KeyUpPane{Origin: [2]float32{p0.X, p0.Y}, Size: size, Hovered: hovered, Focused: focused}, events, lg)
	scale := p.FramebufferSize()[1] / disp[1]
	d.starsTex = copier.KeyUpCopyFramebuffer(d.starsTex, int(size[0]*scale), int(size[1]*scale))
	clearFramebuffer(r, lg)
	dl.AddImageV(*imgui.NewTextureRefTextureID(imgui.TextureID(d.starsTex)), p0, imgui.Vec2{X: p0.X + size[0], Y: p0.Y + size[1]},
		imgui.Vec2{X: 0, Y: 1}, imgui.Vec2{X: 1, Y: 0}, 0xffffffff)
	return stats
}

///////////////////////////////////////////////////////////////////////////
// Add Display Window

// addDisplay is the dialog that adds a display: in a new window, or as a
// tab of a window.
type addDisplay struct {
	window   *cabWindow
	mode     string
	facility string
	area     string
	position string
	opened   bool
}

func (d *cabDisplays) drawAdd(p platform.Platform) {
	a := d.add
	if a == nil {
		return
	}
	title := "Add Display Window"
	if a.window != nil {
		title = "Add Display Tab"
	}
	open := true
	mv := imgui.MainViewport()
	imgui.SetNextWindowPosV(imgui.Vec2{X: mv.Pos().X + mv.Size().X/2, Y: mv.Pos().Y + mv.Size().Y/2}, imgui.CondAppearing, imgui.Vec2{X: 0.5, Y: 0.5})
	imgui.SetNextWindowSizeV(imgui.Vec2{X: 320, Y: 0}, imgui.CondAlways)
	if !a.opened {
		imgui.SetNextWindowFocus()
		a.opened = true
	}
	gui.PushFont(keyUpFont(15))
	defer gui.PopFont()
	imgui.BeginV(title+"##cab", &open, imgui.WindowFlagsNoResize|imgui.WindowFlagsNoCollapse|imgui.WindowFlagsNoSavedSettings)
	starsOpen := slices.ContainsFunc(d.windows, func(w *cabWindow) bool {
		return slices.ContainsFunc(w.tabs, func(t *cabTab) bool { return t.mode == displaySTARS })
	})
	combo := func(label string, value *string, choices ...string) {
		imgui.Text(label)
		imgui.SetNextItemWidth(-1)
		if imgui.BeginCombo("##"+label, *value) {
			for _, ch := range choices {
				if imgui.SelectableBoolV(ch, ch == *value, 0, imgui.Vec2{}) {
					*value = ch
				}
			}
			imgui.EndCombo()
		}
	}
	facility := d.facility + " - " + keyUpFacilityNames[d.facility]
	mode := a.mode
	surface := util.Select(d.maps.sf.SAID, displaySAID, displayASDEX)
	combo("Display Mode:", &a.mode, displaySTARS, surface, displayCab)
	if a.mode != mode {
		a.facility, a.area, a.position = "", "", ""
	}
	if a.facility == "" && a.mode != "" {
		a.facility = facility // the only one
	}
	imgui.BeginDisabledV(a.mode == "")
	combo("Facility:", &a.facility, facility)
	imgui.EndDisabled()
	ready := a.mode != "" && a.facility != ""
	if a.mode == displaySTARS {
		if a.area == "" {
			a.area = d.facility + " TOWER"
		}
		combo("Initial Area:", &a.area, d.facility+" TOWER")
		combo("Initial Position:", &a.position, d.initialPositions()...)
		ready = ready && a.position != "" && !starsOpen
		if starsOpen {
			imgui.TextWrapped("STARS is open already. KeyUp has one STARS display.")
		}
	}
	imgui.Spacing()
	imgui.BeginDisabledV(!ready)
	add := imgui.ButtonV("Add Display", imgui.Vec2{X: 100, Y: 0})
	imgui.EndDisabled()
	imgui.SameLine()
	cancel := imgui.ButtonV("Cancel", imgui.Vec2{X: 70, Y: 0}) || imgui.IsKeyPressedBoolV(imgui.KeyEscape, false)
	imgui.End()

	if add {
		position, _, _ := strings.Cut(a.position, " ")
		if t := d.makeTab(CabTabConfig{Mode: util.Select(a.mode == displaySAID, displayASDEX, a.mode), Position: position}); t != nil {
			w := a.window
			if w == nil {
				w = &cabWindow{id: d.nextID(), place: true, pos: imgui.Vec2{X: mv.Pos().X + mv.Size().X*0.25, Y: mv.Pos().Y + 60},
					size: imgui.Vec2{X: mv.Size().X * 0.6, Y: mv.Size().Y * 0.75}}
				d.windows = append(d.windows, w)
			}
			w.tabs = append(w.tabs, t)
			w.active = len(w.tabs) - 1
			d.focus, d.focusWin = t, w
		}
		d.add = nil
	} else if cancel || !open {
		d.add = nil
	}
}

// keyUpCabWindowPos is where a small window goes the first time: along the
// bottom, out of the way of each other.
func keyUpCabWindowPos(x, y float32) {
	vp := imgui.MainViewport()
	at, size := vp.WorkPos(), vp.WorkSize()
	if x < 0 {
		x += size.X
	}
	imgui.SetNextWindowPosV(imgui.Vec2{X: at.X + x, Y: at.Y + max(size.Y-y, 0)}, imgui.CondFirstUseEver, imgui.Vec2{})
}
