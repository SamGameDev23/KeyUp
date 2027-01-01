// sim/keyup_facility.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: what KeyUp needs to know of each TRACON it is made for, beyond
// vice's scenario files: the city controllers and pilots name, the main
// airport, the top of the airspace, the towers, where diversions go, and
// the SOP's scratchpads and tower switch (Sam, 18-12: Memphis, M03).

import (
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
)

// KeyUpTower is a tower of the facility: its name ("Smyrna" for "Smyrna
// Tower") and frequency, or, for an airport with more than one local
// control position, the frequency by runway.
type KeyUpTower struct {
	Name        string
	Freq        string
	RunwayFreqs map[string]string
}

// KeyUpFacility is what KeyUp knows of a TRACON.
type KeyUpFacility struct {
	City string             // "Nashville": "Nashville Approach"
	Main av.ICAOAirportCode // the main airport
	// TopAltitude is the top of the TRACON's airspace: departures are
	// handed off to center by then.
	TopAltitude int
	Towers      map[av.ICAOAirportCode]KeyUpTower
	// Diversions are the airports a diversion goes to most of the time.
	Diversions []av.ICAOAirportCode
	// Scratchpads are the approach scratchpads of the SOP, by airport and
	// runway, for the coach; a runway not listed is not checked.
	// MainScratchpad gives the main airport's: instrument approaches by
	// runway, visual approaches the runway itself.
	Scratchpads    map[av.ICAOAirportCode]map[string]string
	MainScratchpad map[string]string
	// PopupOutside are fields outside the TRACON a pop-up may go to, or
	// come from; PopupDepartures only where they come from.
	PopupOutside, PopupDepartures []av.ICAOAirportCode
	// TowerSwitchDME is how close to the main airport (DME) an arrival may
	// be switched to the tower at the earliest, 0 if the SOP has no rule.
	TowerSwitchDME float32
	// CabTower and CabGround are the local and ground control positions of
	// the main airport's tower cab (keyup_cab.go).
	CabTower, CabGround string
	// CabAreas is how the cab is split (keyup_cabpos.go).
	CabAreas *KeyUpCabAreas
	// Cab is what the cab needs to know of the airport
	// (keyup_cabairport.go).
	Cab *KeyUpCabAirport
}

// keyUpFacilities are the TRACONs KeyUp is made for.
var keyUpFacilities = map[string]*KeyUpFacility{
	"BNA": {
		City:        "Nashville",
		Main:        "KBNA",
		TopAltitude: 15000,
		Towers: map[av.ICAOAirportCode]KeyUpTower{
			// BNA SOP appendix 5: LC1 has everything but 2R/20L.
			"KBNA": {Name: "Nashville", Freq: "118.6", RunwayFreqs: map[string]string{"2R": "132.35", "20L": "132.35"}},
			"KMQY": {Name: "Smyrna", Freq: "118.5"},
			"KJWN": {Name: "John Tune", Freq: "119.45"},
		},
		Diversions:      []av.ICAOAirportCode{"KJWN", "KBNA", "KMQY", "KXNX", "KMBT"},
		PopupOutside:    []av.ICAOAirportCode{"KMEM", "KHSV", "KCHA", "KBWG", "KCKV", "KEVV", "KTYS", "KSDF", "KMSL"},
		PopupDepartures: []av.ICAOAirportCode{"KCKV", "KBWG", "KTHA", "KMRC", "KCSV", "KHSV", "KDYR", "KMKL", "KSRB"},
		CabTower:        "1T", CabGround: "1L", CabAreas: &keyUpBNAAreas, Cab: &keyUpBNACab,
	},
	"M03": {
		City: "Memphis",
		Main: "KMEM",
		// SOP 5-1-2: departures climb to 16,000 and are handed off to ZME
		// before they reach it.
		TopAltitude: 16000,
		Towers: map[av.ICAOAirportCode]KeyUpTower{
			// MEM ATCT SOP 4-2-1: LC1 36L/18R, LC2 36R/18L and 36C/18C,
			// LC3 9/27; LC2 is the primary.
			"KMEM": {Name: "Memphis", Freq: "119.7", RunwayFreqs: map[string]string{
				"36L": "128.425", "18R": "128.425", "36R": "119.7", "18L": "119.7", "36C": "119.7", "18C": "119.7",
				"9": "118.3", "27": "118.3"}},
			"KOLV": {Name: "Olive Branch", Freq: "125.72"},
			"KNQA": {Name: "Millington", Freq: "120.25"},
		},
		Diversions:      []av.ICAOAirportCode{"KMEM", "KOLV", "KNQA", "KUTA", "KAWM"},
		PopupOutside:    []av.ICAOAirportCode{"KBNA", "KLIT", "KJBR", "KTUP", "KMKL", "KDYR", "KGLH", "KJAN"},
		PopupDepartures: []av.ICAOAirportCode{"KJBR", "KTUP", "KMKL", "KDYR", "KGLH", "KCBM", "KPAH", "KHKA", "KBYH"},
		// M03 SOP 6-1-2.
		Scratchpads: map[av.ICAOAirportCode]map[string]string{
			"KAWM": {"17": "A17", "35": "A35"},
			"KOLV": {"18": "V18", "36": "V36"},
			"M41":  {"18": "H18"},
			"M04":  {"1": "KV1"},
			"2M8":  {"18": "B18", "36": "B36"},
			"M01":  {"17": "D17"},
			"KNQA": {"22": "Q22", "4": "Q04"},
			"KFYE": {"19": "S19"},
			"7M4":  {"19": "Z19"},
			"KUTA": {"35": "T35", "17": "T17"},
			"KPMU": {"19": "P19"},
		},
		MainScratchpad: map[string]string{"18L": "18E", "18C": "18M", "18R": "18W", "36L": "36W", "36C": "36M",
			"36R": "36E", "9": "9N", "27": "27N"},
		CabTower: "2T", CabGround: "2G", CabAreas: &keyUpMEMAreas, Cab: &keyUpMEMCab,
		// M03 SOP 4-1-1a.
		TowerSwitchDME: 20,
	},
}

// KeyUpSupported reports whether KeyUp is made for the facility.
func KeyUpSupported(facility string) bool {
	return keyUpFacilities[facility] != nil
}

// KeyUpMainAirport is the facility's main airport: KMEM for M03, else the
// facility's ID with a K (KBNA for BNA).
func KeyUpMainAirport(facility string) av.ICAOAirportCode {
	if f := keyUpFacilities[facility]; f != nil {
		return f.Main
	}
	return av.ICAOAirportCode("K" + facility)
}

// KeyUpCity is the city the facility is named for by radio: "Memphis" in
// "Memphis Approach".
func KeyUpCity(facility string) string {
	if f := keyUpFacilities[facility]; f != nil {
		return f.City
	}
	if ap, ok := db.DB.Airports[KeyUpMainAirport(facility)]; ok && ap.Name != "" {
		return strings.Fields(ap.Name)[0]
	}
	return facility
}

// keyUpFacility is the sim's facility, or an empty one.
func (s *Sim) keyUpFacility() *KeyUpFacility {
	if f := keyUpFacilities[s.State.Facility]; f != nil {
		return f
	}
	return &KeyUpFacility{City: KeyUpCity(s.State.Facility), Main: KeyUpMainAirport(s.State.Facility), TopAltitude: 15000}
}

// keyUpCity is the city of the sim's facility.
func (s *Sim) keyUpCity() string {
	return s.keyUpFacility().City
}

// keyUpTopAltitude is the altitude by which a departure should have been
// handed off to center: the top of the TRACON's airspace.
func (s *Sim) keyUpTopAltitude() int {
	return s.keyUpFacility().TopAltitude
}

// keyUpTowerOf is the tower of an airport of any facility KeyUp knows.
func keyUpTowerOf(ap av.ICAOAirportCode) (KeyUpTower, bool) {
	for _, f := range keyUpFacilities {
		if t, ok := f.Towers[ap]; ok {
			return t, true
		}
	}
	return KeyUpTower{}, false
}

// keyUpTowerFrequency is the frequency of the tower an aircraft landing
// on rwy (which may be "") at ap talks to.
func keyUpTowerFrequency(ap av.ICAOAirportCode, rwy string) string {
	t, ok := keyUpTowerOf(ap)
	if !ok {
		return ""
	}
	if f, ok := t.RunwayFreqs[strings.TrimLeft(rwy, "0")]; ok {
		return f
	}
	return t.Freq
}
