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
	if in.Long != nil {
		if err := validateLong(in.Long, b, occupied, labels); err != nil {
			return err
		}
	}
	return nil
}

func validateLong(o *LongOrder, b image.Rectangle, occupied []image.Rectangle, labels map[string]bool) error {
	if o.ShortDuration <= 0 || o.ShortDuration > 1e6 {
		return fmt.Errorf("短曝节点时长应在 0 至 1e6 秒之间")
	}
	if o.SceneDuration <= 0 || o.SceneDuration > 1e9 {
		return fmt.Errorf("场景时长应在 0 至 1e9 秒之间")
	}
	if o.MaxReject < 0 || o.MaxReject > 4 {
		return fmt.Errorf("剔除上限应在 0 至 4 之间")
	}
	if len(o.Strips) < 1 || len(o.Strips) > 24 {
		return fmt.Errorf("需提供 1 至 24 块长曝试片")
	}
	perDuration := map[float64]int{}
	for _, strip := range o.Strips {
		label := strings.TrimSpace(strip.Label)
		if label == "" || len(label) > 96 || labels[label] {
			return fmt.Errorf("试片标签重复、无效")
		}
		labels[label] = true
		if strip.Duration <= o.ShortDuration || strip.Duration > 1e9 {
			return fmt.Errorf("试片 %s 的照射时长须大于短曝节点", label)
		}
		if strip.Stops < -24 || strip.Stops > 24 {
			return fmt.Errorf("试片 %s 标称曝光量超限", label)
		}
		if strip.MeterMin > strip.MeterMax || strip.MeterMin < -12 || strip.MeterMax > 12 {
			return fmt.Errorf("试片 %s 的共同测光误差范围无效", label)
		}
		for _, tol := range strip.Tolerance {
			if tol < 0 || tol > 2 {
				return fmt.Errorf("试片 %s 的读数允差应在 0 至 2 停之间", label)
			}
		}
		if !strip.Area.bounded(b) || strip.Area.Width*strip.Area.Height < 9 {
			return fmt.Errorf("试片 %s 超出图像或小于九个像素", label)
		}
		candidate := strip.Area.rect()
		for _, prior := range occupied {
			if candidate.Overlaps(prior) {
				return fmt.Errorf("试片 %s 与其他区域重叠", label)
			}
		}
		occupied = append(occupied, candidate)
		if !strip.Accept {
			perDuration[strip.Duration]++
			if perDuration[strip.Duration] > 12 {
				return fmt.Errorf("同一时长的拟合试片不超过 12 块")
			}
		}
	}
	return nil
}
