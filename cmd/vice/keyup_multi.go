// cmd/vice/keyup_multi.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: playing together (Sam, 1-1; designs "Multiplayer", "Lobby",
// "GuestMenu", "Observe" and "PlayerLeft"): the window to host or join a
// game, the lobby where everybody picks positions, and what shows over the
// scope in a game: the menu of a guest, requests for positions, who has
// left, and the bar of an observer. The lobby is also where one picks
// positions, and what the computer works, for the scenarios with TRACON
// and tower together.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/server"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// keyUpPlayerColors are the players' colors, in the order they came in.
var keyUpPlayerColors = []imgui.Vec4{
	{X: 0.353, Y: 0.655, Z: 0.961, W: 1}, // #5aa7f5
	{X: 0.941, Y: 0.706, Z: 0.298, W: 1}, // #f0b44c
	{X: 0.498, Y: 0.816, Z: 0.627, W: 1}, // #7fd0a0
	{X: 0.941, Y: 0.514, Z: 0.416, W: 1}, // #f0836a
	{X: 0.718, Y: 0.612, Z: 0.949, W: 1}, // #b79cf2
	{X: 0.373, Y: 0.827, Z: 0.847, W: 1}, // #5fd3d8
	{X: 0.941, Y: 0.604, Z: 0.761, W: 1}, // #f09ac2
	{X: 0.914, Y: 0.882, Z: 0.800, W: 1}, // #e9e1cc
}

func keyUpPlayerColor(id int) imgui.Vec4 {
	return keyUpPlayerColors[(max(id, 1)-1)%len(keyUpPlayerColors)]
}

var (
	lobbyInk    = imgui.Vec4{X: 0.043, Y: 0.051, Z: 0.059, W: 1}
	lobbyPanel  = imgui.Vec4{X: 0.063, Y: 0.075, Z: 0.086, W: 0.94}
	lobbyEdge   = imgui.Vec4{X: 0.149, Y: 0.180, Z: 0.204, W: 1}
	lobbyBlue   = imgui.Vec4{X: 0.145, Y: 0.439, Z: 0.800, W: 1}
	lobbyWhite  = imgui.Vec4{X: 1, Y: 1, Z: 1, W: 1}
	lobbyGrey   = imgui.Vec4{X: 0.639, Y: 0.675, Z: 0.702, W: 1}
	lobbySoft   = imgui.Vec4{X: 0.706, Y: 0.737, Z: 0.761, W: 1}
	lobbyFree   = imgui.Vec4{X: 0.765, Y: 0.796, Z: 0.820, W: 1}
	lobbyRed    = imgui.Vec4{X: 0.949, Y: 0.647, Z: 0.604, W: 1}
	lobbyMachin = imgui.Vec4{X: 0.52, Y: 0.56, Z: 0.60, W: 1} // the computer's
)

// keyUpMulti is the state of these screens.
var keyUpMulti keyUpMultiState

type keyUpMultiState struct {
	hosting bool // New simulation is for a game with friends
	open    bool // the positions, over a running sim
	menu    bool // a guest's menu

	view  int // 0 the TRACON, 1 the cab
	zoom  float32
	alt   int
	hover sim.TCP // where the mouse is, as of the last frame
	ask   sim.TCP // what I am about to ask for

	control bool // an observer in the sim who wants a position

	started bool // tried to get into the sim
	err     string
	copied  time.Time

	// What happened, for a moment.
	notices []keyUpNotice
}

type keyUpNotice struct {
	server.LobbyNotice
	until time.Time
}

func (k *keyUpNotice) alive() bool { return time.Now().Before(k.until) }

///////////////////////////////////////////////////////////////////////////
// Host or join

// keyUpMultiplayerDialog is the window "Multiplayer": first whether to host or
// to join, and then one page with what that takes (Sam, 1-1).
type keyUpMultiplayerDialog struct {
	mgr      *client.ConnectionManager
	config   *Config
	platform platform.Platform
	lg       *log.Logger

	page          keyUpMultiPage
	where         string // the code or the address of the host
	hostPort      string
	joining       *client.KeyUpJoining
	err           string
	done, focused bool
	settings      bool
}

type keyUpMultiPage int

const (
	keyUpMultiChoose keyUpMultiPage = iota
	keyUpMultiHost
	keyUpMultiJoin
)

func uiShowMultiplayerDialog(mgr *client.ConnectionManager, config *Config, p platform.Platform, lg *log.Logger) {
	port := util.Select(config.KeyUpHostPort > 0, config.KeyUpHostPort, server.KeyUpDefaultPort)
	where := config.KeyUpJoinAddress
	if where != "" && config.KeyUpJoinPort > 0 && config.KeyUpJoinPort != server.KeyUpDefaultPort {
		where += ":" + strconv.Itoa(config.KeyUpJoinPort)
	}
	uiShowModalDialog(gui.NewModalDialog(&keyUpMultiplayerDialog{mgr: mgr, config: config, platform: p, lg: lg,
		where: where, hostPort: strconv.Itoa(port)}, p), false)
}

func (d *keyUpMultiplayerDialog) Title() string  { return "Multiplayer" }
func (d *keyUpMultiplayerDialog) Opening()       {}
func (d *keyUpMultiplayerDialog) Centered() bool { return true }
func (d *keyUpMultiplayerDialog) PushStyle()     { keyUpPushDialogStyle() }
func (d *keyUpMultiplayerDialog) PopStyle()      { keyUpPopDialogStyle() }
func (d *keyUpMultiplayerDialog) Buttons() []gui.DialogButton {
	if d.page != keyUpMultiChoose {
		return []gui.DialogButton{{Text: "Back", Disabled: d.joining != nil, Action: func() bool {
			d.page, d.err, d.focused = keyUpMultiChoose, "", false
			return false
		}}, {Text: "Close"}}
	}
	return []gui.DialogButton{{Text: "Close"}}
}

func (d *keyUpMultiplayerDialog) Draw() int {
	if d.joining != nil {
		if over, err := d.joining.Done(); over {
			if err != nil {
				d.err = err.Error()
			} else {
				d.mgr.KeyUpJoined(d.joining)
				keyUpLobbyReset()
				d.joining = nil
				return len(d.Buttons()) - 1
			}
			d.joining = nil
		}
	}
	if d.done {
		return len(d.Buttons()) - 1
	}
	// Everything goes by the size of the text, so that nothing falls off at
	// another scale of the screen.
	u := imgui.TextLineHeight() / 16
	w := 800 * u
	imgui.Dummy(imgui.Vec2{X: w, Y: 2 * u})
	switch d.page {
	case keyUpMultiChoose:
		d.drawChoose(u, w)
	case keyUpMultiHost:
		d.drawHost(u, w)
	case keyUpMultiJoin:
		d.drawJoin(u, w)
	}
	return -1
}

func keyUpMultiHeading(s string) {
	gui.PushFont(keyUpBoldFont(24))
	imgui.TextUnformatted(s)
	gui.PopFont()
	imgui.Spacing()
}

// keyUpMultiText writes a text that wraps at a width.
func keyUpMultiText(s string, w float32, col imgui.Vec4) {
	imgui.PushTextWrapPosV(imgui.CursorPosX() + w)
	imgui.TextColored(col, s)
	imgui.PopTextWrapPos()
}

// card is a large button with a title and what it is for.
func (d *keyUpMultiplayerDialog) card(id, icon, title, text string, w, h, u float32) bool {
	p := imgui.CursorScreenPos()
	clicked := imgui.InvisibleButton(id, imgui.Vec2{X: w, Y: h})
	over := imgui.IsItemHovered()
	dl := imgui.WindowDrawList()
	q := imgui.Vec2{X: p.X + w, Y: p.Y + h}
	fill, edge := imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.035}, lobbyEdge
	if over {
		fill, edge = keyUpAlpha(keyUpAccent, 0.14), keyUpAccent
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	dl.AddRectFilledV(p, q, keyUpU32(fill), 8*u, 0)
	dl.AddRectV(p, q, keyUpU32(edge), 8*u, 0, max(1, u))
	after := imgui.CursorPos()
	imgui.SetCursorScreenPos(imgui.Vec2{X: p.X + 24*u, Y: p.Y + 24*u})
	imgui.BeginGroup()
	gui.PushFont(keyUpBoldFont(22))
	imgui.TextColored(keyUpAccent, icon)
	imgui.SameLineV(0, 12*u)
	imgui.TextUnformatted(title)
	gui.PopFont()
	imgui.Dummy(imgui.Vec2{Y: 4 * u})
	keyUpMultiText(text, w-48*u, lobbySoft)
	imgui.EndGroup()
	imgui.SetCursorPos(after)
	return clicked
}

func (d *keyUpMultiplayerDialog) drawChoose(u, w float32) {
	gap := 20 * u
	cw, h := (w-gap)/2, 116*u
	at := imgui.CursorPos()
	if d.card("##mphost", gui.Icons.PlayCircle, "Host a game", "You choose the scenario. It runs on your computer and your friends come to you.", cw, h, u) {
		d.page = keyUpMultiHost
	}
	imgui.SetCursorPos(imgui.Vec2{X: at.X + cw + gap, Y: at.Y})
	if d.card("##mpjoin", gui.Icons.ArrowRight, "Join a game", "A friend hosts. You need the code or the address that they see in their lobby.", cw, h, u) {
		d.page = keyUpMultiJoin
	}
	imgui.SetCursorPos(imgui.Vec2{X: at.X, Y: at.Y + h + 18*u})
	d.drawInitials(u)
	imgui.SameLineV(0, 24*u)
	imgui.TextColored(lobbyGrey, "Everyone needs the same version of KeyUp.")
}

func (d *keyUpMultiplayerDialog) drawInitials(u float32) {
	imgui.AlignTextToFramePadding()
	imgui.TextColored(lobbySoft, "Your initials")
	imgui.SameLineV(0, 10*u)
	imgui.SetNextItemWidth(58 * u)
	keyUpInitialsInput("##mpinitials", &d.config.ControllerInitials)
}

func (d *keyUpMultiplayerDialog) drawHost(u, w float32) {
	keyUpMultiHeading("Host a game")
	for i, s := range []string{
		"Choose the scenario and the traffic.",
		"The lobby shows your address, with a button to copy it. Send it to your friends.",
		"Everybody picks positions, and you start the game.",
	} {
		imgui.TextColored(keyUpAccent, strconv.Itoa(i+1))
		imgui.SameLineV(0, 14*u)
		keyUpMultiText(s, w-40*u, keyUpText)
		imgui.Dummy(imgui.Vec2{Y: 2 * u})
	}
	imgui.Dummy(imgui.Vec2{Y: 8 * u})
	if keyUpButton("Choose a scenario", keyUpPrimary, w, 46*u) {
		if n, err := strconv.Atoi(d.hostPort); err == nil && n > 0 && n < 65536 {
			d.config.KeyUpHostPort = n
		}
		keyUpMulti.hosting = true
		d.done = true
		uiShowScenarioDialog(d.mgr, d.config, d.platform, d.lg)
	}
	imgui.Dummy(imgui.Vec2{Y: 8 * u})
	d.drawSettings(u, w, true)
}

func (d *keyUpMultiplayerDialog) drawJoin(u, w float32) {
	keyUpMultiHeading("Join a game")
	imgui.TextColored(lobbySoft, "Code or address of the host")
	const bw = 150
	imgui.PushStyleVarVec2(imgui.StyleVarFramePadding, imgui.Vec2{X: 12 * u, Y: 11 * u})
	imgui.SetNextItemWidth(w - (bw+12)*u)
	if !d.focused {
		imgui.SetKeyboardFocusHere()
		d.focused = true
	}
	enter := imgui.InputTextWithHint("##mpwhere", "RKT 4827 or 100.84.12.7", &d.where, imgui.InputTextFlagsEnterReturnsTrue, nil)
	h := imgui.ItemRectSize().Y
	imgui.PopStyleVar()
	imgui.SameLineV(0, 12*u)
	busy := d.joining != nil
	if busy {
		imgui.BeginDisabled()
	}
	if keyUpButton(util.Select(busy, "Joining...", "Join")+"##mpgo", keyUpPrimary, bw*u, h) || enter && !busy {
		d.join()
	}
	if busy {
		imgui.EndDisabled()
	}
	if d.err != "" {
		keyUpMultiText(d.err, w, keyUpBad)
	} else {
		keyUpMultiText("An address works on the same network, or over a private one such as Tailscale.", w, lobbyGrey)
	}
	imgui.Dummy(imgui.Vec2{Y: 8 * u})
	d.drawInitials(u)
	imgui.Dummy(imgui.Vec2{Y: 4 * u})
	d.drawSettings(u, w, false)
}

// join goes to the game at the code or the address that was filled in.
func (d *keyUpMultiplayerDialog) join() {
	d.err = ""
	where, code := strings.TrimSpace(d.where), ""
	if server.KeyUpCodeParse(where) != "" {
		code = where
	} else {
		d.config.KeyUpJoinAddress, d.config.KeyUpJoinPort = where, server.KeyUpDefaultPort
		if h, p, ok := strings.Cut(where, ":"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 && n < 65536 {
				d.config.KeyUpJoinAddress, d.config.KeyUpJoinPort = strings.TrimSpace(h), n
			}
		}
	}
	d.joining = d.mgr.KeyUpJoin(d.config.KeyUpRelay, code, d.config.KeyUpJoinAddress,
		util.Select(d.config.KeyUpJoinPort > 0, d.config.KeyUpJoinPort, server.KeyUpDefaultPort), d.config.ControllerInitials, d.lg)
}

// drawSettings are the things that most people never touch.
func (d *keyUpMultiplayerDialog) drawSettings(u, w float32, host bool) {
	imgui.PushStyleColorVec4(imgui.ColText, lobbyGrey)
	gui.PushFont(keyUpFont(15))
	open := util.Select(d.settings, gui.Icons.CaretDown, gui.Icons.CaretRight)
	if imgui.SelectableBoolV(open+"  Connection settings", false, imgui.SelectableFlagsNoAutoClosePopups, imgui.Vec2{X: 190 * u}) {
		d.settings = !d.settings
	}
	gui.PopFont()
	imgui.PopStyleColor()
	if !d.settings {
		return
	}
	if host {
		imgui.AlignTextToFramePadding()
		imgui.TextColored(lobbySoft, "Port")
		imgui.SameLineV(90*u, 0)
		imgui.SetNextItemWidth(110 * u)
		imgui.InputTextWithHint("##hostport", strconv.Itoa(server.KeyUpDefaultPort), &d.hostPort, imgui.InputTextFlagsCharsDecimal, nil)
	}
	imgui.AlignTextToFramePadding()
	imgui.TextColored(lobbySoft, "Relay")
	imgui.SameLineV(90*u, 0)
	imgui.SetNextItemWidth(260 * u)
	imgui.InputTextWithHint("##mprelay", "none: address:port", &d.config.KeyUpRelay, 0, nil)
	keyUpMultiText("Codes need a KeyUp relay. Without one, use the address.", w, lobbyGrey)
}

func keyUpInitialsInput(id string, v *string) {
	imgui.InputTextWithHint(id, "XX", v, imgui.InputTextFlagsCharsUppercase|imgui.InputTextFlagsCallbackCharFilter|imgui.InputTextFlagsCallbackEdit,
		func(input imgui.InputTextCallbackData) int {
			if input.EventFlag()&imgui.InputTextFlagsCallbackCharFilter != 0 {
				if ch := input.EventChar(); ch < 'A' || ch > 'Z' {
					return 1
				}
			}
			if input.EventFlag()&imgui.InputTextFlagsCallbackEdit != 0 && input.BufTextLen() > 2 {
				input.DeleteChars(2, input.BufTextLen()-2)
			}
			return 0
		})
}

// uiShowScenarioDialog opens New simulation for a game with friends.
func uiShowScenarioDialog(mgr *client.ConnectionManager, config *Config, p platform.Platform, lg *log.Logger) {
	uiShowModalDialog(gui.NewModalDialog(&ScenarioSelectionModalClient{mgr: mgr, lg: lg, allowCancel: true, platform: p, config: config}, p), false)
}

// keyUpNeedsLobby reports whether New simulation goes to the lobby: with
// friends, and for TRACON and tower together, where one picks what to work.
func keyUpNeedsLobby(c *NewSimConfiguration) bool {
	return keyUpMulti.hosting || keyUpKindOf(keyUpNewSimKey(c)) == keyUpKindBoth
}

// keyUpOpenLobby goes from New simulation to the lobby.
func (c *NewSimConfiguration) keyUpOpenLobby(config *Config) error {
	if err := c.keyUpPrepare(config); err != nil {
		return err
	}
	_, err := c.mgr.KeyUpHost(server.LobbyCreateArgs{Sim: c.NewSimRequest, Subtitle: keyUpLobbySubtitle(c), Initials: config.ControllerInitials,
		Share: keyUpMulti.hosting, Port: config.KeyUpHostPort, Relay: config.KeyUpRelay}, c.lg)
	if err != nil {
		return err
	}
	keyUpLobbyReset()
	*c.defaultFacility = c.Facility
	return nil
}

func keyUpLobbySubtitle(c *NewSimConfiguration) string {
	key := keyUpNewSimKey(c)
	kind := keyUpKindOf(key)
	s := keyUpBestLabel(keyUpTrafficPreset(key), keyUpLevels[max(0, min(keyUpTrafficLevel(key), len(keyUpLevels)-1))], c.Facility,
		keyUpTrafficTotal(&c.ScenarioSpec.LaunchConfig, c.Facility, key))
	switch kind {
	case keyUpKindBoth:
		return s + ". Center is the computer."
	case keyUpKindCab:
		return s + ". Departure is the computer."
	}
	return s + ". Tower and Center are the computer."
}

func keyUpLobbyReset() {
	m := &keyUpMulti
	hosting := m.hosting
	*m = keyUpMultiState{hosting: hosting, alt: 1}
}

///////////////////////////////////////////////////////////////////////////
// The lobby

// lobbyScreen draws the lobby on a screen of 1440 by 900, scaled.
type lobbyScreen struct {
	dl     *imgui.DrawList
	o      imgui.Vec2
	s      float32
	w, h   float32 // the size in the units of the design
	mouse  imgui.Vec2
	n      int
	frozen bool // a dialog is over it
}

func (u *lobbyScreen) pt(x, y float32) imgui.Vec2 {
	return imgui.Vec2{X: u.o.X + x*u.s, Y: u.o.Y + y*u.s}
}

func (u *lobbyScreen) rect(x, y, w, h float32, fill, edge imgui.Vec4, r, ew float32) {
	if fill.W > 0 {
		u.dl.AddRectFilledV(u.pt(x, y), u.pt(x+w, y+h), keyUpU32(fill), r*u.s, 0)
	}
	if edge.W > 0 {
		u.dl.AddRectV(u.pt(x, y), u.pt(x+w, y+h), keyUpU32(edge), r*u.s, 0, max(ew*u.s, 1))
	}
}

// text has its middle at y; it returns its width.
func (u *lobbyScreen) text(x, y, px float32, bold bool, c imgui.Vec4, s string, anchor float32) float32 {
	return lobbyText(u.dl, u.pt(x, y), px*u.s, bold, keyUpU32(c), s, anchor) / u.s
}

// hit makes a part of the screen something to click.
func (u *lobbyScreen) hit(x, y, w, h float32) (hovered, clicked bool) {
	u.n++
	imgui.SetCursorScreenPos(u.pt(x, y))
	clicked = imgui.InvisibleButton("##lobby"+strconv.Itoa(u.n), imgui.Vec2{X: w * u.s, Y: h * u.s})
	hovered = imgui.IsItemHovered()
	if hovered {
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	return hovered && !u.frozen, clicked && !u.frozen
}

type lobbyStyle int

const (
	lobbyPlain lobbyStyle = iota
	lobbyMain
	lobbyDanger
	lobbyOff
	lobbyOn
)

func (u *lobbyScreen) button(x, y, w, h, px float32, label string, st lobbyStyle) bool {
	fill, edge, ink := imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.05}, imgui.Vec4{X: 0.29, Y: 0.333, Z: 0.365, W: 1}, keyUpText
	hov, click := false, false
	if st != lobbyOff {
		hov, click = u.hit(x, y, w, h)
	}
	switch st {
	case lobbyMain:
		fill, edge, ink = lobbyBlue, imgui.Vec4{}, lobbyWhite
		if hov {
			fill.X, fill.Y, fill.Z = fill.X*1.12, fill.Y*1.12, min(1, fill.Z*1.1)
		}
	case lobbyDanger:
		fill, edge, ink = imgui.Vec4{X: 0.118, Y: 0.071, Z: 0.067, W: 0.94}, imgui.Vec4{X: 0.353, Y: 0.227, Z: 0.212, W: 1}, lobbyRed
		if hov {
			fill = imgui.Vec4{X: 0.22, Y: 0.12, Z: 0.11, W: 1}
		}
	case lobbyOff:
		fill, edge, ink = imgui.Vec4{X: 0.125, Y: 0.153, Z: 0.176, W: 1}, imgui.Vec4{}, imgui.Vec4{X: 0.553, Y: 0.592, Z: 0.624, W: 1}
	case lobbyOn:
		fill, edge, ink = lobbyWhite, lobbyWhite, lobbyInk
	default:
		if hov {
			fill.W = 0.14
		}
	}
	u.rect(x, y, w, h, fill, edge, 6, 1)
	u.text(x+w/2, y+h/2, px, st == lobbyMain || st == lobbyOff || st == lobbyOn, ink, label, 0.5)
	return click
}

// initials draws a player's square.
func (u *lobbyScreen) initials(x, y, size, px float32, c imgui.Vec4, s string) {
	u.rect(x, y, size, size, c, imgui.Vec4{}, 4, 0)
	u.text(x+size/2, y+size/2, px, true, lobbyInk, s, 0.5)
}

// segments draws a choice of a few; it returns what was clicked, or -1.
func (u *lobbyScreen) segments(x, y, w, h, px float32, on int, color imgui.Vec4, labels ...string) int {
	click := -1
	u.rect(x, y, w*float32(len(labels)), h, lobbyPanel, imgui.Vec4{X: 0.2, Y: 0.235, Z: 0.263, W: 1}, 6, 1)
	for i, l := range labels {
		_, c := u.hit(x+float32(i)*w, y, w, h)
		ink := imgui.Vec4{X: 0.663, Y: 0.702, Z: 0.729, W: 1}
		if i == on {
			u.rect(x+float32(i)*w, y, w, h, color, imgui.Vec4{}, 6, 0)
			ink = lobbyInk
		}
		u.text(x+(float32(i)+0.5)*w, y+h/2, px, true, ink, l, 0.5)
		if c {
			click = i
		}
	}
	return click
}

func keyUpPositionTitle(p server.LobbyPosition) string {
	n := keyUpPositionNames[p.Callsign]
	if n == "" {
		return p.Callsign
	}
	return strings.Replace(strings.TrimSuffix(n, " 9/27"), " Radar", "", 1) + util.Select(strings.HasSuffix(n, " 9/27"), " 9/27", "")
}

func lobbyList(ps []sim.TCP) string {
	s := util.MapSlice(ps, func(p sim.TCP) string { return string(p) })
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// keyUpDrawLobby draws the lobby: before the start in place of the home
// screen, or over a running sim. It reports whether it is there.
func keyUpDrawLobby(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform, lg *log.Logger) bool {
	m := &keyUpMulti
	l := mgr.KeyUpLobby()
	if l == nil {
		m.open = false
		return false
	}
	inSim := c != nil && c.Connected()
	st, gone := l.Get()
	if !inSim && gone != "" {
		mgr.KeyUpLeaveLobby()
		mgr.KeyUpEnded = gone
		return false
	}
	me := st.Me()
	if me == nil {
		return false
	}

	// The sim runs: everybody who was ready goes in.
	if !inSim && st.Started && !me.InSim && (len(me.Positions) > 0 || me.Observer) && !m.started {
		m.started = true
		if err := mgr.KeyUpEnterSim(config.ControllerInitials, lg); err != nil {
			m.err = err.Error()
		}
		m.open = false
		return true
	}
	if inSim && !m.open {
		return false
	}

	vp := imgui.MainViewport()
	pos, size := vp.Pos(), vp.Size()
	keyUpPanel("##keyuplobby", pos, size, imgui.Vec4{W: 1})
	defer keyUpEndPanel()
	if inSim {
		imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	}
	s := min(size.X/1440, size.Y/900)
	u := &lobbyScreen{dl: imgui.WindowDrawList(), o: pos, s: s, w: size.X / s, h: size.Y / s, mouse: imgui.MousePos(), frozen: hasActiveModalDialogs() || ui.showSettings}

	both := false
	for _, q := range st.Order {
		both = both || q.Group != st.Order[0].Group
	}
	tracon := slices.ContainsFunc(st.Order, func(q server.LobbyPosition) bool { return q.Group == "TRACON" })
	cab := slices.ContainsFunc(st.Order, func(q server.LobbyPosition) bool { return q.Group != "TRACON" })
	if !tracon {
		m.view = 1
	} else if !cab {
		m.view = 0
	}

	// What the mouse does with a position, and how it looks.
	running := st.Started
	if !me.Observer || !inSim {
		m.control = false
	}
	watching := me.Observer && !m.control
	along := func(id sim.TCP) []sim.TCP { // what one gets along with it
		var out []sim.TCP
		q, _ := st.Position(id)
		for _, t := range st.Tree.Under(id) {
			g, _ := st.Position(t)
			if st.Owner(t) == nil && (!st.IsComputer(t) || g.Group == q.Group) {
				out = append(out, t)
			}
		}
		return out
	}
	hover := m.hover
	litSet := map[sim.TCP]bool{}
	if hover != "" {
		litSet[hover] = true
		if st.Owner(hover) == nil && !watching && !running {
			for _, t := range along(hover) {
				litSet[t] = true
			}
		}
	}
	look := func(id sim.TCP) (lobbyLook, bool) {
		if _, ok := st.Position(id); !ok {
			return lobbyLook{}, false
		}
		o := st.Owner(id)
		lk := lobbyLook{color: lobbyFree, lit: litSet[id], by: "Take"}
		switch {
		case watching && o != nil:
			lk.color, lk.by, lk.taken = keyUpPlayerColor(o.ID), o.Initials, true
			lk.mine = me.Watch == id
		case o != nil && o.ID == me.ID:
			lk.color, lk.by, lk.mine = keyUpPlayerColor(o.ID), "You", true
		case o != nil:
			lk.color, lk.by, lk.taken = keyUpPlayerColor(o.ID), o.Initials, true
		case st.IsComputer(id):
			lk.color, lk.by = lobbyMachin, "PC"
			lk.taken = running
		}
		return lk, true
	}
	click := func(id sim.TCP) {
		q, _ := st.Position(id)
		m.view = util.Select(q.Group == "TRACON", 0, 1)
		o := st.Owner(id)
		switch {
		case watching:
			l.Act("observe", id, 0)
		case o == nil:
			if !running {
				l.Act("take", id, 0)
			}
		case o.ID == me.ID:
			if !running {
				l.Act("give", id, 0)
			}
		default:
			m.ask = util.Select(m.ask == id, sim.TCP(""), id)
		}
	}
	next := sim.TCP("")

	// The map.
	target := float32(m.view)
	keyUpAnimate(&m.zoom, target, 0.45)
	e := m.zoom * m.zoom * (3 - 2*m.zoom)
	cx, cy := u.w-400+util.Select(both, float32(12), 0), u.h/2+8
	if lm := lobbyMapFor(st.Scenario); tracon && e < 1 && lm != nil {
		r := util.Select(lm.Radius > 0, lm.Radius, 41)
		v := &lobbyView{dl: u.dl, c: u.pt(cx, cy), s: 356 / r * s * (1 + e*6), flip: 1, alpha: 1 - min(e*1.6, 1), ui: s}
		// A position that has no airspace at this altitude shows at 3,000 while
		// the mouse is on it in the list.
		alt := m.alt
		if hover != "" && !lm.has(hover, alt) && lm.has(hover, 0) {
			alt = 0
		}
		if id := lm.drawTRACON(v, alt, u.mouse, !u.frozen && m.view == 0, look); id != "" {
			next = id
		}
		if cab && m.view == 0 {
			// Where the cab is.
			x, y := cx, cy-34
			if _, c := u.hit(x-28, y-13, 56, 26); c {
				m.view = 1
			}
			u.rect(x-28, y-13, 56, 26, imgui.Vec4{X: 0.9, Y: 0.914, Z: 0.925, W: v.alpha}, imgui.Vec4{W: v.alpha}, 13, 3)
			u.text(x, y, 14.5, true, lobbyInk, strings.TrimPrefix(string(sim.KeyUpMainAirport(st.Facility)), "K"), 0.5)
		}
		if len(lm.Regions) == 0 {
			u.text(cx, cy+24, 15, false, lobbyGrey, "No sectors drawn for this flow yet: pick in the list", 0.5)
		}
	}
	if cab && e > 0 {
		if cm := keyUpLobbyCabMaps(sim.KeyUpMainAirport(st.Facility)); cm != nil {
			lo, hi := sim.FeetPt{1e9, 1e9}, sim.FeetPt{-1e9, -1e9}
			for _, r := range cm.sf.Runways {
				for _, end := range r.Ends {
					for k := range 2 {
						lo[k], hi[k] = min(lo[k], end.P[k]), max(hi[k], end.P[k])
					}
				}
			}
			scale := min(560/(hi[0]-lo[0]), 690/(hi[1]-lo[1]+2200)) * s
			v := &lobbyView{dl: u.dl, c: u.pt(cx, cy+12), s: scale * (0.12 + 0.88*e), flip: -1, alpha: max(0, e*1.6-0.6), ui: s,
				off: [2]float32{(lo[0] + hi[0]) / 2, (lo[1]+hi[1])/2 + 1100}}
			if id := drawLobbyCab(v, st.Facility, cm, u.mouse, !u.frozen && m.view == 1, &st, look); id != "" {
				next = id
			}
		}
	}
	if next != "" {
		// On the map (and not on something that lies over it).
		if u.mouse.X > u.pt(680, 0).X && !imgui.IsAnyItemHovered() {
			imgui.SetMouseCursor(imgui.MouseCursorHand)
			if imgui.IsMouseClickedBool(imgui.MouseButtonLeft) {
				click(next)
			}
		} else {
			next = ""
		}
	}

	// The left side.
	W := util.Select(both && tracon && cab, float32(604), 560)
	x, y := float32(56), util.Select(len(st.Players) <= 4, float32(44), 34)
	titlePx := float32(60)
	for titlePx > 30 && u.width(titlePx, st.Scenario) > W+40 {
		titlePx -= 3
	}
	u.text(x-2, y+28, titlePx, true, lobbyWhite, st.Scenario, 0)
	u.text(x, y+74, 18, false, lobbySoft, st.Subtitle, 0)
	y += 104

	// Me.
	mc := keyUpPlayerColor(me.ID)
	u.rect(x, y, W, 110, lobbyPanel, mc, 10, 2)
	u.initials(x+16, y+14, 40, 18, mc, me.Initials)
	title, freq := "You", ""
	if me.Observer {
		freq = "Watching " + string(me.Watch)
	} else if len(me.Positions) > 0 {
		q, _ := st.Position(me.Positions[0])
		title, freq = "You are "+string(me.Positions[0]), q.Freq
	}
	tw := u.text(x+68, y+34, 22, true, lobbyWhite, title, 0)
	u.text(x+68+tw+12, y+35, 16, false, lobbySoft, freq, 0)
	if k := u.segments(x+W-16-168, y+15, 84, 37, 15, util.Select(watching, 1, 0), mc, "Control", "Observe"); k == 1 && !watching {
		if m.control = false; !me.Observer {
			l.Act("observe", "", 0)
		}
	} else if k == 0 && watching {
		if inSim {
			m.control = true
		} else {
			l.Act("control", "", 0)
		}
	}
	if me.Observer && !watching {
		u.text(x+16, y+80, 16, false, keyUpText, "Pick the positions you want to ask for", 0)
	} else if watching {
		u.text(x+16, y+80, 16, false, keyUpText, "Pick what you want to watch, in the list or on the map", 0)
	} else if len(me.Positions) == 0 {
		u.text(x+16, y+80, 16, false, keyUpText, util.Select(running, "Every position has somebody: request one, or observe", "Pick a position in the list, or a sector on the map"), 0)
	} else {
		cxp := x + 16
		for i, id := range me.Positions {
			w := util.Select(i == 0, float32(50), 42)
			// Up to the button, with room for the "+3" of what doesn't fit.
			if left := len(me.Positions) - i; cxp+w > x+W-util.Select(left > 1, float32(164), 126) {
				u.text(cxp+4, y+80, 16, false, lobbySoft, fmt.Sprintf("+%d", len(me.Positions)-i), 0)
				break
			}
			if i == 0 {
				u.rect(cxp, y+64, w, 32, mc, mc, 4, 1.5)
			} else {
				u.rect(cxp, y+64, w, 32, imgui.Vec4{}, mc, 4, 1.5)
			}
			u.text(cxp+w/2, y+80, 17, true, util2(i == 0, lobbyInk, mc), string(id), 0.5)
			cxp += w + 6
		}
		if len(me.Positions) > 1 && !running {
			if u.button(x+W-16-102, y+64, 102, 32, 14, "Give all back", lobbyPlain) {
				l.Act("giveall", "", 0)
			}
		}
	}
	y += 110 + 18

	// The others.
	others := util.FilterSlice(st.Players, func(q server.LobbyPlayer) bool { return q.ID != me.ID })
	if len(others) > 0 {
		cols := min(max(len(others), 2), 4)
		oh := util.Select(len(others) <= 3, float32(54), 44)
		w := (W - 8*float32(cols-1)) / float32(cols)
		for i, q := range others {
			ox, oy := x+float32(i%cols)*(w+8), y+float32(i/cols)*(oh+8)
			u.rect(ox, oy, w, oh, lobbyPanel, lobbyEdge, 10, 1)
			u.initials(ox+10, oy+oh/2-16, 32, 15, keyUpPlayerColor(q.ID), q.Initials)
			line, more := "Choosing", ""
			if q.Observer {
				line = "Watches " + string(q.Watch)
			} else if len(q.Positions) > 0 {
				line = string(q.Positions[0])
				more = strings.Join(util.MapSlice(q.Positions[1:], func(t sim.TCP) string { return string(t) }), " ")
			}
			lw := u.text(ox+52, oy+oh/2, 15, true, lobbyWhite, line, 0)
			for more != "" && u.width(15, more) > w-62-lw {
				k := strings.LastIndex(more, " ")
				if k < 0 {
					more = ""
					break
				}
				more = more[:k]
			}
			u.text(ox+52+lw+9, oy+oh/2, 15, false, lobbyGrey, more, 0)
		}
		y += float32((len(others)+cols-1)/cols)*(oh+8) - 8 + 18
	}

	// The list.
	row := func(q server.LobbyPosition, x, y, w, h float32, narrow bool) {
		lk, _ := look(q.ID)
		hov, c := u.hit(x, y, w, h)
		if hov {
			next = q.ID
		}
		o := st.Owner(q.ID)
		mine := o != nil && o.ID == me.ID && !watching
		watch := watching && me.Watch == q.ID
		if mine || watch {
			u.rect(x, y, w, h, keyUpAlpha(mc, util.Select(lk.lit, float32(0.25), 0.12)), imgui.Vec4{}, 0, 0)
			u.rect(x, y, 5, h, mc, imgui.Vec4{}, 0, 0)
		} else if lk.lit {
			u.rect(x, y, w, h, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}, imgui.Vec4{}, 0, 0)
		}
		u.dl.AddLine(u.pt(x, y+h), u.pt(x+w, y+h), keyUpU32(imgui.Vec4{X: 0.118, Y: 0.145, Z: 0.165, W: 1}))
		ix := x + 18 + float32(q.Depth)*util.Select(narrow, float32(13), 24)
		if q.Depth > 0 && !narrow {
			g := keyUpU32(imgui.Vec4{X: 0.231, Y: 0.271, Z: 0.302, W: 1})
			u.dl.AddLineV(u.pt(ix-12, y+h/2-12), u.pt(ix-12, y+h/2), g, 2*u.s)
			u.dl.AddLineV(u.pt(ix-12, y+h/2), u.pt(ix-4, y+h/2), g, 2*u.s)
		}
		bg, ink := imgui.Vec4{X: 0.157, Y: 0.192, Z: 0.227, W: 1}, lobbyFree
		if o != nil {
			bg, ink = keyUpPlayerColor(o.ID), lobbyInk
		} else if st.IsComputer(q.ID) {
			bg, ink = lobbyMachin, lobbyInk
		}
		u.rect(ix, y+h/2-15, 38, 30, bg, imgui.Vec4{}, 4, 0)
		u.text(ix+19, y+h/2, 16, true, ink, string(q.ID), 0.5)
		u.text(ix+50, y+h/2, util.Select(narrow, float32(16), 17), mine, util2(mine, lobbyWhite, imgui.Vec4{X: 0.788, Y: 0.816, Z: 0.835, W: 1}), keyUpPositionTitle(q), 0)
		// What a click does.
		bw := util.Select(narrow, float32(80), 84)
		bx := x + w - bw - util.Select(narrow, float32(10), 16)
		label := "Take"
		fill, edge, lc := imgui.Vec4{X: 0.165, Y: 0.2, Z: 0.227, W: 1}, imgui.Vec4{X: 0.42, Y: 0.471, Z: 0.506, W: 1}, lobbyWhite
		asked := slices.ContainsFunc(st.Requests, func(r server.LobbyRequest) bool { return r.From == me.ID && slices.Contains(r.Positions, q.ID) })
		switch {
		case watching:
			label = util.Select(watch, "Watching", "Watch")
			if watch {
				fill, edge, lc = mc, mc, lobbyInk
			}
		case mine:
			label = util.Select(hov && !running, "Give back", "You")
			if !(hov && !running) {
				fill, edge, lc = mc, mc, lobbyInk
			}
		case o != nil:
			label = util.Select(asked, "Asked", util.Select(narrow && !hov, o.Initials, "Request"))
			fill, edge, lc = imgui.Vec4{}, imgui.Vec4{X: 0.239, Y: 0.278, Z: 0.31, W: 1}, imgui.Vec4{X: 0.682, Y: 0.718, Z: 0.741, W: 1}
			if narrow && !hov && !asked {
				edge, lc = imgui.Vec4{}, keyUpPlayerColor(o.ID)
			}
			if hov {
				edge, lc = lobbyWhite, lobbyWhite
			}
			if !narrow {
				u.text(bx-12, y+h/2, 15, true, keyUpPlayerColor(o.ID), o.Initials, 1)
			}
		case st.IsComputer(q.ID):
			label = util.Select(hov && !running, "Take", "Computer")
			if !(hov && !running) {
				fill, edge, lc = imgui.Vec4{}, imgui.Vec4{}, lobbyGrey
			}
		case hov:
			fill, edge, lc = lobbyWhite, lobbyWhite, lobbyInk
		}
		u.rect(bx, y+h/2-15, bw, 30, fill, edge, 4, 1.5)
		u.text(bx+bw/2, y+h/2, 15, true, lc, label, 0.5)
		if c && o != nil && !mine && !watching && !asked && u.mouse.X >= u.pt(bx, y).X {
			l.Act("request", q.ID, 0)
		} else if c {
			click(q.ID)
		}
	}
	// A heading, with the computer at the right.
	head := func(name string, x, y, w float32) {
		view := util.Select(name == "TRACON", 0, 1)
		hov, c := u.hit(x, y, w-104, 38)
		if c && tracon && cab {
			m.view = view
		}
		on := m.view == view
		u.rect(x, y, w, 38, imgui.Vec4{X: 0.102, Y: 0.125, Z: 0.145, W: 1}, imgui.Vec4{}, 0, 0)
		if tracon && cab && on {
			u.rect(x, y+36, w, 2, keyUpText, imgui.Vec4{}, 0, 0)
		}
		u.text(x+14, y+19, 16, true, util2(on || hov, lobbyWhite, lobbyGrey), name, 0)
		free, all := 0, 0
		for _, q := range st.Order {
			if q.Group == name {
				all++
				if st.Owner(q.ID) == nil {
					free++
				}
			}
		}
		pc := slices.Contains(st.Computer, name)
		switch {
		case me.Host && !running && (pc || free == all):
			if u.button(x+w-98, y+5, 90, 28, 14, "Computer", util.Select(pc, lobbyOn, lobbyPlain)) {
				l.Act("computer", sim.TCP(name), 0)
			}
		case pc:
			u.text(x+w-12, y+19, 14, false, lobbyGrey, "Computer", 1)
		case free > 0:
			u.text(x+w-12, y+19, 14, false, lobbyGrey, fmt.Sprintf("%d free", free), 1)
		}
	}
	bottom := u.h - util.Select(st.Shared && me.Host, float32(130), 40)
	switch {
	case tracon && cab:
		colW := W / 2
		left, right := 0, 0
		for _, q := range st.Order {
			if q.Group == "TRACON" {
				left++
			} else {
				right++
			}
		}
		rh := min(42, (bottom-y-76)/float32(max(left+1, right)))
		H := max(38+float32(left)*rh, 76+float32(right)*rh)
		u.rect(x, y, W, H, lobbyPanel, imgui.Vec4{}, 10, 1)
		ly, ry := y, y
		last := ""
		for _, q := range st.Order {
			cx, yy := x, &ly
			if q.Group != "TRACON" {
				cx, yy = x+colW, &ry
			}
			if q.Group != last {
				head(q.Group, cx, *yy, colW)
				*yy += 38
				last = q.Group
			}
			row(q, cx, *yy, colW, rh, true)
			*yy += rh
		}
		u.dl.AddLine(u.pt(x+colW, y), u.pt(x+colW, y+H), keyUpU32(lobbyEdge))
		u.rect(x, y, W, H, imgui.Vec4{}, lobbyEdge, 10, 1)
	default:
		heads := float32(0)
		if both {
			heads = 76
		}
		rh := min(47, (bottom-y-heads)/float32(len(st.Order)))
		H := rh*float32(len(st.Order)) + heads
		u.rect(x, y, W, H, lobbyPanel, imgui.Vec4{}, 10, 1)
		yy, last := y, ""
		for _, q := range st.Order {
			if both && q.Group != last {
				head(q.Group, x, yy, W)
				yy += 38
				last = q.Group
			}
			row(q, x, yy, W, rh, false)
			yy += rh
		}
		u.rect(x, y, W, H, imgui.Vec4{}, lobbyEdge, 10, 1)
	}

	// How friends get in.
	if st.Shared && me.Host {
		by := u.h - 92
		if st.HostError != "" && st.Code == "" {
			u.text(x, by-26, 14, false, keyUpWarn, st.HostError, 0)
		}
		if st.Code != "" {
			u.text(x, by, 16, false, lobbyGrey, "Friends join with code", 0)
			u.text(x+170, by, 24, true, lobbyWhite, st.Code, 0)
			if u.button(x+366, by-16, 62, 32, 14, "Copy", lobbyPlain) {
				imgui.SetClipboardText(st.Code)
				m.copied = time.Now()
			}
		}
		if st.Port > 0 {
			addr := "no network"
			if len(st.Addresses) > 0 {
				addr = st.Addresses[0]
			}
			u.text(x, by+40, 16, false, lobbyGrey, util.Select(st.Code != "", "or with address", "Friends join with address"), 0)
			ax := x + util.Select(st.Code != "", float32(170), 196)
			t := fmt.Sprintf("%s, port %d", addr, st.Port)
			aw := u.text(ax, by+40, 18, false, keyUpText, t, 0)
			bx := max(x+366, ax+aw+16)
			if u.button(bx, by+24, 62, 32, 14, "Copy", lobbyPlain) {
				imgui.SetClipboardText(fmt.Sprintf("%s:%d", addr, st.Port))
				m.copied = time.Now()
			}
			if len(st.Addresses) > 1 {
				u.text(x, by+68, 13, false, lobbyGrey, "This computer is also "+strings.Join(st.Addresses[1:min(len(st.Addresses), 4)], " and "), 0)
			}
		}
		if time.Since(m.copied) < 2*time.Second {
			u.text(x+520, by+40, 15, false, lobbySoft, "Copied", 0)
		}
	}

	// Top right: which map, and at which altitude.
	tr := u.w - 48
	ty := float32(48)
	if tracon && cab {
		if k := u.segments(tr-236, 40, 118, 50, 18, m.view, imgui.Vec4{X: 0.902, Y: 0.914, Z: 0.925, W: 1}, "TRACON", "Cab"); k >= 0 {
			m.view = k
		}
		ty = 104
	}
	if lm := lobbyMapFor(st.Scenario); m.view == 0 && lm != nil && len(lm.Regions) > 0 {
		w := util.Select(cab, float32(68), 80)
		if k := u.segments(tr-3*w, ty, w, util.Select(cab, float32(36), 44), util.Select(cab, float32(14), 15), m.alt, imgui.Vec4{X: 0.902, Y: 0.914, Z: 0.925, W: 1}, "3,000", "7,000", "12,000"); k >= 0 {
			m.alt = k
		}
		if !cab {
			u.text(tr-3*w-14, ty+22, 15, false, lobbyGrey, "Sectors at", 1)
		}
	}

	// What goes on: a request, or what a click would do.
	keyUpDrawRequests(u, l, &st, me, x+W+30, 40, look)
	if t := l.Error(); t != "" {
		u.text(x+W+32, 24, 17, false, keyUpWarn, t, 0)
	} else if m.err != "" {
		u.text(x+W+32, 24, 17, false, keyUpWarn, m.err, 0)
	}

	// Bottom right.
	free := st.Free()
	by := u.h - 92
	switch {
	case inSim:
		if u.button(u.w-48-200, by, 200, 52, 17, "Back to the scope", lobbyMain) {
			m.open = false
		}
	case running:
		ok := len(me.Positions) > 0 || me.Observer
		u.text(u.w-48, by-26, 15, false, lobbySoft, util.Select(ok, "The simulation is running", "Request a position, or observe"), 1)
		if u.button(u.w-48-166, by, 166, 52, 17, "Enter", util.Select(ok, lobbyMain, lobbyOff)) {
			m.started = false
		}
		if u.button(u.w-48-166-12-94, by, 94, 52, 16, "Leave", lobbyDanger) {
			mgr.KeyUpLeaveLobby()
		}
	default:
		say := "Every position is taken"
		if free == len(st.Order) {
			say = "Nobody has a position yet"
		} else if free > 0 {
			say = fmt.Sprintf("%d %s still free", free, util.Select(free > 1, "positions", "position"))
		}
		if !me.Host && free == 0 {
			say = "Waiting for the host to start"
		}
		u.text(u.w-48, by-26, 15, false, lobbySoft, say, 1)
		lx := u.w - 48 - 94
		if me.Host {
			can := free == 0 && len(config.ControllerInitials) == 2
			label := util.Select(l.Busy() && can, "Starting", "Start")
			if u.button(u.w-48-126, by, 126, 52, 17, label, util.Select(can, lobbyMain, lobbyOff)) {
				l.Start()
			}
			lx -= 126 + 12
		}
		if u.button(lx, by, 94, 52, 16, "Leave", lobbyDanger) {
			mgr.KeyUpLeaveLobby()
			keyUpMulti.hosting = false
		}
	}
	m.hover = next
	if inSim && imgui.IsKeyPressedBoolV(imgui.KeyEscape, false) {
		m.open = false
	}
	return true
}

func (u *lobbyScreen) width(px float32, s string) float32 {
	gui.PushFont(gui.KeyUpPixelFont(gui.Fonts.RobotoBold, max(int(px*u.s+0.5), 8)))
	defer gui.PopFont()
	return imgui.CalcTextSize(s).X / u.s
}

var keyUpLobbyMaps = map[av.ICAOAirportCode]*cabMaps{}

func keyUpLobbyCabMaps(airport av.ICAOAirportCode) *cabMaps {
	if m, ok := keyUpLobbyMaps[airport]; ok {
		return m
	}
	var m *cabMaps
	if sf := sim.LoadSurface(airport); sf != nil {
		m = makeCabMaps(sf)
	}
	keyUpLobbyMaps[airport] = m
	return m
}

// keyUpDrawRequests draws the box about a position somebody asks for, or
// that one wants to ask for.
func keyUpDrawRequests(u *lobbyScreen, l *client.Lobby, st *server.LobbyState, me *server.LobbyPlayer, x, y float32, look func(sim.TCP) (lobbyLook, bool)) bool {
	m := &keyUpMulti
	box := func(color imgui.Vec4, ini, text, yes, no string) (bool, bool) {
		u.rect(x, y, 392, 112, imgui.Vec4{X: 0.063, Y: 0.075, Z: 0.086, W: 0.98}, color, 10, 2)
		u.initials(x+16, y+14, 38, 16, color, ini)
		u.text(x+66, y+33, 18, false, lobbyWhite, text, 0)
		a, b := false, false
		bx := x + 16
		if yes != "" {
			a = u.button(bx, y+62, 112, 38, 15, yes, lobbyMain)
			bx += 120
		}
		b = u.button(bx, y+62, 112, 38, 15, no, lobbyPlain)
		return a, b
	}
	for _, r := range st.Requests {
		if r.To != me.ID {
			continue
		}
		for i := range st.Players {
			if f := st.Players[i]; f.ID == r.From {
				yes, no := box(keyUpPlayerColor(f.ID), f.Initials, f.Initials+" asks for "+lobbyList(r.Positions), "Give", "Keep")
				if yes {
					l.Act("yes", "", f.ID)
				} else if no {
					l.Act("no", "", f.ID)
				}
				return true
			}
		}
	}
	for _, r := range st.Requests {
		if r.From != me.ID {
			continue
		}
		for i := range st.Players {
			if t := st.Players[i]; t.ID == r.To {
				if _, no := box(keyUpPlayerColor(t.ID), t.Initials, "Asked "+t.Initials+" for "+lobbyList(r.Positions), "", "Cancel"); no {
					l.Act("cancel", "", t.ID)
				}
				y += 124
			}
		}
	}
	if m.ask != "" {
		o := st.Owner(m.ask)
		asked := slices.ContainsFunc(st.Requests, func(r server.LobbyRequest) bool { return r.From == me.ID && slices.Contains(r.Positions, m.ask) })
		if o == nil || o.ID == me.ID || asked {
			m.ask = ""
			return true
		}
		yes, no := box(keyUpPlayerColor(o.ID), o.Initials, string(m.ask)+" is taken by "+o.Initials, "Request", "Close")
		if yes {
			l.Act("request", m.ask, 0)
			m.ask = ""
		} else if no {
			m.ask = ""
		}
		return true
	}
	return false
}

///////////////////////////////////////////////////////////////////////////
// In a game

// keyUpGuest reports whether one is in somebody else's game, where the
// clock is the host's.
func keyUpGuest(mgr *client.ConnectionManager) bool {
	l := mgr.KeyUpLobby()
	return l != nil && !l.Host()
}

// keyUpShared reports whether the game is one with friends.
func keyUpShared(mgr *client.ConnectionManager) bool {
	l := mgr.KeyUpLobby()
	if l == nil {
		return false
	}
	st, _ := l.Get()
	return st.Shared
}

// keyUpDrawMulti draws what shows over the scope in a game with friends.
func keyUpDrawMulti(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform, lg *log.Logger) {
	m := &keyUpMulti
	l := mgr.KeyUpLobby()
	if l == nil || c == nil || !c.Connected() {
		m.menu = false
		return
	}
	st, _ := l.Get()
	me := st.Me()
	if me == nil || !st.Started {
		return
	}
	for _, n := range l.Notices() {
		if n.Kind == "join" && !me.Host {
			continue
		}
		keep := util.Select(n.Kind == "yours" || n.Kind == "pause", 90*time.Second, 9*time.Second)
		m.notices = append(m.notices, keyUpNotice{n, time.Now().Add(keep)})
	}
	m.notices = util.FilterSlice(m.notices, func(n keyUpNotice) bool { return n.alive() })
	if m.open {
		return
	}
	vp := imgui.MainViewport()
	pos, size := vp.WorkPos(), vp.WorkSize()
	scale := math32Clamp(min(size.X/1440, size.Y/900), 0.8, 1.6)

	if !me.Host && (m.menu || c.State.Paused) {
		keyUpDrawGuestMenu(mgr, c, config, p, lg, l, &st, me, pos, size, scale)
	}

	overlay := func(id string, x, y, w, h float32, f func(u *lobbyScreen)) {
		imgui.SetNextWindowPos(imgui.Vec2{X: x, Y: y})
		imgui.SetNextWindowSize(imgui.Vec2{X: w * scale, Y: h * scale})
		imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{})
		imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
		imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{})
		imgui.BeginV(id, nil, imgui.WindowFlagsNoDecoration|imgui.WindowFlagsNoMove|imgui.WindowFlagsNoSavedSettings|
			imgui.WindowFlagsNoNav|imgui.WindowFlagsNoFocusOnAppearing)
		imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
		f(&lobbyScreen{dl: imgui.WindowDrawList(), o: imgui.Vec2{X: x, Y: y}, s: scale, w: w, h: h, mouse: imgui.MousePos(), frozen: hasActiveModalDialogs()})
		imgui.End()
		imgui.PopStyleVarV(2)
		imgui.PopStyleColor()
	}

	// A request, bottom left; above it what happened.
	y := pos.Y + size.Y - 24*scale
	if slices.ContainsFunc(st.Requests, func(r server.LobbyRequest) bool { return r.To == me.ID || r.From == me.ID }) {
		h := float32(112)
		y -= h * scale
		overlay("##keyuprequest", pos.X+24*scale, y, 394, h+2, func(u *lobbyScreen) { keyUpDrawRequests(u, l, &st, me, 1, 1, nil) })
		y -= 12 * scale
	}
	for i := len(m.notices) - 1; i >= 0 && i >= len(m.notices)-3; i-- {
		n := &m.notices[i]
		big := n.Kind == "yours" || n.Kind == "pause"
		h := util.Select(big, float32(122), 52)
		y -= h * scale
		overlay("##keyupnotice"+strconv.Itoa(n.N), pos.X+24*scale, y, 424, h+2, func(u *lobbyScreen) {
			u.rect(1, 1, 420, h-2, imgui.Vec4{X: 0.047, Y: 0.059, Z: 0.067, W: 0.97}, util2(big, keyUpWarn, lobbyEdge), 6, util.Select(big, float32(2), 1))
			if !big {
				u.text(18, h/2, 16, false, keyUpText, n.Text, 0)
				return
			}
			line, rest, _ := strings.Cut(n.Text, ". ")
			u.text(20, 26, 20, true, lobbyWhite, strings.TrimSuffix(line, "."), 0)
			u.text(20, 52, 16, false, lobbySoft, rest, 0)
			if n.Kind == "pause" {
				if u.button(20, 72, 118, 36, 15, util.Select(c.State.Paused, "Resume", "Pause"), lobbyMain) {
					c.ToggleSimPause()
					n.until = time.Time{}
				}
				if u.button(148, 72, 118, 36, 15, "Not now", lobbyPlain) {
					n.until = time.Time{}
				}
				return
			}
			if u.button(20, 72, 118, 36, 15, "Got it", lobbyMain) {
				n.until = time.Time{}
			}
			if u.button(148, 72, 140, 36, 15, "Move positions", lobbyPlain) {
				m.open = true
				n.until = time.Time{}
			}
		})
		y -= 10 * scale
	}

	// An observer picks what to look at.
	if me.Observer && !m.menu && !c.State.Paused {
		q, _ := st.Position(me.Watch)
		sub := keyUpPositionTitle(q)
		if o := st.Owner(me.Watch); o != nil && len(o.Positions) > 0 {
			sub += ", " + o.Initials + " works it"
			if o.Positions[0] != me.Watch {
				sub += " on " + string(o.Positions[0])
			}
		}
		w := 250 + 50*float32(len(st.Order)) + 60
		overlay("##keyupobserve", pos.X+(size.X-w*scale)/2, pos.Y+size.Y-96*scale, w, 70, func(u *lobbyScreen) {
			u.rect(1, 1, w-2, 68, imgui.Vec4{X: 0.047, Y: 0.059, Z: 0.067, W: 0.96}, imgui.Vec4{X: 0.227, Y: 0.255, Z: 0.282, W: 1}, 4, 1)
			u.text(18, 25, 16, true, lobbyWhite, "Observing "+string(me.Watch), 0)
			u.text(18, 47, 13.5, false, lobbyGrey, sub, 0)
			x := float32(250)
			for _, q := range st.Order {
				col := lobbyMachin
				if o := st.Owner(q.ID); o != nil {
					col = keyUpPlayerColor(o.ID)
				}
				_, click := u.hit(x, 13, 46, 44)
				if q.ID == me.Watch {
					u.rect(x, 13, 46, 44, col, lobbyWhite, 3, 2)
					u.text(x+23, 35, 16, true, lobbyInk, string(q.ID), 0.5)
				} else {
					u.rect(x, 13, 46, 44, imgui.Vec4{X: 0.078, Y: 0.094, Z: 0.106, W: 1}, imgui.Vec4{X: 0.29, Y: 0.329, Z: 0.361, W: 1}, 3, 1)
					u.text(x+23, 35, 16, true, col, string(q.ID), 0.5)
				}
				if click {
					l.Act("observe", q.ID, 0)
				}
				x += 50
			}
		})
	}
}

// keyUpDrawGuestMenu is the menu of a friend: the sim goes on behind it.
func keyUpDrawGuestMenu(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform, lg *log.Logger,
	l *client.Lobby, st *server.LobbyState, me *server.LobbyPlayer, pos, size imgui.Vec2, scale float32) {
	m := &keyUpMulti
	paused := c.State.Paused
	keyUpPanel("##keyupguest", pos, size, imgui.Vec4{X: 0.031, Y: 0.039, Z: 0.043, W: 0.93})
	defer keyUpEndPanel()
	imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	u := &lobbyScreen{dl: imgui.WindowDrawList(), o: pos, s: scale, w: size.X / scale, h: size.Y / scale, mouse: imgui.MousePos(), frozen: hasActiveModalDialogs() || ui.showSettings}
	if ui.showSettings {
		if w := imgui.InternalFindWindowByName("Settings###keyupsettings"); w != nil && w.CData != nil {
			imgui.InternalBringWindowToDisplayFront(w)
		}
	}
	x, y := u.w*0.09, u.h*0.5-130
	u.text(x-4, y+40, 110, true, lobbyWhite, util.Select(paused, "PAUSED", "MENU"), 0)
	if paused {
		u.text(x, y+126, 19, false, keyUpWarn, "The host has stopped the simulation.", 0)
		u.text(x, y+168, 16, false, lobbySoft, "It goes on when the host does.", 0)
	} else {
		u.text(x, y+126, 19, false, keyUpWarn, "The simulation keeps running."+util.Select(me.Observer, "", " Pilots can still call you."), 0)
		u.text(x, y+168, 16, false, lobbySoft, "Only the host can stop the simulation, rewind it or run it faster.", 0)
	}
	bx, by := x, y+204
	if !paused {
		if u.button(bx, by, 186, 52, 16, "Back to the scope", lobbyMain) {
			m.menu = false
		}
		bx += 198
		if u.button(bx, by, 200, 52, 16, "Ask the host to pause", lobbyPlain) {
			l.Act("askpause", "", 0)
			m.menu = false
		}
		bx += 212
	}
	if keyUpCab != nil && keyUpCab.client == c {
		if u.button(bx, by, 166, 52, 16, "Arrange screens", lobbyPlain) {
			keyUpArrange.open(keyUpCab, false)
		}
		bx += 178
	}
	if u.button(bx, by, 132, 52, 16, "Leave game", lobbyDanger) {
		keyUpEndSession(mgr, c, config, p, lg)
	}
	if u.button(24, 24, 120, 44, 15, gui.Icons.Cog+"  Settings", lobbyPlain) {
		ui.showSettings = true
	}

	// Who works what.
	w := float32(382)
	rx, ry := u.w*0.91-w, y-10
	h := 48 + 62*float32(len(st.Players)) + 62
	u.rect(rx, ry, w, h, lobbyPanel, lobbyEdge, 10, 1)
	u.text(rx+20, ry+24, 13, false, lobbyGrey, strings.Join(strings.Split("WHO WORKS WHAT", ""), " "), 0)
	yy := ry + 48
	for _, q := range st.Players {
		u.dl.AddLine(u.pt(rx, yy), u.pt(rx+w, yy), keyUpU32(lobbyEdge))
		u.initials(rx+20, yy+12, 38, 16, keyUpPlayerColor(q.ID), q.Initials)
		role := util.Select(q.ID == me.ID, "You", util.Select(q.Host, "Host", util.Select(q.Observer, "Observer", "Player")))
		u.text(rx+72, yy+20, 16, true, lobbyWhite, role, 0)
		what := "Choosing"
		if q.Observer {
			what = "Observing " + string(q.Watch)
		} else if len(q.Positions) > 0 {
			what = string(q.Positions[0])
			if len(q.Positions) > 1 {
				what += " + " + strings.Join(util.MapSlice(q.Positions[1:], func(t sim.TCP) string { return string(t) }), " ")
			}
		}
		u.text(rx+72, yy+42, 15, false, lobbySoft, what, 0)
		yy += 62
	}
	if u.button(rx+20, yy+11, w-40, 40, 15, "Move positions", lobbyPlain) {
		m.open, m.menu = true, false
	}
}

func math32Clamp(x, lo, hi float32) float32 { return min(max(x, lo), hi) }

// keyUpEndedDialog says why a game is over.
type keyUpEndedDialog struct{ text string }

func (d *keyUpEndedDialog) Title() string               { return "The game is over" }
func (d *keyUpEndedDialog) Opening()                    {}
func (d *keyUpEndedDialog) Buttons() []gui.DialogButton { return []gui.DialogButton{{Text: "OK"}} }
func (d *keyUpEndedDialog) Centered() bool              { return true }
func (d *keyUpEndedDialog) PushStyle()                  { keyUpPushDialogStyle() }
func (d *keyUpEndedDialog) PopStyle()                   { keyUpPopDialogStyle() }
func (d *keyUpEndedDialog) Draw() int {
	imgui.Spacing()
	imgui.TextUnformatted(d.text)
	imgui.Spacing()
	return -1
}
