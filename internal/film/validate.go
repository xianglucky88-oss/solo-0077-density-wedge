package film

import (
	"fmt"
	"image"
	"strings"
)

func validate(in Input, b image.Rectangle) error {
	if in.White <= in.Black || in.White-in.Black < 256 {
		return fmt.Errorf("扫描黑白点至少相差 256 级")
	}
	if in.DisplayMin < -30 || in.DisplayMax > 30 || in.DisplayMax-in.DisplayMin < .1 {
		return fmt.Errorf("显示曝光范围应在 -30 至 30 停之间，间距至少 0.1 停")
	}
	if len(in.Steps) < 4 || len(in.Steps) > 24 {
		return fmt.Errorf("需提供 4 至 24 个曝光阶梯")
	}
	if !in.Base.bounded(b) || !in.Crop.bounded(b) || in.Base.Width*in.Base.Height < 9 {
		return fmt.Errorf("片基与场景框必须在扫描图内，片基至少九个像素")
	}
	if in.Base.rect().Overlaps(in.Crop.rect()) {
		return fmt.Errorf("场景区域不可与片基区域重叠")
	}
	labels := map[string]bool{}
	occupied := []image.Rectangle{in.Base.rect(), in.Crop.rect()}
	for _, step := range in.Steps {
		label := strings.TrimSpace(step.Label)
		if label == "" || len(label) > 96 || labels[label] || step.Stops < -24 || step.Stops > 24 {
			return fmt.Errorf("阶梯标签重复、无效或曝光量超限")
		}
		labels[label] = true
		if !step.Area.bounded(b) || step.Area.Width*step.Area.Height < 9 {
			return fmt.Errorf("阶梯 %s 超出图像或小于九个像素", label)
		}
		candidate := step.Area.rect()
		for _, prior := range occupied {
			if candidate.Overlaps(prior) {
				return fmt.Errorf("阶梯 %s 与其他区域重叠", label)
			}
		}
		occupied = append(occupied, candidate)
	}
	return nil
}
