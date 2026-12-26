package view

import (
	"fmt"
	"html/template"
	"math"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// Charts are plain SVG rendered on the server. The browser only adds tooltips,
// which read data-tip; each chart also carries a table for screen readers.

const chartW, chartH, chartL, chartB = 720, 240, 56, 28

type scale struct{ top float64 }

// niceTop rounds the axis maximum up to 1, 2, 2.5 or 5 times a power of ten.
func niceTop(v int64) float64 {
	if v <= 0 {
		return 4
	}
	p := math.Pow10(int(math.Floor(math.Log10(float64(v)))))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*p >= float64(v) {
			return max(4, m*p)
		}
	}
	return float64(v)
}

// countTop is a multiple of four, so the axis of a count has no fractions.
func countTop(v int64) float64 {
	for p := int64(1); ; p *= 10 {
		for _, m := range []int64{4, 8, 12, 16, 20, 28, 40} {
			if m*p >= v {
				return float64(m * p)
			}
		}
	}
}

func axisTop(v int64, currency string) float64 {
	if currency == "" {
		return countTop(v)
	}
	return niceTop(v)
}

func (s scale) y(v int64) float64 {
	return 12 + (1-math.Max(0, float64(v))/s.top)*float64(chartH-chartB-12)
}

func (f *formatter) value(currency string, v int64) string {
	if currency == "" {
		return f.number(v)
	}
	return domain.FormatMoney(v, currency)
}

func (f *formatter) axis(b *strings.Builder, s scale, currency string) {
	for i := range 5 {
		v := int64(s.top * float64(i) / 4)
		y := s.y(v)
		label := f.short(v)
		if currency != "" {
			label = f.short(v / int64(math.Pow10(domain.Decimals(currency))))
		}
		fmt.Fprintf(b, `<line x1="%d" x2="%d" y1="%.1f" y2="%.1f" class="grid"/><text x="%d" y="%.1f" text-anchor="end">%s</text>`, chartL, chartW, y, y, chartL-8, y+4, label)
	}
}

func (f *formatter) labels(b *strings.Builder, points []repository.Point, x func(int) float64) {
	step := max(1, int(math.Ceil(float64(len(points))/8)))
	for i, p := range points {
		if i%step == 0 {
			class := ""
			if i/step%2 == 1 {
				class = ` class="alt"` // hidden when the chart is narrow
			}
			fmt.Fprintf(b, `<text%s x="%.1f" y="%d" text-anchor="middle">%s</text>`, class, x(i), chartH-8, template.HTMLEscapeString(f.month(p.Label)))
		}
	}
}

func (f *formatter) open(title string) string {
	return fmt.Sprintf(`<figure class="chart"><svg viewBox="0 0 %d %d" role="img" aria-label="%s">`, chartW, chartH, template.HTMLEscapeString(title))
}

func (f *formatter) close(points []repository.Point, currency string, names []string) string {
	var b strings.Builder
	b.WriteString(`</svg><details class="chart-table"><summary>` + template.HTMLEscapeString(f.t("Xem dạng bảng")) + `</summary><div class="table-wrap"><table class="table"><thead><tr><th>` + template.HTMLEscapeString(f.t("Ngày tháng")) + `</th>`)
	for _, n := range names {
		b.WriteString(`<th class="num">` + template.HTMLEscapeString(n) + `</th>`)
	}
	b.WriteString(`</tr></thead><tbody>`)
	for _, p := range points {
		b.WriteString(`<tr><td>` + template.HTMLEscapeString(f.month(p.Label)) + `</td><td class="num">` + f.value(currency, p.Value) + `</td>`)
		if len(names) > 1 {
			b.WriteString(`<td class="num">` + f.value(currency, p.Extra) + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	return b.String() + `</tbody></table></div></details></figure>`
}

func bar(b *strings.Builder, x, w, y, bottom float64, class string) {
	r := min(4, w/2, max(0, bottom-y))
	fmt.Fprintf(b, `<path class="%s" d="M%.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1fZ"/>`, class, x, bottom, y+r, x, y, x+r, y, x+w-r, x+w, y, x+w, y+r, bottom)
}

// bars draws one column per point, or a pair when two names are given.
func (f *formatter) bars(points []repository.Point, currency string, names ...string) template.HTML {
	if len(points) == 0 {
		return ""
	}
	var top int64
	for _, p := range points {
		top = max(top, p.Value)
		if len(names) > 1 {
			top = max(top, p.Extra)
		}
	}
	s := scale{axisTop(top, currency)}
	slot := float64(chartW-chartL) / float64(len(points))
	x := func(i int) float64 { return float64(chartL) + slot*(float64(i)+.5) }
	var b strings.Builder
	b.WriteString(f.open(names[0]))
	f.axis(&b, s, currency)
	base := s.y(0)
	for i, p := range points {
		tip := f.month(p.Label) + "|" + names[0] + ": " + f.value(currency, p.Value)
		w := min(28, slot*.6)
		if len(names) > 1 {
			w = min(16, slot*.36)
			bar(&b, x(i)-w-1, w, s.y(p.Value), base, "s1")
			bar(&b, x(i)+1, w, s.y(p.Extra), base, "s2")
			tip += "|" + names[1] + ": " + f.value(currency, p.Extra)
		} else {
			bar(&b, x(i)-w/2, w, s.y(p.Value), base, "s1")
		}
		fmt.Fprintf(&b, `<rect class="hit" x="%.1f" y="0" width="%.1f" height="%d" tabindex="0" data-tip="%s"/>`, x(i)-slot/2, slot, chartH-chartB, template.HTMLEscapeString(tip))
	}
	f.labels(&b, points, x)
	out := b.String() + f.close(points, currency, names)
	if len(names) > 1 {
		out = strings.Replace(out, `<figure class="chart">`, `<figure class="chart"><figcaption class="legend"><span class="s1">`+template.HTMLEscapeString(names[0])+`</span><span class="s2">`+template.HTMLEscapeString(names[1])+`</span></figcaption>`, 1)
	}
	return template.HTML(out) //nolint:gosec // every text is escaped
}

// line draws a single time series.
func (f *formatter) line(points []repository.Point, currency, name string) template.HTML {
	if len(points) == 0 {
		return ""
	}
	var top int64
	for _, p := range points {
		top = max(top, p.Value)
	}
	s := scale{axisTop(top, currency)}
	step := float64(chartW-chartL-16) / float64(max(1, len(points)-1))
	x := func(i int) float64 { return float64(chartL) + 8 + step*float64(i) }
	var b, d strings.Builder
	b.WriteString(f.open(name))
	f.axis(&b, s, currency)
	for i, p := range points {
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		fmt.Fprintf(&d, "%s%.1f %.1f", cmd, x(i), s.y(p.Value))
	}
	fmt.Fprintf(&b, `<path class="area" d="%sL%.1f %.1fL%.1f %.1fZ"/><path class="line" d="%s"/>`, d.String(), x(len(points)-1), s.y(0), x(0), s.y(0), d.String())
	for i, p := range points {
		tip := f.month(p.Label) + "|" + name + ": " + f.value(currency, p.Value)
		fmt.Fprintf(&b, `<g class="dot"><rect class="hit" x="%.1f" y="0" width="%.1f" height="%d" tabindex="0" data-tip="%s"/><circle cx="%.1f" cy="%.1f" r="4"/></g>`, x(i)-step/2, step, chartH-chartB, template.HTMLEscapeString(tip), x(i), s.y(p.Value))
	}
	f.labels(&b, points, x)
	return template.HTML(b.String() + f.close(points, currency, []string{name})) //nolint:gosec // every text is escaped
}

// split draws a ranked list of horizontal bars; labels use a label group.
func (f *formatter) split(points []repository.Point, currency, group string) template.HTML {
	var top int64 = 1
	for _, p := range points {
		top = max(top, p.Value)
	}
	var b strings.Builder
	b.WriteString(`<ul class="split">`)
	for _, p := range points {
		name := p.Label
		switch {
		case group != "":
			name = f.t(Label(group, p.Label))
		case name == "":
			name = f.t("Bán lẻ") // sales without a tier
		}
		fmt.Fprintf(&b, `<li><span class="split-name">%s</span><span class="split-value">%s</span><span class="split-track"><span style="width:%d%%"></span></span></li>`, template.HTMLEscapeString(name), f.value(currency, p.Value), max(1, p.Value*100/top))
	}
	return template.HTML(b.String() + `</ul>`) //nolint:gosec // every text is escaped
}
