// cmd/keyuprelay/main.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

// Keyuprelay lets KeyUp players join each other with a code, without
// opening a port at home. It runs on a computer that is always on and that
// everybody can reach. The host's KeyUp keeps a line open to it and gets a
// code; a friend comes with that code, the host is told and opens a second
// line, and from then on the relay just passes on what goes over the two.
// It does not look at it and keeps nothing.
//
//	keyuprelay -port 8032
//
// The lines are text until the two are joined:
//
//	host:   KEYUP HOST -          relay: CODE RKT4827, GUEST <id>
//	host:   KEYUP DATA <id>       relay: OK
//	friend: KEYUP JOIN RKT4827    relay: OK, or NO <why>
package main

import (
	"bufio"
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	maxGames      = 500
	maxPerAddress = 60
	badJoins      = 10 // wrong codes from one address in a minute
	idle          = 2 * time.Minute
)

type game struct {
	code string
	conn net.Conn
	mu   sync.Mutex // for writing
	left time.Time  // when the host's line broke: the code stays for a while
}

func (g *game) say(format string, args ...any) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.conn == nil {
		return io.ErrClosedPipe
	}
	_ = g.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := fmt.Fprintf(g.conn, format+"\n", args...)
	return err
}

// away reports whether the host's line is broken.
func (g *game) away() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.left.IsZero()
}

type relay struct {
	mu      sync.Mutex
	games   map[string]*game
	waiting map[string]chan net.Conn // friends, by id, until the host's line is there
	open    map[string]int           // lines by address
	bad     map[string][]time.Time
}

func main() {
	port := flag.Int("port", 8032, "port to listen on")
	flag.Parse()
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("KeyUp relay on port %d", *port)
	serve(ln)
}

func serve(ln net.Listener) {
	r := &relay{games: map[string]*game{}, waiting: map[string]chan net.Conn{}, open: map[string]int{}, bad: map[string][]time.Time{}}
	go r.clean()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go r.handle(conn)
	}
}

func address(c net.Conn) string {
	h, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	return h
}

// readLine reads a line byte by byte: what follows is not the relay's.
func readLine(c net.Conn) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for len(line) < 100 {
		if _, err := c.Read(b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return strings.TrimSpace(string(line)), nil
		}
		line = append(line, b[0])
	}
	return "", fmt.Errorf("line too long")
}

func (r *relay) handle(conn net.Conn) {
	from := address(conn)
	r.mu.Lock()
	r.open[from]++
	many := r.open[from] > maxPerAddress
	r.mu.Unlock()
	defer func() {
		conn.Close()
		r.mu.Lock()
		if r.open[from]--; r.open[from] <= 0 {
			delete(r.open, from)
		}
		r.mu.Unlock()
	}()
	if many {
		return
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := readLine(conn)
	f := strings.Fields(line)
	if err != nil || len(f) != 3 || f[0] != "KEYUP" {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	switch f[1] {
	case "HOST":
		r.host(conn, f[2])
	case "DATA":
		r.data(conn, f[2])
	case "JOIN":
		r.join(conn, f[2], from)
	}
}

func random(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		log.Fatal(err)
	}
	return int(v.Int64())
}

func newCode() string {
	const letters = "ABCDEFGHJKLMNPRSTUVWXYZ" // none that look like a number
	b := []byte{letters[random(len(letters))], letters[random(len(letters))], letters[random(len(letters))]}
	return string(b) + fmt.Sprintf("%04d", random(10000))
}

func (r *relay) host(conn net.Conn, want string) {
	r.mu.Lock()
	var g *game
	// A host whose line broke gets the same code again.
	if old, ok := r.games[want]; ok && old.away() {
		g = old
	} else if len(r.games) < maxGames {
		code := newCode()
		for r.games[code] != nil {
			code = newCode()
		}
		g = &game{code: code}
		r.games[code] = g
	}
	r.mu.Unlock()
	if g == nil {
		fmt.Fprintln(conn, "NO The relay is full")
		return
	}
	g.mu.Lock()
	g.conn, g.left = conn, time.Time{}
	g.mu.Unlock()
	log.Printf("game open, %d in all", r.count())
	if g.say("CODE %s", g.code) != nil {
		return
	}
	in := bufio.NewReader(conn)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(idle))
		line, err := in.ReadString('\n')
		if err != nil {
			break
		}
		if strings.TrimSpace(line) == "PING" && g.say("PONG") != nil {
			break
		}
	}
	r.mu.Lock()
	g.mu.Lock()
	if g.conn == conn {
		g.conn, g.left = nil, time.Now()
	}
	g.mu.Unlock()
	r.mu.Unlock()
}

func (r *relay) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.games)
}

func (r *relay) join(conn net.Conn, code, from string) {
	r.mu.Lock()
	recent := r.bad[from][:0]
	for _, t := range r.bad[from] {
		if time.Since(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	r.bad[from] = recent
	if len(recent) >= badJoins {
		r.mu.Unlock()
		fmt.Fprintln(conn, "NO Too many wrong codes. Wait a minute")
		return
	}
	g := r.games[code]
	if g == nil || g.away() {
		r.bad[from] = append(r.bad[from], time.Now())
		r.mu.Unlock()
		fmt.Fprintln(conn, "NO There is no game with that code")
		return
	}
	id := fmt.Sprintf("%016x%016x", random(1<<62), random(1<<62))
	ch := make(chan net.Conn, 1)
	r.waiting[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.waiting, id)
		r.mu.Unlock()
	}()
	if g.say("GUEST %s", id) != nil {
		fmt.Fprintln(conn, "NO The host does not answer")
		return
	}
	select {
	case host := <-ch:
		defer host.Close()
		if _, err := fmt.Fprintln(host, "OK"); err != nil {
			return
		}
		if _, err := fmt.Fprintln(conn, "OK"); err != nil {
			return
		}
		pass(host, conn)
	case <-time.After(10 * time.Second):
		fmt.Fprintln(conn, "NO The host does not answer")
	}
}

// data is the host's line for a friend. The friend's side does the work;
// this one waits for it.
func (r *relay) data(conn net.Conn, id string) {
	r.mu.Lock()
	ch := r.waiting[id]
	delete(r.waiting, id)
	r.mu.Unlock()
	if ch == nil {
		return
	}
	done := &notify{Conn: conn, done: make(chan struct{})}
	ch <- done
	<-done.done
}

// notify is a line that says when it is closed.
type notify struct {
	net.Conn
	once sync.Once
	done chan struct{}
}

func (n *notify) Close() error {
	n.once.Do(func() { close(n.done) })
	return n.Conn.Close()
}

// pass passes on what comes in over each line to the other.
func pass(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	one := func(to, from net.Conn) {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		for {
			_ = from.SetReadDeadline(time.Now().Add(idle))
			n, err := from.Read(buf)
			if n > 0 {
				_ = to.SetWriteDeadline(time.Now().Add(30 * time.Second))
				if _, err := to.Write(buf[:n]); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		a.Close()
		b.Close()
	}
	go one(a, b)
	go one(b, a)
	wg.Wait()
}

// clean forgets games whose host has gone.
func (r *relay) clean() {
	for {
		time.Sleep(30 * time.Second)
		r.mu.Lock()
		for code, g := range r.games {
			g.mu.Lock()
			if !g.left.IsZero() && time.Since(g.left) > 3*time.Minute {
				delete(r.games, code)
			}
			g.mu.Unlock()
		}
		for from, l := range r.bad {
			if len(l) == 0 || time.Since(l[len(l)-1]) > time.Minute {
				delete(r.bad, from)
			}
		}
		r.mu.Unlock()
	}
}
