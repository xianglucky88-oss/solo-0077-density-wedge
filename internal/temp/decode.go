package temp

import (
	"bytes"
	"image"
	"image/png"
)

// pngBounds 只读取 PNG 头获得图像边界，供矩形校验使用。
func pngBounds(data []byte) (image.Rectangle, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Rectangle{}, err
	}
	return image.Rect(0, 0, cfg.Width, cfg.Height), nil
}
