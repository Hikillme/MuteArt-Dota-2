//go:build windows

package main

// Область миникарты и настройки. Формат config.json совместим с MuteArt v1.1
// (map_coords сохраняется по F6/F7 и подхватывается из старой версии).

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

type MapCoords struct {
	TopLeft     [2]int `json:"top_left"`
	BottomRight [2]int `json:"bottom_right"`
	Screen      [2]int `json:"screen"`
}

// DrawConfig — настройки отрисовки v1.2 (раздел "draw" в config.json).
type DrawConfig struct {
	TickHz       float64 `json:"tick_hz"`        // тикрейт игры (сервер Dota 2 — 30)
	MaxStepTick  float64 `json:"step_per_tick"`  // шаг курсора за тик, px (в adaptive_speed — максимум на прямых)
	Adaptive     bool    `json:"adaptive_speed"` // ускорение на прямых (экспериментально)
	HoldTicks    float64 `json:"hold_ticks"`     // запас на углах/нажатиях, тиков
	TolPx        float64 `json:"curve_tol_px"`   // точность дуг, px
	MarginPct    float64 `json:"margin_pct"`     // отступ текста от краёв миникарты, %
	Continuous   bool    `json:"continuous"`     // буква одной линией (с возвратом по линии)
	RightButton  bool    `json:"right_button"`   // рисовать правой кнопкой мыши вместо левой
	StartDelayMs float64 `json:"start_delay_ms"` // пауза после Enter, пока закрывается чат
}

type Config struct {
	MapCoords *MapCoords  `json:"map_coords,omitempty"`
	Draw      *DrawConfig `json:"draw,omitempty"`
}

func defaultDrawConfig() DrawConfig {
	return DrawConfig{
		TickHz: 30, MaxStepTick: 6, HoldTicks: 2, TolPx: 0.75,
		MarginPct: 6, Continuous: true, RightButton: false, StartDelayMs: 150,
	}
}

func configPath() string {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	return filepath.Join(dir, "DotaMapWriter", "config.json")
}

func loadConfig() Config {
	var c Config
	if data, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	d := defaultDrawConfig()
	if c.Draw != nil {
		// Пустые/нулевые числа из файла заменяем значениями по умолчанию.
		if c.Draw.TickHz > 0 {
			d.TickHz = c.Draw.TickHz
		}
		if c.Draw.MaxStepTick > 0 {
			d.MaxStepTick = c.Draw.MaxStepTick
		}
		if c.Draw.HoldTicks > 0 {
			d.HoldTicks = c.Draw.HoldTicks
		}
		if c.Draw.TolPx > 0 {
			d.TolPx = c.Draw.TolPx
		}
		if c.Draw.MarginPct >= 0 {
			d.MarginPct = c.Draw.MarginPct
		}
		if c.Draw.StartDelayMs >= 0 {
			d.StartDelayMs = c.Draw.StartDelayMs
		}
		d.Adaptive = c.Draw.Adaptive
		d.Continuous = c.Draw.Continuous
		d.RightButton = c.Draw.RightButton
	}
	c.Draw = &d
	return c
}

func saveConfig(c Config) {
	p := configPath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	if data, err := json.MarshalIndent(c, "", "  "); err == nil {
		_ = os.WriteFile(p, data, 0644)
	}
}

// Миникарта в стандартном HUD Dota 2: левый нижний угол, сторона ≈ 25.5% высоты окна,
// отступ 8 px (те же пропорции, что в MuteArt v1.1).
const (
	mapSizeRatio = 0.255
	mapMargin    = 8
)

func minimapFromWindow(win Rect) Rect {
	size := int(math.Round(float64(win.H) * mapSizeRatio))
	if size < 120 {
		size = 120
	}
	return Rect{X: win.X + mapMargin, Y: win.Y + win.H - size - mapMargin, W: size, H: size}
}

// findMinimap: 1) калибровка F6/F7 для текущего разрешения; 2) по окну Dota 2
// (работает и в оконном режиме); 3) по основному экрану.
func findMinimap(c Config, dotaHwnd uintptr) (Rect, string) {
	sw, sh := getSystemMetrics(smCXScreen), getSystemMetrics(smCYScreen)
	if mc := c.MapCoords; mc != nil && mc.Screen == [2]int{sw, sh} &&
		mc.BottomRight[0] > mc.TopLeft[0] && mc.BottomRight[1] > mc.TopLeft[1] {
		return Rect{mc.TopLeft[0], mc.TopLeft[1], mc.BottomRight[0] - mc.TopLeft[0], mc.BottomRight[1] - mc.TopLeft[1]}, "калибровка F6/F7"
	}
	if dotaHwnd != 0 {
		if win, ok := clientRectOnScreen(dotaHwnd); ok {
			return minimapFromWindow(win), "по окну Dota 2"
		}
	}
	return minimapFromWindow(Rect{0, 0, sw, sh}), "по размеру экрана"
}

func (r Rect) String() string {
	return fmt.Sprintf("[%d %d] -> [%d %d] (%dx%d)", r.X, r.Y, r.X+r.W, r.Y+r.H, r.W, r.H)
}
