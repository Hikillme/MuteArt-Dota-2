//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"

	"strings"
	"testing"
	"time"
	"unicode"
)

func TestKeys(t *testing.T) {
	for _, s := range []string{"касса", "привет", "привет мир", "Привет, Ёж!", "Аллея", "ванна  тонна", "аааааааааа", "HELLO there!", "1234567890", "ЯБА", "zyx wvu", "йцукен", "шоссе", "ооо", "ъыь эюя"} {
		var k keyState
		var e editor
		event := func(v int, up bool, ch string) string {
			if !k.change(v, up) {
				return ""
			}
			ret, err := e.edit(v, ch, false, false)
			if err != nil {
				t.Fatal(err)
			}
			return ret
		}
		event(vkEnter, false, "")
		event(vkEnter, false, "")
		event(vkEnter, true, "")
		for _, r := range s {
			v := int(unicode.ToUpper(r))%90 + 48
			if r == ' ' {
				v = vkSpace
			}
			for i := 0; i < 5; i++ {
				event(v, false, string(r))
			}
			event(v, true, "")
		}
		got := event(vkEnter, false, "")
		if got != s {
			t.Errorf("%q => %q", s, got)
		}
		event(vkEnter, false, "")
		if e.active || len(e.buf) != 0 {
			t.Fatal("Enter repeat")
		}
	}
}
func TestOverlappingKeys(t *testing.T) {
	var k keyState
	var e editor
	e.edit(vkEnter, "", false, false)
	for _, v := range []int{'Z', 'A', 'X', vkSpace, 'C', -'X', -'A', -'Z', -vkSpace, -'C', 'A', -'A', 'A', -'A'} {
		up := v < 0
		if up {
			v = -v
		}
		if k.change(v, up) {
			e.edit(v, string(rune(v)), false, false)
		}
	}
	got, _ := e.edit(vkEnter, "", false, false)
	if got != "ZAX CAA" {
		t.Fatal(got)
	}
}
func TestEdits(t *testing.T) {
	e := editor{active: true}
	e.edit(81, "ПРВЕТ!", false, false)
	e.edit(vkBackspace, "", false, false)
	for i := 0; i < 3; i++ {
		e.edit(0x25, "", false, false)
	}
	e.edit(70, "И", false, false)
	if string(e.buf) != "ПРИВЕТ" {
		t.Fatal(string(e.buf))
	}
	e.edit('A', "", true, false)
	e.edit(51, "ЁЖ", false, false)
	e.edit(8, "", false, false)
	if string(e.buf) != "Ё" {
		t.Fatal(string(e.buf))
	}
	e.edit(vkEscape, "", false, false)
	if e.active || e.cursor != 0 || len(e.buf) != 0 {
		t.Fatal("escape")
	}
	e.edit(vkEnter, "", false, false)
	e.edit('V', "", true, false)
	if _, err := e.edit(vkEnter, "", false, false); err == nil {
		t.Fatal("unknown edits must not draw partial text")
	}
}

const allLetters = "АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func TestFont(t *testing.T) {
	if len(font) != 102 {
		t.Fatal(len(font))
	}
	for _, r := range allLetters {
		if _, ok := font[r]; !ok {
			t.Errorf("missing %c", r)
		}
	}
	for r, g := range font {
		if len(g.strokes) == 0 || g.width < .17 {
			t.Errorf("glyph %c", r)
		}
		for _, s := range g.strokes {
			if len(s) < 2 {
				t.Errorf("bad stroke %c", r)
			}
		}
		for _, size := range []int{20, 22, 32, 38, 64} {
			p, err := layout(string(r), bounds{100, 200, 344, 344}, size)
			if err != nil || len(p.paths) != len(g.strokes) {
				t.Fatalf("bad plan %c %d", r, size)
			}
			for _, s := range p.paths {
				for i := 1; i < len(s.points); i++ {
					if s.points[i-1] == s.points[i] {
						t.Fatal("duplicate point")
					}
				}
			}
		}
	}
	for _, pair := range []string{"АA", "ВB", "СC", "ЕE", "НH", "КK", "МM", "ОO", "РP", "ТT", "ХX"} {
		rs := []rune(pair)
		if fmt.Sprint(font[rs[0]]) != fmt.Sprint(font[rs[1]]) {
			t.Error(pair)
		}
	}
}
func TestWrapping(t *testing.T) {
	for _, text := range []string{"ПРИВЕТ!", "ПРИВЕТ МИР", "ДЁШЕВО", "КЛАСС", "АЛЛЕЯ", "ЙОД", "ПОЕХАЛИ", "АННА", "ЦЩ ДЁ ЙЁ", "СООБЩЕНИЕ"} {
		p, err := layout(text, bounds{8, 700, 275, 275}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(p.lines, " ") != text {
			t.Errorf("unexpected split of %q: %v", text, p.lines)
		}
		t.Log(text, p.size, p.lines)
	}
	p, err := layout("А  А", bounds{0, 0, 275, 275}, 32)
	if err != nil || len(p.lines) != 1 || p.lines[0] != "А  А" {
		t.Error(p, err)
	}
	if p, err := layout(strings.Repeat("Ш", 256), bounds{0, 0, 130, 130}, 0); err == nil || len(p.paths) > 0 {
		t.Error("overflow allowed")
	}
	if _, err := layout("Привет🙂", bounds{0, 0, 275, 275}, 0); err == nil {
		t.Error("missing glyph ignored")
	}
}
func TestGeometry(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	charset := []rune(allLetters + "      ЁЙДЩЦ|:I!?")
	passed, rejected := 0, 0
	for i := 0; i < 1600; i++ {
		rs := make([]rune, 1+rng.Intn(48))
		for j := range rs {
			rs[j] = charset[rng.Intn(len(charset))]
		}
		s := strings.TrimSpace(string(rs))
		if s == "" {
			continue
		}
		area := bounds{rng.Intn(1900) - 1600, rng.Intn(1080) - 540, 100 + rng.Intn(340), 100 + rng.Intn(340)}
		size := []int{0, 22, 24, 31, 32, 38, 64}[i%7]
		p, err := layout(s, area, size)
		if err != nil {
			if err != errTooLong || len(p.paths) > 0 {
				t.Fatal(err)
			}
			rejected++
			continue
		}
		passed++
		if strings.ReplaceAll(s, " ", "") != strings.ReplaceAll(strings.Join(p.lines, ""), " ", "") {
			t.Fatalf("lost letters %s -> %s", s, p.lines)
		}
		if len(p.paths) == 0 {
			t.Fatal("empty plan")
		}
		margins := make([][2]int, len(p.lines))
		letters := map[int][2]int{}
		for row := range margins {
			margins[row] = [2]int{99999, -99999}
		}
		for _, path := range p.paths {
			for _, pt := range path.points {
				if !drawingField(area).contains(pt) {
					t.Fatal("outside")
				}
				if pt.y < margins[path.row][0] {
					margins[path.row][0] = pt.y
				}
				if pt.y > margins[path.row][1] {
					margins[path.row][1] = pt.y
				}
				span, ok := letters[path.letter]
				if !ok {
					span = [2]int{99999, -99999}
				}
				if pt.x < span[0] {
					span[0] = pt.x
				}
				if pt.x > span[1] {
					span[1] = pt.x
				}
				letters[path.letter] = span
			}
		}
		for j := 1; j < len(margins); j++ {
			if margins[j][0]-margins[j-1][1] < 5 {
				t.Fatal("row collision", s, margins)
			}
		}
		for j := 1; j < len(p.paths); j++ {
			prev, cur := p.paths[j-1], p.paths[j]
			if prev.row == cur.row && prev.letter != cur.letter && letters[cur.letter][0]-letters[prev.letter][1] < 5 {
				t.Fatal("letter collision", s, letters)
			}
		}
	}
	t.Log("fit", passed, "oversize", rejected)
}

func TestPixels(t *testing.T) {
	for _, n := range []int{1280, 1920, 2560, 3840, 5120, 7680, 11520} {
		for i := 0; i < n; i++ {
			if int(absolute(i-1920, -1920, n))*n/65536 != i {
				t.Fatalf("pixel %d/%d", i, n)
			}
		}
	}
	for i := -64; i <= 64; i++ {
		for j := -64; j <= 64; j++ {
			last := pixel{0, 0}
			segment(last, pixel{i, j}, func(p pixel) error {
				if p == last || math.Abs(float64(last.x-p.x)) > 1 || math.Abs(float64(last.y-p.y)) > 1 {
					t.Fatal("discontinuity")
				}
				last = p
				return nil
			})
			if last != (pixel{i, j}) {
				t.Fatal("segment lost endpoint")
			}
		}
	}
}

type mock struct {
	t                              *testing.T
	ctrl, down, stopped            bool
	opens, closes, moveCount, fail int
	last                           pixel
}

func (m *mock) check() error {
	if m.stopped {
		return errInterrupted
	}
	return nil
}
func (m *mock) position() (pixel, bool) { return m.last, true }
func (m *mock) move(p pixel) error {
	if m.ctrl != m.down {
		m.t.Fatal("moved with only one control down")
	}
	if m.down && (math.Abs(float64(m.last.x-p.x)) > 1 || math.Abs(float64(m.last.y-p.y)) > 1 || m.last == p) {
		m.t.Fatal("drag across strokes")
	}
	m.last = p
	m.moveCount++
	if m.moveCount == m.fail {
		return errInterrupted
	}
	return nil
}
func (m *mock) pressCtrl() error {
	if m.ctrl || m.down {
		m.t.Fatal("already down")
	}
	m.ctrl = true
	return nil
}
func (m *mock) pressMouse() error {
	if !m.ctrl || m.down {
		m.t.Fatal("bad order")
	}
	m.down = true
	m.opens++
	return nil
}
func (m *mock) release(wait func(time.Duration)) error {
	m.down = false
	wait(ctrlTail)
	m.ctrl = false
	m.closes++
	return nil
}
func TestTrace(t *testing.T) {
	p, err := layout("ДАЙ ЕЩЁ ТЕКСТ!", bounds{4, 650, 245, 245}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, fail := range []int{0, 2, 37, 133, 560} {
		m := &mock{t: t, fail: fail}
		err := trace(p, m, func(time.Duration) {})
		if fail == 0 {
			if err != nil || m.opens != len(p.paths) {
				t.Error("lost stroke", err)
			}
			count = m.moveCount
		} else if count >= fail && !errors.Is(err, errInterrupted) {
			t.Error("no cancel")
		}
		if m.down || m.ctrl || m.opens != m.closes {
			t.Error("stuck key")
		}
	}
	t.Log("strokes", len(p.paths), "points", count)
}
func TestSettings(t *testing.T) {
	c := Config{}
	for i := 0; i < 99; i++ {
		c.changeFont(vkF2)
	}
	if c.FontSizePx != 22 {
		t.Fatal(c)
	}
	for i := 0; i < 99; i++ {
		c.changeFont(vkF3)
	}
	if c.FontSizePx != 64 {
		t.Fatal(c)
	}
	c.changeFont(vkF4)
	if c.FontSizePx != 0 {
		t.Fatal(c)
	}
	screen := [2]int{1920, 1080}
	m := MapCoords{TopLeft: [2]int{-780, 500}, BottomRight: [2]int{-505, 775}, Screen: screen}
	if !m.valid(screen, bounds{-1920, 0, 3840, 1080}) || m.valid(screen, bounds{0, 0, 1920, 1080}) {
		t.Fatal("calibration bounds")
	}
	v := view{}
	for _, b := range buttons {
		if v.buttonAt(pixel{b.rect.x + 10, b.rect.y + 10}) != b.key {
			t.Fatal("button hit")
		}
	}
}

func TestAutoToManual(t *testing.T) {
	v := view{screen: [2]int{1920, 1080}}
	p, _ := v.preview()
	v.adjustFont(vkF2)
	if v.cfg.FontSizePx != p.size-2 {
		t.Fatal(p.size, v.cfg.FontSizePx)
	}
	v.adjustFont(vkF4)
	v.demo = editor{active: true, buf: []rune("КАССА"), cursor: 5}
	p, _ = v.preview()
	v.adjustFont(vkF3)
	if v.cfg.FontSizePx != p.size+2 {
		t.Fatal(p.size, v.cfg.FontSizePx)
	}
}

// A frame-based consumer can use the last observed position as the start
// of a new drag. Every stroke needs an idle sample there before mouse-down,
// followed by its own first and last sample with the button down.
func TestFrameBoundaries(t *testing.T) {
	p, err := layout("ЗДАРОВА МУЖИК ВО ТЕБЕ ТЕСТ", bounds{8, 707, 380, 380}, 0)
	if err != nil || strings.Join(p.lines, "/") != "ЗДАРОВА/МУЖИК ВО/ТЕБЕ ТЕСТ" {
		t.Fatalf("unexpected layout %q: %v", p.lines, err)
	}
	for _, hz := range []int{30, 45, 60, 75, 120, 144} {
		frame := time.Second / time.Duration(hz)
		for phase := 0; phase < 32; phase++ {
			m := &mock{t: t}
			var now time.Duration
			next := frame * time.Duration(phase) / 32
			var last, idle pixel
			down := false
			seen := 0
			sample := func() {
				if m.down && !down {
					if seen >= len(p.paths) {
						t.Fatal("extra stroke")
					}
					start := p.paths[seen].points[0]
					if idle != start || last != start || m.last != start {
						t.Fatalf("%d Hz, phase %d: stroke %d starts at %v, samples %v -> %v",
							hz, phase, seen, start, last, m.last)
					}
					seen++
				}
				if !m.down && down {
					pts := p.paths[seen-1].points
					if last != pts[len(pts)-1] || m.last != last {
						t.Fatalf("%d Hz, phase %d: stroke %d lost endpoint", hz, phase, seen-1)
					}
				}
				if !m.down && !m.ctrl {
					idle = m.last
				}
				last, down = m.last, m.down
			}
			wait := func(d time.Duration) {
				now += d
				for next < now {
					sample()
					next += frame
				}
			}
			if err := trace(p, m, wait); err != nil {
				t.Fatal(err)
			}
			wait(frame)
			if seen != len(p.paths) || down || m.ctrl {
				t.Fatalf("%d Hz, phase %d: %d of %d strokes, mouse=%t ctrl=%t", hz, phase, seen, len(p.paths), down, m.ctrl)
			}
		}
	}
	t.Logf("%d strokes, two line breaks, 6 frame rates x 32 offsets", len(p.paths))
}

func TestStrokeInterruptions(t *testing.T) {
	p := plan{paths: []path{
		{points: []pixel{{300, 10}, {301, 10}}, row: 0},
		{points: []pixel{{10, 70}, {10, 71}}, row: 1},
	}}
	for _, stage := range []string{"before Ctrl", "before click", "before drag", "after drag", "between rows"} {
		t.Run(stage, func(t *testing.T) {
			m := &mock{t: t}
			wait := func(time.Duration) {
				switch stage {
				case "before Ctrl":
					if m.moveCount == 1 && !m.ctrl {
						m.last.x++
					}
				case "before click":
					if m.ctrl && !m.down {
						m.last.y++
					}
				case "before drag":
					if m.down && m.moveCount == 1 {
						m.last.x++
					}
				case "after drag":
					if m.down && m.moveCount == 2 {
						m.last.x++
					}
				case "between rows":
					if m.moveCount == 3 && !m.ctrl {
						m.stopped = true
					}
				}
			}
			want, opens, moves := errCursor, 0, 1
			if stage == "before drag" {
				opens = 1
			}
			if stage == "after drag" {
				opens, moves = 1, 2
			}
			if stage == "between rows" {
				want, opens, moves = errInterrupted, 1, 3
			}
			err := trace(p, m, wait)
			if !errors.Is(err, want) || m.ctrl || m.down || m.opens != opens || m.moveCount != moves {
				t.Fatalf("err=%v, presses=%d, moves=%d, Ctrl=%t, mouse=%t", err, m.opens, m.moveCount, m.ctrl, m.down)
			}
		})
	}
}

func TestMapWindow(t *testing.T) {
	v := view{gameRect: bounds{-1730, 50, 1600, 900}, screen: [2]int{3840, 2160}}
	if m := v.mapArea(); m != (bounds{-1725, 756, 189, 189}) {
		t.Fatalf("windowed: %v", m)
	}
	c := MapCoords{TopLeft: [2]int{1650, 810}, BottomRight: [2]int{1910, 1070}, Screen: [2]int{1920, 1080}, Window: &[4]int{0, 0, 1920, 1080}}
	v.cfg.MapCoords = &c
	v.gameRect = bounds{-1920, 0, 1920, 1080}
	if m := v.mapArea(); m != (bounds{-270, 810, 260, 260}) {
		t.Fatalf("moved: %v", m)
	}
	v.gameRect = bounds{0, 0, 960, 540}
	if m := v.mapArea(); m != (bounds{825, 405, 130, 130}) {
		t.Fatalf("resized: %v", m)
	}
	c.Window = nil
	if m := v.mapArea(); m != (bounds{}) {
		t.Fatal("stale calibration was used outside game window", m)
	}
	v.cfg.MapCoords = nil
	if v.mapArea() != autoMap(v.gameRect) {
		t.Fatal("automatic area after reset")
	}
}

func TestLastLetter(t *testing.T) {
	for _, window := range []bounds{{0, 0, 1280, 720}, {0, 0, 1920, 1080}, {0, 0, 2560, 1440}, {0, 0, 3440, 1440}, {0, 0, 3840, 2160}, {-1800, 26, 1600, 900}, {50, 90, 1024, 768}} {
		area := autoMap(window)
		field := drawingField(area)
		if !window.covers(area) || !area.covers(field) {
			t.Fatal("invalid area", window, area, field)
		}
		for _, text := range []string{"ЗДАРОВА МУЖИК ВОТ ТЕБЕ ТЕСТ", "ЗДРАВСТВУЙТЕ", "ШИРОКОФОРМАТНЫЙ", "СООБЩЕНИЕ", "МНОГОБУКВ", "КОММУНИКАЦИЯ", "ПРИВЕТЩ", "КАЛИБРОВКАЁ", "MULTIPLAYERW", "РАЗ ДВА ТРИ!"} {
			p, err := layout(text, area, 0)
			if err != nil {
				t.Fatalf("layout %v %q: %v", window, text, err)
			}
			chars := []rune(strings.ReplaceAll(text, " ", ""))
			count := make([]int, len(chars))
			most := field.x
			for _, s := range p.paths {
				count[s.letter]++
				for _, pt := range s.points {
					if !field.contains(pt) {
						t.Fatal(text, s.letter, pt, field)
					}
					if pt.x > most {
						most = pt.x
					}
				}
			}
			for i, r := range chars {
				if count[i] != len(font[r].strokes) {
					t.Fatalf("lost stroke in %q, letter %d (%c)", text, i, r)
				}
			}
			if window.w == 2560 {
				if most > 300 {
					t.Fatal("exceeds video edge", text, most)
				}
				t.Logf("%q: size %d, %d lines, rightmost x=%d", text, p.size, len(p.lines), most)
			}
		}
	}
}

// A 15 px run uses the short-segment delay, 16 px the long delay.
// Cover one right turn, one same-line jump and one new line.
func TestFixedTiming(t *testing.T) {
	p := plan{paths: []path{
		{points: []pixel{{4, 4}, {19, 4}, {19, 20}}},
		{points: []pixel{{25, 4}, {26, 4}}},
		{points: []pixel{{4, 30}, {5, 30}}, row: 1},
	}}
	g := simulate(p)
	// First down = 65 + 40 + 20. First position after the down hold
	// at 161 ms. Next segment starts at 161 + 15*3 + 18 = 224 ms.
	ms := time.Millisecond
	if len(g.at) != 3 || len(g.at[0]) != 32 || len(g.at[1]) != 2 || len(g.at[2]) != 2 {
		t.Fatal(g.at)
	}
	if g.at[0][0] != 125*ms || g.at[0][1] != 161*ms || g.at[0][15] != 203*ms ||
		g.at[0][16] != 224*ms || g.at[0][31] != 254*ms || g.at[1][0] != 400*ms ||
		g.at[1][1] != 436*ms || g.at[2][0] != 623*ms || g.at[2][1] != 659*ms || g.total != 710*ms {
		t.Fatal(g.at, g.total)
	}
	if len(g.visible(124*ms)) != 0 || len(g.visible(125*ms)) != 1 || len(g.visible(g.total)) != 3 {
		t.Fatal("preview not in sync")
	}
}

func TestOldPreferences(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	dataDir := filepath.Join(dir, "DotaMapWriter")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dataDir, "config.json")
	var ref *previewPen
	for _, value := range []string{"50", "100", "175", "200", "null", "\"old\""} {
		data := fmt.Sprintf(`{"speed_percent":%s,"font_size_px":28,"map_coords":{"top_left":[8,810],"bottom_right":[269,1071],"screen":[1920,1080],"game_window":[0,0,1920,1080]}}`, value)
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		a := app{}
		a.load()
		if a.warn || a.cfg.FontSizePx != 28 || a.cfg.MapCoords == nil || a.mapArea() != (bounds{8, 810, 261, 261}) {
			t.Fatal(value, a.cfg)
		}
		a.sample = "ТЕСТ ПРИВЕТ"
		p, err := a.preview()
		if err != nil {
			t.Fatal(err)
		}
		got := simulate(p)
		if ref == nil {
			ref = got
		}
		if !reflect.DeepEqual(got, ref) {
			t.Fatalf("old preference %s affected drawing", value)
		}
		a.save("OK")
		out, err := os.ReadFile(file)
		if err != nil || a.warn || strings.Contains(string(out), "speed_percent") {
			t.Fatal(string(out), a.message, err)
		}
		var c Config
		if json.Unmarshal(out, &c) != nil || !reflect.DeepEqual(c, a.cfg) {
			t.Fatal(c, a.cfg)
		}
	}
}

func TestFixedControls(t *testing.T) {
	a := app{}
	a.screen = [2]int{2560, 1440}
	a.sample = "ПРИ СКОРОСТИ"
	allowed := map[int]bool{vkF2: true, vkF3: true, vkF4: true, vkF8: true, vkF9: true, playSample: true}
	if len(buttons) != len(allowed) {
		t.Fatal(buttons)
	}
	for _, b := range buttons {
		if !(bounds{0, 0, uiW, uiH}).covers(b.rect) || !allowed[b.key] {
			t.Fatal(b)
		}
		delete(allowed, b.key)
	}
	for x := 336; x < 640; x++ {
		for y := 249; y < 271; y++ {
			if a.buttonAt(pixel{x, y}) != 0 {
				t.Fatal("old selector active")
			}
		}
	}
	for _, cmd := range []int{0x74, 0x100, 0x101, 0x102, 0x110, 0x111, 0x112, 0x113, 0x114, 0x115, 0x116} {
		if a.windowCommand(cmd) || a.command(cmd) || a.play != nil || a.warn {
			t.Fatal("unexpected old command", cmd)
		}
	}
	if !a.windowCommand(playSample) || a.play == nil || a.play.total <= 0 {
		t.Fatal("local preview missing")
	}
	first := a.play
	if !a.windowCommand(playSample) || a.play == first || a.play.total != first.total || !reflect.DeepEqual(first.at, a.play.at) || !reflect.DeepEqual(first.lines, a.play.lines) {
		t.Fatal("preview changed")
	}
}

func TestOriginalContour(t *testing.T) {
	for r := range font {
		for _, size := range []int{22, 28, 38, 48, 64} {
			p, err := layout(string(r), bounds{7, 18, 302, 302}, size)
			if err != nil || len(p.paths) == 0 {
				t.Fatal(r, size, err)
			}
			g := simulate(p)
			if len(g.lines) != len(p.paths) {
				t.Fatalf("stroke count for %c", r)
			}
			for i, s := range p.paths {
				got := g.lines[i].points
				k := 0
				for j, pt := range got {
					if j > 0 && (pt == got[j-1] || math.Abs(float64(pt.x-got[j-1].x)) > 1 || math.Abs(float64(pt.y-got[j-1].y)) > 1) {
						t.Fatalf("jump in %c", r)
					}
					if k < len(s.points) && pt == s.points[k] {
						k++
					}
				}
				if k != len(s.points) || got[0] != s.points[0] || got[len(got)-1] != s.points[k-1] {
					t.Fatalf("lost vertex %c", r)
				}
			}
		}
	}
}

func TestCornerInterruption(t *testing.T) {
	p := plan{paths: []path{{points: []pixel{{20, 20}, {20, 48}, {42, 20}, {42, 48}}}}}
	for _, cancel := range []bool{false, true} {
		m := &mock{t: t}
		err := trace(p, m, func(d time.Duration) {
			if m.down && d == 18*time.Millisecond {
				if cancel {
					m.stopped = true
				} else {
					m.last.y++
				}
			}
		})
		want := errCursor
		if cancel {
			want = errInterrupted
		}
		if !errors.Is(err, want) || m.moveCount != 29 || m.opens != 1 || m.closes != 1 || m.ctrl || m.down {
			t.Fatalf("unexpected input after interruption %v: %v %+v", cancel, err, m)
		}
	}
}

// Reference samples for a matching usable area. Include glyphs
// where earlier versions joined bars, and the extra settle on line breaks.
func TestWordTiming(t *testing.T) {
	for _, tc := range []struct {
		text        string
		strokes, ms int
	}{
		{"ТЕСТ", 7, 1905},
		{"ПРОВЕРКА", 14, 4295},
		{"ПРИ СКОРОСТИ", 14, 4790},
		{"ПЛОХО", 6, 2121},
		{"ЗДАРОВА МУЖИК ВО ТЕБЕ ТЕСТ", 41, 12138},
	} {
		p, err := layout(tc.text, bounds{8, 700, 361, 361}, 28)
		if err != nil {
			t.Fatal(err)
		}
		g := simulate(p)
		if len(g.lines) != tc.strokes || g.total != time.Duration(tc.ms)*time.Millisecond {
			t.Errorf("%s: %d strokes, %v", tc.text, len(g.lines), g.total)
		}
	}
}
