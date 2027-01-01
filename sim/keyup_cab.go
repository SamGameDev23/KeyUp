// sim/keyup_cab.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the tower cab (Sam, 31-12): ground and local control at an airport
// KeyUp has a surface for (keyup_surface.go), Memphis first. A sim whose
// human position is a cab position runs its own traffic: aircraft park,
// push back, taxi over the taxiways, hold short, line up, take off, land,
// turn off and taxi in, and VFR aircraft fly the traffic pattern.
//
// This file has the state and the traffic; keyup_cabground.go moves
// aircraft on the surface, keyup_cabair.go those near the airport,
// keyup_cabradio.go has what is said, keyup_cabai.go works the position
// the controller did not take.

import (
	"log/slog"
	gomath "math"
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/util"
)

// CabPhase is where an aircraft is between its parking position and the
// air.
type CabPhase int

const (
	CabParked    CabPhase = iota // at its parking position, transponder off
	CabPushing                   // being pushed back
	CabPushed                    // off the parking position, waits for its taxi clearance
	CabTaxi                      // on its way to the runway
	CabHoldShort                 // holds short of the runway it departs from
	CabLineUp                    // on its way on to the runway
	CabLinedUp                   // lined up and waiting
	CabRoll                      // on its takeoff roll
	CabClimb                     // IFR departure in the air
	CabFinal                     // IFR arrival on final
	CabRollout                   // landed, on its way to a turnoff
	CabClear                     // clear of the runway, waits for taxi instructions
	CabTaxiIn                    // on its way to parking
	CabArrived                   // parked
	CabGoAround                  // IFR arrival going around
	CabVFR                       // VFR in the air
)

// KeyUpCabRates is the traffic of a cab sim, set in New simulation and in
// Launch control.
type KeyUpCabRates struct {
	// Spacing is the distance between arrivals on a final, in nm. A tower
	// controller sees spacing, not arrivals per hour (Sam, 31-12).
	Spacing float32
	// Departures, VFROut and VFRIn are aircraft per hour.
	Departures, VFROut, VFRIn float32
	// Transitions are the VFR aircraft per hour that only want to go through
	// the Class B.
	Transitions float32
	// Pattern is the share of the VFR aircraft that come for touch-and-goes,
	// Helicopters the share that are helicopters, 0 to 1.
	Pattern, Helicopters float32
	// Runway27 is the share of the arrivals that land on 27, 0 to 1.
	Runway27 float32
}

// DefaultCabRates is the traffic a cab scenario starts with.
func DefaultCabRates() KeyUpCabRates {
	return KeyUpCabRates{Spacing: 7, Departures: 24, VFROut: 3, VFRIn: 3, Transitions: 1, Pattern: 0.25, Helicopters: 0.15}
}

// KeyUpCab is the state of a cab sim.
type KeyUpCab struct {
	Airport av.ICAOAirportCode
	North   bool
	// GroundPos and TowerPos are the positions pilots call; UserGround and
	// UserTower say which of them the controller works.
	GroundPos, TowerPos   TCP
	UserGround, UserTower bool
	// Cover is the position that works each of the cab's, Owner the
	// controller at it, "" for the sim (keyup_cabpos.go).
	Cover map[TCP]TCP
	Owner map[TCP]TCW
	a     *KeyUpCabAreas

	Started                        bool
	NextDeparture, NextIn, NextOut Time
	NextTransition                 Time
	NextGround                     Time            // when the next one may call ground
	StandFree                      map[string]Time // when a stand may be used again

	// LastDeparture is the last aircraft that took off from each strip.
	LastDeparture map[string]CabDeparted

	Counts CabCounts

	// Crossings is what ground and local agreed on the landline
	// (keyup_cabline.go), Initials the other position's.
	Crossings []*CabCrossing
	Initials  string
	// Release is what became of the automatic releases after a go-around,
	// DepInitials departure's.
	Release     CabRelease
	DepInitials string
	// Combined: the TRACON is worked in the same sim: its arrivals land here
	// and it gets the departures (keyup_cabtracon.go).
	Combined bool
	// plans are the ways tried for aircraft at the gates in this second.
	planned Time
	plans   int
	// Resolve is what Continue does after a pause (keyup_cabcoach.go).
	Resolve *CabResolve
	// Talk is when somebody talked on the frequencies, in the last minute;
	// LineUntil is how long the pilots leave the controller to the landline.
	Talk      []Time
	LineUntil Time
	// Facing and Warned are the aircraft that were found head to head.
	Facing map[string]Time
	Warned map[string]bool
}

// CabCounts is what the session's debrief shows.
type CabCounts struct {
	Landed, Departed, TouchGoes, GoArounds int
	// Unplanned are the aircraft the sim's ground had no good way for,
	// Removed those it had to take away (for the tests).
	Unplanned, Removed int
}

// CabDeparted is an aircraft that took off.
type CabDeparted struct {
	Callsign av.ADSBCallsign
	Time     Time
	CWT      string
	Course   float32
}

// KeyUpCabAC is an aircraft's state in a cab sim.
type KeyUpCabAC struct {
	Phase CabPhase
	Since Time // when the phase began
	Alert int  // seconds of a runway alert (keyup_cabcoach.go)

	// HoldTwyD is where along the path to hold short of HoldTwy, found
	// for holdPath; across are the runways it has just crossed.
	HoldTwyD float32
	holdPath *SurfacePath
	across   []PathHold
	Kind     string
	Stand    string // its parking position
	Size     int
	Half     float32 // half its length, feet

	// On the surface.
	Path      *SurfacePath
	S         float32 // where it is on the path
	V         float32 // knots
	P         FeetPt
	Hdg       float32 // true
	Via       []string
	Runway    string // the runway it departs from or lands on
	Cross     []string
	HoldTwy   string
	HoldPos   bool
	GiveWayTo av.ADSBCallsign
	Follow    av.ADSBCallsign
	// Partial: its way ends on a taxiway and not at a stand; ClearOf is the
	// runway it crosses on it.
	Partial bool
	ClearOf string
	// ClearS is where on its path it is clear of the runway after landing.
	ClearS float32
	// From StraightD to StraightEnd on the path of this length it goes
	// straight ahead, over the hold line (cabStraight).
	StraightD, StraightEnd, StraightLen float32
	PushHeld                            int    // the times its push was put off for the others
	Wants                               string // the runway its pilot asks for, other than its usual one
	// Queued are the instructions it got on the rollout, for when it is clear.
	Queued    []string
	Blocked   int // seconds it has been stopped behind other traffic
	BlockedBy av.ADSBCallsign
	Ignore    av.ADSBCallsign // moves past this one, to get out of a deadlock
	PushHdg   float32         // the heading it is pushed to
	// When the sim works ground (keyup_cabplan.go): whether it has a plan,
	// its way after Path or after the push, who goes before it where their
	// ways meet, and when to try again for a plan.
	Planned bool
	Next    *SurfacePath
	After   []av.ADSBCallsign
	PlanAt  Time
	Held    int  // seconds it waited at a runway for room on the other side
	Abort   bool // takeoff clearance cancelled on the roll

	// Clearances.
	TaxiCleared, LUAW, Takeoff bool
	Land                       string // LAND, TNG, SNG, LOW, OPT
	ExitSide, ExitTwy          string
	Departed                   bool

	// Radio.
	Called   map[string]Time // when the pilot last said something
	Told     map[string]Time // when the controller last told it something
	NextCall Time
	ReadyAt  Time // ready to push, or to taxi from a position without a push
	PowerAt  Time // the transponder comes on
	SwitchAt Time
	SwitchTo TCP
	// SwitchLater: on the other side, or when it holds short, and not now.
	SwitchLater bool
	// OnHeading: departure has it on the runway heading still.
	OnHeading  bool
	SquawkCode av.Squawk // what it was assigned
	RNAVTo     string    // the fix it was told with its takeoff clearance, "?" for one not understood
	Info       string

	// In the air.
	Alt float32
	D   float32 // nm from the threshold, on final
	Lat float32 // feet right of the centerline, side-stepping
	// AltOff is how far it is above the glide path; Flown: vice's navigation
	// flies its go-around (keyup_cabtracon.go).
	AltOff float32
	Flown  bool
	// Level and TopV are the altitude and the speed an arrival of the
	// TRACON came on to the final with, if that was low or slow.
	Level, TopV float32
	Air         CabAir

	// Fix is what the ASDE-X data block shows as the fix: the departure
	// gate, or MEM for an arrival.
	Fix  string
	Dest string
}

const fpsPerKnot = 1.68781

// cabDebug is for the tests.
var cabDebug = func(string, ...any) {}

// cab is the sim's surface; nil if this is no cab sim.
func (s *Sim) cabSurface() *Surface {
	if s.KeyUpCab == nil {
		return nil
	}
	return LoadSurface(s.KeyUpCab.Airport)
}

// keyUpInitCab sets up the cab if the scenario's human positions are cab
// positions.
func (s *Sim) keyUpInitCab(combined bool) {
	f := keyUpFacilities[s.State.Facility]
	if f == nil || f.CabTower == "" {
		return
	}
	dc := s.ScenarioDefaultConsolidation
	tower, ground := dc.IsHumanPosition(ControlPosition(f.CabTower)), dc.IsHumanPosition(ControlPosition(f.CabGround))
	if !tower && !ground && !combined {
		return
	}
	sf := LoadSurface(f.Main)
	if sf == nil {
		s.lg.Errorf("%s: no surface data", f.Main)
		return
	}
	cab := &KeyUpCab{
		Airport: f.Main, TowerPos: TCP(f.CabTower), GroundPos: TCP(f.CabGround),
		UserTower: tower, UserGround: ground, Combined: combined,
		StandFree:     make(map[string]Time),
		LastDeparture: make(map[string]CabDeparted),
	}
	for _, r := range s.State.ArrivalRunways {
		if r.Airport == f.Main && f.Cab != nil && slices.Contains(f.Cab.NorthRunways, r.Runway.Base()) {
			cab.North = true
		}
	}
	s.KeyUpCab = cab
	s.cabCover(cab)
	lc := &s.State.LaunchConfig
	if !cab.Combined {
		// Only the cab's own traffic.
		lc.VFFRequestRate, lc.KeyUpPopupRate, lc.KeyUpDiversionRate, lc.EmergencyAircraftRate = 0, 0, 0, 0
	}
	if s.State.LaunchConfig.KeyUpCab == (KeyUpCabRates{}) {
		s.State.LaunchConfig.KeyUpCab = DefaultCabRates()
	}
}

// IsCab reports whether this is a sim of just the tower cab.
func (s *Sim) IsCab() bool { return s.KeyUpCab != nil && !s.KeyUpCab.Combined }

// arrivalRunways are the runways landed on in this flow.
func (cab *KeyUpCab) arrivalRunways() []string { return cab.at().Arrivals[cab.flow()] }

// keyUpCabUpdate runs the cab for a second of sim time.
func (s *Sim) keyUpCabUpdate() {
	cab, sf := s.KeyUpCab, s.cabSurface()
	if cab == nil || sf == nil {
		return
	}
	if !cab.Started {
		cab.Started = true
		s.cabPopulate(cab, sf)
	}
	s.cabCover(cab)
	s.cabSpawn(cab, sf)
	s.cabFromTRACON(cab, sf)
	for _, cs := range util.SortedMapKeys(s.Aircraft) {
		ac, ok := s.Aircraft[cs]
		if !ok || ac.Cab == nil {
			continue
		}
		s.cabMove(cab, sf, ac)
	}
	for _, cs := range util.SortedMapKeys(s.Aircraft) {
		ac, ok := s.Aircraft[cs]
		if !ok || ac.Cab == nil {
			continue
		}
		for _, step := range []func(){
			func() { s.cabFrequency(cab, ac) }, func() { s.cabPilot(cab, sf, ac) }, func() { s.cabWorkOther(cab, sf, ac) },
		} {
			if ac.Cab != nil { // the TRACON's from here, perhaps
				step()
			}
		}
	}
	s.cabLineUpdate(cab, sf)
	s.cabCheck(cab, sf)
}

func (c *KeyUpCabAC) setPhase(p CabPhase, now Time) {
	c.Phase, c.Since = p, now
}

// onSurface reports whether the aircraft is on the ground.
func (c *KeyUpCabAC) onSurface() bool {
	switch c.Phase {
	case CabClimb, CabFinal, CabGoAround:
		return false
	case CabVFR:
		return c.Air.Leg == LegTouch
	}
	return true
}

// ownsMovement reports whether the cab moves the aircraft, rather than
// vice's navigation.
func (c *KeyUpCabAC) ownsMovement() bool { return c.Phase != CabClimb && !c.Flown }

// cabPlace puts an aircraft where the cab has it.
func (s *Sim) cabPlace(sf *Surface, ac *Aircraft, alt, ias float32) {
	c := ac.Cab
	fs := &ac.Nav.FlightState
	fs.Position = sf.ToLL(c.P)
	fs.Heading = math.TrueToMagnetic(math.TrueHeading(c.Hdg), s.State.MagneticVariation)
	fs.PrevAltitude = fs.Altitude
	fs.Altitude = alt
	fs.IAS, fs.GS = ias, c.V
	c.Alt = alt
}

///////////////////////////////////////////////////////////////////////////
// Traffic

var cabKinds = map[string]string{"FDX": "FDX", "UPS": "CGO", "ABX": "CGO", "GTI": "CGO", "ATN": "CGO", "CKS": "CGO",
	"GEC": "CGO", "BOX": "CGO", "CLX": "CGO", "WGN": "CGO", "RCH": "MIL", "CNV": "MIL", "PAT": "MIL", "MTN": "FEED",
	"CFS": "FEED", "BVN": "FEED", "WIG": "FEED",
	"EJA": "GA", "LXJ": "GA", "EJM": "GA", "XOJ": "GA", "JRE": "GA", "VJA": "GA", "TWY": "GA", "GAJ": "GA", "TMC": "GA"}

// cabKind is who the aircraft parks with.
func cabKind(ac *Aircraft) string { return cabKindOf(string(ac.ADSBCallsign), ac.AircraftType) }

func cabKindOf(cs, aircraftType string) string {
	if len(cs) > 3 {
		if k, ok := cabKinds[cs[:3]]; ok {
			if perf := db.DB.AircraftPerformance[aircraftType]; k == "FDX" && perf.Engine.AircraftType != "J" {
				return "FEED"
			}
			return k
		}
	}
	if cs != "" && cs[0] == 'N' && len(cs) > 1 && cs[1] >= '0' && cs[1] <= '9' {
		return "GA"
	}
	if perf := db.DB.AircraftPerformance[aircraftType]; perf.Engine.AircraftType == "P" {
		return "GA"
	}
	// An airline goes to the terminal; an operator it does not know by its
	// aircraft: a small jet or a turboprop to the FBOs, the others to the
	// cargo ramp.
	if len(cs) > 3 && !strings.Contains(cabPassenger, cs[:3]+" ") {
		if size, _ := cabSize(aircraftType); size <= 1 {
			return "GA"
		}
		return "CGO"
	}
	return "AIR"
}

const cabPassenger = "AAL DAL UAL SWA AAY FFT NKS JBU ASA SKW RPA ENY EDV JIA PDT ASH GJS AWI SCX MXY VXP UCA CPZ QXE KAP BTQ ACA JZA HAL " +
	"WJA WEN VIV POE BAW ICE EIN FWK VTE AMX VOI TSC FLE "

// cabSize is how large an aircraft is, 1 to 5, and half its length in feet.
func cabSize(acType string) (int, float32) {
	perf := db.DB.AircraftPerformance[acType]
	switch perf.Category.CWT {
	case "A", "B":
		return 5, 105
	case "C", "D":
		return 5, 90
	case "E":
		return 4, 80
	case "F":
		return 3, 62
	case "G":
		return 2, 50
	case "H":
		return 2, 30
	}
	return 1, 16
}

// cabStandFor finds a free parking position for the aircraft.
func (s *Sim) cabStandFor(cab *KeyUpCab, sf *Surface, kind, airline string, size int) *SurfaceStand {
	pick := func(match func(st *SurfaceStand) bool) *SurfaceStand { return s.cabFreeStand(cab, sf, match) }
	// An airline at its own gates, as long as there is one.
	if kind == "AIR" && len(airline) >= 3 {
		if st := pick(func(st *SurfaceStand) bool {
			return st.Kind == kind && st.Size >= size && strings.Contains(st.Airlines, airline[:3])
		}); st != nil {
			return st
		}
	}
	if st := pick(func(st *SurfaceStand) bool { return st.Kind == kind && st.Size >= size }); st != nil {
		return st
	}
	if kind == "UPS" || kind == "CGO" {
		if st := pick(func(st *SurfaceStand) bool { return st.Kind == "UPS" || st.Kind == "CGO" }); st != nil {
			return st
		}
	}
	if st := pick(func(st *SurfaceStand) bool { return st.Kind == kind }); st != nil {
		return st
	}
	// Not every airport has a place for each of them.
	if next, ok := map[string]string{"FEED": "CGO", "FDX": "CGO", "MIL": "GA"}[kind]; ok && !slices.ContainsFunc(sf.Stands, func(st SurfaceStand) bool { return st.Kind == kind }) {
		return s.cabStandFor(cab, sf, next, airline, size)
	}
	return nil
}

// cabFreeStand is one of the parking positions that match and that nobody
// has.
func (s *Sim) cabFreeStand(cab *KeyUpCab, sf *Surface, match func(st *SurfaceStand) bool) *SurfaceStand {
	taken := make(map[string]bool)
	for _, ac := range s.Aircraft {
		if ac.Cab != nil && ac.Cab.Stand != "" && (ac.Cab.Phase <= CabPushing || ac.Cab.Phase >= CabFinal && ac.Cab.Phase != CabGoAround) {
			taken[ac.Cab.Stand] = true
		}
	}
	var free []*SurfaceStand
	for i := range sf.Stands {
		st := &sf.Stands[i]
		if !taken[st.ID] && !s.State.SimTime.Before(cab.StandFree[st.ID]) && match(st) {
			free = append(free, st)
		}
	}
	if len(free) == 0 {
		return nil
	}
	return free[s.Rand.Intn(len(free))]
}

// cabStandsLeft reports whether there is room for arrivals when another
// departure takes a parking position.
func (s *Sim) cabStandsLeft(sf *Surface, kind string, size int) bool {
	if kind != "AIR" {
		return true
	}
	free := 0
	for i := range sf.Stands {
		if st := &sf.Stands[i]; st.Kind == kind && st.Size >= min(size, 3) {
			free++
		}
	}
	for _, ac := range s.Aircraft {
		if c := ac.Cab; c != nil && c.Kind == kind && (c.Phase <= CabPushing || c.Phase >= CabRollout && c.Phase <= CabArrived) {
			if st := sf.stand(c.Stand); st != nil && st.Kind == kind && st.Size >= min(size, 3) {
				free--
			}
		}
	}
	return free > 4
}

func (sf *Surface) stand(id string) *SurfaceStand {
	for i := range sf.Stands {
		if sf.Stands[i].ID == id {
			return &sf.Stands[i]
		}
	}
	return nil
}

// cabWait draws the time to the next aircraft at a rate per hour.
func (s *Sim) cabWait(rate float32) time.Duration {
	if rate <= 0 {
		return time.Hour
	}
	mean := 3600 / rate
	return time.Duration(mean * s.Rand.Float32Range(0.55, 1.45) * float32(time.Second))
}

// cabPopulate makes the traffic the sim starts with: aircraft at the gates,
// a few on their way, and arrivals on the finals.
func (s *Sim) cabPopulate(cab *KeyUpCab, sf *Surface) {
	r := s.cabRates()
	now := s.State.SimTime
	if r.Departures > 0 {
		// The first go at the pace of the departures; the others stand there
		// for a while with their transponder off.
		pace := 3600 / r.Departures
		for range min(3, 1+int(r.Departures/10)) {
			// A few are already pushed back.
			if ac := s.cabDeparture(cab, sf); ac != nil {
				s.cabReady(ac, 0)
				if st := sf.stand(ac.Cab.Stand); st != nil && st.Push && st.OnTaxiway == "" &&
					(cab.UserGround && s.cabPushBlocked(sf, ac) == nil || !cab.UserGround && s.cabMayPush(cab, sf, ac)) {
					s.cabStartPush(cab, sf, ac)
					for range 240 {
						if s.cabPush(sf, ac); ac.Cab.Phase != CabPushing {
							break
						}
					}
					ac.Cab.ReadyAt = now.Add(s.Rand.DurationRange(15*time.Second, 90*time.Second))
				}
				s.cabTransponderOn(ac)
			}
		}
		for i := range min(22, 6+int(r.Departures/2)) {
			if ac := s.cabDeparture(cab, sf); ac != nil {
				s.cabReady(ac, time.Duration((float32(i)*pace+s.Rand.Float32Range(10, 50))*float32(time.Second)))
			}
		}
	}
	for range util.Select(s.cabVMC(cab), min(3, int(r.VFROut/2)), 0) {
		if ac := s.cabVFRDeparture(cab, sf); ac != nil {
			s.cabReady(ac, time.Duration(s.Rand.IntRange(1, 12))*time.Minute)
		}
	}
	cab.NextDeparture = now.Add(s.cabWait(r.Departures))
	cab.NextOut = now.Add(s.cabWait(r.VFROut))
	cab.NextTransition = now.Add(s.cabWait(r.Transitions) / 2)
	cab.NextIn = now.Add(time.Duration(s.Rand.IntRange(30, 200)) * time.Second)
	if r.Spacing > 0 {
		for i, rwy := range cab.arrivalRunways() {
			for d := 7 + float32(i)*r.Spacing/2; d < cabArrivalSpawn; d += r.Spacing * s.Rand.Float32Range(0.95, 1.15) {
				s.cabArrival(cab, sf, rwy, d)
			}
		}
	}
}

// cabReady says when a parked aircraft wants to go. Its transponder comes on
// some time before that; now and then a pilot forgets it.
func (s *Sim) cabReady(ac *Aircraft, wait time.Duration) {
	c := ac.Cab
	c.ReadyAt = s.State.SimTime.Add(wait)
	c.PowerAt = c.ReadyAt.Add(-min(wait, s.Rand.DurationRange(20*time.Second, 5*time.Minute)))
}

// cabGroundTurn spreads the first calls to ground over time: who is ready
// waits for a gap that fits the pace of the session (Sam, 31-12).
func (s *Sim) cabGroundTurn(cab *KeyUpCab) bool {
	now := s.State.SimTime
	if now.Before(cab.NextGround) || s.cabQueueFull() {
		return false
	}
	r := s.cabRates()
	pace := 3600 / max(r.Departures+r.VFROut, 4)
	cab.NextGround = now.Add(time.Duration(min(max(pace*s.Rand.Float32Range(0.35, 1.1), 14), 240) * float32(time.Second)))
	return true
}

// cabSpawn adds traffic at the rates of the launch configuration.
func (s *Sim) cabSpawn(cab *KeyUpCab, sf *Surface) {
	r := s.cabRates()
	now := s.State.SimTime
	if r.Departures > 0 && !now.Before(cab.NextDeparture) {
		// A new one takes its place on the ramp, for later.
		waiting := 0
		last := now
		for _, ac := range s.Aircraft {
			if ac.Cab != nil && ac.Cab.Phase == CabParked && ac.FlightRules == av.FlightRulesIFR {
				waiting++
				if ac.Cab.ReadyAt.After(last) {
					last = ac.Cab.ReadyAt
				}
			}
		}
		if waiting < 26 && !s.cabQueueFull() {
			if ac := s.cabDeparture(cab, sf); ac != nil {
				s.cabReady(ac, last.Sub(now)+s.cabWait(r.Departures))
			}
		}
		cab.NextDeparture = now.Add(s.cabWait(r.Departures))
	}
	if r.VFROut > 0 && !now.Before(cab.NextOut) && s.cabVMC(cab) {
		if ac := s.cabVFRDeparture(cab, sf); ac != nil {
			s.cabReady(ac, time.Duration(s.Rand.IntRange(90, 400))*time.Second)
		}
		cab.NextOut = now.Add(s.cabWait(r.VFROut))
	}
	if r.Transitions > 0 && !now.Before(cab.NextTransition) {
		if !s.cabVFRFull(nil) {
			s.cabVFRTransition(cab, sf)
		}
		cab.NextTransition = now.Add(s.cabWait(r.Transitions))
	}
	if r.VFRIn > 0 && !now.Before(cab.NextIn) {
		if !s.cabVFRFull(nil) {
			s.cabVFRArrival(cab, sf)
		}
		cab.NextIn = now.Add(s.cabWait(r.VFRIn))
	}
	if r.Spacing > 0 {
		for _, rwy := range cab.arrivalRunways() {
			s.cabKeepFinal(cab, sf, rwy, r.Spacing)
		}
		if r.Runway27 > 0 {
			s.cabKeepFinal(cab, sf, cab.at().Crossing, r.Spacing/max(r.Runway27, 0.05)*0.9)
		}
	}
}

// How much traffic there is at most (Sam, 1-1). cabMaxPattern are the
// aircraft that stay for touch-and-goes, cabMaxHolding those that hold short
// at all the runways together and cabMaxQueue those with what is on its way
// there: with that many nobody else calls for taxi.
const (
	cabMaxPattern = 2
	cabMaxHolding = 12
	cabMaxQueue   = 18
)

// cabVFRFull reports whether there is no room for another VFR aircraft, or
// for ac, one that waits on the ramp: three at a time, and more only if the
// controller asked for a lot of them. None in weather below VFR minimums.
func (s *Sim) cabVFRFull(ac *Aircraft) bool {
	if !s.cabVMC(s.KeyUpCab) {
		return true
	}
	r := s.cabRates()
	room, n := 3+int(max(r.VFRIn+r.VFROut-8, 0)/5), 0
	for _, o := range s.Aircraft {
		if c := o.Cab; o != ac && c != nil && o.FlightRules == av.FlightRulesVFR && c.Phase != CabParked && c.Phase < CabRollout ||
			c != nil && c.Phase == CabVFR {
			if c.Phase == CabVFR && c.Air.Leg == LegOnCourse && c.P.len() > 5*feetPerNM {
				continue // on its way out
			}
			n++
		}
	}
	return n >= room
}

// cabPatternFull reports whether enough aircraft stay for touch-and-goes.
func (s *Sim) cabPatternFull() bool {
	n := 0
	for _, o := range s.Aircraft {
		if o.Cab != nil && o.Cab.Air.Laps > 0 && o.Cab.Phase != CabArrived {
			n++
		}
	}
	return n >= cabMaxPattern
}

// cabQueueFull reports whether enough aircraft wait to depart.
func (s *Sim) cabQueueFull() bool {
	holding, moving := 0, 0
	for _, o := range s.Aircraft {
		if o.Cab == nil {
			continue
		}
		switch o.Cab.Phase {
		case CabHoldShort, CabLineUp, CabLinedUp:
			holding++
		case CabPushing, CabPushed, CabTaxi:
			moving++
		}
	}
	return holding >= cabMaxHolding || holding+moving >= cabMaxQueue
}

// cabHeldUp counts the aircraft that the computer's ground has standing for
// others for a while.
func (s *Sim) cabHeldUp() int {
	n := 0
	for _, o := range s.Aircraft {
		if o.Cab != nil && o.Cab.Planned && o.Cab.Blocked > 50 {
			n++
		}
	}
	return n
}

// cabArrivalSpawn is how far out arrivals appear, nm from the threshold.
const cabArrivalSpawn = 25

// cabKeepFinal adds an arrival once the last one is far enough ahead.
func (s *Sim) cabKeepFinal(cab *KeyUpCab, sf *Surface, rwy string, spacing float32) {
	last := float32(-1)
	for _, ac := range s.Aircraft {
		if ac.Cab != nil && ac.Cab.Phase == CabFinal && ac.Cab.Runway == rwy {
			last = max(last, ac.Cab.D)
		}
	}
	// A wider gap for a VFR aircraft that waits to land there.
	for _, ac := range s.Aircraft {
		if ac.Cab != nil && ac.Cab.Phase == CabVFR && ac.Cab.Runway == rwy && (ac.Cab.Air.Leg == LegEntry || ac.Cab.Air.Leg == LegDownwind) {
			spacing = max(spacing, 7.5)
			break
		}
	}
	if !cab.UserGround && s.cabHeldUp() >= 5 {
		return // approach makes some room when the ground fills up
	}
	if last < 0 && rwy == cab.at().Crossing {
		if s.Rand.Float32() > 0.02 {
			return
		}
	} else if last > cabArrivalSpawn-spacing*s.Rand.Float32Range(1, 1.1) {
		return
	}
	s.cabArrival(cab, sf, rwy, cabArrivalSpawn)
}

// cabDeparture makes an IFR departure at a parking position.
func (s *Sim) cabDeparture(cab *KeyUpCab, sf *Surface) *Aircraft {
	for range 40 {
		ac, rwy := s.cabRealDeparture(cab)
		if ac == nil {
			continue
		}
		size, half := cabSize(ac.AircraftType)
		kind := cabKind(ac)
		st := s.cabStandFor(cab, sf, kind, string(ac.ADSBCallsign), size)
		if st == nil || st.Size < size || !s.cabStandsLeft(sf, kind, size) {
			if fp := s.STARSComputer.takeFlightPlanByACID(ACID(ac.ADSBCallsign)); fp != nil {
				s.deleteFlightPlan(fp)
			}
			continue
		}
		ac.HoldForRelease = false
		ac.ControllerFrequency = ControlPosition(cab.ground(sf.Nodes[st.Node]))
		ac.DepartureContactAltitude = -1
		ac.Mode = av.TransponderModeStandby
		ac.Cab = &KeyUpCabAC{Kind: kind, Stand: st.ID, Size: size, Half: half, Runway: rwy, P: sf.Nodes[st.Node], Hdg: st.Hdg,
			SquawkCode: ac.Squawk, Fix: cab.gateFix(ac), Dest: string(ac.ArrivalAirport), Info: s.cabInfo()}
		ac.Cab.init(s.State.SimTime)
		// Now and then a freighter wants the crossing runway (Sam, 1-1).
		if x := cab.at().Crossing; cab.at().CrossingDepartures > 0 && kind == "FDX" && !cab.Combined && s.Rand.Float32() < cab.at().CrossingDepartures {
			ac.Cab.Wants = x
			if !cab.UserGround {
				ac.Cab.Runway = x
			}
		}
		s.cabPlace(sf, ac, sf.Elevation, 0)
		s.addAircraft(*ac)
		return s.Aircraft[ac.ADSBCallsign]
	}
	return nil
}

func (c *KeyUpCabAC) init(now Time) {
	c.Called, c.Told = make(map[string]Time), make(map[string]Time)
	c.Since = now
}

// gateFix is the departure gate the surface display shows for an aircraft.
func (cab *KeyUpCab) gateFix(ac *Aircraft) string {
	gates := cab.at().Gates
	if len(ac.SID) >= 5 {
		if g, ok := gates[ac.SID[:5]]; ok {
			return g
		}
	}
	if g, ok := gates[ac.Exit.Base()]; ok {
		return g
	}
	// A prop out one of the jets' exits files the gate beside it.
	if g, ok := gates[cab.at().ExitGates[ac.Exit.Base()]]; ok {
		return g
	}
	return ac.Exit.Base()
}

// cabArrival makes an IFR arrival on final, d nm from the threshold.
func (s *Sim) cabArrival(cab *KeyUpCab, sf *Surface, rwy string, d float32) *Aircraft {
	if _, _, _, ok := sf.RunwayEnd(rwy); !ok {
		return nil
	}
	pools, origins := s.cabRealFlights(cab).arrivals, cab.at().Origins
	for range 25 {
		var ac *Aircraft
		if f, ok := s.cabDrawFlight(cab, pools); ok {
			if !s.cabCallsignFree(f.Callsign) {
				continue
			}
			ac = &Aircraft{ADSBCallsign: av.ADSBCallsign(f.Callsign), AircraftType: f.AircraftType, Mode: av.TransponderModeAltitude,
				DepartureAirport: f.Other, ArrivalAirport: cab.Airport}
		} else {
			// Without the flight data: the airlines, by how often they come.
			want := s.keyUpDrawMix(cab.at().Mix)
			al, total := cab.at().Airlines[0], float32(0)
			for _, a := range cab.at().Airlines {
				if (keyUpMixOf(a.ICAO+"1", "A320") == want) == (want != "GA") {
					if total += a.Weight; s.Rand.Float32()*total < a.Weight {
						al = a
					}
				}
			}
			ac = s.sampleAircraft(av.AirlineSpecifier{ICAO: al.ICAO}, origins[s.Rand.Intn(len(origins))], cab.Airport, s.currentCallsigns(), s.lg)
			if ac == nil {
				continue
			}
		}
		perf, ok := db.DB.AircraftPerformance[ac.AircraftType]
		if !ok {
			continue
		}
		size, half := cabSize(ac.AircraftType)
		if rwy == "27" && cab.Airport == "KMEM" && (size >= 5 || perf.Category.CWT == "E" && s.Rand.Bool()) {
			continue // MEM CRDA: no heavies on 27
		}
		if s.initCabArrival(cab, sf, ac, perf, rwy) != nil {
			continue
		}
		ac.Cab.Size, ac.Cab.Half = size, half
		ac.Cab.D = d
		ac.Cab.V = s.cabFinalSpeed(ac, d)
		ac.Cab.Info = s.cabInfo()
		s.cabPlaceFinal(cab, sf, ac)
		s.addAircraft(*ac)
		return s.Aircraft[ac.ADSBCallsign]
	}
	return nil
}

// initCabArrival gives an arrival its navigation state and its flight plan,
// with a track that approach keeps (Sam, 31-12: no radar handoffs to the
// tower).
func (s *Sim) initCabArrival(cab *KeyUpCab, sf *Surface, ac *Aircraft, perf av.AircraftPerformance, rwy string) error {
	_, thr, _, _ := sf.RunwayEnd(rwy)
	ap := s.State.Airports[cab.Airport]
	ac.FlightRules = av.FlightRulesIFR
	ac.CruiseAltitude = 33000
	wps := av.WaypointArray{{Fix: "_final", Location: sf.ToLL(thr.add(FeetPt{0, -1000}))}, {Fix: "_threshold", Location: sf.ToLL(thr)}}
	if err := ac.InitializeVFRDeparture(ap, av.RunwayID(rwy), wps, s.PilotDelays, false, s.State.NmPerLongitude,
		s.State.MagneticVariation, s.wxModel, s.State.SimTime, s.Rand, s.lg); err != nil {
		return err
	}
	ac.TypeOfFlight = av.FlightTypeArrival
	ac.DepartureRunway = ""
	ac.Nav.FlightState.InitialDepartureClimb = false
	fp := s.initFlightPlan(ac, av.FlightTypeArrival)
	fp.Scratchpad = rwy
	fp.Route = s.cabFiledRoute(ac.DepartureAirport, cab.Airport, ac.AircraftType)
	fp.TrackingController = cab.at().Finals[rwy]
	fp.OwningTCW = s.tcwForPosition(fp.TrackingController)
	fp.ExitFix = cab.at().Fix
	if err := s.ERAMComputer.AssignSquawk(ac, &fp, s.Rand); err != nil {
		return err
	}
	if err := s.associateAtSpawn(ac, fp); err != nil {
		return err
	}
	ac.Cab = &KeyUpCabAC{Phase: CabFinal, Kind: cabKind(ac), Runway: rwy, SquawkCode: ac.Squawk, Fix: cab.at().Fix, Dest: string(cab.Airport)}
	ac.Cab.init(s.State.SimTime)
	return nil
}

// cabInfo is the ATIS letter the pilots have.
func (s *Sim) cabInfo() string {
	if l := s.State.ATISLetter[s.KeyUpCab.Airport]; l != "" {
		return l
	}
	return "A"
}

// cabVFRType draws a GA type: a light single or twin, sometimes a
// helicopter.
func (s *Sim) cabVFRAircraft(cab *KeyUpCab, heli float32) (*Aircraft, av.AircraftPerformance, bool) {
	types := []string{"C172", "C172", "C172", "C182", "P28A", "P28A", "SR22", "BE36", "C152", "PA44", "DA40", "C210", "BE58"}
	if s.Rand.Float32() < heli {
		types = []string{"B407", "R44", "EC35", "B06", "AS50"}
	}
	var usable []string
	for _, t := range types {
		if _, ok := db.DB.AircraftPerformance[t]; ok {
			usable = append(usable, t)
		}
	}
	if len(usable) == 0 {
		usable = []string{"C172"}
	}
	cs := av.AirlineSpecifier{ICAO: "N", Fleet: "light"}
	for range 20 {
		ac := s.sampleAircraft(cs, cab.Airport, cab.Airport, s.currentCallsigns(), s.lg)
		if ac == nil {
			cs.Fleet = ""
			continue
		}
		ac.AircraftType = rand.SampleSlice(s.Rand, usable)
		ac.FlightRules = av.FlightRulesVFR
		ac.Squawk = 0o1200
		return ac, db.DB.AircraftPerformance[ac.AircraftType], true
	}
	return nil, av.AircraftPerformance{}, false
}

func (s *Sim) initCabVFR(cab *KeyUpCab, sf *Surface, ac *Aircraft, p FeetPt, arrival bool) error {
	ap := s.State.Airports[cab.Airport]
	ac.CruiseAltitude = 2500
	wps := av.WaypointArray{{Fix: "_a", Location: sf.ToLL(p)}, {Fix: "_b", Location: sf.ToLL(p.add(FeetPt{0, 3000}))}}
	if err := ac.InitializeVFRDeparture(ap, "", wps, s.PilotDelays, false, s.State.NmPerLongitude, s.State.MagneticVariation,
		s.wxModel, s.State.SimTime, s.Rand, s.lg); err != nil {
		return err
	}
	if arrival {
		ac.TypeOfFlight = av.FlightTypeArrival
		ac.Nav.FlightState.InitialDepartureClimb = false
	}
	size, half := cabSize(ac.AircraftType)
	ac.Cab = &KeyUpCabAC{Kind: "GA", Size: size, Half: half, P: p, SquawkCode: 0o1200, Fix: "VFR", Info: s.cabInfo()}
	ac.Cab.init(s.State.SimTime)
	return nil
}

// cabVFRDeparture makes a VFR departure at an FBO.
func (s *Sim) cabVFRDeparture(cab *KeyUpCab, sf *Surface) *Aircraft {
	r := s.cabRates()
	ac, _, ok := s.cabVFRAircraft(cab, r.Helicopters)
	if !ok {
		return nil
	}
	st := s.cabStandFor(cab, sf, "GA", "", 1)
	if st == nil || s.initCabVFR(cab, sf, ac, sf.Nodes[st.Node], false) != nil {
		return nil
	}
	c := ac.Cab
	c.Stand, c.Hdg = st.ID, st.Hdg
	ac.Mode = av.TransponderModeStandby
	ac.DepartureContactAltitude = -1
	ac.ControllerFrequency = ControlPosition(cab.ground(c.P))
	c.Air.Laps = 0
	if s.Rand.Float32() < r.Pattern && !isHelicopter(ac) && !s.cabPatternFull() {
		c.Air.Laps = s.Rand.IntRange(2, 5)
	} else {
		c.Air.Course = float32(s.Rand.Intn(8)) * 45
	}
	s.cabVFRPlan(ac, av.FlightTypeDeparture)
	s.cabPlace(sf, ac, sf.Elevation, 0)
	s.addAircraft(*ac)
	return s.Aircraft[ac.ADSBCallsign]
}

// cabVFRArrival makes a VFR aircraft that comes in to land or for
// touch-and-goes, outside the Class B.
func (s *Sim) cabVFRArrival(cab *KeyUpCab, sf *Surface) *Aircraft {
	r := s.cabRates()
	ac, perf, ok := s.cabVFRAircraft(cab, r.Helicopters)
	if !ok {
		return nil
	}
	// Not from the finals.
	bearings := []float32{45, 75, 105, 135, 225, 255, 285, 315}
	b := bearings[s.Rand.Intn(len(bearings))] + s.Rand.Float32Range(-12, 12)
	p := headingVec(b).scale(s.Rand.Float32Range(11, 13.5) * 6076)
	if s.initCabVFR(cab, sf, ac, p, true) != nil {
		return nil
	}
	c := ac.Cab
	c.Phase = CabVFR
	c.Hdg = feetHeadingRev(b)
	c.Air.Leg = LegInbound
	if isHelicopter(ac) {
		if st := s.cabStandFor(cab, sf, "GA", "", 1); st != nil {
			c.Stand = st.ID // the ramp it asks for
		}
	}
	c.Air.CruiseAlt = s.cabBelowBravo(sf, p, float32(s.Rand.IntRange(3, 6))*500+500)
	c.Alt = c.Air.CruiseAlt
	c.V = cabCruise(perf)
	if s.Rand.Float32() < r.Pattern && !isHelicopter(ac) && !s.cabPatternFull() {
		c.Air.Laps = s.Rand.IntRange(2, 4)
	}
	ac.ControllerFrequency = ControlPosition(cab.local(""))
	s.cabPlace(sf, ac, c.Alt, c.V)
	s.addAircraft(*ac)
	return s.Aircraft[ac.ADSBCallsign]
}

// cabBelowBravo is the altitude for a VFR aircraft that comes in from p: the
// one it likes, or, where the Class B begins lower than that on its way to
// the tower's part of it, below the shelf. Above it, it would be approach's
// (Sam, 1-1).
func (s *Sim) cabBelowBravo(sf *Surface, p FeetPt, alt float32) float32 {
	if s.bravoAirspace == nil {
		return alt
	}
	for ; alt > 1500; alt -= 500 {
		inside := false
		for d := p.len(); d > 9*feetPerNM && !inside; d -= feetPerNM / 2 {
			inside = s.bravoAirspace.Inside(sf.ToLL(p.scale(d/p.len())), int(alt)+100)
		}
		if !inside {
			break
		}
	}
	return max(alt, 1500)
}

// cabVFRTransition makes a VFR aircraft that wants to go through the Class
// B, past the field and out on the other side.
func (s *Sim) cabVFRTransition(cab *KeyUpCab, sf *Surface) *Aircraft {
	ac := s.cabVFRArrival(cab, sf)
	if ac == nil {
		return nil
	}
	c := ac.Cab
	ac.TypeOfFlight = av.FlightTypeOverflight
	c.Air.Transit, c.Air.Laps = true, 0
	// Over the field, or up to two miles beside it.
	beside := headingVec(c.Hdg + 90).scale(s.Rand.Float32Range(-2, 2) * feetPerNM)
	c.Hdg = feetHeading(beside.sub(c.P))
	c.Air.Course = c.Hdg
	c.Air.CruiseAlt = s.cabBelowBravo(sf, c.P, float32(s.Rand.IntRange(3, 5))*500) // local has up to 2,000 (MEM ATCT SOP 4-1-1)
	c.Alt = c.Air.CruiseAlt
	s.cabPlace(sf, ac, c.Alt, c.V)
	return ac
}

// cabRemove takes an aircraft out of the sim.
func (s *Sim) cabRemove(ac *Aircraft, why DeleteReason) {
	s.lg.Info("cab: aircraft gone", slog.String("callsign", string(ac.ADSBCallsign)))
	s.deleteAircraft(ac, why)
}

func cabAbs(x float32) float32 { return float32(gomath.Abs(float64(x))) }

// keyUpCabLaunchChanged takes over the rates the controller changed in
// Launch control.
func (s *Sim) keyUpCabLaunchChanged(old, lc KeyUpCabRates) {
	cab := s.KeyUpCab
	if cab == nil || old == lc {
		return
	}
	now := s.State.SimTime
	soon := func(next *Time, was, is float32) {
		if is > was || was == 0 {
			if t := now.Add(s.cabWait(is) / 2); t.Before(*next) {
				*next = t
			}
		}
	}
	soon(&cab.NextDeparture, old.Departures, lc.Departures)
	if old.Departures != lc.Departures {
		// Those still parked go at the new pace.
		var parked []*Aircraft
		for _, ac := range util.SortedMap(s.Aircraft) {
			if ac.Cab != nil && ac.Cab.Phase == CabParked && ac.FlightRules == av.FlightRulesIFR && ac.Cab.ReadyAt.After(now) {
				parked = append(parked, ac)
			}
		}
		slices.SortStableFunc(parked, func(a, b *Aircraft) int { return a.Cab.ReadyAt.Compare(b.Cab.ReadyAt) })
		for i, ac := range parked {
			pace := util.Select(lc.Departures > 0, 3600/max(lc.Departures, 1), 36000)
			s.cabReady(ac, time.Duration((float32(i)+s.Rand.Float32Range(0.1, 0.6))*pace*float32(time.Second)))
		}
	}
	soon(&cab.NextOut, old.VFROut, lc.VFROut)
	soon(&cab.NextIn, old.VFRIn, lc.VFRIn)
	soon(&cab.NextTransition, old.Transitions, lc.Transitions)
}
