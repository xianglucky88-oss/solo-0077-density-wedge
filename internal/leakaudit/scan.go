package leakaudit

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"

	"local/density-wedge/internal/film"
)

func rectContains(r film.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.Width && y < r.Y+r.Height
}

func rectOverlaps(a, b film.Rect) bool {
	return a.X < b.X+b.Width && b.X < a.X+a.Width &&
		a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
}

func decodeScan(data []byte) (*image.NRGBA64, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("扫描图必须为 PNG：%w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1024 || cfg.Height > 1024 || cfg.Width*cfg.Height > 600000 {
		return nil, fmt.Errorf("扫描图尺寸超出允许范围")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("PNG 解码失败：%w", err)
	}
	switch decoded.(type) {
	case *image.RGBA64, *image.NRGBA64:
	default:
		return nil, fmt.Errorf("扫描图须为 16 位 RGB 或 RGBA PNG")
	}
	out := image.NewNRGBA64(decoded.Bounds())
	b := decoded.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBA64Model.Convert(decoded.At(x, y)).(color.NRGBA64)
			if c.A != 65535 {
				return nil, fmt.Errorf("扫描图须完全不透明")
			}
			out.SetNRGBA64(x, y, c)
		}
	}
	return out, nil
}

func transmission(raw uint16, black, white uint16) float64 {
	return (float64(raw) - float64(black)) / float64(white-black)
}

func median(values []float64) float64 {
	slices.Sort(values)
	n := len(values)
	if n == 0 {
		return math.NaN()
	}
	if n%2 == 1 {
		return values[n/2]
	}
	return 0.5 * (values[n/2-1] + values[n/2])
}

type sampleResult struct {
	MedianT       [3]float64
	ValidPixels   int
	ChannelCounts [3]int
}

func sampleArea(img *image.NRGBA64, area film.Rect, black, white uint16, countAllValid bool) (sampleResult, error) {
	var values [3][]float64
	res := sampleResult{}
	for y := area.Y; y < area.Y+area.Height; y++ {
		for x := area.X; x < area.X+area.Width; x++ {
			c := img.NRGBA64At(x, y)
			raw := [3]uint16{c.R, c.G, c.B}
			allValid := true
			for ch, v := range raw {
				if v > black && v < white {
					values[ch] = append(values[ch], transmission(v, black, white))
					res.ChannelCounts[ch]++
				} else {
					allValid = false
				}
			}
			if allValid {
				res.ValidPixels++
			}
		}
	}
	for ch := range res.MedianT {
		if len(values[ch]) == 0 {
			return res, fmt.Errorf("区域 %d×%d 没有通道 %d 的有效读数", area.Width, area.Height, ch+1)
		}
		res.MedianT[ch] = median(values[ch])
	}
	if countAllValid && res.ValidPixels == 0 {
		return res, fmt.Errorf("区域没有三色读数均在黑白码之间的像素")
	}
	return res, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clamp01(v float64) float64 { return max(0, min(1, v)) }

func exposureCode(v, min, max float64) uint16 {
	return uint16(math.Round(clamp01((v-min)/(max-min)) * 65535))
}

func density(t, baseT float64) float64 { return math.Log10(baseT / t) }
