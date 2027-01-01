// server/keyup_host.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package server

// KeyUp: how friends reach a game that somebody hosts (Sam, 1-1): straight,
// by address and port, or through a relay with a code. Both lead to the
// same few calls: those of the lobby, and those of a controller in the sim.
// Everything else of the host's server stays closed to them.

import (
	"bufio"
	"fmt"
	"net"
	"net/rpc"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmp/vice/log"
	"github.com/mmp/vice/util"
	"github.com/mmp/vice/wx"
)

// KeyUpDefaultPort is the port a game is on unless the host picks another.
const KeyUpDefaultPort = 8031

// guestLobby is what friends can do with the lobby.
type guestLobby struct{ ls *lobbyService }

func (g *guestLobby) Join(args *LobbyJoinArgs, result *LobbyResult) error {
	return g.ls.Join(args, result)
}
func (g *guestLobby) Update(args *LobbyUpdateArgs, state *LobbyState) error {
	return g.ls.Update(args, state)
}
func (g *guestLobby) Action(args *LobbyActionArgs, state *LobbyState) error {
	return g.ls.Action(args, state)
}
func (g *guestLobby) Enter(token string, result *NewSimResult) error {
	return g.ls.Enter(token, result)
}
func (g *guestLobby) Leave(token string, r *struct{}) error { return g.ls.Leave(token, r) }

// guestManager is what a friend's client asks of the server besides the
// sim: the weather.
type guestManager struct{ sm *SimManager }

func (g *guestManager) GetPrecip(args wx.GetPrecipArgs, result *wx.GetPrecipResult) error {
	return g.sm.GetPrecip(args, result)
}

func (g *guestManager) GetAtmosGrid(args wx.GetAtmosArgs, result *wx.GetAtmosResult) error {
	return g.sm.GetAtmosGrid(args, result)
}

type lobbyHost struct {
	l        *lobby
	rpc      *rpc.Server
	listener net.Listener
	relay    string

	mu     sync.Mutex
	conns  map[net.Conn]bool
	ctl    net.Conn
	closed bool
	again  chan struct{}
}

// openHost opens the game to friends. What goes wrong is in the lobby's
// HostError; the host can play on alone.
func (l *lobby) openHost(port int, relay string) *lobbyHost {
	h := &lobbyHost{l: l, rpc: rpc.NewServer(), relay: strings.TrimSpace(relay), conns: make(map[net.Conn]bool), again: make(chan struct{}, 1)}
	for name, rcvr := range map[string]any{
		"Lobby":      &guestLobby{&lobbyService{l.sm}},
		"Sim":        &dispatcher{sm: l.sm, guest: true},
		"SimManager": &guestManager{l.sm},
	} {
		if err := h.rpc.RegisterName(name, rcvr); err != nil {
			l.lg.Errorf("%s: %v", name, err)
		}
	}
	if port <= 0 || port > 65535 {
		port = KeyUpDefaultPort
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		l.state.HostError = fmt.Sprintf("Port %d is in use on this computer. Choose another one.", port)
	} else {
		h.listener = ln
		l.state.Port = ln.Addr().(*net.TCPAddr).Port
		l.state.Addresses = localAddresses()
		go h.accept()
	}
	if h.relay != "" {
		go h.runRelay()
	}
	return h
}

// localAddresses are this computer's own, those of a private network such
// as Tailscale first.
func localAddresses() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	rank := func(s string) int {
		ip := net.ParseIP(s).To4()
		switch {
		case ip[0] == 100 && ip[1] >= 64 && ip[1] < 128:
			return 0 // Tailscale and the like
		case ip[0] == 192 && ip[1] == 168:
			return 1
		case ip[0] == 10:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

func (h *lobbyHost) accept() {
	defer h.l.lg.CatchAndReportCrash()
	for {
		conn, err := h.listener.Accept()
		if err != nil {
			return
		}
		go h.serve(conn)
	}
}

// serve handles a friend's calls until the connection ends.
func (h *lobbyHost) serve(conn net.Conn) {
	defer h.l.lg.CatchAndReportCrash()
	h.mu.Lock()
	if h.closed || len(h.conns) > 40 {
		h.mu.Unlock()
		conn.Close()
		return
	}
	h.conns[conn] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.conns, conn)
		h.mu.Unlock()
	}()
	lg := h.l.lg
	lg.Infof("%s: a friend's connection", conn.RemoteAddr())
	// A friend's client asks for news all the time; a silent one is gone.
	cc, err := util.MakeCompressedConn(util.MakeTimeoutConn(conn, 45*time.Second, 30*time.Second))
	if err != nil {
		conn.Close()
		return
	}
	h.rpc.ServeCodec(util.MakeMessagepackServerCodec(cc, lg))
}

func (h *lobbyHost) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.listener != nil {
		h.listener.Close()
	}
	if h.ctl != nil {
		h.ctl.Close()
	}
	for c := range h.conns {
		c.Close()
	}
}

func (h *lobbyHost) retry() {
	select {
	case h.again <- struct{}{}:
	default:
	}
}

// runRelay keeps the game known to the relay (cmd/keyuprelay). The relay
// gives it a code; for each friend who comes with it, it says so here, and
// a new connection to the relay is then that friend's.
func (h *lobbyHost) runRelay() {
	defer h.l.lg.CatchAndReportCrash()
	code := ""
	for {
		err := h.relaySession(&code)
		h.mu.Lock()
		closed := h.closed
		h.mu.Unlock()
		if closed {
			return
		}
		h.l.mu.Lock()
		h.l.state.Code = ""
		if err != nil {
			h.l.state.HostError = "No connection with the KeyUp relay, so there is no code. An address still works."
		}
		h.l.bump()
		h.l.mu.Unlock()
		select {
		case <-h.again:
		case <-time.After(15 * time.Second):
		}
	}
}

func (h *lobbyHost) relaySession(code *string) error {
	conn, err := net.DialTimeout("tcp", h.relay, 8*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	h.mu.Lock()
	h.ctl = conn
	h.mu.Unlock()
	fmt.Fprintf(conn, "KEYUP HOST %s\n", strings.ReplaceAll(util.Select(*code == "", "-", *code), " ", ""))
	r := bufio.NewReader(conn)
	go func() { // the relay drops who is silent
		for {
			time.Sleep(20 * time.Second)
			if _, err := fmt.Fprint(conn, "PING\n"); err != nil {
				return
			}
		}
	}()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "CODE":
			if len(f) > 1 {
				*code = f[1]
				h.l.mu.Lock()
				h.l.state.Code, h.l.state.HostError = KeyUpCodeText(f[1]), ""
				h.l.bump()
				h.l.mu.Unlock()
			}
		case "GUEST":
			if len(f) > 1 {
				go h.relayGuest(f[1], h.l.lg)
			}
		case "NO":
			return fmt.Errorf("relay: %s", strings.TrimSpace(line))
		}
	}
}

func (h *lobbyHost) relayGuest(id string, lg *log.Logger) {
	defer lg.CatchAndReportCrash()
	conn, err := net.DialTimeout("tcp", h.relay, 8*time.Second)
	if err != nil {
		lg.Errorf("relay: %v", err)
		return
	}
	fmt.Fprintf(conn, "KEYUP DATA %s\n", id)
	if err := KeyUpRelayOK(conn); err != nil {
		lg.Errorf("relay: %v", err)
		conn.Close()
		return
	}
	h.serve(conn)
}

// KeyUpRelayOK waits for the relay to say that the other side is there. It
// reads byte by byte, for what comes next belongs to the other side.
func KeyUpRelayOK(conn net.Conn) error {
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	var line []byte
	b := make([]byte, 1)
	for len(line) < 200 {
		if _, err := conn.Read(b); err != nil {
			return fmt.Errorf("The relay does not answer")
		}
		if b[0] == '\n' {
			break
		}
		line = append(line, b[0])
	}
	switch s := string(line); {
	case s == "OK":
		return nil
	case strings.HasPrefix(s, "NO "):
		return fmt.Errorf("%s", s[3:])
	}
	return fmt.Errorf("The relay does not answer")
}

// KeyUpCodeText is a code as it is shown: "RKT 4827".
func KeyUpCodeText(code string) string {
	if len(code) == 7 {
		return code[:3] + " " + code[3:]
	}
	return code
}

// KeyUpCodeParse is the code in what somebody typed, or "".
func KeyUpCodeParse(s string) string {
	s = strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s))
	if len(s) != 7 || strings.Trim(s[:3], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" || strings.Trim(s[3:], "0123456789") != "" {
		return ""
	}
	return s
}
