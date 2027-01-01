// server/keyup_lobby_test.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package server

import (
	"testing"

	"github.com/mmp/vice/sim"
)

func TestKeyUpCodeParse(t *testing.T) {
	for in, want := range map[string]string{
		"RKT 4827": "RKT4827", "rkt4827": "RKT4827", " rkt-4827 ": "RKT4827",
		"RK 4827": "", "RKT 482": "", "4827 RKT": "", "": "", "192.0.2.2": "",
	} {
		if got := KeyUpCodeParse(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := KeyUpCodeText("RKT4827"); got != "RKT 4827" {
		t.Errorf("got %q", got)
	}
}

// Somebody who watched and then gets a position has a workstation of their
// own, and not that of the one they watched.
func TestKeyUpWorkstations(t *testing.T) {
	pos := func(ids ...sim.TCP) []sim.TCP { return ids }
	host := &lobbyPlayer{LobbyPlayer: LobbyPlayer{ID: 1, Host: true, Positions: pos("1E", "1V")}}
	other := &lobbyPlayer{LobbyPlayer: LobbyPlayer{ID: 2, Observer: true, Watch: "1E"}}
	l := &lobby{players: []*lobbyPlayer{host, other}}
	for _, id := range pos("1E", "1W", "1V") {
		l.state.Order = append(l.state.Order, LobbyPosition{ID: id, Group: "TRACON"})
	}
	l.pickTCWs()
	if host.TCW != "1E" {
		t.Fatalf("host at %q", host.TCW)
	}
	other.TCW, other.watching = host.TCW, true // as observers does

	other.Observer, other.Watch, other.Positions = false, "", pos("1W")
	l.pickTCWs()
	if host.TCW != "1E" || other.TCW != "1W" {
		t.Errorf("host at %q, other at %q", host.TCW, other.TCW)
	}
	// And one keeps it, whatever else is handed over.
	host.Positions, other.Positions = pos("1V"), pos("1E", "1W")
	l.pickTCWs()
	if host.TCW != "1E" || other.TCW != "1W" {
		t.Errorf("after the handover: host at %q, other at %q", host.TCW, other.TCW)
	}
}
