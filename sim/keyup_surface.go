// sim/keyup_surface.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: an airport's surface, for the tower cab (Sam, 31-12): the taxiway
// centerlines as a network with their names, the hold lines, the parking
// positions, and what the ASDE-X and the tower cab display draw. It comes
// from resources/surface/<airport>.json. Everything there is in feet east
// and north of a reference point; aircraft on the surface move in that
// frame.

import (
	"container/heap"
	"encoding/json"
	gomath "math"
	"slices"
	"strings"
	"sync"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

// FeetPt is a point in feet east and north of a surface's reference point.
type FeetPt [2]float32

func (p FeetPt) sub(q FeetPt) FeetPt             { return FeetPt{p[0] - q[0], p[1] - q[1]} }
func (p FeetPt) add(q FeetPt) FeetPt             { return FeetPt{p[0] + q[0], p[1] + q[1]} }
func (p FeetPt) scale(s float32) FeetPt          { return FeetPt{p[0] * s, p[1] * s} }
func (p FeetPt) len() float32                    { return float32(gomath.Hypot(float64(p[0]), float64(p[1]))) }
func (p FeetPt) dist(q FeetPt) float32           { return p.sub(q).len() }
func (p FeetPt) dot(q FeetPt) float32            { return p[0]*q[0] + p[1]*q[1] }
func (p FeetPt) lerp(q FeetPt, t float32) FeetPt { return p.add(q.sub(p).scale(t)) }

// feetHeading is the true heading of the vector.
func feetHeading(v FeetPt) float32 {
	h := float32(gomath.Atan2(float64(v[0]), float64(v[1])) * 180 / gomath.Pi)
	if h < 0 {
		h += 360
	}
	return h
}

// headingVec is the unit vector of a true heading.
func headingVec(h float32) FeetPt {
	r := float64(h) * gomath.Pi / 180
	return FeetPt{float32(gomath.Sin(r)), float32(gomath.Cos(r))}
}

// turnFrom is the angle from heading a to heading b, -180 to 180, right
// positive.
func turnFrom(a, b float32) float32 {
	d := float32(gomath.Mod(float64(b-a)+540, 360)) - 180
	return d
}

// SurfaceRunwayEnd is one end of a runway: its number, and its threshold.
type SurfaceRunwayEnd struct {
	ID   string `json:"id"`
	Node int    `json:"node"`
	P    FeetPt `json:"p"`
}

// SurfaceRunway is a strip of pavement with its two ends.
type SurfaceRunway struct {
	ID    string              `json:"id"` // "18R/36L"
	Ends  [2]SurfaceRunwayEnd `json:"ends"`
	Width float32             `json:"width"`
}

// SurfaceEdge is a piece of centerline between two nodes.
type SurfaceEdge struct {
	A      int      `json:"a"`
	B      int      `json:"b"`
	Name   string   `json:"n"` // the taxiway, "" for a lead-in or a ramp line
	Runway string   `json:"r"` // the runway whose centerline it is
	P      []FeetPt `json:"p"` // points between the nodes

	pts    []FeetPt
	length float32
}

// SurfaceHold is a hold line, where it crosses a centerline.
type SurfaceHold struct {
	Node   int       `json:"node"`
	Runway string    `json:"r"`
	Line   [2]FeetPt `json:"line"`
}

// SurfaceStand is a parking position.
type SurfaceStand struct {
	ID   string  `json:"id"`
	Ramp string  `json:"ramp"`
	Kind string  `json:"kind"` // who parks there: AIR, FDX, FEED, UPS, CGO, MIL, GA
	Hdg  float32 `json:"hdg"`
	Node int     `json:"node"`
	Join int     `json:"join"` // the node of the ramp line behind it
	Size int     `json:"size"`
	Push bool    `json:"push"`
	// Airlines are those that use this gate, "" for anyone.
	Airlines string `json:"air"`

	// OnTaxiway is the taxiway a pushback ends on, if that is the movement
	// area: then ground approves the push. Behind the other positions is a
	// ramp, where the aircraft push without calling (Sam, 31-12).
	OnTaxiway string `json:"-"`
}

// SurfacePoly is an area of the ASDE-X map: taxiway, apron, structure or
// runway; its first ring is the outline and the others are holes.
type SurfacePoly struct {
	Type  string     `json:"t"`
	Rings [][]FeetPt `json:"r"`
}

// SurfaceCabShape is a line or an area of the tower cab map.
type SurfaceCabShape struct {
	Color string     `json:"c"`
	Width float32    `json:"w"`
	Line  []FeetPt   `json:"l"`
	Fill  [][]FeetPt `json:"f"`
}

// Surface is an airport's surface.
type Surface struct {
	Airport   av.ICAOAirportCode `json:"airport"`
	Ref       [2]float64         `json:"ref"` // latitude, longitude
	Elevation float32            `json:"elevation"`
	Tower     [2]float64         `json:"tower"`
	Source    string             `json:"source"`
	// BlanketCrossings says that ground may cross a runway that is not in
	// use without asking local; BlanketReleases that the tower may depart
	// aircraft without a release from the TRACON for each. The sim has no
	// releases for each departure yet.
	BlanketCrossings bool `json:"blanket_crossings"`
	BlanketReleases  bool `json:"blanket_releases"`
	// SAID says that the airport has the Surface Awareness Initiative
	// Display and not an ASDE-X: the same display, but it sees only what
	// transmits ADS-B, and there is no safety logic.
	SAID bool `json:"said"`
	// RampTaxiways are the named taxiways on a ramp: no movement area.
	RampTaxiways []string `json:"ramp_taxiways"`
	// ASDEXRotate is how far the ASDE-X has the map turned by default.
	ASDEXRotate int               `json:"asdex_rotate"`
	Runways     []SurfaceRunway   `json:"runways"`
	Nodes       []FeetPt          `json:"nodes"`
	Edges       []SurfaceEdge     `json:"edges"`
	Holds       []SurfaceHold     `json:"holds"`
	Stands      []SurfaceStand    `json:"stands"`
	ASDEX       []SurfacePoly     `json:"asdex"`
	Cab         []SurfaceCabShape `json:"cab"`

	adj    [][]surfaceLink
	holdAt map[int]string // node -> runway
	// holdTwy is the taxiway a hold line is on.
	holdTwy map[int]string
	names   []string
}

// surfaceLink is an edge from a node: forward if the node is its A.
type surfaceLink struct {
	edge    int
	forward bool
}

const feetPerDegree = 6076.12 * 60

var surfaceCache = struct {
	sync.Mutex
	m map[av.ICAOAirportCode]*Surface
}{m: make(map[av.ICAOAirportCode]*Surface)}

// LoadSurface returns the surface of an airport, or nil if KeyUp has none
// for it.
func LoadSurface(airport av.ICAOAirportCode) *Surface {
	surfaceCache.Lock()
	defer surfaceCache.Unlock()
	if sf, ok := surfaceCache.m[airport]; ok {
		return sf
	}
	path := "surface/" + string(airport) + ".json"
	var sf *Surface
	if util.ResourceExists(path) {
		sf = &Surface{}
		if err := json.Unmarshal(util.LoadResourceBytes(path), sf); err != nil {
			sf = nil
		} else {
			sf.init()
		}
	}
	surfaceCache.m[airport] = sf
	return sf
}

func (sf *Surface) init() {
	sf.adj = make([][]surfaceLink, len(sf.Nodes))
	seen := map[string]bool{}
	for i := range sf.Edges {
		e := &sf.Edges[i]
		e.pts = append(append([]FeetPt{sf.Nodes[e.A]}, e.P...), sf.Nodes[e.B])
		for j := 1; j < len(e.pts); j++ {
			e.length += e.pts[j].dist(e.pts[j-1])
		}
		sf.adj[e.A] = append(sf.adj[e.A], surfaceLink{i, true})
		sf.adj[e.B] = append(sf.adj[e.B], surfaceLink{i, false})
		if e.Name != "" && !seen[e.Name] {
			seen[e.Name] = true
			sf.names = append(sf.names, e.Name)
		}
	}
	slices.Sort(sf.names)
	sf.findPushes()
	sf.holdAt = make(map[int]string)
	sf.holdTwy = make(map[int]string)
	for _, h := range sf.Holds {
		sf.holdAt[h.Node] = h.Runway
		for _, l := range sf.adj[h.Node] {
			if e := &sf.Edges[l.edge]; e.Name != "" && (sf.holdTwy[h.Node] == "" || sf.leadsOn(h.Runway, h.Node, e, l.forward)) {
				sf.holdTwy[h.Node] = e.Name
			}
		}
	}
	// The fillets beside a taxiway have no name of their own.
	for _, h := range sf.Holds {
		best := float32(130)
		for _, o := range sf.Holds {
			if d := sf.Nodes[o.Node].dist(sf.Nodes[h.Node]); sf.holdTwy[h.Node] == "" && o.Runway == h.Runway && d < best {
				for _, l := range sf.adj[o.Node] {
					if n := sf.Edges[l.edge].Name; n != "" {
						best, sf.holdTwy[h.Node] = d, n
						break
					}
				}
			}
		}
	}
}

// findPushes finds the parking positions that push back on to a taxiway.
func (sf *Surface) findPushes() {
	for i := range sf.Stands {
		st := &sf.Stands[i]
		if !st.Push || sf.OnApron(sf.Nodes[st.Join]) {
			continue
		}
		best := float32(40)
		for j := range sf.Edges {
			if e := &sf.Edges[j]; e.Name != "" && e.Runway == "" {
				if _, off, _ := e.nearest(sf.Nodes[st.Join]); off < best {
					best, st.OnTaxiway = off, e.Name
				}
			}
		}
	}
}

// TaxiwayNames are the names of the airport's taxiways.
func (sf *Surface) TaxiwayNames() []string { return sf.names }

// ToFeet converts a position to the surface's frame.
func (sf *Surface) ToFeet(p math.Point2LL) FeetPt {
	cs := gomath.Cos(sf.Ref[0] * gomath.Pi / 180)
	return FeetPt{float32((float64(p[0]) - sf.Ref[1]) * feetPerDegree * cs), float32((float64(p[1]) - sf.Ref[0]) * feetPerDegree)}
}

// ToLL converts a point of the surface's frame to a position.
func (sf *Surface) ToLL(p FeetPt) math.Point2LL {
	cs := gomath.Cos(sf.Ref[0] * gomath.Pi / 180)
	return math.Point2LL{float32(sf.Ref[1] + float64(p[0])/(feetPerDegree*cs)), float32(sf.Ref[0] + float64(p[1])/feetPerDegree)}
}

// TowerFeet is where the tower stands.
func (sf *Surface) TowerFeet() FeetPt {
	cs := gomath.Cos(sf.Ref[0] * gomath.Pi / 180)
	return FeetPt{float32((sf.Tower[1] - sf.Ref[1]) * feetPerDegree * cs), float32((sf.Tower[0] - sf.Ref[0]) * feetPerDegree)}
}

// RunwayEnd finds a runway end by its number: its strip, the threshold and
// the far end. ok is false if the airport has no such runway.
func (sf *Surface) RunwayEnd(id string) (rw *SurfaceRunway, thr, far FeetPt, ok bool) {
	id = strings.TrimLeft(id, "0")
	for i := range sf.Runways {
		r := &sf.Runways[i]
		if r.Ends[0].ID == id {
			return r, r.Ends[0].P, r.Ends[1].P, true
		} else if r.Ends[1].ID == id {
			return r, r.Ends[1].P, r.Ends[0].P, true
		}
	}
	return nil, FeetPt{}, FeetPt{}, false
}

// RunwayIDs are the numbers of the airport's runways, both ends of each.
func (sf *Surface) RunwayIDs() []string {
	var ids []string
	for _, r := range sf.Runways {
		ids = append(ids, r.Ends[0].ID, r.Ends[1].ID)
	}
	return ids
}

// StripOf is the ID of the strip a runway end belongs to: "18R/36L" for
// "36L"; a strip's own ID is returned as it is.
func (sf *Surface) StripOf(id string) string {
	if strings.Contains(id, "/") {
		return id
	}
	if rw, _, _, ok := sf.RunwayEnd(id); ok {
		return rw.ID
	}
	return ""
}

// Along gives the distance along and off the centerline of the strip, from
// its first end, right positive.
func (r *SurfaceRunway) Along(p FeetPt) (along, off float32) { return r.onStrip(p) }

// Contains reports whether p is on the runway, or within margin feet of its
// edge.
func (r *SurfaceRunway) Contains(p FeetPt, margin float32) bool { return r.contains(p, margin) }

// Length is the length of the runway in feet.
func (r *SurfaceRunway) Length() float32 { return r.length() }

// onStrip gives the distance along and off the centerline of the strip, from
// its first end.
func (r *SurfaceRunway) onStrip(p FeetPt) (along, off float32) {
	d := r.Ends[1].P.sub(r.Ends[0].P)
	l := d.len()
	d = d.scale(1 / l)
	v := p.sub(r.Ends[0].P)
	return v.dot(d), v[0]*d[1] - v[1]*d[0]
}

func (r *SurfaceRunway) length() float32 { return r.Ends[0].P.dist(r.Ends[1].P) }

// contains reports whether p is on the runway, or within margin feet of its
// edge.
func (r *SurfaceRunway) contains(p FeetPt, margin float32) bool {
	along, off := r.onStrip(p)
	return along > -margin && along < r.length()+margin && gomath.Abs(float64(off)) < float64(r.Width/2+margin)
}

// InsideRings reports whether p is inside the area: in its outline and not
// in a hole.
func InsideRings(rings [][]FeetPt, p FeetPt) bool {
	in := false
	for _, r := range rings {
		for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
			if (r[i][1] > p[1]) != (r[j][1] > p[1]) &&
				p[0] < (r[j][0]-r[i][0])*(p[1]-r[i][1])/(r[j][1]-r[i][1])+r[i][0] {
				in = !in
			}
		}
	}
	return in
}

// OnApron reports whether p is on a ramp, outside the movement area.
func (sf *Surface) OnApron(p FeetPt) bool {
	if len(sf.RampTaxiways) > 0 {
		best, name := float32(90), ""
		for i := range sf.Edges {
			if e := &sf.Edges[i]; e.Name != "" && e.Runway == "" {
				if _, off, _ := e.nearest(p); off < best {
					best, name = off, e.Name
				}
			}
		}
		if slices.Contains(sf.RampTaxiways, name) {
			return true
		}
	}
	apron := false
	for _, a := range sf.ASDEX {
		if a.Type != "apron" && a.Type != "taxiway" {
			continue
		}
		if InsideRings(a.Rings, p) {
			if a.Type == "taxiway" {
				return false
			}
			apron = true
		}
	}
	return apron
}

///////////////////////////////////////////////////////////////////////////
// Routes

// PathHold is a hold line on a path that leads on to a runway.
type PathHold struct {
	D      float32 // distance along the path
	Runway string  // the strip
	Twy    string
}

// PathName says from where on a path the aircraft is on a taxiway.
type PathName struct {
	D    float32
	Name string
}

// SurfacePath is a way over the surface.
type SurfacePath struct {
	Pts   []FeetPt
	Cum   []float32 // distance along the path of each point
	Holds []PathHold
	Names []PathName
	Edges []PathEdge
	// Up is the rest of a departure's way, from the hold line on to the
	// runway (keyup_cabplan.go).
	Up []FeetPt `json:",omitempty"`
}

// PathEdge is a piece of the network a path follows, and which way.
type PathEdge struct {
	D       float32 // distance along the path where it begins
	Edge    int
	Forward bool
}

func (sp *SurfacePath) length() float32 {
	if len(sp.Cum) == 0 {
		return 0
	}
	return sp.Cum[len(sp.Cum)-1]
}

func (sp *SurfacePath) computeCum() {
	sp.Cum = make([]float32, len(sp.Pts))
	for i := 1; i < len(sp.Pts); i++ {
		sp.Cum[i] = sp.Cum[i-1] + sp.Pts[i].dist(sp.Pts[i-1])
	}
}

// at is the point at distance d along the path, and the heading there.
func (sp *SurfacePath) at(d float32) (FeetPt, float32) {
	n := len(sp.Pts)
	if n == 0 {
		return FeetPt{}, 0
	}
	if n == 1 {
		return sp.Pts[0], 0
	}
	i, _ := slices.BinarySearch(sp.Cum, d)
	i = min(max(i, 1), n-1)
	seg := sp.Cum[i] - sp.Cum[i-1]
	t := float32(0)
	if seg > 0 {
		t = min(max((d-sp.Cum[i-1])/seg, 0), 1)
	}
	return sp.Pts[i-1].lerp(sp.Pts[i], t), feetHeading(sp.Pts[i].sub(sp.Pts[i-1]))
}

// project is the distance along the path of the point of it nearest to p,
// and how far p is from it, looking only from distance from on.
func (sp *SurfacePath) project(p FeetPt, from float32) (d, off float32) {
	off = 1e9
	for i := 1; i < len(sp.Pts); i++ {
		if sp.Cum[i] < from {
			continue
		}
		a, b := sp.Pts[i-1], sp.Pts[i]
		v := b.sub(a)
		l := v.len()
		if l == 0 {
			continue
		}
		t := min(max(p.sub(a).dot(v)/(l*l), 0), 1)
		dd := sp.Cum[i-1] + t*l
		if dd < from {
			dd, t = from, (from-sp.Cum[i-1])/l
		}
		if o := a.lerp(b, t).dist(p); o < off {
			d, off = dd, o
		}
	}
	return
}

// nameAt is the taxiway at distance d along the path.
func (sp *SurfacePath) nameAt(d float32) string {
	name := ""
	for _, n := range sp.Names {
		if n.D > d {
			break
		}
		if n.Name != "" {
			name = n.Name
		}
	}
	return name
}

// routeState is where the search is: at the end of an edge, having used the
// first k of the named taxiways.
type routeState struct {
	edge    int
	forward bool
	k       int
}

type routeItem struct {
	st   routeState
	cost float32
}

type routeQueue []routeItem

func (q routeQueue) Len() int           { return len(q) }
func (q routeQueue) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q routeQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *routeQueue) Push(x any)        { *q = append(*q, x.(routeItem)) }
func (q *routeQueue) Pop() any {
	o := *q
	x := o[len(o)-1]
	*q = o[:len(o)-1]
	return x
}

func (e *SurfaceEdge) endNode(forward bool) int {
	if forward {
		return e.B
	}
	return e.A
}

// endHeading and startHeading are the headings at the end and the start of
// the edge, flown forward or backward.
func (e *SurfaceEdge) endHeading(forward bool) float32 {
	n := len(e.pts)
	if forward {
		return feetHeading(e.pts[n-1].sub(e.pts[n-2]))
	}
	return feetHeading(e.pts[0].sub(e.pts[1]))
}

func (e *SurfaceEdge) startHeading(forward bool) float32 {
	return feetHeadingRev(e.endHeading(!forward))
}

func feetHeadingRev(h float32) float32 {
	if h >= 180 {
		return h - 180
	}
	return h + 180
}

// RouteRequest is what a route has to do.
type RouteRequest struct {
	From     FeetPt
	Heading  float32
	AnyWay   bool            // the aircraft may start either way (on the ramp)
	Via      []string        // the taxiways of the clearance, in order
	Goals    map[int]float32 // the nodes it may end at, and the cost of each
	Stand    bool            // the goal is a parking position
	OnRunway bool            // it starts on a runway and may roll along it
	Sharp    bool            // a controller's route: back along the taxiway named, off an angled turnoff
	// Against are the pieces other traffic will come over, by which way it
	// goes: a route the other way over one is to be avoided.
	Against map[PathEdge]bool
	// Closed are the pieces that can't be used: somebody stands there.
	Closed map[int]bool
}

// Route finds the way over the taxiways for a request, or nil if there is
// none. It follows the taxiways named, over lead-ins in between; one that
// was left out is still found, at a price.
func (sf *Surface) Route(rq RouteRequest) *SurfacePath {
	const (
		offName    = 14  // times the length, for a taxiway not in the clearance
		noNameTaxi = 1.0 // without taxiways given, any
		leadIn     = 1.3
	)
	// Where to start: the nearest pieces of centerline the aircraft can
	// follow.
	type start struct {
		st   routeState
		s    float32 // distance along the edge, in the direction taken
		cost float32
	}
	var starts []start
	best := float32(1e9)
	for i := range sf.Edges {
		e := &sf.Edges[i]
		if e.Runway != "" && !rq.OnRunway {
			continue
		}
		d, off, h := e.nearest(rq.From)
		if off > 220 {
			continue
		}
		best = min(best, off)
		for _, fwd := range []bool{true, false} {
			hh := h
			if !fwd {
				hh = feetHeadingRev(h)
			}
			turn := float32(gomath.Abs(float64(turnFrom(rq.Heading, hh))))
			if !rq.AnyWay && turn > 100 {
				continue
			}
			s := d
			if !fwd {
				s = e.length - d
			}
			c := off * 12
			if !rq.AnyWay {
				c += turn * 3
			}
			starts = append(starts, start{st: routeState{edge: i, forward: fwd, k: -1}, s: s, cost: c})
		}
	}
	if len(starts) == 0 {
		return nil
	}
	step := func(k int, e *SurfaceEdge, length float32) (int, float32) {
		if e.Runway != "" {
			if rq.OnRunway {
				return k, length
			}
			return k, length * 40
		}
		if e.Name == "" {
			return k, length * leadIn
		}
		if len(rq.Via) == 0 {
			return k, length * noNameTaxi
		}
		if k >= 0 && rq.Via[k] == e.Name {
			return k, length
		}
		if k+1 < len(rq.Via) && rq.Via[k+1] == e.Name {
			return k + 1, length
		}
		return k, length * offName
	}

	dist := make(map[routeState]float32)
	prev := make(map[routeState]routeState)
	startAt := make(map[routeState]start)
	var q routeQueue
	for _, st := range starts {
		if st.cost > best*12+320 {
			continue
		}
		e := &sf.Edges[st.st.edge]
		k, c := step(-1, e, e.length-st.s)
		ns := routeState{st.st.edge, st.st.forward, k}
		c += st.cost
		if o, ok := dist[ns]; !ok || c < o {
			dist[ns] = c
			startAt[ns] = st
			delete(prev, ns)
			heap.Push(&q, routeItem{ns, c})
		}
	}
	var goal routeState
	goalCost := float32(1e18)
	found := false
	for q.Len() > 0 {
		it := heap.Pop(&q).(routeItem)
		if it.cost > dist[it.st] {
			continue
		}
		if it.cost > goalCost {
			break
		}
		e := &sf.Edges[it.st.edge]
		node := e.endNode(it.st.forward)
		if gc, ok := rq.Goals[node]; ok {
			left := len(rq.Via) - 1 - it.st.k
			if left == 1 && sf.holdTwy[node] == rq.Via[len(rq.Via)-1] {
				left = 0 // the hold line on the last taxiway
			}
			c := it.cost + gc + float32(max(0, left))*9000
			if c < goalCost {
				goalCost, goal, found = c, it.st, true
			}
			if rq.Stand {
				continue
			}
		}
		in := e.endHeading(it.st.forward)
		for _, l := range sf.adj[node] {
			if l.edge == it.st.edge || rq.Closed[l.edge] {
				continue
			}
			ne := &sf.Edges[l.edge]
			turn := float32(gomath.Abs(float64(turnFrom(in, ne.startHeading(l.forward)))))
			if turn > 125 && !(rq.Sharp && turn < 172 && ne.Name != "" && ne.Name != e.Name && slices.Contains(rq.Via, ne.Name)) {
				continue
			}
			// Not through somebody's parking position.
			if len(sf.adj[ne.endNode(l.forward)]) == 1 {
				if _, ok := rq.Goals[ne.endNode(l.forward)]; !ok {
					continue
				}
			}
			k, c := step(it.st.k, ne, ne.length)
			if rq.Against[PathEdge{Edge: l.edge, Forward: !l.forward}] {
				c = c*6 + 3000
			}
			c += it.cost
			if turn > 30 {
				c += (turn - 30) * 6
			}
			// Without a route given, not over a runway if it can be helped.
			if rw, ok := sf.holdAt[node]; ok && len(rq.Via) == 0 && sf.leadsOn(rw, node, ne, l.forward) {
				c += 2500
			}
			ns := routeState{l.edge, l.forward, k}
			if o, ok := dist[ns]; !ok || c < o {
				dist[ns] = c
				prev[ns] = it.st
				delete(startAt, ns)
				heap.Push(&q, routeItem{ns, c})
			}
		}
	}
	if !found {
		return nil
	}

	// The way back, and its points.
	var chain []routeState
	for st := goal; ; {
		chain = append(chain, st)
		p, ok := prev[st]
		if !ok {
			break
		}
		st = p
	}
	slices.Reverse(chain)
	path := &SurfacePath{}
	type mark struct {
		p    FeetPt
		hold string
		twy  string
		name string
		isN  bool
		edge PathEdge
		isE  bool
	}
	var marks []mark
	add := func(p FeetPt) {
		if n := len(path.Pts); n == 0 || path.Pts[n-1].dist(p) > 0.5 {
			path.Pts = append(path.Pts, p)
		}
	}
	add(rq.From)
	last := ""
	for i, st := range chain {
		e := &sf.Edges[st.edge]
		pts := slices.Clone(e.pts)
		if !st.forward {
			slices.Reverse(pts)
		}
		if i == 0 {
			// From where the aircraft is.
			pts = cutFront(pts, startAt[st].s+min(40, e.length/3))
		} else {
			from := e.A
			if !st.forward {
				from = e.B
			}
			if rw, ok := sf.holdAt[from]; ok && sf.leadsOn(rw, from, e, st.forward) {
				marks = append(marks, mark{p: pts[0], hold: rw, twy: util.Select(sf.holdTwy[from] != "", sf.holdTwy[from], last)})
			}
		}
		name := e.Name
		if e.Runway != "" {
			name = "RWY"
		}
		if name != "" {
			last = name
		}
		if len(pts) > 0 {
			marks = append(marks, mark{p: pts[0], edge: PathEdge{Edge: st.edge, Forward: st.forward}, isE: true})
			marks = append(marks, mark{p: pts[0], name: name, isN: true})
		}
		for _, p := range pts {
			add(p)
		}
	}
	// A hold line at the goal itself leads on to the runway.
	end := sf.Edges[goal.edge].endNode(goal.forward)
	path.Pts = roundCorners(path.Pts)
	path.computeCum()
	from := float32(0)
	for _, m := range marks {
		d, _ := path.project(m.p, from)
		if m.isE {
			m.edge.D = d
			path.Edges = append(path.Edges, m.edge)
		} else if m.isN {
			path.Names = append(path.Names, PathName{D: d, Name: m.name})
		} else {
			path.Holds = append(path.Holds, PathHold{D: d, Runway: m.hold, Twy: m.twy})
		}
		from = max(from, d-60)
	}
	if rw, ok := sf.holdAt[end]; ok && !rq.Stand {
		path.Holds = append(path.Holds, PathHold{D: path.length(), Runway: rw, Twy: util.Select(sf.holdTwy[end] != "", sf.holdTwy[end], last)})
	}
	return path
}

// leadsOn reports whether the edge, taken from the node with a hold line,
// goes toward the runway of that line.
func (sf *Surface) leadsOn(strip string, node int, e *SurfaceEdge, forward bool) bool {
	for i := range sf.Runways {
		if r := &sf.Runways[i]; r.ID == strip {
			_, o0 := r.onStrip(sf.Nodes[node])
			_, o1 := r.onStrip(sf.Nodes[e.endNode(forward)])
			a0, a1 := gomath.Abs(float64(o0)), gomath.Abs(float64(o1))
			return a1 < a0-1 || o0*o1 < 0
		}
	}
	return false
}

// nearest is the distance along the edge of the point nearest to p, how far
// it is, and the heading of the edge there.
func (e *SurfaceEdge) nearest(p FeetPt) (d, off, hdg float32) {
	off = 1e9
	cum := float32(0)
	for i := 1; i < len(e.pts); i++ {
		a, b := e.pts[i-1], e.pts[i]
		v := b.sub(a)
		l := v.len()
		if l == 0 {
			continue
		}
		t := min(max(p.sub(a).dot(v)/(l*l), 0), 1)
		if o := a.lerp(b, t).dist(p); o < off {
			d, off, hdg = cum+t*l, o, feetHeading(v)
		}
		cum += l
	}
	return
}

// cutFront drops the first s feet of the points.
func cutFront(pts []FeetPt, s float32) []FeetPt {
	for i := 1; i < len(pts); i++ {
		l := pts[i].dist(pts[i-1])
		if s < l {
			return append([]FeetPt{pts[i-1].lerp(pts[i], s/l)}, pts[i:]...)
		}
		s -= l
	}
	return pts[len(pts)-1:]
}

// roundCorners makes the sharp corners of a path into turns an aircraft can
// follow.
func roundCorners(pts []FeetPt) []FeetPt {
	if len(pts) < 3 {
		return pts
	}
	out := []FeetPt{pts[0]}
	for i := 1; i+1 < len(pts); i++ {
		a, b, c := pts[i-1], pts[i], pts[i+1]
		turn := float32(gomath.Abs(float64(turnFrom(feetHeading(b.sub(a)), feetHeading(c.sub(b))))))
		cut := min(a.dist(b)/2, b.dist(c)/2, 75)
		if turn < 22 || cut < 4 {
			out = append(out, b)
			continue
		}
		p, q := b.lerp(a, cut/a.dist(b)), b.lerp(c, cut/b.dist(c))
		for j := range 7 {
			t := float32(j) / 6
			out = append(out, p.lerp(b, t).lerp(b.lerp(q, t), t))
		}
	}
	return append(out, pts[len(pts)-1])
}

// HoldGoals are the hold lines at which an aircraft that departs from runway
// waits, with what each costs: nothing at the full length, more for an
// intersection, by the runway it gives up.
func (sf *Surface) HoldGoals(runway string, via []string) map[int]float32 {
	rw, thr, far, ok := sf.RunwayEnd(runway)
	if !ok {
		return nil
	}
	goals := make(map[int]float32)
	dir := far.sub(thr).scale(1 / rw.length())
	last := ""
	if len(via) > 0 {
		last = via[len(via)-1]
	}
	for _, h := range sf.Holds {
		if h.Runway != rw.ID {
			continue
		}
		p := h.Line[0].lerp(h.Line[1], 0.5)
		lost := p.sub(thr).dot(dir)
		if lost > rw.length()*0.6 || lost < -900 {
			continue
		}
		c := max(0, lost-250) * 4
		if last != "" {
			if sf.holdTwy[h.Node] == last {
				c = max(0, lost-250) * 0.02
			}
		}
		goals[h.Node] = c
	}
	return goals
}
