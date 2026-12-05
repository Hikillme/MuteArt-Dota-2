package main

// Склейка штрихов одной буквы в непрерывный путь: на развилке курсор возвращается
// по уже нарисованной линии и оттуда дорисовывает следующую ветку — кнопка мыши
// не отпускается. Части буквы, которые физически не соединены (точки Ё, «!»),
// остаются отдельными штрихами.

import (
	"math"
	"sort"
)

type Rect struct{ X, Y, W, H int }

func dist(a, b Pt) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func project(p, a, b Pt) (Pt, float64) {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 1e-12 {
		t = ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / l2
	}
	t = math.Max(0, math.Min(1, t))
	return Pt{a.X + dx*t, a.Y + dy*t}, t
}

func intersect(a, b, c, d Pt) (ta, tc float64, ok bool) {
	rx, ry, sx, sy := b.X-a.X, b.Y-a.Y, d.X-c.X, d.Y-c.Y
	den := rx*sy - ry*sx
	if math.Abs(den) < 1e-9 {
		return 0, 0, false
	}
	qx, qy := c.X-a.X, c.Y-a.Y
	ta = (qx*sy - qy*sx) / den
	tc = (qx*ry - qy*rx) / den
	return ta, tc, ta >= 0 && ta <= 1 && tc >= 0 && tc <= 1
}

type cut struct {
	seg int
	t   float64
}

type edge struct {
	p    []Pt
	a, b int
	used bool
	len  float64
}

// mergeGroups склеивает штрихи каждой буквы (одинаковый Group) в непрерывные пути.
func mergeGroups(strokes []Stroke, tol float64) []Stroke {
	var res []Stroke
	for i := 0; i < len(strokes); {
		g := strokes[i].Group
		j := i
		var polys [][]Pt
		for j < len(strokes) && (j == i || (g >= 0 && strokes[j].Group == g)) {
			polys = append(polys, strokes[j].Pts)
			j++
		}
		for _, p := range mergePolys(polys, tol) {
			res = append(res, Stroke{Pts: p, Group: g})
		}
		i = j
	}
	return res
}

func mergePolys(input [][]Pt, tol float64) [][]Pt {
	m := len(input)
	P := make([][]Pt, m)
	cuts := make([][]cut, m)
	for i, q := range input {
		P[i] = append([]Pt(nil), q...)
	}

	// 1. Конец штриха рядом с другим штрихом — примыкание (перекладина Н, ножка R):
	//    подтягиваем конец точно на линию и режем ту линию в этом месте.
	for a := 0; a < m; a++ {
		if len(P[a]) < 2 {
			continue
		}
		for _, ei := range []int{0, len(P[a]) - 1} {
			e := P[a][ei]
			best, bb, bs, bt, bq := tol, -1, 0, 0.0, e
			for b := 0; b < m; b++ {
				if b == a {
					continue
				}
				for k := 0; k+1 < len(P[b]); k++ {
					q, t := project(e, P[b][k], P[b][k+1])
					if d := dist(e, q); d < best {
						best, bb, bs, bt, bq = d, b, k, t, q
					}
				}
			}
			if bb >= 0 {
				P[a][ei] = bq
				cuts[bb] = append(cuts[bb], cut{bs, bt})
			}
		}
	}

	// 2. Пересечения штрихов (X, Ж, Ф, +): режем оба в точке пересечения.
	for a := 0; a < m; a++ {
		for b := a + 1; b < m; b++ {
			for k := 0; k+1 < len(P[a]); k++ {
				for l := 0; l+1 < len(P[b]); l++ {
					if ta, tb, ok := intersect(P[a][k], P[a][k+1], P[b][l], P[b][l+1]); ok {
						cuts[a] = append(cuts[a], cut{k, ta})
						cuts[b] = append(cuts[b], cut{l, tb})
					}
				}
			}
		}
	}

	// 3. Граф: узлы — концы и точки разреза, рёбра — куски линий между ними.
	var nodes []Pt
	var edges []*edge
	eps := math.Max(0.5, tol*0.5)
	node := func(p Pt) int {
		for i, n := range nodes {
			if dist(n, p) <= eps {
				return i
			}
		}
		nodes = append(nodes, p)
		return len(nodes) - 1
	}
	addEdge := func(pts []Pt) {
		if len(pts) < 2 {
			return
		}
		l := 0.0
		for i := 1; i < len(pts); i++ {
			l += dist(pts[i-1], pts[i])
		}
		a, b := node(pts[0]), node(pts[len(pts)-1])
		if a == b && l < 2*eps {
			return
		}
		pts[0], pts[len(pts)-1] = nodes[a], nodes[b]
		edges = append(edges, &edge{p: pts, a: a, b: b, len: l})
	}
	for a := 0; a < m; a++ {
		p := P[a]
		if len(p) < 2 {
			continue
		}
		cs := cuts[a]
		sort.Slice(cs, func(i, j int) bool {
			if cs[i].seg != cs[j].seg {
				return cs[i].seg < cs[j].seg
			}
			return cs[i].t < cs[j].t
		})
		cur := []Pt{p[0]}
		ci := 0
		for k := 0; k+1 < len(p); k++ {
			for ci < len(cs) && cs[ci].seg == k {
				t := cs[ci].t
				ci++
				q := Pt{p[k].X + (p[k+1].X-p[k].X)*t, p[k].Y + (p[k+1].Y-p[k].Y)*t}
				if dist(cur[len(cur)-1], q) < 1e-3 {
					// разрез ровно в вершине — всё равно делим линию в этой точке
					if len(cur) >= 2 {
						addEdge(cur)
						cur = []Pt{q}
					}
					continue
				}
				cur = append(cur, q)
				addEdge(cur)
				cur = []Pt{q}
			}
			if dist(cur[len(cur)-1], p[k+1]) >= 1e-3 {
				cur = append(cur, p[k+1])
			}
		}
		addEdge(cur)
	}

	// 4. Обход каждой связной части одним путём.
	adj := make([][]int, len(nodes))
	for i, e := range edges {
		adj[e.a] = append(adj[e.a], i)
		if e.b != e.a {
			adj[e.b] = append(adj[e.b], i)
		}
	}
	degree := func(n, except int) int {
		d := 0
		for _, e := range adj[n] {
			if e == except || edges[e].used {
				continue
			}
			if edges[e].a == edges[e].b {
				d += 2
			} else {
				d++
			}
		}
		return d
	}
	other := func(e *edge, n int) int {
		if e.a == n {
			return e.b
		}
		return e.a
	}
	var result [][]Pt
	for {
		first := -1
		for i, e := range edges {
			if !e.used {
				first = i
				break
			}
		}
		if first < 0 {
			break
		}
		// Узлы связной части.
		var comp []int
		seen := map[int]bool{edges[first].a: true}
		stack := []int{edges[first].a}
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			comp = append(comp, n)
			for _, e := range adj[n] {
				if edges[e].used {
					continue
				}
				if f := other(edges[e], n); !seen[f] {
					seen[f] = true
					stack = append(stack, f)
				}
			}
		}
		// Старт: свободный конец (как начинают писать), левее-выше; иначе нечётный узел; иначе любой.
		start, bestRank, bestKey := comp[0], 1<<30, math.Inf(1)
		for _, n := range comp {
			d := degree(n, -1)
			if d == 0 {
				continue
			}
			rank := 2
			if d == 1 {
				rank = 0
			} else if d%2 == 1 {
				rank = 1
			}
			key := nodes[n].X + nodes[n].Y
			if rank < bestRank || (rank == bestRank && key < bestKey) {
				start, bestRank, bestKey = n, rank, key
			}
		}
		// Обход: тупиковые ветки сначала (короткие вперёд), длинная — последней,
		// чтобы её не пришлось проходить обратно.
		path := []Pt{nodes[start]}
		var back []Pt // возврат по линии — добавляется, только если дальше есть что рисовать
		type step struct{ e, from int }
		var st []step
		cur := start
		for {
			bestE, bestDead, bestLen := -1, false, math.Inf(1)
			for _, e := range adj[cur] {
				if edges[e].used {
					continue
				}
				far := other(edges[e], cur)
				dead := far != cur && degree(far, e) == 0
				if bestE < 0 || (dead && !bestDead) || (dead == bestDead && edges[e].len < bestLen) {
					bestE, bestDead, bestLen = e, dead, edges[e].len
				}
			}
			if bestE >= 0 {
				path = append(path, back...)
				back = back[:0]
				ed := edges[bestE]
				ed.used = true
				path = appendEdge(path, ed.p, ed.a == cur)
				st = append(st, step{bestE, cur})
				cur = other(ed, cur)
				continue
			}
			if len(st) == 0 {
				break
			}
			top := st[len(st)-1]
			st = st[:len(st)-1]
			ed := edges[top.e]
			if ed.a != ed.b {
				back = appendEdge(back, ed.p, ed.a != top.from)
			}
			cur = top.from
		}
		if len(path) >= 2 {
			result = append(result, path)
		}
	}
	return result
}

func appendEdge(dst, pts []Pt, forward bool) []Pt {
	if forward {
		return append(dst, pts[1:]...)
	}
	for i := len(pts) - 2; i >= 0; i-- {
		dst = append(dst, pts[i])
	}
	return dst
}
