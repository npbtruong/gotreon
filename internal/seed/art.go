package seed

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// The demo needs pictures and sound without shipping someone else's work, so it
// draws and composes its own.

type rgb [3]float64

func hex(v uint32) rgb { return rgb{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)} }

func mix(a, b rgb, t float64) rgb {
	t = min(1, max(0, t))
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

type palette []rgb

// painter returns the colour at x,y where y runs 0..1 and x runs 0..aspect.
type painter func(x, y float64) rgb

// edge is 1 inside (d < 0) and 0 outside, with a soft border.
func edge(d float64) float64 { return min(1, max(0, 0.5-d*300)) }

func hills(p palette, r *rand.Rand, w float64) painter {
	sunX, sunY, sunR := w*(0.2+0.6*r.Float64()), 0.25+0.15*r.Float64(), 0.08+0.08*r.Float64()
	phase := [5]float64{}
	for i := range phase {
		phase[i] = r.Float64() * 7
	}
	return func(x, y float64) rgb {
		c := mix(p[0], p[1], y*1.4)
		c = mix(c, p[2], edge(math.Hypot(x-sunX, y-sunY)-sunR))
		for i := range 4 {
			f := float64(i)
			top := 0.48 + f*0.13 + 0.06*math.Sin(x*(2.2+f*0.7)+phase[i]) + 0.025*math.Sin(x*(6+f)+phase[i+1])
			c = mix(c, mix(p[3], p[4], f/3), edge(top-y))
		}
		return c
	}
}

func arcs(p palette, r *rand.Rand, w float64) painter {
	cx, cy, step := w*r.Float64(), 1.05, 0.075+0.03*r.Float64()
	return func(x, y float64) rgb {
		d := math.Hypot(x-cx, y-cy)
		ring := math.Floor(d / step)
		c := p[int(ring)%len(p)]
		return mix(p[(int(ring)+len(p)-1)%len(p)], c, min(1, (d-ring*step)*300))
	}
}

func tiles(p palette, r *rand.Rand, w float64) painter {
	n := 4 + r.IntN(3)
	type tile struct{ corner, a, b int }
	grid := map[[2]int]tile{}
	for i := range n * int(math.Ceil(w)+1) {
		for j := range n {
			a := r.IntN(len(p))
			grid[[2]int{i, j}] = tile{r.IntN(5), a, (a + 1 + r.IntN(len(p)-1)) % len(p)}
		}
	}
	size := 1 / float64(n)
	return func(x, y float64) rgb {
		i, j := int(x/size), min(n-1, int(y/size))
		t, u, v := grid[[2]int{i, j}], x-float64(i)*size, y-float64(j)*size
		cx, cy, radius := size*float64(t.corner%2), size*float64(t.corner/2%2), size
		if t.corner == 4 {
			cx, cy, radius = size/2, size/2, size*0.32
		}
		return mix(p[t.a], p[t.b], edge(math.Hypot(u-cx, v-cy)-radius))
	}
}

func bars(p palette, r *rand.Rand, w float64) painter {
	n := 14 + r.IntN(8)
	height := make([]float64, n+1)
	for i := range height {
		height[i] = 0.12 + 0.3*math.Abs(math.Sin(float64(i)*0.7+r.Float64()))
	}
	step := w / float64(n)
	return func(x, y float64) rgb {
		c := mix(p[0], p[1], y)
		i := min(n, int(x/step))
		dx, half := x-(float64(i)+0.5)*step, step*0.28
		dy := max(0, math.Abs(y-0.5)-height[i]+half)
		return mix(c, p[2+i%(len(p)-2)], edge(math.Hypot(dx, dy)-half))
	}
}

func petals(p palette, r *rand.Rand, w float64) painter {
	type leaf struct{ x, y, a, l, t float64 }
	leaves := make([]leaf, 16)
	for i := range leaves {
		leaves[i] = leaf{w * r.Float64(), 0.15 + 0.8*r.Float64(), r.Float64() * math.Pi, 0.16 + 0.14*r.Float64(), 0.05 + 0.05*r.Float64()}
	}
	return func(x, y float64) rgb {
		c := mix(p[0], p[1], y*0.8)
		for i, l := range leaves {
			sin, cos := math.Sincos(l.a)
			u, v := (x-l.x)*cos+(y-l.y)*sin, -(x-l.x)*sin+(y-l.y)*cos
			shape := math.Abs(v) - l.t*(1-(u/l.l)*(u/l.l))
			if math.Abs(u) > l.l {
				continue
			}
			c = mix(c, p[2+i%(len(p)-2)], edge(shape))
			c = mix(c, p[0], 0.5*edge(math.Abs(v)-0.0025))
		}
		return c
	}
}

var styles = map[string]func(palette, *rand.Rand, float64) painter{"hills": hills, "arcs": arcs, "tiles": tiles, "bars": bars, "petals": petals}

// picture paints a JPEG. The same seed always gives the same image.
func picture(style string, p palette, seed uint64, width, height int) []byte {
	paint := styles[style](p, rand.New(rand.NewPCG(seed, 7)), float64(width)/float64(height))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	var wg sync.WaitGroup
	workers := max(1, runtime.NumCPU()/2)
	for n := range workers {
		wg.Go(func() {
			for y := n; y < height; y += workers {
				for x := range width {
					c := paint(float64(x)/float64(height), float64(y)/float64(height))
					img.SetRGBA(x, y, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
				}
			}
		})
	}
	wg.Wait()
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 88})
	return b.Bytes()
}

// tune plays a slow pentatonic melody as a WAV file.
func tune(seed uint64, seconds int) []byte {
	const rate = 16000
	r := rand.New(rand.NewPCG(seed, 11))
	scale := []float64{220, 246.94, 293.66, 329.63, 392, 440}
	out := make([]float64, rate*seconds)
	for at := 0; at < len(out); at += rate / 2 {
		f := scale[r.IntN(len(scale))]
		for i := range min(rate*2, len(out)-at) {
			t := float64(i) / rate
			out[at+i] += math.Exp(-2.2*t) * (math.Sin(2*math.Pi*f*t) + 0.3*math.Sin(4*math.Pi*f*t)) * min(1, t*80)
		}
	}
	var b bytes.Buffer
	size := uint32(len(out) * 2)
	b.WriteString("RIFF")
	for _, v := range []any{36 + size, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16), []byte("data"), size} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	for _, v := range out {
		_ = binary.Write(&b, binary.LittleEndian, int16(max(-1, min(1, v*0.35))*32000))
	}
	return b.Bytes()
}

// film turns a picture into a slow pan. It returns nil without ffmpeg.
func film(picture []byte, seconds string) []byte {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "gotreon-seed")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.jpg"), filepath.Join(dir, "out.mp4")
	if os.WriteFile(in, picture, 0o600) != nil {
		return nil
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-loop", "1", "-i", in, "-f", "lavfi", "-i", "sine=frequency=220:sample_rate=22050", "-vf", "zoompan=z='min(zoom+0.0006,1.25)':d=9999:s=854x480:fps=24", "-t", seconds,
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-af", "volume=0.05", "-movflags", "+faststart", out)
	if cmd.Run() != nil {
		return nil
	}
	b, _ := os.ReadFile(out)
	return b
}

// upload wraps bytes the way a browser form would send them.
func upload(name string, data []byte) *multipart.FileHeader {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, _ := w.CreateFormFile("file", name)
	_, _ = part.Write(data)
	_ = w.Close()
	form, err := multipart.NewReader(&b, w.Boundary()).ReadForm(64 << 20)
	if err != nil {
		return nil
	}
	return form.File["file"][0]
}
