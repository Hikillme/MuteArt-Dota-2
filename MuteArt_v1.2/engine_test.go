package main

import (
	"math"
	"strings"
	"testing"
)

func TestAllGlyphsParse(t *testing.T) {
	for c, d := range glyphs {
		polys := parseGlyph(d, 0, 0, 0.05)
		if len(polys) == 0 {
			t.Errorf("%q: нет ни одной линии", c)
		}
		for _, pl := range polys {
			if len(pl) < 2 {
				t.Errorf("%q: линия из %d точек", c, len(pl))
			}
		}
	}
}

// Связные буквы должны рисоваться одной линией без отрыва.
func TestConnectedLettersAreOneStroke(t *testing.T) {
	r := Rect{0, 0, 300, 300}
	for _, c := range "ABCDEFGHIJKLMNOPRSTUVWXYZАБВГДЕЖЗИКЛМНОПРСТУФХЦЧШЩЪЬЭЮЯ0123456789+#*" {
		st := buildText(string(c), r, 5, 0.5, true)
		if len(st) != 1 {
			t.Errorf("%q: %d линий, ожидалась 1", c, len(st))
		}
	}
	// Несвязанные части остаются отдельными: точки Ё, точка «!», вторая палка Ы.
	for c, want := range map[rune]int{'Ё': 3, '!': 2, 'Ы': 2, ':': 2} {
		if st := buildText(string(c), r, 5, 0.5, true); len(st) != want {
			t.Errorf("%q: %d линий, ожидалось %d", c, len(st), want)
		}
	}
}

func distToPath(p Pt, path []Pt) float64 {
	best := math.Inf(1)
	for i := 0; i+1 < len(path); i++ {
		q, _ := project(p, path[i], path[i+1])
		best = math.Min(best, dist(p, q))
	}
	return best
}

// Склеенный путь проходит через все исходные линии буквы (ничего не потеряно).
func TestMergedPathCoversGlyph(t *testing.T) {
	r := Rect{0, 0, 400, 400}
	for _, c := range "HEAKRXYЖФЮЯ8B@" {
		orig := buildText(string(c), r, 5, 0.5, false)
		merged := buildText(string(c), r, 5, 0.5, true)
		for _, o := range orig {
			for _, p := range o.Pts {
				best := math.Inf(1)
				for _, m := range merged {
					best = math.Min(best, distToPath(p, m.Pts))
				}
				// допуск примыкания — 0.35 клетки сетки
				if best > 0.35*400/8 {
					t.Errorf("%q: точка %v не покрыта (%.1f px)", c, p, best)
				}
			}
		}
	}
}

func TestTextFitsMinimap(t *testing.T) {
	r := Rect{8, 800, 275, 275}
	for _, s := range []string{"gg", "ПРИВЕТ КАК ДЕЛА", "мид не идти, варды на руне!", "1234567890"} {
		for _, st := range buildText(s, r, 6, 0.75, true) {
			for _, p := range st.Pts {
				if p.X < float64(r.X)-0.5 || p.X > float64(r.X+r.W)+0.5 || p.Y < float64(r.Y)-0.5 || p.Y > float64(r.Y+r.H)+0.5 {
					t.Fatalf("%q: точка %v вне миникарты %v", s, p, r)
				}
			}
		}
	}
}

func TestAutoWrap(t *testing.T) {
	if got := autoWrap("ПРИВЕТ", 1); got != "ПРИВЕТ" {
		t.Errorf("одно слово переносить нельзя: %q", got)
	}
	got := autoWrap("мид не идти варды на руне", 1)
	if n := strings.Count(got, "\n") + 1; n < 2 {
		t.Errorf("длинная фраза на квадратной карте должна быть в несколько строк: %q", got)
	}
}

func TestMotionSpeeds(t *testing.T) {
	// по умолчанию — постоянный шаг за тик (6 px × 30 тиков = 180 px/с)
	c := Motion{TickHz: 30, MaxStepTick: 6, TolPx: 0.75, HoldTicks: 2}
	for _, v := range c.segSpeeds([]Pt{{0, 0}, {10, 0}, {20, 3}}, 0, 2) {
		if v != 180 {
			t.Errorf("постоянный режим: %.0f px/с, ожидалось 180", v)
		}
	}
	// adaptive_speed: прямые быстро, дуги по кривизне
	m := Motion{TickHz: 30, MaxStepTick: 30, TolPx: 0.75, HoldTicks: 2, Adaptive: true}
	line := []Pt{{0, 0}, {100, 0}}
	if v := m.segSpeeds(line, 0, 1); v[0] != 900 {
		t.Errorf("прямая: %.0f px/с, ожидалось 900", v[0])
	}
	// дуга радиуса 20 px: шаг √(8·20·0.75) ≈ 11 px/тик ≈ 330 px/с
	var arc []Pt
	for i := 0; i <= 40; i++ {
		a := math.Pi * float64(i) / 40
		arc = append(arc, Pt{20 * math.Cos(a), 20 * math.Sin(a)})
	}
	v := m.segSpeeds(arc, 0, len(arc)-1)
	if v[10] < 250 || v[10] > 420 {
		t.Errorf("дуга r=20: %.0f px/с, ожидалось ≈330", v[10])
	}
	if e := m.Estimate(buildText("GG", Rect{0, 0, 275, 275}, 6, 0.75, true)); e <= 0 || e > 10 {
		t.Errorf("оценка времени %.2f с", e)
	}
}
