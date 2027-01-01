// sim/keyup_cabflights.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the IFR flights of the tower cab are real ones (Sam, 31-12): vice's
// record of the flights at Memphis has the callsign, the type and the other
// airport of each, and vice finds the route such a flight files. The sim
// draws from the flights around the same time of day, in the days around
// the date of the session, so that a night has the FedEx push and an
// afternoon the airlines.

import (
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/traffic"
	"github.com/mmp/vice/util"
)

// cabFlights are the flights to draw from, by who flies them (keyUpMixOf).
type cabFlights struct {
	departures, arrivals map[string][]traffic.Flight
}

// keyUpMixOf is the group of the traffic mix a flight is in: AIR, FDX, CGO
// or GA.
func keyUpMixOf(callsign, aircraftType string) string {
	switch k := cabKindOf(callsign, aircraftType); k {
	case "FEED":
		return "FDX"
	case "UPS":
		return "CGO"
	case "MIL":
		return "GA"
	default:
		return k
	}
}

// keyUpDrawMix draws a group by its share; "" without a mix.
func (s *Sim) keyUpDrawMix(mix map[string]float32) string {
	total := float32(0)
	for _, w := range mix {
		total += w
	}
	x := s.Rand.Float32() * total
	for _, k := range util.SortedMapKeys(mix) {
		if x -= mix[k]; x < 0 {
			return k
		}
	}
	return ""
}

// sampleScenarioDeparture samples a departure of the scenario, with the
// airport's mix of airlines, freighters and the rest (Sam, 1-1).
func (s *Sim) sampleScenarioDeparture(airport av.ICAOAirportCode, runway av.RunwayID, category string,
	t Time) (ScheduledDeparture, bool) {
	want := ""
	if a := KeyUpCabOf(airport); a != nil {
		want = s.keyUpDrawMix(a.Mix)
	}
	var some ScheduledDeparture
	found := false
	for range 24 {
		dep, ok := s.sampleAnyScenarioDeparture(airport, runway, category, t)
		if want == "" {
			return dep, ok
		}
		if ok {
			some, found = dep, true
			if keyUpMixOf(dep.Callsign, dep.AircraftType) == want {
				return dep, true
			}
		}
	}
	return some, found
}

// cabRealFlights reads the flights once.
func (s *Sim) cabRealFlights(cab *KeyUpCab) *cabFlights {
	if s.cabFlights != nil {
		return s.cabFlights
	}
	s.cabFlights = &cabFlights{departures: make(map[string][]traffic.Flight), arrivals: make(map[string][]traffic.Flight)}
	at := map[av.ICAOAirportCode]bool{cab.Airport: true}
	now := s.State.SimTime.Time()
	all, err := traffic.ReadFlightDataCellsAround(util.GetResourcesFS(), traffic.FlightDataCells(at), now)
	if err != nil {
		s.lg.Warnf("%s: no flight data: %v", cab.Airport, err)
		return s.cabFlights
	}
	// Around the same time of day; for a group with too few flights then,
	// like the airlines in the middle of the night, from a longer part of it.
	enough := map[string]int{"AIR": 80, "FDX": 25, "CGO": 10, "GA": 25}
	for _, window := range []time.Duration{90 * time.Minute, 5 * time.Hour, 12 * time.Hour} {
		departures, arrivals := make(map[string][]traffic.Flight), make(map[string][]traffic.Flight)
		for day := -7; day <= 7; day++ {
			t := now.AddDate(0, 0, day)
			for _, f := range traffic.SelectFlights(all, at, at, db.DB.Airlines, t.Add(-window), t.Add(window)) {
				if _, ok := db.DB.AircraftPerformance[f.AircraftType]; !ok || f.Other == cab.Airport || !cabKnownOperator(f.Callsign) {
					continue
				}
				k := keyUpMixOf(f.Callsign, f.AircraftType)
				if f.Departure {
					departures[k] = append(departures[k], f)
				} else {
					arrivals[k] = append(arrivals[k], f)
				}
			}
		}
		for k, n := range enough {
			if len(s.cabFlights.departures[k]) < n {
				s.cabFlights.departures[k] = departures[k]
			}
			if len(s.cabFlights.arrivals[k]) < n {
				s.cabFlights.arrivals[k] = arrivals[k]
			}
		}
	}
	return s.cabFlights
}

// cabKnownOperator reports whether controllers would know the callsign: an
// airline, a freighter or a charter operator of the tables in keyup_cab.go,
// or a registration (Sam, 1-1: who is FTD?).
func cabKnownOperator(callsign string) bool {
	if len(callsign) < 4 {
		return false
	}
	if callsign[0] == 'N' && callsign[1] >= '0' && callsign[1] <= '9' {
		return true
	}
	_, ok := cabKinds[callsign[:3]]
	return ok || strings.Contains(cabPassenger, callsign[:3]+" ")
}

// cabDrawFlight draws a flight with the airport's mix; ok is false if there
// are none.
func (s *Sim) cabDrawFlight(cab *KeyUpCab, pools map[string][]traffic.Flight) (traffic.Flight, bool) {
	pool := pools[s.keyUpDrawMix(cab.at().Mix)]
	if len(pool) == 0 {
		pool = pools["AIR"]
	}
	if len(pool) == 0 {
		return traffic.Flight{}, false
	}
	return pool[s.Rand.Intn(len(pool))], true
}

// cabCallsignFree reports whether no aircraft or flight plan has the
// callsign.
func (s *Sim) cabCallsignFree(callsign string) bool {
	if _, ok := s.Aircraft[av.ADSBCallsign(callsign)]; ok {
		return false
	}
	return s.STARSComputer.lookupFlightPlanByACID(ACID(callsign)) == nil
}

// cabRealDeparture makes a departure, or nil if this one can't be flown. It
// is one of the real flights; without any (the flight data is not in every
// copy of the resources) the airline, the type and the destination are the
// scenario's. The route is what such a flight really files, and the runway
// the one for its direction.
func (s *Sim) cabRealDeparture(cab *KeyUpCab) (*Aircraft, string) {
	var f ScheduledFlight
	if r, ok := s.cabDrawFlight(cab, s.cabRealFlights(cab).departures); ok {
		f = ScheduledFlight{Callsign: r.Callsign, AircraftType: r.AircraftType, ArrivalAirport: r.Other, Day: r.Day, Minute: r.Minute}
	} else if f = s.cabScenarioFlight(cab); f.Callsign == "" {
		return nil, ""
	}
	if !s.cabCallsignFree(f.Callsign) {
		return nil, ""
	}
	f.DepartureAirport, f.Source, f.SpawnTime = cab.Airport, TrafficSourceHistorical, s.State.SimTime
	e := ScheduledDeparture{ScheduledFlight: f}
	runway, categories, choice, err := s.State.resolvePublishedDepartureRunway(&e, s.routedPairsIndex(), s.DepartureState[cab.Airport])
	if err != nil {
		return nil, ""
	}
	// The preferred runway for its SID, where the scenario has another.
	if want := av.RunwayID(cab.preferredFor(choice.candidate.dep.Exit.Base())); want != "" && want != runway {
		if enabled := s.State.LaunchConfig.DepartureEnabled[cab.Airport][want]; len(enabled) > 0 {
			if ac, err := s.createPublishedIFRDeparture(e, want, append(util.SortedMapKeys(enabled), categories...)); err == nil {
				return ac, string(want)
			}
		}
	}
	ac, err := s.createPublishedIFRDeparture(e, runway, categories)
	if err != nil {
		return nil, ""
	}
	return ac, string(runway.Base())
}

// cabScenarioFlight is an airline, a type and a destination of the scenario.
func (s *Sim) cabScenarioFlight(cab *KeyUpCab) ScheduledFlight {
	// Each runway and category as often as the scenario has it.
	var dr DepartureRunway
	total := float32(0)
	for _, r := range s.State.DepartureRunways {
		if r.Airport == cab.Airport {
			if total += max(r.DefaultRate, 0.1); s.Rand.Float32()*total < max(r.DefaultRate, 0.1) {
				dr = r
			}
		}
	}
	if total == 0 {
		return ScheduledFlight{}
	}
	e, ok := s.sampleScenarioDeparture(cab.Airport, dr.Runway, dr.Category, s.State.SimTime)
	if !ok {
		return ScheduledFlight{}
	}
	return e.ScheduledFlight
}

// cabFiledRoute is the route an arrival filed.
func (s *Sim) cabFiledRoute(from, to av.ICAOAirportCode, aircraftType string) string {
	hour, known := s.State.localHour(from)
	route := ""
	if routes := realDepartureRoutes(from, to, aircraftType, hour, known); len(routes) > 0 {
		route = routes[0].route
	}
	if engineTypeFor(aircraftType) != "J" {
		return route
	}
	// A jet files an arrival. Some of the routes in the data end well before
	// it, as in "SOT SYI" from Winston-Salem to Memphis (Sam, 1-1).
	stars := db.DB.Airports[to].STARs
	for _, f := range strings.Fields(route) {
		for name := range stars {
			if av.ProcedureBase(f) == av.ProcedureBase(name) {
				return route
			}
		}
	}
	if star := cabStarFrom(from, to); star != "" {
		return star
	}
	return route
}

// cabJetStars are the arrivals that jets file to the usual runways: MONAA and
// CONDR at Memphis are for 27 and 9.
var cabJetStars = map[av.ICAOAirportCode][]string{
	"KMEM": {"BLUZZ", "VANZE", "BRBBQ", "HOBRK"},
	"KBNA": {"RYYMN", "CHSNE", "PASLY", "SWFFT"},
}

// cabStarFrom is the transition and the arrival that lie best for a flight:
// of the ones that are about as short, the one that begins farthest out.
func cabStarFrom(from, to av.ICAOAirportCode) string {
	org, ok := db.DB.Airports[from]
	if !ok {
		return ""
	}
	dest := db.DB.Airports[to]
	type way struct {
		route    string
		left, nm float32
	}
	var ways []way
	short := float32(1e9)
	for name, star := range util.SortedMap(dest.STARs) {
		if !slices.Contains(cabJetStars[to], av.ProcedureBase(name)) {
			continue
		}
		for tr := range util.SortedMap(star.Transitions) {
			at, ok := db.DB.LookupWaypoint(tr)
			if !ok {
				continue // a runway transition
			}
			w := way{route: tr + " " + name, left: math.NMDistance2LL(at, dest.Location)}
			w.nm = math.NMDistance2LL(org.Location, at) + w.left
			ways, short = append(ways, w), min(short, w.nm)
		}
	}
	best := way{}
	for _, w := range ways {
		if w.nm < short+12 && w.left > best.left {
			best = w
		}
	}
	return best.route
}
