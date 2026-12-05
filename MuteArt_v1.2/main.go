//go:build windows

package main

// MuteArt v1.2 — текст из чата Dota 2 рисуется на миникарте.
// Ввод из чата и калибровка миникарты — из MuteArt v1.1 (by Hikillme);
// движок отрисовки v1.2: однолинейный шрифт с дугами, буква одной линией,
// скорость под тикрейт игры.

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

type app struct {
	cfg Config

	focus     dotaFocus
	wasDota   bool
	capturing bool
	buffer    string
	pendingTL *[2]int

	drawing atomic.Bool
	abort   atomic.Bool
}

func (a *app) motion() Motion {
	d := a.cfg.Draw
	return Motion{TickHz: d.TickHz, MaxStepTick: d.MaxStepTick, TolPx: d.TolPx, HoldTicks: d.HoldTicks, Adaptive: d.Adaptive}
}

func (a *app) draw(text string, hwnd uintptr) {
	defer a.drawing.Store(false)
	time.Sleep(time.Duration(a.cfg.Draw.StartDelayMs * float64(time.Millisecond)))

	r, src := findMinimap(a.cfg, hwnd)
	strokes := buildText(text, r, a.cfg.Draw.MarginPct, a.cfg.Draw.TolPx, a.cfg.Draw.Continuous)
	if len(strokes) == 0 {
		fmt.Print("\nНечего рисовать (символы не поддерживаются).\nБуфер: ")
		return
	}
	m := a.motion()
	fmt.Printf("\nРисую: %s\nМиникарта %v (%s) | линий: %d | ≈ %.1f с\n",
		strings.ReplaceAll(strings.ToUpper(text), "\n", " "), r, src, len(strokes), m.Estimate(strokes))

	a.abort.Store(false)
	d := Drawer{Motion: m, RightButton: a.cfg.Draw.RightButton, Abort: &a.abort}
	start := time.Now()
	if err := d.Run(strokes); err != nil {
		fmt.Printf("Остановлено: %v\n", err)
	} else {
		fmt.Printf("Готово за %.1f с.\n", time.Since(start).Seconds())
	}
	fmt.Print("\nБуфер: ")
}

func (a *app) showBuffer() {
	fmt.Printf("\r[ЧАТ] %s                                        ", a.buffer)
}

func (a *app) setMargin(delta float64) {
	m := a.cfg.Draw.MarginPct + delta
	if m < 0 {
		m = 0
	}
	if m > 40 {
		m = 40
	}
	a.cfg.Draw.MarginPct = m
	saveConfig(a.cfg)
	fmt.Printf("\n[РАЗМЕР] отступ от краёв миникарты: %.0f%%\n", m)
}

func (a *app) calibrateTopLeft() {
	x, y, ok := cursorPos()
	if !ok {
		return
	}
	a.pendingTL = &[2]int{x, y}
	fmt.Printf("\nF6: левый верхний угол миникарты = [%d %d]. Теперь правый нижний угол и F7.\n", x, y)
}

func (a *app) calibrateBottomRight() {
	x, y, ok := cursorPos()
	if !ok {
		return
	}
	if a.pendingTL == nil {
		fmt.Println("\nСначала наведите курсор на левый верхний угол и нажмите F6.")
		return
	}
	x1, y1 := a.pendingTL[0], a.pendingTL[1]
	if x-x1 < 100 || y-y1 < 100 {
		fmt.Println("\nОбласть слишком маленькая. Повторите F6/F7.")
		return
	}
	a.cfg.MapCoords = &MapCoords{
		TopLeft: [2]int{x1, y1}, BottomRight: [2]int{x, y},
		Screen: [2]int{getSystemMetrics(smCXScreen), getSystemMetrics(smCYScreen)},
	}
	a.pendingTL = nil
	saveConfig(a.cfg)
	fmt.Printf("\nКалибровка сохранена: [%d %d] -> [%d %d]\n", x1, y1, x, y)
}

func (a *app) resetCalibration() {
	a.cfg.MapCoords = nil
	a.pendingTL = nil
	saveConfig(a.cfg)
	r, src := findMinimap(a.cfg, a.focus.hwnd)
	fmt.Printf("\nКалибровка сброшена. Миникарта: %v (%s)\n", r, src)
}

// monitor опрашивает клавиатуру, только пока Dota 2 в фокусе.
// Enter — начать набор (как в чате игры), текст, Enter — нарисовать набранное.
func (a *app) monitor() {
	var textKeys []int
	for k := 0x41; k <= 0x5A; k++ {
		textKeys = append(textKeys, k)
	}
	for k := 0x30; k <= 0x39; k++ {
		textKeys = append(textKeys, k)
	}
	textKeys = append(textKeys, 0xBA, 0xBB, 0xBC, 0xBD, 0xBE, 0xBF, 0xC0, 0xDB, 0xDC, 0xDD, 0xDE, 0xE2)
	tracked := append([]int{vkEnter, vkBackspace, vkSpace, vkEscape, vkF2, vkF3, vkF4, vkF6, vkF7, vkF8}, textKeys...)
	prev := map[int]bool{}
	sync := func() {
		for _, k := range tracked {
			prev[k] = asyncKeyDown(k)
		}
	}
	pressed := func(k int) bool {
		d, p := keyPressed(k, prev[k])
		prev[k] = d
		return p
	}

	fmt.Print("Буфер: ")
	for {
		if asyncKeyDown(vkF9) {
			a.abort.Store(true)
			fmt.Println("\nВыход.")
			return
		}
		hwnd, isDota := a.focus.Check()
		if !isDota {
			if a.wasDota {
				a.buffer, a.capturing = "", false
				fmt.Print("\r[ПАУЗА] Dota 2 не в фокусе                              ")
			}
			a.wasDota = false
			sync()
			time.Sleep(25 * time.Millisecond)
			continue
		}
		if !a.wasDota {
			sync()
			fmt.Printf("\rБуфер: %s                                        ", a.buffer)
		}
		a.wasDota = true

		if pressed(vkEscape) {
			if a.drawing.Load() {
				a.abort.Store(true)
			} else {
				a.buffer, a.capturing = "", false
				fmt.Print("\rБуфер очищен.                                    ")
			}
		}
		if a.drawing.Load() {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if pressed(vkF2) {
			a.setMargin(+3) // текст меньше
		}
		if pressed(vkF3) {
			a.setMargin(-3) // текст крупнее
		}
		if pressed(vkF4) {
			a.cfg.Draw.MarginPct = defaultDrawConfig().MarginPct
			a.setMargin(0)
		}
		if pressed(vkF6) {
			a.calibrateTopLeft()
		}
		if pressed(vkF7) {
			a.calibrateBottomRight()
		}
		if pressed(vkF8) {
			a.resetCalibration()
		}
		if pressed(vkEnter) {
			if !a.capturing {
				a.capturing, a.buffer = true, ""
				fmt.Print("\r[ЧАТ]                                              ")
			} else {
				text := strings.TrimSpace(a.buffer)
				a.capturing, a.buffer = false, ""
				if text != "" {
					a.drawing.Store(true)
					go a.draw(text, hwnd)
				}
			}
		}
		if pressed(vkBackspace) && a.capturing {
			if r := []rune(a.buffer); len(r) > 0 {
				a.buffer = string(r[:len(r)-1])
			}
			a.showBuffer()
		}
		if pressed(vkSpace) && a.capturing {
			a.buffer += " "
			a.showBuffer()
		}
		for _, k := range textKeys {
			if pressed(k) && a.capturing {
				if ch := vkToChar(k, hwnd); ch != "" {
					a.buffer += ch
					a.showBuffer()
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
}

func main() {
	setConsoleUTF8()
	enableDPIAwareness()
	timeBeginPeriod1()
	defer timeEndPeriod1()

	a := &app{cfg: loadConfig()}
	d := a.cfg.Draw
	r, src := findMinimap(a.cfg, 0)

	fmt.Print(`
──────────────────────────────────────────────
              M U T E A R T   v1.2
        by Hikillme · vector engine v1.2
──────────────────────────────────────────────
`)
	fmt.Printf("Миникарта: %v (%s)\n", r, src)
	mode := "постоянный шаг"
	if d.Adaptive {
		mode = "ускорение на прямых"
	}
	fmt.Printf("Тикрейт %.0f Гц | шаг %.0f px/тик (%s) | запас %.1f тика | кнопка: %s\n",
		d.TickHz, d.MaxStepTick, mode, d.HoldTicks, map[bool]string{false: "левая", true: "правая"}[d.RightButton])
	fmt.Printf("Настройки: %s\n\n", configPath())
	fmt.Println("В игре: Enter — открыть чат, ввести текст, Enter — текст нарисуется на миникарте.")
	fmt.Println("Esc — очистить буфер / остановить рисование. Alt+Tab — пауза.")
	fmt.Println("F2 / F3 — текст меньше / крупнее, F4 — размер по умолчанию.")
	fmt.Println("F6 — левый верхний угол миникарты, F7 — правый нижний (сохранить), F8 — сбросить.")
	fmt.Println("F9 — выход.")
	fmt.Println()

	a.monitor()
}
