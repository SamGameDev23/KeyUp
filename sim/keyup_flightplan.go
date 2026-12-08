// sim/keyup_flightplan.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// keyUpApply sets the fields of the KeyUp flight plan window that the
// specifier gives. As in CRC, they change only ATC's flight plan (the
// strip), not what the pilot flies.
func (s FlightPlanSpecifier) keyUpApply(fp *FlightPlan) {
	if s.DepartureAirport.IsSet {
		fp.DepartureAirport = s.DepartureAirport.Get()
	}
	if s.ArrivalAirport.IsSet {
		fp.ArrivalAirport = s.ArrivalAirport.Get()
	}
	if s.CruiseSpeed.IsSet {
		fp.CruiseSpeed = s.CruiseSpeed.Get()
	}
	if s.Route.IsSet {
		fp.Route = s.Route.Get()
	}
	if s.Remarks.IsSet {
		fp.Remarks = s.Remarks.Get()
	}
}
