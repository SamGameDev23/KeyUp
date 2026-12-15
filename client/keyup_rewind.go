// client/keyup_rewind.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package client

import "github.com/mmp/vice/server"

// KeyUpRewind rewinds the sim about two minutes, after a loss of
// separation; callback gets how far back it went, in seconds. What the
// pilots were about to say is dropped: it belongs to the future that was
// undone.
func (c *ControlClient) KeyUpRewind(callback func(back float32, err error)) {
	var back float32
	c.addCall(makeRPCCall(c.client.Go(server.KeyUpRewindRPC, c.controllerToken, &back, nil),
		func(err error) {
			if err == nil {
				c.transmissions.KeyUpClear()
			}
			if callback != nil {
				callback(back, err)
			}
		}))
}

// KeyUpLOSDone has the sim run on after a loss of separation.
func (c *ControlClient) KeyUpLOSDone() {
	c.addCall(makeRPCCall(c.client.Go(server.KeyUpLOSDoneRPC, c.controllerToken, nil, nil), nil))
	c.mu.Lock()
	defer c.mu.Unlock()
	c.State.Paused = false
}

// KeyUpClear drops everything waiting to be said, and what is being said.
func (tm *TransmissionManager) KeyUpClear() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.queue = nil
	tm.keyUpPlaying = nil
	tm.pilotCall = nil
	tm.radioUses++
}
