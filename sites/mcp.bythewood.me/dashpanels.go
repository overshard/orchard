package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// dashPanels writes the panels the briefs only talk about, the numbers behind
// the markets, the story lists, the weather and the media, so a "how are
// things" question doesn't need the page open.
func dashPanels(b *strings.Builder, body string, want func(string) bool) error {
	var st struct {
		Market struct {
			Cards []struct {
				Label, Price, Change, Percent string
				Unavailable                   bool
			} `json:"cards"`
			Phase    string `json:"phase"`
			Drawdown string `json:"drawdown"`
			Stale    bool   `json:"stale"`
		} `json:"market"`
		Signal struct {
			Conditions []struct {
				Label, Value, Note string
				Known              bool
			} `json:"conditions"`
		} `json:"signal"`
		Rates struct {
			Rows []struct {
				Label, Yield, Change string
				Unavailable          bool
			} `json:"rows"`
			Shape string `json:"shape"`
			Curve string `json:"curve"`
		} `json:"rates"`
		Sectors []struct {
			Label, Percent string
			Benchmark      bool
			Unavailable    bool
		} `json:"sectors"`
		Earnings struct {
			Reported, Upcoming []struct {
				Symbol, Name, Day, When, Est, Verdict, Actual, Forecast, Move, Note string
			}
		} `json:"earnings"`
		HN       []dashStory `json:"hn"`
		Lobsters []dashStory `json:"lobsters"`
		HNPulse  dashPulse   `json:"hn_pulse"`
		LobPulse dashPulse   `json:"lobsters_pulse"`
		Weather  struct {
			Place, Temperature, Feels, High, Low, Rain, Condition, Wind string
			Sunrise, Sunset, UV                                         string
			UVState                                                     string `json:"uv_state"`
			Unavailable                                                 bool
			Hours                                                       []struct {
				Label, Temp string
				Rain        int
			}
			Tomorrow struct {
				High, Low, Condition string
				Rain                 int
			}
		} `json:"weather"`
		Air struct {
			AQI         int    `json:"aqi"`
			AQIState    string `json:"aqi_state"`
			PM25        string `json:"pm25"`
			Known       bool   `json:"known"`
			Pollen      string `json:"pollen"`
			PollenState string `json:"pollen_state"`
			PollenKnown bool   `json:"pollen_known"`
		} `json:"air"`
		Alerts  []json.RawMessage `json:"alerts"`
		Outlook struct {
			Days []struct {
				Day, Date, Verdict, High, Low string
				Factors                       []struct{ Label, Value, Detail string }
			}
		} `json:"outlook"`
		OnAir struct {
			Live                                 bool
			Name, Platform, Title, Viewers, Game string
			Since                                string
			Broadcasts                           struct {
				Last struct{ Start, Ran, Title string }
				Next struct{ At, Kind, Title string }
			}
		} `json:"onair"`
		Steam []struct {
			Name, Price, Players, Verdict string
			Discount                      int
			Tags                          []string
		} `json:"steam"`
		Streaming []struct {
			Name, Kind, IMDB, Tomato, Provider string
			Year                               int
		} `json:"streaming"`
		Systems struct {
			Rows []struct {
				Label, State, Response string
				Requests               int
			} `json:"rows"`
		} `json:"systems"`
		Notices []struct {
			Kind, Title, Body string
		} `json:"notices"`
		NextBrief string `json:"next_brief"`
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		return fmt.Errorf("dash's state didn't parse: %v", err)
	}

	if want("markets") {
		m := st.Market
		fmt.Fprintf(b, "\n## Markets, %s", strings.ToLower(m.Phase))
		if m.Stale {
			b.WriteString(", stale")
		}
		b.WriteString("\n\n")
		for _, c := range m.Cards {
			if c.Unavailable {
				fmt.Fprintf(b, "- %s: unavailable\n", c.Label)
				continue
			}
			fmt.Fprintf(b, "- %s %s, %s (%s)\n", c.Label, c.Price, c.Percent, c.Change)
		}
		var cond []string
		for _, c := range st.Signal.Conditions {
			if c.Known {
				cond = append(cond, fmt.Sprintf("%s %s %s", c.Label, c.Value, strings.ToLower(c.Note)))
			}
		}
		if len(cond) > 0 {
			fmt.Fprintf(b, "- conditions: %s\n", strings.Join(cond, ", "))
		}
		var rates []string
		for _, r := range st.Rates.Rows {
			if !r.Unavailable {
				rates = append(rates, fmt.Sprintf("%s %s (%s)", r.Label, r.Yield, r.Change))
			}
		}
		if len(rates) > 0 {
			fmt.Fprintf(b, "- treasuries: %s, curve %s %s\n", strings.Join(rates, ", "), strings.ToLower(st.Rates.Shape), st.Rates.Curve)
		}
		var sec []string
		for _, s := range st.Sectors {
			if !s.Unavailable {
				sec = append(sec, s.Label+" "+s.Percent)
			}
		}
		if len(sec) > 0 {
			fmt.Fprintf(b, "- sectors, last session: %s\n", strings.Join(sec, ", "))
		}
		for _, e := range st.Earnings.Reported {
			fmt.Fprintf(b, "- earnings %s %s (%s): %s, %s vs %s", strings.ToLower(e.Day), e.Symbol, e.Name, e.Verdict, e.Actual, e.Forecast)
			if e.Move != "" {
				fmt.Fprintf(b, ", stock %s", e.Move)
			}
			if e.Note != "" {
				b.WriteString(", " + strings.ToLower(e.Note))
			}
			b.WriteString("\n")
		}
		for _, e := range st.Earnings.Upcoming {
			fmt.Fprintf(b, "- earnings due %s %s %s (%s)", strings.ToLower(e.Day), strings.ToLower(e.When), e.Symbol, e.Name)
			if e.Est != "" {
				fmt.Fprintf(b, ", est %s", e.Est)
			}
			b.WriteString("\n")
		}
	}

	if want("feeds") {
		stories(b, "Hacker News", st.HNPulse, st.HN)
		stories(b, "Lobsters", st.LobPulse, st.Lobsters)
	}

	if want("weather") {
		w := st.Weather
		if w.Unavailable {
			b.WriteString("\n## Weather\n\nunavailable\n")
		} else {
			fmt.Fprintf(b, "\n## Weather, %s\n\n", w.Place)
			fmt.Fprintf(b, "- now %s°F, feels %s, %s, wind %s, high %s low %s, rain %s\n", w.Temperature, w.Feels, strings.ToLower(w.Condition), w.Wind, w.High, w.Low, w.Rain)
			fmt.Fprintf(b, "- sunrise %s, sunset %s, UV %s %s\n", w.Sunrise, w.Sunset, w.UV, strings.ToLower(w.UVState))
			var hrs []string
			for _, h := range w.Hours {
				hrs = append(hrs, fmt.Sprintf("%s %s° %d%%", h.Label, h.Temp, h.Rain))
			}
			if len(hrs) > 0 {
				fmt.Fprintf(b, "- hours: %s\n", strings.Join(hrs, ", "))
			}
			t := w.Tomorrow
			if t.High != "" {
				fmt.Fprintf(b, "- tomorrow %s, high %s low %s, rain %d%%\n", strings.ToLower(t.Condition), t.High, t.Low, t.Rain)
			}
		}
		if a := st.Air; a.Known {
			fmt.Fprintf(b, "- air: AQI %d %s, PM2.5 %s", a.AQI, strings.ToLower(a.AQIState), a.PM25)
			if a.PollenKnown {
				fmt.Fprintf(b, ", pollen %s %s", strings.ToLower(a.Pollen), strings.ToLower(a.PollenState))
			}
			b.WriteString("\n")
		}
		for _, a := range st.Alerts {
			fmt.Fprintf(b, "- alert: %s\n", a)
		}
		for _, d := range st.Outlook.Days {
			var f []string
			for _, x := range d.Factors {
				f = append(f, fmt.Sprintf("%s %s %s", strings.ToLower(x.Label), strings.ToLower(x.Value), x.Detail))
			}
			fmt.Fprintf(b, "- outdoors %s %s: %s, %s/%s, %s\n", d.Day, d.Date, strings.ToLower(d.Verdict), d.High, d.Low, strings.Join(f, ", "))
		}
	}

	if want("media") {
		b.WriteString("\n## Media\n\n")
		o := st.OnAir
		if o.Live {
			fmt.Fprintf(b, "- on air: %s live on %s since %s, %s viewers, %s: %s\n", o.Name, o.Platform, o.Since, o.Viewers, o.Game, o.Title)
		} else {
			l, n := o.Broadcasts.Last, o.Broadcasts.Next
			fmt.Fprintf(b, "- on air: not live, last %s for %s (%s)", l.Start, l.Ran, l.Title)
			if n.At != "" {
				fmt.Fprintf(b, ", next %s %s", n.At, n.Kind)
			}
			b.WriteString("\n")
		}
		for _, g := range st.Steam {
			fmt.Fprintf(b, "- steam: %s, %s", g.Name, g.Price)
			if g.Discount > 0 {
				fmt.Fprintf(b, " (-%d%%)", g.Discount)
			}
			fmt.Fprintf(b, ", %s players, %s", g.Players, strings.ToLower(strings.Join(g.Tags, " ")))
			if g.Verdict != "" {
				b.WriteString(", " + strings.ToLower(g.Verdict))
			}
			b.WriteString("\n")
		}
		for _, s := range st.Streaming {
			fmt.Fprintf(b, "- streaming: %s (%s %d) on %s, IMDb %s, RT %s\n", s.Name, strings.ToLower(s.Kind), s.Year, strings.ToLower(s.Provider), s.IMDB, s.Tomato)
		}
	}

	if want("systems") {
		var rows []string
		for _, r := range st.Systems.Rows {
			rows = append(rows, fmt.Sprintf("%s %s %s %d req", r.Label, r.State, r.Response, r.Requests))
		}
		if len(rows) > 0 {
			fmt.Fprintf(b, "\n## Every system\n\n%s\n", strings.Join(rows, ", "))
		}
		for _, n := range st.Notices {
			fmt.Fprintf(b, "- notice %s: %s, %s\n", n.Kind, n.Title, n.Body)
		}
		if st.NextBrief != "" {
			fmt.Fprintf(b, "- next brief %s\n", strings.ToLower(st.NextBrief))
		}
	}
	return nil
}

type dashStory struct {
	Title, Host, Comments, Age string
	Points, Count              int
	Read                       string
}

type dashPulse struct {
	Label, Text string
}

func stories(b *strings.Builder, name string, p dashPulse, list []dashStory) {
	if len(list) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## %s", name)
	if p.Label != "" {
		fmt.Fprintf(b, ", %s", strings.ToLower(p.Label))
	}
	if p.Text != "" {
		fmt.Fprintf(b, ", %s", p.Text)
	}
	b.WriteString("\n\n")
	for i, s := range list {
		fmt.Fprintf(b, "%d. %s (%s), %d points, %d comments, %s, %s", i+1, s.Title, s.Host, s.Points, s.Count, s.Age, s.Comments)
		if s.Read != "" {
			b.WriteString(". " + s.Read)
		}
		b.WriteString("\n")
	}
}
