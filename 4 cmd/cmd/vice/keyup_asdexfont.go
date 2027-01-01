// cmd/vice/keyup_asdexfont.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the ASDE-X's text. It is a font of single lines of an even width,
// which is drawn here, with soft edges, at the sizes of the display's
// character size setting.

import (
	"fmt"
	"image"
	gomath "math"
	"strconv"
	"strings"

	"github.com/mmp/vice/renderer"
)

// asdexStrokes are the lines of the characters: points, joined by ">", in
// pixels at size 2, where a capital is 11 high and the next character starts
// 10 farther on.
var asdexStrokes = map[rune]string{
	'A':  "2.9,10.2>5.2,2.8>5.8,0.7>7.4,5.6>8.7,9.9 3.6,8.3>8,8.4",
	'B':  "2.8,0.8>2.8,10.2>6.7,10.2>7.7,9.3>8.7,8.3>8.7,7.4>7.7,6.4>6.7,5.5>2.8,5.5 6.7,5.5>7.7,4.6>8.7,3.6>8.7,2.7>7.7,1.7>6.7,0.8>2.8,0.8",
	'C':  "8.4,1.9>7,0.6>6.8,0.6>4.8,0.7>3.7,1.7>2.8,3.8>2.9,7.2>3.6,9.1>4.8,10.3>7.1,10.4>7.7,9.7>8.3,9.2",
	'D':  "2.8,0.8>2.9,10.3>6.2,10.1>7.8,9.3>8.6,7.8>8.8,4.8>8.3,2>6.2,0.8>2.8,1",
	'E':  "8.6,0.8>2.8,0.9>2.9,10.2>8.7,10.2 2.8,4.8>7.3,4.8 2.8,5.2>7.3,5.2",
	'F':  "8.6,0.8>2.8,0.9>2.8,10.2 2.8,4.8>7.3,4.8 2.8,5.2>7.3,5.2",
	'G':  "8.4,1.9>7.4,1>7.2,0.6>4.9,0.7>3.6,1.8>2.8,3.9>2.9,7.2>3.6,9>4.9,10.4>7,10.4>8.2,9.4>8.7,8.7>8.7,6.4>7.1,6.3",
	'H':  "2.8,0.8>2.8,10.2 8.7,0.8>8.7,10.2 2.8,5.5>8.7,5.5",
	'I':  "3.7,0.9>8.1,0.9 5.8,0.8>5.9,10.2 3.7,10.2>8.2,10.3",
	'J':  "8.7,0.8>8.7,8.3>7.7,9.3>6.7,10.2>4.8,10.2>3.8,9.3>2.8,8.3>2.8,7.4",
	'K':  "2.8,0.8>2.9,10.2 8.7,0.6>4.7,4.9>8.8,10.2",
	'L':  "2.8,0.8>2.8,10.1>8.7,10.2",
	'M':  "2.4,10.3>3.5,0.6>5.8,8.2>8,0.6>9.1,9.8",
	'N':  "2.8,10.2>2.9,0.8>8.7,10.2>8.7,0.8",
	'O':  "4.8,0.6>7.1,0.8>8.2,1.8>8.7,4.2>8.6,7.6>8.2,9.1>7.2,10.2>4.9,10.4>3.5,9>2.9,7.2>2.8,3.8>3.6,1.7>4.3,1.3",
	'P':  "2.8,10.2>2.9,0.8>7.1,0.9>8.4,1.7>8.7,2.9>8.7,3.4>8.3,5>6.8,5.5>2.8,5.7",
	'Q':  "4.8,0.8>6.7,0.8>7.7,1.7>8.7,2.7>8.7,8.3>7.7,9.3>6.7,10.2>4.8,10.2>3.8,9.3>2.8,8.3>2.8,2.7>3.8,1.7>4.8,0.8 6.7,7.4>8.7,10.2",
	'R':  "2.8,10.2>2.9,0.9>7.2,0.9>7.2,0.9>8.5,1.9>8.7,3.6>8.3,4.9>7.1,5.6>2.8,5.4 5.8,5.5>8.9,10.2",
	'S':  "8.2,1.4>7.9,1.3>7,0.6>4.9,0.7>3.6,1.8>3.5,2.3>3.5,3.6>3.7,4.5>7.3,5.8>8.5,6.9>8.6,8.4>8.4,9.1>7,10.4>4.9,10.4>3,8.8>2.8,8.7",
	'T':  "2.8,0.9>8.6,0.9 5.8,0.8>5.8,10.2",
	'U':  "2.8,0.8>2.8,8.1>3.5,9.3>4.9,10.4>7.1,10.4>8.4,9.1>8.7,8.3>8.7,0.8",
	'V':  "2.8,0.8>5.8,10.2>8.7,0.8",
	'W':  "2.4,0.8>3.6,10.4>5.8,2.8>8,10.4>9.1,1.1",
	'X':  "2.8,0.8>8.7,10.2 8.7,0.8>2.8,10.2",
	'Y':  "2.8,0.7>5.8,7>8.8,0.7 5.8,5.5>5.8,10.2",
	'Z':  "2.7,0.8>8.9,1>2.7,10.1>8.7,10.2",
	'0':  "4.8,0.6>7.1,0.7>6.6,0.6>8.6,2.5>9,6>8.4,9>7.1,10.4>4.6,10.4>4.7,10>3,8.8>2.8,3.1>3.6,1.7>4.9,0.8 9.2,1.1>2.1,10.4",
	'1':  "5.9,1.6>6.9,0.8>6.8,10.2",
	'2':  "3.6,1.2>4.9,0.6>7.1,0.6>8.7,2.1>8.4,4>2.4,9.9>8.7,10.3",
	'3':  "3.7,1.3>5.1,0.6>7.1,0.7>8.2,1.8>8.2,3.1>6.9,5>4.8,4.7 7.4,4.3>8.8,7>8.4,9>7.1,10.4>4.6,10.4>3,9.4",
	'4':  "8,10.2>8.1,0.6>2.8,7.5>9.1,7.6",
	'5':  "8.3,0.9>3.7,0.9>3.4,5.1>6.1,4.2>8.1,5.2>8.8,6.9>8.5,8.8>8.2,9.2>7,10.5>4,10.4>2.9,9.6",
	'6':  "7.8,0.9>4.9,0.5>2.8,2.7>2.9,8.1>3.4,9.2>4.9,10.4>7.1,10.4>7.5,9.9>8.4,9.1>8.7,7.4>8.3,5.4>6.7,4.4>3.8,4.6>3,5.7",
	'7':  "2.8,0.8>8.6,0.9>3.8,10.1",
	'8':  "5.2,0.6>7.1,0.7>8.2,1.9>8.2,3.6>8.1,3.4>6.5,5>4.7,4.7>3.8,4.3>3.4,2.5>3.5,1.9>4.7,0.8 4.8,4.6>2.8,6.6>2.8,8.1>3.5,9.2>4.9,10.4>7,10.4>8.3,9.2>8.7,8.4>8.6,6.1>7.2,4.5",
	'9':  "3.9,10.1>6.7,10.5>8.8,8.3>8.8,2.9>8.2,1.8>6.7,0.6>4.5,0.6>4.2,1.1>3.2,1.9>2.9,3.6>3.3,5.6>4.9,6.6>7.8,6.4>8.7,5.3",
	'/':  "3.3,10.4>8.3,0.7",
	'\\': "2.6,0.8>9,10.2",
	'.':  "5.6,9.4>6.1,9.9",
	':':  "5.9,2.8>6,4.3 6,8.8>6,10.2",
	',':  "5.6,9.4>6.1,9.9>5.2,12.2",
	';':  "5.8,3.6>5.8,4.6 5.8,9.3>5.8,10.2>4.8,12.1",
	'-':  "3.8,5.5>7.7,5.5",
	'+':  "3.8,5.5>7.7,5.5 5.8,3.6>5.8,7.4",
	'=':  "3.8,4.6>7.7,4.6 3.8,7.4>7.7,7.4",
	'*':  "5.8,2.7>5.8,8.3 3.8,3.6>7.7,7.4 7.7,3.6>3.8,7.4",
	'$':  "8.8,1.9>7.4,0.9>4.5,0.9>2.8,2.6>2.8,3.2>3.8,4.4>6.6,5.4>8.5,6.6>9.2,8.3>7.5,10.1>3.8,10.2>2.5,9.2 5.9,0.2>5.8,10.9",
	'(':  "6.7,0.8>4.8,2.7>4.8,8.3>6.7,10.2",
	')':  "4.8,0.8>6.7,2.7>6.7,8.3>4.8,10.2",
	'\'': "5.7,0.8>5.7,3.5",
	'"':  "4.8,0.8>4.8,3.6 6.7,0.8>6.7,3.6",
	'<':  "7.7,1.7>3.8,5.5>7.7,9.3",
	'>':  "3.8,1.7>7.7,5.5>3.8,9.3",
	'?':  "2.8,2.7>2.8,1.7>4.8,0.8>6.7,0.8>8.7,1.7>8.7,3.6>5.8,5.5>5.8,7.4 5.8,9.3>5.8,10.2",
	'!':  "5.8,0.8>5.8,7.4 5.8,9.3>5.8,10.2",
	'_':  "2.8,11.1>8.7,11.1",
	'#':  "4.8,0.8>3.8,10.2 7.7,0.8>6.7,10.2 2.8,3.6>8.7,3.6 2.8,7.4>8.7,7.4",
	'%':  "8.7,0.8>2.8,10.2 2.8,0.8>3.8,0.8>3.8,1.7>2.8,1.7>2.8,0.8 7.7,9.3>8.7,9.3>8.7,10.2>7.7,10.2>7.7,9.3",
	'&':  "8.7,10.2>3.8,3.6>3.8,1.7>5.8,0.8>6.7,1.7>6.7,3.6>2.8,7.4>2.8,9.3>4.8,10.2>5.8,10.2>8.7,6.4",
	'[':  "6.7,0.8>4.8,0.8>4.8,10.2>6.7,10.2",
	']':  "4.8,0.8>6.7,0.8>6.7,10.2>4.8,10.2",
	'^':  "2.8,3.6>5.8,0.8>8.7,3.6",
	'@':  "7.7,7.4>5.8,7.4>5.8,4.6>7.7,4.6>7.7,8.3>8.7,7.4>8.7,2.7>6.7,0.8>4.8,0.8>2.8,2.7>2.8,8.3>4.8,10.2>7.7,10.2",
	'|':  "5.8,0.8>5.8,10.2",
}

// asdexFontSize is a size of the font: the height of the capitals, the
// distance between characters and between lines, and the width of the lines.
type asdexFontSize struct {
	height, advance, line int
	stroke                float32
}

var asdexFontSizes = [6]asdexFontSize{{8, 7, 13, 1.1}, {11, 10, 14, 1.61}, {13, 12, 17, 1.85}, {15, 14, 20, 2.1}, {18, 16, 24, 2.5}, {21, 19, 28, 2.9}}

func asdexFontName(size int) string {
	return fmt.Sprintf("asdex%d", min(max(size, 1), len(asdexFontSizes)))
}

type asdexPoint struct{ x, y float32 }

func asdexGlyphLines(strokes string) (lines [][]asdexPoint) {
	for _, l := range strings.Fields(strokes) {
		var pts []asdexPoint
		for _, p := range strings.Split(l, ">") {
			xs, ys, _ := strings.Cut(p, ",")
			x, _ := strconv.ParseFloat(xs, 32)
			y, _ := strconv.ParseFloat(ys, 32)
			pts = append(pts, asdexPoint{float32(x), float32(y)})
		}
		lines = append(lines, pts)
	}
	return
}

// asdexCoverage is how much of the pixel around (px, py) a character covers.
func asdexCoverage(ch rune, lines [][]asdexPoint, px, py, height, w float32) float32 {
	clamp := func(v float32) float32 { return min(max(v, 0), 1) }
	abs := func(v float32) float32 { return max(v, -v) }
	var cover float32
	for _, l := range lines {
		for i := range len(l) - 1 {
			a, b := l[i], l[i+1]
			dx, dy := b.x-a.x, b.y-a.y
			if dx == 0 && dy == 0 {
				continue
			}
			n := max(float32(gomath.Hypot(float64(dx), float64(dy))), 1e-4)
			ux, uy := dx/n, dy/n
			along := (px-a.x)*ux + (py-a.y)*uy
			off := abs((px-a.x)*uy - (py-a.y)*ux)
			if min(abs(dx), abs(dy)) < 0.12*height/11 {
				// Level and upright lines have square ends.
				cover = max(cover, clamp(w/2-off+0.5)*clamp(min(along+w/2, n+w/2-along)+0.5))
				continue
			}
			q := min(max(along, 0), n)
			d := float32(gomath.Hypot(float64(px-a.x-q*ux), float64(py-a.y-q*uy)))
			cover = max(cover, clamp(w/2-d+0.5))
			// A slanted line that ends at the top or the bottom is cut off
			// level there.
			for _, end := range []struct {
				p    asdexPoint
				past bool
				last bool
			}{{a, along < 0, i == 0}, {b, along > n, i == len(l)-2}} {
				if edge := min(abs(end.p.y-w/2), abs(end.p.y-(height-w/2))); end.last && end.past && abs(uy) > 0.55 && edge < 0.35 && abs(py-end.p.y) < w {
					cover = max(cover, clamp(w/2-off+0.5))
				}
			}
		}
	}
	if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') || ch == '/' || ch == ':' {
		cover *= clamp(py+0.5) * clamp(height-py+0.5)
	}
	return min(cover*1.12, 1)
}

// makeASDEXFonts draws the font at all of its sizes into a texture.
func makeASDEXFonts(r renderer.Renderer, scale float32) []*renderer.Font {
	const xres, yres, pad = 2048, 512, 3
	atlas := image.NewRGBA(image.Rect(0, 0, xres, yres))
	x, y := 1, 1
	var fonts []*renderer.Font
	for i, sz := range asdexFontSizes {
		height, stroke := float32(int(float32(sz.height)*scale+0.5)), sz.stroke*scale
		advance := float32(int(float32(sz.advance)*scale + 0.5))
		fx, fy := advance/10, (height-stroke)/(11-1.61)
		rows, cols := int(height)+2*pad, int(advance)+2*pad
		f := renderer.MakeFont(int(height), renderer.FontIdentifier{Name: asdexFontName(i + 1), Size: sz.height})
		for ch := rune(' '); ch < 127; ch++ {
			strokes, ok := asdexStrokes[ch]
			if !ok && ch >= 'a' && ch <= 'z' {
				strokes = asdexStrokes[ch-'a'+'A']
			}
			lines := asdexGlyphLines(strokes)
			for _, l := range lines {
				for j := range l {
					l[j] = asdexPoint{(l[j].x-2-1.61/2)*fx + float32(int(2*fx+0.5)) + stroke/2, (l[j].y-1.61/2)*fy + stroke/2}
				}
			}
			if x+cols+1 > xres {
				x, y = 1, y+int(float32(28)*scale)+2*pad
			}
			for gy := range rows {
				for gx := range cols {
					a := asdexCoverage(ch, lines, float32(gx-pad)+0.5, float32(gy-pad)+0.5, height, stroke)
					if k := atlas.PixOffset(x+gx, y+gy); k+3 < len(atlas.Pix) {
						atlas.Pix[k], atlas.Pix[k+1], atlas.Pix[k+2], atlas.Pix[k+3] = 255, 255, 255, uint8(255*a+0.5)
					}
				}
			}
			f.AddGlyph(int(ch), &renderer.Glyph{X0: -pad, Y0: -pad, X1: float32(cols - pad), Y1: float32(rows - pad),
				U0: float32(x) / xres, V0: float32(y) / yres, U1: float32(x+cols) / xres, V1: float32(y+rows) / yres,
				AdvanceX: advance, Visible: strokes != ""})
			x += cols + 1
		}
		fonts = append(fonts, f)
	}
	id := r.CreateTextureFromImage(atlas, true)
	for _, f := range fonts {
		f.TexId = id
	}
	return fonts
}
