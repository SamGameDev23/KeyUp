// cmd/vice/keyup_cabtiles.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the satellite picture under the tower cab display. CRC shows one
// that the facility engineer made from ArcGIS World Imagery (Sam made
// Memphis'); KeyUp gets the same imagery itself, for the part that is in
// view, and keeps it on disk. Nothing of it comes with KeyUp. Without
// internet the display has a plain background.

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	gomath "math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/log"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

const (
	cabTileURL         = "https://services.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}"
	cabTileAttribution = "Imagery: Esri, Maxar, Earthstar Geographics, and the GIS User Community"
	cabTileMinZoom     = 10
	cabTileMaxZoom     = 18
	cabTileMax         = 500 // textures kept
)

type cabTileKey struct{ z, x, y int }

type cabTile struct {
	tex     uint32
	img     image.Image
	loading bool
	failed  time.Time
	used    int
}

// cabTileMap gets and draws the tiles.
type cabTileMap struct {
	mu    sync.Mutex
	tiles map[cabTileKey]*cabTile
	queue chan cabTileKey
	frame int
	url   string
	dir   string
	lg    *log.Logger
	got   bool // any tile came in
}

func makeCabTileMap(lg *log.Logger) *cabTileMap {
	t := &cabTileMap{tiles: make(map[cabTileKey]*cabTile), queue: make(chan cabTileKey, 512), url: cabTileURL, lg: lg}
	if u := os.Getenv("KEYUP_TILES"); u != "" {
		t.url = u // to test with
	} else if dir, err := os.UserCacheDir(); err == nil {
		t.dir = filepath.Join(dir, "KeyUp", "imagery")
	}
	for range 6 {
		go t.fetcher()
	}
	return t
}

func (t *cabTileMap) fetcher() {
	client := &http.Client{Timeout: 20 * time.Second}
	for k := range t.queue {
		img, err := t.fetch(client, k)
		t.mu.Lock()
		if tl := t.tiles[k]; tl != nil {
			tl.loading = false
			if err != nil {
				tl.failed = time.Now()
				t.lg.Warnf("imagery %v: %v", k, err)
			} else {
				tl.img, t.got = img, true
			}
		}
		t.mu.Unlock()
	}
}

func (t *cabTileMap) fetch(client *http.Client, k cabTileKey) (image.Image, error) {
	path := ""
	if t.dir != "" {
		path = filepath.Join(t.dir, strconv.Itoa(k.z), strconv.Itoa(k.x), strconv.Itoa(k.y)+".jpg")
		if b, err := os.ReadFile(path); err == nil {
			if img, _, err := image.Decode(bytes.NewReader(b)); err == nil {
				return img, nil
			}
		}
	}
	url := strings.NewReplacer("{z}", strconv.Itoa(k.z), "{x}", strconv.Itoa(k.x), "{y}", strconv.Itoa(k.y)).Replace(t.url)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KeyUp ATC trainer (github.com/SamGameDev23/KeyUp)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if path != "" && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		_ = os.WriteFile(path, b, 0o644)
	}
	return img, nil
}

// beginFrame makes textures of what came in, a few per frame, and lets go of
// what was not used for a while.
func (t *cabTileMap) beginFrame(r renderer.Renderer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.frame++
	n := 0
	for _, tl := range t.tiles {
		if tl.img != nil && tl.tex == 0 && n < 6 {
			tl.tex = r.CreateTextureFromImage(tl.img, false)
			tl.img = nil
			n++
		}
	}
	if len(t.tiles) > cabTileMax && t.frame%60 == 0 {
		for k, tl := range t.tiles {
			if t.frame-tl.used > 600 && !tl.loading {
				if tl.tex != 0 {
					r.DestroyTexture(tl.tex)
				}
				delete(t.tiles, k)
			}
		}
	}
}

// texture is the texture of a tile, or 0 if it isn't there (yet).
func (t *cabTileMap) texture(k cabTileKey, want bool) uint32 {
	tl := t.tiles[k]
	if tl == nil {
		if !want {
			return 0
		}
		tl = &cabTile{}
		t.tiles[k] = tl
	}
	tl.used = t.frame
	if want && tl.tex == 0 && tl.img == nil && !tl.loading && time.Since(tl.failed) > 30*time.Second {
		select {
		case t.queue <- k:
			tl.loading = true
		default:
		}
	}
	return tl.tex
}

// cabMercator is the place of a point of the surface in the tiles of a zoom
// level.
type cabMercator struct {
	lat0, lon0, cos float64
}

const cabFeetPerDegree = 6076.12 * 60

func makeCabMercator(sf *sim.Surface) cabMercator {
	return cabMercator{sf.Ref[0], sf.Ref[1], gomath.Cos(sf.Ref[0] * gomath.Pi / 180)}
}

func (m cabMercator) tile(p sim.FeetPt, z int) (x, y float64) {
	lat := (m.lat0 + float64(p[1])/cabFeetPerDegree) * gomath.Pi / 180
	lon := m.lon0 + float64(p[0])/(cabFeetPerDegree*m.cos)
	n := gomath.Exp2(float64(z))
	return n * (lon + 180) / 360, n * (1 - gomath.Asinh(gomath.Tan(lat))/gomath.Pi) / 2
}

func (m cabMercator) feet(x, y float64, z int) sim.FeetPt {
	n := gomath.Exp2(float64(z))
	lon := x/n*360 - 180
	lat := gomath.Atan(gomath.Sinh(gomath.Pi*(1-2*y/n))) * 180 / gomath.Pi
	return sim.FeetPt{float32((lon - m.lon0) * cabFeetPerDegree * m.cos), float32((lat - m.lat0) * cabFeetPerDegree)}
}

// draw draws the tiles in view within reach feet of the airport.
func (t *cabTileMap) draw(dl *imgui.DrawList, v *cabViewport, sf *sim.Surface, reach float32, tint uint32, lowRes bool) {
	m := makeCabMercator(sf)
	z := int(gomath.Ceil(gomath.Log2(156543.03*m.cos/(float64(v.FtPx)*0.3048)) - 0.35))
	z = min(max(z, cabTileMinZoom), util.Select(lowRes, 15, cabTileMaxZoom))

	// The tiles that touch the view.
	x0, y0, x1, y1 := gomath.Inf(1), gomath.Inf(1), gomath.Inf(-1), gomath.Inf(-1)
	for _, c := range []imgui.Vec2{v.min, {X: v.max.X, Y: v.min.Y}, v.max, {X: v.min.X, Y: v.max.Y}} {
		x, y := m.tile(v.feet(c), z)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for y := int(y0); y <= int(y1); y++ {
		for x := int(x0); x <= int(x1); x++ {
			mid := m.feet(float64(x)+0.5, float64(y)+0.5, z)
			size := feetDist(m.feet(float64(x), float64(y), z), m.feet(float64(x)+1, float64(y)+1, z)) / 2
			if !v.sees(mid, size) || feetDist(mid, sim.FeetPt{}) > reach+size {
				continue
			}
			// The tile, or a coarser one while it comes in.
			tex := t.texture(cabTileKey{z, x, y}, true)
			u0, w := [2]float32{0, 0}, float32(1)
			kx, ky := x, y
			for up := 1; tex == 0 && z-up >= cabTileMinZoom; up++ {
				w /= 2
				u0[0] = u0[0]/2 + float32(kx&1)/2
				u0[1] = u0[1]/2 + float32(ky&1)/2
				kx, ky = kx>>1, ky>>1
				tex = t.texture(cabTileKey{z - up, kx, ky}, up == 3)
			}
			if tex == 0 {
				continue
			}
			c := func(dx, dy int) imgui.Vec2 { return v.screen(m.feet(float64(x+dx), float64(y+dy), z)) }
			uv := func(dx, dy float32) imgui.Vec2 {
				return imgui.Vec2{X: u0[0] + (dx*0.996+0.002)*w, Y: u0[1] + (dy*0.996+0.002)*w}
			}
			dl.AddImageQuadV(*imgui.NewTextureRefTextureID(imgui.TextureID(tex)), c(0, 0), c(1, 0), c(1, 1), c(0, 1),
				uv(0, 0), uv(1, 0), uv(1, 1), uv(0, 1), tint)
		}
	}
}
