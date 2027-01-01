// sim/keyup_cabwake.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: wake turbulence behind departures in the tower cab, 7110.65 3-9-6
// and 3-9-7: minutes behind the last departure of the same runway, and of a
// parallel runway less than 2,500 feet away; a minute more from an
// intersection. Radar separation will do instead from the full length
// (3-9-6e).

import (
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
)

// cabWakeMinutes is the time behind a leader of wake category lead.
func cabWakeMinutes(lead, cwt string, parallel, intersection bool) int {
	more := 0
	if intersection {
		more = 1
	}
	switch {
	case lead == "" || cwt == "":
		return 0
	case lead == "A" && cwt > "A":
		return 3 + more
	case (lead == "B" || lead == "D") && cwt > "A":
		return 2 + more
	case lead == "C" && cwt > "D":
		return 2 + more
	case lead == "E" && cwt == "I" && !parallel:
		return 2 + more
	case (lead == "F" || lead == "G" || lead == "H") && cwt == "I" && intersection && !parallel:
		return 3
	}
	return 0
}

// cabWake is what a departure has to wait for.
type cabWake struct {
	last         CabDeparted
	need, left   time.Duration
	parallel     string // the other runway, if the leader used that
	intersection bool
}

// cabWakeFor finds the wake turbulence interval that an aircraft has left,
// the longest one; none is left if need is 0.
func (s *Sim) cabWakeFor(cab *KeyUpCab, sf *Surface, ac *Aircraft) cabWake {
	c := ac.Cab
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return cabWake{}
	}
	u := far.sub(thr).scale(1 / rw.length())
	n := FeetPt{u[1], -u[0]}
	// From an intersection: it enters well down the runway.
	entry := c.P
	if h, last, ok := c.nextHold(sf); ok && last {
		entry, _ = c.Path.at(h.D)
	}
	intersection := entry.sub(thr).dot(u) > 900
	cwt := db.DB.AircraftPerformance[ac.AircraftType].Category.CWT
	var worst cabWake
	for strip, last := range cab.LastDeparture {
		if last.Callsign == ac.ADSBCallsign {
			continue
		}
		w := cabWake{last: last, intersection: intersection}
		if strip != rw.ID {
			o := sf.strip(strip)
			if o == nil {
				continue
			}
			d := o.Ends[1].P.sub(o.Ends[0].P)
			if cross := d.dot(n) / o.length(); cabAbs(cross) > 0.1 || cabAbs(o.Ends[0].P.sub(thr).dot(n)) >= 2500 {
				continue // not a close parallel
			}
			w.parallel = strip
		}
		w.need = time.Duration(cabWakeMinutes(last.CWT, cwt, w.parallel != "", intersection)) * time.Minute
		if w.need == 0 {
			continue
		}
		w.left = w.need - s.State.SimTime.Sub(last.Time)
		if lead, ok := s.Aircraft[last.Callsign]; ok && !intersection {
			if miles := av.CWTDirectlyBehindSeparation(last.CWT, cwt); miles > 0 && sf.ToFeet(lead.Position()).dist(c.P) > miles*feetPerNM {
				w.left = 0
			}
		}
		if w.left > worst.left {
			worst = w
		}
	}
	return worst
}

func (sf *Surface) strip(id string) *SurfaceRunway {
	for i := range sf.Runways {
		if sf.Runways[i].ID == id {
			return &sf.Runways[i]
		}
	}
	return nil
}

// cabDepartureWait is how long the sim's local holds a departure behind the
// others: a mile of radar separation, and the wake.
func (s *Sim) cabDepartureWait(cab *KeyUpCab, sf *Surface, ac *Aircraft) time.Duration {
	left := s.cabWakeFor(cab, sf, ac).left
	if last, ok := cab.LastDeparture[sf.StripOf(ac.Cab.Runway)]; ok {
		left = max(left, 65*time.Second-s.State.SimTime.Sub(last.Time))
	}
	return left
}
