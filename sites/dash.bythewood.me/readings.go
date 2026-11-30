package main

import (
	"fmt"
	"math"
	"time"
)

// Reading is a mark written out for the sheet. The copy is fixed per type with
// the session's own numbers filled in, so nothing here can be made up.
type Reading struct {
	Type  string `json:"type"`
	Group string `json:"group"`
	Side  string `json:"side"`
	Bar   int    `json:"bar"`
	At    int    `json:"at"`
	Title string `json:"title"`
	Short string `json:"short"`
	What  string `json:"what"`
	Means string `json:"means"`
	Trust string `json:"trust"`
}

var markGroup = map[string]string{
	"star": "candles", "hammer": "candles", "doji": "candles", "bearengulf": "candles", "bullengulf": "candles",
}

func reading(m Mark, v CandleView, p Patterns) Reading {
	bars := v.Bars
	b := bars[m.Bar]
	price := func(x float64) string { return formatNumber(x, v.Decimals) }
	clock := func(i int) string { return time.Unix(bars[i].T, 0).In(easternTime()).Format("3:04") }
	mins := func(n int) string { return fmt.Sprintf("%d minutes", n*v.Step) }

	r := Reading{Type: m.Type, Group: "levels", Bar: m.Bar, At: m.At}
	if g, ok := markGroup[m.Type]; ok {
		r.Group = g
	}
	switch leans[m.Type] {
	case 1:
		r.Side = "bull"
	case -1:
		r.Side = "bear"
	default:
		r.Side = "info"
	}

	switch m.Type {
	case "gapup", "gapdown":
		dir, way := "above", "up"
		if m.Gap < 0 {
			dir, way = "below", "down"
		}
		r.Title = "Gap " + way
		r.Short = fmt.Sprintf("Opened %.2f%% %s the last close.", math.Abs(m.Gap*100), dir)
		r.What = fmt.Sprintf("The last session closed at %s and the first trade today was %s, so there's an empty space on the chart between the two. Something overnight moved the price before the market opened, futures, news or earnings.", price(v.Previous), price(b.O))
		r.Means = fmt.Sprintf("The overnight mood was %s. Gaps often get filled later, meaning price drifts back to the last close, and the first hour usually says whether this one holds.", map[string]string{"up": "good", "down": "bad"}[way])
		r.Trust = "Context more than signal. A gap this size on an index is common and says more about the overnight mood than about the day."

	case "orbup", "orbdown":
		edge, dir := "high", "above"
		r.Title = "Opening range breakout"
		if m.Type == "orbdown" {
			edge, dir = "low", "below"
			r.Title = "Opening range breakdown"
		}
		r.Short = fmt.Sprintf("Closed %s the first 30 minutes' %s on %.1f× normal volume.", dir, edge, m.RV)
		r.What = fmt.Sprintf("The first 30 minutes set a high of %s and a low of %s while everyone reacts to the open. This candle closed at %s, %s that %s, on %.1f times the volume a normal day does at %s.", price(p.ORH), price(p.ORL), price(b.C), dir, edge, m.RV, clock(m.Bar))
		r.Means = fmt.Sprintf("Traders read it as the side that won the open. The edges of the opening range often act as a floor or a ceiling for the rest of the day, so watch whether %s holds if price comes back to it.", price(m.Level))
		r.Trust = "Better on heavy volume like this. A breakout on thin volume fails a lot, and a close back inside the range is the tell that it's failing."

	case "star":
		r.Title = "Shooting star"
		r.Short = fmt.Sprintf("Hit a new high of %s and got pushed back down to where it opened.", price(m.Level))
		r.What = fmt.Sprintf("Small body at the bottom of the candle and a long wick on top. Buyers pushed to %s, the highest in the last hour, and sellers shoved it back down before the candle closed.", price(m.Level))
		r.Means = "Buyers are running out of steam at this level. It's a warning at a high and not a reversal by itself."
		r.Trust = "Weak alone. It matters when the next candle confirms it by closing lower."

	case "hammer":
		r.Title = "Hammer"
		r.Short = fmt.Sprintf("Dipped to %s, a new low for the last hour, and got bought right back.", price(m.Level))
		r.What = "Long wick underneath and a small body at the top. Sellers pushed to a fresh low and buyers stepped in hard enough to close it near the high."
		r.Means = "Sellers tried and couldn't hold it down, so this is a price buyers showed they care about. It's the mirror of a shooting star."
		r.Trust = "Like the star, it needs the next candle or two to close higher before it means much."

	case "doji":
		r.Title = "Doji"
		r.Short = "Opened and closed at almost the same price, at the edge of the last hour's range."
		r.What = "A doji is a candle with almost no body, a plus sign or a cross. Price moved around inside it but ended right where it started."
		r.Means = "Indecision. Neither side won the candle. At the end of a move it can mean the move is tiring, in the middle of chop it means very little."
		r.Trust = "Low on its own, it needs a move before it to mean anything."
		if len(v.Lunch) == 2 && b.Slot >= v.Lunch[0] && b.Slot < v.Lunch[1] {
			r.Trust = "Low. This one's in the lunch lull on light volume, which is about the least meaningful place for one."
		}

	case "bearengulf", "bullengulf":
		color, prior, who, what := "red", "green", "Sellers", "buyers did"
		r.Title = "Bearish engulfing"
		if m.Type == "bullengulf" {
			color, prior, who, what = "green", "red", "Buyers", "sellers did"
			r.Title = "Bullish engulfing"
		}
		r.Short = fmt.Sprintf("A %s body swallowed the %s candle before it.", color, prior)
		r.What = fmt.Sprintf("This candle opened at %s and closed at %s, so its body covers the whole body of the candle before it, which went the other way.", price(b.O), price(b.C))
		r.Means = fmt.Sprintf("%s took over in one candle and erased everything %s in the last one.", who, what)
		r.Trust = "One of the better candle patterns, and better again after a warning candle like a star or a hammer. In the middle of a range it's close to a coin flip."

	case "whipsaw":
		under, back := "under", "above"
		if m.From < 0 {
			under, back = "over", "below"
		}
		r.Side = "warn"
		r.Title = "Whipsaw"
		r.Short = fmt.Sprintf("Broke %s VWAP at %s, then snapped back %s.", under, clock(m.Bar), mins(m.At-m.Bar))
		r.What = fmt.Sprintf("Price closed %s VWAP at %s, which looks like the trend turning, then closed back %s it at %s. Anyone who acted on the break got caught on the wrong side, whipped one way and then the other.", under, price(b.C), back, price(bars[m.At].C))
		r.Means = "The market's undecided at this level and neither side has control. After a whipsaw the next break of the same level is less trustworthy and chop is likely."
		r.Trust = "It's a description more than a prediction. The useful read is to wait for something cleaner, like a break that holds."

	case "lost", "reclaim":
		r.Title, r.Short = "Lost VWAP", fmt.Sprintf("Closed under VWAP at %s and stayed there.", clock(m.Bar))
		r.What = fmt.Sprintf("VWAP is the average price of every trade in the session weighted by volume, roughly what the average buyer paid. Price closed below it at %s and the next candles stayed below, which is what makes this a real break and not a whipsaw.", price(b.C))
		r.Means = "Most of the session's buyers are underwater. Big funds measure their fills against VWAP, so it tends to act as a line in the sand for the intraday trend."
		if m.Type == "reclaim" {
			r.Title, r.Short = "Reclaimed VWAP", fmt.Sprintf("Got back above VWAP at %s and held it.", clock(m.Bar))
			r.What = fmt.Sprintf("VWAP is the average price of every trade in the session weighted by volume, roughly what the average buyer paid. Price closed back above it at %s and the next candles stayed above.", price(b.C))
			r.Means = "The average buyer in the session is back in the green and the intraday trend has turned back up."
		}
		r.Trust = fmt.Sprintf("Decent context, and it's confirmed %s after the cross, so it always shows up a little late. On a choppy day it flips a lot.", mins(m.At-m.Bar))

	case "vol":
		r.Title = "Volume spike"
		r.Short = fmt.Sprintf("%.1f× the volume this time of day usually does.", m.RV)
		r.What = fmt.Sprintf("The bars along the bottom are volume, how much traded in each candle. Volume is always heavy at the open and into the close, so this is measured against what a normal session does at %s, and this one did %.1f times that.", clock(m.Bar), m.RV)
		r.Means = "Something is happening that a lot of people care about. Volume confirms a move, so a big candle on big volume means more than the same candle on a quiet one."
		r.Trust = "It says how much conviction there was, not which way it goes next."
	}
	return r
}
