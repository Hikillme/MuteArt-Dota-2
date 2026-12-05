package main

// Расчёт движения под тикрейт игры. Dota 2 берёт позицию курсора раз в тик (сервер — 30 тиков/с)
// и соединяет взятые точки прямыми. Поэтому:
//   - по умолчанию курсор идёт с постоянным шагом за тик (6 px при 30 тиках — проверено в игре);
//   - режим adaptive_speed: на прямых шаг максимальный, на дуге радиуса r хорда длины L отходит
//     от дуги на L²/(8r), поэтому шаг за тик = √(8·r·допуск). Быстрее, но на больших текстах
//     игра может терять линии — поэтому выключен по умолчанию;
//   - на острых углах, нажатиях и отпусканиях нужно стоять не меньше «запаса» тиков,
//     иначе игра может этот момент не увидеть.

import "math"

type Motion struct {
	TickHz      float64 // тикрейт игры, Гц
	MaxStepTick float64 // макс. шаг курсора за тик на прямых, px
	TolPx       float64 // допустимое отклонение хорды от дуги, px
	HoldTicks   float64 // запас: сколько тиков стоять на углах/нажатиях
	Adaptive    bool    // ускорение на прямых (дуги — по кривизне); иначе постоянный шаг за тик
}

const maxEventStep = 2.0 // макс. сдвиг курсора за одно событие мыши, px (без «телепортов»)

func (m Motion) HoldMs() float64 { return 1000 / m.TickHz * m.HoldTicks }

func turnAngle(a, b, c Pt) float64 {
	ux, uy, vx, vy := b.X-a.X, b.Y-a.Y, c.X-b.X, c.Y-b.Y
	lu, lv := math.Hypot(ux, uy), math.Hypot(vx, vy)
	if lu < 1e-9 || lv < 1e-9 {
		return 0
	}
	return math.Acos(math.Max(-1, math.Min(1, (ux*vx+uy*vy)/(lu*lv))))
}

// isCorner — острый угол: направление меняется больше чем на 25°. На дугах не останавливаемся.
func isCorner(a, b, c Pt) bool { return turnAngle(a, b, c) > 25*math.Pi/180 }

// runs делит ломаную на участки между острыми углами: [i0, i1] включительно.
func runs(p []Pt) [][2]int {
	var r [][2]int
	start := 0
	for k := 1; k < len(p); k++ {
		if k == len(p)-1 || isCorner(p[k-1], p[k], p[k+1]) {
			r = append(r, [2]int{start, k})
			start = k
		}
	}
	return r
}

// segSpeeds — скорость (px/с) на каждом отрезке участка p[i0..i1].
func (m Motion) segSpeeds(p []Pt, i0, i1 int) []float64 {
	v := make([]float64, i1-i0)
	for k := range v {
		g := i0 + k
		l := dist(p[g], p[g+1])
		th := 0.0
		if g > i0 {
			th = math.Max(th, turnAngle(p[g-1], p[g], p[g+1]))
		}
		if g+1 < i1 {
			th = math.Max(th, turnAngle(p[g], p[g+1], p[g+2]))
		}
		step := m.MaxStepTick
		if !m.Adaptive {
			v[k] = step * m.TickHz
			continue
		}
		if th > 1e-4 {
			step = math.Sqrt(8 * (l / th) * math.Max(0.1, m.TolPx))
		}
		step = math.Max(maxEventStep, math.Min(m.MaxStepTick, step))
		v[k] = step * m.TickHz
	}
	return v
}

// Estimate — примерная длительность рисования, с.
func (m Motion) Estimate(strokes []Stroke) float64 {
	hold := m.HoldMs() / 1000
	sec := 2 * hold // Ctrl вниз/вверх
	for _, st := range strokes {
		sec += 4 * hold // встать на начало, нажать, дождаться конца, отпустить
		rs := runs(st.Pts)
		for i, r := range rs {
			v := m.segSpeeds(st.Pts, r[0], r[1])
			for j := range v {
				sec += dist(st.Pts[r[0]+j], st.Pts[r[0]+j+1]) / v[j]
			}
			if i < len(rs)-1 {
				sec += hold
			}
		}
	}
	return sec
}
