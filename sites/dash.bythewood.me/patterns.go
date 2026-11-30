package main

import (
	"encoding/json"
	"math"
	"slices"
)

// Bar is one candle. Slot is its place in the session, five or fifteen minutes
// each from the session's start, so a gap in trading leaves a gap on the chart.
type Bar struct {
	T    int64
	Slot int
	O    float64
	H    float64
	L    float64
	C    float64
	V    float64
}

// MarshalJSON writes a bar as a plain array, since a session is a couple of
// hundred of them and the keys would be most of the payload.
func (b Bar) MarshalJSON() ([]byte, error) {
	return json.Marshal([]float64{float64(b.T), float64(b.Slot), b.O, b.H, b.L, b.C, math.Round(b.V)})
}

// Mark is one thing the rules saw. Bar is the candle it points at and At is the
// candle it could first be known on, which for a VWAP cross is a couple later.
type Mark struct {
	Type string
	Bar  int
	At   int

	// Whatever numbers the copy for this type needs.
	Gap   float64
	RV    float64
	Level float64
	From  int
}

// Patterns is what the rules found in a session.
type Patterns struct {
	Marks []Mark
	VWAP  []float64
	ORH   float64
	ORL   float64
}

func vwapOf(bars []Bar) []float64 {
	out := make([]float64, len(bars))
	var pv, vv float64
	for i, b := range bars {
		pv += (b.H + b.L + b.C) / 3 * b.V
		vv += b.V
		if vv > 0 {
			out[i] = pv / vv
		} else {
			out[i] = b.C
		}
	}
	return out
}

// relVol is a bar's volume against what a normal session does in that slot.
// Without a baseline it falls back to the bars before it, which reads the open
// and the close as heavy every day.
func relVol(bars []Bar, normal []float64, i int) float64 {
	if i < len(normal) && normal[i] > 0 {
		return bars[i].V / normal[i]
	}
	var back []float64
	for _, b := range bars[max(0, i-20):i] {
		back = append(back, b.V)
	}
	if m := mean(back); m > 0 {
		return bars[i].V / m
	}
	return 0
}

// detect only ever reads bars at or before the one it's on, so a mark turns up
// live at the same candle it would in a replay. orBars is zero for a market
// with no open worth the name.
func detect(bars []Bar, normal []float64, previous float64, orBars int) Patterns {
	p := Patterns{VWAP: vwapOf(bars)}
	if len(bars) == 0 {
		return p
	}
	last := map[string]int{}
	add := func(m Mark) {
		p.Marks = append(p.Marks, m)
		last[m.Type] = m.At
	}
	cooling := func(t string, i, n int) bool {
		at, ok := last[t]
		return ok && i-at < n
	}
	here := func(i int) bool {
		return slices.ContainsFunc(p.Marks, func(m Mark) bool { return m.At == i })
	}

	if previous > 0 {
		if gap := (bars[0].O - previous) / previous; math.Abs(gap) > 0.002 {
			t := "gapup"
			if gap < 0 {
				t = "gapdown"
			}
			add(Mark{Type: t, At: 0, Gap: gap})
		}
	}

	start := orBars
	if orBars > 0 && len(bars) > orBars {
		p.ORH, p.ORL = bars[0].H, bars[0].L
		for _, b := range bars[1:orBars] {
			p.ORH, p.ORL = math.Max(p.ORH, b.H), math.Min(p.ORL, b.L)
		}
	} else {
		start = 6
	}

	orDone := orBars == 0
	side, pending, pendingFrom := 0, -1, 0
	for i := 1; i < len(bars); i++ {
		b, prev := bars[i], bars[i-1]
		lo10 := max(0, i-10)
		var bodies, ranges []float64
		for _, x := range bars[lo10:i] {
			bodies = append(bodies, math.Abs(x.C-x.O))
			ranges = append(ranges, x.H-x.L)
		}
		avgBody, avgRange := mean(bodies), mean(ranges)
		body, rng := math.Abs(b.C-b.O), b.H-b.L
		upper, lower := b.H-math.Max(b.O, b.C), math.Min(b.O, b.C)-b.L
		hi12, lo12 := math.Inf(-1), math.Inf(1)
		for _, x := range bars[max(0, i-12):i] {
			hi12, lo12 = math.Max(hi12, x.H), math.Min(lo12, x.L)
		}
		rv := relVol(bars, normal, i)

		if !orDone && i >= orBars && i < orBars*4 {
			switch {
			case b.C > p.ORH && rv > 1.5:
				add(Mark{Type: "orbup", Bar: i, At: i, RV: rv, Level: p.ORH})
				orDone = true
			case b.C < p.ORL && rv > 1.5:
				add(Mark{Type: "orbdown", Bar: i, At: i, RV: rv, Level: p.ORL})
				orDone = true
			}
		}
		if i >= start && rng > 0.8*avgRange {
			if upper >= 2*body && upper >= 0.55*rng && lower <= 0.2*rng && b.H >= hi12 && !cooling("star", i, 8) {
				add(Mark{Type: "star", Bar: i, At: i, Level: b.H})
			}
			if lower >= 2*body && lower >= 0.55*rng && upper <= 0.2*rng && b.L <= lo12 && !cooling("hammer", i, 8) {
				add(Mark{Type: "hammer", Bar: i, At: i, Level: b.L})
			}
		}
		if i >= start && rng > 0 && body <= 0.1*rng && rng >= avgRange && (b.H >= hi12 || b.L <= lo12) && !here(i) && !cooling("doji", i, 10) {
			add(Mark{Type: "doji", Bar: i, At: i})
		}
		// An engulfing only means something at the end of a move, so it has to
		// be at the edge of the last hour's range. In chop it fires every few bars.
		big := body >= 1.6*avgBody && avgBody > 0
		top, bottom := math.Max(prev.H, b.H) >= hi12, math.Min(prev.L, b.L) <= lo12
		if big && top && prev.C > prev.O && b.C < b.O && b.O >= prev.C && b.C < prev.O && !here(i) && !cooling("bearengulf", i, 8) {
			add(Mark{Type: "bearengulf", Bar: i, At: i})
		}
		if big && bottom && prev.C < prev.O && b.C > b.O && b.O <= prev.C && b.C > prev.O && !here(i) && !cooling("bullengulf", i, 8) {
			add(Mark{Type: "bullengulf", Bar: i, At: i})
		}

		// A close back across VWAP inside two candles is a whipsaw, and one
		// that holds for two is a real break. The dead band stops a close that
		// sits on the line from flipping every bar.
		if i >= start+3 {
			d := b.C - p.VWAP[i]
			now := side
			if math.Abs(d) >= 0.00006*b.C {
				now = 1
				if d < 0 {
					now = -1
				}
			}
			switch {
			case side == 0:
				side = now
			case now != side:
				if pending >= 0 && pendingFrom == now && i-pending <= 2 {
					add(Mark{Type: "whipsaw", Bar: pending, At: i, From: now})
					pending = -1
				} else {
					pending, pendingFrom = i, side
				}
				side = now
			case pending >= 0 && i-pending >= 2:
				t := "lost"
				if side > 0 {
					t = "reclaim"
				}
				add(Mark{Type: t, Bar: pending, At: i})
				pending = -1
			}
		}

		if rv > 2.2 && !here(i) && !cooling("vol", i, 10) {
			add(Mark{Type: "vol", Bar: i, At: i, RV: rv})
		}
	}
	slices.SortStableFunc(p.Marks, func(a, b Mark) int {
		if a.At != b.At {
			return a.At - b.At
		}
		return a.Bar - b.Bar
	})
	return p
}

// leans is which way each type points, for scoring what came after it. The
// rest describe the session and don't call a direction.
var leans = map[string]int{
	"orbup": 1, "hammer": 1, "bullengulf": 1, "reclaim": 1,
	"orbdown": -1, "star": -1, "bearengulf": -1, "lost": -1,
}

// followThrough is whether price went the way a mark leans over the next half
// hour, and false for ok when the session ended first.
func followThrough(bars []Bar, m Mark, ahead int) (hit, ok bool) {
	lean := leans[m.Type]
	end := m.At + ahead
	if lean == 0 || end >= len(bars) {
		return false, false
	}
	mv := bars[end].C - bars[m.At].C
	return mv*float64(lean) > 0, true
}

// aggregate folds five minute candles into wider ones on the same slots.
func aggregate(bars []Bar, n int) []Bar {
	if n <= 1 {
		return bars
	}
	var out []Bar
	for _, b := range bars {
		slot := b.Slot / n
		if k := len(out) - 1; k >= 0 && out[k].Slot == slot {
			o := &out[k]
			o.H, o.L, o.C, o.V = math.Max(o.H, b.H), math.Min(o.L, b.L), b.C, o.V+b.V
			continue
		}
		b.Slot = slot
		out = append(out, b)
	}
	return out
}
