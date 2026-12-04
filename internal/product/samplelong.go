package product

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"local/density-wedge/internal/film"
	"math"
)

// 长曝演示与检查共用的合成真值：感光偏移按对数时长线性。
var longSlope = [3]float64{.10, .18, .25}

const longShort = .01

func longShift(c int, duration float64) float64 {
	return longSlope[c] * math.Log10(duration/longShort)
}

// longBench 在同一张扫描上布置片基、短曝阶梯、长曝试片和长曝场景。
type longBench struct {
	img    *image.NRGBA64
	in     film.Input
	strips int
}

func newLongBench() *longBench {
	img := image.NewNRGBA64(image.Rect(0, 0, 256, 208))
	fill(img, film.Rect{Width: 256, Height: 208}, scanned(-3.5))
	in := film.Input{
		Base:       film.Rect{X: 0, Y: 0, Width: 20, Height: 16},
		Crop:       film.Rect{X: 8, Y: 72, Width: 240, Height: 128},
		Black:      160,
		White:      65160,
		DisplayMin: -3,
		DisplayMax: 3,
	}
	for i, s := range []float64{-3, -1.5, 0, 1.5, 3, .7} {
		box := film.Rect{X: 24 + i*25, Y: 0, Width: 20, Height: 16}
		in.Steps = append(in.Steps, film.Step{Label: string(rune('A' + i)), Area: box, Stops: s, Holdout: i == 5})
		fill(img, box, scanned(s))
	}
	return &longBench{img: img, in: in}
}

func (b *longBench) order(scene float64, maxReject int) {
	b.in.Long = &film.LongOrder{ShortDuration: longShort, SceneDuration: scene, MaxReject: maxReject}
}

// strip 放一块长曝试片：等效档 = 标称档 + 共同测光误差 + 该时长三色感光偏移。
func (b *longBench) strip(label string, duration, nominal, meter, meterLo, meterHi float64, tol [3]float64, accept bool, shift [3]float64) {
	box := film.Rect{X: 8 + (b.strips%10)*24, Y: 24 + (b.strips/10)*22, Width: 20, Height: 16}
	b.strips++
	var eq [3]float64
	for c := 0; c < 3; c++ {
		eq[c] = nominal + meter + shift[c]
	}
	fill(b.img, box, scannedEq(eq))
	b.in.Long.Strips = append(b.in.Long.Strips, film.LongStrip{
		Label: label, Area: box, Duration: duration, Stops: nominal,
		MeterMin: meterLo, MeterMax: meterHi, Tolerance: tol, Accept: accept,
	})
}

// sceneAt 按每像素的短曝等效档填充长曝场景。
func (b *longBench) sceneAt(eq func(u, v float64) [3]float64) {
	crop := b.in.Crop
	for y := 0; y < crop.Height; y++ {
		for x := 0; x < crop.Width; x++ {
			u, v := float64(x)/float64(crop.Width), float64(y)/float64(crop.Height)
			b.img.SetNRGBA64(crop.X+x, crop.Y+y, scannedEq(eq(u, v)))
		}
	}
}

func (b *longBench) input() film.Input {
	var buf bytes.Buffer
	if err := png.Encode(&buf, b.img); err != nil {
		panic(err)
	}
	b.in.Scan = buf.Bytes()
	return b.in
}

// sampleLong 是长曝还原演示：三个时长节点各三块拟合试片加一块验收阶，
// 场景时长 30 秒，含一块越短尺区域用于展示待查证据。
func sampleLong() film.Input {
	b := newLongBench()
	b.order(30, 1)
	nominals := [3]float64{-1, 0, 1}
	meters := [3]float64{-.08, .05, .1}
	tol := [3]float64{.03, .03, .03}
	for _, duration := range []float64{1, 10, 100} {
		shift := [3]float64{longShift(0, duration), longShift(1, duration), longShift(2, duration)}
		for i := 0; i < 3; i++ {
			b.strip(fmt.Sprintf("L%g-%d", duration, i+1), duration, nominals[i], meters[i], -.15, .15, tol, false, shift)
		}
		b.strip(fmt.Sprintf("V%g", duration), duration, .5, -.04, -.12, .12, tol, true, shift)
	}
	b.sceneAt(func(u, v float64) [3]float64 {
		e := -2 + 3.4*u + .3*math.Sin(8*u+6*v)
		if math.Hypot(u-.7, (v-.5)*.64) < .12 {
			e = 2.9 // 等效档越短尺：证据层标待查
		}
		return [3]float64{e + longShift(0, 30), e + longShift(1, 30), e + longShift(2, 30)}
	})
	return b.input()
}
