//go:build windows

// MuteArt 3.2 • by Hikillme
// Windows 10/11, Go 1.20+. No external modules.
// go build -buildvcs=false -trimpath -ldflags="-H=windowsgui" -o MuteArt_v3_2.exe .
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"
)

// BEGIN MODEL
const (
	version     = "3.2"
	author      = "Hikillme"
	windowTitle = "MuteArt " + version + "  ·  Dota 2  ·  Автор " + author
	minFont     = 22
	maxFont     = 64
	defaultFont = 38
	stepFont    = 2
	minFit      = 16
	vkEnter     = 0x0d
	vkBackspace = 0x08
	vkEscape    = 0x1b
	vkSpace     = 0x20
	vkShift     = 0x10
	vkCtrl      = 0x11
	vkAlt       = 0x12
	vkF2        = 0x71
	vkF3        = 0x72
	vkF4        = 0x73
	vkF6        = 0x75
	vkF7        = 0x76
	vkF8        = 0x77
	vkF9        = 0x78
	// Local preview only. Outside the Win32 virtual key range.
	playSample = 0x103
)

type MapCoords struct {
	TopLeft     [2]int `json:"top_left"`
	BottomRight [2]int `json:"bottom_right"`
	Screen      [2]int `json:"screen"`
	// Absent in older versions, which used absolute desktop coordinates.
	Window *[4]int `json:"game_window,omitempty"`
}

type Config struct {
	MapCoords  *MapCoords `json:"map_coords,omitempty"`
	FontSizePx int        `json:"font_size_px,omitempty"`
}

type pixel struct{ x, y int }
type bounds struct{ x, y, w, h int }

func (b bounds) contains(p pixel) bool {
	return p.x >= b.x && p.x < b.x+b.w && p.y >= b.y && p.y < b.y+b.h
}
func (b bounds) covers(r bounds) bool {
	return r.w > 0 && r.h > 0 && b.contains(pixel{r.x, r.y}) && b.contains(pixel{r.x + r.w - 1, r.y + r.h - 1})
}
func (m MapCoords) area() bounds {
	return bounds{m.TopLeft[0], m.TopLeft[1], m.BottomRight[0] - m.TopLeft[0], m.BottomRight[1] - m.TopLeft[1]}
}
func (m MapCoords) valid(screen [2]int, desktop bounds) bool {
	a := m.area()
	if a.w < 100 || a.h < 100 {
		return false
	}
	if w := m.Window; w != nil {
		return (bounds{w[0], w[1], w[2], w[3]}).covers(a)
	}
	return m.Screen == screen && desktop.covers(a)
}

// Follow the client, not the primary monitor. Keep the offset from the
// nearest horizontal edge and the bottom when the viewport is resized.
func (m MapCoords) inWindow(game bounds) bounds {
	a := m.area()
	if game.w == 0 || game.h == 0 {
		return a
	}
	if w := m.Window; w != nil {
		old := bounds{w[0], w[1], w[2], w[3]}
		if !old.covers(a) {
			return bounds{}
		}
		scale := math.Min(float64(game.h)/float64(old.h), float64(game.w)/float64(old.w))
		resize := func(n int) int { return int(math.Round(float64(n) * scale)) }
		left, right := a.x-old.x, old.x+old.w-a.x-a.w
		bottom := old.y + old.h - a.y - a.h
		a.w, a.h = resize(a.w), resize(a.h)
		a.x = game.x + resize(left)
		if right < left {
			a.x = game.x + game.w - resize(right) - a.w
		}
		a.y = game.y + game.h - resize(bottom) - a.h
	}
	if !game.covers(a) {
		return bounds{}
	}
	return a
}

// Conservative lower-left estimate for the standard HUD. User calibration
// takes precedence for a different scale or a right-hand map.
func autoMap(game bounds) bounds {
	ref := math.Min(float64(game.h), float64(game.w)*3/4)
	side := int(math.Floor(.21 * ref))
	gap := int(math.Round(ref / 180))
	return bounds{game.x + gap, game.y + game.h - side - gap, side, side}
}
func (v *view) mapArea() bounds {
	if m := v.cfg.MapCoords; m != nil {
		return m.inWindow(v.gameRect)
	}
	game := v.gameRect
	if game.w == 0 || game.h == 0 {
		game = bounds{0, 0, v.screen[0], v.screen[1]}
	}
	return autoMap(game)
}

// Stroke width, UI trims and an imprecise corner pick should not consume
// the last letter. The maximum usable coordinate is x+w-1 (also for y).
func drawingField(area bounds) bounds {
	pad := func(n int) int { return int(math.Max(8, math.Ceil(.065*float64(n)))) }
	x, y := pad(area.w), pad(area.h)
	return bounds{area.x + x, area.y + y, area.w - 2*x, area.h - 2*y}
}

func (c Config) fontName() string {
	if c.FontSizePx == 0 {
		return "Авто"
	}
	return fmt.Sprintf("%d пкс", c.FontSizePx)
}
func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func (c *Config) changeFont(vk int) {
	if vk == vkF4 {
		c.FontSizePx = 0
		return
	}
	if c.FontSizePx == 0 {
		c.FontSizePx = defaultFont
	}
	if vk == vkF2 {
		c.FontSizePx -= stepFont
	} else {
		c.FontSizePx += stepFont
	}
	c.FontSizePx = clamp(c.FontSizePx, minFont, maxFont)
}

type point struct{ x, y float64 }
type stroke []point
type glyph struct {
	strokes                  []stroke
	left, width, top, bottom float64
}

// The ink bounds, letter advance and preview come from one set of paths.
// Give vertical marks a small symmetric side bearing.
func makeGlyph(paths ...stroke) glyph {
	left, right, top, bottom := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, s := range paths {
		for _, p := range s {
			left = math.Min(left, p.x)
			right = math.Max(right, p.x)
			top = math.Min(top, p.y)
			bottom = math.Max(bottom, p.y)
		}
	}
	width := math.Max(0.18, right-left)
	return glyph{paths, (left + right - width) * 0.5, width, top, bottom}
}

var font = buildFont()

// The split into strokes sets the fixed drawing time. Even when two
// outlines look identical, a pen lift changes the total duration.
func buildFont() map[rune]glyph {
	f := make(map[rune]glyph)
	// Cyrillic, Latin, digits and punctuation.
	f['А'] = makeGlyph(
		stroke{{0.08, 1}, {0.5, 0}, {0.92, 1}},
		stroke{{0.248, 0.6}, {0.752, 0.6}},
	)
	f['Б'] = makeGlyph(
		stroke{{0.84, 0}, {0.1, 0}, {0.1, 1}, {0.61, 1}, {0.74, 0.97}, {0.83, 0.88}, {0.86, 0.75}, {0.83, 0.61}, {0.74, 0.52}, {0.61, 0.49}, {0.1, 0.49}},
	)
	f['В'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}},
		stroke{{0.1, 0}, {0.59, 0}, {0.72, 0.03}, {0.81, 0.12}, {0.84, 0.24}, {0.81, 0.36}, {0.72, 0.45}, {0.59, 0.48}, {0.1, 0.48}},
		stroke{{0.59, 0.48}, {0.74, 0.52}, {0.84, 0.62}, {0.87, 0.75}, {0.84, 0.88}, {0.74, 0.97}, {0.59, 1}, {0.1, 1}},
	)
	f['Г'] = makeGlyph(
		stroke{{0.1, 1}, {0.1, 0}, {0.84, 0}},
	)
	f['Д'] = makeGlyph(
		stroke{{0.14, 0.9}, {0.24, 0.66}, {0.29, 0}, {0.79, 0}, {0.79, 0.9}},
		stroke{{0.04, 1.1}, {0.04, 0.9}, {0.96, 0.9}, {0.96, 1.1}},
	)
	f['Е'] = makeGlyph(
		stroke{{0.86, 0}, {0.1, 0}, {0.1, 1}, {0.86, 1}},
		stroke{{0.1, 0.49}, {0.73, 0.49}},
	)
	f['Ё'] = makeGlyph(
		stroke{{0.86, 0}, {0.1, 0}, {0.1, 1}, {0.86, 1}},
		stroke{{0.1, 0.49}, {0.73, 0.49}},
		stroke{{0.22, -0.2}, {0.34, -0.2}},
		stroke{{0.62, -0.2}, {0.74, -0.2}},
	)
	f['Ж'] = makeGlyph(
		stroke{{0.02, 0}, {0.5, 0.5}, {0.02, 1}},
		stroke{{0.98, 0}, {0.5, 0.5}, {0.98, 1}},
		stroke{{0.5, 0}, {0.5, 1}},
	)
	f['З'] = makeGlyph(
		stroke{{0.12, 0.1}, {0.22, 0.03}, {0.35, 0}, {0.62, 0}, {0.75, 0.03}, {0.83, 0.12}, {0.86, 0.24}, {0.83, 0.36}, {0.74, 0.45}, {0.61, 0.49}, {0.39, 0.49}},
		stroke{{0.61, 0.49}, {0.75, 0.53}, {0.85, 0.63}, {0.88, 0.75}, {0.85, 0.87}, {0.75, 0.97}, {0.61, 1}, {0.33, 1}, {0.19, 0.96}, {0.1, 0.87}},
	)
	f['И'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}, {0.9, 0}, {0.9, 1}},
	)
	f['Й'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}, {0.9, 0}, {0.9, 1}},
		stroke{{0.28, -0.24}, {0.37, -0.15}, {0.5, -0.12}, {0.63, -0.15}, {0.72, -0.24}},
	)
	f['К'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}},
		stroke{{0.87, 0}, {0.37, 0.49}, {0.1, 0.49}},
		stroke{{0.37, 0.49}, {0.9, 1}},
	)
	f['Л'] = makeGlyph(
		stroke{{0.03, 1}, {0.14, 0.95}, {0.2, 0.8}, {0.29, 0}, {0.88, 0}, {0.88, 1}},
	)
	f['М'] = makeGlyph(
		stroke{{0.06, 1}, {0.06, 0}, {0.5, 0.59}, {0.94, 0}, {0.94, 1}},
	)
	f['Н'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}},
		stroke{{0.9, 0}, {0.9, 1}},
		stroke{{0.1, 0.5}, {0.9, 0.5}},
	)
	f['О'] = makeGlyph(
		stroke{{0.35, 0}, {0.65, 0}, {0.78, 0.04}, {0.88, 0.14}, {0.93, 0.29}, {0.93, 0.71}, {0.88, 0.86}, {0.78, 0.96}, {0.65, 1}, {0.35, 1}, {0.22, 0.96}, {0.12, 0.86}, {0.07, 0.71}, {0.07, 0.29}, {0.12, 0.14}, {0.22, 0.04}, {0.35, 0}},
	)
	f['П'] = makeGlyph(
		stroke{{0.1, 1}, {0.1, 0}, {0.9, 0}, {0.9, 1}},
	)
	f['Р'] = makeGlyph(
		stroke{{0.1, 1}, {0.1, 0}, {0.59, 0}, {0.73, 0.03}, {0.83, 0.13}, {0.86, 0.26}, {0.83, 0.39}, {0.73, 0.49}, {0.59, 0.52}, {0.1, 0.52}},
	)
	f['С'] = makeGlyph(
		stroke{{0.9, 0.12}, {0.8, 0.04}, {0.66, 0}, {0.35, 0}, {0.22, 0.04}, {0.12, 0.14}, {0.07, 0.29}, {0.07, 0.71}, {0.12, 0.86}, {0.22, 0.96}, {0.35, 1}, {0.66, 1}, {0.8, 0.96}, {0.9, 0.88}},
	)
	f['Т'] = makeGlyph(
		stroke{{0.08, 0}, {0.92, 0}},
		stroke{{0.5, 0}, {0.5, 1}},
	)
	f['У'] = makeGlyph(
		stroke{{0.06, 0}, {0.49, 0.62}},
		stroke{{0.92, 0}, {0.49, 0.62}, {0.3, 0.92}, {0.19, 1}, {0.08, 1}},
	)
	f['Ф'] = makeGlyph(
		stroke{{0.5, 0}, {0.5, 1}},
		stroke{{0.29, 0.17}, {0.71, 0.17}, {0.84, 0.21}, {0.93, 0.32}, {0.96, 0.5}, {0.93, 0.68}, {0.84, 0.79}, {0.71, 0.83}, {0.29, 0.83}, {0.16, 0.79}, {0.07, 0.68}, {0.04, 0.5}, {0.07, 0.32}, {0.16, 0.21}, {0.29, 0.17}},
	)
	f['Х'] = makeGlyph(
		stroke{{0.07, 0}, {0.93, 1}},
		stroke{{0.93, 0}, {0.07, 1}},
	)
	f['Ц'] = makeGlyph(
		stroke{{0.08, 0}, {0.08, 0.92}, {0.96, 0.92}, {0.96, 1.12}},
		stroke{{0.8, 0}, {0.8, 0.92}},
	)
	f['Ч'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 0.33}, {0.13, 0.45}, {0.23, 0.53}, {0.38, 0.55}, {0.58, 0.54}, {0.9, 0.44}},
		stroke{{0.9, 0}, {0.9, 1}},
	)
	f['Ш'] = makeGlyph(
		stroke{{0.06, 0}, {0.06, 1}, {0.94, 1}, {0.94, 0}},
		stroke{{0.5, 0}, {0.5, 1}},
	)
	f['Щ'] = makeGlyph(
		stroke{{0.04, 0}, {0.04, 0.92}, {0.99, 0.92}, {0.99, 1.12}},
		stroke{{0.44, 0}, {0.44, 0.92}},
		stroke{{0.84, 0}, {0.84, 0.92}},
	)
	f['Ъ'] = makeGlyph(
		stroke{{0, 0}, {0.23, 0}, {0.23, 1}, {0.68, 1}, {0.81, 0.97}, {0.9, 0.88}, {0.93, 0.75}, {0.9, 0.62}, {0.81, 0.53}, {0.68, 0.5}, {0.23, 0.5}},
	)
	f['Ы'] = makeGlyph(
		stroke{{0.04, 0}, {0.04, 1}, {0.37, 1}, {0.49, 0.97}, {0.57, 0.88}, {0.6, 0.75}, {0.57, 0.62}, {0.49, 0.53}, {0.37, 0.5}, {0.04, 0.5}},
		stroke{{0.93, 0}, {0.93, 1}},
	)
	f['Ь'] = makeGlyph(
		stroke{{0.1, 0}, {0.1, 1}, {0.6, 1}, {0.73, 0.97}, {0.82, 0.88}, {0.85, 0.75}, {0.82, 0.62}, {0.73, 0.53}, {0.6, 0.5}, {0.1, 0.5}},
	)
	f['Э'] = makeGlyph(
		stroke{{0.1, 0.12}, {0.2, 0.04}, {0.34, 0}, {0.65, 0}, {0.78, 0.04}, {0.88, 0.14}, {0.93, 0.29}, {0.93, 0.71}, {0.88, 0.86}, {0.78, 0.96}, {0.65, 1}, {0.34, 1}, {0.2, 0.96}, {0.1, 0.88}},
		stroke{{0.4, 0.5}, {0.93, 0.5}},
	)
	f['Ю'] = makeGlyph(
		stroke{{0.02, 0}, {0.02, 1}},
		stroke{{0.02, 0.5}, {0.32, 0.5}},
		stroke{{0.532, 0}, {0.758, 0}, {0.857, 0.04}, {0.932, 0.14}, {0.97, 0.29}, {0.97, 0.71}, {0.932, 0.86}, {0.857, 0.96}, {0.758, 1}, {0.532, 1}, {0.433, 0.96}, {0.358, 0.86}, {0.32, 0.71}, {0.32, 0.29}, {0.358, 0.14}, {0.433, 0.04}, {0.532, 0}},
	)
	f['Я'] = makeGlyph(
		stroke{{0.9, 1}, {0.9, 0}, {0.41, 0}, {0.27, 0.03}, {0.17, 0.13}, {0.14, 0.26}, {0.17, 0.39}, {0.27, 0.49}, {0.41, 0.52}, {0.9, 0.52}},
		stroke{{0.53, 0.52}, {0.08, 1}},
	)
	f['A'] = f['А']
	f['B'] = f['В']
	f['C'] = f['С']
	f['D'] = makeGlyph(
		stroke{{0.08, 0}, {0.08, 1}},
		stroke{{0.08, 0}, {0.54, 0}, {0.67, 0.02}, {0.78, 0.07}, {0.87, 0.15}, {0.93, 0.26}, {0.95, 0.38}, {0.95, 0.62}, {0.93, 0.74}, {0.87, 0.85}, {0.78, 0.93}, {0.67, 0.98}, {0.54, 1}, {0.08, 1}},
	)
	f['E'] = f['Е']
	f['F'] = makeGlyph(
		stroke{{0.86, 0}, {0.1, 0}, {0.1, 1}},
		stroke{{0.1, 0.49}, {0.74, 0.49}},
	)
	f['G'] = makeGlyph(
		stroke{{0.92, 0.12}, {0.8, 0.06}, {0.69, 0.03}, {0.3, 0.03}, {0.18, 0.07}, {0.1, 0.13}, {0.04, 0.24}, {0.02, 0.38}, {0.02, 0.63}, {0.05, 0.76}, {0.12, 0.88}, {0.22, 0.95}, {0.34, 0.98}, {0.72, 0.98}, {0.83, 0.94}, {0.92, 0.85}, {0.92, 0.58}, {0.57, 0.58}},
	)
	f['H'] = f['Н']
	f['I'] = makeGlyph(
		stroke{{0.24, 0}, {0.76, 0}},
		stroke{{0.5, 0}, {0.5, 1}},
		stroke{{0.24, 1}, {0.76, 1}},
	)
	f['J'] = makeGlyph(
		stroke{{0.82, 0}, {0.82, 0.72}, {0.79, 0.82}, {0.72, 0.9}, {0.62, 0.96}, {0.49, 0.99}, {0.31, 0.97}, {0.17, 0.89}, {0.1, 0.82}},
	)
	f['K'] = f['К']
	f['L'] = makeGlyph(
		stroke{{0.08, 0}, {0.08, 1}, {0.92, 1}},
	)
	f['M'] = f['М']
	f['N'] = makeGlyph(
		stroke{{0.09, 1}, {0.09, 0}, {0.91, 1}, {0.91, 0}},
	)
	f['O'] = f['О']
	f['P'] = f['Р']
	f['Q'] = makeGlyph(
		stroke{{0.35, 0}, {0.65, 0}, {0.78, 0.04}, {0.88, 0.14}, {0.93, 0.29}, {0.93, 0.71}, {0.88, 0.86}, {0.78, 0.96}, {0.65, 1}, {0.35, 1}, {0.22, 0.96}, {0.12, 0.86}, {0.07, 0.71}, {0.07, 0.29}, {0.12, 0.14}, {0.22, 0.04}, {0.35, 0}},
		stroke{{0.59, 0.64}, {0.99, 1.07}},
	)
	f['R'] = makeGlyph(
		stroke{{0.1, 1}, {0.1, 0}, {0.59, 0}, {0.73, 0.03}, {0.83, 0.13}, {0.86, 0.26}, {0.83, 0.39}, {0.73, 0.49}, {0.59, 0.52}, {0.1, 0.52}},
		stroke{{0.47, 0.52}, {0.9, 1}},
	)
	f['S'] = makeGlyph(
		stroke{{0.9, 0.12}, {0.79, 0.06}, {0.68, 0.03}, {0.29, 0.03}, {0.18, 0.07}, {0.1, 0.14}, {0.08, 0.23}, {0.12, 0.32}, {0.2, 0.39}, {0.31, 0.45}, {0.43, 0.49}, {0.68, 0.53}, {0.79, 0.58}, {0.87, 0.65}, {0.92, 0.74}, {0.91, 0.83}, {0.84, 0.91}, {0.73, 0.96}, {0.61, 0.98}, {0.28, 0.98}, {0.17, 0.95}, {0.08, 0.87}},
	)
	f['T'] = f['Т']
	f['U'] = makeGlyph(
		stroke{{0.07, 0}, {0.07, 0.67}, {0.09, 0.78}, {0.14, 0.87}, {0.22, 0.94}, {0.33, 0.98}, {0.67, 0.98}, {0.78, 0.94}, {0.86, 0.87}, {0.91, 0.78}, {0.93, 0.67}, {0.93, 0}},
	)
	f['V'] = makeGlyph(
		stroke{{0.04, 0}, {0.5, 1}, {0.96, 0}},
	)
	f['W'] = makeGlyph(
		stroke{{0, 0}, {0.22, 1}, {0.5, 0.44}, {0.78, 1}, {1, 0}},
	)
	f['X'] = f['Х']
	f['Y'] = makeGlyph(
		stroke{{0.06, 0}, {0.5, 0.55}, {0.94, 0}},
		stroke{{0.5, 0.55}, {0.5, 1}},
	)
	f['Z'] = makeGlyph(
		stroke{{0.04, 0}, {0.96, 0}, {0.04, 1}, {0.96, 1}},
	)
	f['0'] = makeGlyph(
		stroke{{0.38, 0}, {0.62, 0}, {0.724, 0.04}, {0.804, 0.14}, {0.844, 0.29}, {0.844, 0.71}, {0.804, 0.86}, {0.724, 0.96}, {0.62, 1}, {0.38, 1}, {0.276, 0.96}, {0.196, 0.86}, {0.156, 0.71}, {0.156, 0.29}, {0.196, 0.14}, {0.276, 0.04}, {0.38, 0}},
		stroke{{0.21, 0.89}, {0.79, 0.11}},
	)
	f['1'] = makeGlyph(
		stroke{{0.24, 0.22}, {0.5, 0}, {0.5, 1}},
		stroke{{0.22, 1}, {0.78, 1}},
	)
	f['2'] = makeGlyph(
		stroke{{0.08, 0.2}, {0.17, 0.1}, {0.29, 0.04}, {0.68, 0.04}, {0.8, 0.08}, {0.88, 0.16}, {0.92, 0.27}, {0.89, 0.36}, {0.78, 0.48}, {0.08, 1}, {0.94, 1}},
	)
	f['3'] = makeGlyph(
		stroke{{0.09, 0.12}, {0.29, 0.03}, {0.68, 0.03}, {0.86, 0.11}, {0.91, 0.23}, {0.86, 0.35}, {0.67, 0.49}, {0.57, 0.5}, {0.68, 0.52}, {0.87, 0.64}, {0.92, 0.77}, {0.86, 0.89}, {0.68, 0.97}, {0.28, 0.97}, {0.1, 0.88}},
	)
	f['4'] = makeGlyph(
		stroke{{0.76, 0}, {0.76, 1}},
		stroke{{0.76, 0}, {0.05, 0.68}, {0.98, 0.68}},
	)
	f['5'] = makeGlyph(
		stroke{{0.92, 0}, {0.08, 0}, {0.08, 0.5}, {0.65, 0.5}, {0.77, 0.53}, {0.86, 0.6}, {0.91, 0.7}, {0.91, 0.8}, {0.85, 0.89}, {0.74, 0.95}, {0.62, 0.98}, {0.28, 0.98}, {0.17, 0.95}, {0.08, 0.87}},
	)
	f['6'] = makeGlyph(
		stroke{{0.89, 0.12}, {0.78, 0.06}, {0.67, 0.03}, {0.31, 0.03}, {0.2, 0.07}, {0.12, 0.14}, {0.06, 0.25}, {0.03, 0.4}, {0.03, 0.69}, {0.06, 0.8}, {0.12, 0.89}, {0.22, 0.95}, {0.34, 0.98}, {0.68, 0.98}, {0.79, 0.94}, {0.87, 0.87}, {0.91, 0.77}, {0.89, 0.67}, {0.82, 0.59}, {0.72, 0.54}, {0.61, 0.52}, {0.03, 0.52}},
	)
	f['7'] = makeGlyph(
		stroke{{0.04, 0}, {0.96, 0}, {0.34, 1}},
	)
	f['8'] = makeGlyph(
		stroke{{0.35, 0.48}, {0.23, 0.45}, {0.14, 0.36}, {0.11, 0.24}, {0.14, 0.12}, {0.23, 0.03}, {0.35, 0}, {0.65, 0}, {0.77, 0.03}, {0.86, 0.12}, {0.89, 0.24}, {0.86, 0.36}, {0.77, 0.45}, {0.65, 0.48}, {0.35, 0.48}, {0.21, 0.52}, {0.12, 0.62}, {0.09, 0.75}, {0.12, 0.88}, {0.21, 0.97}, {0.35, 1}, {0.65, 1}, {0.79, 0.97}, {0.88, 0.88}, {0.91, 0.75}, {0.88, 0.62}, {0.79, 0.52}, {0.65, 0.48}},
	)
	f['9'] = makeGlyph(
		stroke{{0.92, 0.5}, {0.3, 0.5}, {0.19, 0.46}, {0.12, 0.38}, {0.09, 0.28}, {0.11, 0.18}, {0.18, 0.1}, {0.29, 0.04}, {0.68, 0.04}, {0.79, 0.08}, {0.87, 0.16}, {0.91, 0.27}, {0.93, 0.55}, {0.9, 0.72}, {0.84, 0.84}, {0.75, 0.93}, {0.64, 0.98}, {0.29, 0.98}},
	)
	f['-'] = makeGlyph(
		stroke{{0.12, 0.5}, {0.88, 0.5}},
	)
	f['+'] = makeGlyph(
		stroke{{0.12, 0.5}, {0.88, 0.5}},
		stroke{{0.5, 0.16}, {0.5, 0.84}},
	)
	f['!'] = makeGlyph(
		stroke{{0.5, 0.06}, {0.5, 0.7}},
		stroke{{0.38, 0.91}, {0.62, 0.91}},
	)
	f['?'] = makeGlyph(
		stroke{{0.14, 0.18}, {0.3, 0.06}, {0.68, 0.06}, {0.86, 0.2}, {0.82, 0.34}, {0.56, 0.5}, {0.5, 0.68}},
		stroke{{0.38, 0.91}, {0.62, 0.91}},
	)
	f['='] = makeGlyph(
		stroke{{0.12, 0.36}, {0.88, 0.36}},
		stroke{{0.12, 0.66}, {0.88, 0.66}},
	)
	f['.'] = makeGlyph(
		stroke{{0.36, 0.9}, {0.64, 0.9}},
	)
	f[','] = makeGlyph(
		stroke{{0.58, 0.84}, {0.4, 1.06}},
	)
	f[':'] = makeGlyph(
		stroke{{0.36, 0.28}, {0.64, 0.28}},
		stroke{{0.36, 0.8}, {0.64, 0.8}},
	)
	f[';'] = makeGlyph(
		stroke{{0.36, 0.28}, {0.64, 0.28}},
		stroke{{0.58, 0.76}, {0.4, 1.04}},
	)
	f['('] = makeGlyph(
		stroke{{0.72, 0.06}, {0.4, 0.3}, {0.4, 0.7}, {0.72, 0.94}},
	)
	f[')'] = makeGlyph(
		stroke{{0.28, 0.06}, {0.6, 0.3}, {0.6, 0.7}, {0.28, 0.94}},
	)
	f['['] = makeGlyph(
		stroke{{0.72, 0.06}, {0.34, 0.06}, {0.34, 0.94}, {0.72, 0.94}},
	)
	f[']'] = makeGlyph(
		stroke{{0.28, 0.06}, {0.66, 0.06}, {0.66, 0.94}, {0.28, 0.94}},
	)
	f['{'] = makeGlyph(
		stroke{{0.72, 0.06}, {0.5, 0.2}, {0.5, 0.4}, {0.34, 0.5}, {0.5, 0.6}, {0.5, 0.8}, {0.72, 0.94}},
	)
	f['}'] = makeGlyph(
		stroke{{0.28, 0.06}, {0.5, 0.2}, {0.5, 0.4}, {0.66, 0.5}, {0.5, 0.6}, {0.5, 0.8}, {0.28, 0.94}},
	)
	f['/'] = makeGlyph(
		stroke{{0.88, 0.06}, {0.12, 0.94}},
	)
	f['\\'] = makeGlyph(
		stroke{{0.12, 0.06}, {0.88, 0.94}},
	)
	f['_'] = makeGlyph(
		stroke{{0.1, 0.94}, {0.9, 0.94}},
	)
	f['|'] = makeGlyph(
		stroke{{0.5, 0.06}, {0.5, 0.94}},
	)
	f['\''] = makeGlyph(
		stroke{{0.5, 0.06}, {0.42, 0.26}},
	)
	f['"'] = makeGlyph(
		stroke{{0.32, 0.06}, {0.26, 0.26}},
		stroke{{0.72, 0.06}, {0.66, 0.26}},
	)
	f['<'] = makeGlyph(
		stroke{{0.84, 0.18}, {0.18, 0.5}, {0.84, 0.82}},
	)
	f['>'] = makeGlyph(
		stroke{{0.16, 0.18}, {0.82, 0.5}, {0.16, 0.82}},
	)
	f['^'] = makeGlyph(
		stroke{{0.16, 0.44}, {0.5, 0.1}, {0.84, 0.44}},
	)
	f['~'] = makeGlyph(
		stroke{{0.1, 0.56}, {0.3, 0.44}, {0.5, 0.56}, {0.7, 0.44}, {0.9, 0.56}},
	)
	f['*'] = makeGlyph(
		stroke{{0.5, 0.18}, {0.5, 0.82}},
		stroke{{0.18, 0.5}, {0.82, 0.5}},
		stroke{{0.24, 0.24}, {0.76, 0.76}},
		stroke{{0.76, 0.24}, {0.24, 0.76}},
	)
	f['#'] = makeGlyph(
		stroke{{0.34, 0.12}, {0.28, 0.88}},
		stroke{{0.72, 0.12}, {0.66, 0.88}},
		stroke{{0.12, 0.38}, {0.88, 0.38}},
		stroke{{0.1, 0.66}, {0.86, 0.66}},
	)
	f['%'] = makeGlyph(
		stroke{{0.86, 0.08}, {0.14, 0.92}},
		stroke{{0.14, 0.16}, {0.34, 0.16}, {0.34, 0.34}, {0.14, 0.34}, {0.14, 0.16}},
		stroke{{0.66, 0.68}, {0.86, 0.68}, {0.86, 0.86}, {0.66, 0.86}, {0.66, 0.68}},
	)
	f['@'] = makeGlyph(
		stroke{{0.78, 0.16}, {0.28, 0.16}, {0.14, 0.3}, {0.14, 0.72}, {0.28, 0.86}, {0.76, 0.86}, {0.88, 0.74}},
		stroke{{0.7, 0.36}, {0.7, 0.66}, {0.44, 0.66}, {0.34, 0.56}, {0.34, 0.42}, {0.44, 0.34}, {0.7, 0.36}, {0.82, 0.62}},
	)
	f['&'] = makeGlyph(
		stroke{{0.84, 0.86}, {0.28, 0.28}, {0.34, 0.1}, {0.6, 0.1}, {0.72, 0.22}, {0.62, 0.38}, {0.2, 0.7}, {0.22, 0.86}, {0.38, 0.96}, {0.62, 0.92}, {0.88, 0.58}},
	)
	f['$'] = makeGlyph(
		stroke{{0.5, 0.04}, {0.5, 0.96}},
		stroke{{0.82, 0.18}, {0.68, 0.1}, {0.32, 0.1}, {0.18, 0.24}, {0.28, 0.42}, {0.7, 0.56}, {0.82, 0.72}, {0.7, 0.9}, {0.32, 0.9}, {0.18, 0.82}},
	)
	f['`'] = makeGlyph(
		stroke{{0.42, 0.06}, {0.54, 0.26}},
	)
	f['№'] = makeGlyph(
		stroke{{0.06, 0.9}, {0.06, 0.1}, {0.46, 0.9}, {0.46, 0.1}},
		stroke{{0.64, 0.2}, {0.84, 0.2}, {0.9, 0.3}, {0.9, 0.48}, {0.84, 0.58}, {0.64, 0.58}, {0.58, 0.48}, {0.58, 0.3}, {0.64, 0.2}},
		stroke{{0.58, 0.72}, {0.92, 0.72}},
	)
	return f
}

type path struct {
	points      []pixel
	row, letter int
}
type plan struct {
	paths []path
	size  int
	lines []string
}

var errTooLong = errors.New("Текст не помещается на карте. Сократите сообщение.")
var errInterrupted = errors.New("Рисование остановлено.")
var errSend = errors.New("Windows не приняла ввод. Проверьте права запуска.")
var errCursor = errors.New("Курсор сместился. Не двигайте мышь во время рисования.")
var errBusy = errors.New("Отпустите Ctrl и левую кнопку мыши.")

func lineCount(n int) string {
	word := "строк"
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			word = "строка"
		case 2, 3, 4:
			word = "строки"
		}
	}
	return fmt.Sprintf("%d %s", n, word)
}

// Measure and draw with the same advances, including consecutive spaces.
func advance(text string, size int, place func(glyph, float64)) float64 {
	px := float64(size)
	gap := math.Max(6, 0.235*px)
	x := 0.0
	prev := false
	for _, r := range text {
		if r == ' ' {
			x += .67 * px
			prev = false
			continue
		}
		g := font[r]
		if prev {
			x += gap
		}
		if place != nil {
			place(g, x)
		}
		x += g.width * px
		prev = true
	}
	return x
}

func wrap(text string, size, width int, allowSplit bool) []string {
	fits := func(s string) bool { return advance(s, size, nil) <= float64(width) }
	var lines []string
	current, spaces := "", ""
	for _, word := range strings.Split(text, " ") {
		if word == "" {
			spaces += " "
			continue
		}
		if current != "" && !fits(current+spaces+word) {
			lines = append(lines, current)
			current = ""
			spaces = ""
		}
		if fits(word) {
			current += spaces + word
		} else {
			if !allowSplit {
				return nil
			}
			for _, r := range word {
				if !fits(current + string(r)) {
					if current == "" {
						return nil
					}
					lines = append(lines, current)
					current = ""
				}
				current += string(r)
			}
		}
		spaces = " "
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func lineHeights(lines []string, size int) ([]float64, float64) {
	var origins []float64
	height := 0.0
	for i, s := range lines {
		top, bottom := 0.0, 1.0
		for _, r := range s {
			if g, ok := font[r]; ok {
				top = math.Min(top, g.top)
				bottom = math.Max(bottom, g.bottom)
			}
		}
		if i > 0 {
			height += math.Max(6, 0.24*float64(size))
		}
		origins = append(origins, height-top*float64(size))
		height += (bottom - top) * float64(size)
	}
	return origins, height
}

func layout(text string, area bounds, requested int) (plan, error) {
	text = strings.ToUpper(strings.TrimSpace(text))
	if text == "" {
		return plan{}, nil
	}
	for _, r := range text {
		if _, ok := font[r]; !ok && r != ' ' {
			return plan{}, fmt.Errorf("В шрифте нет знака «%c».", r)
		}
	}
	if area.w < 100 || area.h < 100 {
		return plan{}, errors.New("Уточните границы миникарты через F6 и F7.")
	}
	field := drawingField(area)
	width, height := field.w-1, field.h-1
	start := clamp(requested, minFont, maxFont)
	if requested == 0 {
		start = maxFont
	}
	// Prefer intact words. A long word can break only if all whole-word
	// layouts failed. Never fall back to a plan that would leave the map.
	for _, split := range []bool{false, true} {
	sizes:
		for size := start; size >= minFit; size-- {
			if requested == 0 && size > defaultFont && (advance(text, size, nil) > float64(width) || float64(size) > .30*float64(area.h)) {
				continue
			}
			lines := wrap(text, size, width, split)
			if len(lines) == 0 {
				continue
			}
			origins, total := lineHeights(lines, size)
			if total > float64(height) {
				continue
			}
			p := plan{size: size, lines: lines}
			letter := 0
			complete := true
			for row, line := range lines {
				left := float64(field.x) + (float64(width)-advance(line, size, nil))/2
				y := float64(field.y) + (float64(height)-total)/2 + origins[row]
				advance(line, size, func(g glyph, offset float64) {
					for _, s := range g.strokes {
						pts := make([]pixel, 0, len(s))
						for _, v := range s {
							pt := pixel{int(math.Round(left + offset + (v.x-g.left)*float64(size))), int(math.Round(y + v.y*float64(size)))}
							if len(pts) == 0 || pts[len(pts)-1] != pt {
								pts = append(pts, pt)
							}
						}
						if len(pts) > 1 {
							p.paths = append(p.paths, path{pts, row, letter})
						} else {
							complete = false
						}
					}
					letter++
				})
			}
			if !complete {
				continue sizes
			}
			for _, s := range p.paths {
				for _, pt := range s.points {
					if !field.contains(pt) {
						continue sizes
					}
				}
			}
			return p, nil
		}
	}
	return plan{}, errTooLong
}

// Raw events are ordered by the Windows message queue. Keep each key
// latched until break, including Enter and Space. No time-based debounce.
type keyState struct{ down [256]bool }

func (s *keyState) change(vk int, up bool) bool {
	if vk <= 0 || vk >= 255 {
		return false
	}
	was := s.down[vk]
	s.down[vk] = !up
	return !up && (!was || vk == vkBackspace || vk == 0x2e || vk == 0x25 || vk == 0x27)
}
func (s *keyState) shift() bool { return s.down[0xa0] || s.down[0xa1] || s.down[vkShift] }
func (s *keyState) ctrl() bool  { return s.down[0xa2] || s.down[0xa3] || s.down[vkCtrl] }
func (s *keyState) system() bool {
	return s.down[0xa4] || s.down[0xa5] || s.down[vkAlt] || s.down[0x5b] || s.down[0x5c]
}

type editor struct {
	active   bool
	buf      []rune
	cursor   int
	selected bool
	invalid  bool
}

func (e *editor) eraseSelection() bool {
	if !e.selected {
		return false
	}
	e.buf = nil
	e.cursor = 0
	e.selected = false
	e.invalid = false
	return true
}
func (e *editor) edit(vk int, chars string, ctrl, shift bool) (string, error) {
	if vk == vkEscape {
		*e = editor{}
		return "", nil
	}
	if vk == vkEnter {
		if !e.active {
			*e = editor{active: true}
			return "", nil
		}
		text, bad := strings.TrimSpace(string(e.buf)), e.invalid
		*e = editor{}
		if bad {
			return "", errors.New("Правки не распознаны. Наберите текст заново.")
		}
		return text, nil
	}
	if !e.active {
		return "", nil
	}
	if ctrl {
		switch vk {
		case 'A':
			e.selected = true
		case 'X':
			if !e.eraseSelection() {
				e.invalid = true
			}
		case 'V', 'Z', 'Y', vkBackspace, 0x2e, 0x25, 0x27:
			e.invalid = true
		}
		return "", nil
	}
	if shift && (vk == 0x25 || vk == 0x27 || vk == 0x24 || vk == 0x23 || vk == 0x2d || vk == 0x2e) {
		e.invalid = true
		return "", nil
	}
	switch vk {
	case vkBackspace:
		if !e.eraseSelection() && e.cursor > 0 {
			e.buf = append(e.buf[:e.cursor-1], e.buf[e.cursor:]...)
			e.cursor--
		}
	case 0x2e: // Delete
		if !e.eraseSelection() && e.cursor < len(e.buf) {
			e.buf = append(e.buf[:e.cursor], e.buf[e.cursor+1:]...)
		}
	case 0x25: // Left
		if e.selected {
			e.cursor = 0
		} else if e.cursor > 0 {
			e.cursor--
		}
		e.selected = false
	case 0x27: // Right
		if e.selected {
			e.cursor = len(e.buf)
		} else if e.cursor < len(e.buf) {
			e.cursor++
		}
		e.selected = false
	case 0x24:
		e.cursor = 0
		e.selected = false
	case 0x23:
		e.cursor = len(e.buf)
		e.selected = false
	default:
		if vk == vkSpace {
			chars = " "
		}
		for _, r := range chars {
			if !unicode.IsPrint(r) {
				continue
			}
			e.eraseSelection()
			if len(e.buf) >= 512 {
				e.invalid = true
				break
			}
			e.buf = append(e.buf, 0)
			copy(e.buf[e.cursor+1:], e.buf[e.cursor:])
			e.buf[e.cursor] = r
			e.cursor++
		}
	}
	return "", nil
}

// Fixed drawing pace. A segment visits every pixel, including its endpoint.
func segment(a, b pixel, emit func(pixel) error) error {
	dx, dy := b.x-a.x, b.y-a.y
	n := int(math.Max(math.Abs(float64(dx)), math.Abs(float64(dy))))
	for i := 1; i <= n; i++ {
		f := float64(i) / float64(n)
		p := pixel{a.x + int(math.Round(float64(dx)*f)), a.y + int(math.Round(float64(dy)*f))}
		if err := emit(p); err != nil {
			return err
		}
	}
	return nil
}
func sharp(a, b, c pixel) bool {
	ux, uy := float64(b.x-a.x), float64(b.y-a.y)
	vx, vy := float64(c.x-b.x), float64(c.y-b.y)
	return ux*vx+uy*vy < .62*math.Hypot(ux, uy)*math.Hypot(vx, vy)
}
func absolute(coord, origin, extent int) int32 {
	// Address the centre of a pixel on the virtual desktop.
	i := clamp(coord-origin, 0, extent-1)
	return int32(((int64(i)*2 + 1) * 32768) / int64(extent))
}

type pen interface {
	check() error
	move(pixel) error
	position() (pixel, bool)
	pressCtrl() error
	pressMouse() error
	release(wait func(time.Duration)) error
}

// Leave a complete 30 Hz sample on both sides of each pen-up jump.
// Waiting at the previous endpoint alone cannot make the game see the new one.
const (
	warmup       = 65 * time.Millisecond
	ctrlTail     = 12 * time.Millisecond
	releasedGap  = 36 * time.Millisecond
	startSettle  = 40 * time.Millisecond
	rowSettle    = 80 * time.Millisecond
	ctrlLead     = 20 * time.Millisecond
	endpointHold = 36 * time.Millisecond
)

func checkPosition(device pen, start pixel) error {
	if err := device.check(); err != nil {
		return err
	}
	if pt, ok := device.position(); !ok || pt != start {
		return errCursor
	}
	return nil
}

func trace(p plan, device pen, wait func(time.Duration)) error {
	prevRow := -1
	for _, s := range p.paths {
		if len(s.points) < 2 {
			continue
		}
		if prevRow >= 0 {
			wait(releasedGap)
		}
		if err := device.check(); err != nil {
			return err
		}
		if err := device.move(s.points[0]); err != nil {
			return err
		}
		// Move with both buttons up, then settle *at* the new start.
		if prevRow >= 0 && prevRow != s.row {
			wait(rowSettle)
		} else {
			wait(startSettle)
		}
		if err := checkPosition(device, s.points[0]); err != nil {
			return err
		}
		if err := drawStroke(s.points, device, wait); err != nil {
			return err
		}
		prevRow = s.row
	}
	return nil
}

func drawStroke(points []pixel, device pen, wait func(time.Duration)) (err error) {
	if err = device.pressCtrl(); err != nil {
		return err
	}
	// The first successful press owns the cleanup, even if focus is lost
	// or the cursor drifts before the mouse button can be pressed.
	defer func() {
		if releaseErr := device.release(wait); err == nil {
			err = releaseErr
		}
	}()
	wait(ctrlLead)
	if err = checkPosition(device, points[0]); err != nil {
		return err
	}
	if err = device.pressMouse(); err != nil {
		return err
	}
	wait(endpointHold)
	if err = checkPosition(device, points[0]); err != nil {
		return err
	}
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		// Recover some of the extra settling time on long straight runs.
		// Preserve the one-pixel steps and the slower pace on small curves.
		step := 3 * time.Millisecond
		if math.Abs(float64(b.x-a.x)) >= 16 || math.Abs(float64(b.y-a.y)) >= 16 {
			step = 2 * time.Millisecond
		}
		err = segment(a, b, func(pt pixel) error {
			if err := device.move(pt); err != nil {
				return err
			}
			wait(step)
			return nil
		})
		if err != nil {
			return err
		}
		if i+1 < len(points) && sharp(a, b, points[i+1]) {
			wait(18 * time.Millisecond)
			if err = checkPosition(device, b); err != nil {
				return err
			}
		}
	}
	wait(endpointHold)
	return checkPosition(device, points[len(points)-1])
}

func seconds(d time.Duration) string {
	return strings.Replace(fmt.Sprintf("%.2f с", d.Seconds()), ".", ",", 1)
}

const (
	uiW    = 668
	uiH    = 524
	bg     = 0x10151e
	panel  = 0x192331
	border = 0x2a3849
	ink    = 0xf3f7fc
	muted  = 0xa5b6cb
	mint   = 0x68e4c1
	amber  = 0xffc777
)

type canvas interface {
	box(b bounds, radius, color int)
	label(b bounds, size, weight, align, color int, text string)
	poly(points []pixel, width, color int)
}
type button struct {
	rect bounds
	key  int
	text string
}

var buttons = []button{
	{bounds{336, 125, 90, 40}, vkF2, "−    F2"},
	{bounds{434, 125, 90, 40}, vkF3, "+    F3"},
	{bounds{532, 125, 108, 40}, vkF4, "Авто   F4"},
	{bounds{336, 330, 160, 40}, vkF8, "Сбросить   F8"},
	{bounds{508, 330, 132, 40}, playSample, "Проверить"},
	{bounds{534, 464, 106, 36}, vkF9, "Выйти   F9"},
}

type view struct {
	cfg                   Config
	screen                [2]int
	gameRect              bounds
	first                 *[2]int
	active, drawing       bool
	editor                editor
	demo                  editor
	sample                string
	message               string
	warn                  bool
	hover, pressed, focus int
	current               plan
	play                  *previewPen
}

func (v *view) buttonAt(p pixel) int {
	for _, b := range buttons {
		if b.rect.contains(p) {
			return b.key
		}
	}
	return 0
}

func (v *view) preview() (plan, error) {
	area := v.mapArea()
	p := v.current
	var previewErr error
	if !v.drawing {
		sample := strings.TrimSpace(string(v.editor.buf))
		if v.demo.active {
			sample = strings.TrimSpace(string(v.demo.buf))
		} else if sample == "" {
			sample = v.sample
		}
		if sample == "" && !v.demo.active {
			sample = "БАЗА"
		}
		p, previewErr = layout(sample, area, v.cfg.FontSizePx)
	}
	return p, previewErr
}

func (v *view) adjustFont(vk int) {
	if v.cfg.FontSizePx == 0 && vk != vkF4 {
		if p, err := v.preview(); err == nil && p.size > 0 {
			v.cfg.FontSizePx = clamp(p.size, minFont, maxFont)
		}
	}
	v.cfg.changeFont(vk)
}

// The local preview drives the same trace with a virtual clock. It never
// touches the cursor, keyboard or active game.
type previewPen struct {
	last    pixel
	down    bool
	total   time.Duration
	started time.Time
	lines   []path
	at      [][]time.Duration
}

func (g *previewPen) check() error            { return nil }
func (g *previewPen) pressCtrl() error        { return nil }
func (g *previewPen) position() (pixel, bool) { return g.last, true }
func (g *previewPen) pressMouse() error {
	g.down = true
	g.lines = append(g.lines, path{points: []pixel{g.last}})
	g.at = append(g.at, []time.Duration{g.total})
	return nil
}
func (g *previewPen) move(p pixel) error {
	g.last = p
	if g.down {
		i := len(g.lines) - 1
		g.lines[i].points = append(g.lines[i].points, p)
		g.at[i] = append(g.at[i], g.total)
	}
	return nil
}
func (g *previewPen) release(wait func(time.Duration)) error {
	g.down = false
	wait(ctrlTail)
	return nil
}
func simulate(p plan) *previewPen {
	g := &previewPen{}
	if len(p.paths) > 0 {
		g.total = warmup
		if err := trace(p, g, func(d time.Duration) { g.total += d }); err != nil {
			return &previewPen{}
		}
	}
	return g
}
func (g *previewPen) visible(elapsed time.Duration) []path {
	var out []path
	for i, times := range g.at {
		if elapsed < times[0] {
			break
		}
		n := 1
		for n < len(times) && times[n] <= elapsed {
			n++
		}
		out = append(out, path{points: g.lines[i].points[:n]})
	}
	return out
}
func (v *view) playPreview() bool {
	v.play = nil
	if v.drawing || v.editor.active {
		return false
	}
	p, err := v.preview()
	if err != nil || len(p.paths) == 0 {
		return false
	}
	v.play = simulate(p)
	v.play.started = time.Now()
	return true
}

func (v *view) paint(c canvas) {
	text := func(x, y, w, h, size, weight, align, color int, s string) {
		c.label(bounds{x, y, w, h}, size, weight, align, color, s)
	}
	c.box(bounds{0, 0, uiW, uiH}, 0, bg)
	c.box(bounds{28, 22, 38, 38}, 10, mint)
	c.poly([]pixel{{37, 50}, {37, 32}, {47, 43}, {57, 32}, {57, 50}}, 3, bg)
	text(78, 17, 125, 44, 28, 700, 0, ink, "MuteArt")
	text(208, 21, 54, 40, 17, 600, 0, muted, "v"+version)
	c.box(bounds{271, 22, 1, 38}, 0, border)
	text(292, 15, 142, 18, 12, 600, 0, muted, "АВТОР")
	text(291, 31, 143, 32, 23, 700, 0, mint, author)
	state, tone := "Ожидание Dota 2", muted
	switch {
	case v.play != nil:
		state = "Проба  •  " + seconds(v.play.total)
		tone = mint
	case v.demo.active:
		state = "Пробный ввод"
		tone = mint
	case v.drawing:
		state = "Рисование"
		tone = mint
	case v.active && v.editor.active:
		state = "Ввод текста"
		tone = mint
	case v.active:
		state = "Dota 2 активна"
		tone = mint
	case v.editor.active:
		state = "Ввод на паузе"
		tone = amber
	}
	c.box(bounds{448, 23, 192, 36}, 18, panel)
	c.box(bounds{464, 37, 8, 8}, 4, tone)
	text(479, 22, 150, 37, 15, 600, 1, tone, state)
	area := v.mapArea()
	p, previewErr := v.preview()
	const side = 286
	const left = 28
	const top = 84
	outline := border
	if v.demo.active || (v.hover == -1 && !v.drawing && !v.editor.active) {
		outline = mint
	}
	c.box(bounds{left, top, side, side}, 14, outline)
	c.box(bounds{left + 1, top + 1, side - 2, side - 2}, 13, 0x101f28)
	scale := float64(side-14) / math.Max(1, math.Max(float64(area.w), float64(area.h)))
	ox := float64(left+side/2) - float64(area.w)*scale/2
	oy := float64(top+side/2) - float64(area.h)*scale/2
	for y := top + 17; y < top+side-10; y += 18 {
		for x := left + 17; x < left+side-10; x += 18 {
			c.box(bounds{x, y, 2, 2}, 1, 0x253a45)
		}
	}
	field := drawingField(area)
	if field.w > 0 && field.h > 0 {
		x0 := int(math.Round(ox + float64(field.x-area.x)*scale))
		y0 := int(math.Round(oy + float64(field.y-area.y)*scale))
		x1 := int(math.Round(ox + float64(field.x-area.x+field.w-1)*scale))
		y1 := int(math.Round(oy + float64(field.y-area.y+field.h-1)*scale))
		for _, x := range []int{x0, x1} {
			for _, y := range []int{y0, y1} {
				dx, dy := 10, 10
				if x == x1 {
					dx = -10
				}
				if y == y1 {
					dy = -10
				}
				c.poly([]pixel{{x + dx, y}, {x, y}, {x, y + dy}}, 2, 0x467368)
			}
		}
	}
	drawPaths := func(paths []path, color int, tip bool) {
		for i, s := range paths {
			pts := make([]pixel, len(s.points))
			for j, pt := range s.points {
				pts[j] = pixel{int(math.Round(ox + float64(pt.x-area.x)*scale)), int(math.Round(oy + float64(pt.y-area.y)*scale))}
			}
			c.poly(pts, clamp(int(math.Round(2.4*scale)), 2, 4), color)
			if tip && i == len(paths)-1 && len(pts) > 0 {
				end := pts[len(pts)-1]
				c.box(bounds{end.x - 3, end.y - 3, 7, 7}, 3, ink)
			}
		}
	}
	if v.play != nil {
		drawPaths(p.paths, 0x2d4550, false)
		drawPaths(v.play.visible(time.Since(v.play.started)), mint, true)
	} else {
		drawPaths(p.paths, mint, false)
	}
	if v.demo.active && len(p.paths) == 0 && previewErr == nil {
		text(left+12, top+100, side-24, 80, 17, 600, 1, mint, "Введите текст")
	}
	if previewErr != nil {
		msg := "Проверьте текст"
		if area.w < 100 || area.h < 100 {
			msg = "Задайте углы через F6 и F7"
		}
		text(left+12, top+100, side-24, 80, 16, 600, 1, amber, msg)
	}
	if len(p.lines) <= 3 && p.size > 0 && area.h >= 160 && float64(p.size*len(p.lines))*scale < 130 {
		heading := "ПРЕДПРОСМОТР"
		if v.editor.active || v.demo.active {
			heading = "ВАШ ТЕКСТ"
		}
		text(left+14, top+12, side-28, 28, 13, 600, 1, muted, heading)
		text(left+10, top+side-40, side-20, 28, 14, 400, 1, muted, fmt.Sprintf("%d пкс   /   %s", p.size, lineCount(len(p.lines))))
	}
	text(336, 80, 191, 36, 21, 600, 0, ink, "Размер букв")
	text(530, 80, 110, 36, 19, 600, 2, mint, v.cfg.fontName())
	text(336, 172, 304, 25, 14, 400, 0, muted, fmt.Sprintf("%d–%d пкс, шаг %d пкс. Авто по длине.", minFont, maxFont, stepFont))
	c.box(bounds{336, 207, 304, 1}, 0, border)
	text(336, 215, 187, 36, 21, 600, 0, ink, "Миникарта")
	mode := "Авто"
	if v.cfg.MapCoords != nil {
		mode = "Вручную"
	}
	text(525, 215, 115, 36, 17, 600, 2, mint, mode)
	label := fmt.Sprintf("Поле рисунка  %d × %d пкс", field.w, field.h)
	tone = muted
	if area.w < 100 || area.h < 100 {
		label = "Уточните границы карты"
		tone = amber
	}
	if v.first != nil {
		label = "Укажите второй угол"
		tone = amber
	}
	text(336, 253, 304, 25, 15, 400, 0, tone, label)
	text(336, 286, 26, 26, 15, 600, 0, mint, "F6")
	text(362, 286, 125, 26, 14, 500, 0, ink, "Верхний левый")
	text(493, 286, 26, 26, 15, 600, 0, mint, "F7")
	text(519, 286, 121, 26, 14, 500, 0, ink, "Нижний правый")
	c.box(bounds{28, 388, 612, 60}, 10, panel)
	if v.demo.active {
		text(44, 392, 584, 26, 16, 600, 0, ink, "Пробный ввод. Текст виден только в этом окне.")
		text(44, 418, 584, 24, 14, 400, 0, muted, "Enter  Оставить пример          Esc  Отмена          Backspace  Стереть букву")
	} else {
		text(44, 392, 584, 26, 16, 600, 0, ink, "В Dota 2 нажмите Enter, введите текст и снова нажмите Enter.")
		text(44, 418, 584, 24, 14, 400, 0, muted, "Esc  Отмена          Alt+Tab  Пауза ввода          Нажмите на образец для пробы")
	}
	info, color := v.message, muted
	if v.warn {
		color = amber
	}
	e := &v.editor
	if v.demo.active {
		e = &v.demo
	}
	if e.active {
		color = muted
		start := clamp(e.cursor-29, 0, e.cursor)
		prefix := "Ввод  "
		if start > 0 {
			prefix += "…"
		}
		info = prefix + string(e.buf[start:e.cursor]) + "│" + string(e.buf[e.cursor:])
		if e.selected {
			info = "Выделено всё  " + string(e.buf)
		}
		if previewErr != nil {
			info = previewErr.Error()
			color = amber
		}
		if e.invalid {
			info = "Правки не распознаны. Нажмите Esc и начните заново."
			color = amber
		}
	}
	text(28, 462, 493, 40, 15, 400, 0, color, info)
	for _, b := range buttons {
		fill, fg := border, ink
		if b.key == playSample || (b.key == vkF4 && v.cfg.FontSizePx == 0) {
			fill = 0x1d433e
			fg = mint
		}
		if v.hover == b.key {
			fill = 0x3c5166
		}
		if v.pressed == b.key {
			fill = 0x50687d
		}
		r := b.rect
		if v.focus == b.key {
			c.box(bounds{r.x - 2, r.y - 2, r.w + 4, r.h + 4}, 10, mint)
		}
		c.box(r, 8, fill)
		c.label(r, 16, 600, 1, fg, b.text)
	}
}

// END MODEL

// Win32 backend. The window and the entire input state live on one OS
// thread. The drawing goroutine receives only an immutable plan and target.
var (
	user32         = syscall.NewLazyDLL("user32.dll")
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	gdi32          = syscall.NewLazyDLL("gdi32.dll")
	winmm          = syscall.NewLazyDLL("winmm.dll")
	foreground     = user32.NewProc("GetForegroundWindow")
	threadOf       = user32.NewProc("GetWindowThreadProcessId")
	getLayout      = user32.NewProc("GetKeyboardLayout")
	toUnicode      = user32.NewProc("ToUnicodeEx")
	getState       = user32.NewProc("GetKeyState")
	getAsync       = user32.NewProc("GetAsyncKeyState")
	getMetric      = user32.NewProc("GetSystemMetrics")
	getCursor      = user32.NewProc("GetCursorPos")
	setRaw         = user32.NewProc("RegisterRawInputDevices")
	readRaw        = user32.NewProc("GetRawInputData")
	sendInput      = user32.NewProc("SendInput")
	queryName      = kernel32.NewProc("QueryFullProcessImageNameW")
	invalidate     = user32.NewProc("InvalidateRect")
	defWindow      = user32.NewProc("DefWindowProcW")
	getClient      = user32.NewProc("GetClientRect")
	clientToScreen = user32.NewProc("ClientToScreen")
	messageBox     = user32.NewProc("MessageBoxW")
	getMessage     = user32.NewProc("GetMessageW")
	dispatch       = user32.NewProc("DispatchMessageW")
	selectObject   = gdi32.NewProc("SelectObject")
	deleteObject   = gdi32.NewProc("DeleteObject")
	roundRect      = gdi32.NewProc("RoundRect")
	createBrush    = gdi32.NewProc("CreateSolidBrush")
	createPen      = gdi32.NewProc("CreatePen")
	drawText       = user32.NewProc("DrawTextW")
	setTextColor   = gdi32.NewProc("SetTextColor")
	polyline       = gdi32.NewProc("Polyline")
)

type winPoint struct{ x, y int32 }
type winRect struct{ left, top, right, bottom int32 }
type target struct {
	hwnd   uintptr
	pid    uint32
	thread uintptr
}

func activeWindow() target {
	h, _, _ := foreground.Call()
	if h == 0 {
		return target{}
	}
	var pid uint32
	tid, _, _ := threadOf.Call(h, uintptr(unsafe.Pointer(&pid)))
	return target{h, pid, tid}
}
func (t target) isGame() bool {
	if t.pid == 0 || t.thread == 0 {
		return false
	}
	handle, err := syscall.OpenProcess(0x1000, false, t.pid)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)
	var buf [1024]uint16
	n := uint32(len(buf))
	ok, _, _ := queryName.Call(uintptr(handle), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	return ok != 0 && n > 0 && n <= uint32(len(buf)) && strings.EqualFold(filepath.Base(syscall.UTF16ToString(buf[:n])), "dota2.exe")
}
func metric(i int) int { r, _, _ := getMetric.Call(uintptr(i)); return int(int32(r)) }
func held(vk int) bool { r, _, _ := getAsync.Call(uintptr(vk)); return r&0x8000 != 0 }
func cursorPosition() ([2]int, bool) {
	var pt winPoint
	ok, _, _ := getCursor.Call(uintptr(unsafe.Pointer(&pt)))
	return [2]int{int(pt.x), int(pt.y)}, ok != 0
}

// INPUT is a tagged union. Natural pointer alignment gives 40 bytes on
// Win64 and 28 on Win32. Both variants use the size of the mouse payload.
type mouseData struct {
	dx, dy            int32
	data, flags, when uint32
	extra             uintptr
}
type keyData struct {
	vk, scan    uint16
	flags, when uint32
	extra       uintptr
}
type input struct {
	kind uint32
	data mouseData
}

func send(in input) error {
	n, _, _ := sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if n != 1 {
		return errSend
	}
	return nil
}
func control(up bool) error {
	in := input{kind: 1}
	key := (*keyData)(unsafe.Pointer(&in.data))
	key.vk = vkCtrl
	if up {
		key.flags = 2
	}
	return send(in)
}

type drawJob struct {
	elapsed             time.Duration
	game                target
	desktop             bounds
	stop                atomic.Bool
	done                chan error
	mouseDown, ctrlDown bool
}

func (d *drawJob) check() error {
	if d.stop.Load() || activeWindow() != d.game {
		return errInterrupted
	}
	return nil
}
func (d *drawJob) move(pt pixel) error {
	if err := d.check(); err != nil {
		return err
	}
	b := d.desktop
	if !b.contains(pt) {
		return errTooLong
	}
	if !d.mouseDown && (held(1) || held(vkCtrl)) {
		return errBusy
	}
	const moveAbsolute = 0x0001 | 0x2000 | 0x4000 | 0x8000
	return send(input{data: mouseData{dx: absolute(pt.x, b.x, b.w), dy: absolute(pt.y, b.y, b.h), flags: moveAbsolute}})
}
func (d *drawJob) position() (pixel, bool) {
	p, ok := cursorPosition()
	return pixel{p[0], p[1]}, ok
}
func (d *drawJob) pressCtrl() error {
	if err := d.check(); err != nil {
		return err
	}
	if held(1) || held(vkCtrl) {
		return errBusy
	}
	if err := control(false); err != nil {
		return err
	}
	d.ctrlDown = true
	return nil
}
func (d *drawJob) pressMouse() error {
	if err := d.check(); err != nil {
		return err
	}
	if held(1) {
		return errBusy
	}
	if !d.ctrlDown || !held(vkCtrl) {
		return errSend
	}
	if err := send(input{data: mouseData{flags: 2}}); err != nil {
		return err
	}
	d.mouseDown = true
	return nil
}

// Only release keys this job actually pressed, even after focus loss.
func (d *drawJob) release(wait func(time.Duration)) error {
	var problem error
	if d.mouseDown {
		problem = send(input{data: mouseData{flags: 4}})
		if problem == nil {
			d.mouseDown = false
		}
		wait(ctrlTail)
	}
	if d.ctrlDown {
		if err := control(true); err != nil {
			problem = err
		} else {
			d.ctrlDown = false
		}
	}
	return problem
}
func (d *drawJob) run(p plan) error {
	timer, _, _ := winmm.NewProc("timeBeginPeriod").Call(1)
	if timer == 0 {
		defer winmm.NewProc("timeEndPeriod").Call(1)
	}
	defer d.release(time.Sleep)
	time.Sleep(warmup)
	if err := d.check(); err != nil {
		return err
	}
	if held(1) || held(vkCtrl) {
		return errBusy
	}
	return trace(p, d, time.Sleep)
}

type rawDevice struct {
	page, usage uint16
	flags       uint32
	window      uintptr
}
type rawHeader struct {
	kind, size     uint32
	device, wParam uintptr
}
type rawKey struct {
	makeCode, flags, reserved, vk uint16
	message, extra                uint32
}
type rawPacket struct {
	header rawHeader
	key    rawKey
	pad    [8]byte
}

func registerKeys(hwnd uintptr) error {
	dev := rawDevice{1, 6, 0x100, hwnd} // keyboard, RIDEV_INPUTSINK
	if hwnd == 0 {
		dev.flags = 1
	} // RIDEV_REMOVE
	ok, _, err := setRaw.Call(uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev))
	if ok == 0 {
		return err
	}
	return nil
}
func readKey(handle uintptr) (rawKey, bool) {
	var pkt rawPacket
	sz := uint32(unsafe.Sizeof(pkt))
	n, _, _ := readRaw.Call(handle, 0x10000003, uintptr(unsafe.Pointer(&pkt)), uintptr(unsafe.Pointer(&sz)), unsafe.Sizeof(pkt.header))
	if uint32(n) == 0xffffffff || n < unsafe.Sizeof(pkt.header)+unsafe.Sizeof(pkt.key) || pkt.header.kind != 1 {
		return rawKey{}, false
	}
	return pkt.key, pkt.key.makeCode != 0xff && pkt.key.vk != 255
}
func (k rawKey) code() int {
	switch k.vk {
	case vkShift:
		if k.makeCode == 0x36 {
			return 0xa1
		}
		return 0xa0
	case vkCtrl:
		if k.flags&2 != 0 {
			return 0xa3
		}
		return 0xa2
	case vkAlt:
		if k.flags&2 != 0 {
			return 0xa5
		}
		return 0xa4
	}
	return int(k.vk)
}
func translateKey(k rawKey, keys *keyState, thread uintptr) string {
	var state [256]byte
	for i, down := range keys.down {
		if down {
			state[i] = 0x80
		}
	}
	for _, vk := range []int{0x14, 0x90, 0x91} {
		on, _, _ := getState.Call(uintptr(vk))
		state[vk] |= byte(on & 1)
	}
	if keys.shift() {
		state[vkShift] = 0x80
	}
	layout, _, _ := getLayout.Call(thread)
	if layout == 0 {
		return ""
	}
	var buf [8]uint16
	// Bit 2 prevents ToUnicodeEx from altering the other app's dead-key state.
	r, _, _ := toUnicode.Call(uintptr(k.vk), uintptr(k.makeCode), uintptr(unsafe.Pointer(&state[0])), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 4, layout)
	n := int32(r)
	if n <= 0 || n > int32(len(buf)) {
		return ""
	}
	return string(utf16.Decode(buf[:n]))
}

type app struct {
	view
	hwnd       uintptr
	desktop    bounds
	game, last target
	keys       keyState
	configPath string
	job        *drawJob
	pending    plan
	registered bool
	tracking   bool
}

func (a *app) redraw() {
	if a.hwnd != 0 {
		invalidate.Call(a.hwnd, 0, 0)
	}
}
func (a *app) status(text string, warn bool) { a.message = text; a.warn = warn; a.redraw() }
func (a *app) updateScreen() {
	a.play = nil
	a.screen = [2]int{metric(0), metric(1)}
	a.desktop = bounds{metric(76), metric(77), metric(78), metric(79)}
	if a.desktop.w <= 0 || a.desktop.h <= 0 {
		a.desktop = bounds{0, 0, a.screen[0], a.screen[1]}
	}
	a.first = nil
	a.gameRect = bounds{}
	if m := a.cfg.MapCoords; m != nil && !m.valid(a.screen, a.desktop) {
		a.cfg.MapCoords = nil
		a.status("Экран изменился. Уточните границы через F6 и F7.", true)
	}
	a.redraw()
}
func (a *app) load() {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" {
		root, _ = os.UserConfigDir()
	}
	if root == "" {
		a.status("Не найден каталог настроек.", true)
		return
	}
	a.configPath = filepath.Join(root, "DotaMapWriter", "config.json")
	data, err := os.ReadFile(a.configPath)
	if os.IsNotExist(err) {
		return
	}
	var cfg Config
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		a.status("Не удалось прочитать config.json.", true)
		return
	}
	if cfg.FontSizePx <= 0 {
		cfg.FontSizePx = 0
	} else {
		cfg.FontSizePx = clamp(cfg.FontSizePx, minFont, maxFont)
	}
	a.cfg = cfg
}
func (a *app) save(message string) {
	if a.configPath == "" {
		a.status("Нет каталога для сохранения настроек.", true)
		return
	}
	data, err := json.MarshalIndent(a.cfg, "", "  ")
	dir := filepath.Dir(a.configPath)
	if err == nil {
		err = os.MkdirAll(dir, 0755)
	}
	if err == nil {
		var f *os.File
		f, err = os.CreateTemp(dir, "config-*.tmp")
		if err == nil {
			defer os.Remove(f.Name())
			_, err = f.Write(data)
			if e := f.Close(); err == nil {
				err = e
			}
			if err == nil {
				err = os.Rename(f.Name(), a.configPath)
			}
		}
	}
	if err != nil {
		a.status("Настройки изменены, но файл не сохранён.", true)
		return
	}
	a.status(message, false)
}
func (a *app) stopDraw() {
	a.pending = plan{}
	if a.job != nil {
		a.job.stop.Store(true)
	}
}

// Both calls use physical pixels in the process DPI context, just like
// GetCursorPos and the virtual desktop used to send mouse input.
func gameClient(h uintptr) bounds {
	w, height := clientSize(h)
	var origin winPoint
	ok, _, _ := clientToScreen.Call(h, uintptr(unsafe.Pointer(&origin)))
	if ok == 0 || w < 100 || height < 100 {
		return bounds{}
	}
	return bounds{int(origin.x), int(origin.y), w, height}
}
func (a *app) syncClient() bool {
	if !a.active {
		return false
	}
	r := gameClient(a.game.hwnd)
	if r != a.gameRect {
		a.first = nil
		if a.job != nil {
			a.stopDraw()
		}
		a.gameRect = r
		a.redraw()
	}
	return r.w > 0 && r.h > 0
}
func (a *app) draw(text string) {
	if !a.syncClient() {
		a.status("Не удалось определить окно Dota 2.", true)
		return
	}
	if !a.desktop.covers(a.mapArea()) {
		a.status("Проверьте границы карты через F6 и F7.", true)
		return
	}
	p, err := layout(text, a.mapArea(), a.cfg.FontSizePx)
	if err != nil {
		a.status(err.Error(), true)
		return
	}
	if !a.active || len(p.paths) == 0 {
		return
	}
	a.startPlan(p)
}
func (a *app) startPlan(p plan) {
	// A new Enter may arrive before the previous worker finishes releasing
	// Ctrl and the mouse. Keep the next plan until release is complete.
	if a.job != nil {
		a.pending = p
		a.job.stop.Store(true)
		return
	}
	d := &drawJob{game: a.game, desktop: a.desktop, done: make(chan error, 1)}
	a.job = d
	a.current = p
	a.drawing = true
	a.status(fmt.Sprintf("Рисование  •  %d пкс  •  %s", p.size, lineCount(len(p.lines))), false)
	go func() {
		started := time.Now()
		err := d.run(p)
		d.elapsed = time.Since(started)
		d.done <- err
	}()
}
func (a *app) refreshFocus() {
	t := activeWindow()
	if t == a.last {
		return
	}
	a.play = nil
	a.last = t
	a.keys = keyState{}
	if a.game != t {
		a.stopDraw()
	}
	a.active = false
	a.game = target{}
	if t.isGame() {
		if !a.registered {
			if err := registerKeys(a.hwnd); err != nil {
				a.status("Не удалось подключить ввод клавиатуры.", true)
				return
			}
			a.registered = true
		}
		a.game = t
		a.active = true
		a.syncClient()
		a.demo = editor{}
		a.focus = 0
		// Only seed modifiers. A held key is not a new text event.
		for _, i := range []int{0xa0, 0xa1, 0xa2, 0xa3, 0xa4, 0xa5, 0x5b, 0x5c} {
			a.keys.down[i] = held(i)
		}
	} else if a.registered {
		if registerKeys(0) == nil {
			a.registered = false
		}
	}
	a.redraw()
}
func (a *app) tick() {
	a.refreshFocus()
	if a.play != nil {
		if time.Since(a.play.started) >= a.play.total {
			a.play = nil
		}
		a.redraw()
	}
	if a.active && (a.job != nil || a.first != nil || a.editor.active) {
		a.syncClient()
	}
	if !a.active && a.last.hwnd != a.hwnd && held(vkF9) {
		a.command(vkF9)
		return
	}
	if a.job != nil {
		select {
		case err := <-a.job.done:
			finished := a.job
			a.job = nil
			a.drawing = false
			a.current = plan{}
			if a.active && len(a.pending.paths) > 0 && (err == nil || err == errInterrupted) {
				next := a.pending
				a.pending = plan{}
				a.startPlan(next)
				return
			}
			a.pending = plan{}
			if err != nil {
				a.status(err.Error(), err != errInterrupted)
			} else {
				a.status("Готово  •  Время рисования "+seconds(finished.elapsed), false)
			}
		default:
		}
	}
}

func (a *app) windowCommand(cmd int) bool {
	if cmd == playSample {
		if !a.playPreview() {
			a.status("Введите текст в области предпросмотра.", true)
		}
		a.redraw()
		return true
	}
	switch cmd {
	case vkF2, vkF3, vkF4, vkF8, vkEscape:
		a.play = nil
	}
	return a.command(cmd)
}
func (a *app) command(vk int) bool {
	switch vk {
	case vkF9:
		user32.NewProc("PostMessageW").Call(a.hwnd, 0x10, 0, 0)
		return true
	case vkF2, vkF3, vkF4:
		a.adjustFont(vk)
		a.save("Размер букв  •  " + a.cfg.fontName())
	case vkF6, vkF7:
		if a.drawing || !a.syncClient() {
			a.status("Поставьте курсор на угол миникарты в Dota 2.", true)
			return true
		}
		pt, ok := cursorPosition()
		if !ok {
			a.status("Не удалось определить положение курсора.", true)
			return true
		}
		if !a.gameRect.contains(pixel{pt[0], pt[1]}) || !a.desktop.contains(pixel{pt[0], pt[1]}) {
			a.status("Укажите угол внутри игрового окна.", true)
			return true
		}
		if vk == vkF6 {
			a.first = &pt
			a.status("Теперь укажите нижний правый угол и нажмите F7.", false)
		} else if a.first == nil {
			a.status("Сначала укажите верхний левый угол клавишей F6.", true)
		} else {
			r := a.gameRect
			m := &MapCoords{TopLeft: *a.first, BottomRight: pt, Screen: a.screen, Window: &[4]int{r.x, r.y, r.w, r.h}}
			if !m.valid(a.screen, a.desktop) {
				a.status("Проверьте углы. Минимальная область 100 × 100 пкс.", true)
				return true
			}
			a.cfg.MapCoords = m
			a.first = nil
			field := drawingField(m.area())
			a.save(fmt.Sprintf("Карта сохранена. Поле рисунка %d × %d пкс.", field.w, field.h))
		}
	case vkF8:
		if a.drawing {
			a.status("Дождитесь конца рисунка или нажмите Esc.", true)
			return true
		}
		a.cfg.MapCoords = nil
		a.first = nil
		a.save("Авторасчёт по размеру окна Dota 2.")
	default:
		return false
	}
	return true
}
func (a *app) rawInput(handle uintptr) {
	a.refreshFocus()
	if !a.active || a.game != activeWindow() {
		return
	}
	k, ok := readKey(handle)
	if !ok {
		return
	}
	vk := k.code()
	if !a.keys.change(vk, k.flags&1 != 0) {
		return
	}
	if a.keys.system() {
		return
	}
	if a.command(vk) {
		return
	}
	if vk == vkEscape {
		a.stopDraw()
		a.first = nil
		a.editor = editor{}
		a.status("Отменено.", false)
		return
	}
	if a.drawing && !a.editor.active && vk != vkEnter {
		return
	}
	if !a.editor.active && vk != vkEnter {
		return
	}
	if vk == vkEnter && a.drawing && !a.editor.active {
		a.stopDraw()
	}
	chars := ""
	if a.editor.active && !a.keys.ctrl() && vk >= 0x30 && vk <= 0xfe {
		chars = translateKey(k, &a.keys, a.game.thread)
	}
	text, err := a.editor.edit(vk, chars, a.keys.ctrl(), a.keys.shift())
	if err != nil {
		a.status(err.Error(), true)
		return
	}
	if text != "" {
		a.draw(text)
	}
	a.redraw()
}

// A separate local editor lets the user check the font without launching
// the game. It uses only messages addressed to the settings window.
func (a *app) beginDemo() {
	if a.editor.active || a.drawing || a.demo.active {
		return
	}
	a.focus = 0
	a.play = nil
	a.demo = editor{active: true}
	a.redraw()
}
func (a *app) demoInput(vk int, lp uintptr) {
	a.play = nil
	if !a.demo.active {
		return
	}
	if vk == vkEscape {
		a.demo = editor{}
		a.redraw()
		return
	}
	var keys keyState
	for _, i := range []int{vkCtrl, vkShift} {
		r, _, _ := getState.Call(uintptr(i))
		keys.down[i] = r&0x8000 != 0
	}
	keys.down[vk] = true
	chars := ""
	if !keys.ctrl() && vk >= 0x30 && vk <= 0xfe {
		chars = translateKey(rawKey{vk: uint16(vk), makeCode: uint16(lp>>16) & 0xff}, &keys, 0)
	}
	text, err := a.demo.edit(vk, chars, keys.ctrl(), keys.shift())
	if err != nil {
		a.status(err.Error(), true)
		return
	}
	if vk == vkEnter {
		if _, err := layout(text, a.mapArea(), a.cfg.FontSizePx); err != nil {
			a.status(err.Error(), true)
			return
		}
		a.sample = text
		a.playPreview()
		a.status("Пример изменён только для предпросмотра.", false)
	}
	a.redraw()
}

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func rgb(hex int) uintptr   { return uintptr(hex&0xff00 | (hex&0xff)<<16 | hex>>16) }

type gdiCanvas struct {
	dc      uintptr
	w, h    int
	fonts   map[[2]int]uintptr
	brushes map[int]uintptr
	pens    map[[2]int]uintptr
}

func (g *gdiCanvas) x(x int) int { return (x*g.w + uiW/2) / uiW }
func (g *gdiCanvas) y(y int) int { return (y*g.h + uiH/2) / uiH }
func (g *gdiCanvas) rect(b bounds) winRect {
	return winRect{int32(g.x(b.x)), int32(g.y(b.y)), int32(g.x(b.x + b.w)), int32(g.y(b.y + b.h))}
}
func (g *gdiCanvas) box(b bounds, radius, color int) {
	brush := g.brushes[color]
	if brush == 0 {
		brush, _, _ = createBrush.Call(rgb(color))
		g.brushes[color] = brush
	}
	old, _, _ := selectObject.Call(g.dc, brush)
	r := g.rect(b)
	if r.bottom <= r.top {
		r.bottom = r.top + 1
	}
	if r.right <= r.left {
		r.right = r.left + 1
	}
	diameter := uintptr(g.y(radius * 2))
	roundRect.Call(g.dc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), diameter, diameter)
	selectObject.Call(g.dc, old)
}
func (g *gdiCanvas) label(b bounds, size, weight, align, color int, text string) {
	if text == "" {
		return
	}
	key := [2]int{size, weight}
	face := g.fonts[key]
	if face == 0 {
		face, _, _ = gdi32.NewProc("CreateFontW").Call(uintptr(-g.y(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Segoe UI"))))
		g.fonts[key] = face
	}
	old, _, _ := selectObject.Call(g.dc, face)
	setTextColor.Call(g.dc, rgb(color))
	r := g.rect(b)
	const flags = 0x0004 | 0x0020 | 0x0800 | 0x8000 // vertically centred, single line, literal &, ellipsis
	drawText.Call(g.dc, uintptr(unsafe.Pointer(wide(text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(flags|align))
	selectObject.Call(g.dc, old)
}
func (g *gdiCanvas) poly(pts []pixel, width, color int) {
	if len(pts) < 2 {
		return
	}
	key := [2]int{width, color}
	pen := g.pens[key]
	if pen == 0 {
		pen, _, _ = createPen.Call(0, uintptr(g.y(width)), rgb(color))
		g.pens[key] = pen
	}
	old, _, _ := selectObject.Call(g.dc, pen)
	v := make([]winPoint, len(pts))
	for i, p := range pts {
		v[i] = winPoint{int32(g.x(p.x)), int32(g.y(p.y))}
	}
	polyline.Call(g.dc, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)))
	selectObject.Call(g.dc, old)
}

type paintStruct struct {
	dc                 uintptr
	erase              int32
	paint              winRect
	restore, incUpdate int32
	reserved           [32]byte
}

func clientSize(h uintptr) (int, int) {
	var r winRect
	getClient.Call(h, uintptr(unsafe.Pointer(&r)))
	return int(r.right), int(r.bottom)
}
func (a *app) render(h uintptr) {
	var ps paintStruct
	dc, _, _ := user32.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user32.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	w, height := clientSize(h)
	if dc == 0 || w <= 0 || height <= 0 {
		return
	}
	mem, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi32.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(w), uintptr(height))
	if bmp == 0 {
		return
	}
	defer deleteObject.Call(bmp)
	before, _, _ := selectObject.Call(mem, bmp)
	nullPen, _, _ := gdi32.NewProc("GetStockObject").Call(8)
	selectObject.Call(mem, nullPen)
	gdi32.NewProc("SetBkMode").Call(mem, 1)
	g := gdiCanvas{mem, w, height, make(map[[2]int]uintptr), make(map[int]uintptr), make(map[[2]int]uintptr)}
	a.paint(&g)
	gdi32.NewProc("BitBlt").Call(dc, 0, 0, uintptr(w), uintptr(height), mem, 0, 0, 0x00cc0020)
	selectObject.Call(mem, before)
	for _, obj := range g.fonts {
		deleteObject.Call(obj)
	}
	for _, obj := range g.pens {
		deleteObject.Call(obj)
	}
	for _, obj := range g.brushes {
		deleteObject.Call(obj)
	}
}

const style = 0x00c00000 | 0x00080000 | 0x00020000 // caption, menu, minimise
func enableDPI() {
	proc := user32.NewProc("SetProcessDpiAwarenessContext")
	if proc.Find() == nil {
		if ok, _, _ := proc.Call(^uintptr(3)); ok != 0 {
			return
		}
	}
	user32.NewProc("SetProcessDPIAware").Call()
}

type monitorInfo struct {
	size       uint32
	full, work winRect
	flags      uint32
}

func sizeWindow(h, dpi uintptr) {
	var mi monitorInfo
	mi.size = uint32(unsafe.Sizeof(mi))
	monitor, _, _ := user32.NewProc("MonitorFromWindow").Call(h, 2)
	ok, _, _ := user32.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		mi.work = winRect{0, 0, int32(metric(0)), int32(metric(1))}
	}
	work := mi.work
	maxW, maxH := int(work.right-work.left), int(work.bottom-work.top)
	if dpi == 0 {
		dpi = 96
	}
	var edge winRect
	adj := user32.NewProc("AdjustWindowRectExForDpi")
	if adj.Find() == nil {
		adj.Call(uintptr(unsafe.Pointer(&edge)), style, 0, 0, dpi)
	} else {
		user32.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&edge)), style, 0, 0)
	}
	ew, eh := int(edge.right-edge.left), int(edge.bottom-edge.top)
	scale := math.Min(float64(dpi)/96, math.Min(float64(maxW-ew-16)/uiW, float64(maxH-eh-16)/uiH))
	w, height := int(math.Round(uiW*scale))+ew, int(math.Round(uiH*scale))+eh
	x, y := int(work.left)+(maxW-w)/2, int(work.top)+(maxH-height)/2
	user32.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(height), 0x14)
}
func (a *app) hit(lp uintptr) int {
	w, h := clientSize(a.hwnd)
	if w == 0 || h == 0 {
		return 0
	}
	x, y := int(int16(lp)), int(int16(lp>>16))
	pt := pixel{x * uiW / w, y * uiH / h}
	if (bounds{28, 84, 286, 286}).contains(pt) {
		return -1
	}
	return a.buttonAt(pt)
}

type trackMouse struct {
	size, flags uint32
	hwnd        uintptr
	hoverTime   uint32
}

func (a *app) windowProc(h, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x000f: // WM_PAINT
		a.render(h)
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0113: // WM_TIMER
		a.tick()
		return 0
	case 0x00ff: // WM_INPUT
		a.rawInput(lp) // DefWindowProc handles cleanup below.
	case 0x0100: // WM_KEYDOWN inside this window
		vk := int(wp)
		if vk < 0 || vk >= 255 {
			return 0
		}
		if lp&(1<<30) != 0 && vk != vkBackspace && vk != 0x2e && vk != 0x25 && vk != 0x27 {
			return 0
		}
		if a.play != nil && vk == vkEscape {
			a.play = nil
			a.redraw()
			return 0
		}
		if vk == 9 {
			step := 1
			if held(vkShift) {
				step = -1
			}
			i := -1
			for n, b := range buttons {
				if b.key == a.focus {
					i = n
					break
				}
			}
			if i < 0 && step < 0 {
				i = 0
			}
			a.focus = buttons[(i+step+len(buttons))%len(buttons)].key
			a.redraw()
			return 0
		}
		if (vk == vkEnter || vk == vkSpace) && a.focus != 0 {
			vk = a.focus
		}
		if a.windowCommand(vk) {
			return 0
		}
		if a.demo.active {
			a.demoInput(vk, lp)
			return 0
		}
		if vk == vkEnter {
			a.beginDemo()
			return 0
		}
		if vk == vkEscape {
			a.focus = 0
			a.first = nil
			a.editor = editor{}
			a.stopDraw()
			a.status("Отменено.", false)
			return 0
		}
	case 0x0200: // WM_MOUSEMOVE
		if !a.tracking {
			t := trackMouse{flags: 2, hwnd: h}
			t.size = uint32(unsafe.Sizeof(t))
			ok, _, _ := user32.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&t)))
			a.tracking = ok != 0
		}
		if hit := a.hit(lp); a.hover != hit {
			a.hover = hit
			a.redraw()
		}
		return 0
	case 0x02a3: // WM_MOUSELEAVE
		a.hover = 0
		a.tracking = false
		a.redraw()
		return 0
	case 0x0201:
		a.pressed = a.hit(lp)
		a.focus = 0
		if a.pressed != 0 {
			user32.NewProc("SetCapture").Call(h)
		}
		a.redraw()
		return 0
	case 0x0202:
		hit := a.hit(lp)
		pressed := a.pressed
		a.pressed = 0
		if pressed != 0 {
			user32.NewProc("ReleaseCapture").Call()
		}
		if hit == -1 && pressed == -1 {
			a.beginDemo()
		} else if hit != 0 && hit == pressed {
			a.windowCommand(hit)
		}
		a.redraw()
		return 0
	case 0x0215:
		a.pressed = 0
		a.redraw()
		return 0
	case 0x02e0:
		sizeWindow(h, wp&0xffff)
		a.redraw()
		return 0
	case 0x007e:
		a.stopDraw()
		a.updateScreen()
		dpi := user32.NewProc("GetDpiForWindow")
		if dpi.Find() == nil {
			v, _, _ := dpi.Call(h)
			sizeWindow(h, v)
		}
		return 0
	case 0x0010: // WM_CLOSE
		a.stopDraw()
		user32.NewProc("DestroyWindow").Call(h)
		return 0
	case 0x0002:
		a.stopDraw()
		user32.NewProc("KillTimer").Call(h, 1)
		if a.registered {
			_ = registerKeys(0)
		}
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	ret, _, _ := defWindow.Call(h, msg, wp, lp)
	return ret
}

type windowClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}
type message struct {
	window  uintptr
	id      uint32
	wp, lp  uintptr
	when    uint32
	pt      winPoint
	private uint32
}

func run() error {
	name := wide("MuteArtMapWriter" + strings.ReplaceAll(version, ".", ""))
	module, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	a := &app{}
	wc := windowClass{instance: module, cursor: cursor, name: name, proc: syscall.NewCallback(a.windowProc)}
	wc.size = uint32(unsafe.Sizeof(wc))
	atom, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("Регистрация окна: %w", err)
	}
	h, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide(windowTitle))), style, 0, 0, uiW, uiH, 0, 0, module, 0)
	if h == 0 {
		return fmt.Errorf("Создание окна: %w", err)
	}
	a.hwnd = h
	defer func() {
		if a.job != nil {
			a.stopDraw()
			<-a.job.done
		}
	}()
	a.message = "Для точной разметки укажите углы карты в игре."
	a.load()
	a.updateScreen()
	if !a.warn && a.cfg.MapCoords != nil {
		a.message = "Настройки загружены. Перейдите в Dota 2."
	}
	dpi := uintptr(96)
	getDpi := user32.NewProc("GetDpiForWindow")
	if getDpi.Find() == nil {
		dpi, _, _ = getDpi.Call(h)
	}
	sizeWindow(h, dpi)
	a.refreshFocus()
	timer, _, err := user32.NewProc("SetTimer").Call(h, 1, 16, 0)
	if timer == 0 {
		return fmt.Errorf("Запуск таймера: %w", err)
	}
	user32.NewProc("ShowWindow").Call(h, 5)
	user32.NewProc("UpdateWindow").Call(h)
	var m message
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == -1 {
			return fmt.Errorf("Чтение событий: %w", err)
		}
		if r == 0 {
			return nil
		}
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	enableDPI()
	alert := func(s string) {
		messageBox.Call(0, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide(windowTitle))), 0x30)
	}
	handle, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide("Local\\MuteArt.DotaMapWriter"))))
	if handle == 0 {
		alert("Не удалось запустить MuteArt. " + err.Error())
		return
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	if err == syscall.Errno(183) {
		alert("MuteArt уже запущен. Переключитесь в открытое окно.")
		return
	}
	if err := run(); err != nil {
		alert(err.Error())
	}
}
