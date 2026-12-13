package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// perfLook is how the dot-matrix clouds show a set of performance
// settings: each setting drives one thing the eye can tell apart.
type perfLook struct {
	// Primary and Secondary are the clouds' two colors, set by the sensor
	// mode; a cloud shades from one to the other across it.
	Primary, Secondary s.Color
	// Speed is how fast the clouds move and change shape, in units of the
	// noise's time a second, set by the report rate.
	Speed float32
	// Twinkle is how fast the lit dots inside the clouds flicker, in
	// radians a second, set by the key scan rate.
	Twinkle float32
}

// modeHues are the Oklch hues of the sensor modes, indexed by the mode's
// value (SensorOffice 0 … SensorFrenzy 5): calm greens and blues for the
// frugal modes, warm and hot colors for the fast ones.
var modeHues = [...]float32{160, 235, 70, 305, 28, 355}

// lookOf maps performance settings to the clouds' look: the mode their
// colors, the report rate their pace, the key scan rate their flicker.
//
// Parameters: mode the sensor mode; rateSlot the report rate's slot 0..6;
// scanIdx the key scan rate's index 0..3 into proto.KeyScanRates.
// Returns: the colors, speed and twinkle to draw with.
func lookOf(mode proto.SensorMode, rateSlot, scanIdx int) perfLook {
	hue := modeHues[1]
	if int(mode) < len(modeHues) {
		hue = modeHues[mode]
	}
	rateSlot = min(max(rateSlot, 0), proto.NumReportRates-1)
	scanIdx = min(max(scanIdx, 0), len(proto.KeyScanRates)-1)
	return perfLook{
		// The second hue is a neighbor's, as a glow shading from blue to
		// violet: one cloud, two colors.
		Primary:   s.Oklch(0.64, 0.17, hue),
		Secondary: s.Oklch(0.60, 0.20, float32(math.Mod(float64(hue+55), 360))),
		// Each rate step a little more than half again as fast, as the
		// rates themselves double: 125 Hz drifts, 8000 Hz churns.
		Speed: float32(0.03 * math.Pow(1.6, float64(rateSlot))),
		// The flicker doubles with each scan rate, as the rates do:
		// a slow shimmer at 1000 Hz, a crackle at 8000 Hz.
		Twinkle: float32(2 * math.Pow(2, float64(scanIdx))),
	}
}

// clamp01 holds v within 0 and 1.
//
// Returns: v, or the bound it passed.
func clamp01(v float32) float32 {
	return min(max(v, 0), 1)
}

// dotPitch is the matrix's pitch, in DIPs: a fine grid, as an LED
// display's.
const dotPitch = 4.5

// fieldStep is how many dots, each way, share a pixel of the clouds'
// canvas: the dots between read it blended, so a cloud's edge fades
// across several dots rather than stepping from one to the next.
const fieldStep = 2

// fieldShader computes the clouds, one pixel a dot, into a small canvas:
// fractal noise warped by itself (domain warping), so that the clouds
// are irregular and turn and stretch as Time goes, rather than slide. Red
// is a dot's glow 0..1, green where it is between the two colors.
var fieldShader = shader.MustCompile(`package main

var Time float
var Coverage float
var Pitch float

func hash(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	p3 += dot(p3, vec3(p3.y, p3.z, p3.x)+33.33)
	return fract((p3.x + p3.y) * p3.z)
}

func noise(p vec2) float {
	i := floor(p)
	f := fract(p)
	u := f * f * (3.0 - 2.0*f)
	a := hash(i)
	b := hash(i + vec2(1.0, 0.0))
	c := hash(i + vec2(0.0, 1.0))
	d := hash(i + vec2(1.0, 1.0))
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func fbm(p vec2) float {
	v := 0.0
	amp := 0.5
	for i := 0; i < 4; i++ {
		v += amp * noise(p)
		p = p*2.03 + vec2(1.7, 9.2)
		amp *= 0.5
	}
	return v
}

func Fragment(dst vec4, pos vec2) vec4 {
	p := (floor(pos) + 0.5) * Pitch * 0.0035
	t := Time
	q := vec2(fbm(p+vec2(0.0, t*0.6)), fbm(p+vec2(5.2, 1.3)-vec2(t*0.5, 0.0)))
	r := vec2(fbm(p+3.0*q+vec2(1.7-t*0.3, 9.2)), fbm(p+3.0*q+vec2(8.3, 2.8+t*0.4)))
	f := fbm(p + 2.5*r)
	thr := 0.66 - 0.30*Coverage
	glow := smoothstep(thr-0.24, thr+0.26, f)
	shade := clamp(length(q)*1.1-0.35+0.5*r.x, 0.0, 1.0)
	return vec4(glow, shade, 0.0, 1.0)
}
`)

// matrixShader draws the dots: every dot faint in the text's color, the
// dots a cloud covers lit in its colors and grown, as an LED display
// shows a glow, each flickering at a whole multiple of Sparkle's pace
// (so that Sparkle wraps at 2π without a jump).
var matrixShader = shader.MustCompile(`package main

var Pitch float
var FieldStep float
var Fade float
var Sparkle float
var Primary vec4
var Secondary vec4
var Base vec4

func hash(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	p3 += dot(p3, vec3(p3.y, p3.z, p3.x)+33.33)
	return fract((p3.x + p3.y) * p3.z)
}

func Fragment(dst vec4, pos vec2) vec4 {
	cell := floor(pos / Pitch)
	v := image0Sample((cell + 0.5) / FieldStep)
	h := hash(cell)
	flicker := 0.5 + 0.5*sin(Sparkle*(1.0+floor(h*3.0))+h*40.0)
	glow := v.r * (0.45 + 0.55*flicker)
	center := (cell + 0.5) * Pitch
	radius := Pitch * (0.12 + 0.20*glow)
	cover := clamp(radius-length(pos-center)+0.5, 0.0, 1.0)
	lit := mix(Primary.rgb, Secondary.rgb, v.g)
	c := mix(Base.rgb, lit, smoothstep(0.0, 0.45, glow))
	alpha := cover * Fade * (0.06 + 0.62*glow)
	return vec4(c*alpha, alpha)
}
`)

// The shaders' uniforms, looked up once.
var (
	fieldTime     = fieldShader.Uniform("Time")
	fieldCoverage = fieldShader.Uniform("Coverage")
	fieldPitch    = fieldShader.Uniform("Pitch")
	matrixPitch   = matrixShader.Uniform("Pitch")
	matrixFade    = matrixShader.Uniform("Fade")
	matrixStep    = matrixShader.Uniform("FieldStep")
	matrixSparkle = matrixShader.Uniform("Sparkle")
	matrixPrimary = matrixShader.Uniform("Primary")
	matrixSecond  = matrixShader.Uniform("Secondary")
	matrixBase    = matrixShader.Uniform("Base")
)

// cloudCoverage is how much of the matrix the clouds light, 0 to 1.
const cloudCoverage = 0.35

// cloudTimeWrap is where the clouds' time starts again from 0, before the
// GPU's floats lose the noise's detail; at the fastest pace it comes once
// in about five hours.
const cloudTimeWrap = 10000

// hash01 is the shaders' hash: a stable pseudo-random 0..1 of a point.
//
// Returns: the number.
func hash01(x, y float64) float64 {
	fr := func(v float64) float64 { return v - math.Floor(v) }
	a, b, c := fr(x*0.1031), fr(y*0.1031), fr(x*0.1031)
	d := a*(b+33.33) + b*(c+33.33) + c*(a+33.33)
	a, b, c = a+d, b+d, c+d
	return fr((a + b) * c)
}

// noise01 is the shaders' value noise.
//
// Returns: a smooth pseudo-random 0..1 of the point.
func noise01(x, y float64) float64 {
	ix, iy := math.Floor(x), math.Floor(y)
	fx, fy := x-ix, y-iy
	ux, uy := fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	a, b := hash01(ix, iy), hash01(ix+1, iy)
	c, d := hash01(ix, iy+1), hash01(ix+1, iy+1)
	top, bottom := a+(b-a)*ux, c+(d-c)*ux
	return top + (bottom-top)*uy
}

// fbm01 is the shaders' fractal noise, four octaves.
//
// Returns: the noise, about 0..1.
func fbm01(x, y float64) float64 {
	v, amp := 0.0, 0.5
	for range 4 {
		v += amp * noise01(x, y)
		x, y = x*2.03+1.7, y*2.03+9.2
		amp *= 0.5
	}
	return v
}

// smoothstep is GLSL's smoothstep.
//
// Returns: 0 below e0, 1 above e1, a smooth curve between.
func smoothstep(e0, e1, x float64) float64 {
	t := math.Min(math.Max((x-e0)/(e1-e0), 0), 1)
	return t * t * (3 - 2*t)
}

// cloudAt computes the clouds at a dot as fieldShader does, for the CPU
// drawing and the tests.
//
// Parameters: x, y the dot's center in DIPs; t the clouds' time;
// coverage as perfLook's.
// Returns: the dot's glow 0..1 and its shade between the colors 0..1.
func cloudAt(x, y, t, coverage float64) (glow, shade float64) {
	px, py := x*0.0035, y*0.0035
	qx := fbm01(px, py+t*0.6)
	qy := fbm01(px+5.2-t*0.5, py+1.3)
	rx := fbm01(px+3*qx+1.7-t*0.3, py+3*qy+9.2)
	ry := fbm01(px+3*qx+8.3, py+3*qy+2.8+t*0.4)
	f := fbm01(px+2.5*rx, py+2.5*ry)
	thr := 0.66 - 0.30*coverage
	glow = smoothstep(thr-0.24, thr+0.26, f)
	shade = math.Min(math.Max(math.Hypot(qx, qy)*1.1-0.35+0.5*rx, 0), 1)
	return glow, shade
}

// dotField makes a box painting the dot-matrix clouds behind what fn
// makes, in the look of a.look, while a mouse is loaded: every page of
// the mouse shows them, and they fade out when the mouse goes.
//
// Parameters: style the box's style; fn makes its content.
// Returns: the box.
func (a *App) dotField(style s.Attr, fn func()) ui.Element {
	on := func() bool { return a.connected.Get() && a.loaded.Get() }
	// Colors cross through Oklab so that a blue going to a red stays
	// bright on the way; the pace and the size ease rather than jump.
	colorAnim := ui.Animation{Duration: 800 * time.Millisecond, Ease: ui.EaseInOut, Oklab: true}
	numAnim := ui.Animation{Spring: ui.SpringOptions{Duration: 1200 * time.Millisecond}, NonMotion: true}
	primary := ui.AnimateColorTo(func() s.Color { return a.look.Get().Primary }, colorAnim)
	secondary := ui.AnimateColorTo(func() s.Color { return a.look.Get().Secondary }, colorAnim)
	speed := ui.AnimateTo(func() float32 { return a.look.Get().Speed }, numAnim)
	twinkle := ui.AnimateTo(func() float32 { return a.look.Get().Twinkle }, numAnim)
	fade := ui.AnimateTo(func() float32 {
		if on() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 600 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true})

	fieldValues, matrixValues := fieldShader.NewValues(), matrixShader.NewValues()
	var field *ui.Canvas
	// The clouds' time and the flicker's phase are integrated frame by
	// frame rather than computed as time × speed, so that a change of pace
	// doesn't jump them.
	var clock, sparkle float64
	var last time.Time

	var el ui.Element
	el = ui.Box().Style(style).Draw(func(p *ui.Painter, r ui.Rect) {
		f := fade.Peek()
		if f <= 0.001 {
			last = time.Time{}
			return
		}
		now := p.Now()
		moving := !p.ReduceMotion()
		if moving && !last.IsZero() {
			// A long gap (a hidden window) resumes rather than leaps.
			dt := math.Min(now.Sub(last).Seconds(), 0.1)
			clock = math.Mod(clock+dt*float64(speed.Peek()), cloudTimeWrap)
			sparkle = math.Mod(sparkle+dt*float64(twinkle.Peek()), 2*math.Pi)
		}
		last = now
		if !p.Accelerated() {
			drawCloudCPU(p, r, clock, sparkle, f, primary.Peek(), secondary.Peek())
			return
		}
		cols, rows := int(r.W/(dotPitch*fieldStep))+2, int(r.H/(dotPitch*fieldStep))+2
		if field == nil {
			field = ui.NewCanvas(cols, rows)
		} else if w, h := field.Size(); w != cols || h != rows {
			field = ui.NewCanvas(cols, rows)
		}
		fieldValues.Float(fieldTime, float32(clock)).Float(fieldCoverage, cloudCoverage).Float(fieldPitch, dotPitch*fieldStep)
		field.Draw(p, func(cp *ui.Painter) {
			fieldShader.Draw(cp, ui.Rect{W: float32(cols), H: float32(rows)}, shader.Options{Values: fieldValues})
		})
		matrixValues.Float(matrixPitch, dotPitch).Float(matrixStep, fieldStep).Float(matrixFade, f).Float(matrixSparkle, float32(sparkle)).
			Color(matrixPrimary, primary.Peek()).Color(matrixSecond, secondary.Peek()).Color(matrixBase, s.Palette.Text)
		matrixShader.Draw(p, r, shader.Options{Values: matrixValues, Images: [4]*ui.Bitmap{field.Bitmap()}})
		// 60 a second looks as smooth as 120 for clouds.
		if moving {
			p.AnimationFrameRate(60)
		}
	}).Children(fn)
	// Repaint as the look changes even when the clouds don't move (Reduce
	// Motion, the CPU), which asks for no frames of its own.
	ui.Effect(func() {
		primary.Get()
		secondary.Get()
		fade.Get()
		el.Repaint()
	})
	return el
}

// drawCloudCPU draws the clouds' lit dots with plain fills, still, where
// no GPU draws: every other dot, the faint ones left out.
//
// Parameters: p the painter; r the box; t the clouds' time; sparkle the
// flicker's phase; fade their opacity; primary, secondary the colors.
func drawCloudCPU(p *ui.Painter, r ui.Rect, t, sparkle float64, fade float32, primary, secondary s.Color) {
	const step = 2 * dotPitch
	for y := float32(step / 2); y < r.H; y += step {
		for x := float32(step / 2); x < r.W; x += step {
			glow, shade := cloudAt(float64(x), float64(y), t, cloudCoverage)
			h := hash01(float64(x/dotPitch), float64(y/dotPitch))
			glow *= 0.45 + 0.55*(0.5+0.5*math.Sin(sparkle*(1+math.Floor(h*3))+h*40))
			if glow < 0.05 {
				continue
			}
			c := primary
			if shade > 0.5 {
				c = secondary
			}
			rad := float32(dotPitch * (0.12 + 0.20*glow))
			p.Fill(ui.Rect{X: r.X + x - rad, Y: r.Y + y - rad, W: 2 * rad, H: 2 * rad},
				c.Alpha(fade*float32(0.06+0.62*glow)), rad)
		}
	}
}

// segStop is one stop of a segmented slider.
type segStop struct {
	// Label is the short text under the stop.
	Label string
}

// segSlider makes a slider of discrete stops (段位):
// a glowing track filled up to the knob in ink, a tick at each stop with
// its label, and stops locked dimmed. Dragging, a press, the arrows, Home
// and End move it, as ui.SliderBase does.
//
// Parameters: label names it for assistive technology; stops its stops;
// value the index of the stop chosen (the slider sets it); locked tells
// whether a stop can't be chosen now (tracked; nil for none); ink the
// accent color; valueText what assistive technology reads as the value.
// Returns: the slider, for OnChange.
func segSlider(label string, stops []segStop, value *ui.Signal[float64], locked func(i int) bool,
	ink *ui.AnimatedColor, valueText func() string) ui.Element {
	if locked == nil {
		locked = func(int) bool { return false }
	}
	n := len(stops)
	knob := ui.AnimateTo(func() float32 { return float32(value.Get()) }, ui.Snappy)
	fg := s.Palette.Text
	white := s.RGB(255, 255, 255)
	labelStyle := s.Of(s.FontSize(11))
	chosenStyle := s.Of(s.FontSize(11), s.FontWeight(s.Bold))

	var el ui.Element
	el = ui.SliderBase(value, 0, float64(n-1), ui.SliderOptions{Step: 1}).
		Label(label).Value(valueText).FocusRing(false).
		Style(s.Width(s.Fill), s.Height(44)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			const pad, trackH, knobR = 12, 6, 9
			x0, w := r.X+pad, r.W-2*pad
			ty := r.Y + 14
			stopX := func(i float32) float32 { return x0 + w*i/float32(n-1) }
			pos := knob.Peek()
			kx := stopX(pos)
			c := ink.Peek()
			chosen := int(math.Round(value.Peek()))

			p.Fill(ui.Rect{X: x0, Y: ty - trackH/2, W: w, H: trackH}, fg.Alpha(0.10), trackH/2)
			p.FillGradient(ui.Rect{X: x0, Y: ty - trackH/2, W: kx - x0, H: trackH},
				ui.LinearGradient{From: c.Alpha(0.35), To: c, Angle: 90, Oklab: true}, trackH/2)
			for i := range n {
				x := stopX(float32(i))
				dim := locked(i)
				tick := fg.Alpha(0.30)
				switch {
				case dim:
					tick = fg.Alpha(0.10)
				case float32(i) <= pos+0.01:
					tick = white.Alpha(0.9)
				}
				p.Fill(ui.Rect{X: x - 2.5, Y: ty - 2.5, W: 5, H: 5}, tick, 2.5)
				st, col := labelStyle, fg.Alpha(0.6)
				switch {
				case i == chosen:
					st, col = chosenStyle, c
				case dim:
					col = fg.Alpha(0.25)
				}
				l := p.ShapeText(stops[i].Label, st, 0)
				lx := min(max(x-l.Width/2, r.X), r.X+r.W-l.Width)
				p.Text(l, lx, ty+12, col)
			}
			kr := float32(knobR)
			if p.Pressed() {
				kr *= 1.18
			}
			kb := ui.Rect{X: kx - kr, Y: ty - kr, W: 2 * kr, H: 2 * kr}
			p.Shadow(kb, kr, 0, 1, 8, 0, c.Alpha(0.55))
			p.Fill(kb, white, kr)
			p.Fill(ui.Rect{X: kx - 4, Y: ty - 4, W: 8, H: 8}, c, 4)
			if el.FocusVisible() {
				p.FocusRing(kb, kr)
			}
		})
	// The drawing reads the knob, the color and the locks untracked:
	// repaint as they change.
	ui.Effect(func() {
		knob.Get()
		ink.Get()
		value.Get()
		for i := range n {
			locked(i)
		}
		el.Repaint()
	})
	return el
}

// nearestFree returns the stop nearest to i that isn't locked, the lower
// of two as near.
//
// Parameters: i the stop asked for; n how many stops; locked as segSlider's.
// Returns: the stop, or i when every stop is locked.
func nearestFree(i, n int, locked func(int) bool) int {
	for d := 0; d < n; d++ {
		if j := i - d; j >= 0 && !locked(j) {
			return j
		}
		if j := i + d; j < n && !locked(j) {
			return j
		}
	}
	return i
}
