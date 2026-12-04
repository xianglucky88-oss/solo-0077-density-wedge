package product

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
	"math"
	"strings"
)

func call(p webkit.Probe, in film.Input) (film.Report, error) {
	var r film.Report
	e := p.Call("POST", endpoint, in, &r, 200)
	return r, e
}
func checks() map[string]webkit.Check {
	return map[string]webkit.Check{
		"curve": func(p webkit.Probe) error {
			var in film.Input
			if e := p.Call("GET", endpoint+"/sample", nil, &in, 200); e != nil {
				return e
			}
			out, e := call(p, in)
			if e != nil {
				return e
			}
			for _, curve := range out.Calibration.Curves {
				if len(curve) != 5 || curve[0].Stops != -3 || curve[4].Stops != 3 || curve[4].Density <= curve[0].Density {
					return fmt.Errorf("曲线节点错位")
				}
			}
			return nil
		},
		"holdout": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			for _, v := range out.Calibration.Observations[5].Residual {
				if v == nil || math.Abs(*v) > .005 {
					return fmt.Errorf("独立阶梯残差超过 0.005 停")
				}
			}
			return nil
		},
		"evidence": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			total := 0
			for _, n := range out.Counts {
				if n < 1 {
					return fmt.Errorf("演示应覆盖四类证据")
				}
				total += n
			}
			if total != out.Width*out.Height {
				return fmt.Errorf("证据没有覆盖整个场景")
			}
			return nil
		},
		"export": func(p webkit.Probe) error {
			out, e := call(p, sample())
			if e != nil {
				return e
			}
			img, e := png.Decode(bytes.NewReader(out.Positive))
			if e != nil {
				return e
			}
			if _, ok := img.(*image.RGBA64); !ok || img.Bounds().Dx() != 240 || img.Bounds().Dy() != 128 {
				return fmt.Errorf("输出位深或场景裁切错误")
			}
			return nil
		},
		"bad-curve": func(p webkit.Probe) error {
			in := sample()
			in.Steps[0].Stops, in.Steps[1].Stops = in.Steps[1].Stops, in.Steps[0].Stops
			return p.Call("POST", endpoint, in, nil, 422)
		},
		"grading": func(p webkit.Probe) error {
			var in film.Input
			if e := p.Call("GET", endpoint+"/acceptance", nil, &in, 200); e != nil {
				return e
			}
			out, e := call(p, in)
			if e != nil {
				return e
			}
			var pkg film.GradingPackage
			if e := p.Call("POST", endpoint+"/grading", in, &pkg, 200); e != nil {
				return e
			}
			if pkg.Schema != film.GradingSchema || pkg.SchemaVersion != film.GradingSchemaVersion {
				return fmt.Errorf("调色件格式标识错误：%q v%d", pkg.Schema, pkg.SchemaVersion)
			}
			if pkg.Crop != acceptCrop {
				return fmt.Errorf("调色件裁区与首次反求不一致：%+v", pkg.Crop)
			}
			if pkg.Crop.X <= 0 || pkg.Crop.Y <= 0 {
				return fmt.Errorf("验收裁区原点必须不为零，实际 %+v", pkg.Crop)
			}
			codes, err := pkg.DecodeCodes()
			if err != nil {
				return err
			}
			status, err := pkg.DecodeStatus()
			if err != nil {
				return err
			}
			n := pkg.Width * pkg.Height
			if len(codes) != n*3 || len(status) != n*3 {
				return fmt.Errorf("调色件码值/证据长度与裁区 %dx%d 不符", pkg.Width, pkg.Height)
			}
			first, err := decodeCropPNG(out.Scan)
			if err != nil {
				return err
			}
			positive, err := decodeCropPNG(pkg.PositivePNG)
			if err != nil {
				return err
			}
			if !bytes.Equal(pkg.PositivePNG, out.Positive) {
				return fmt.Errorf("调色件必须内嵌与首次成片逐字节相同的 16 位 PNG")
			}
			codeAt := func(ox, oy, ch int) (uint16, byte, uint16) {
				lx, ly := ox-pkg.Crop.X, oy-pkg.Crop.Y
				i := (ly*pkg.Width+lx)*3 + ch
				c := first.NRGBA64At(lx, ly)
				firstCode := [3]uint16{c.R, c.G, c.B}[ch]
				return codes[i], status[i], firstCode
			}
			checkMarker := func(name string, ox, oy, ch int, wantStatus byte, wantCode uint16) error {
				gotCode, gotStatus, firstCode := codeAt(ox, oy, ch)
				if gotStatus != wantStatus {
					return fmt.Errorf("%s(%d,%d) 通道%d 证据码 %d，预期 %d", name, ox, oy, ch, gotStatus, wantStatus)
				}
				if gotCode != wantCode {
					return fmt.Errorf("%s 调色件码 %d 与构造码 %d 不一致", name, gotCode, wantCode)
				}
				if d := int(gotCode) - int(firstCode); d > 1 || d < -1 {
					return fmt.Errorf("%s 查询码 %d 与首次读入 %d 相差超过一码", name, gotCode, firstCode)
				}
				return nil
			}
			// M1：红扫描触底（原码 0 <= black 256）。
			if e := checkMarker("M1红触底", acceptRedBottom.X, acceptRedBottom.Y, 0, film.StatusScanBottom, 0); e != nil {
				return e
			}
			// M1：蓝在渐变低端（1.7 停）与高端（3.0 停）均为标尺内可信，
			// 且码值等于共用传输模型的构造码。
			if e := checkMarker("M1蓝渐变低", acceptRedBottom.X, acceptRedBottom.Y, 2, film.StatusSupported, acceptCode(2, 1.7)); e != nil {
				return e
			}
			blueHighX := acceptRedBottom.X + acceptRedBottom.Width - 1
			if e := checkMarker("M1蓝渐变高", blueHighX, acceptRedBottom.Y, 2, film.StatusSupported, acceptCode(2, 3.0)); e != nil {
				return e
			}
			// M2：相邻绿块扫描触顶（原码 65535 >= white 65280）。
			if e := checkMarker("M2绿触顶", acceptGreenTop.X, acceptGreenTop.Y, 1, film.StatusScanTop, 65535); e != nil {
				return e
			}
			// M3/M4：尺上、尺下，且扫描码仍在黑白位之间。
			if e := checkMarker("M3尺上", acceptAbove.X, acceptAbove.Y, 0, film.StatusAbove, acceptCode(0, 3.7)); e != nil {
				return e
			}
			if e := checkMarker("M4尺下", acceptBelow.X, acceptBelow.Y, 2, film.StatusBelow, acceptCode(2, -4.3)); e != nil {
				return e
			}
			// 原显示设置 [-2,1.5] 下，M1 整块蓝通道必须全部压成显示白档；
			// 这是显示边界档，不得作为扫描读数（其证据码上面已验为可信）。
			for y := acceptRedBottom.Y; y < acceptRedBottom.Y+acceptRedBottom.Height; y++ {
				for x := acceptRedBottom.X; x < acceptRedBottom.X+acceptRedBottom.Width; x++ {
					lx, ly := x-pkg.Crop.X, y-pkg.Crop.Y
					if b := positive.NRGBA64At(lx, ly).B; b != 65535 {
						return fmt.Errorf("M1 蓝通道在原显示下应压白，(%d,%d) 为 %d", x, y, b)
					}
				}
			}
			// 全裁区扫描：凡标尺内且未触顶触底，查询码与首次读入相差至多一码。
			for ly := 0; ly < pkg.Height; ly++ {
				for lx := 0; lx < pkg.Width; lx++ {
					c := first.NRGBA64At(lx, ly)
					firstCodes := [3]uint16{c.R, c.G, c.B}
					for ch := 0; ch < 3; ch++ {
						i := (ly*pkg.Width+lx)*3 + ch
						if status[i] == film.StatusSupported {
							if d := int(codes[i]) - int(firstCodes[ch]); d > 1 || d < -1 {
								return fmt.Errorf("标尺内像素 (%d,%d) 通道%d 码差 %d", lx, ly, ch, d)
							}
						}
					}
				}
			}
			// 包内证据计数必须与首次报告的逐通道分类一致（触顶+触底=触界）。
			var got [3][5]int
			for i, st := range status {
				got[i%3][st]++
			}
			for ch := 0; ch < 3; ch++ {
				if got[ch][film.StatusSupported] != out.ChannelCounts[ch][film.Supported] ||
					got[ch][film.StatusBelow] != out.ChannelCounts[ch][film.Below] ||
					got[ch][film.StatusAbove] != out.ChannelCounts[ch][film.Above] ||
					got[ch][film.StatusScanBottom]+got[ch][film.StatusScanTop] != out.ChannelCounts[ch][film.Clipped] {
					return fmt.Errorf("通道 %d 调色件证据计数与首次报告不一致", ch+1)
				}
			}
			// 单文件 HTML 调色件必须可经生产入口下载且内联查看器与数据包。
			st, body, e := p.CallBytes("POST", endpoint+"/grading?format=html", in)
			if e != nil {
				return e
			}
			if st != 200 {
				return fmt.Errorf("HTML 调色件状态 %d：%s", st, body)
			}
			text := string(body)
			for _, want := range []string{"<!doctype html>", "__GRADING_PACKAGE_B64__", "grading-root", "bootStandalone", "density-wedge/grading-package"} {
				if !strings.Contains(text, want) {
					return fmt.Errorf("HTML 调色件缺少 %q", want)
				}
			}
			return nil
		},
	}
}
