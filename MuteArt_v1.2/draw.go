//go:build windows

package main

// Рисование на миникарте: Ctrl зажат на весь текст, каждая линия — нажатие кнопки мыши,
// плавное ведение курсора (шаг ≤ 2 px за событие) со скоростью под тикрейт, остановки на углах.
// Рисование прерывается по Esc и если Dota 2 теряет фокус.

import (
	"errors"
	"sync/atomic"
	"time"
)

var (
	errAborted  = errors.New("прервано (Esc)")
	errFocusOut = errors.New("Dota 2 не в фокусе")
)

type Drawer struct {
	Motion      Motion
	RightButton bool
	Abort       *atomic.Bool

	m     *mouse
	focus dotaFocus
	err   error
}

// ok — можно ли продолжать: нет Esc и Dota 2 в фокусе.
func (d *Drawer) ok() bool {
	if d.err != nil {
		return false
	}
	if d.Abort != nil && d.Abort.Load() {
		d.err = errAborted
		return false
	}
	if _, isDota := d.focus.Check(); !isDota {
		d.err = errFocusOut
		return false
	}
	return true
}

func (d *Drawer) wait(ms float64) {
	end := time.Now().Add(time.Duration(ms * float64(time.Millisecond)))
	for d.ok() {
		left := time.Until(end)
		if left <= 0 {
			return
		}
		if left > 5*time.Millisecond {
			left = 5 * time.Millisecond
		}
		time.Sleep(left)
	}
}

func (d *Drawer) Run(strokes []Stroke) error {
	d.m = newMouse()
	d.err = nil
	hold := d.Motion.HoldMs()
	down, ctrl := false, false
	defer func() {
		if down {
			d.m.Button(d.RightButton, false)
		}
		if ctrl {
			sendKey(vkControl, true)
		}
	}()
	if len(strokes) == 0 || !d.ok() {
		return d.err
	}

	first := strokes[0].Pts[0]
	d.m.Move(first.X, first.Y, true)
	d.wait(hold)
	sendKey(vkControl, false)
	ctrl = true
	d.wait(hold)

	for _, st := range strokes {
		if !d.ok() {
			return d.err
		}
		p := st.Pts
		if len(p) < 2 {
			continue
		}
		d.m.Move(p[0].X, p[0].Y, true)
		d.wait(hold)
		d.m.Button(d.RightButton, true)
		down = true
		d.wait(hold)

		rs := runs(p)
		for i, r := range rs {
			d.walk(p, r[0], r[1])
			if i < len(rs)-1 {
				d.wait(hold) // остановка на углу
			}
			if d.err != nil {
				return d.err
			}
		}

		d.wait(hold)
		d.m.Button(d.RightButton, false)
		down = false
		d.wait(hold)
	}
	if d.err != nil {
		return d.err
	}
	sendKey(vkControl, true)
	ctrl = false
	return nil
}

// walk ведёт курсор вдоль p[i0..i1] со скоростью по отрезкам; события отправляются
// с шагом не больше maxEventStep и через каждую вершину.
func (d *Drawer) walk(p []Pt, i0, i1 int) {
	v := d.Motion.segSpeeds(p, i0, i1)
	n := i1 - i0 + 1
	cum := make([]float64, n)
	tim := make([]float64, n)
	for k := 1; k < n; k++ {
		l := dist(p[i0+k-1], p[i0+k])
		cum[k] = cum[k-1] + l
		tim[k] = tim[k-1] + l/maxF(1, v[k-1])
	}
	total, totalT := cum[n-1], tim[n-1]
	start := time.Now()
	seg, tseg := 0, 0
	sent := 0.0
	for d.ok() {
		t := time.Since(start).Seconds()
		var dd float64
		if t >= totalT {
			dd = total
		} else {
			for tseg < n-2 && tim[tseg+1] <= t {
				tseg++
			}
			dd = minF(cum[tseg+1], cum[tseg]+(t-tim[tseg])*v[tseg])
		}
		for sent < dd-1e-9 {
			next := minF(dd, sent+maxEventStep)
			if next >= cum[seg+1] {
				next = cum[seg+1] // не перепрыгивать вершину
			}
			l := cum[seg+1] - cum[seg]
			f := 1.0
			if l > 1e-9 {
				f = (next - cum[seg]) / l
			}
			a, b := p[i0+seg], p[i0+seg+1]
			d.m.Move(a.X+(b.X-a.X)*f, a.Y+(b.Y-a.Y)*f, false)
			sent = next
			if sent >= cum[seg+1] && seg < n-2 {
				seg++
			}
		}
		if dd >= total {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if d.err == nil {
		d.m.Move(p[i1].X, p[i1].Y, false)
	}
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
