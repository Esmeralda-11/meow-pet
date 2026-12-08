package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	weCellW = 192
	weCellH = 208
)

type WorkshopHTTPStatusError struct {
	Status int
	Code   string
	Msg    string
}

func (e *WorkshopHTTPStatusError) Error() string { return e.Msg }

func newWorkshopErr(status int, code, msg string) *WorkshopHTTPStatusError {
	return &WorkshopHTTPStatusError{Status: status, Code: code, Msg: msg}
}

type weRowSpec struct {
	Row    int
	Code   string
	Name   string
	Cols   int
	StartC int
}

var weRowSpecs = map[string]weRowSpec{
	"R00": {0, "R00", "待机眨眼", 6, 0},
	"R01": {1, "R01", "向右走动", 8, 0},
	"R02": {2, "R02", "向左走动", 8, 0},
	"R03": {3, "R03", "举爪招手", 4, 0},
	"R04": {4, "R04", "跳跃腾空", 5, 0},
	"R04H": {4, "R04H", "拎起摆动", 3, 5},
	"R4B": {4, "R4B", "拎起摆动", 3, 5},
	"R05": {5, "R05", "晕眩困惑", 8, 0},
	"R06": {6, "R06", "蜷缩趴睡", 6, 0},
	"R07": {7, "R07", "扑玩毛线", 6, 0},
	"R08": {8, "R08", "专注审阅", 6, 0},
	"R09": {9, "R09", "视线跟随上", 8, 0},
	"R10": {10, "R10", "视线跟随下", 8, 0},
}

func resolveWeRowSpec(row int, rowCode string) weRowSpec {
	if spec, ok := weRowSpecs[strings.ToUpper(strings.TrimSpace(rowCode))]; ok {
		return spec
	}
	for _, spec := range weRowSpecs {
		if spec.Row == row && spec.StartC == 0 {
			return spec
		}
	}
	return weRowSpec{Row: clampInt(row, 0, 10), Code: fmt.Sprintf("R%02d", clampInt(row, 0, 10)), Name: "动作行", Cols: 6, StartC: 0}
}

type fineBatchMeta struct {
	Title string
	Cells [4][2]int // (row, col) in dahei 8x11 for pose guide
	Poses [4][2]string
}

var fineStageBatches = map[int]fineBatchMeta{
	1: {
		Title: "基础与走动",
		Cells: [4][2]int{{0, 0}, {0, 2}, {1, 2}, {2, 2}},
		Poses: [4][2]string{
			{"左上 · 待机睁眼", "正面端坐待机（睁眼注视，双前爪稳踩地面）"},
			{"右上 · 温柔眨眼", "正面温柔眨眼（闭眼或半眯笑眼，躯干与左上一致）"},
			{"左下 · 向右走", "向右走侧身（面朝右方，如实展示右侧身花纹）"},
			{"右下 · 向左走", "向左走侧身（面朝左方，如实展示左侧身花纹，严禁水平镜像）"},
		},
	},
	2: {
		Title: "互动与动态",
		Cells: [4][2]int{{3, 2}, {4, 2}, {4, 5}, {5, 5}},
		Poses: [4][2]string{
			{"左上 · 举爪招手", "正面端坐举爪打招呼"},
			{"右上 · 腾空跳跃", "蓄力跃起四爪离地腾空跳"},
			{"左下 · 拎起垂挂", "被无形拎起后颈自然竖直垂挂（四爪下垂，勿画人手或绳子）"},
			{"右下 · 困惑歪头", "正面端坐晕眩或好奇歪头（勿画符号气泡）"},
		},
	},
	3: {
		Title: "工作与小憩",
		Cells: [4][2]int{{6, 2}, {7, 1}, {8, 2}, {9, 1}},
		Poses: [4][2]string{
			{"左上 · 蜷缩趴睡", "低伏地面团成横向椭圆闭眼趴睡"},
			{"右上 · 扑玩毛线", "俯身双爪开心扑玩毛线球（工作态）"},
			{"左下 · 低头审阅", "正面端坐微低头专注审阅阅读"},
			{"右下 · 好奇注视", "正面端坐抬头向上或侧望好奇神情"},
		},
	},
}

type cartoonSession struct {
	ID            string
	CatName       string
	Layout        string
	Cols          int
	Rows          int
	Sheet         *image.NRGBA
	Thumb         *image.NRGBA
	Batch1Lock    *image.NRGBA
	Batches       map[int][4]*image.NRGBA
	BatchPreviews map[string]string
	UpdatedAt     time.Time
}

type rowRedrawSession struct {
	ID        string
	PackID    string
	VariantID string
	Spec      weRowSpec
	Cells     []*image.NRGBA
	UpdatedAt time.Time
}

type WorkshopEngine struct {
	store       *PackStore
	mu          sync.Mutex
	sessions    map[string]*cartoonSession
	rowSessions map[string]*rowRedrawSession
}

func NewWorkshopEngine(store *PackStore) *WorkshopEngine {
	return &WorkshopEngine{
		store:       store,
		sessions:    make(map[string]*cartoonSession),
		rowSessions: make(map[string]*rowRedrawSession),
	}
}

// ---------------------------------------------------------------------------
// 1. 基础图像编解码与几何工具（供 cutout.go 与本引擎共用）
// ---------------------------------------------------------------------------

func weRandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func weToNRGBA(src image.Image) *image.NRGBA {
	if im, ok := src.(*image.NRGBA); ok && im.Rect.Min == (image.Point{}) {
		return im
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func weCloneNRGBA(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	copy(dst.Pix, src.Pix)
	return dst
}

func weEncodePNG(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func weEncodeDataURL(im image.Image, maxDim int) (string, error) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	out := im
	if maxDim > 0 && maxInt(w, h) > maxDim {
		sc := float64(maxDim) / float64(maxInt(w, h))
		nw, nh := maxInt(1, int(math.Round(float64(w)*sc))), maxInt(1, int(math.Round(float64(h)*sc)))
		dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
		xdraw.BiLinear.Scale(dst, dst.Bounds(), im, b, xdraw.Over, nil)
		out = dst
	}
	raw, err := weEncodePNG(out)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), nil
}

func weDecodeImageFromBase64(raw string) (*image.NRGBA, []byte, error) {
	b, _, err := decodeBase64Payload(raw)
	if err != nil {
		return nil, nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, fmt.Errorf("无法解析图片: %w", err)
	}
	return weToNRGBA(im), b, nil
}

func weCountOpaquePixels(im *image.NRGBA) int {
	cnt := 0
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] > 24 {
			cnt++
		}
	}
	return cnt
}

func weStripThinGridLines(im *image.NRGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if w < 32 || h < 32 {
		return
	}
	// 仅清掉贯穿 >=92% 宽/高的极细单色网格线（1~3px）
	clearRows := make([]bool, h)
	for y := 0; y < h; y++ {
		opaque, row := 0, y*im.Stride
		for x := 0; x < w; x++ {
			if im.Pix[row+x*4+3] > 24 {
				opaque++
			}
		}
		if float64(opaque)/float64(w) >= 0.92 {
			clearRows[y] = true
		}
	}
	for y := 0; y < h; y++ {
		if !clearRows[y] {
			continue
		}
		run := 0
		for y+run < h && clearRows[y+run] {
			run++
		}
		if run <= 4 {
			for k := 0; k < run; k++ {
				clear(im.Pix[(y+k)*im.Stride : (y+k)*im.Stride+w*4])
			}
		}
		y += run
	}
	clearCols := make([]bool, w)
	for x := 0; x < w; x++ {
		opaque := 0
		for y := 0; y < h; y++ {
			if im.Pix[y*im.Stride+x*4+3] > 24 {
				opaque++
			}
		}
		if float64(opaque)/float64(h) >= 0.92 {
			clearCols[x] = true
		}
	}
	for x := 0; x < w; x++ {
		if !clearCols[x] {
			continue
		}
		run := 0
		for x+run < w && clearCols[x+run] {
			run++
		}
		if run <= 4 {
			for k := 0; k < run; k++ {
				for y := 0; y < h; y++ {
					p := y*im.Stride + (x+k)*4
					clear(im.Pix[p : p+4])
				}
			}
		}
		x += run
	}
}

func weCropSubNRGBA(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	r = r.Intersect(src.Bounds())
	if r.Empty() {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, r.Min, xdraw.Src)
	return dst
}

func weCropSub(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	return weCropSubNRGBA(src, r)
}

func weForegroundBBox(im *image.NRGBA, alphaThresh uint8) (image.Rectangle, int) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	x0, y0, x1, y1, cnt := w, h, -1, -1, 0
	for y := 0; y < h; y++ {
		row := y * im.Stride
		for x := 0; x < w; x++ {
			if im.Pix[row+x*4+3] > alphaThresh {
				cnt++
				if x < x0 {
					x0 = x
				}
				if x > x1 {
					x1 = x
				}
				if y < y0 {
					y0 = y
				}
				if y > y1 {
					y1 = y
				}
			}
		}
	}
	if cnt == 0 {
		return image.Rect(0, 0, w, h), 0
	}
	return image.Rect(x0, y0, x1+1, y1+1), cnt
}

func weCropTight(im *image.NRGBA) *image.NRGBA {
	r, cnt := weForegroundBBox(im, 20)
	if cnt == 0 {
		return im
	}
	return weCropSub(im, r)
}

func weFlipH(src *image.NRGBA) *image.NRGBA {
	dst := weCloneNRGBA(src)
	flipHorizontalNRGBA(dst)
	return dst
}

func weFitCentered(tight *image.NRGBA, boxW, boxH, pad int, bottomAlign bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, boxW, boxH))
	sw, sh := tight.Bounds().Dx(), tight.Bounds().Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}
	availW := float64(maxInt(1, boxW-pad*2))
	availH := float64(maxInt(1, boxH-pad*2))
	sc := math.Min(availW/float64(sw), availH/float64(sh))
	tw, th := maxInt(1, int(math.Round(float64(sw)*sc))), maxInt(1, int(math.Round(float64(sh)*sc)))
	ox := (boxW - tw) / 2
	oy := (boxH - th) / 2
	if bottomAlign {
		oy = boxH - pad - th
	}
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+tw, oy+th), tight, tight.Bounds(), xdraw.Over, nil)
	return dst
}

func weOnWhite(src *image.NRGBA, w, h, pad int) *image.NRGBA {
	bg := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(bg.Pix); i += 4 {
		bg.Pix[i], bg.Pix[i+1], bg.Pix[i+2], bg.Pix[i+3] = 255, 255, 255, 255
	}
	fit := weFitCentered(weCropTight(src), w, h, pad, false)
	xdraw.Draw(bg, bg.Bounds(), fit, image.Point{}, xdraw.Over)
	return bg
}

type cellTF struct {
	poseIdx int
	sx, sy  float64 // 相对缩放
	dx, dy  float64 // 像素位移（Y 向下）
	rotDeg  float64 // 顺时针旋转角度
	flipH   bool
	topPin  bool // true = 顶部对齐（拎起）
}

// weRenderCell 表驱动仿射渲染单格（统一 4x3 与 8x11 合成，彻底消灭千行手写循环）
func weRenderCell(tight *image.NRGBA, tf cellTF) *image.NRGBA {
	if tight == nil {
		return image.NewNRGBA(image.Rect(0, 0, weCellW, weCellH))
	}
	src := tight
	if tf.flipH {
		src = weFlipH(src)
	}
	sx, sy := tf.sx, tf.sy
	if sx <= 0 {
		sx = 1
	}
	if sy <= 0 {
		sy = 1
	}
	base := weFitCentered(src, weCellW, weCellH, 14, !tf.topPin)
	if math.Abs(sx-1) < 0.005 && math.Abs(sy-1) < 0.005 && math.Abs(tf.dx) < 0.5 && math.Abs(tf.dy) < 0.5 && math.Abs(tf.rotDeg) < 0.2 {
		return base
	}
	dst := image.NewNRGBA(image.Rect(0, 0, weCellW, weCellH))
	ax, ay := float64(weCellW)*0.5, float64(weCellH)-14.0
	if tf.topPin {
		ay = 22.0
	}
	rad := -tf.rotDeg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < weCellH; y++ {
		for x := 0; x < weCellW; x++ {
			px := float64(x) - ax - tf.dx
			py := float64(y) - ay - tf.dy
			rx := (px*cosR - py*sinR) / sx
			ry := (px*sinR + py*cosR) / sy
			u, v := rx+ax, ry+ay
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= weCellW-1 || iv >= weCellH-1 {
				continue
			}
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*base.Stride + iu*4
			p10, p01, p11 := p00+4, p00+base.Stride, p00+base.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a := w00*float64(base.Pix[p00+3]) + w10*float64(base.Pix[p10+3]) + w01*float64(base.Pix[p01+3]) + w11*float64(base.Pix[p11+3])
			if a < 1.0 {
				continue
			}
			var rgba [3]uint8
			for k := 0; k < 3; k++ {
				num := w00*float64(base.Pix[p00+k])*float64(base.Pix[p00+3]) +
					w10*float64(base.Pix[p10+k])*float64(base.Pix[p10+3]) +
					w01*float64(base.Pix[p01+k])*float64(base.Pix[p01+3]) +
					w11*float64(base.Pix[p11+k])*float64(base.Pix[p11+3])
				rgba[k] = uint8(clampFloat(math.Round(num/a), 0, 255))
			}
			di := y*dst.Stride + x*4
			dst.Pix[di], dst.Pix[di+1], dst.Pix[di+2], dst.Pix[di+3] = rgba[0], rgba[1], rgba[2], uint8(clampFloat(math.Round(a), 0, 255))
		}
	}
	return dst
}

func wePasteCell(sheet *image.NRGBA, col, row int, cell *image.NRGBA) {
	r := image.Rect(col*weCellW, row*weCellH, (col+1)*weCellW, (row+1)*weCellH)
	xdraw.Draw(sheet, r, cell, image.Point{}, xdraw.Src)
}

// ---------------------------------------------------------------------------
// 2. 照片分析与零 AI「保留原照」动态合成（/api/workshop/analyze & /synthesize）
// ---------------------------------------------------------------------------

type uploadedPhoto struct {
	Name       string
	Raw        *image.NRGBA
	Cut        *image.NRGBA
	Role       string
	RoleLabel  string
}

var roleLabelMap = map[string]string{
	"front": "正面", "left": "左侧面", "right": "右侧面",
	"back": "背面", "top": "俯拍", "sit": "端坐", "sleep": "趴睡",
}

func normalizeRoleKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "" || s == "auto":
		return ""
	case strings.Contains(s, "left") || strings.Contains(s, "左"):
		return "left"
	case strings.Contains(s, "right") || strings.Contains(s, "右"):
		return "right"
	case strings.Contains(s, "sleep") || strings.Contains(s, "睡") || strings.Contains(s, "躺"):
		return "sleep"
	case strings.Contains(s, "sit") || strings.Contains(s, "坐"):
		return "sit"
	case strings.Contains(s, "back") || strings.Contains(s, "背"):
		return "back"
	case strings.Contains(s, "top") || strings.Contains(s, "俯"):
		return "top"
	case strings.Contains(s, "front") || strings.Contains(s, "正") || strings.Contains(s, "脸"):
		return "front"
	default:
		return "front"
	}
}

func inferPhotoRole(cut *image.NRGBA, idx int, hint, name string) string {
	if k := normalizeRoleKey(hint); k != "" {
		return k
	}
	if k := normalizeRoleKey(name); k != "" {
		return k
	}
	b := weCropTight(cut).Bounds()
	aspect := float64(b.Dx()) / float64(maxInt(1, b.Dy()))
	if aspect >= 1.38 {
		if idx%2 == 1 {
			return "sleep"
		}
		return "right"
	}
	if idx == 1 && aspect >= 1.08 {
		return "right"
	}
	if idx == 2 && aspect >= 1.08 {
		return "left"
	}
	return "front"
}

func parseUploadedPhotos(body map[string]any) ([]uploadedPhoto, error) {
	var out []uploadedPhoto
	addOne := func(name, b64, hint string) {
		im, _, err := weDecodeImageFromBase64(b64)
		if err != nil {
			return
		}
		cut := smartCutoutImage(im)
		role := inferPhotoRole(cut, len(out), hint, name)
		lbl := roleLabelMap[role]
		if lbl == "" {
			lbl = "正面"
		}
		out = append(out, uploadedPhoto{Name: name, Raw: im, Cut: cut, Role: role, RoleLabel: lbl})
	}
	if files, ok := body["files"].([]any); ok {
		for i, it := range files {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			b64, _ := m["dataUrl"].(string)
			if b64 == "" {
				b64, _ = m["imageDataUrl"].(string)
			}
			if b64 == "" {
				b64, _ = m["base64"].(string)
			}
			name, _ := m["name"].(string)
			if name == "" {
				name = fmt.Sprintf("cat-%d.png", i+1)
			}
			hint, _ := m["manualRole"].(string)
			if hint == "" {
				hint, _ = m["roleHint"].(string)
			}
			addOne(name, b64, hint)
		}
	}
	if len(out) == 0 {
		if facets, ok := body["facets"].(map[string]any); ok {
			for roleKey, val := range facets {
				if roleKey == "flipSide" {
					continue
				}
				arr, ok := val.([]any)
				if !ok {
					continue
				}
				for i, item := range arr {
					if s, ok := item.(string); ok {
						addOne(fmt.Sprintf("%s-%d.png", roleKey, i+1), s, roleKey)
					} else if m, ok := item.(map[string]any); ok {
						b64, _ := m["dataUrl"].(string)
						addOne(fmt.Sprintf("%s-%d.png", roleKey, i+1), b64, roleKey)
					}
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, newWorkshopErr(http.StatusBadRequest, "NO_PHOTOS", "请先添加至少 1 张猫咪照片")
	}
	return out, nil
}

func extractDominantColor(photos []uploadedPhoto) string {
	var sr, sg, sb, cnt float64
	for _, p := range photos {
		t := weCropTight(p.Cut)
		w, h := t.Bounds().Dx(), t.Bounds().Dy()
		step := maxInt(1, minInt(w, h)/24)
		for y := 0; y < h; y += step {
			for x := 0; x < w; x += step {
				off := y*t.Stride + x*4
				if t.Pix[off+3] > 180 {
					sr += float64(t.Pix[off])
					sg += float64(t.Pix[off+1])
					sb += float64(t.Pix[off+2])
					cnt++
				}
			}
		}
	}
	if cnt < 1 {
		return "#0d7a4f"
	}
	return fmt.Sprintf("#%02x%02x%02x",
		clampInt(int(math.Round(sr/cnt)), 20, 235),
		clampInt(int(math.Round(sg/cnt)), 20, 235),
		clampInt(int(math.Round(sb/cnt)), 20, 235))
}

func (e *WorkshopEngine) AnalyzePhotos(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "照片分析参数无效")
	}
	photos, err := parseUploadedPhotos(body)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(photos))
	for _, p := range photos {
		prev := weFitCentered(weCropTight(p.Cut), 160, 160, 10, false)
		durl, _ := weEncodeDataURL(prev, 160)
		items = append(items, map[string]any{
			"name":           p.Name,
			"role":           p.Role,
			"autoRole":       p.Role,
			"roleLabel":      p.RoleLabel,
			"autoRoleLabel":  p.RoleLabel,
			"previewDataUrl": durl,
		})
	}
	return map[string]any{
		"ok":             true,
		"items":          items,
		"suggestedColor": extractDominantColor(photos),
		"modeLabel":      fmt.Sprintf("已就绪 · %d 张照片", len(photos)),
		"warnings":       []string{},
	}, nil
}

func (e *WorkshopEngine) SynthesizePhotos(raw []byte) (PetPack, PetVariant, map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return PetPack{}, PetVariant{}, nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "合成参数无效")
	}
	photos, err := parseUploadedPhotos(body)
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}
	pick := func(roles ...string) *image.NRGBA {
		for _, want := range roles {
			for _, p := range photos {
				if p.Role == want {
					return weCropTight(p.Cut)
				}
			}
		}
		return weCropTight(photos[0].Cut)
	}
	front := pick("front", "sit")
	side := pick("right", "left", "front")
	sleep := pick("sleep", "sit", "front")

	// 表驱动生成 compact-4x3（768x624）
	poses := []*image.NRGBA{front, side, sleep}
	grid := [3][4]cellTF{
		{
			{0, 1.00, 1.00, 0, 0, 0, false, false},
			{0, 1.03, 0.96, 0, 3, 0, false, false},
			{0, 0.94, 1.07, 0, -14, -4, false, false},
			{0, 0.92, 1.06, 0, 0, 8, false, true},
		},
		{
			{1, 1.00, 1.00, -4, 0, 2, false, false},
			{1, 1.02, 0.97, 2, -6, 5, false, false},
			{1, 1.00, 1.00, 5, 0, 1, false, false},
			{1, 0.98, 1.02, -1, -5, -3, false, false},
		},
		{
			{0, 1.02, 0.98, 0, 2, -2, false, false},
			{0, 0.99, 1.01, 0, 0, 2, false, false},
			{2, 1.04, 0.90, 0, 6, 0, false, false},
			{2, 1.06, 0.87, 0, 8, 0, false, false},
		},
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, weCellW*4, weCellH*3))
	for r := 0; r < 3; r++ {
		for c := 0; c < 4; c++ {
			wePasteCell(sheet, c, r, weRenderCell(poses[grid[r][c].poseIdx], grid[r][c]))
		}
	}
	pngBytes, err := weEncodePNG(sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}
	thumbBytes, _ := weEncodePNG(weFitCentered(front, 128, 128, 8, false))

	packID, _ := body["packId"].(string)
	if packID == "__new__" {
		packID = ""
	}
	packName, _ := body["packName"].(string)
	varName, _ := body["variantName"].(string)
	if varName == "" {
		varName, _ = body["name"].(string)
	}
	col, _ := body["color"].(string)
	if col == "" {
		col = extractDominantColor(photos)
	}
	asym := true
	if v, ok := body["asymmetric"].(bool); ok {
		asym = v
	}
	activate := true
	if v, ok := body["activate"].(bool); ok {
		activate = v
	}
	pack, variant, err := e.store.ImportSprite(ImportSpriteRequest{
		PackID:            packID,
		PackName:          packName,
		VariantName:       varName,
		Color:             col,
		Layout:            "compact-4x3",
		FrameWidth:        weCellW,
		FrameHeight:       weCellH,
		Cols:              4,
		Rows:              3,
		Asymmetric:        asym,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(pngBytes),
		ThumbBase64:       base64.StdEncoding.EncodeToString(thumbBytes),
		Activate:          activate,
	})
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}
	return pack, variant, map[string]any{"ok": true, "pack": pack, "variant": variant, "packs": e.store.Packs()}, nil
}

// ---------------------------------------------------------------------------
// 3. 3 组 2×2 分批精绘 & 极速卡通（prepare-bundle / import-result / generate / commit）
// ---------------------------------------------------------------------------

func parseFineBatchParams(body map[string]any) (mode string, batchIndex, batchTotal int) {
	mode = strings.ToLower(strings.TrimSpace(strFromAny(body["mode"])))
	bt := intFromAny(body["batchTotal"], 0)
	bi := intFromAny(body["batchIndex"], 1)
	if bt == 3 || (mode == "full" && bi >= 1 && bi <= 3) {
		return "full", clampInt(bi, 1, 3), 3
	}
	if mode == "full" {
		return "full", 1, 3
	}
	return "fast", 1, 1
}

func (e *WorkshopEngine) getOrCreateSession(rawID, catName string) *cartoonSession {
	e.mu.Lock()
	defer e.mu.Unlock()
	sid := strings.TrimSpace(rawID)
	if !IsValidIdentifier(sid) {
		sid = "cs-" + weRandomHex(6)
	}
	if s, ok := e.sessions[sid]; ok {
		if catName != "" {
			s.CatName = catName
		}
		s.UpdatedAt = time.Now()
		return s
	}
	s := &cartoonSession{
		ID:            sid,
		CatName:       catName,
		Batches:       make(map[int][4]*image.NRGBA),
		BatchPreviews: make(map[string]string),
		UpdatedAt:     time.Now(),
	}
	e.sessions[sid] = s
	return s
}

func (e *WorkshopEngine) loadDaheiSheet() *image.NRGBA {
	if raw, ok := e.store.ReadTemplateBytes("dahei", "spritesheet.webp"); ok {
		if im, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
			return weToNRGBA(im)
		}
	}
	return nil
}

func (e *WorkshopEngine) renderPoseGuide2x2(batchIndex int) *image.NRGBA {
	meta, ok := fineStageBatches[batchIndex]
	if !ok {
		meta = fineStageBatches[1]
	}
	sheet := e.loadDaheiSheet()
	out := image.NewNRGBA(image.Rect(0, 0, 768, 768))
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = 255, 255, 255, 255
	}
	if sheet == nil {
		return out
	}
	cw, ch := maxInt(1, sheet.Bounds().Dx()/8), maxInt(1, sheet.Bounds().Dy()/11)
	for i, rc := range meta.Cells {
		cell := weCropSub(sheet, image.Rect(rc[1]*cw, rc[0]*ch, (rc[1]+1)*cw, (rc[0]+1)*ch))
		// 去色灰阶化作为纯姿态结构参考，防止大黑毛色干扰新猫花纹
		gray := weCloneNRGBA(cell)
		for p := 0; p < len(gray.Pix); p += 4 {
			if gray.Pix[p+3] > 0 {
				lum := uint8(clampFloat(0.299*float64(gray.Pix[p])+0.587*float64(gray.Pix[p+1])+0.114*float64(gray.Pix[p+2])+38, 60, 225))
				gray.Pix[p], gray.Pix[p+1], gray.Pix[p+2] = lum, lum, lum
			}
		}
		fit := weFitCentered(weCropTight(gray), 384, 384, 24, false)
		ox, oy := (i%2)*384, (i/2)*384
		xdraw.Draw(out, image.Rect(ox, oy, ox+384, oy+384), fit, image.Point{}, xdraw.Over)
	}
	return out
}

func renderMultiPhotoCollage(photos []uploadedPhoto) *image.NRGBA {
	n := minInt(len(photos), 9)
	cols := 2
	if n == 1 {
		cols = 1
	} else if n >= 5 {
		cols = 3
	}
	rows := (n + cols - 1) / cols
	tile, pad := 360, 18
	w, h := cols*tile+(cols+1)*pad, rows*tile+(rows+1)*pad
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(canvas.Pix); i += 4 {
		canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2], canvas.Pix[i+3] = 248, 249, 251, 255
	}
	for i := 0; i < n; i++ {
		ox := pad + (i%cols)*(tile+pad)
		oy := pad + (i/cols)*(tile+pad)
		fit := weFitCentered(photos[i].Raw, tile, tile, 8, false)
		xdraw.Draw(canvas, image.Rect(ox, oy, ox+tile, oy+tile), fit, image.Point{}, xdraw.Over)
	}
	return canvas
}

func (e *WorkshopEngine) resolveStyleCard(raw any) (*image.NRGBA, string, string, bool) {
	m, _ := raw.(map[string]any)
	kind := strings.ToLower(strings.TrimSpace(strFromAny(m["type"])))
	styleText := strings.TrimSpace(strFromAny(m["styleText"]))
	if kind == "text-only" || kind == "text" || kind == "none" {
		return nil, "自定义画风", styleText, false
	}
	if kind == "custom" {
		if b64 := strFromAny(m["dataUrl"]); b64 != "" {
			if im, _, err := weDecodeImageFromBase64(b64); err == nil {
				return weOnWhite(im, 512, 512, 24), "自定义参考图", styleText, true
			}
		}
		return nil, "自定义画风", styleText, false
	}
	if kind == "variant" {
		pid, vid := strFromAny(m["packId"]), strFromAny(m["variantId"])
		if p, v, rawBytes := e.store.ResolveVariant(pid, vid); len(rawBytes) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(rawBytes)); err == nil {
				nr := weToNRGBA(im)
				cw, ch := maxInt(1, nr.Bounds().Dx()/maxInt(1, v.Cols)), maxInt(1, nr.Bounds().Dy()/maxInt(1, v.Rows))
				return weOnWhite(weCropSub(nr, image.Rect(0, 0, cw, ch)), 512, 512, 24), p.Name + "·" + v.Name, styleText, true
			}
		}
	}
	if sheet := e.loadDaheiSheet(); sheet != nil {
		cw, ch := sheet.Bounds().Dx()/8, sheet.Bounds().Dy()/11
		return weOnWhite(weCropSub(sheet, image.Rect(0, 0, cw, ch)), 512, 512, 24), "大黑", styleText, true
	}
	return nil, "大黑", styleText, false
}

func buildBatchPrompt(catName, trait, styleLabel, styleText string, hasStyleImg, anchorFromBatch1 bool, batchIndex, batchTotal int) string {
	if catName == "" {
		catName = "猫咪"
	}
	var sb strings.Builder
	if batchTotal == 3 {
		meta := fineStageBatches[batchIndex]
		if anchorFromBatch1 && batchIndex >= 2 {
			fmt.Fprintf(&sb, "请严格锁定图 1 中「%s」定稿卡通猫的画风、头身比、脸部斑点、左右花纹与瞳色（100%% 保持同一只猫），动作姿势参照图 2，绘制第 %d/3 组「%s」四宫格（2 列 × 2 行，无边框纯白底，无文字水印）：\n", catName, batchIndex, meta.Title)
		} else if hasStyleImg {
			fmt.Fprintf(&sb, "请参照图 1「%s」的画风与头身比例，把图 2 的真实猫咪「%s」画成第 %d/3 组「%s」四宫格（2 列 × 2 行，无边框纯白底，无文字水印）：\n", styleLabel, catName, batchIndex, meta.Title)
		} else {
			fmt.Fprintf(&sb, "请按「%s」画风把图 1 的真实猫咪「%s」画成第 %d/3 组「%s」四宫格（2 列 × 2 行，无边框纯白底，无文字水印）：\n", styleText, catName, batchIndex, meta.Title)
		}
		for _, p := range meta.Poses {
			fmt.Fprintf(&sb, "- %s：%s\n", p[0], p[1])
		}
	} else {
		if hasStyleImg {
			fmt.Fprintf(&sb, "请参照图 1「%s」的画风与头身比例，把图 2 的「%s」画成无边框纯白底四宫格（2 列 × 2 行）：\n", styleLabel, catName)
		} else {
			fmt.Fprintf(&sb, "请按「%s」画风把图 1 的「%s」画成无边框纯白底四宫格（2 列 × 2 行）：\n", styleText, catName)
		}
		sb.WriteString("- 左上：正面端坐待机（睁眼）；右上：向右走侧身；左下：举爪招手；右下：蜷缩趴睡（闭眼）。\n")
	}
	sb.WriteString("- 【防画错铁律】逐张核对照片花纹，破除左右对称，保留脸部斑点、四爪各自色块、瞳色与尾巴花纹，4 格保持同一只猫。\n")
	if strings.TrimSpace(trait) != "" {
		fmt.Fprintf(&sb, "- 补充重点特征：%s\n", strings.TrimSpace(trait))
	}
	return sb.String()
}

func (e *WorkshopEngine) PrepareCartoonBundle(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "打包参数无效")
	}
	mode, batchIdx, batchTotal := parseFineBatchParams(body)
	catName := strings.TrimSpace(strFromAny(body["catName"]))
	if catName == "" {
		catName = "新猫咪"
	}
	sess := e.getOrCreateSession(strFromAny(body["sessionId"]), catName)
	bundleDir := filepath.Join(e.store.HomeDir, "workshop-bundles", fmt.Sprintf("%s-b%d", sess.ID, batchIdx))
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		return nil, err
	}

	var img1, img2 *image.NRGBA
	var name1, name2 string
	anchorFromBatch1 := false
	styleLabel, styleText, hasStyleImg := "大黑", "", false

	if batchTotal == 3 && batchIdx >= 2 && sess.Batch1Lock != nil {
		anchorFromBatch1 = true
		hasStyleImg = true
		img1, name1 = sess.Batch1Lock, "01-character-lock.png"
		img2, name2 = e.renderPoseGuide2x2(batchIdx), "02-pose-guide.png"
	} else {
		photos, err := parseUploadedPhotos(body)
		if err != nil {
			return nil, err
		}
		collage := renderMultiPhotoCollage(photos)
		styleCard, sLbl, sTxt, hasS := e.resolveStyleCard(body["styleRef"])
		styleLabel, styleText, hasStyleImg = sLbl, sTxt, hasS
		if hasS && styleCard != nil {
			img1, name1 = styleCard, "01-style-ref.png"
			img2, name2 = collage, "02-cat-photos.png"
		} else {
			img2, name2 = collage, "01-cat-photos.png"
		}
	}

	var filePaths []string
	var stylePrev, subjPrev string
	if img1 != nil {
		p := filepath.Join(bundleDir, name1)
		if b, err := weEncodePNG(img1); err == nil {
			_ = atomicWriteFile(p, b)
			filePaths = append(filePaths, p)
			stylePrev, _ = weEncodeDataURL(img1, 320)
		}
	}
	if img2 != nil {
		p := filepath.Join(bundleDir, name2)
		if b, err := weEncodePNG(img2); err == nil {
			_ = atomicWriteFile(p, b)
			filePaths = append(filePaths, p)
			subjPrev, _ = weEncodeDataURL(img2, 320)
		}
	}

	prompt := strings.TrimSpace(strFromAny(body["customPrompt"]))
	if prompt == "" {
		prompt = buildBatchPrompt(catName, strFromAny(body["trait"]), styleLabel, styleText, hasStyleImg, anchorFromBatch1, batchIdx, batchTotal)
	}
	revealed := false
	revealReq := true
	if v, ok := body["revealInFinder"].(bool); ok {
		revealReq = v
	}
	if revealReq && len(filePaths) > 0 && strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) != "1" && !strings.HasSuffix(os.Args[0], ".test") && !strings.HasSuffix(os.Args[0], ".test.exe") {
		revealed = revealFileInExplorer(filePaths[0])
	}
	return map[string]any{
		"ok":                    true,
		"sessionId":             sess.ID,
		"mode":                  mode,
		"batchIndex":            batchIdx,
		"batchTotal":            batchTotal,
		"batchTitle":            fineStageBatches[batchIdx].Title,
		"anchorFromBatch1":      anchorFromBatch1,
		"bundleDir":             bundleDir,
		"files":                 filePaths,
		"stylePreviewDataUrl":   stylePrev,
		"subjectPreviewDataUrl": subjPrev,
		"prompt":                prompt,
		"revealed":              revealed,
	}, nil
}

// weSplitQuad2x2 沿着中间透明低谷精准切分 2×2 四宫格
func weSplitQuad2x2(rawImg *image.NRGBA) [4]*image.NRGBA {
	w, h := rawImg.Bounds().Dx(), rawImg.Bounds().Dy()
	findSplit := func(vertical bool) int {
		cut := smartCutoutImage(rawImg)
		n := h
		if vertical {
			n = w
		}
		lo, hi := int(float64(n)*0.38), int(float64(n)*0.62)
		bestPos, bestMass := n/2, 1<<30
		for i := lo; i <= hi; i++ {
			mass := 0
			if vertical {
				for y := 0; y < h; y++ {
					if cut.Pix[y*cut.Stride+i*4+3] > 24 {
						mass++
					}
				}
			} else {
				row := i * cut.Stride
				for x := 0; x < w; x++ {
					if cut.Pix[row+x*4+3] > 24 {
						mass++
					}
				}
			}
			if mass < bestMass {
				bestMass, bestPos = mass, i
			}
		}
		return bestPos
	}
	mx, my := findSplit(true), findSplit(false)
	rects := [4]image.Rectangle{
		image.Rect(0, 0, mx, my),
		image.Rect(mx, 0, w, my),
		image.Rect(0, my, mx, h),
		image.Rect(mx, my, w, h),
	}
	var out [4]*image.NRGBA
	for i, r := range rects {
		out[i] = weCropTight(smartCutoutImage(weCropSub(rawImg, r)))
	}
	return out
}

func weRender2x2WhiteCard(cells [4]*image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, 768, 768))
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = 255, 255, 255, 255
	}
	for i, c := range cells {
		if c == nil {
			continue
		}
		fit := weFitCentered(weCropTight(c), 384, 384, 24, false)
		ox, oy := (i%2)*384, (i/2)*384
		xdraw.Draw(out, image.Rect(ox, oy, ox+384, oy+384), fit, image.Point{}, xdraw.Over)
	}
	return out
}

// composeCodex8x11 表驱动 12 姿态 -> 完整 8×11（1536×2288）精灵表合成器
// poses12 槽位：0=front, 1=blink, 2=walkR, 3=walkL, 4=wave, 5=jump, 6=hold, 7=dazed, 8=sleep, 9=play, 10=focus, 11=glance
func composeCodex8x11(p [12]*image.NRGBA, hasRealWalkL bool) *image.NRGBA {
	fb := func(idx, alt int) *image.NRGBA {
		if p[idx] != nil {
			return p[idx]
		}
		if p[alt] != nil {
			return p[alt]
		}
		return p[0]
	}
	slots := [12]*image.NRGBA{
		fb(0, 0), fb(1, 0), fb(2, 0), fb(3, 2),
		fb(4, 0), fb(5, 0), fb(6, 0), fb(7, 0),
		fb(8, 0), fb(9, 4), fb(10, 0), fb(11, 0),
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, weCellW*8, weCellH*11))
	put := func(row, col int, tf cellTF) {
		wePasteCell(sheet, col, row, weRenderCell(slots[tf.poseIdx], tf))
	}

	// Row 0: 待机眨眼（6 帧）
	for c, tf := range []cellTF{
		{0, 1, 1, 0, 0, 0, false, false}, {0, 1.01, 0.99, 0, 1, 0, false, false},
		{1, 1.02, 0.98, 0, 2, 0, false, false}, {1, 1.02, 0.97, 0, 2, 0, false, false},
		{0, 1.01, 0.99, 0, 1, 0, false, false}, {0, 1, 1, 0, 0, 0, false, false},
	} {
		put(0, c, tf)
	}
	// Row 1 & Row 2: 向右走（8 帧）与向左走（8 帧，有独立左侧花纹时严禁镜像！）
	walkDy := [8]float64{0, -4, -7, -3, 0, -4, -6, -2}
	walkRot := [8]float64{1, 3, 2, 0, -1, 2, 3, 0}
	for c := 0; c < 8; c++ {
		put(1, c, cellTF{2, 1.0, 1.0, float64(c%4 - 1) * 2, walkDy[c], walkRot[c], false, false})
		put(2, c, cellTF{3, 1.0, 1.0, float64(1 - c%4) * 2, walkDy[c], -walkRot[c], !hasRealWalkL, false})
	}
	// Row 3: 举爪招手（4 帧）
	for c, tf := range []cellTF{
		{4, 1.0, 1.0, 0, 0, -2, false, false}, {4, 1.02, 0.99, 0, -2, 3, false, false},
		{4, 1.0, 1.01, 0, -3, -3, false, false}, {4, 1.0, 1.0, 0, 0, 1, false, false},
	} {
		put(3, c, tf)
	}
	// Row 4: 0..4 蓄力起跳落地 + 5..7 拎起垂挂左右摆动
	for c, tf := range []cellTF{
		{0, 1.09, 0.88, 0, 8, 0, false, false},
		{5, 0.94, 1.07, 0, -14, -4, false, false},
		{5, 0.96, 1.05, 0, -18, 0, false, false},
		{5, 0.97, 1.04, 0, -8, 4, false, false},
		{0, 1.08, 0.90, 0, 6, 0, false, false},
		{6, 0.94, 1.06, 0, 0, 0, false, true},
		{6, 0.94, 1.06, -4, 0, -11, false, true},
		{6, 0.94, 1.06, 4, 0, 11, false, true},
	} {
		put(4, c, tf)
	}
	// Row 5: 晕眩困惑（8 帧）
	for c := 0; c < 8; c++ {
		ang := math.Sin(float64(c)*math.Pi/2.0) * 7.0
		put(5, c, cellTF{7, 1.0, 1.0, math.Sin(float64(c)) * 3, 0, ang, false, false})
	}
	// Row 6: 蜷缩趴睡（6 帧呼吸起伏）
	for c := 0; c < 6; c++ {
		br := math.Sin(float64(c)*math.Pi/3.0) * 0.03
		put(6, c, cellTF{8, 1.02 + br, 0.94 - br, 0, 5, 0, false, false})
	}
	// Row 7: 扑玩毛线球（6 帧）
	for c := 0; c < 6; c++ {
		put(7, c, cellTF{9, 1.0 + float64(c%2)*0.03, 0.99 - float64(c%2)*0.02, float64(c%3-1) * 4, -float64(c%2) * 4, float64(c%3-1) * 4, false, false})
	}
	// Row 8: 低头专注审阅（6 帧）
	for c := 0; c < 6; c++ {
		put(8, c, cellTF{10, 1.0, 1.0, 0, float64(c%2) * 2, float64(c%3-1) * 2, false, false})
	}
	// Row 9 & 10: 16 方向视线跟随（顺时针 0°=上）
	for dir := 0; dir < 16; dir++ {
		rad := float64(dir) * 22.5 * math.Pi / 180.0
		dx, dy := math.Sin(rad)*5.0, -math.Cos(rad)*4.0
		r, c := 9+dir/8, dir%8
		pIdx := 11
		if dir >= 5 && dir <= 11 {
			pIdx = 0
		}
		put(r, c, cellTF{pIdx, 1.0, 1.0, dx, dy, math.Sin(rad) * 4.5, false, false})
	}
	return sheet
}

func (e *WorkshopEngine) importResultIntoSession(img *image.NRGBA, sess *cartoonSession, batchIdx, batchTotal int, elapsedMs int64) (map[string]any, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	var sheet, thumb *image.NRGBA
	layout, cols, rows, detectedKind := "codex-v2-8x11", 8, 11, "quad-2x2"
	var previews []map[string]any

	if batchTotal == 3 {
		detectedKind = "staged-3x4"
		q := weSplitQuad2x2(img)
		sess.Batches[batchIdx] = q
		if batchIdx == 1 {
			sess.Batch1Lock = weRender2x2WhiteCard(q)
		}
		if prevURL, err := weEncodeDataURL(weRender2x2WhiteCard(q), 320); err == nil {
			sess.BatchPreviews[strconv.Itoa(batchIdx)] = prevURL
		}
		var p12 [12]*image.NRGBA
		hasRealWalkL := false
		if b1, ok := sess.Batches[1]; ok {
			p12[0], p12[1], p12[2], p12[3] = b1[0], b1[1], b1[2], b1[3]
			hasRealWalkL = b1[3] != nil
		}
		if b2, ok := sess.Batches[2]; ok {
			p12[4], p12[5], p12[6], p12[7] = b2[0], b2[1], b2[2], b2[3]
		}
		if b3, ok := sess.Batches[3]; ok {
			p12[8], p12[9], p12[10], p12[11] = b3[0], b3[1], b3[2], b3[3]
		}
		if p12[0] == nil {
			for _, x := range p12 {
				if x != nil {
					p12[0] = x
					break
				}
			}
		}
		sheet = composeCodex8x11(p12, hasRealWalkL)
		thumb = weFitCentered(p12[0], 128, 128, 8, false)
		labels := [12]string{"待机", "眨眼", "向右走", "向左走", "招手", "跳跃", "拎起", "晕眩", "趴睡", "玩毛线", "审阅", "注视"}
		for i, pose := range p12 {
			if pose == nil {
				continue
			}
			if u, err := weEncodeDataURL(weFitCentered(pose, 160, 160, 8, false), 160); err == nil {
				previews = append(previews, map[string]any{"label": labels[i], "dataUrl": u})
			}
		}
	} else {
		// 极速单张：自动识别 8×11 / 4×3 / 2×2 / 单图
		aspect := float64(w) / float64(maxInt(1, h))
		if w >= 1200 && h >= 1800 && aspect >= 0.55 && aspect <= 0.80 {
			detectedKind = "sheet-8x11"
			sheet = image.NewNRGBA(image.Rect(0, 0, weCellW*8, weCellH*11))
			xdraw.BiLinear.Scale(sheet, sheet.Bounds(), smartCutoutImage(img), img.Bounds(), xdraw.Over, nil)
			thumb = weFitCentered(weCropTight(weCropSub(sheet, image.Rect(0, 0, weCellW, weCellH))), 128, 128, 8, false)
		} else if w >= 640 && h >= 500 && aspect >= 1.15 && aspect <= 1.35 {
			detectedKind = "sheet-4x3"
			layout, cols, rows = "compact-4x3", 4, 3
			sheet = image.NewNRGBA(image.Rect(0, 0, weCellW*4, weCellH*3))
			xdraw.BiLinear.Scale(sheet, sheet.Bounds(), smartCutoutImage(img), img.Bounds(), xdraw.Over, nil)
			thumb = weFitCentered(weCropTight(weCropSub(sheet, image.Rect(0, 0, weCellW, weCellH))), 128, 128, 8, false)
		} else {
			q := weSplitQuad2x2(img)
			var p12 [12]*image.NRGBA
			p12[0], p12[2], p12[4], p12[8] = q[0], q[1], q[2], q[3]
			sheet = composeCodex8x11(p12, false)
			thumb = weFitCentered(q[0], 128, 128, 8, false)
			for i, lbl := range [4]string{"待机", "走动", "招手", "趴睡"} {
				if u, err := weEncodeDataURL(weFitCentered(q[i], 160, 160, 8, false), 160); err == nil {
					previews = append(previews, map[string]any{"label": lbl, "dataUrl": u})
				}
			}
		}
	}

	e.mu.Lock()
	sess.Layout, sess.Cols, sess.Rows = layout, cols, rows
	sess.Sheet, sess.Thumb, sess.UpdatedAt = sheet, thumb, time.Now()
	var completed []int
	for k := range sess.Batches {
		completed = append(completed, k)
	}
	sort.Ints(completed)
	bpCopy := make(map[string]string, len(sess.BatchPreviews))
	for k, v := range sess.BatchPreviews {
		bpCopy[k] = v
	}
	e.mu.Unlock()

	sheetPrev, _ := weEncodeDataURL(sheet, 640)
	thumbPrev, _ := weEncodeDataURL(thumb, 160)
	if len(previews) == 0 && thumbPrev != "" {
		previews = []map[string]any{{"label": "正面预览", "dataUrl": thumbPrev}}
	}
	return map[string]any{
		"ok":                  true,
		"sessionId":           sess.ID,
		"detectedKind":        detectedKind,
		"layout":              layout,
		"cols":                cols,
		"rows":                rows,
		"batchIndex":          batchIdx,
		"batchTotal":          batchTotal,
		"completedBatches":    completed,
		"batchPreviews":       bpCopy,
		"previewDataUrl":      thumbPrev,
		"sheetPreviewDataUrl": sheetPrev,
		"previews":            previews,
		"summary":             map[string]any{"elapsedMs": elapsedMs},
	}, nil
}

func (e *WorkshopEngine) ImportCartoonResult(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "导入结果参数无效")
	}
	b64 := strFromAny(body["imageDataUrl"])
	if b64 == "" {
		b64 = strFromAny(body["dataUrl"])
	}
	if b64 == "" {
		b64 = strFromAny(body["imageBase64"])
	}
	im, _, err := weDecodeImageFromBase64(b64)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_IMAGE", "请先拖入或粘贴模型画好的卡通图片")
	}
	_, batchIdx, batchTotal := parseFineBatchParams(body)
	sess := e.getOrCreateSession(strFromAny(body["sessionId"]), strFromAny(body["catName"]))
	return e.importResultIntoSession(im, sess, batchIdx, batchTotal, 0)
}

func (e *WorkshopEngine) CommitCartoonSession(raw []byte) (PetPack, PetVariant, bool, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return PetPack{}, PetVariant{}, false, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "提交参数无效")
	}
	sid := strings.TrimSpace(strFromAny(body["sessionId"]))
	e.mu.Lock()
	sess, ok := e.sessions[sid]
	e.mu.Unlock()
	if !ok || sess.Sheet == nil {
		return PetPack{}, PetVariant{}, false, newWorkshopErr(http.StatusBadRequest, "SESSION_EXPIRED", "该次预览会话已过期，请重新导入或生成")
	}
	sheetPNG, err := weEncodePNG(sess.Sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, false, err
	}
	var thumbB64 string
	if sess.Thumb != nil {
		if tb, err := weEncodePNG(sess.Thumb); err == nil {
			thumbB64 = base64.StdEncoding.EncodeToString(tb)
		}
	}
	packID := strings.TrimSpace(strFromAny(body["packId"]))
	if packID == "__new__" {
		packID = ""
	}
	varName := strings.TrimSpace(strFromAny(body["variantName"]))
	if varName == "" {
		varName = sess.CatName
	}
	asym, activate := true, true
	if v, ok := body["asymmetric"].(bool); ok {
		asym = v
	}
	if v, ok := body["activate"].(bool); ok {
		activate = v
	}
	pack, variant, err := e.store.ImportSprite(ImportSpriteRequest{
		PackID:            packID,
		PackName:          strFromAny(body["packName"]),
		VariantName:       varName,
		Color:             strFromAny(body["color"]),
		Layout:            sess.Layout,
		FrameWidth:        weCellW,
		FrameHeight:       weCellH,
		Cols:              sess.Cols,
		Rows:              sess.Rows,
		Asymmetric:        asym,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(sheetPNG),
		ThumbBase64:       thumbB64,
		Activate:          activate,
	})
	return pack, variant, activate, err
}

// ---------------------------------------------------------------------------
// 4. 纯 Go 自填接口直出（Gemini / OpenAI 兼容 API）
// ---------------------------------------------------------------------------

func validateRemoteEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_URL", "接口地址格式无效")
	}
	host := strings.ToLower(u.Hostname())
	isLocal := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocal) {
		return nil, newWorkshopErr(http.StatusBadRequest, "INSECURE_URL", "远端生图接口必须使用 HTTPS 协议")
	}
	if !isLocal {
		if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
			return nil, newWorkshopErr(http.StatusBadRequest, "BLOCKED_IP", "禁止向内网地址发送生图请求")
		}
	}
	return u, nil
}

func callRemoteImageAPI(provider, apiKey, baseURL, model, prompt string, refs []*image.NRGBA) (*image.NRGBA, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, newWorkshopErr(http.StatusUnauthorized, "MISSING_API_KEY", "请先填入接口密钥")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 120 * time.Second}

	if strings.Contains(strings.ToLower(provider), "openai") {
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		if model == "" {
			model = "gpt-image-1"
		}
		u, err := validateRemoteEndpoint(strings.TrimRight(baseURL, "/") + "/images/edits")
		if err != nil {
			return nil, err
		}
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("model", model)
		_ = mw.WriteField("prompt", prompt)
		_ = mw.WriteField("size", "1024x1024")
		for i, im := range refs {
			if im == nil {
				continue
			}
			b, _ := weEncodePNG(im)
			fw, _ := mw.CreateFormFile("image[]", fmt.Sprintf("ref-%d.png", i+1))
			_, _ = fw.Write(b)
		}
		_ = mw.Close()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), &body)
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := client.Do(req)
		if err != nil {
			return nil, newWorkshopErr(http.StatusBadGateway, "NETWORK_ERR", "连接生图接口失败: "+err.Error())
		}
		defer resp.Body.Close()
		rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 40*1024*1024))
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, newWorkshopErr(resp.StatusCode, "API_AUTH", "接口密钥未通过验证，请检查密钥是否填写完整")
		}
		if resp.StatusCode == 429 {
			return nil, newWorkshopErr(429, "RATE_LIMIT", "当前接口额度已用尽或请求太频繁")
		}
		if resp.StatusCode >= 400 {
			return nil, newWorkshopErr(resp.StatusCode, "API_ERR", fmt.Sprintf("接口返回错误 (%d)", resp.StatusCode))
		}
		return extractImageFromAPIJSON(rawResp)
	}

	// Gemini 原生 generateContent
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	if model == "" {
		model = "gemini-2.5-flash-image-preview"
	}
	baseTrim := strings.TrimRight(baseURL, "/")
	var endpoint string
	if strings.HasSuffix(baseTrim, "/v1beta") || strings.HasSuffix(baseTrim, "/v1") {
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", baseTrim, url.PathEscape(model))
	} else {
		endpoint = fmt.Sprintf("%s/v1beta/models/%s:generateContent", baseTrim, url.PathEscape(model))
	}
	u, err := validateRemoteEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	parts := []map[string]any{{"text": prompt}}
	for _, im := range refs {
		if im == nil {
			continue
		}
		b, _ := weEncodePNG(im)
		parts = append(parts, map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(b)}})
	}
	payload, _ := json.Marshal(map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{"responseModalities": []string{"IMAGE", "TEXT"}},
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "NETWORK_ERR", "连接 Gemini 接口失败: "+err.Error())
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 40*1024*1024))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, newWorkshopErr(resp.StatusCode, "API_AUTH", "接口密钥未通过验证，请检查密钥是否填写完整")
	}
	if resp.StatusCode == 429 {
		return nil, newWorkshopErr(429, "RATE_LIMIT", "当前接口额度已用尽或请求太频繁")
	}
	if resp.StatusCode >= 400 {
		return nil, newWorkshopErr(resp.StatusCode, "API_ERR", fmt.Sprintf("生图接口返回错误 (%d)", resp.StatusCode))
	}
	return extractImageFromAPIJSON(rawResp)
}

func extractImageFromAPIJSON(raw []byte) (*image.NRGBA, error) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "BAD_RESPONSE", "无法解析生图接口返回内容")
	}
	// OpenAI data[0].b64_json
	if arr, ok := obj["data"].([]any); ok && len(arr) > 0 {
		if m, ok := arr[0].(map[string]any); ok {
			if b64 := strFromAny(m["b64_json"]); b64 != "" {
				im, _, err := weDecodeImageFromBase64(b64)
				return im, err
			}
		}
	}
	// Gemini candidates[0].content.parts[*].inlineData.data
	if cands, ok := obj["candidates"].([]any); ok {
		for _, c := range cands {
			cm, _ := c.(map[string]any)
			content, _ := cm["content"].(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, pt := range parts {
				pm, _ := pt.(map[string]any)
				inl, _ := pm["inlineData"].(map[string]any)
				if inl == nil {
					inl, _ = pm["inline_data"].(map[string]any)
				}
				if b64 := strFromAny(inl["data"]); b64 != "" {
					im, _, err := weDecodeImageFromBase64(b64)
					return im, err
				}
			}
		}
	}
	return nil, newWorkshopErr(http.StatusBadGateway, "NO_IMAGE", "生图接口未返回有效图片，请换个模型或稍后重试")
}

func (e *WorkshopEngine) GenerateCartoon(raw []byte) (map[string]any, error) {
	t0 := time.Now()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "生成参数无效")
	}
	provider := strings.ToLower(strings.TrimSpace(strFromAny(body["provider"])))
	if provider == "" || provider == "agy" || provider == "antigravity" {
		return nil, newWorkshopErr(http.StatusBadRequest, "NO_LOCAL_AGY", "Windows 端暂不支持本机 Antigravity 命令行直出，请改选「其他画图」外部接力、「自填接口」直出或「保留原照」零 AI 合成")
	}
	mode, batchIdx, batchTotal := parseFineBatchParams(body)
	_, hasExplicitBatch := body["batchIndex"]
	catName := strings.TrimSpace(strFromAny(body["catName"]))
	if catName == "" {
		catName = "新猫咪"
	}
	sess := e.getOrCreateSession(strFromAny(body["sessionId"]), catName)
	photos, err := parseUploadedPhotos(body)
	if err != nil {
		return nil, err
	}
	collage := renderMultiPhotoCollage(photos)
	styleCard, styleLabel, styleText, hasStyle := e.resolveStyleCard(body["styleRef"])

	runOneBatch := func(bi, bt int) (map[string]any, error) {
		var refs []*image.NRGBA
		anchorLock := false
		if bt == 3 && bi >= 2 && sess.Batch1Lock != nil {
			anchorLock = true
			refs = []*image.NRGBA{sess.Batch1Lock, e.renderPoseGuide2x2(bi)}
		} else {
			if hasStyle && styleCard != nil {
				refs = append(refs, styleCard)
			}
			refs = append(refs, collage)
		}
		prompt := strings.TrimSpace(strFromAny(body["customPrompt"]))
		if prompt == "" || (bt == 3 && !hasExplicitBatch) {
			prompt = buildBatchPrompt(catName, strFromAny(body["trait"]), styleLabel, styleText, hasStyle, anchorLock, bi, bt)
		}
		genImg, err := callRemoteImageAPI(provider, strFromAny(body["apiKey"]), strFromAny(body["baseUrl"]), strFromAny(body["model"]), prompt, refs)
		if err != nil {
			return nil, err
		}
		return e.importResultIntoSession(genImg, sess, bi, bt, time.Since(t0).Milliseconds())
	}

	if mode == "full" && !hasExplicitBatch {
		var last map[string]any
		for bi := 1; bi <= 3; bi++ {
			res, err := runOneBatch(bi, 3)
			if err != nil {
				return nil, err
			}
			last = res
		}
		return last, nil
	}
	return runOneBatch(batchIdx, batchTotal)
}

// ---------------------------------------------------------------------------
// 5. 动作帧单行重绘 & 单格编辑
// ---------------------------------------------------------------------------

func (e *WorkshopEngine) loadVariantSheet(packID, variantID string) (PetPack, PetVariant, string, *image.NRGBA, error) {
	if !IsValidIdentifier(packID) || !IsValidIdentifier(variantID) {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "INVALID_ID", "分组或角色标识无效")
	}
	pack, v, raw := e.store.ResolveVariant(packID, variantID)
	if len(raw) == 0 {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusNotFound, "NOT_FOUND", "未找到目标猫咪精灵图")
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return PetPack{}, PetVariant{}, "", nil, err
	}
	assetPath, ok := ResolveSafeChild(filepath.Join(e.store.PacksDir, pack.ID), v.Asset)
	if !ok {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusForbidden, "BAD_PATH", "非法猫包资源路径")
	}
	return pack, v, assetPath, weToNRGBA(im), nil
}

func (e *WorkshopEngine) PrepareRowRedrawBundle(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "参数无效")
	}
	_, v, _, sheet, err := e.loadVariantSheet(strFromAny(body["packId"]), strFromAny(body["variantId"]))
	if err != nil {
		return nil, err
	}
	spec := resolveWeRowSpec(intFromAny(body["row"], 0), strFromAny(body["rowCode"]))
	cw, ch := maxInt(1, sheet.Bounds().Dx()/maxInt(1, v.Cols)), maxInt(1, sheet.Bounds().Dy()/maxInt(1, v.Rows))
	anchor := weOnWhite(weCropSub(sheet, image.Rect(0, 0, cw, ch)), 384, 384, 24)
	strip := image.NewNRGBA(image.Rect(0, 0, spec.Cols*weCellW, weCellH))
	for i := 0; i < len(strip.Pix); i += 4 {
		strip.Pix[i], strip.Pix[i+1], strip.Pix[i+2], strip.Pix[i+3] = 255, 255, 255, 255
	}
	for c := 0; c < spec.Cols; c++ {
		cell := weCropSub(sheet, image.Rect((spec.StartC+c)*cw, spec.Row*ch, (spec.StartC+c+1)*cw, (spec.Row+1)*ch))
		fit := weFitCentered(weCropTight(cell), weCellW, weCellH, 10, true)
		xdraw.Draw(strip, image.Rect(c*weCellW, 0, (c+1)*weCellW, weCellH), fit, image.Point{}, xdraw.Over)
	}
	dir := filepath.Join(e.store.HomeDir, "workshop-bundles", "row-"+weRandomHex(4))
	_ = os.MkdirAll(dir, 0o755)
	p1, p2 := filepath.Join(dir, "01-anchor.png"), filepath.Join(dir, "02-row-guide.png")
	if b, err := weEncodePNG(anchor); err == nil {
		_ = atomicWriteFile(p1, b)
	}
	if b, err := weEncodePNG(strip); err == nil {
		_ = atomicWriteFile(p2, b)
	}
	revealed := false
	if strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) != "1" && !strings.HasSuffix(os.Args[0], ".test") && !strings.HasSuffix(os.Args[0], ".test.exe") {
		revealed = revealFileInExplorer(p1)
	}
	aURL, _ := weEncodeDataURL(anchor, 256)
	gURL, _ := weEncodeDataURL(strip, 512)
	prompt := fmt.Sprintf("请保持图 1「%s」同一只猫的画风与花纹，参照图 2 横排动作结构，重新绘制纯白底横向 %d 帧「%s」动作条（严禁文字与边框）。", v.Name, spec.Cols, spec.Name)
	if extra := strings.TrimSpace(strFromAny(body["instruction"])); extra != "" {
		prompt += "\n补充要求：" + extra
	}
	return map[string]any{
		"ok":                true,
		"bundleDir":         dir,
		"files":             []string{p1, p2},
		"anchorPreviewUrl":  aURL,
		"guidePreviewUrl":   gURL,
		"prompt":            prompt,
		"revealed":          revealed,
	}, nil
}

func splitRowIntoCells(rawIm *image.NRGBA, k int) []*image.NRGBA {
	cut := smartCutoutImage(rawIm)
	w, h := cut.Bounds().Dx(), cut.Bounds().Dy()
	cells := make([]*image.NRGBA, k)
	for i := 0; i < k; i++ {
		x0, x1 := (i*w)/k, ((i+1)*w)/k
		cells[i] = weFitCentered(weCropTight(weCropSub(cut, image.Rect(x0, 0, x1, h))), weCellW, weCellH, 12, true)
	}
	return cells
}

func (e *WorkshopEngine) GenerateRowRedraw(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "参数无效")
	}
	provider := strings.ToLower(strings.TrimSpace(strFromAny(body["provider"])))
	if provider == "" || provider == "agy" || provider == "antigravity" {
		return nil, newWorkshopErr(http.StatusBadRequest, "NO_LOCAL_AGY", "Windows 端请改选「其他画图」或「自填接口」完成单行重绘")
	}
	pack, v, _, sheet, err := e.loadVariantSheet(strFromAny(body["packId"]), strFromAny(body["variantId"]))
	if err != nil {
		return nil, err
	}
	spec := resolveWeRowSpec(intFromAny(body["row"], 0), strFromAny(body["rowCode"]))
	cw, ch := maxInt(1, sheet.Bounds().Dx()/maxInt(1, v.Cols)), maxInt(1, sheet.Bounds().Dy()/maxInt(1, v.Rows))
	anchor := weOnWhite(weCropSub(sheet, image.Rect(0, 0, cw, ch)), 384, 384, 24)
	prompt := fmt.Sprintf("保持图 1「%s」一致画风与花纹，绘制纯白底横向 %d 帧「%s」动作条。", v.Name, spec.Cols, spec.Name)
	if extra := strings.TrimSpace(strFromAny(body["instruction"])); extra != "" {
		prompt += " " + extra
	}
	genImg, err := callRemoteImageAPI(provider, strFromAny(body["apiKey"]), strFromAny(body["baseUrl"]), strFromAny(body["model"]), prompt, []*image.NRGBA{anchor})
	if err != nil {
		return nil, err
	}
	cells := splitRowIntoCells(genImg, spec.Cols)
	rsID := "rs-" + weRandomHex(5)
	e.mu.Lock()
	e.rowSessions[rsID] = &rowRedrawSession{ID: rsID, PackID: pack.ID, VariantID: v.ID, Spec: spec, Cells: cells, UpdatedAt: time.Now()}
	e.mu.Unlock()
	strip := image.NewNRGBA(image.Rect(0, 0, spec.Cols*weCellW, weCellH))
	for i, c := range cells {
		wePasteCell(strip, i, 0, c)
	}
	stripURL, _ := weEncodeDataURL(strip, 768)
	return map[string]any{"ok": true, "rowSessionId": rsID, "stripPreviewDataUrl": stripURL, "frameCount": len(cells)}, nil
}

func (e *WorkshopEngine) ApplyRowRedraw(raw []byte) (map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "参数无效")
	}
	pack, v, assetPath, sheet, err := e.loadVariantSheet(strFromAny(body["packId"]), strFromAny(body["variantId"]))
	if err != nil {
		return nil, err
	}
	spec := resolveWeRowSpec(intFromAny(body["row"], 0), strFromAny(body["rowCode"]))
	var cells []*image.NRGBA
	if rsID := strings.TrimSpace(strFromAny(body["rowSessionId"])); rsID != "" {
		e.mu.Lock()
		if rs, ok := e.rowSessions[rsID]; ok {
			cells = rs.Cells
		}
		e.mu.Unlock()
	}
	if len(cells) == 0 {
		if b64 := strFromAny(body["imageDataUrl"]); b64 != "" {
			if im, _, err := weDecodeImageFromBase64(b64); err == nil {
				cells = splitRowIntoCells(im, spec.Cols)
			}
		}
	}
	if len(cells) == 0 {
		return nil, newWorkshopErr(http.StatusBadRequest, "MISSING_ROW_IMAGE", "缺少有效的重绘动作图")
	}
	cw, ch := maxInt(1, sheet.Bounds().Dx()/maxInt(1, v.Cols)), maxInt(1, sheet.Bounds().Dy()/maxInt(1, v.Rows))
	updated := weCloneNRGBA(sheet)
	applied := 0
	for i, cell := range cells {
		col := spec.StartC + i
		if col >= v.Cols || spec.Row >= v.Rows {
			break
		}
		dstR := image.Rect(col*cw, spec.Row*ch, (col+1)*cw, (spec.Row+1)*ch)
		scaled := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), cell, cell.Bounds(), xdraw.Over, nil)
		xdraw.Draw(updated, dstR, scaled, image.Point{}, xdraw.Src)
		applied++
	}
	if err := e.saveSheetAndRefresh(pack.ID, v.ID, assetPath, updated, v.Cols, v.Rows, spec.Row == 0); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "updatedFrames": applied, "packs": e.store.Packs()}, nil
}

func (e *WorkshopEngine) EditFrameCellOrSheet(raw []byte) error {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return newWorkshopErr(http.StatusBadRequest, "INVALID_JSON", "帧编辑参数无效")
	}
	if b64 := strFromAny(body["spritesheetBase64"]); b64 != "" {
		return e.store.EditFrame(EditFrameRequest{
			PackID:            strFromAny(body["packId"]),
			VariantID:         strFromAny(body["variantId"]),
			SpritesheetBase64: b64,
			ThumbBase64:       strFromAny(body["thumbBase64"]),
		})
	}
	pack, v, assetPath, sheet, err := e.loadVariantSheet(strFromAny(body["packId"]), strFromAny(body["variantId"]))
	if err != nil {
		return err
	}
	row, col := intFromAny(body["row"], 0), intFromAny(body["col"], 0)
	if row < 0 || row >= v.Rows || col < 0 || col >= v.Cols {
		return newWorkshopErr(http.StatusBadRequest, "OUT_OF_RANGE", "目标帧坐标越界")
	}
	cw, ch := maxInt(1, sheet.Bounds().Dx()/maxInt(1, v.Cols)), maxInt(1, sheet.Bounds().Dy()/maxInt(1, v.Rows))
	cellRect := image.Rect(col*cw, row*ch, (col+1)*cw, (row+1)*ch)
	updated := weCloneNRGBA(sheet)
	clearCell := func() {
		for y := cellRect.Min.Y; y < cellRect.Max.Y; y++ {
			clear(updated.Pix[y*updated.Stride+cellRect.Min.X*4 : y*updated.Stride+cellRect.Max.X*4])
		}
	}
	switch strings.ToLower(strings.TrimSpace(strFromAny(body["action"]))) {
	case "clear":
		clearCell()
	case "nudge":
		dx, dy := intFromAny(body["dx"], 0), intFromAny(body["dy"], 0)
		old := weCropSub(sheet, cellRect)
		clearCell()
		xdraw.Draw(updated, cellRect.Add(image.Pt(dx, dy)).Intersect(cellRect), old, image.Pt(maxInt(0, -dx), maxInt(0, -dy)), xdraw.Src)
	case "replace":
		b64 := strFromAny(body["pngBase64"])
		if b64 == "" {
			b64 = strFromAny(body["imageDataUrl"])
		}
		im, _, err := weDecodeImageFromBase64(b64)
		if err != nil {
			return newWorkshopErr(http.StatusBadRequest, "INVALID_FRAME", "缺少有效的替换帧图片")
		}
		fit := weFitCentered(weCropTight(smartCutoutImage(im)), cw, ch, 8, true)
		clearCell()
		xdraw.Draw(updated, cellRect, fit, image.Point{}, xdraw.Src)
	default:
		return newWorkshopErr(http.StatusBadRequest, "UNKNOWN_ACTION", "不支持的单帧操作")
	}
	return e.saveSheetAndRefresh(pack.ID, v.ID, assetPath, updated, v.Cols, v.Rows, row == 0 && col == 0)
}

func (e *WorkshopEngine) saveSheetAndRefresh(packID, variantID, oldPath string, sheet *image.NRGBA, cols, rows int, refreshThumb bool) error {
	pngBytes, err := weEncodePNG(sheet)
	if err != nil {
		return err
	}
	var thumbB64 string
	if refreshThumb {
		cw, ch := maxInt(1, sheet.Bounds().Dx()/maxInt(1, cols)), maxInt(1, sheet.Bounds().Dy()/maxInt(1, rows))
		if tb, err := weEncodePNG(weFitCentered(weCropTight(weCropSub(sheet, image.Rect(0, 0, cw, ch))), 128, 128, 8, false)); err == nil {
			thumbB64 = base64.StdEncoding.EncodeToString(tb)
		}
	}
	_ = oldPath
	return e.store.EditFrame(EditFrameRequest{
		PackID:            packID,
		VariantID:         variantID,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(pngBytes),
		ThumbBase64:       thumbB64,
	})
}

func strFromAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func intFromAny(v any, fallback int) int {
	switch val := v.(type) {
	case float64:
		return int(math.Round(val))
	case int:
		return val
	case int64:
		return int(val)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return n
		}
	}
	return fallback
}
