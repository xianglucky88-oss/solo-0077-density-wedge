package film

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
)

// 调色件（grading package）的格式标识。该件自包含首次反求裁区的全部
// 原扫描整数码、逐通道证据、原校准曲线与首次成片 PNG，接手人无需原扫描
// 文件、工单或阶梯图即可在工作台独立重开。
const (
	GradingSchema        = "density-wedge/grading-package"
	GradingSchemaVersion = 1
	GradingArtifactName  = "胶片调色件.html"
)

// 包内逐通道证据码。前四种与产品语言一一对应：标尺内可信、尺下、尺上、
// 扫描触底、扫描触顶。显示映射产生的 0/65535 边界档不是这里的证据。
const (
	StatusSupported   byte = 0 // 标尺内且扫描未触顶触底
	StatusBelow       byte = 1 // 尺下（密度低于拟合标尺低端）
	StatusAbove       byte = 2 // 尺上（密度高于拟合标尺高端）
	StatusScanBottom  byte = 3 // 扫描触底：原码 <= black
	StatusScanTop     byte = 4 // 扫描触顶：原码 >= white
)

// GradingPackage 是可下载、可由工作台独立重开的调色件数据。
// Codes 为裁区行优先、每像素 RGB 交错的 uint16 小端 Base64；
// Status 为同序的逐通道证据码 Base64；PositivePNG 是首次成片的
// 原始 16 位 PNG 字节（JSON 中自动 Base64），用于原设置下逐像素复原。
type GradingPackage struct {
	Schema        string      `json:"schema"`
	SchemaVersion int         `json:"schema_version"`
	Title         string      `json:"title"`
	Crop          Rect        `json:"crop"`
	ScanWidth     int         `json:"scan_width"`
	ScanHeight    int         `json:"scan_height"`
	Black         uint16      `json:"black"`
	White         uint16      `json:"white"`
	DisplayMin    float64     `json:"display_min"`
	DisplayMax    float64     `json:"display_max"`
	Calibration   Calibration `json:"calibration"`
	Width         int         `json:"width"`
	Height        int         `json:"height"`
	Codes         string      `json:"codes"`
	Status        string      `json:"status"`
	PositivePNG   []byte      `json:"positive_png"`
	EvidencePNG   []byte      `json:"evidence_png,omitempty"`
}

// BuildGradingPackage 用首次反求的输入与报告组装自包含调色件。
// 码值与证据直接取自 invert 记录的首次读入，不经显示映射或 PNG 往返。
func BuildGradingPackage(in Input, r Report) (GradingPackage, error) {
	var codeBuf bytes.Buffer
	codeBuf.Grow(len(r.Codes) * 2)
	for _, code := range r.Codes {
		if err := binary.Write(&codeBuf, binary.LittleEndian, code); err != nil {
			return GradingPackage{}, err
		}
	}
	return GradingPackage{
		Schema:        GradingSchema,
		SchemaVersion: GradingSchemaVersion,
		Title:         "负片反求正片 · 调色件",
		Crop:          r.Crop,
		ScanWidth:     r.ScanWidth,
		ScanHeight:    r.ScanHeight,
		Black:         in.Black,
		White:         in.White,
		DisplayMin:    r.DisplayMin,
		DisplayMax:    r.DisplayMax,
		Calibration:   r.Calibration,
		Width:         r.Width,
		Height:        r.Height,
		Codes:         base64.StdEncoding.EncodeToString(codeBuf.Bytes()),
		Status:        base64.StdEncoding.EncodeToString(r.Status),
		PositivePNG:   r.Positive,
		EvidencePNG:   r.Evidence,
	}, nil
}

// DecodeCodes 把包内码值还原为行优先 RGB 交错的 uint16 切片。
func (p GradingPackage) DecodeCodes() ([]uint16, error) {
	raw, err := base64.StdEncoding.DecodeString(p.Codes)
	if err != nil {
		return nil, err
	}
	codes := make([]uint16, len(raw)/2)
	for i := range codes {
		codes[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return codes, nil
}

// DecodeStatus 还原包内逐通道证据码。
func (p GradingPackage) DecodeStatus() ([]byte, error) {
	return base64.StdEncoding.DecodeString(p.Status)
}
