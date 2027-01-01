// client/keyup_lobby.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

// KeyUp: this side of a game with friends (server/keyup_lobby.go): opening
// or joining one, and keeping up with who has what.

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmp/vice/log"
	"github.com/mmp/vice/server"
	"github.com/mmp/vice/sim"
)

// Lobby is a game that one is in, before the sim starts and after.
type Lobby struct {
	srv    *Server
	remote bool // somebody else's game
	token  string
	lg     *log.Logger

	mu      sync.Mutex
	state   server.LobbyState
	err     string // what went wrong with the last thing one did
	errAt   time.Time
	gone    string // why it is over, for one
	busy    bool
	left    bool
	entered bool
	seen    int // the last notice that was shown
}

// Host reports whether the game runs here.
func (l *Lobby) Host() bool { return !l.remote }

// Get is the lobby as it is now, and why it is over, if it is.
func (l *Lobby) Get() (server.LobbyState, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state, l.gone
}

// Error is what went wrong a moment ago, or "".
func (l *Lobby) Error() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.errAt) > 8*time.Second {
		return ""
	}
	return l.err
}

// Busy reports whether something one did is still on its way.
func (l *Lobby) Busy() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.busy
}

// Notices are the lines about the game that were not shown yet.
func (l *Lobby) Notices() []server.LobbyNotice {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []server.LobbyNotice
	for _, n := range l.state.Notices {
		if n.N > l.seen {
			out = append(out, n)
			l.seen = n.N
		}
	}
	return out
}

func (l *Lobby) set(st server.LobbyState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if st.Gen >= l.state.Gen {
		l.state = st
	}
	if st.Closed != "" && l.gone == "" {
		l.gone = st.Closed
	}
}

func (l *Lobby) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err, l.errAt = err.Error(), time.Now()
}

// follow asks for news for as long as the game lasts.
func (l *Lobby) follow() {
	defer l.lg.CatchAndReportCrash()
	bad := 0
	for {
		l.mu.Lock()
		gen, over := l.state.Gen, l.left || l.gone != ""
		l.mu.Unlock()
		if over {
			return
		}
		var st server.LobbyState
		err := l.srv.CallWithTimeout(server.LobbyUpdateRPC, &server.LobbyUpdateArgs{Token: l.token, Gen: gen}, &st)
		if err == nil {
			bad = 0
			l.set(st)
			continue
		}
		err = TryDecodeError(err)
		if bad++; bad > 3 || err.Error() == server.ErrLobbyNone.Error() {
			l.mu.Lock()
			if !l.left && l.gone == "" {
				l.gone = "The connection with the host is gone."
			}
			l.mu.Unlock()
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
}

// Act does something in the lobby; what it changes comes in a moment.
func (l *Lobby) Act(what string, pos sim.TCP, who int) {
	l.mu.Lock()
	l.busy, l.err = true, ""
	l.mu.Unlock()
	go func() {
		defer l.lg.CatchAndReportCrash()
		var st server.LobbyState
		err := l.srv.CallWithTimeout(server.LobbyActionRPC, &server.LobbyActionArgs{Token: l.token, What: what, Pos: pos, Who: who}, &st)
		if err != nil {
			l.fail(TryDecodeError(err))
		} else if st.Gen > 0 {
			l.set(st)
		}
		l.mu.Lock()
		l.busy = false
		l.mu.Unlock()
	}()
}

// Start makes the sim, for the host.
func (l *Lobby) Start() {
	l.mu.Lock()
	if l.busy {
		l.mu.Unlock()
		return
	}
	l.busy, l.err = true, ""
	l.mu.Unlock()
	go func() {
		defer l.lg.CatchAndReportCrash()
		var st server.LobbyState
		call := l.srv.Go(server.LobbyStartRPC, l.token, &st, nil)
		select {
		case <-call.Done:
			if call.Error != nil {
				l.fail(TryDecodeError(call.Error))
			} else if st.Gen > 0 {
				l.set(st)
			}
		case <-time.After(60 * time.Second):
			l.fail(errors.New("The simulation does not start"))
		}
		l.mu.Lock()
		l.busy = false
		l.mu.Unlock()
	}()
}

// RetryRelay has the host try for a code again.
func (l *Lobby) RetryRelay() {
	go func() { _ = l.srv.CallWithTimeout(server.LobbyRetryRPC, l.token, nil) }()
}

// keyUpOpenLobby keeps a lobby one just got into.
func (cm *ConnectionManager) keyUpOpenLobby(srv *Server, remote bool, r server.LobbyResult, lg *log.Logger) *Lobby {
	l := &Lobby{srv: srv, remote: remote, token: r.Token, state: r.State, lg: lg}
	for _, n := range r.State.Notices {
		l.seen = max(l.seen, n.N)
	}
	go l.follow()
	return l
}

// KeyUpHost opens a lobby on this computer.
func (cm *ConnectionManager) KeyUpHost(args server.LobbyCreateArgs, lg *log.Logger) (*Lobby, error) {
	if cm.LocalServer == nil {
		return nil, errors.New("no local server")
	}
	cm.KeyUpLeaveLobby()
	var r server.LobbyResult
	if err := cm.LocalServer.CallWithTimeout(server.LobbyCreateRPC, &args, &r); err != nil {
		return nil, TryDecodeError(err)
	}
	cm.keyUpLobby = cm.keyUpOpenLobby(cm.LocalServer, false, r, lg)
	return cm.keyUpLobby, nil
}

// KeyUpJoining is an attempt to get into somebody's game.
type KeyUpJoining struct {
	done chan struct{}
	l    *Lobby
	err  error
}

// Done reports whether the attempt is over, and how it went.
func (j *KeyUpJoining) Done() (bool, error) {
	select {
	case <-j.done:
		return true, j.err
	default:
		return false, nil
	}
}

// KeyUpJoin goes to a game: with a code by way of the relay, or else to an
// address.
func (cm *ConnectionManager) KeyUpJoin(relay, code, address string, port int, initials string, lg *log.Logger) *KeyUpJoining {
	j := &KeyUpJoining{done: make(chan struct{})}
	go func() {
		defer lg.CatchAndReportCrash()
		defer close(j.done)
		j.l, j.err = cm.keyUpJoin(relay, code, address, port, initials, lg)
	}()
	return j
}

func (cm *ConnectionManager) keyUpJoin(relay, code, address string, port int, initials string, lg *log.Logger) (*Lobby, error) {
	var conn net.Conn
	var err error
	if code != "" {
		c := server.KeyUpCodeParse(code)
		if c == "" {
			return nil, errors.New("A code is three letters and four numbers, such as RKT 4827")
		}
		if strings.TrimSpace(relay) == "" {
			return nil, errors.New("No KeyUp relay is set up: join with the host's address")
		}
		if conn, err = net.DialTimeout("tcp", strings.TrimSpace(relay), 8*time.Second); err != nil {
			return nil, errors.New("No connection with the KeyUp relay. Try the host's address")
		}
		fmt.Fprintf(conn, "KEYUP JOIN %s\n", c)
		if err := server.KeyUpRelayOK(conn); err != nil {
			conn.Close()
			return nil, err
		}
	} else {
		address = strings.TrimSpace(address)
		if address == "" {
			return nil, errors.New("Fill in the code or the address of the host")
		}
		// "100.84.12.7:8031" has the port with it.
		if h, p, e := net.SplitHostPort(address); e == nil {
			if n, e := strconv.Atoi(p); e == nil {
				address, port = h, n
			}
		}
		if conn, err = net.DialTimeout("tcp", net.JoinHostPort(address, strconv.Itoa(port)), 8*time.Second); err != nil {
			return nil, fmt.Errorf("Nobody answers at %s, port %d", address, port)
		}
	}
	rc, err := makeRPCClient(conn, conn.RemoteAddr().String(), lg)
	if err != nil {
		return nil, err
	}
	srv := &Server{RPCClient: rc, name: "Friend's game"}
	var r server.LobbyResult
	if err := rc.CallWithTimeout(server.LobbyJoinRPC, &server.LobbyJoinArgs{
		Version: server.ViceRPCVersion*1000 + server.KeyUpLobbyVersion, Initials: initials}, &r); err != nil {
		rc.Close()
		return nil, TryDecodeError(err)
	}
	return cm.keyUpOpenLobby(srv, true, r, lg), nil
}

// KeyUpJoined takes the game that an attempt led to; it is the one the
// connection manager keeps.
func (cm *ConnectionManager) KeyUpJoined(j *KeyUpJoining) *Lobby {
	if j.l != nil {
		cm.KeyUpLeaveLobby()
		cm.keyUpLobby = j.l
	}
	return j.l
}

// KeyUpLobby is the game one is in, or nil.
func (cm *ConnectionManager) KeyUpLobby() *Lobby { return cm.keyUpLobby }

// KeyUpEnterSim signs on in the sim of the game.
func (cm *ConnectionManager) KeyUpEnterSim(initials string, lg *log.Logger) error {
	l := cm.keyUpLobby
	if l == nil {
		return server.ErrLobbyNone
	}
	var result server.NewSimResult
	if err := l.srv.CallWithTimeout(server.LobbyEnterRPC, l.token, &result); err != nil {
		return TryDecodeError(err)
	}
	cm.handleSuccessfulConnection(result, l.srv, initials, lg)
	l.mu.Lock()
	l.entered = true
	l.mu.Unlock()
	return nil
}

// KeyUpLeaveLobby leaves the game; for the host that is the end of it.
func (cm *ConnectionManager) KeyUpLeaveLobby() {
	l := cm.keyUpLobby
	if l == nil {
		return
	}
	cm.keyUpLobby = nil
	l.mu.Lock()
	l.left = true
	gone := l.gone != ""
	l.mu.Unlock()
	go func() {
		if !gone {
			_ = l.srv.CallWithTimeout(server.LobbyLeaveRPC, l.token, nil)
		}
		if l.remote {
			time.Sleep(time.Second) // the sign-off goes over it as well
			l.srv.Close()
		}
	}()
}

// keyUpSyncLobby has the client look at the sim from the positions the
// controller has now. It reports whether the game is over, for somebody in
// it.
func (cm *ConnectionManager) keyUpSyncLobby() bool {
	l := cm.keyUpLobby
	if l == nil || cm.client == nil {
		return false
	}
	st, gone := l.Get()
	l.mu.Lock()
	entered := l.entered
	l.mu.Unlock()
	if !entered {
		return false
	}
	if gone != "" {
		return true
	}
	if me := st.Me(); me != nil && me.TCW != "" {
		cm.client.KeyUpObserver = me.Observer
		if me.TCW != cm.client.State.UserTCW {
			cm.client.mu.Lock()
			cm.client.State.UserTCW = me.TCW
			cm.client.mu.Unlock()
		}
	}
	return false
}
