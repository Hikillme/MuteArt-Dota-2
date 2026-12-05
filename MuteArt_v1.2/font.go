package main

// Однолинейный векторный шрифт: каждая буква — несколько простых линий и дуг (без контура).
// Сетка буквы: x 0..4, y 0 (верх) .. 8 (базовая линия). Штрихи разделяются '|', точки — пробелом.
// Дуга: aCX,CY,RX,RY,A0,A1 — эллипс с центром (CX,CY), углы в градусах
// (0 = вправо, 90 = вниз, 270 = вверх; ось Y направлена вниз), обход от A0 к A1.

import (
	"math"
	"strconv"
	"strings"
)

type Pt struct{ X, Y float64 }

const (
	glyphAdvance = 6.0  // шаг буквы по X (ширина 4 + промежуток 2)
	spaceAdvance = 5.0  // ширина пробела
	lineHeight   = 13.0 // шаг строки (высота буквы 8 + интервал)
)

var glyphs = map[rune]string{}

func def(chars string, d string) {
	for _, c := range chars {
		glyphs[c] = d
	}
}

func init() {
	const (
		O     = "a2,4,2,4,-90,270"
		C     = "a2,4,2,4,315,45"
		P     = "0,8 0,0 2,0 a2,2,2,2,-90,90 0,4"
		B     = "0,8 0,0 2.3,0 a2.3,2,1.6,2,-90,90 0,4|0,4 a2.2,6,1.8,2,-90,90 0,8"
		Three = "a2,2,1.8,2,200,450 a2,6,2,2,-90,150"
		Soft  = "0,0 0,8 a2,6,2,2,90,-90 0,4"
		I     = "0,0 0,8 4,0 4,8"
		Sh    = "0,0 0,8 4,8 4,0|2,0 2,8"
		Tail  = "|4,8 4.6,8 4.6,9.5"
	)
	// Латиница (+ совпадающие по виду кириллические)
	def("AА", "0,8 2,0 4,8|1,5 3,5")
	def("BВ", B)
	def("CС", C)
	def("D", "0,0 0,8 a1,4,3,4,90,-90 0,0")
	def("EЕ", "4,0 0,0 0,8 4,8|0,4 3,4")
	def("F", "4,0 0,0 0,8|0,4 3,4")
	def("G", "a2,4,2,4,325,35 4,4.8 2.2,4.8")
	def("HН", "0,0 0,8|4,0 4,8|0,4 4,4")
	def("I", "1,0 3,0|2,0 2,8|1,8 3,8")
	def("J", "4,0 4,6 a2,6,2,2,0,165")
	def("KК", "0,0 0,8|4,0 0,5|1,4 4,8")
	def("L", "0,0 0,8 4,8")
	def("MМ", "0,8 0,0 2,4 4,0 4,8")
	def("N", "0,8 0,0 4,8 4,0")
	def("OО", O)
	def("PР", P)
	def("Q", O+"|2.6,6 4,8.5")
	def("R", P+"|2,4 4,8")
	def("S", "a2,2,2,2,340,90 a2,6,2,2,-90,160")
	def("TТ", "0,0 4,0|2,0 2,8")
	def("U", "0,0 0,6 a2,6,2,2,180,0 4,0")
	def("V", "0,0 2,8 4,0")
	def("W", "0,0 1,8 2,4 3,8 4,0")
	def("XХ", "0,0 4,8|4,0 0,8")
	def("Y", "0,0 2,4 4,0|2,4 2,8")
	def("Z", "0,0 4,0 0,8 4,8")
	// Кириллица
	def("Б", "4,0 0,0 0,8 a2,6,2,2,90,-90 0,4")
	def("Г", "4,0 0,0 0,8")
	def("Д", "0,9.5 0,8 4,8 4,9.5|0.5,8 1.5,0 3.5,0 3.5,8")
	def("Ё", "4,0 0,0 0,8 4,8|0,4 3,4|1,-1.6 1,-1|3,-1.6 3,-1")
	def("Ж", "2,0 2,8|0,0 2,4 4,0|0,8 2,4 4,8")
	def("З", Three)
	def("И", I)
	def("Й", I+"|a2,-2.2,1,1,150,30")
	def("Л", "0,8 1,0 4,0 4,8")
	def("П", "0,8 0,0 4,0 4,8")
	def("У", "0,0 2,5|4,0 1,8")
	def("Ф", "2,0 2,8|a2,3,2,2,-90,270")
	def("Ц", "0,0 0,8 4,8 4,0"+Tail)
	def("Ч", "0,0 0,2 a2,2,2,2,180,90 4,4|4,0 4,8")
	def("Ш", Sh)
	def("Щ", Sh+Tail)
	def("Ъ", "0,0 1,0 1,8 a2.5,6,1.5,2,90,-90 1,4")
	def("Ы", "0,0 0,8 a1.2,6,1.3,2,90,-90 0,4|4,0 4,8")
	def("Ь", Soft)
	def("Э", "a2,4,2,4,225,495|1,4 4,4")
	def("Ю", "0,0 0,8|0,4 1.4,4|a2.7,4,1.3,4,-90,270")
	def("Я", "4,8 4,0 2,0 a2,2,2,2,-90,-270 4,4|1.6,4 0,8")
	// Цифры
	def("0", O+"|3.4,1.2 0.6,6.8")
	def("1", "1,2 2,0 2,8|1,8 3,8")
	def("2", "a2,2,2,2,200,380 0,8 4,8")
	def("3", Three)
	def("4", "3,8 3,0 0,6 4,6")
	def("5", "4,0 0.3,0 0,4 a2,5.8,2,2.2,-120,150")
	def("6", "a2,4,2,4,290,180 a2,5.8,2,2.2,180,540")
	def("7", "0,0 4,0 1,8")
	def("8", "a2,2,1.7,2,90,450 a2,6,2,2,-90,270")
	def("9", "a2,2.2,2,2.2,0,360 a2,4,2,4,0,110")
	// Знаки
	def(".", "2,7.5 2,8")
	def(",", "2,7 2,8 1,9")
	def("!", "2,0 2,5.5|2,7.5 2,8")
	def("?", "a2,2,2,2,200,400 2,4.3 2,5.5|2,7.5 2,8")
	def("-", "1,4 3,4")
	def("+", "0,4 4,4|2,2 2,6")
	def("=", "0,3 4,3|0,5 4,5")
	def(":", "2,2.5 2,3|2,7.5 2,8")
	def(";", "2,2.5 2,3|2,7 2,8 1,9")
	def("/", "0,8 4,0")
	def(`\`, "0,0 4,8")
	def("(", "a4,4,2.5,4.5,240,120")
	def(")", "a0,4,2.5,4.5,-60,60")
	def("'", "2,0 2,2")
	def(`"`, "1,0 1,2|3,0 3,2")
	def("*", "2,2 2,6|0.5,3 3.5,5|3.5,3 0.5,5")
	def("_", "0,8 4,8")
	def("<", "4,1 0,4 4,7")
	def(">", "0,1 4,4 0,7")
	def("#", "1,1 1,7|3,1 3,7|0,3 4,3|0,5 4,5")
	def("%", "0,8 4,0|a0.8,1,0.7,1,0,360|a3.2,7,0.7,1,0,360")
	def("@", "a2,4,0.9,1.3,0,360|2.9,2.7 2.9,5.4 a2,4,2,4,20,-290")
}

func num(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func addPt(pl []Pt, x, y float64) []Pt {
	if n := len(pl); n > 0 && math.Abs(pl[n-1].X-x) < 1e-4 && math.Abs(pl[n-1].Y-y) < 1e-4 {
		return pl
	}
	return append(pl, Pt{x, y})
}

// parseGlyph разбирает описание буквы в ломаные; flat — допустимое отклонение
// ломаной от дуги в единицах сетки.
func parseGlyph(d string, ox, oy, flat float64) [][]Pt {
	var res [][]Pt
	for _, part := range strings.Split(d, "|") {
		var pl []Pt
		for _, tok := range strings.Fields(part) {
			if tok[0] == 'a' {
				v := strings.Split(tok[1:], ",")
				cx, cy, rx, ry := num(v[0]), num(v[1]), num(v[2]), num(v[3])
				a0, a1 := num(v[4])*math.Pi/180, num(v[5])*math.Pi/180
				span := a1 - a0
				r := math.Max(rx, ry)
				step := 2 * math.Acos(math.Max(-1, 1-flat/r))
				if math.IsNaN(step) || step < 1e-3 {
					step = 1e-3
				}
				n := int(math.Ceil(math.Abs(span) / step))
				if m := int(math.Ceil(math.Abs(span) / (math.Pi / 4))); m > n {
					n = m // не грубее восьмиугольника
				}
				if n < 1 {
					n = 1
				}
				if n > 4000 {
					n = 4000
				}
				for i := 0; i <= n; i++ {
					a := a0 + span*float64(i)/float64(n)
					pl = addPt(pl, ox+cx+rx*math.Cos(a), oy+cy+ry*math.Sin(a))
				}
			} else {
				xy := strings.Split(tok, ",")
				pl = addPt(pl, ox+num(xy[0]), oy+num(xy[1]))
			}
		}
		if len(pl) >= 2 {
			res = append(res, pl)
		}
	}
	return res
}

func lineWidth(line string) float64 {
	w := 0.0
	for _, c := range line {
		if c == ' ' {
			w += spaceAdvance
		} else {
			w += glyphAdvance
		}
	}
	return w
}

// layout — строки текста в ломаные (единицы сетки), строки выровнены по центру.
// groups[i] — номер буквы, к которой относится i-я ломаная.
func layout(text string, flat float64) (polys [][]Pt, groups []int) {
	letter := 0
	for li, line := range strings.Split(text, "\n") {
		line = strings.ToUpper(line)
		x, y := -lineWidth(line)/2, float64(li)*lineHeight
		for _, c := range line {
			if d, ok := glyphs[c]; ok && c != ' ' {
				g := parseGlyph(d, x, y, flat)
				polys = append(polys, g...)
				for range g {
					groups = append(groups, letter)
				}
				letter++
			}
			if c == ' ' {
				x += spaceAdvance
			} else {
				x += glyphAdvance
			}
		}
	}
	return
}

// autoWrap разбивает однострочное сообщение на строки так, чтобы текст на квадратной
// миникарте получился максимально крупным. aspect = ширина/высота области.
func autoWrap(text string, aspect float64) string {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "\n") {
		return text
	}
	words := strings.Fields(text)
	if len(words) <= 1 {
		return text
	}
	score := func(lines []string) float64 {
		maxW := 0.0
		for _, l := range lines {
			if w := lineWidth(l) - (glyphAdvance - 4); w > maxW {
				maxW = w
			}
		}
		h := float64(len(lines)-1)*lineHeight + 8
		return math.Min(aspect/maxW, 1/h)
	}
	best := []string{strings.Join(words, " ")}
	bestScore := score(best)
	total := lineWidth(strings.Join(words, " "))
	for k := 2; k <= len(words) && k <= 8; k++ {
		target := total / float64(k)
		var lines []string
		cur := ""
		for _, w := range words {
			cand := w
			if cur != "" {
				cand = cur + " " + w
			}
			if cur != "" && lineWidth(cand) > target && len(lines) < k-1 {
				lines = append(lines, cur)
				cur = w
			} else {
				cur = cand
			}
		}
		lines = append(lines, cur)
		if s := score(lines); s > bestScore*1.0001 {
			best, bestScore = lines, s
		}
	}
	return strings.Join(best, "\n")
}

// Stroke — одна линия, рисуемая без отрыва; Group — номер буквы.
type Stroke struct {
	Pts   []Pt
	Group int
}

// buildText строит штрихи текста, вписанного в область r с отступом marginPct (%).
// flatPx — точность дуг в пикселях; continuous — склеивать букву в одну линию.
func buildText(text string, r Rect, marginPct, flatPx float64, continuous bool) []Stroke {
	text = strings.TrimSpace(text)
	if text == "" || r.W < 2 || r.H < 2 {
		return nil
	}
	m := math.Max(0, math.Min(0.45, marginPct/100))
	aw, ah := float64(r.W)*(1-2*m), float64(r.H)*(1-2*m)
	text = autoWrap(text, aw/ah)

	fit := func(polys [][]Pt) (s, bcx, bcy float64) {
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, pl := range polys {
			for _, q := range pl {
				x0, y0 = math.Min(x0, q.X), math.Min(y0, q.Y)
				x1, y1 = math.Max(x1, q.X), math.Max(y1, q.Y)
			}
		}
		bw, bh := math.Max(1e-3, x1-x0), math.Max(1e-3, y1-y0)
		return math.Max(1e-4, math.Min(aw/bw, ah/bh)), (x0 + x1) / 2, (y0 + y1) / 2
	}
	// 1-й проход — масштаб, 2-й — дуги с точностью flatPx в пикселях экрана.
	polys, _ := layout(text, 0.05)
	if len(polys) == 0 {
		return nil
	}
	s, _, _ := fit(polys)
	polys, groups := layout(text, math.Max(0.02, flatPx)/s)
	s, bcx, bcy := fit(polys)
	cx, cy := float64(r.X)+float64(r.W)/2, float64(r.Y)+float64(r.H)/2

	out := make([]Stroke, 0, len(polys))
	for i, pl := range polys {
		st := Stroke{Group: groups[i]}
		for _, q := range pl {
			st.Pts = append(st.Pts, Pt{cx + (q.X-bcx)*s, cy + (q.Y-bcy)*s})
		}
		out = append(out, st)
	}
	if continuous {
		// Допуск примыкания — 0.35 клетки сетки (буква 4×8 клеток).
		out = mergeGroups(out, math.Max(1.5, 0.35*s))
	}
	return out
}
