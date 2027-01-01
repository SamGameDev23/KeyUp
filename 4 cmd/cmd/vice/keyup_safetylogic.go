// cmd/vice/keyup_safetylogic.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the ASDE-X's runway status and safety logic: the hold bars, which
// come on for the taxiways ahead of an aircraft that lands or takes off,
// and the alerts. It works from the targets only, as the real one does, not
// from what aircraft were cleared to do. How it behaves follows the CRC
// documentation and Sam's recordings of it (31-12).

import (
	"encoding/binary"
	gomath "math"
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/platform/audio"
	"github.com/mmp/vice/sim"
)

const (
	safetyBarsRange  = 6100 // feet from the threshold at which an arrival lights the hold bars
	safetyAlertRange = 3500 // and at which an occupied runway is alerted
	safetyRollSpeed  = 35   // knots along the runway: taking off or landing
)

// safetyAlert is an alert on the display.
type safetyAlert struct {
	Runway string
	Who    []av.ADSBCallsign
	Text   string
	Since  time.Time
}

func (a safetyAlert) key() string {
	s := a.Runway + a.Text
	for _, w := range a.Who {
		s += string(w)
	}
	return s
}

// safetyUse is an aircraft that lands on, takes off from, or is on a runway.
type safetyUse struct {
	t       sim.CabTarget
	along   float32 // feet from the threshold of the end it uses, negative on final
	moving  bool    // landing or taking off
	arrival bool    // still in the air on its way in
	end     string
}

type safetyLogic struct {
	towerOn  bool // tower configuration TOWER: alerts for all runways
	config   int  // index into safetyConfigs
	closed   map[string]bool
	inhibit  map[av.ADSBCallsign]bool
	arrOff   map[string]bool // arrival alerts off for a strip
	alerts   []safetyAlert
	count    int // the alerts so far
	silenced map[string]bool
	bars     map[int]bool // hold bars that are on, by index into cabMaps.holdBars
	flying   map[av.ADSBCallsign]string
	volume   int
	sound    int
	hasSound bool
	lastTone time.Time
}

// safetyConfigs are Memphis' runway configurations, as in its vNAS data.
var safetyConfigs = []string{"NORTH27", "NORTH9", "SOUTH27", "SOUTH9", "LIMITED"}

func makeSafetyLogic() *safetyLogic {
	return &safetyLogic{towerOn: true, closed: make(map[string]bool), inhibit: make(map[av.ADSBCallsign]bool),
		arrOff: make(map[string]bool), silenced: make(map[string]bool), bars: make(map[int]bool), flying: make(map[av.ADSBCallsign]string), volume: 99}
}

// usesOf finds the aircraft on, landing on, or taking off from a runway.
func (s *safetyLogic) usesOf(rw *sim.SurfaceRunway, targets []sim.CabTarget, elevation float32) []safetyUse {
	a, b := rw.Ends[0].P, rw.Ends[1].P
	hdg := float32(gomath.Atan2(float64(b[0]-a[0]), float64(b[1]-a[1])) * 180 / gomath.Pi)
	var uses []safetyUse
	for _, t := range targets {
		along, off := rw.Along(t.P)
		d := float32(gomath.Mod(float64(t.Hdg-hdg)+540, 360)) - 180
		end := 0
		if d > 90 || d < -90 {
			end = 1
			along = rw.Length() - along
			d = float32(gomath.Mod(float64(d)+360, 360)) - 180
		}
		aligned := d > -20 && d < 20
		u := safetyUse{t: t, along: along, end: rw.Ends[end].ID}
		on := rw.Contains(t.P, 20)
		// The nose or the tail on it counts, too.
		if !on && !t.Airborne && !t.Stand {
			sn, cs := gomath.Sincos(float64(t.Hdg) * gomath.Pi / 180)
			for _, k := range []float32{1, -1} {
				on = on || rw.Contains(sim.FeetPt{t.P[0] + k*t.Half*float32(sn), t.P[1] + k*t.Half*float32(cs)}, 0)
			}
		}
		switch {
		case t.Airborne && aligned && along < 0 && along > -2.2*6076 && off > -900 && off < 900 && t.Alt < elevation+950:
			u.arrival, u.moving = true, true
			uses = append(uses, u)
		case t.Airborne && aligned && on && t.Alt < elevation+320:
			u.moving = true
			uses = append(uses, u)
		case !t.Airborne && on:
			// Once landing or taking off it stays so until it is off the
			// runway or slow.
			if aligned && t.GS > safetyRollSpeed {
				s.flying[t.Callsign] = rw.ID
			} else if t.GS < 12 {
				delete(s.flying, t.Callsign)
			}
			u.moving = s.flying[t.Callsign] == rw.ID
			uses = append(uses, u)
		}
	}
	return uses
}

// update finds the hold bars and the alerts. alerting is false while the sim
// works the tower: what its controller does is no alert for anyone.
func (s *safetyLogic) update(m *cabMaps, targets []sim.CabTarget, now time.Time, alerting bool) {
	clear(s.bars)
	if m.sf.SAID {
		s.alerts = nil // no safety logic (BNA SOP 3-1-3b)
		return
	}
	var alerts []safetyAlert
	add := func(rwy, text string, who ...sim.CabTarget) {
		var cs []av.ADSBCallsign
		for _, t := range who {
			if s.inhibit[t.Callsign] || t.Standby {
				return
			}
			cs = append(cs, t.Callsign)
		}
		alerts = append(alerts, safetyAlert{Runway: rwy, Who: cs, Text: text, Since: now})
	}
	for i := range m.sf.Runways {
		rw := &m.sf.Runways[i]
		uses := s.usesOf(rw, targets, m.sf.Elevation)
		for _, u := range uses {
			if !u.moving || u.arrival && u.along < -safetyBarsRange {
				continue
			}
			// The hold bars ahead of it.
			for j, hb := range m.holdBars {
				if hb.strip != rw.ID {
					continue
				}
				d0, _ := rw.Along(hb.a)
				d1, _ := rw.Along(hb.b)
				if u.end == rw.Ends[1].ID {
					d0, d1 = rw.Length()-d1, rw.Length()-d0
				}
				if max(d0, d1) > u.along {
					s.bars[j] = true
				}
			}
		}
		if safetyConfigs[s.config] == "LIMITED" {
			for _, u := range uses {
				if alerting && s.closed[rw.ID] && u.moving && (!u.arrival || u.along > -safetyAlertRange) {
					add(u.end, "CLOSED RUNWAY", u.t)
				}
			}
			continue
		}
		if !s.towerOn || !alerting {
			continue
		}
		for j, u := range uses {
			if !u.moving {
				continue
			}
			if u.arrival && (u.along < -safetyAlertRange || s.arrOff[rw.ID]) {
				continue
			}
			if s.closed[rw.ID] {
				add(u.end, "CLOSED RUNWAY", u.t)
			}
			for k, o := range uses {
				if k == j || o.arrival {
					continue
				}
				// Distance along the runway from u to o, in u's direction.
				at := o.along
				if o.end != u.end {
					at = rw.Length() - o.along
				}
				if at < u.along {
					continue // behind it
				}
				if o.moving && o.end == u.end {
					// One ahead that is itself on its way: only when it is
					// slower and close, or still rolling out before an
					// arrival or a departure.
					if o.t.Airborne || u.t.GS <= o.t.GS && !u.arrival {
						continue
					}
				}
				if o.moving && o.end != u.end && k < j {
					continue // the pair was seen already
				}
				text := "RWY OCCUPIED"
				if u.arrival {
					text = "RWY OCCUPIED, GO AROUND"
				}
				add(u.end, text, u.t, o.t)
			}
		}
	}
	// Keep when each began, and at most five.
	for i := range alerts {
		if k := slices.IndexFunc(s.alerts, func(a safetyAlert) bool { return a.key() == alerts[i].key() }); k >= 0 {
			alerts[i].Since = s.alerts[k].Since
		} else {
			s.count++
		}
	}
	slices.SortStableFunc(alerts, func(a, b safetyAlert) int { return a.Since.Compare(b.Since) })
	s.alerts = alerts[:min(len(alerts), 5)]
	for k := range s.silenced {
		if !slices.ContainsFunc(s.alerts, func(a safetyAlert) bool { return a.key() == k }) {
			delete(s.silenced, k)
		}
	}
	for cs := range s.flying {
		if !slices.ContainsFunc(targets, func(t sim.CabTarget) bool { return t.Callsign == cs && !t.Airborne }) {
			delete(s.flying, cs)
		}
	}
}

// involved reports whether the aircraft is in an alert.
func (s *safetyLogic) involved(cs av.ADSBCallsign) bool {
	return slices.ContainsFunc(s.alerts, func(a safetyAlert) bool { return slices.Contains(a.Who, cs) })
}

func (s *safetyLogic) silence() {
	for _, a := range s.alerts {
		s.silenced[a.key()] = true
	}
}

// ring sounds the alert until it is silenced or over.
func (s *safetyLogic) ring(p platform.Platform, paused bool) {
	if s.volume < 2 || paused || time.Since(s.lastTone) < 1100*time.Millisecond ||
		!slices.ContainsFunc(s.alerts, func(a safetyAlert) bool { return !s.silenced[a.key()] }) {
		return
	}
	s.tone(p)
}

func (s *safetyLogic) tone(p platform.Platform) {
	if !s.hasSound {
		s.hasSound = true
		s.sound = -1
		if id, err := p.AddPCM(safetyTone(), audio.SampleRate); err == nil {
			s.sound = id
		}
	}
	if s.sound >= 0 {
		p.PlayAudioOnce(s.sound)
	}
	s.lastTone = time.Now()
}

// safetyTone is the alert's sound: two short high notes and a lower one.
func safetyTone() []byte {
	rate := float64(audio.SampleRate)
	var pcm []byte
	for _, n := range []struct{ freq, dur float64 }{{1175, 0.13}, {0, 0.04}, {1175, 0.13}, {0, 0.04}, {880, 0.26}} {
		total := int(n.dur * rate)
		for i := range total {
			t := float64(i) / rate
			env := min(1, min(t, n.dur-t)/0.008)
			v := 0.0
			if n.freq > 0 {
				v = (gomath.Sin(2*gomath.Pi*n.freq*t) + 0.35*gomath.Sin(4*gomath.Pi*n.freq*t)) * 0.3 * env
			}
			pcm = binary.LittleEndian.AppendUint16(pcm, uint16(int16(v*32767)))
		}
	}
	return pcm
}

// alertLines are the lines of an alert's box.
func (a safetyAlert) lines() []string {
	var who []string
	for _, w := range a.Who {
		who = append(who, string(w))
	}
	return []string{"RWY " + a.Runway, strings.Join(who, ", "), a.Text}
}
