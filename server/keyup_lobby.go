// server/keyup_lobby.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package server

// KeyUp: playing together (Sam, 1-1). The host's own KeyUp runs the sim. In
// the lobby everybody picks positions for themselves: taking one takes what
// is free under it, each can be given back by itself, and somebody else's
// can be asked for. The host starts once every position is somebody's, or
// the computer's. The lobby stays while the sim runs: positions can still
// change hands, and friends can still come in.
//
// Friends get in through a listener of its own, which the host opens, by
// address and port or through a relay with a code (keyup_host.go). The
// host's own server only listens to this computer.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mmp/vice/log"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// KeyUpLobbyVersion goes up with every change to what is sent between host
// and friends: everybody needs the same.
const KeyUpLobbyVersion = 1

var (
	ErrLobbyNone     = errors.New("The game is no longer there")
	ErrLobbyVersion  = errors.New("You and the host have different versions of KeyUp")
	ErrLobbyFull     = errors.New("The game is full: every position has a player")
	ErrLobbyHostOnly = errors.New("Only the host can do that")
	ErrLobbyObserver = errors.New("You are only watching")
	ErrLobbyTaken    = errors.New("Somebody else has that position")
	ErrLobbyNotReady = errors.New("Not every position is taken yet")
	ErrLobbyInitials = errors.New("Fill in your two initials first")
	// ErrLobbyPositionsMenu is for the STARS commands that move positions.
	ErrLobbyPositionsMenu = errors.New("In a game with others positions change hands in the menu: Positions")
	ErrLobbyPositions     = errors.New("Take a position first, or choose Observe")
)

// LobbyPlayer is somebody in the lobby.
type LobbyPlayer struct {
	ID        int
	Initials  string
	Host      bool
	Observer  bool
	Watch     sim.TCP // what an observer looks at
	Positions []sim.TCP
	InSim     bool
	TCW       sim.TCW
}

// LobbyRequest is one player asking another for positions.
type LobbyRequest struct {
	From, To  int
	Positions []sim.TCP
}

// LobbyPosition is what the lobby shows of a position.
type LobbyPosition struct {
	ID       sim.TCP
	Callsign string
	Freq     string
	Depth    int    // in the tree of its group
	Group    string // "TRACON", "Tower" or "Ground"
}

// LobbyState is the lobby as one player sees it.
type LobbyState struct {
	Gen       uint64
	You       int
	Facility  string
	Scenario  string
	Subtitle  string
	Order     []LobbyPosition
	Tree      sim.PositionConsolidation
	Players   []LobbyPlayer
	Requests  []LobbyRequest
	Computer  []string // the groups the computer works
	Shared    bool     // friends can join
	Started   bool
	Paused    bool
	Closed    string // why it is over
	Code      string
	Port      int
	Addresses []string
	HostError string
	// Notices are what happened, the last ones; each has a number.
	Notices []LobbyNotice
}

// LobbyNotice is a line about what happened in the game.
type LobbyNotice struct {
	N    int
	For  int // only for this player, 0 for everybody
	Kind string
	Text string
}

// Group is the group of a position.
func (ls *LobbyState) Position(pos sim.TCP) (LobbyPosition, bool) {
	for _, p := range ls.Order {
		if p.ID == pos {
			return p, true
		}
	}
	return LobbyPosition{}, false
}

// Owner is who has a position.
func (ls *LobbyState) Owner(pos sim.TCP) *LobbyPlayer {
	for i := range ls.Players {
		if slices.Contains(ls.Players[i].Positions, pos) {
			return &ls.Players[i]
		}
	}
	return nil
}

// Me is the player the state is for.
func (ls *LobbyState) Me() *LobbyPlayer {
	for i := range ls.Players {
		if ls.Players[i].ID == ls.You {
			return &ls.Players[i]
		}
	}
	return nil
}

// IsComputer reports whether the computer works a position.
func (ls *LobbyState) IsComputer(pos sim.TCP) bool {
	p, ok := ls.Position(pos)
	return ok && slices.Contains(ls.Computer, p.Group)
}

// Free counts the positions nobody has.
func (ls *LobbyState) Free() int {
	n := 0
	for _, p := range ls.Order {
		if ls.Owner(p.ID) == nil && !slices.Contains(ls.Computer, p.Group) {
			n++
		}
	}
	return n
}

type lobbyPlayer struct {
	LobbyPlayer
	token    string // of the lobby
	ctrl     string // the controller token in the sim
	lastSeen time.Time
	watching bool // TCW is that of the controller they look at
}

type lobby struct {
	sm *SimManager
	mu sync.Mutex

	state   LobbyState // all but You
	players []*lobbyPlayer
	nextID  int
	noticeN int
	changed chan struct{} // closed when something changed

	req     *NewSimRequest
	nsc     *sim.NewSimConfiguration
	session *simSession
	host    *lobbyHost // the listener and the relay
	lg      *log.Logger
}

// lobbyOf is the lobby there is, or nil.
func (sm *SimManager) lobbyOf() *lobby {
	sm.keyUpLobbyMu.Lock()
	defer sm.keyUpLobbyMu.Unlock()
	return sm.keyUpLobby
}

func (l *lobby) bump() {
	l.state.Gen++
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *lobby) notice(to int, kind, text string) {
	l.noticeN++
	l.state.Notices = append(l.state.Notices, LobbyNotice{N: l.noticeN, For: to, Kind: kind, Text: text})
	if n := len(l.state.Notices); n > 12 {
		l.state.Notices = slices.Clone(l.state.Notices[n-12:])
	}
}

func (l *lobby) player(token string) *lobbyPlayer {
	for _, p := range l.players {
		if p.token == token && token != "" {
			return p
		}
	}
	return nil
}

func (l *lobby) byID(id int) *lobbyPlayer {
	for _, p := range l.players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (l *lobby) owner(pos sim.TCP) *lobbyPlayer {
	for _, p := range l.players {
		if slices.Contains(p.Positions, pos) {
			return p
		}
	}
	return nil
}

// snapshot is the state for a player.
func (l *lobby) snapshot(p *lobbyPlayer) LobbyState {
	st := l.state
	st.You = p.ID
	st.Players = nil
	for _, q := range l.players {
		lp := q.LobbyPlayer
		lp.Positions = slices.Clone(q.Positions)
		st.Players = append(st.Players, lp)
	}
	st.Requests = slices.Clone(l.state.Requests)
	st.Computer = slices.Clone(l.state.Computer)
	st.Addresses = slices.Clone(l.state.Addresses)
	st.Notices = util.FilterSlice(l.state.Notices, func(n LobbyNotice) bool { return n.For == 0 || n.For == p.ID })
	if !p.Host {
		// Where to find the host is the host's to tell.
		st.Code, st.Addresses, st.Port, st.HostError = "", nil, 0, ""
	}
	return st
}

func (l *lobby) group(pos sim.TCP) string {
	p, _ := l.state.Position(pos)
	return p.Group
}

// order sorts positions from the highest down.
func (l *lobby) order(ps []sim.TCP) []sim.TCP {
	var out []sim.TCP
	for _, p := range l.state.Order {
		if slices.Contains(ps, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

///////////////////////////////////////////////////////////////////////////
// The calls

// lobbyService is the lobby's calls for the host's own client; lobbyGuests,
// what friends may use of it.
type lobbyService struct{ sm *SimManager }

// LobbyCreateArgs opens a lobby for a scenario.
type LobbyCreateArgs struct {
	Sim      NewSimRequest
	Subtitle string
	Initials string
	// Share lets friends in, on Port, and by code if there is a Relay.
	Share bool
	Port  int
	Relay string
}

// LobbyResult is what one gets for opening or joining one.
type LobbyResult struct {
	Token string
	State LobbyState
}

const LobbyCreateRPC = "Lobby.Create"

func (ls *lobbyService) Create(args *LobbyCreateArgs, result *LobbyResult) error {
	defer ls.sm.lg.CatchAndReportCrash()
	sm := ls.sm

	if old := sm.lobbyOf(); old != nil {
		old.close("The host has started another game.")
	}
	nsc, err := sm.makeSimConfiguration(&args.Sim, sm.lg)
	if err != nil {
		return err
	}
	l := &lobby{sm: sm, req: &args.Sim, nsc: nsc, changed: make(chan struct{}), lg: sm.lg}
	l.state = LobbyState{Gen: 1, Facility: args.Sim.Facility, Scenario: args.Sim.ScenarioName, Subtitle: args.Subtitle, Shared: args.Share}
	tree := nsc.ControllerConfiguration.DefaultConsolidation
	l.state.Tree = tree
	locals, grounds := sim.KeyUpCabLayers(args.Sim.Facility)
	depth := map[sim.TCP]int{}
	group := func(pos sim.TCP) string {
		switch {
		case slices.Contains(locals, pos):
			return "Tower"
		case slices.Contains(grounds, pos):
			return "Ground"
		}
		return "TRACON"
	}
	for _, pos := range tree.Order() {
		for _, c := range tree[pos] {
			if group(c) == group(pos) {
				depth[c] = depth[pos] + 1
			}
		}
		p := LobbyPosition{ID: pos, Depth: depth[pos], Group: group(pos)}
		if ctrl := nsc.ControlPositions[pos]; ctrl != nil {
			p.Callsign, p.Freq = ctrl.Callsign, fmt.Sprintf("%.3f", float32(ctrl.Frequency)/1000)
		}
		l.state.Order = append(l.state.Order, p)
	}
	host := l.add(args.Initials)
	host.Host = true
	if args.Share {
		l.host = l.openHost(args.Port, args.Relay)
	}
	sm.keyUpLobbyMu.Lock()
	sm.keyUpLobby = l
	sm.keyUpLobbyMu.Unlock()
	go l.watch()
	l.mu.Lock()
	defer l.mu.Unlock()
	*result = LobbyResult{Token: host.token, State: l.snapshot(host)}
	return nil
}

func (l *lobby) add(initials string) *lobbyPlayer {
	l.nextID++
	p := &lobbyPlayer{token: l.sm.makeControllerToken(), lastSeen: time.Now()}
	p.ID, p.Initials = l.nextID, initials
	l.players = append(l.players, p)
	return p
}

// LobbyJoinArgs is a friend coming in.
type LobbyJoinArgs struct {
	Version  int
	Initials string
}

const LobbyJoinRPC = "Lobby.Join"

func (ls *lobbyService) Join(args *LobbyJoinArgs, result *LobbyResult) error {
	defer ls.sm.lg.CatchAndReportCrash()

	l := ls.sm.lobbyOf()
	if l == nil {
		return ErrLobbyNone
	}
	if args.Version != ViceRPCVersion*1000+KeyUpLobbyVersion {
		return ErrLobbyVersion
	}
	in := strings.ToUpper(strings.TrimSpace(args.Initials))
	if len(in) != 2 || strings.Trim(in, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return ErrLobbyInitials
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state.Closed != "" {
		return ErrLobbyNone
	}
	// As many as there are positions, and some to watch.
	if len(l.players) >= len(l.state.Order)+4 {
		return ErrLobbyFull
	}
	for _, p := range l.players {
		if p.Initials == in {
			return fmt.Errorf("Somebody here is %s already: take other initials", in)
		}
	}
	p := l.add(in)
	l.notice(0, "join", in+" has joined.")
	l.bump()
	*result = LobbyResult{Token: p.token, State: l.snapshot(p)}
	return nil
}

// LobbyUpdateArgs waits for news after generation Gen.
type LobbyUpdateArgs struct {
	Token string
	Gen   uint64
}

const LobbyUpdateRPC = "Lobby.Update"

func (ls *lobbyService) Update(args *LobbyUpdateArgs, state *LobbyState) error {
	defer ls.sm.lg.CatchAndReportCrash()

	l := ls.sm.lobbyOf()
	if l == nil {
		return ErrLobbyNone
	}
	until := time.Now().Add(1500 * time.Millisecond)
	for {
		l.mu.Lock()
		p := l.player(args.Token)
		if p == nil {
			l.mu.Unlock()
			return ErrLobbyNone
		}
		p.lastSeen = time.Now()
		if l.state.Gen != args.Gen || !time.Now().Before(until) {
			*state = l.snapshot(p)
			l.mu.Unlock()
			return nil
		}
		changed := l.changed
		l.mu.Unlock()
		select {
		case <-changed:
		case <-time.After(time.Until(until)):
		}
	}
}

// LobbyActionArgs is something a player does in the lobby.
type LobbyActionArgs struct {
	Token string
	// What is take, give, giveall, request, cancel, yes, no, observe,
	// control, computer, askpause or wrong.
	What string
	Pos  sim.TCP
	Who  int
}

const LobbyActionRPC = "Lobby.Action"

func (ls *lobbyService) Action(args *LobbyActionArgs, state *LobbyState) error {
	defer ls.sm.lg.CatchAndReportCrash()

	l := ls.sm.lobbyOf()
	if l == nil {
		return ErrLobbyNone
	}
	// The sim's lock comes before the lobby's.
	if s := l.running(); s != nil {
		var err error
		s.withSim(func() {
			if err = l.action(args, state, s); err == nil {
				s.saveConsolidation()
			}
		})
		return err
	}
	return l.action(args, state, nil)
}

func (l *lobby) running() *simSession {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.session
}

func (l *lobby) action(args *LobbyActionArgs, state *LobbyState, s *simSession) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.player(args.Token)
	if p == nil || l.state.Closed != "" {
		return ErrLobbyNone
	}
	if l.session != s {
		return nil // it was just started: the player sees that, and tries again
	}
	known := func(pos sim.TCP) bool { _, ok := l.state.Position(pos); return ok }
	moved := false
	switch args.What {
	case "take":
		if !known(args.Pos) {
			return ErrLobbyTaken
		}
		if l.owner(args.Pos) != nil {
			return ErrLobbyTaken
		}
		if s != nil && slices.Contains(l.state.Computer, l.group(args.Pos)) {
			return fmt.Errorf("The computer works there: that can only change before the start")
		}
		p.Observer, p.Watch = false, ""
		// With everything free under it.
		for _, pos := range l.state.Tree.Under(args.Pos) {
			if g := l.group(pos); l.owner(pos) == nil && (!slices.Contains(l.state.Computer, g) || g == l.group(args.Pos)) {
				p.Positions = append(p.Positions, pos)
			}
		}
		// The computer only works all of a group.
		for _, pos := range p.Positions {
			l.state.Computer = slices.DeleteFunc(l.state.Computer, func(g string) bool { return g == l.group(pos) })
		}
		moved = true

	case "give", "giveall":
		if s != nil {
			return fmt.Errorf("Ask another player to request it: in a running sim every position has somebody")
		}
		p.Positions = slices.DeleteFunc(p.Positions, func(pos sim.TCP) bool { return args.What == "giveall" || pos == args.Pos })
		l.dropRequests()

	case "request":
		o := l.owner(args.Pos)
		if o == nil || o == p {
			return ErrLobbyTaken
		}
		for i := range l.state.Requests {
			if r := &l.state.Requests[i]; r.From == p.ID && r.To == o.ID {
				if !slices.Contains(r.Positions, args.Pos) {
					r.Positions = l.order(append(slices.Clone(r.Positions), args.Pos))
				}
				l.bump()
				*state = l.snapshot(p)
				return nil
			}
		}
		l.state.Requests = append(l.state.Requests, LobbyRequest{From: p.ID, To: o.ID, Positions: []sim.TCP{args.Pos}})

	case "cancel":
		l.state.Requests = slices.DeleteFunc(l.state.Requests, func(r LobbyRequest) bool {
			return r.From == p.ID && (args.Who == 0 || r.To == args.Who)
		})

	case "yes", "no":
		i := slices.IndexFunc(l.state.Requests, func(r LobbyRequest) bool { return r.From == args.Who && r.To == p.ID })
		if i < 0 {
			break
		}
		r := l.state.Requests[i]
		l.state.Requests = slices.Delete(slices.Clone(l.state.Requests), i, i+1)
		from := l.byID(r.From)
		if from == nil {
			break
		}
		ids := strings.Join(util.MapSlice(r.Positions, func(t sim.TCP) string { return string(t) }), ", ")
		if args.What == "no" {
			l.notice(from.ID, "no", p.Initials+" keeps "+ids+".")
			break
		}
		if s != nil && len(r.Positions) >= len(p.Positions) && !p.Observer {
			// With nothing left one watches.
			p.Observer, p.Watch = true, r.Positions[0]
		}
		for _, pos := range r.Positions {
			if slices.Contains(p.Positions, pos) {
				p.Positions = slices.DeleteFunc(p.Positions, func(t sim.TCP) bool { return t == pos })
				from.Positions = append(from.Positions, pos)
			}
		}
		from.Observer, from.Watch = false, ""
		l.notice(0, "moved", fmt.Sprintf("%s gave %s to %s.", p.Initials, ids, from.Initials))
		l.dropRequests()
		moved = true

	case "observe":
		if s != nil && len(p.Positions) > 0 {
			return fmt.Errorf("Hand your positions over first")
		}
		p.Positions = nil
		p.Observer, p.Watch = true, args.Pos
		if !known(args.Pos) {
			p.Watch = l.state.Order[0].ID
			// What somebody works, rather than the computer.
			for _, q := range l.players {
				if len(q.Positions) > 0 {
					p.Watch = l.order(q.Positions)[0]
					break
				}
			}
		}
		l.dropRequests()
		moved = s != nil

	case "control":
		if s != nil && p.InSim {
			return fmt.Errorf("Request a position first")
		}
		p.Observer, p.Watch = false, ""

	case "computer":
		g := string(args.Pos)
		if !p.Host {
			return ErrLobbyHostOnly
		}
		if s != nil {
			return fmt.Errorf("That can only change before the start")
		}
		if slices.Contains(l.state.Computer, g) {
			l.state.Computer = slices.DeleteFunc(slices.Clone(l.state.Computer), func(x string) bool { return x == g })
			break
		}
		others := false
		for _, pos := range l.state.Order {
			if pos.Group == g && l.owner(pos.ID) != nil {
				return fmt.Errorf("Somebody has a position there: the computer only works all of it")
			}
			others = others || pos.Group != g && !slices.Contains(l.state.Computer, pos.Group)
		}
		if !others || g != "Tower" && g != "Ground" && g != "TRACON" {
			return fmt.Errorf("Something has to be left for you")
		}
		l.state.Computer = append(slices.Clone(l.state.Computer), g)

	case "askpause":
		if h := l.hostPlayer(); h != nil {
			l.notice(h.ID, "pause", p.Initials+" asks you to pause.")
		}
	}
	p.Positions = l.order(p.Positions)
	for _, q := range l.players {
		q.Positions = l.order(q.Positions)
	}
	if moved && s != nil {
		l.applyToSim(s)
	}
	l.bump()
	*state = l.snapshot(p)
	return nil
}

func (l *lobby) hostPlayer() *lobbyPlayer {
	for _, p := range l.players {
		if p.Host {
			return p
		}
	}
	return nil
}

// dropRequests takes away requests for what has changed hands since.
func (l *lobby) dropRequests() {
	var keep []LobbyRequest
	for _, r := range l.state.Requests {
		to := l.byID(r.To)
		if to == nil || l.byID(r.From) == nil {
			continue
		}
		r.Positions = util.FilterSlice(r.Positions, func(t sim.TCP) bool { return slices.Contains(to.Positions, t) })
		if len(r.Positions) > 0 {
			keep = append(keep, r)
		}
	}
	l.state.Requests = keep
}

// applyToSim gives the workstations the positions of the players, and the
// observers the one they look at. The caller holds the sim.
func (l *lobby) applyToSim(s *simSession) {
	l.pickTCWs()
	owners := make(map[sim.TCP]sim.TCW)
	for _, p := range l.players {
		for _, pos := range p.Positions {
			owners[pos] = p.TCW
		}
	}
	s.sim.KeyUpAssign(owners)
	l.observers(s)
}

func (l *lobby) observers(s *simSession) {
	l.sm.mu.Lock(l.sm.lg)
	defer l.sm.mu.Unlock(l.sm.lg)
	for _, p := range l.players {
		if p.Observer {
			p.TCW, p.watching = s.sim.State.TCWForPosition(p.Watch), true
		}
		if conn := s.connectionsByToken[p.ctrl]; conn != nil {
			conn.tcw, conn.observer = p.TCW, p.Observer
			conn.lastSentGen = 0
		}
	}
}

// pickTCWs gives each player with positions a workstation: that of their
// highest position, which is then also how they sign on. Somebody who has
// one keeps it, so that the scope stays as it is.
func (l *lobby) pickTCWs() {
	used := make(map[sim.TCW]bool)
	for _, p := range l.players {
		if p.Observer || len(p.Positions) == 0 || p.watching {
			p.TCW, p.watching = "", false
		}
		used[p.TCW] = p.TCW != ""
	}
	for _, p := range l.players {
		if p.TCW != "" || len(p.Positions) == 0 {
			continue
		}
		candidates := slices.Clone(p.Positions)
		for _, o := range l.state.Order {
			candidates = append(candidates, o.ID)
		}
		for _, pos := range candidates {
			if slices.Contains(l.state.Computer, l.group(pos)) {
				continue
			}
			if tcw := sim.TCW(pos); !used[tcw] {
				p.TCW, used[tcw] = tcw, true
				break
			}
		}
	}
}

const LobbyStartRPC = "Lobby.Start"

// Start makes the sim. Only for the host.
func (ls *lobbyService) Start(token string, state *LobbyState) error {
	defer ls.sm.lg.CatchAndReportCrash()

	l := ls.sm.lobbyOf()
	if l == nil {
		return ErrLobbyNone
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.player(token)
	if p == nil || l.state.Closed != "" {
		return ErrLobbyNone
	}
	if !p.Host {
		return ErrLobbyHostOnly
	}
	if l.session != nil {
		return nil
	}
	if st := l.snapshot(p); st.Free() > 0 {
		return ErrLobbyNotReady
	}
	watch := l.state.Order[0].ID
	for _, q := range l.players {
		if len(q.Positions) > 0 {
			watch = l.order(q.Positions)[0]
			break
		}
	}
	for _, q := range l.players {
		if len(q.Positions) == 0 && !q.Observer {
			q.Observer, q.Watch = true, watch
		}
	}

	nsc := *l.nsc
	for _, pos := range l.state.Order {
		if slices.Contains(l.state.Computer, pos.Group) {
			nsc.KeyUpComputer = append(nsc.KeyUpComputer, pos.ID)
		}
	}
	s := sim.NewSim(nsc, l.lg)
	s.Activate(l.lg, l.sm.wxProvider)
	s.KeyUpSetShared(l.state.Shared)
	l.pickTCWs()
	owners := make(map[sim.TCP]sim.TCW)
	for _, q := range l.players {
		for _, pos := range q.Positions {
			owners[pos] = q.TCW
		}
	}
	s.KeyUpAssign(owners)
	s.Prespawn()

	session := makeSimSession("", l.req.GroupName, l.req.ScenarioName, "", s, l.lg)
	session.keyUpLobby = l
	session.withSim(func() {
		l.sm.mu.Lock(l.sm.lg)
		l.sm.sessionsByName[session.name] = session
		l.sm.mu.Unlock(l.sm.lg)
		l.sm.startTraces(session)
		l.observers(session)
	})
	l.session = session
	l.state.Started = true
	go l.sm.runSimUpdateLoop(session)
	l.bump()
	*state = l.snapshot(p)
	return nil
}

const LobbyEnterRPC = "Lobby.Enter"

// Enter signs a player on in the sim that the host started.
func (ls *lobbyService) Enter(token string, result *NewSimResult) error {
	defer ls.sm.lg.CatchAndReportCrash()

	l := ls.sm.lobbyOf()
	if l == nil {
		return ErrLobbyNone
	}
	s := l.running()
	if s == nil {
		return ErrLobbyNotReady
	}
	var err error
	s.withSim(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		p := l.player(token)
		if p == nil || l.state.Closed != "" {
			err = ErrLobbyNone
			return
		}
		if len(p.Positions) == 0 && !p.Observer {
			err = ErrLobbyPositions
			return
		}
		if p.ctrl != "" {
			err = fmt.Errorf("You are in the game already")
			return
		}
		l.pickTCWs()
		if p.Observer {
			p.TCW, p.watching = s.sim.State.TCWForPosition(p.Watch), true
		}
		var ctrl string
		ctrl, err = l.sm.SignOn(s, &JoinSimRequest{TCW: p.TCW, Initials: p.Initials, JoiningAsRelief: p.Observer})
		if err != nil {
			return
		}
		p.ctrl, p.InSim = ctrl, true
		l.observers(s)
		if p.Host {
			s.keyUpHostToken = ctrl
		}
		*result = *l.sm.BuildNewSimResult(s, p.TCW, ctrl)
		l.bump()
	})
	return err
}

const LobbyLeaveRPC = "Lobby.Leave"

// Leave is a player going.
func (ls *lobbyService) Leave(token string, _ *struct{}) error {
	defer ls.sm.lg.CatchAndReportCrash()

	if l := ls.sm.lobbyOf(); l != nil {
		l.leave(func(p *lobbyPlayer) bool { return p.token == token && token != "" }, "")
	}
	return nil
}

// LobbyAccess is what friends need to get in; Retry has the relay tried
// again.
const LobbyRetryRPC = "Lobby.Retry"

func (ls *lobbyService) Retry(token string, _ *struct{}) error {
	if l := ls.sm.lobbyOf(); l != nil && l.host != nil {
		l.host.retry()
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////
// Leaving

// leave takes players out. Their positions go to the host, who gets told
// (Sam, 1-1); without the host the game is over.
func (l *lobby) leave(who func(p *lobbyPlayer) bool, why string) {
	work := func(s *simSession) {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, p := range slices.Clone(l.players) {
			if !who(p) || l.state.Closed != "" {
				continue
			}
			if p.Host {
				l.closeLocked("The host has ended the game.")
				return
			}
			l.players = slices.DeleteFunc(slices.Clone(l.players), func(q *lobbyPlayer) bool { return q == p })
			l.dropRequests()
			text := p.Initials + util.Select(why != "", " "+why, " has left.")
			kind := "left"
			if h := l.hostPlayer(); h != nil && len(p.Positions) > 0 && s != nil {
				ids := strings.Join(util.MapSlice(p.Positions, func(t sim.TCP) string { return string(t) }), ", ")
				h.Positions = l.order(append(slices.Clone(h.Positions), p.Positions...))
				h.Observer, h.Watch = false, ""
				l.notice(h.ID, "yours", text+" You have "+ids+" now.")
				for _, q := range l.players {
					if !q.Host {
						l.notice(q.ID, kind, text+" "+h.Initials+" has "+ids+" now.")
					}
				}
				l.applyToSim(s)
				s.saveConsolidation()
			} else {
				l.notice(0, kind, text)
			}
			if p.ctrl != "" {
				go func(ctrl string) { _ = l.sm.SignOff(ctrl) }(p.ctrl)
			}
			l.bump()
		}
	}
	if s := l.running(); s != nil {
		s.withSim(func() { work(s) })
	} else {
		work(nil)
	}
}

// signedOff is called for a controller token that left the sim.
func (l *lobby) signedOff(ctrl string) {
	l.leave(func(p *lobbyPlayer) bool { return p.ctrl == ctrl && ctrl != "" }, "")
}

func (l *lobby) close(why string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked(why)
}

func (l *lobby) closeLocked(why string) {
	if l.state.Closed != "" {
		return
	}
	l.state.Closed = why
	if l.session != nil {
		l.session.keyUpDone.Store(true)
	}
	l.bump()
	if l.host != nil {
		// A moment for the friends to hear it.
		go func() {
			time.Sleep(3 * time.Second)
			l.host.close()
		}()
	}
}

// lobbyQuiet is how long a friend may be silent before the lobby takes it
// that the connection is gone.
const lobbyQuiet = 12 * time.Second

// watch looks after friends whose connection is gone, and whether the sim
// is paused.
func (l *lobby) watch() {
	defer l.lg.CatchAndReportCrash()
	for {
		time.Sleep(500 * time.Millisecond)
		paused, have := false, false
		if s := l.running(); s != nil {
			s.withSim(func() { paused, have = s.sim.State.Paused, true })
		}
		l.mu.Lock()
		if l.state.Closed != "" {
			l.mu.Unlock()
			return
		}
		if have && paused != l.state.Paused {
			l.state.Paused = paused
			l.bump()
		}
		gone := false
		for _, p := range l.players {
			gone = gone || !p.Host && time.Since(p.lastSeen) > lobbyQuiet
		}
		l.mu.Unlock()
		if gone {
			l.leave(func(p *lobbyPlayer) bool { return !p.Host && time.Since(p.lastSeen) > lobbyQuiet }, "has lost the connection.")
		}
	}
}

// keyUpShared reports whether the sim is one that friends can join.
func (ss *simSession) keyUpShared() bool { return ss.keyUpLobby != nil && ss.keyUpLobby.state.Shared }

// afterRewind puts the players back on the positions they have now: the sim
// went back to who had them then. The caller holds the sim.
func (l *lobby) afterRewind(s *simSession) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.applyToSim(s)
}
