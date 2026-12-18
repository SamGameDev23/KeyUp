// sim/keyup_rewind.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: rewinding the sim (Sam, 15-12). Every keyUpSnapEvery of sim time
// the sim is saved, as it is for "Continue" (JSON) but without what never
// changes (the airports and inbound flows), compressed, and the
// last few minutes of those are kept; KeyUpRewind goes back to one of
// them. Used after a loss of separation (keyup_separation.go): "Rewind
// 2:00".

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/klauspost/compress/s2"
)

const (
	keyUpSnapEvery = 10 * time.Second
	keyUpSnapKeep  = 4 * time.Minute
)

// keyUpSnap is the sim as it was at a time.
type keyUpSnap struct {
	t    Time
	data []byte // the sim as JSON, s2-compressed
}

// keyUpSnaps are a sim's snapshots, oldest first. They are compressed in
// the background, hence the mutex.
type keyUpSnaps struct {
	mu    sync.Mutex
	snaps []keyUpSnap
	last  Time
	gen   int // one more at each rewind: a snapshot still being compressed then is dropped
}

// keyUpSnapshot saves the sim if it is time to; called from keyUpUpdate
// with the sim held.
func (s *Sim) keyUpSnapshot() {
	if s.State.Paused || s.prespawn {
		return
	}
	if s.keyUpRewind == nil {
		s.keyUpRewind = &keyUpSnaps{}
	}
	ks := s.keyUpRewind
	now := s.State.SimTime
	if !ks.last.IsZero() && now.Sub(ks.last) < keyUpSnapEvery {
		return
	}
	ks.last = now
	// The airports (their approaches, departures, runways) and the inbound
	// flows do not change during a sim, and are most of it (5.6 of 6.6
	// MB): they stay out, and a rewind keeps the running sim's (Sam,
	// 18-12: on a slow laptop the snapshot held the sim up to 3 seconds).
	st := s.State
	airports, flows := st.Airports, st.InboundFlows
	st.Airports, st.InboundFlows = nil, nil
	b, err := json.Marshal(s)
	st.Airports, st.InboundFlows = airports, flows
	if err != nil {
		s.lg.Warnf("rewind snapshot: %v", err)
		return
	}
	ks.mu.Lock()
	gen := ks.gen
	ks.mu.Unlock()
	go func() {
		c := s2.Encode(nil, b)
		ks.mu.Lock()
		defer ks.mu.Unlock()
		if ks.gen != gen {
			return
		}
		ks.snaps = append(ks.snaps, keyUpSnap{t: now, data: c})
		for len(ks.snaps) > 1 && now.Sub(ks.snaps[0].t) > keyUpSnapKeep {
			ks.snaps = ks.snaps[1:]
		}
	}()
}

// KeyUpRewindAvailable is how far back the sim can be rewound, at most
// want: to the latest snapshot at least want ago, else the oldest one.
func (s *Sim) KeyUpRewindAvailable(want time.Duration) time.Duration {
	if snap, ok := s.keyUpRewindTarget(want); ok {
		return s.State.SimTime.Sub(snap.t)
	}
	return 0
}

func (s *Sim) keyUpRewindTarget(want time.Duration) (keyUpSnap, bool) {
	ks := s.keyUpRewind
	if ks == nil {
		return keyUpSnap{}, false
	}
	ks.mu.Lock()
	defer ks.mu.Unlock()
	if len(ks.snaps) == 0 {
		return keyUpSnap{}, false
	}
	target := ks.snaps[0]
	for _, sn := range ks.snaps {
		if s.State.SimTime.Sub(sn.t) >= want {
			target = sn
		}
	}
	return target, true
}

// KeyUpRewind puts the sim back as it was about want ago, paused, so that
// the controller can look at the traffic first. The sim's identity (its
// event stream, publications, sign-ons, weather) stays as it is; only what
// a saved sim holds goes back.
func (s *Sim) KeyUpRewind(want time.Duration) (time.Duration, error) {
	snap, ok := s.keyUpRewindTarget(want)
	if !ok {
		return 0, fmt.Errorf("nothing to rewind to yet")
	}
	b, err := s2.Decode(nil, snap.data)
	if err != nil {
		return 0, err
	}
	ns := &Sim{}
	if err := json.Unmarshal(b, ns); err != nil {
		return 0, err
	}
	back := s.State.SimTime.Sub(snap.t)

	// What is not saved, carried over from the running sim.
	ns.lg = s.lg
	ns.eventStream = s.eventStream
	ns.pubGen, ns.pubCh, ns.simDoneCh, ns.lastPublishTime = s.pubGen, s.pubCh, s.simDoneCh, s.lastPublishTime
	ns.State.GenerationIndex = s.State.GenerationIndex
	ns.State.Airports, ns.State.InboundFlows = s.State.Airports, s.State.InboundFlows // not in the snapshot
	ns.wxProvider, ns.wxModel = s.wxProvider, s.wxModel
	ns.traces = s.traces
	ns.waypointCommands = s.waypointCommands
	ns.keyUpCenterOIs = s.keyUpCenterOIs
	ns.bravoAirspace, ns.vfrAirspace, ns.terrain = s.bravoAirspace, s.vfrAirspace, s.terrain
	ns.vfrTerminalAlts, ns.vfrTakeoffs = s.vfrTerminalAlts, s.vfrTakeoffs
	ns.textRand = s.textRand
	ns.pausedByServer = s.pausedByServer
	ns.lastSTTCommands = make(map[TCW]*lastSTTCommand)
	ns.lastSimUpdateTime, ns.lastControlCommandTime = time.Now(), time.Now()
	if ns.Rand == nil {
		ns.Rand = s.Rand
	}

	// The snapshots after the one gone back to are of a future that is no
	// more.
	ks := s.keyUpRewind
	ks.mu.Lock()
	for len(ks.snaps) > 0 && ks.snaps[len(ks.snaps)-1].t.After(snap.t) {
		ks.snaps = ks.snaps[:len(ks.snaps)-1]
	}
	ks.last = snap.t
	ks.gen++
	ks.mu.Unlock()
	ns.keyUpRewind = ks

	*s = *ns
	s.State.Paused = true
	s.keyUpLOSActive = false
	s.eventStream.Post(Event{
		Type:        StatusMessageEvent,
		WrittenText: fmt.Sprintf("Rewound %s. Press Ctrl+P to resume.", keyUpDuration(back)),
	})
	s.publish()
	return back, nil
}

// keyUpDuration is a duration as "2:00".
func keyUpDuration(d time.Duration) string {
	secs := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}
