// sim/keyup_cabairport.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: what the tower cab has to know of an airport, beyond its surface
// (Sam, 1-1: Nashville next to Memphis): the runways of each flow, the
// altitudes and the headings of the SOP, who flies there, and what the
// places on the field are called.

import (
	"slices"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/util"
)

// CabAirline is an airline that lands at an airport, and how often.
type CabAirline struct {
	ICAO   string
	Weight float32
}

// KeyUpCabAirport is an airport with a tower cab.
type KeyUpCabAirport struct {
	// ClassC: a VFR aircraft may come in once the tower has answered it;
	// else it needs a clearance into the Class B.
	ClassC bool
	// The traffic pattern of props and of jets, and where a go-around
	// climbs to, feet MSL.
	PatternProp, PatternJet, GoAround float32
	// Fix is what the surface display shows for an arrival.
	Fix string
	// Departure is how the TRACON answers the landline.
	Departure string
	// NorthRunways tell that a scenario is the north flow. Arrivals are the
	// runways landed on, and InUse the end each strip goes by, in the
	// north and in the south flow.
	NorthRunways    []string
	Arrivals, InUse [2][]string
	// Crossing is an end of the runway that is only in use now and then,
	// CrossedBy the runways whose departures it is in the way of.
	Crossing  string
	CrossedBy []string
	// Finals are the approach positions that feed the runways.
	Finals map[string]ControlPosition
	// Gates are the departure fixes as the display shows them, by SID and
	// by exit.
	Gates map[string]string
	// Ramps are what pilots call the places they park.
	Ramps map[string]string
	// Airlines land here when there is no flight data; Origins are where
	// they come from.
	Airlines []CabAirline
	Origins  []av.ICAOAirportCode
	// Mix is the share of the IFR flights by who flies them (Sam, 1-1:
	// mostly airlines, and never more freighters than airliners).
	Mix map[string]float32
	// VFRRunway is the runway for a VFR aircraft; stays says it wants
	// touch-and-goes. RightTraffic has the runways with right traffic.
	VFRRunway    func(north bool, p FeetPt, arriving, stays bool) string
	RightTraffic []string
	// Configs are the runway configurations of the surface display, in the
	// north and in the south flow.
	Configs [2]string
	// Chips is where the lobby's map has the positions, feet.
	Chips map[TCP][2]float32
	// The paragraphs of the SOP for the coach.
	SOP struct{ Crossing, GoAround, RNAV string }
}

var keyUpMEMCab = KeyUpCabAirport{
	PatternProp: 1300, PatternJet: 1800, GoAround: 5000, // MEM ATCT SOP 4-1-3, 4-1-7
	Fix:          "MEM",
	Departure:    "M03",
	NorthRunways: []string{"36L", "36R"},
	Arrivals:     [2][]string{{"36L", "36R"}, {"18R", "18L"}}, // MEM ATCT SOP 4-1-4
	InUse:        [2][]string{{"36L", "36C", "36R", "27"}, {"18L", "18C", "18R", "27"}},
	Crossing:     "27",
	CrossedBy:    []string{"36L", "36C", "36R"},
	Finals: map[string]ControlPosition{"36L": "1F", "18R": "1F", "27": "1N", "9": "1N",
		"36R": "1M", "18L": "1M", "36C": "1M", "18C": "1M"},
	// As in the vNAS data of ZME.
	Gates: map[string]string{"GRRIZ": "RN1", "JTEEE": "RN2", "SELPH": "RN3", "CRSON": "RN4", "GENEH": "RN5",
		"GOETZ": "RE1", "AZONE": "RE2", "BBKNG": "RE3", "GMBUD": "RE4", "OLEMS": "RS1", "PIEPE": "RS2", "BINKY": "RS3",
		"AUTMN": "RS4", "CHLDR": "RW1", "DUCKZ": "RW2", "ZUMIT": "RW3", "NIKEI": "RW4", "HOTRD": "RW5",
		"NRONE": "E1N", "NTWOO": "E2N", "NTREE": "E3N", "NFOUR": "E4N", "NFIVE": "E5N", "EONEE": "E1E", "ETWOO": "E2E",
		"ETREE": "E3E", "EFOUR": "E4E", "SONEI": "E1S", "STWOO": "E2S", "STREE": "E3S", "SFOUR": "E4S", "WONEE": "E1W",
		"WTWOO": "E2W", "WTREE": "E3W", "WFOUR": "E4W", "WFIVE": "E5W"},
	Ramps: map[string]string{"B": "the terminal", "F": "the FedEx ramp", "FE": "the FedEx ramp", "U": "the UPS ramp",
		"C": "the cargo ramp", "M": "the Guard ramp", "E": "the east FBO", "W": "the west FBO"},
	Airlines: []CabAirline{{"FDX", 30}, {"SWA", 10}, {"DAL", 12}, {"AAL", 10}, {"UAL", 6}, {"SKW", 8}, {"ENY", 6},
		{"RPA", 6}, {"EDV", 5}, {"JIA", 4}, {"AAY", 4}, {"FFT", 3}, {"UPS", 5}, {"NKS", 2}},
	Origins: []av.ICAOAirportCode{"KATL", "KDFW", "KORD", "KIAH", "KCLT", "KDEN", "KMCO", "KIND", "KLAX", "KEWR", "KSDF",
		"KOAK", "KDCA", "KBWI"},
	Mix: map[string]float32{"AIR": 0.72, "FDX": 0.14, "CGO": 0.04, "GA": 0.1},
	VFRRunway: func(north bool, p FeetPt, arriving, stays bool) string {
		// The outer runway on its side of the field.
		if p[0] < -3000 {
			return util.Select(north, "36L", "18R")
		}
		return util.Select(north, "36R", "18L")
	},
	RightTraffic: []string{"36R", "18R"},
	Configs:      [2]string{"NORTH27", "SOUTH27"},
	Chips: map[TCP][2]float32{"1T": {-4300, -2200}, "2T": {2700, 500}, "3T": {7900, 5560},
		"1G": {-2050, -5000}, "2G": {-500, -5000}, "3G": {-3300, 7000}},
	SOP: struct{ Crossing, GoAround, RNAV string }{"MEM ATCT SOP 3-1-1", "MEM ATCT SOP 4-1-3", "7110.65 5-8-2"},
}

// Nashville: BNA ATCT/TRACON SOP 2.5, airport diagram AL-282.
var keyUpBNACab = KeyUpCabAirport{
	ClassC:      true,
	PatternProp: 1600, PatternJet: 2100, GoAround: 4000, // 4-1-2, 4-1-3
	Fix:          "BNA",
	Departure:    "Departure",
	NorthRunways: []string{"2L", "2C", "2R"},
	// 4-1-4: north lands 2L or 2C, and 2R; south 20R and 20L.
	Arrivals:  [2][]string{{"2C", "2R"}, {"20R", "20L"}},
	InUse:     [2][]string{{"2L", "2C", "2R", "31"}, {"20L", "20C", "20R", "31"}},
	Crossing:  "31",
	CrossedBy: []string{"2L", "20R"},
	Finals: map[string]ControlPosition{"2L": "1B", "2C": "1B", "20R": "1B", "20C": "1B", "2R": "1F", "20L": "1F",
		"13": "1B", "31": "1F"},
	// The fix rules of the SAID in the vNAS data of ZME.
	Gates: map[string]string{"TIPPN": "TPN", "TAZMO": "TZM", "PARDN": "PAR", "KRSTA": "KRS", "FLAME": "FLA", "DRURY": "DRU",
		"GDOGG": "GDG", "DANLS": "DLS", "CHADM": "CDM"},
	Ramps: map[string]string{"B": "the terminal", "T": "the terminal", "C": "the terminal", "D": "the terminal",
		"S": "the satellite concourse", "F": "the south cargo apron", "U": "the south cargo apron", "G": "the north cargo apron",
		"M": "the Guard ramp", "E": "Signature", "A": "Atlantic"},
	Airlines: []CabAirline{{"SWA", 46}, {"AAL", 9}, {"DAL", 11}, {"UAL", 6}, {"RPA", 6}, {"SKW", 4}, {"EDV", 3}, {"ENY", 3},
		{"JIA", 2}, {"AAY", 3}, {"NKS", 2}, {"FFT", 2}, {"JBU", 2}, {"ASA", 1}, {"FDX", 2}, {"UPS", 1}},
	Origins: []av.ICAOAirportCode{"KATL", "KDFW", "KORD", "KIAH", "KCLT", "KDEN", "KMCO", "KBWI", "KMDW", "KLAX", "KEWR", "KLGA",
		"KTPA", "KFLL", "KBOS", "KDAL", "KHOU", "KLAS", "KPHX", "KDCA"},
	Mix: map[string]float32{"AIR": 0.84, "CGO": 0.03, "FDX": 0.02, "GA": 0.11},
	VFRRunway: func(north bool, p FeetPt, arriving, stays bool) string {
		// The FBOs are at 2C/20C. Who stays gets the runway east of the
		// terminal, where the pattern is clear of the other runways; who
		// comes in gets the outer one on its side.
		east := p[0] > 0
		switch {
		case stays || arriving && east:
			return util.Select(north, "2R", "20L")
		case arriving:
			return util.Select(north, "2L", "20R")
		}
		return util.Select(north, "2C", "20C")
	},
	RightTraffic: []string{"2R", "20R", "20C"},
	Configs:      [2]string{"NORTH", "SOUTH"},
	Chips:        map[TCP][2]float32{"1T": {-3900, -3900}, "2T": {5300, -1600}, "1L": {1500, -2900}},
	SOP:          struct{ Crossing, GoAround, RNAV string }{"BNA SOP 3-1-2", "BNA SOP 4-1-3", "BNA SOP 4-1-5, 7110.65 5-8-2"},
}

// KeyUpCabOf is what is known of an airport's tower cab, nil if there is
// none.
func KeyUpCabOf(airport av.ICAOAirportCode) *KeyUpCabAirport {
	for _, f := range keyUpFacilities {
		if f.Main == airport {
			return f.Cab
		}
	}
	return nil
}

// KeyUpCabFor is the same for a facility.
func KeyUpCabFor(facility string) *KeyUpCabAirport {
	if f := keyUpFacilities[facility]; f != nil {
		return f.Cab
	}
	return nil
}

// at is what is known of the cab's airport.
func (cab *KeyUpCab) at() *KeyUpCabAirport {
	if a := KeyUpCabOf(cab.Airport); a != nil {
		return a
	}
	return &keyUpMEMCab
}

// flow is the index of the flow in the tables above.
func (cab *KeyUpCab) flow() int { return util.Select(cab.North, 0, 1) }

// crossing is the strip whose traffic is in the way of a departure from rwy,
// "" if there is none.
func (cab *KeyUpCab) crossing(sf *Surface, rwy string) string {
	if a := cab.at(); slices.Contains(a.CrossedBy, rwy) {
		return sf.StripOf(a.Crossing)
	}
	return ""
}
