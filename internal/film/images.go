package film

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

func decode(data []byte) (*image.NRGBA64, error) {
	info, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("扫描图必须为 PNG：%w", err)
	}
	if info.Width < 1 || info.Height < 1 || info.Width > 1024 || info.Height > 1024 || info.Width*info.Height > 600000 {
		return nil, fmt.Errorf("扫描图最大 1024×1024，且不超过 60 万像素")
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("PNG 解码失败：%w", err)
	}
	switch src.(type) {
	case *image.RGBA64, *image.NRGBA64:
	default:
		return nil, fmt.Errorf("扫描图须为每通道 16 位 RGB 或 RGBA")
	}
	out := image.NewNRGBA64(src.Bounds())
	for y := 0; y < info.Height; y++ {
		for x := 0; x < info.Width; x++ {
			c := color.NRGBA64Model.Convert(src.At(x, y)).(color.NRGBA64)
			if c.A != 65535 {
				return nil, fmt.Errorf("扫描图须完全不透明")
			}
			out.SetNRGBA64(x, y, c)
		}
	}
	return out, nil
}
func encode(img image.Image) ([]byte, error) {
	var output bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&output, img); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
