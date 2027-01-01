// server/keyup_rewind.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package server

import "time"

// KeyUp: after a loss of separation (sim/keyup_separation.go) the
// controller rewinds the sim, or goes on.

const KeyUpRewindRPC = "Sim.KeyUpRewind"

// KeyUpRewind puts the sim back about two minutes; reply is how far back it
// went, in seconds.
func (sd *dispatcher) KeyUpRewind(token string, reply *float32) error {
	defer sd.sm.lg.CatchAndReportCrash()

	c := sd.lookup(token)
	if c == nil {
		return ErrNoSimForControllerToken
	}
	if err := c.hostOnly(); err != nil {
		return err
	}
	var err error
	c.session.withSim(func() {
		var back time.Duration
		back, err = c.sim.KeyUpRewind(2 * time.Minute)
		*reply = float32(back / time.Second)
		if l := c.session.keyUpLobby; l != nil && err == nil {
			l.afterRewind(c.session)
		}
	})
	return err
}

const KeyUpLOSDoneRPC = "Sim.KeyUpLOSDone"

// KeyUpLOSDone has the sim run on after a loss of separation.
func (sd *dispatcher) KeyUpLOSDone(token string, _ *struct{}) error {
	defer sd.sm.lg.CatchAndReportCrash()

	c := sd.lookup(token)
	if c == nil {
		return ErrNoSimForControllerToken
	}
	if err := c.hostOnly(); err != nil {
		return err
	}
	c.session.withSim(c.sim.KeyUpLOSDone)
	return nil
}

// KeyUpCabLineArgs is what the controller said on the landline in the tower
// cab.
type KeyUpCabLineArgs struct {
	ControllerToken string
	Command         string
}

const KeyUpCabLineRPC = "Sim.KeyUpCabLine"

func (sd *dispatcher) KeyUpCabLine(args *KeyUpCabLineArgs, _ *struct{}) error {
	defer sd.sm.lg.CatchAndReportCrash()

	c := sd.lookup(args.ControllerToken)
	if c == nil {
		return ErrNoSimForControllerToken
	}
	c.session.withSim(func() { c.sim.KeyUpCabLine(c.tcw, args.Command) })
	return nil
}
