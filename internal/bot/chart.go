package bot

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/sysinfo"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// The colours of the dark theme in web/src/index.css.
var (
	chartPage  = color.RGBA{0x11, 0x11, 0x13, 0xff}
	chartCard  = color.RGBA{0x19, 0x19, 0x1b, 0xff}
	chartLine  = color.RGBA{0x2c, 0x2c, 0x30, 0xff}
	chartInk   = color.RGBA{0xed, 0xed, 0xef, 0xff}
	chartMuted = color.RGBA{0xa0, 0xa0, 0xab, 0xff}
	chartData  = color.RGBA{0x33, 0x8c, 0xed, 0xff}
	chartFill  = color.NRGBA{0x33, 0x8c, 0xed, 0x2e}
)

const (
	chartWidth  = 1080
	panelHeight = 330
	chartGap    = 20
	maxHole     = 5 * time.Minute // a longer pause between points breaks the line
)

type faces struct{ title, value, small font.Face }

var loadFaces = sync.OnceValues(func() (faces, error) {
	var f faces
	for _, x := range []struct {
		into *font.Face
		ttf  []byte
		size float64
	}{{&f.title, goregular.TTF, 30}, {&f.value, gomedium.TTF, 44}, {&f.small, goregular.TTF, 24}} {
		parsed, err := opentype.Parse(x.ttf)
		if err != nil {
			return f, err
		}
		if *x.into, err = opentype.NewFace(parsed, &opentype.FaceOptions{Size: x.size, DPI: 72, Hinting: font.HintingFull}); err != nil {
			return f, err
		}
	}
	return f, nil
})

// drawing guards the font faces, which are not safe for concurrent use.
var drawing sync.Mutex

type point struct {
	at    time.Time
	value float64
}

type panel struct {
	title, unit string
	low, high   float64
	points      []point
}

func panels(lang string, samples []sysinfo.Sample) []panel {
	cpu := panel{title: text(lang, "chart_cpu"), unit: "%", high: 100}
	mem := panel{title: text(lang, "chart_memory"), unit: "%", high: 100}
	temp := panel{title: text(lang, "chart_temp"), unit: " °C", low: 20, high: 90}
	for _, s := range samples {
		at := time.UnixMilli(s.Time)
		cpu.points = append(cpu.points, point{at, s.CPU})
		if s.MemTotal > 0 {
			mem.points = append(mem.points, point{at, share(s.MemUsed, s.MemTotal)})
		}
		if s.Temp != nil {
			temp.points = append(temp.points, point{at, *s.Temp})
		}
	}
	out := []panel{}
	for _, p := range []panel{cpu, mem, temp} {
		if len(p.points) > 1 {
			out = append(out, p)
		}
	}
	return out
}

// chart draws one panel for each measure, so that every panel has one scale.
func chart(lang string, samples []sysinfo.Sample) ([]byte, error) {
	list := panels(lang, samples)
	if len(list) == 0 {
		return nil, nil
	}
	f, err := loadFaces()
	if err != nil {
		return nil, err
	}
	drawing.Lock()
	defer drawing.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, chartWidth, chartGap+len(list)*(panelHeight+chartGap)))
	draw.Draw(img, img.Bounds(), image.NewUniform(chartPage), image.Point{}, draw.Src)
	for i, p := range list {
		top := chartGap + i*(panelHeight+chartGap)
		p.draw(img, f, lang, image.Rect(chartGap, top, chartWidth-chartGap, top+panelHeight))
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func write(img draw.Image, face font.Face, c color.Color, s string, x, y int, right bool) {
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
	if right {
		d.Dot.X -= d.MeasureString(s)
	}
	d.DrawString(s)
}

func (p panel) draw(img *image.RGBA, f faces, lang string, box image.Rectangle) {
	draw.Draw(img, box, image.NewUniform(chartCard), image.Point{}, draw.Src)
	now, peak := p.points[len(p.points)-1].value, p.points[0].value
	for _, q := range p.points {
		peak = max(peak, q.value)
	}
	write(img, f.title, chartMuted, p.title, box.Min.X+28, box.Min.Y+52, false)
	write(img, f.value, chartInk, fmt.Sprintf("%.0f%s", now, p.unit), box.Max.X-28, box.Min.Y+58, true)
	write(img, f.small, chartMuted, fmt.Sprintf(text(lang, "chart_peak"), fmt.Sprintf("%.0f%s", peak, p.unit)), box.Min.X+28, box.Min.Y+88, false)

	plot := image.Rect(box.Min.X+28, box.Min.Y+116, box.Max.X-100, box.Max.Y-54)
	mid := (p.low + p.high) / 2
	for _, v := range []float64{p.low, mid, p.high} {
		y := int(p.y(plot, v))
		draw.Draw(img, image.Rect(plot.Min.X, y, plot.Max.X, y+2), image.NewUniform(chartLine), image.Point{}, draw.Src)
		write(img, f.small, chartMuted, fmt.Sprintf("%.0f", v), box.Max.X-28, y+9, true)
	}
	first, last := p.points[0].at, p.points[len(p.points)-1].at
	write(img, f.small, chartMuted, first.Format("15:04"), plot.Min.X, box.Max.Y-18, false)
	write(img, f.small, chartMuted, first.Add(last.Sub(first)/2).Format("15:04"), (plot.Min.X+plot.Max.X)/2-30, box.Max.Y-18, false)
	write(img, f.small, chartMuted, last.Format("15:04"), plot.Max.X, box.Max.Y-18, true)

	start := 0
	for i := 1; i <= len(p.points); i++ {
		if i == len(p.points) || p.points[i].at.Sub(p.points[i-1].at) > maxHole {
			p.stroke(img, plot, p.points[start:i], first, last)
			start = i
		}
	}
}

func (p panel) y(plot image.Rectangle, v float64) float32 {
	v = min(max(v, p.low), p.high)
	return float32(plot.Max.Y) - float32((v-p.low)/(p.high-p.low))*float32(plot.Dy())
}

// stroke draws a filled area and a line with an even thickness on top of it.
func (p panel) stroke(img *image.RGBA, plot image.Rectangle, points []point, first, last time.Time) {
	if len(points) < 2 {
		return
	}
	span := float64(max(last.Sub(first), 1))
	xy := make([][2]float32, 0, len(points))
	for _, q := range points {
		x := float32(plot.Min.X) + float32(float64(q.at.Sub(first))/span)*float32(plot.Dx())
		xy = append(xy, [2]float32{x, p.y(plot, q.value)})
	}
	size := img.Bounds().Size()
	fill := vector.NewRasterizer(size.X, size.Y)
	fill.MoveTo(xy[0][0], float32(plot.Max.Y))
	for _, q := range xy {
		fill.LineTo(q[0], q[1])
	}
	fill.LineTo(xy[len(xy)-1][0], float32(plot.Max.Y))
	fill.ClosePath()
	fill.Draw(img, img.Bounds(), image.NewUniform(chartFill), image.Point{})

	const half = 2
	line := vector.NewRasterizer(size.X, size.Y)
	for i := 1; i < len(xy); i++ {
		a, b := xy[i-1], xy[i]
		dx, dy := b[0]-a[0], b[1]-a[1]
		length := float32(math.Hypot(float64(dx), float64(dy)))
		if length == 0 {
			continue
		}
		nx, ny := -dy/length*half, dx/length*half
		// Each piece is a little longer than needed, which closes the corners.
		ex, ey := dx/length, dy/length
		line.MoveTo(a[0]-ex+nx, a[1]-ey+ny)
		line.LineTo(b[0]+ex+nx, b[1]+ey+ny)
		line.LineTo(b[0]+ex-nx, b[1]+ey-ny)
		line.LineTo(a[0]-ex-nx, a[1]-ey-ny)
		line.ClosePath()
	}
	line.Draw(img, img.Bounds(), image.NewUniform(chartData), image.Point{})
}
