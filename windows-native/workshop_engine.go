package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
)

const (
	weCellW  = 192
	weCellH  = 208
	weCols8  = 8
	weRows11 = 11
	weAtlasW = weCellW * weCols8  // 1536
	weAtlasH = weCellH * weRows11 // 2288
	weCompW  = weCellW * 4        // 768
	weCompH  = weCellH * 3        // 624
)

type WorkshopHTTPStatusError struct {
	Status int
	Code   string
	Msg    string
}

func (e *WorkshopHTTPStatusError) Error() string {
	return e.Msg
}

func newWorkshopErr(status int, code, msg string) *WorkshopHTTPStatusError {
	return &WorkshopHTTPStatusError{Status: status, Code: code, Msg: msg}
}

type weRGB struct {
	r, g, b float64
}

type cartoonPreviewEntry struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	DataURL string `json:"dataUrl"`
}

type cartoonSessionCache struct {
	SessionID           string                `json:"sessionId"`
	DetectedKind        string                `json:"detectedKind"`
	Layout              string                `json:"layout"`
	Cols                int                   `json:"cols"`
	Rows                int                   `json:"rows"`
	SuggestedColor      string                `json:"suggestedColor"`
	SheetPNG            []byte                `json:"-"`
	ThumbPNG            []byte                `json:"-"`
	SheetPath           string                `json:"sheetPath"`
	ThumbPath           string                `json:"thumbPath"`
	SheetPreviewDataURL string                `json:"sheetPreviewDataUrl"`
	Previews            []cartoonPreviewEntry `json:"previews"`
	Frames              []string              `json:"frames"`
	Summary             map[string]any        `json:"summary"`
	CreatedAt           int64                 `json:"createdAt"`
}

type rowSessionCache struct {
	RowSessionID   string   `json:"rowSessionId"`
	Row            int      `json:"row"`
	RowCode        string   `json:"rowCode"`
	FrameCount     int      `json:"frameCount"`
	CellsPNG       [][]byte `json:"-"`
	FramePaths     []string `json:"framePaths"`
	PreviewDataURL string   `json:"previewDataUrl"`
	FramePreviews  []string `json:"framePreviews"`
	CreatedAt      int64    `json:"createdAt"`
}

type weRowSpec struct {
	Code     string
	Row      int
	Count    int
	GridCols int
	GridRows int
	TitleZH  string
	HintZH   string
	DescEN   string
	LayoutEN string
}

var weRowSpecs = map[string]weRowSpec{
	"R00": {
		Code: "R00", Row: 0, Count: 6, GridCols: 3, GridRows: 2,
		TitleZH:  "正面坐立呼吸与眨眼待机",
		HintZH:   "正面端坐自然呼吸与眨眼过渡，共 6 帧连贯循环",
		LayoutEN: "16:9 3x2 grid (3 columns x 2 rows = 6 frames, row-major)",
		DescEN:   "front-seated calm idle breathing and gentle eye blink cycle (open -> subtle inhale -> half-blink -> closed smile-blink -> opening -> calm open), stationary upright body",
	},
	"R01": {
		Code: "R01", Row: 1, Count: 8, GridCols: 4, GridRows: 2,
		TitleZH:  "朝右侧奔跑追黄蝴蝶",
		HintZH:   "侧面朝右轻快奔跑的 8 帧连贯迈步循环",
		LayoutEN: "16:9 4x2 grid (4 columns x 2 rows = 8 frames, row-major)",
		DescEN:   "lively 8-frame rightward running cycle facing RIGHT (+X) chasing a small bright yellow butterfly on the right, uniform character scale",
	},
	"R02": {
		Code: "R02", Row: 2, Count: 8, GridCols: 4, GridRows: 2,
		TitleZH:  "朝左侧奔跑追黄蝴蝶",
		HintZH:   "侧面朝左轻快奔跑的 8 帧连贯迈步循环",
		LayoutEN: "16:9 4x2 grid (4 columns x 2 rows = 8 frames, row-major)",
		DescEN:   "lively 8-frame leftward running cycle facing LEFT (-X) chasing a small bright yellow butterfly on the left, uniform character scale",
	},
	"R03": {
		Code: "R03", Row: 3, Count: 4, GridCols: 2, GridRows: 2,
		TitleZH:  "乖巧点头微笑问候",
		HintZH:   "正面坐姿乖巧点头微笑或开心抬爪问候，共 4 帧",
		LayoutEN: "1:1 2x2 grid (2 columns x 2 rows = 4 frames, row-major)",
		DescEN:   "polite front-seated greeting nod and happy curved smile-blink across 4 smooth frames, uniform character scale",
	},
	"R04": {
		Code: "R04", Row: 4, Count: 5, GridCols: 3, GridRows: 2,
		TitleZH:  "自然五阶段跳跃",
		HintZH:   "蓄力蹲下、轻盈跃起与稳稳落地的 5 帧连贯跳跃动作",
		LayoutEN: "16:9 3x2 grid with 5 jump frames in slots 1..5 and 6th slot empty",
		DescEN:   "5-stage jump sequence: (1) coiled crouch -> (2) upward launch -> (3) mid-air apex -> (4) downward descent -> (5) cushioned 4-paw landing; 6th slot empty",
	},
	"R04H": {
		Code: "R04H", Row: 4, Count: 3, GridCols: 3, GridRows: 1,
		TitleZH:  "竖直拎起悬空垂挂摆动",
		HintZH:   "被无形轻轻拎起后颈自然垂腿、向左微摆与向右微摆的 3 帧动作（不画人手与绳子）",
		LayoutEN: "16:9 3x1 horizontal strip (3 tall slim frames side-by-side)",
		DescEN:   "ultra-slim vertical elongated dangling strip invisibly lifted by neck scruff (NO human hand, NO collar, NO leash): plumb vertical -> lower body swayed left -> lower body swayed right",
	},
	"R05": {
		Code: "R05", Row: 5, Count: 8, GridCols: 4, GridRows: 2,
		TitleZH:  "好奇平滑歪头",
		HintZH:   "正面端坐身体不动，头部平滑单峰歪头好奇表情共 8 帧",
		LayoutEN: "16:9 4x2 grid (4 columns x 2 rows = 8 frames, row-major)",
		DescEN:   "smooth continuous 8-frame puzzled head-tilt loop (0, 4, 8, 12, 15, 11, 7, 4 degrees) with stationary seated body, zero text/question marks",
	},
	"R06": {
		Code: "R06", Row: 6, Count: 6, GridCols: 3, GridRows: 2,
		TitleZH:  "蜷缩趴睡呼吸",
		HintZH:   "低伏地面团成椭圆形安静熟睡呼吸，共 6 帧",
		LayoutEN: "16:9 3x2 grid (3 columns x 2 rows = 6 frames, row-major)",
		DescEN:   "cozy curled-up sleeping breathing cycle low on the ground, eyes peacefully closed, compact horizontal oval silhouette",
	},
	"R07": {
		Code: "R07", Row: 7, Count: 6, GridCols: 3, GridRows: 2,
		TitleZH:  "拨弄亮粉毛线球玩耍",
		HintZH:   "专注双爪交替拨弄亮粉色毛线球玩耍，共 6 帧",
		LayoutEN: "16:9 3x2 grid (3 columns x 2 rows = 6 frames, row-major)",
		DescEN:   "lively 6-frame active play batting, rolling, catching, and cradling a crisp bright pink yarn ball on the floor",
	},
	"R08": {
		Code: "R08", Row: 8, Count: 6, GridCols: 3, GridRows: 2,
		TitleZH:  "端坐低头专注阅读",
		HintZH:   "安静端坐低头认真阅读查阅并轻柔眨眼，共 6 帧",
		LayoutEN: "16:9 3x2 grid (3 columns x 2 rows = 6 frames, row-major)",
		DescEN:   "calm attentive front-seated downward reading and gentle mid-sequence blink cycle, matching front anchor orientation",
	},
	"R09": {
		Code: "R09", Row: 9, Count: 8, GridCols: 4, GridRows: 2,
		TitleZH:  "右半圆八方向注视",
		HintZH:   "正面坐姿身体不动，眼神顺时针注视右半圆 8 个方向",
		LayoutEN: "16:9 4x2 grid (4 columns x 2 rows = 8 frames, row-major)",
		DescEN:   "clockwise right-semicircle compass head-turn (0 UP to 157.5 DOWN-RIGHT) with stationary front-seated torso",
	},
	"R10": {
		Code: "R10", Row: 10, Count: 8, GridCols: 4, GridRows: 2,
		TitleZH:  "左半圆八方向注视",
		HintZH:   "正面坐姿身体不动，眼神顺时针注视左半圆 8 个方向",
		LayoutEN: "16:9 4x2 grid (4 columns x 2 rows = 8 frames, row-major)",
		DescEN:   "clockwise left-semicircle compass head-turn (180 DOWN to 337.5 UP-LEFT) with stationary front-seated torso",
	},
}

func resolveWeRowSpec(row int, rowCode string) weRowSpec {
	code := strings.ToUpper(strings.TrimSpace(rowCode))
	if sp, ok := weRowSpecs[code]; ok {
		return sp
	}
	if row >= 0 && row <= 10 {
		k := fmt.Sprintf("R%02d", row)
		if sp, ok := weRowSpecs[k]; ok {
			return sp
		}
	}
	return weRowSpecs["R00"]
}

type WorkshopEngine struct {
	store           *PackStore
	mu              sync.Mutex
	cartoonSessions map[string]*cartoonSessionCache
	rowSessions     map[string]*rowSessionCache
}

func NewWorkshopEngine(store *PackStore) *WorkshopEngine {
	return &WorkshopEngine{
		store:           store,
		cartoonSessions: make(map[string]*cartoonSessionCache),
		rowSessions:     make(map[string]*rowSessionCache),
	}
}

func weRandomHex(nBytes int) string {
	if nBytes < 2 {
		nBytes = 4
	}
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func weToNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Bounds().Min.X == 0 && n.Bounds().Min.Y == 0 {
		cp := image.NewNRGBA(n.Bounds())
		copy(cp.Pix, n.Pix)
		return cp
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func weCloneNRGBA(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	dst := image.NewNRGBA(src.Bounds())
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
	work := weToNRGBA(im)
	w, h := work.Bounds().Dx(), work.Bounds().Dy()
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		sc := float64(maxDim) / float64(maxInt(w, h))
		nw := maxInt(1, int(math.Round(float64(w)*sc)))
		nh := maxInt(1, int(math.Round(float64(h)*sc)))
		scaled := image.NewNRGBA(image.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), work, work.Bounds(), xdraw.Src, nil)
		work = scaled
	}
	b, err := weEncodePNG(work)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

func weDecodeImageFromBase64(raw string) (*image.NRGBA, []byte, error) {
	b, _, err := decodeBase64Payload(raw)
	if err != nil {
		return nil, nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, fmt.Errorf("无法解析上传的图片格式，请换用 PNG / JPG / WebP 图片重试")
	}
	return weToNRGBA(im), b, nil
}

// ---------------------------------------------------------------------------
// 1. 升级版多点背景采样 + 抗锯齿羽化去白边 + 主体面积 <8% 安全保护抠图
// ---------------------------------------------------------------------------

func weColorDistSq(r1, g1, b1 uint8, c weRGB) float64 {
	dr := float64(r1) - c.r
	dg := float64(g1) - c.g
	db := float64(b1) - c.b
	return dr*dr + dg*dg + db*db
}

func weMinPaletteDist(r, g, b uint8, palette []weRGB) (float64, weRGB) {
	bestD := 1e18
	var bestC weRGB
	for _, c := range palette {
		d := weColorDistSq(r, g, b, c)
		if d < bestD {
			bestD = d
			bestC = c
		}
	}
	if bestD >= 1e17 {
		return 0, weRGB{255, 255, 255}
	}
	return math.Sqrt(bestD), bestC
}

func weClusterBorderPalette(samples []weRGB) (palette []weRGB, p90 float64, isGreen bool) {
	if len(samples) == 0 {
		return []weRGB{{255, 255, 255}}, 12.0, false
	}
	// 统计量化桶（步长 16）提取最多 3 个主导背景色簇（兼容纯色底、棋盘格双色底、轻微渐变底）
	type bucket struct {
		key   int
		count int
		sumR  float64
		sumG  float64
		sumB  float64
	}
	bmap := make(map[int]*bucket, 32)
	for _, s := range samples {
		qr := clampInt(int(s.r)/16, 0, 15)
		qg := clampInt(int(s.g)/16, 0, 15)
		qb := clampInt(int(s.b)/16, 0, 15)
		k := (qr << 8) | (qg << 4) | qb
		bk, ok := bmap[k]
		if !ok {
			bk = &bucket{key: k}
			bmap[k] = bk
		}
		bk.count++
		bk.sumR += s.r
		bk.sumG += s.g
		bk.sumB += s.b
	}
	list := make([]*bucket, 0, len(bmap))
	for _, bk := range bmap {
		list = append(list, bk)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].key < list[j].key
	})

	total := len(samples)
	for _, bk := range list {
		if len(palette) >= 3 {
			break
		}
		if len(palette) > 0 && bk.count < maxInt(2, total/14) {
			break
		}
		cand := weRGB{
			r: bk.sumR / float64(bk.count),
			g: bk.sumG / float64(bk.count),
			b: bk.sumB / float64(bk.count),
		}
		merged := false
		for i := range palette {
			dr := cand.r - palette[i].r
			dg := cand.g - palette[i].g
			db := cand.b - palette[i].b
			if dr*dr+dg*dg+db*db <= 20*20 {
				palette[i].r = (palette[i].r + cand.r) * 0.5
				palette[i].g = (palette[i].g + cand.g) * 0.5
				palette[i].b = (palette[i].b + cand.b) * 0.5
				merged = true
				break
			}
		}
		if !merged {
			palette = append(palette, cand)
		}
	}
	if len(palette) == 0 {
		palette = []weRGB{{255, 255, 255}}
	}

	dists := make([]float64, len(samples))
	greenHits := 0
	for i, s := range samples {
		d, _ := weMinPaletteDist(uint8(clampFloat(s.r, 0, 255)), uint8(clampFloat(s.g, 0, 255)), uint8(clampFloat(s.b, 0, 255)), palette)
		dists[i] = d
		maxRB := math.Max(s.r, s.b)
		if s.g >= 140 && (s.g-maxRB) >= 50 {
			greenHits++
		}
	}
	sort.Float64s(dists)
	idx90 := clampInt((len(dists)*9)/10, 0, len(dists)-1)
	p90 = dists[idx90]
	isGreen = greenHits*2 >= len(samples)
	return palette, p90, isGreen
}

func weStripThinGridLines(im *image.NRGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if w < 64 || h < 64 {
		return
	}
	rowCounts := make([]int, h)
	for y := 0; y < h; y++ {
		off := y * im.Stride
		cnt := 0
		for x := 0; x < w; x++ {
			if im.Pix[off+x*4+3] > 16 {
				cnt++
			}
		}
		rowCounts[y] = cnt
	}
	maxThickH := maxInt(6, h/95)
	for y := 0; y < h; {
		if float64(rowCounts[y])/float64(w) >= 0.82 {
			y1 := y + 1
			for y1 < h && float64(rowCounts[y1])/float64(w) >= 0.74 {
				y1++
			}
			if y1-y <= maxThickH {
				above, below := 0.0, 0.0
				if y > 0 {
					y0 := maxInt(0, y-6)
					sum := 0
					for k := y0; k < y; k++ {
						sum += rowCounts[k]
					}
					above = float64(sum) / float64((y-y0)*w)
				}
				if y1 < h {
					y2 := minInt(h, y1+6)
					sum := 0
					for k := y1; k < y2; k++ {
						sum += rowCounts[k]
					}
					below = float64(sum) / float64((y2-y1)*w)
				}
				if above <= 0.22 && below <= 0.22 {
					for k := y; k < y1; k++ {
						clear(im.Pix[k*im.Stride : k*im.Stride+w*4])
					}
				}
			}
			y = y1
		} else {
			y++
		}
	}

	colCounts := make([]int, w)
	for x := 0; x < w; x++ {
		cnt := 0
		for y := 0; y < h; y++ {
			if im.Pix[y*im.Stride+x*4+3] > 16 {
				cnt++
			}
		}
		colCounts[x] = cnt
	}
	maxThickV := maxInt(6, w/95)
	for x := 0; x < w; {
		if float64(colCounts[x])/float64(h) >= 0.82 {
			x1 := x + 1
			for x1 < w && float64(colCounts[x1])/float64(h) >= 0.74 {
				x1++
			}
			if x1-x <= maxThickV {
				leftR, rightR := 0.0, 0.0
				if x > 0 {
					x0 := maxInt(0, x-6)
					sum := 0
					for k := x0; k < x; k++ {
						sum += colCounts[k]
					}
					leftR = float64(sum) / float64((x-x0)*h)
				}
				if x1 < w {
					x2 := minInt(w, x1+6)
					sum := 0
					for k := x1; k < x2; k++ {
						sum += colCounts[k]
					}
					rightR = float64(sum) / float64((x2-x1)*h)
				}
				if leftR <= 0.22 && rightR <= 0.22 {
					for y := 0; y < h; y++ {
						off := y * im.Stride
						for k := x; k < x1; k++ {
							p := off + k*4
							im.Pix[p], im.Pix[p+1], im.Pix[p+2], im.Pix[p+3] = 0, 0, 0, 0
						}
					}
				}
			}
			x = x1
		} else {
			x++
		}
	}
}

func weCountOpaquePixels(im *image.NRGBA) int {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	cnt := 0
	for y := 0; y < h; y++ {
		off := y * im.Stride
		for x := 0; x < w; x++ {
			if im.Pix[off+x*4+3] >= 48 {
				cnt++
			}
		}
	}
	return cnt
}

func weGentleEllipticalCutout(orig *image.NRGBA) *image.NRGBA {
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	out := weCloneNRGBA(orig)
	cx := float64(w) * 0.5
	cy := float64(h) * 0.52
	rx := math.Max(1.0, float64(w)*0.46)
	ry := math.Max(1.0, float64(h)*0.47)
	for y := 0; y < h; y++ {
		dy := (float64(y) + 0.5 - cy) / ry
		off := y * out.Stride
		for x := 0; x < w; x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			r := math.Sqrt(dx*dx + dy*dy)
			p := off + x*4
			a := float64(out.Pix[p+3])
			if r >= 1.04 {
				out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
			} else if r > 0.86 {
				t := (r - 0.86) / (1.04 - 0.86)
				fade := 0.5 * (1.0 + math.Cos(t*math.Pi))
				na := uint8(clampFloat(math.Round(a*fade), 0, 255))
				if na < 8 {
					out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
				} else {
					out.Pix[p+3] = na
				}
			}
		}
	}
	return out
}

func weRunFloodCutoutPass(orig *image.NRGBA, palette []weRGB, tol float64, stepTol float64, isGreen bool) *image.NRGBA {
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	out := weCloneNRGBA(orig)
	bgMask := make([]bool, w*h)

	if isGreen {
		greenBg := palette[0]
		if greenBg.g < 120 {
			greenBg = weRGB{0, 255, 0}
		}
		isCandGreen := func(x, y int) bool {
			off := y*orig.Stride + x*4
			r, g, b, a := float64(orig.Pix[off]), float64(orig.Pix[off+1]), float64(orig.Pix[off+2]), orig.Pix[off+3]
			if a < 24 {
				return true
			}
			dist := math.Sqrt((r-greenBg.r)*(r-greenBg.r) + (g-greenBg.g)*(g-greenBg.g) + (b-greenBg.b)*(b-greenBg.b))
			maxRB := math.Max(r, b)
			excess := g - maxRB
			// 保护温润橄榄绿猫眼与小黄蝴蝶
			protOlive := r >= 72 && (g-r) <= 82 && dist >= 70
			protYellow := r >= 170 && g >= 145 && b <= 140 && (r-b) >= 60
			if protOlive || protYellow {
				return false
			}
			return dist <= tol || (g >= 145 && excess >= 60 && r <= 135 && b <= 135)
		}
		queue := make([]int, 0, (w+h)*2)
		push := func(x, y int) {
			idx := y*w + x
			if !bgMask[idx] && isCandGreen(x, y) {
				bgMask[idx] = true
				queue = append(queue, idx)
			}
		}
		for x := 0; x < w; x++ {
			push(x, 0)
			push(x, h-1)
		}
		for y := 0; y < h; y++ {
			push(0, y)
			push(w-1, y)
		}
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			x, y := cur%w, cur/w
			if x > 0 {
				push(x-1, y)
			}
			if x+1 < w {
				push(x+1, y)
			}
			if y > 0 {
				push(x, y-1)
			}
			if y+1 < h {
				push(x, y+1)
			}
		}
		// 内部纯荧光绿孔洞（双腿或尾巴与身体围成的封闭绿幕区）
		for y := 1; y < h-1; y++ {
			off := y * orig.Stride
			for x := 1; x < w-1; x++ {
				idx := y*w + x
				if bgMask[idx] {
					continue
				}
				r, g, b := float64(orig.Pix[off+x*4]), float64(orig.Pix[off+x*4+1]), float64(orig.Pix[off+x*4+2])
				if g >= 180 && (g-math.Max(r, b)) >= 88 && r <= 110 && b <= 110 {
					bgMask[idx] = true
				}
			}
		}
		// 绿幕消溢色与柔和抗锯齿羽化
		for y := 0; y < h; y++ {
			off := y * out.Stride
			for x := 0; x < w; x++ {
				idx := y*w + x
				p := off + x*4
				if bgMask[idx] {
					out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
					continue
				}
				nearBg := (x > 0 && bgMask[idx-1]) || (x+1 < w && bgMask[idx+1]) ||
					(y > 0 && bgMask[idx-w]) || (y+1 < h && bgMask[idx+w])
				if nearBg {
					r, g, b, a := float64(out.Pix[p]), float64(out.Pix[p+1]), float64(out.Pix[p+2]), float64(out.Pix[p+3])
					maxRB := math.Max(r, b)
					excess := g - maxRB
					if excess > 14 {
						ramp := clampFloat((excess-14.0)/68.0, 0, 1)
						na := uint8(clampFloat(math.Round(a*(1.0-0.82*ramp)), 0, 255))
						dg := uint8(clampFloat(math.Round(math.Min(g, maxRB*0.94+g*0.06)), 0, 255))
						if na <= 10 {
							out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
						} else {
							out.Pix[p+1] = dg
							out.Pix[p+3] = na
						}
					}
				}
			}
		}
		weStripThinGridLines(out)
		return out
	}

	queue := make([]int, 0, (w+h)*2)
	tryPush := func(nx, ny int, prevR, prevG, prevB uint8, hasPrev bool) {
		idx := ny*w + nx
		if bgMask[idx] {
			return
		}
		off := ny*orig.Stride + nx*4
		r, g, b, a := orig.Pix[off], orig.Pix[off+1], orig.Pix[off+2], orig.Pix[off+3]
		if a < 28 {
			bgMask[idx] = true
			queue = append(queue, idx)
			return
		}
		dist, _ := weMinPaletteDist(r, g, b, palette)
		okBg := dist <= tol
		if !okBg && hasPrev && stepTol > 0 && dist <= tol*1.48 {
			dr := float64(r) - float64(prevR)
			dg := float64(g) - float64(prevG)
			db := float64(b) - float64(prevB)
			if math.Sqrt(dr*dr+dg*dg+db*db) <= stepTol {
				okBg = true
			}
		}
		if okBg {
			bgMask[idx] = true
			queue = append(queue, idx)
		}
	}

	for x := 0; x < w; x++ {
		tryPush(x, 0, 0, 0, 0, false)
		tryPush(x, h-1, 0, 0, 0, false)
	}
	for y := 0; y < h; y++ {
		tryPush(0, y, 0, 0, 0, false)
		tryPush(w-1, y, 0, 0, 0, false)
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		x, y := cur%w, cur/w
		poff := y*orig.Stride + x*4
		pr, pg, pb := orig.Pix[poff], orig.Pix[poff+1], orig.Pix[poff+2]
		if x > 0 {
			tryPush(x-1, y, pr, pg, pb, true)
		}
		if x+1 < w {
			tryPush(x+1, y, pr, pg, pb, true)
		}
		if y > 0 {
			tryPush(x, y-1, pr, pg, pb, true)
		}
		if y+1 < h {
			tryPush(x, y+1, pr, pg, pb, true)
		}
	}

	// 边缘柔和抗锯齿羽化与去白边（对邻接背景的 1~2 像素边缘按色差平滑衰减 Alpha 并反解背景混色）
	featherOuter := math.Max(tol*1.55, tol+18.0)
	for y := 0; y < h; y++ {
		off := y * out.Stride
		for x := 0; x < w; x++ {
			idx := y*w + x
			p := off + x*4
			if bgMask[idx] {
				out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
				continue
			}
			bgNeighbors := 0
			if x > 0 && bgMask[idx-1] {
				bgNeighbors++
			}
			if x+1 < w && bgMask[idx+1] {
				bgNeighbors++
			}
			if y > 0 && bgMask[idx-w] {
				bgNeighbors++
			}
			if y+1 < h && bgMask[idx+w] {
				bgNeighbors++
			}
			if bgNeighbors == 0 {
				continue
			}
			r, g, b, a := out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3]
			dist, nearestBg := weMinPaletteDist(r, g, b, palette)
			if dist < featherOuter {
				span := math.Max(10.0, featherOuter-tol*0.65)
				factor := clampFloat((dist-tol*0.65)/span, 0.08, 1.0)
				if bgNeighbors >= 3 {
					factor *= 0.72
				} else if bgNeighbors == 2 {
					factor *= 0.86
				}
				na := uint8(clampFloat(math.Round(float64(a)*factor), 0, 255))
				if na <= 12 {
					out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = 0, 0, 0, 0
				} else {
					// 轻微反去白边（Defringe）：剥离半透明边缘混入的浅色背景光晕
					af := math.Max(0.28, float64(na)/255.0)
					ur := clampFloat((float64(r)-(1.0-af)*nearestBg.r)/af, 0, 255)
					ug := clampFloat((float64(g)-(1.0-af)*nearestBg.g)/af, 0, 255)
					ub := clampFloat((float64(b)-(1.0-af)*nearestBg.b)/af, 0, 255)
					out.Pix[p] = uint8(math.Round(float64(r)*0.35 + ur*0.65))
					out.Pix[p+1] = uint8(math.Round(float64(g)*0.35 + ug*0.65))
					out.Pix[p+2] = uint8(math.Round(float64(b)*0.35 + ub*0.65))
					out.Pix[p+3] = na
				}
			}
		}
	}
	weStripThinGridLines(out)
	return out
}

func smartCutoutImage(src image.Image) *image.NRGBA {
	orig := weToNRGBA(src)
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	if w < 2 || h < 2 {
		return orig
	}

	// 四角 + 四边多点密集采样
	bw := clampInt(minInt(w, h)/28, 1, 6)
	stepX := maxInt(1, w/32)
	stepY := maxInt(1, h/32)
	samples := make([]weRGB, 0, 256)
	totalBorder := 0
	transBorder := 0

	samplePt := func(x, y int) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		totalBorder++
		off := y*orig.Stride + x*4
		a := orig.Pix[off+3]
		if a < 32 {
			transBorder++
			return
		}
		samples = append(samples, weRGB{
			r: float64(orig.Pix[off]),
			g: float64(orig.Pix[off+1]),
			b: float64(orig.Pix[off+2]),
		})
	}

	// 四个角块强化采样
	for dy := 0; dy < bw; dy++ {
		for dx := 0; dx < bw; dx++ {
			samplePt(dx, dy)
			samplePt(w-1-dx, dy)
			samplePt(dx, h-1-dy)
			samplePt(w-1-dx, h-1-dy)
		}
	}
	// 四条边均匀多点采样
	for x := 0; x < w; x += stepX {
		for d := 0; d < bw; d++ {
			samplePt(x, d)
			samplePt(x, h-1-d)
		}
	}
	for y := 0; y < h; y += stepY {
		for d := 0; d < bw; d++ {
			samplePt(d, y)
			samplePt(w-1-d, y)
		}
	}

	// 若边缘本就透明（占比 >= 42%），仅清理残留分割细线后原样返回
	if totalBorder > 0 && float64(transBorder)/float64(totalBorder) >= 0.42 {
		clean := weCloneNRGBA(orig)
		weStripThinGridLines(clean)
		if weCountOpaquePixels(clean) > 0 {
			return clean
		}
		return orig
	}

	palette, p90, isGreen := weClusterBorderPalette(samples)
	totalPixels := w * h
	minSafeOpaque := maxInt(1, (totalPixels*8)/100) // 8% 主体面积安全红线

	if isGreen {
		tol := clampFloat(p90*1.6+52.0, 56.0, 92.0)
		cand := weRunFloodCutoutPass(orig, palette, tol, 0, true)
		if weCountOpaquePixels(cand) >= minSafeOpaque {
			return cand
		}
		candTight := weRunFloodCutoutPass(orig, palette, 34.0, 0, true)
		if weCountOpaquePixels(candTight) >= minSafeOpaque {
			return candTight
		}
		return weGentleEllipticalCutout(orig)
	}

	baseTol := clampFloat(p90*1.45+16.0, 22.0, 46.0)
	// 第一轮：带轻微渐变步进容差的自适应多簇抠图
	pass1 := weRunFloodCutoutPass(orig, palette, baseTol, 8.5, false)
	if weCountOpaquePixels(pass1) >= minSafeOpaque {
		return pass1
	}

	// 第二轮（白猫白墙防误伤）：自动收紧容差并关闭渐变扩散重试
	pass2 := weRunFloodCutoutPass(orig, palette, math.Max(12.0, baseTol*0.52), 0, false)
	if weCountOpaquePixels(pass2) >= minSafeOpaque {
		return pass2
	}

	// 第三轮：极低容差边缘试探
	pass3 := weRunFloodCutoutPass(orig, palette, 8.5, 0, false)
	if weCountOpaquePixels(pass3) >= minSafeOpaque {
		return pass3
	}

	// 兜底安全保护：退回温柔椭圆主体裁切，确保绝不把猫咪抠没
	return weGentleEllipticalCutout(orig)
}

// ---------------------------------------------------------------------------
// 2. 图像几何分析、紧裁、主色调提取与朝向识别（/api/workshop/analyze）
// ---------------------------------------------------------------------------

func weForegroundBBox(im *image.NRGBA, alphaThresh uint8) (image.Rectangle, int) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	minX, minY := w, h
	maxX, maxY := -1, -1
	count := 0
	for y := 0; y < h; y++ {
		off := y * im.Stride
		for x := 0; x < w; x++ {
			if im.Pix[off+x*4+3] > alphaThresh {
				count++
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return image.Rect(0, 0, w, h), 0
	}
	return image.Rect(minX, minY, maxX+1, maxY+1), count
}

func weCropTight(im *image.NRGBA) *image.NRGBA {
	rect, cnt := weForegroundBBox(im, 16)
	if cnt == 0 {
		return weCloneNRGBA(im)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	xdraw.Draw(dst, dst.Bounds(), im, rect.Min, xdraw.Src)
	return dst
}

func weRenderCenteredPreview(tight *image.NRGBA, boxW, boxH, pad int) *image.NRGBA {
	canvas := image.NewNRGBA(image.Rect(0, 0, boxW, boxH))
	sw, sh := tight.Bounds().Dx(), tight.Bounds().Dy()
	if sw < 1 || sh < 1 {
		return canvas
	}
	availW := maxInt(8, boxW-pad*2)
	availH := maxInt(8, boxH-pad*2)
	sc := math.Min(float64(availW)/float64(sw), float64(availH)/float64(sh))
	nw := maxInt(1, int(math.Round(float64(sw)*sc)))
	nh := maxInt(1, int(math.Round(float64(sh)*sc)))
	ox := (boxW - nw) / 2
	oy := (boxH - nh) / 2
	xdraw.CatmullRom.Scale(canvas, image.Rect(ox, oy, ox+nw, oy+nh), tight, tight.Bounds(), xdraw.Over, nil)
	return canvas
}

func weDetectSideFacesRight(tight *image.NRGBA) bool {
	w, h := tight.Bounds().Dx(), tight.Bounds().Dy()
	if w < 6 || h < 6 {
		return true
	}
	upperH := maxInt(2, int(float64(h)*0.58))
	midX := w / 2
	leftMass, rightMass := 0, 0
	for y := 0; y < upperH; y++ {
		off := y * tight.Stride
		for x := 0; x < w; x++ {
			if tight.Pix[off+x*4+3] > 24 {
				if x < midX {
					leftMass++
				} else {
					rightMass++
				}
			}
		}
	}
	return rightMass >= leftMass
}

var weRoleLabelsZH = map[string]string{
	"front":        "正面",
	"left_side":    "左侧面",
	"right_side":   "右侧面",
	"back":         "背面",
	"top":          "顶面",
	"face_closeup": "脸部特写",
	"action":       "动作姿态",
	"sleep":        "安睡姿态",
	"sit":          "端坐姿态",
}

func weNormalizeRoleHint(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "auto":
		return ""
	case "front", "sit", "seated":
		if s == "sit" {
			return "sit"
		}
		return "front"
	case "left", "left_side", "left-side":
		return "left_side"
	case "right", "right_side", "right-side", "side":
		return "right_side"
	case "back", "rear":
		return "back"
	case "top", "overhead":
		return "top"
	case "face", "face_closeup", "closeup", "head":
		return "face_closeup"
	case "sleep", "nap", "sleeping", "rest":
		return "sleep"
	case "action", "jump", "play", "hold", "extras", "extra":
		return "action"
	default:
		return "front"
	}
}

func weInferRoleFromFilename(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "sleep") || strings.Contains(low, "nap") || strings.Contains(low, "睡") || strings.Contains(low, "趴"):
		return "sleep"
	case strings.Contains(low, "left") || strings.Contains(low, "左"):
		return "left_side"
	case strings.Contains(low, "right") || strings.Contains(low, "右"):
		return "right_side"
	case strings.Contains(low, "back") || strings.Contains(low, "背"):
		return "back"
	case strings.Contains(low, "top") || strings.Contains(low, "顶") || strings.Contains(low, "俯"):
		return "top"
	case strings.Contains(low, "face") || strings.Contains(low, "脸") || strings.Contains(low, "头"):
		return "face_closeup"
	case strings.Contains(low, "sit") || strings.Contains(low, "坐"):
		return "sit"
	case strings.Contains(low, "jump") || strings.Contains(low, "action") || strings.Contains(low, "跳"):
		return "action"
	default:
		return ""
	}
}

func weInferPhotoRole(tight *image.NRGBA, origW, origH, index int, explicitRole, fileName string, flipSide bool) (uiRole string, slotRole string) {
	norm := weNormalizeRoleHint(explicitRole)
	if norm == "" {
		norm = weInferRoleFromFilename(fileName)
	}
	if norm == "" {
		tw, th := tight.Bounds().Dx(), tight.Bounds().Dy()
		aspect := float64(tw) / float64(maxInt(1, th))
		fill := float64(tw*th) / float64(maxInt(1, origW*origH))
		if aspect >= 1.48 {
			// 扁宽低伏轮廓：区分侧面行走与蜷缩趴睡
			upperH := maxInt(2, th/2)
			midX := tw / 2
			lCnt, rCnt := 0, 0
			for y := 0; y < upperH; y++ {
				off := y * tight.Stride
				for x := 0; x < tw; x++ {
					if tight.Pix[off+x*4+3] > 24 {
						if x < midX {
							lCnt++
						} else {
							rCnt++
						}
					}
				}
			}
			asym := math.Abs(float64(lCnt-rCnt)) / float64(maxInt(1, lCnt+rCnt))
			if asym < 0.12 && aspect >= 1.55 && index > 0 {
				norm = "sleep"
			} else if rCnt >= lCnt {
				norm = "right_side"
			} else {
				norm = "left_side"
			}
		} else if aspect >= 1.24 && index > 0 {
			if weDetectSideFacesRight(tight) {
				norm = "right_side"
			} else {
				norm = "left_side"
			}
		} else if index > 0 && fill >= 0.72 && aspect >= 0.86 && aspect <= 1.16 {
			norm = "face_closeup"
		} else {
			norm = "front"
		}
	}

	if flipSide {
		if norm == "left_side" {
			norm = "right_side"
		} else if norm == "right_side" {
			norm = "left_side"
		}
	}

	slotRole = norm
	uiRole = norm
	if uiRole == "sleep" {
		uiRole = "action"
	} else if uiRole == "sit" {
		uiRole = "front"
	}
	return uiRole, slotRole
}

func weExtractSuggestedColor(cuts []*image.NRGBA) string {
	var sumR, sumG, sumB, weightSum float64
	var allR, allG, allB float64
	allCnt := 0

	for _, im := range cuts {
		if im == nil {
			continue
		}
		w, h := im.Bounds().Dx(), im.Bounds().Dy()
		stepX := maxInt(1, w/40)
		stepY := maxInt(1, h/40)
		for y := h / 8; y < (h*7)/8; y += stepY {
			off := y * im.Stride
			for x := w / 8; x < (w*7)/8; x += stepX {
				p := off + x*4
				if im.Pix[p+3] < 180 {
					continue
				}
				r, g, b := float64(im.Pix[p]), float64(im.Pix[p+1]), float64(im.Pix[p+2])
				allR += r
				allG += g
				allB += b
				allCnt++

				maxC := math.Max(r, math.Max(g, b))
				minC := math.Min(r, math.Min(g, b))
				sat := 0.0
				if maxC > 0 {
					sat = (maxC - minC) / maxC
				}
				lum := 0.299*r + 0.587*g + 0.114*b
				if lum > 242 || lum < 18 {
					continue
				}
				wgt := 1.0 + sat*2.6
				sumR += r * wgt
				sumG += g * wgt
				sumB += b * wgt
				weightSum += wgt
			}
		}
	}

	var fr, fg, fb uint8
	if weightSum > 8 {
		fr = uint8(clampFloat(math.Round(sumR/weightSum), 28, 224))
		fg = uint8(clampFloat(math.Round(sumG/weightSum), 28, 224))
		fb = uint8(clampFloat(math.Round(sumB/weightSum), 28, 224))
	} else if allCnt > 0 {
		fr = uint8(clampFloat(math.Round(allR/float64(allCnt)), 32, 210))
		fg = uint8(clampFloat(math.Round(allG/float64(allCnt)), 32, 210))
		fb = uint8(clampFloat(math.Round(allB/float64(allCnt)), 32, 210))
	} else {
		return "#005b36"
	}
	return fmt.Sprintf("#%02x%02x%02x", fr, fg, fb)
}

type weUploadedPhoto struct {
	Name       string
	Orig       *image.NRGBA
	Cutout     *image.NRGBA
	Tight      *image.NRGBA
	UIRole     string
	SlotRole   string
	RoleLabel  string
	PreviewURL string
}

func weParseUploadedPhotos(rawObj map[string]any) ([]weUploadedPhoto, bool, error) {
	flipSide, _ := rawObj["flipSide"].(bool)
	if facets, ok := rawObj["facets"].(map[string]any); ok {
		if fs, ok2 := facets["flipSide"].(bool); ok2 {
			flipSide = fs
		}
	}

	type rawEntry struct {
		name string
		b64  string
		role string
	}
	var entries []rawEntry

	appendDict := func(d map[string]any, fallbackRole string) {
		if len(entries) >= 16 {
			return
		}
		var b64 string
		for _, k := range []string{"dataUrl", "imageDataUrl", "imageBase64", "pngBase64", "base64"} {
			if s, ok := d[k].(string); ok && strings.TrimSpace(s) != "" {
				b64 = s
				break
			}
		}
		if b64 == "" {
			return
		}
		name, _ := d["name"].(string)
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("photo_%d.png", len(entries)+1)
		}
		role, _ := d["manualRole"].(string)
		if strings.TrimSpace(role) == "" || role == "auto" {
			role, _ = d["roleHint"].(string)
		}
		if strings.TrimSpace(role) == "" || role == "auto" {
			role, _ = d["role"].(string)
		}
		if strings.TrimSpace(role) == "" || role == "auto" {
			role = fallbackRole
		}
		entries = append(entries, rawEntry{name: name, b64: b64, role: role})
	}

	if rawFiles, ok := rawObj["files"].([]any); ok && len(rawFiles) > 0 {
		for _, it := range rawFiles {
			switch v := it.(type) {
			case map[string]any:
				appendDict(v, "")
			case string:
				if len(entries) < 16 && strings.TrimSpace(v) != "" {
					entries = append(entries, rawEntry{name: fmt.Sprintf("photo_%d.png", len(entries)+1), b64: v})
				}
			}
		}
	}

	if len(entries) == 0 {
		if facets, ok := rawObj["facets"].(map[string]any); ok {
			roleOrder := []string{"front", "left_side", "right_side", "back", "top", "face_closeup", "action", "sleep", "sit"}
			for _, rk := range roleOrder {
				val, exists := facets[rk]
				if !exists {
					continue
				}
				switch arr := val.(type) {
				case []any:
					for _, it := range arr {
						if d, ok := it.(map[string]any); ok {
							appendDict(d, rk)
						}
					}
				case map[string]any:
					appendDict(arr, rk)
				}
			}
		}
	}

	if len(entries) == 0 {
		return nil, flipSide, newWorkshopErr(http.StatusBadRequest, "MISSING_INPUT", "请先上传至少 1 张清晰的猫咪照片")
	}

	photos := make([]weUploadedPhoto, 0, len(entries))
	for idx, ent := range entries {
		orig, _, err := weDecodeImageFromBase64(ent.b64)
		if err != nil {
			return nil, flipSide, newWorkshopErr(http.StatusBadRequest, "INVALID_IMAGE", fmt.Sprintf("第 %d 张照片解析失败：%v", idx+1, err))
		}
		cut := smartCutoutImage(orig)
		tight := weCropTight(cut)
		uiRole, slotRole := weInferPhotoRole(tight, orig.Bounds().Dx(), orig.Bounds().Dy(), idx, ent.role, ent.name, flipSide)
		previewIm := weRenderCenteredPreview(tight, 160, 160, 10)
		previewURL, _ := weEncodeDataURL(previewIm, 160)
		lbl := weRoleLabelsZH[slotRole]
		if lbl == "" {
			lbl = weRoleLabelsZH[uiRole]
		}
		if lbl == "" {
			lbl = "正面"
		}
		photos = append(photos, weUploadedPhoto{
			Name:       ent.name,
			Orig:       orig,
			Cutout:     cut,
			Tight:      tight,
			UIRole:     uiRole,
			SlotRole:   slotRole,
			RoleLabel:  lbl,
			PreviewURL: previewURL,
		})
	}
	return photos, flipSide, nil
}

func (e *WorkshopEngine) AnalyzePhotos(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "照片识别参数格式无效")
	}
	photos, _, err := weParseUploadedPhotos(req)
	if err != nil {
		return nil, err
	}

	items := make([]map[string]any, 0, len(photos))
	views := make(map[string]string)
	tights := make([]*image.NRGBA, 0, len(photos))

	for idx, p := range photos {
		tights = append(tights, p.Tight)
		items = append(items, map[string]any{
			"index":          idx,
			"name":           p.Name,
			"role":           p.UIRole,
			"autoRole":       p.UIRole,
			"slotRole":       p.SlotRole,
			"roleLabel":      p.RoleLabel,
			"autoRoleLabel":  p.RoleLabel,
			"previewDataUrl": p.PreviewURL,
			"width":          p.Orig.Bounds().Dx(),
			"height":         p.Orig.Bounds().Dy(),
		})
		if _, exists := views[p.UIRole]; !exists {
			views[p.UIRole] = p.PreviewURL
		}
	}
	if _, ok := views["front"]; !ok && len(photos) > 0 {
		views["front"] = photos[0].PreviewURL
	}

	suggested := weExtractSuggestedColor(tights)
	modeLabel := fmt.Sprintf("已识别 %d 张照片", len(photos))
	return map[string]any{
		"ok":             true,
		"items":          items,
		"views":          views,
		"suggestedColor": suggested,
		"modeLabel":      modeLabel,
		"warnings":       []string{},
	}, nil
}

// ---------------------------------------------------------------------------
// 3. 精灵帧几何变换与零 AI「保留原照」compact-4x3 合成引擎（/api/workshop/synthesize）
// ---------------------------------------------------------------------------

type weCellTransform struct {
	ScaleX      float64
	ScaleY      float64
	OffsetX     int
	OffsetY     int
	BaselineY   int
	PinTop      bool
	PinTopY     int
	MirrorX     bool
	TiltDeg     float64 // 上半身绕腰部温和歪头/前倾角度
	HeadShiftX  float64 // 头部视线横向微移像素
	HeadShiftY  float64 // 头部视线纵向微移像素
	SquintBlink float64 // 0..1 温和眯眼/呼吸柔化系数
}

func weSampleBilinear(src *image.NRGBA, fx, fy float64) (r, g, b, a uint8) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if fx < -0.5 || fy < -0.5 || fx > float64(w)-0.5 || fy > float64(h)-0.5 {
		return 0, 0, 0, 0
	}
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	tx := fx - float64(x0)
	ty := fy - float64(y0)

	getPremul := func(px, py int) (pr, pg, pb, pa float64) {
		if px < 0 || px >= w || py < 0 || py >= h {
			return 0, 0, 0, 0
		}
		off := py*src.Stride + px*4
		af := float64(src.Pix[off+3]) / 255.0
		return float64(src.Pix[off]) * af, float64(src.Pix[off+1]) * af, float64(src.Pix[off+2]) * af, af
	}

	r00, g00, b00, a00 := getPremul(x0, y0)
	r10, g10, b10, a10 := getPremul(x0+1, y0)
	r01, g01, b01, a01 := getPremul(x0, y0+1)
	r11, g11, b11, a11 := getPremul(x0+1, y0+1)

	w00 := (1 - tx) * (1 - ty)
	w10 := tx * (1 - ty)
	w01 := (1 - tx) * ty
	w11 := tx * ty

	pa := a00*w00 + a10*w10 + a01*w01 + a11*w11
	if pa <= 0.015 {
		return 0, 0, 0, 0
	}
	pr := (r00*w00 + r10*w10 + r01*w01 + r11*w11) / pa
	pg := (g00*w00 + g10*w10 + g01*w01 + g11*w11) / pa
	pb := (b00*w00 + b10*w10 + b01*w01 + b11*w11) / pa
	return uint8(clampFloat(math.Round(pr), 0, 255)),
		uint8(clampFloat(math.Round(pg), 0, 255)),
		uint8(clampFloat(math.Round(pb), 0, 255)),
		uint8(clampFloat(math.Round(pa*255.0), 0, 255))
}

// weRenderPoseCell 将紧裁主体渲染到 192×208 标准透明单元格，支持脚底锁定、悬空摆动、歪头关节插值与眼神偏移
func weRenderPoseCell(tight *image.NRGBA, tf weCellTransform) *image.NRGBA {
	cell := image.NewNRGBA(image.Rect(0, 0, weCellW, weCellH))
	if tight == nil {
		return cell
	}
	src := tight
	if tf.MirrorX {
		src = weCloneNRGBA(tight)
		flipHorizontalNRGBA(src)
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw < 1 || sh < 1 {
		return cell
	}

	sx := tf.ScaleX
	if sx <= 0 {
		sx = 1.0
	}
	sy := tf.ScaleY
	if sy <= 0 {
		sy = 1.0
	}
	baseline := tf.BaselineY
	if baseline <= 0 {
		baseline = 196
	}

	maxW := float64(weCellW - 24)
	maxH := float64(minInt(baseline-10, weCellH-18))
	if tf.PinTop {
		maxW = float64(weCellW - 44)
		maxH = float64(weCellH - 22)
	}
	baseFit := math.Min(maxW/float64(sw), maxH/float64(sh))
	targetW := maxInt(8, int(math.Round(float64(sw)*baseFit*sx)))
	targetH := maxInt(8, int(math.Round(float64(sh)*baseFit*sy)))
	if targetW > weCellW-6 {
		targetW = weCellW - 6
	}
	if targetH > weCellH-6 {
		targetH = weCellH - 6
	}

	scaled := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, src.Bounds(), xdraw.Src, nil)

	// 若需上半身歪头、头部微移、悬空钟摆或眨眼柔化，在 scaled 空间做平滑形变
	if math.Abs(tf.TiltDeg) > 0.05 || math.Abs(tf.HeadShiftX) > 0.05 || math.Abs(tf.HeadShiftY) > 0.05 || tf.SquintBlink > 0.05 {
		warped := image.NewNRGBA(image.Rect(0, 0, weCellW, weCellH))
		ox := (weCellW-targetW)/2 + tf.OffsetX
		oy := baseline - targetH + tf.OffsetY
		if tf.PinTop {
			pinY := tf.PinTopY
			if pinY <= 0 {
				pinY = 12
			}
			oy = pinY + tf.OffsetY
		}

		cx := float64(ox) + float64(targetW)*0.5
		pivotY := float64(oy) + float64(targetH)*0.52
		if tf.PinTop {
			pivotY = float64(oy) + float64(targetH)*0.18
		}
		rad := tf.TiltDeg * math.Pi / 180.0
		cosA, sinA := math.Cos(-rad), math.Sin(-rad)

		for y := 0; y < weCellH; y++ {
			off := y * warped.Stride
			relFrac := (float64(y) - float64(oy)) / float64(maxInt(1, targetH))
			// 计算关节权重：拎起模式头部固定、下半身摆动；常规坐姿下半身稳踩地面、上半身平滑歪头/转视
			var wgt float64
			if tf.PinTop {
				wgt = clampFloat((relFrac-0.16)/0.55, 0, 1)
			} else {
				wgt = clampFloat((0.60-relFrac)/0.34, 0, 1)
			}

			for x := 0; x < weCellW; x++ {
				fx := float64(x) - tf.HeadShiftX*wgt
				fy := float64(y) - tf.HeadShiftY*wgt
				if math.Abs(tf.TiltDeg) > 0.05 && wgt > 0 {
					dx := fx - cx
					dy := fy - pivotY
					rx := dx*cosA - dy*sinA + cx
					ry := dx*sinA + dy*cosA + pivotY
					fx = fx*(1.0-wgt) + rx*wgt
					fy = fy*(1.0-wgt) + ry*wgt
				}
				// 温和眨眼带微压缩（眼部约位于高度 26%~40% 区间）
				if tf.SquintBlink > 0.05 && relFrac >= 0.22 && relFrac <= 0.44 {
					bandCenter := float64(oy) + float64(targetH)*0.33
					fy = bandCenter + (fy-bandCenter)*(1.0+tf.SquintBlink*0.26)
				}
				r, g, b, a := weSampleBilinear(scaled, fx-float64(ox), fy-float64(oy))
				if a > 0 {
					p := off + x*4
					warped.Pix[p], warped.Pix[p+1], warped.Pix[p+2], warped.Pix[p+3] = r, g, b, a
				}
			}
		}
		return warped
	}

	ox := (weCellW-targetW)/2 + tf.OffsetX
	oy := baseline - targetH + tf.OffsetY
	if tf.PinTop {
		pinY := tf.PinTopY
		if pinY <= 0 {
			pinY = 12
		}
		oy = pinY + tf.OffsetY
	}
	ox = clampInt(ox, 0, maxInt(0, weCellW-targetW))
	oy = clampInt(oy, 0, maxInt(0, weCellH-targetH))
	xdraw.Draw(cell, image.Rect(ox, oy, ox+targetW, oy+targetH), scaled, image.Point{}, xdraw.Over)
	return cell
}

func wePasteCell(sheet *image.NRGBA, col, row int, cell *image.NRGBA) {
	if sheet == nil || cell == nil {
		return
	}
	dstRect := image.Rect(col*weCellW, row*weCellH, (col+1)*weCellW, (row+1)*weCellH)
	xdraw.Draw(sheet, dstRect, cell, image.Point{}, xdraw.Src)
}

func weDrawFilledCircle(im *image.NRGBA, cx, cy, rad float64, col color.NRGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	x0 := maxInt(0, int(math.Floor(cx-rad-1)))
	x1 := minInt(w-1, int(math.Ceil(cx+rad+1)))
	y0 := maxInt(0, int(math.Floor(cy-rad-1)))
	y1 := minInt(h-1, int(math.Ceil(cy+rad+1)))
	for y := y0; y <= y1; y++ {
		off := y * im.Stride
		for x := x0; x <= x1; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			cov := clampFloat(rad+0.5-d, 0, 1)
			if cov <= 0 {
				continue
			}
			sa := float64(col.A) / 255.0 * cov
			p := off + x*4
			da := float64(im.Pix[p+3]) / 255.0
			outA := sa + da*(1.0-sa)
			if outA <= 0.001 {
				continue
			}
			im.Pix[p] = uint8(clampFloat(math.Round((float64(col.R)*sa+float64(im.Pix[p])*da*(1.0-sa))/outA), 0, 255))
			im.Pix[p+1] = uint8(clampFloat(math.Round((float64(col.G)*sa+float64(im.Pix[p+1])*da*(1.0-sa))/outA), 0, 255))
			im.Pix[p+2] = uint8(clampFloat(math.Round((float64(col.B)*sa+float64(im.Pix[p+2])*da*(1.0-sa))/outA), 0, 255))
			im.Pix[p+3] = uint8(clampFloat(math.Round(outA*255.0), 0, 255))
		}
	}
}

func weDrawYellowButterfly(cell *image.NRGBA, cx, cy float64, flapPhase float64) {
	wingSpread := 3.2 + 1.8*math.Sin(flapPhase)
	outline := color.NRGBA{48, 38, 16, 235}
	gold := color.NRGBA{252, 211, 52, 250}
	hi := color.NRGBA{255, 243, 156, 245}
	weDrawFilledCircle(cell, cx-wingSpread, cy-2.0, 4.4, outline)
	weDrawFilledCircle(cell, cx+wingSpread*0.85, cy-1.5, 4.0, outline)
	weDrawFilledCircle(cell, cx-wingSpread, cy-2.0, 3.3, gold)
	weDrawFilledCircle(cell, cx+wingSpread*0.85, cy-1.5, 2.9, gold)
	weDrawFilledCircle(cell, cx-wingSpread*0.9, cy+2.2, 2.5, gold)
	weDrawFilledCircle(cell, cx-wingSpread, cy-2.3, 1.4, hi)
}

func weDrawPinkYarnBall(cell *image.NRGBA, cx, cy float64) {
	outline := color.NRGBA{56, 24, 38, 240}
	pink := color.NRGBA{244, 114, 162, 252}
	stripe := color.NRGBA{252, 165, 198, 245}
	weDrawFilledCircle(cell, cx, cy, 12.2, outline)
	weDrawFilledCircle(cell, cx, cy, 10.2, pink)
	weDrawFilledCircle(cell, cx-3.0, cy-3.2, 3.8, stripe)
	weDrawFilledCircle(cell, cx+2.5, cy+2.2, 2.6, stripe)
}

// weSynthesizeCompact4x3 零 AI 纯 Go 合成保留原照模式的 4×3（768×624）动态精灵表
func weSynthesizeCompact4x3(photos []weUploadedPhoto) *image.NRGBA {
	bySlot := make(map[string]*image.NRGBA)
	for i := range photos {
		sr := photos[i].SlotRole
		if _, ok := bySlot[sr]; !ok {
			bySlot[sr] = photos[i].Tight
		}
	}

	front := bySlot["front"]
	if front == nil {
		front = bySlot["sit"]
	}
	if front == nil {
		front = photos[0].Tight
	}

	sitFocus := bySlot["sit"]
	if sitFocus == nil {
		sitFocus = bySlot["face_closeup"]
	}
	if sitFocus == nil {
		sitFocus = front
	}

	// 右向行走基准：优先使用右侧面，次选左侧面水平翻转，否则使用正面轻快前倾
	var walkRight *image.NRGBA
	walkMirror := false
	if bySlot["right_side"] != nil {
		walkRight = bySlot["right_side"]
	} else if bySlot["left_side"] != nil {
		walkRight = bySlot["left_side"]
		walkMirror = true
	} else {
		walkRight = front
	}

	jumpSrc := bySlot["action"]
	if jumpSrc == nil {
		jumpSrc = walkRight
	}

	sleepSrc := bySlot["sleep"]
	hasDedicatedSleep := sleepSrc != nil
	if sleepSrc == nil {
		if bySlot["back"] != nil {
			sleepSrc = bySlot["back"]
		} else {
			sleepSrc = front
		}
	}

	sheet := image.NewNRGBA(image.Rect(0, 0, weCompW, weCompH))

	// Row 0: (0,0) 待机, (0,1) 眨眼呼吸, (0,2) 轻盈跳跃, (0,3) 拎起晃动
	wePasteCell(sheet, 0, 0, weRenderPoseCell(front, weCellTransform{
		ScaleX: 1.0, ScaleY: 1.0, BaselineY: 196,
	}))
	wePasteCell(sheet, 1, 0, weRenderPoseCell(front, weCellTransform{
		ScaleX: 1.02, ScaleY: 0.98, BaselineY: 196, SquintBlink: 0.85, HeadShiftY: 1.5,
	}))
	wePasteCell(sheet, 2, 0, weRenderPoseCell(jumpSrc, weCellTransform{
		ScaleX: 0.95, ScaleY: 1.06, OffsetY: -14, BaselineY: 196, MirrorX: jumpSrc == bySlot["left_side"], TiltDeg: -3.0,
	}))
	wePasteCell(sheet, 3, 0, weRenderPoseCell(front, weCellTransform{
		ScaleX: 0.85, ScaleY: 1.08, PinTop: true, PinTopY: 14, TiltDeg: 2.8,
	}))

	// Row 1: (1, 0..3) 4 帧流畅小碎步弹跳走动（朝右 +X，引擎向左走时自动镜像）
	walkSteps := []weCellTransform{
		{ScaleX: 1.02, ScaleY: 0.98, OffsetX: -2, OffsetY: -1, BaselineY: 196, MirrorX: walkMirror, TiltDeg: 2.4, HeadShiftX: 2.0},
		{ScaleX: 0.98, ScaleY: 1.03, OffsetX: 2, OffsetY: -9, BaselineY: 196, MirrorX: walkMirror, TiltDeg: -1.8, HeadShiftX: 3.0},
		{ScaleX: 1.03, ScaleY: 0.97, OffsetX: 3, OffsetY: 0, BaselineY: 196, MirrorX: walkMirror, TiltDeg: -2.2, HeadShiftX: 2.0},
		{ScaleX: 0.99, ScaleY: 1.02, OffsetX: 0, OffsetY: -7, BaselineY: 196, MirrorX: walkMirror, TiltDeg: 1.6, HeadShiftX: 2.5},
	}
	for c := 0; c < 4; c++ {
		wePasteCell(sheet, c, 1, weRenderPoseCell(walkRight, walkSteps[c]))
	}

	// Row 2: (2, 0..1) 工作专注呼吸微摆 + (2, 2..3) 蜷缩安睡呼吸
	wePasteCell(sheet, 0, 2, weRenderPoseCell(sitFocus, weCellTransform{
		ScaleX: 1.0, ScaleY: 1.0, BaselineY: 196, TiltDeg: -2.2, HeadShiftY: 2.5,
	}))
	wePasteCell(sheet, 1, 2, weRenderPoseCell(sitFocus, weCellTransform{
		ScaleX: 1.015, ScaleY: 0.985, BaselineY: 196, TiltDeg: 1.8, HeadShiftY: 3.0, SquintBlink: 0.35,
	}))

	if hasDedicatedSleep {
		wePasteCell(sheet, 2, 2, weRenderPoseCell(sleepSrc, weCellTransform{
			ScaleX: 1.0, ScaleY: 0.99, BaselineY: 198,
		}))
		wePasteCell(sheet, 3, 2, weRenderPoseCell(sleepSrc, weCellTransform{
			ScaleX: 1.03, ScaleY: 0.96, BaselineY: 198,
		}))
	} else {
		wePasteCell(sheet, 2, 2, weRenderPoseCell(sleepSrc, weCellTransform{
			ScaleX: 1.08, ScaleY: 0.78, BaselineY: 198, SquintBlink: 0.95, TiltDeg: -4.0,
		}))
		wePasteCell(sheet, 3, 2, weRenderPoseCell(sleepSrc, weCellTransform{
			ScaleX: 1.11, ScaleY: 0.75, BaselineY: 198, SquintBlink: 0.95, TiltDeg: -4.5,
		}))
	}
	return sheet
}

func (e *WorkshopEngine) SynthesizePhotos(raw []byte) (PetPack, PetVariant, map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return PetPack{}, PetVariant{}, nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "照片合成参数格式无效")
	}
	photos, _, err := weParseUploadedPhotos(req)
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}

	sheet := weSynthesizeCompact4x3(photos)
	sheetPNG, err := weEncodePNG(sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}
	thumbPNG, _ := generateSquareThumbPNG(sheetPNG, 4, 3)

	tights := make([]*image.NRGBA, 0, len(photos))
	for _, p := range photos {
		tights = append(tights, p.Tight)
	}
	colHex, _ := req["color"].(string)
	colHex = strings.TrimSpace(colHex)
	if colHex == "" {
		colHex = weExtractSuggestedColor(tights)
	}
	packID, _ := req["packId"].(string)
	packName, _ := req["packName"].(string)
	varID, _ := req["variantId"].(string)
	varName, _ := req["variantName"].(string)
	if strings.TrimSpace(varName) == "" {
		varName, _ = req["name"].(string)
	}
	asym := true
	if b, ok := req["asymmetric"].(bool); ok {
		asym = b
	}
	activate := true
	if b, ok := req["activate"].(bool); ok {
		activate = b
	}

	impReq := ImportSpriteRequest{
		PackID:            packID,
		PackName:          packName,
		VariantID:         varID,
		VariantName:       varName,
		Color:             colHex,
		Layout:            "compact-4x3",
		FrameWidth:        weCellW,
		FrameHeight:       weCellH,
		Cols:              4,
		Rows:              3,
		Asymmetric:        asym,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(sheetPNG),
		ThumbBase64:       base64.StdEncoding.EncodeToString(thumbPNG),
		Activate:          activate,
	}
	pack, variant, err := e.store.ImportSprite(impReq)
	if err != nil {
		return PetPack{}, PetVariant{}, nil, err
	}
	return pack, variant, map[string]any{
		"ok":       true,
		"pack":     pack,
		"variant":  variant,
		"packs":    e.store.Packs(),
		"activate": activate,
	}, nil
}

// ---------------------------------------------------------------------------
// 4. 外部接力素材打包（/api/workshop/cartoon/prepare-bundle）
// ---------------------------------------------------------------------------

// 极简 5×7 像素点阵字模（零系统字体依赖，在任何无字库 Windows 环境均可清晰印制 #1..#16 编号角标）
var weTinyGlyphs = map[byte][7]uint8{
	'#': {0x0A, 0x1F, 0x0A, 0x0A, 0x1F, 0x0A, 0x00},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x06, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
}

func weDrawTinyLabel(im *image.NRGBA, x0, y0, scale int, text string, col color.NRGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	cx := x0
	for i := 0; i < len(text); i++ {
		g, ok := weTinyGlyphs[text[i]]
		if !ok {
			cx += 4 * scale
			continue
		}
		for gr := 0; gr < 7; gr++ {
			rowBits := g[gr]
			for gc := 0; gc < 5; gc++ {
				if (rowBits & (1 << (4 - gc))) == 0 {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					py := y0 + gr*scale + dy
					if py < 0 || py >= h {
						continue
					}
					for dx := 0; dx < scale; dx++ {
						px := cx + gc*scale + dx
						if px >= 0 && px < w {
							im.SetNRGBA(px, py, col)
						}
					}
				}
			}
		}
		cx += 6 * scale
	}
}

func weFillRect(im *image.NRGBA, r image.Rectangle, col color.NRGBA) {
	r = r.Intersect(im.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := y * im.Stride
		for x := r.Min.X; x < r.Max.X; x++ {
			p := off + x*4
			im.Pix[p], im.Pix[p+1], im.Pix[p+2], im.Pix[p+3] = col.R, col.G, col.B, col.A
		}
	}
}

func weStrokeRect(im *image.NRGBA, r image.Rectangle, thickness int, col color.NRGBA) {
	weFillRect(im, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+thickness), col)
	weFillRect(im, image.Rect(r.Min.X, r.Max.Y-thickness, r.Max.X, r.Max.Y), col)
	weFillRect(im, image.Rect(r.Min.X, r.Min.Y, r.Min.X+thickness, r.Max.Y), col)
	weFillRect(im, image.Rect(r.Max.X-thickness, r.Min.Y, r.Max.X, r.Max.Y), col)
}

func weBuildMultiPhotoCollage(photos []weUploadedPhoto) *image.NRGBA {
	n := len(photos)
	var cols, rows, cardW, cardH int
	switch {
	case n <= 1:
		cols, rows, cardW, cardH = 1, 1, 680, 680
	case n == 2:
		cols, rows, cardW, cardH = 2, 1, 520, 520
	case n <= 4:
		cols, rows, cardW, cardH = 2, 2, 480, 480
	case n <= 6:
		cols, rows, cardW, cardH = 3, 2, 420, 420
	case n <= 9:
		cols, rows, cardW, cardH = 3, 3, 380, 380
	case n <= 12:
		cols, rows, cardW, cardH = 4, 3, 340, 340
	default:
		cols, rows, cardW, cardH = 4, 4, 320, 320
	}

	margin := 24
	gap := 16
	headerH := 36
	cw := margin*2 + cols*cardW + (cols-1)*gap
	ch := margin*2 + rows*cardH + (rows-1)*gap

	canvas := image.NewNRGBA(image.Rect(0, 0, cw, ch))
	weFillRect(canvas, canvas.Bounds(), color.NRGBA{245, 246, 248, 255})

	roleTagASCII := map[string]string{
		"front": "FRONT", "sit": "FRONT", "left_side": "LEFT", "right_side": "RIGHT",
		"back": "BACK", "top": "TOP", "face_closeup": "FACE", "sleep": "SLEEP", "action": "POSE",
	}

	for idx, p := range photos {
		r := idx / cols
		c := idx % cols
		x0 := margin + c*(cardW+gap)
		y0 := margin + r*(cardH+gap)
		cardRect := image.Rect(x0, y0, x0+cardW, y0+cardH)

		// 纯白卡片底 + 浅灰细边框 + 顶部柔和编号栏
		weFillRect(canvas, cardRect, color.NRGBA{255, 255, 255, 255})
		weFillRect(canvas, image.Rect(x0+2, y0+2, x0+cardW-2, y0+headerH), color.NRGBA{238, 241, 246, 255})
		weStrokeRect(canvas, cardRect, 2, color.NRGBA{212, 217, 225, 255})

		tag := roleTagASCII[p.SlotRole]
		if tag == "" {
			tag = "REF"
		}
		weDrawTinyLabel(canvas, x0+14, y0+11, 2, fmt.Sprintf("#%d %s", idx+1, tag), color.NRGBA{45, 55, 72, 255})

		// 保留原照完整画面（若为透明 PNG 自动垫白底）居中留白排版
		src := p.Orig
		sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
		pad := 18
		availW := maxInt(16, cardW-pad*2)
		availH := maxInt(16, cardH-headerH-pad*2)
		sc := math.Min(float64(availW)/float64(maxInt(1, sw)), float64(availH)/float64(maxInt(1, sh)))
		nw := maxInt(1, int(math.Round(float64(sw)*sc)))
		nh := maxInt(1, int(math.Round(float64(sh)*sc)))
		px := x0 + pad + (availW-nw)/2
		py := y0 + headerH + pad + (availH-nh)/2
		xdraw.CatmullRom.Scale(canvas, image.Rect(px, py, px+nw, py+nh), src, src.Bounds(), xdraw.Over, nil)
	}
	return canvas
}

func weRenderBuiltinDaheiStyleAnchor() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	weFillRect(im, im.Bounds(), color.NRGBA{255, 255, 255, 255})
	fallback := makeFallbackCatImage()
	xdraw.CatmullRom.Scale(im, image.Rect(56, 44, 456, 468), fallback, fallback.Bounds(), xdraw.Over, nil)
	return im
}

func weExtractAnchorCardOnWhite(src *image.NRGBA, isSpriteSheet bool, cols, rows int) *image.NRGBA {
	if src == nil {
		return weRenderBuiltinDaheiStyleAnchor()
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	work := src
	if isSpriteSheet && cols >= 1 && rows >= 1 {
		cw := maxInt(1, w/cols)
		ch := maxInt(1, h/rows)
		cell := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		xdraw.Draw(cell, cell.Bounds(), src, image.Point{0, 0}, xdraw.Src)
		work = weCropTight(smartCutoutImage(cell))
	} else {
		cut := smartCutoutImage(src)
		if weCountOpaquePixels(cut) >= (w*h)/25 {
			work = weCropTight(cut)
		}
	}

	card := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	weFillRect(card, card.Bounds(), color.NRGBA{255, 255, 255, 255})
	pad := 38
	sw, sh := work.Bounds().Dx(), work.Bounds().Dy()
	sc := math.Min(float64(512-pad*2)/float64(maxInt(1, sw)), float64(512-pad*2)/float64(maxInt(1, sh)))
	nw := maxInt(1, int(math.Round(float64(sw)*sc)))
	nh := maxInt(1, int(math.Round(float64(sh)*sc)))
	ox := (512 - nw) / 2
	oy := (512 - nh) / 2
	xdraw.CatmullRom.Scale(card, image.Rect(ox, oy, ox+nw, oy+nh), work, work.Bounds(), xdraw.Over, nil)
	return card
}

func (e *WorkshopEngine) resolveStyleReferenceCard(styleRefRaw any) (styleCard *image.NRGBA, styleLabel string, styleText string, hasStyleImg bool, err error) {
	styleMap, _ := styleRefRaw.(map[string]any)
	kind := "template"
	if styleMap != nil {
		if t, ok := styleMap["type"].(string); ok && strings.TrimSpace(t) != "" {
			kind = strings.ToLower(strings.TrimSpace(t))
		}
		styleText, _ = styleMap["styleText"].(string)
		if styleText == "" {
			styleText, _ = styleMap["style_text"].(string)
		}
		styleText = strings.TrimSpace(styleText)
	}

	if kind == "text-only" || kind == "none" {
		lbl := styleText
		if lbl == "" {
			lbl = "自定义画风"
		}
		return nil, lbl, styleText, false, nil
	}

	if kind == "custom" && styleMap != nil {
		b64, _ := styleMap["dataUrl"].(string)
		if b64 == "" {
			b64, _ = styleMap["imageBase64"].(string)
		}
		if strings.TrimSpace(b64) != "" {
			im, _, derr := weDecodeImageFromBase64(b64)
			if derr != nil {
				return nil, "", "", false, newWorkshopErr(http.StatusBadRequest, "INVALID_STYLE_IMG", "自定义风格参考图无法解析，请换用清晰的 PNG / JPG 图片")
			}
			lbl := styleText
			if lbl == "" {
				lbl = "自定义参考画风"
			}
			return weExtractAnchorCardOnWhite(im, false, 1, 1), lbl, styleText, true, nil
		}
	}

	if kind == "variant" && styleMap != nil {
		pid, _ := styleMap["packId"].(string)
		vid, _ := styleMap["variantId"].(string)
		if IsValidIdentifier(pid) && IsValidIdentifier(vid) {
			_, v, rawBytes := e.store.ResolveVariant(pid, vid)
			if len(rawBytes) > 0 {
				if im, _, derr := image.Decode(bytes.NewReader(rawBytes)); derr == nil {
					return weExtractAnchorCardOnWhite(weToNRGBA(im), v.Cols > 1 || v.Rows > 1, maxInt(1, v.Cols), maxInt(1, v.Rows)), v.Name, styleText, true, nil
				}
			}
		}
	}

	// 默认内置「大黑」卡通画风基准图
	if thumbB, ok := e.store.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		if im, _, derr := image.Decode(bytes.NewReader(thumbB)); derr == nil {
			return weExtractAnchorCardOnWhite(weToNRGBA(im), false, 1, 1), "大黑", styleText, true, nil
		}
	}
	if sheetB, ok := e.store.ReadTemplateBytes("dahei", "spritesheet.webp"); ok {
		if im, _, derr := image.Decode(bytes.NewReader(sheetB)); derr == nil {
			return weExtractAnchorCardOnWhite(weToNRGBA(im), true, 8, 11), "大黑", styleText, true, nil
		}
	}
	return weRenderBuiltinDaheiStyleAnchor(), "大黑", styleText, true, nil
}

func weBuildChineseCartoonPrompt(catName, trait, styleLabel, styleText string, hasStyleImg, asymmetric bool) string {
	targetName := strings.TrimSpace(catName)
	if targetName == "" {
		targetName = "我家猫咪"
	}
	refLabel := strings.TrimSpace(styleLabel)
	if refLabel == "" {
		refLabel = "大黑"
	}
	cleanStyle := strings.TrimSpace(styleText)
	cleanTrait := strings.TrimSpace(trait)

	traitLine := "- 外貌还原：请仔细对照猫咪照片，逐项核对它的脸部斑点、左右花纹差异、眼色鼻头、四爪颜色与尾巴特征。"
	if cleanTrait != "" {
		traitLine = fmt.Sprintf("- 用户重点强调的外貌细节（最高优先级，绝不可漏）：%s。", cleanTrait)
	}
	asymLine := "- 特征一致性：有斑点花纹则精准还原，纯色毛发则保持干净无杂斑，跨格不漂移。"
	if asymmetric {
		asymLine = "- 【特征核对铁律】下笔前须逐项比对猫咪照片，如实还原左右脸、双耳及躯干的不对称花纹与脸斑，逐只核对四爪白袜或色斑高度，锁定真实瞳色、鼻头拼色与尾巴环纹，2×2 四格间严禁斑点漂移或镜像换边。"
	}

	if !hasStyleImg {
		targetStyle := cleanStyle
		if targetStyle == "" {
			targetStyle = "清新可爱的 2D 手绘卡通插画风"
		}
		return strings.Join([]string{
			fmt.Sprintf("请参考上传的猫咪照片（01-cat-photos.png），按「%s」的艺术画风，把「%s」绘制成同风格四格标准设定图（2 列 × 2 行，共 4 个姿势）：", targetStyle, targetName),
			traitLine,
			asymLine,
			fmt.Sprintf("- 目标画风（最高优先级）：严格采用「%s」的笔触、线条与材质质感，不要保留真实照片质感。", targetStyle),
			"- 四个格子姿势安排（1:1 正方形画布等分 2 列 × 2 行，纯白干净背景 #FFFFFF，不要画分割线、边框、阴影或文字）：",
			"  1. 左上：正面端坐睁眼注视，神态自然乖巧；",
			"  2. 右上：侧面朝右轻快迈步；",
			"  3. 左下：蜷缩趴下闭眼安静熟睡；",
			"  4. 右下：被轻轻拎起后颈、四肢自然下垂的呆萌竖直姿态（不要画人手和绳子）。",
			"- 输出方式：请直接输出高清完整单张大图，方便我拖回喵宠工坊使用。",
		}, "\n")
	}

	blendClause := ""
	if cleanStyle != "" {
		blendClause = fmt.Sprintf("并融入「%s」的画风质感，", cleanStyle)
	}
	return strings.Join([]string{
		fmt.Sprintf("请参照图 1（01-style-ref.png）「%s」的画风与头身比例，%s把图 2（02-cat-photos.png）「%s」绘制成同风格猫宠四格标准图（2 列 × 2 行，共 4 个姿势）：", refLabel, blendClause, targetName),
		traitLine,
		asymLine,
		"- 四个格子姿势安排（1:1 正方形画布等分 2 列 × 2 行，纯白干净背景 #FFFFFF，不要画分割线、边框、阴影或文字）：",
		"  1. 左上：正面端坐睁眼注视，神态自然乖巧；",
		"  2. 右上：侧面朝右轻快迈步；",
		"  3. 左下：蜷缩趴下闭眼安静熟睡；",
		"  4. 右下：被轻轻拎起后颈、四肢自然下垂的呆萌竖直姿态（不要画人手和绳子）。",
		fmt.Sprintf("- 画风要求：保持与「%s」一致的线条轮廓与表现力，绝对不要照抄图 1 的毛色花纹，每只猫居中完整、不压边裁切。", refLabel),
		"- 输出方式：请直接输出高清完整单张大图，方便我拖回喵宠工坊使用。",
	}, "\n")
}

func (e *WorkshopEngine) PrepareCartoonBundle(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "打包参数格式无效")
	}
	photos, _, err := weParseUploadedPhotos(req)
	if err != nil {
		return nil, err
	}

	styleCard, styleLabel, styleText, hasStyleImg, err := e.resolveStyleReferenceCard(req["styleRef"])
	if err != nil {
		return nil, err
	}

	catName, _ := req["catName"].(string)
	if strings.TrimSpace(catName) == "" {
		catName = "新猫咪"
	}
	trait, _ := req["trait"].(string)
	customPrompt, _ := req["customPrompt"].(string)
	asym := true
	if b, ok := req["asymmetric"].(bool); ok {
		asym = b
	}
	reveal := true
	if b, ok := req["revealInFinder"].(bool); ok {
		reveal = b
	}

	slug := MakeSafeSlug(catName, "cat")
	sessionID := fmt.Sprintf("%s-%s", slug, weRandomHex(4))
	bundleDir := filepath.Join(e.store.HomeDir, "workshop-bundles", sessionID)
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		return nil, newWorkshopErr(http.StatusInternalServerError, "FS_ERROR", "创建本地参考图打包目录失败："+err.Error())
	}

	collage := weBuildMultiPhotoCollage(photos)
	collagePNG, err := weEncodePNG(collage)
	if err != nil {
		return nil, err
	}

	var filesList []string
	var styleImgPath, subjImgPath, stylePreviewURL string

	if hasStyleImg && styleCard != nil {
		stylePNG, serr := weEncodePNG(styleCard)
		if serr != nil {
			return nil, serr
		}
		styleImgPath = filepath.Join(bundleDir, "01-style-ref.png")
		subjImgPath = filepath.Join(bundleDir, "02-cat-photos.png")
		if err := atomicWriteFile(styleImgPath, stylePNG); err != nil {
			return nil, newWorkshopErr(http.StatusInternalServerError, "FS_WRITE", "写入画风参考图失败："+err.Error())
		}
		if err := atomicWriteFile(subjImgPath, collagePNG); err != nil {
			return nil, newWorkshopErr(http.StatusInternalServerError, "FS_WRITE", "写入猫咪拼合参考图失败："+err.Error())
		}
		filesList = []string{styleImgPath, subjImgPath}
		stylePreviewURL, _ = weEncodeDataURL(styleCard, 480)
	} else {
		subjImgPath = filepath.Join(bundleDir, "01-cat-photos.png")
		if err := atomicWriteFile(subjImgPath, collagePNG); err != nil {
			return nil, newWorkshopErr(http.StatusInternalServerError, "FS_WRITE", "写入猫咪拼合参考图失败："+err.Error())
		}
		filesList = []string{subjImgPath}
	}

	subjPreviewURL, _ := weEncodeDataURL(collage, 560)
	promptText := strings.TrimSpace(customPrompt)
	if promptText == "" {
		promptText = weBuildChineseCartoonPrompt(catName, trait, styleLabel, styleText, hasStyleImg, asym)
	}
	promptPath := filepath.Join(bundleDir, "prompt.txt")
	_ = atomicWriteFile(promptPath, []byte(promptText+"\n"))

	revealed := false
	if reveal && !weShouldSuppressExplorerPopup() {
		targetToSelect := subjImgPath
		if styleImgPath != "" {
			targetToSelect = styleImgPath
		}
		revealed = revealFileInExplorer(targetToSelect)
	}

	return map[string]any{
		"ok":                    true,
		"sessionId":             sessionID,
		"bundleDir":             bundleDir,
		"files":                 filesList,
		"hasStyleImage":         hasStyleImg,
		"styleImagePath":        styleImgPath,
		"subjectImagePath":      subjImgPath,
		"promptFilePath":        promptPath,
		"stylePreviewDataUrl":   stylePreviewURL,
		"subjectPreviewDataUrl": subjPreviewURL,
		"prompt":                promptText,
		"revealed":              revealed,
	}, nil
}

func weShouldSuppressExplorerPopup() bool {
	return strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) == "1" || strings.TrimSpace(os.Getenv("MEOW_NO_EXPLORER")) == "1"
}

// ---------------------------------------------------------------------------
// 5. 自动识别 8x11 / 4x3 / 2x2 / 1x1 切分与 codex-v2-8x11 全套动作合成引擎
// ---------------------------------------------------------------------------

func weFindCleanValley(mass []int, lo, hi, minSideSum int) (bestIdx int, bestVal int, ok bool) {
	n := len(mass)
	if n < 6 {
		return n / 2, 0, false
	}
	lo = clampInt(lo, 1, n-2)
	hi = clampInt(hi, lo+1, n-1)

	prefix := make([]int, n+1)
	for i := 0; i < n; i++ {
		prefix[i+1] = prefix[i] + mass[i]
	}
	total := prefix[n]
	if total < minSideSum*2 {
		mid := (lo + hi) / 2
		return mid, mass[mid], false
	}

	minV := int(1e9)
	valid := make([]int, 0, hi-lo)
	for i := lo; i < hi; i++ {
		if prefix[i] >= minSideSum && (total-prefix[i+1]) >= minSideSum {
			valid = append(valid, i)
			if mass[i] < minV {
				minV = mass[i]
			}
		}
	}
	if len(valid) == 0 {
		mid := (lo + hi) / 2
		return mid, mass[mid], false
	}

	var bestRun, curRun []int
	for _, idx := range valid {
		if mass[idx] <= minV+1 {
			if len(curRun) == 0 || idx == curRun[len(curRun)-1]+1 {
				curRun = append(curRun, idx)
			} else {
				if len(curRun) > len(bestRun) {
					bestRun = curRun
				}
				curRun = []int{idx}
			}
		} else {
			if len(curRun) > len(bestRun) {
				bestRun = curRun
			}
			curRun = nil
		}
	}
	if len(curRun) > len(bestRun) {
		bestRun = curRun
	}
	if len(bestRun) > 0 {
		pick := bestRun[len(bestRun)/2]
		return pick, mass[pick], true
	}
	return valid[0], mass[valid[0]], true
}

func weDetectGridSheetKind(keyed *image.NRGBA) string {
	w, h := keyed.Bounds().Dx(), keyed.Bounds().Dy()
	totalFG := weCountOpaquePixels(keyed)
	if totalFG < 320 || w < 240 || h < 200 {
		return ""
	}

	checkGrid := func(cols, rows int, minCellRatio float64) (occCells, occRows, occCols int, valleyRatio float64) {
		cw := float64(w) / float64(cols)
		ch := float64(h) / float64(rows)
		rSet := make(map[int]bool)
		cSet := make(map[int]bool)
		for r := 0; r < rows; r++ {
			y0 := int(math.Round(float64(r) * ch))
			y1 := minInt(h, int(math.Round(float64(r+1)*ch)))
			for c := 0; c < cols; c++ {
				x0 := int(math.Round(float64(c) * cw))
				x1 := minInt(w, int(math.Round(float64(c+1)*cw)))
				area := maxInt(1, (x1-x0)*(y1-y0))
				fg := 0
				for y := y0; y < y1; y++ {
					off := y * keyed.Stride
					for x := x0; x < x1; x++ {
						if keyed.Pix[off+x*4+3] > 20 {
							fg++
						}
					}
				}
				if fg >= maxInt(32, int(float64(area)*minCellRatio)) {
					occCells++
					rSet[r] = true
					cSet[c] = true
				}
			}
		}
		borderHits, borderTotal := 0, 0
		for c := 1; c < cols; c++ {
			gx := int(math.Round(float64(c) * cw))
			x0, x1 := maxInt(0, gx-2), minInt(w, gx+2)
			for y := 0; y < h; y++ {
				off := y * keyed.Stride
				for x := x0; x < x1; x++ {
					borderTotal++
					if keyed.Pix[off+x*4+3] > 20 {
						borderHits++
					}
				}
			}
		}
		for r := 1; r < rows; r++ {
			gy := int(math.Round(float64(r) * ch))
			y0, y1 := maxInt(0, gy-2), minInt(h, gy+2)
			for y := y0; y < y1; y++ {
				off := y * keyed.Stride
				for x := 0; x < w; x++ {
					borderTotal++
					if keyed.Pix[off+x*4+3] > 20 {
						borderHits++
					}
				}
			}
		}
		bDen := float64(borderHits) / float64(maxInt(1, borderTotal))
		oDen := float64(totalFG) / float64(maxInt(1, w*h))
		return occCells, len(rSet), len(cSet), bDen / math.Max(1e-4, oDen)
	}

	cellAspect8x11 := (float64(w) / 8.0) / math.Max(1.0, float64(h)/11.0)
	if w >= 640 && h >= 880 && math.Abs(cellAspect8x11-(192.0/208.0)) <= 0.16 {
		occ, orow, ocol, vr := checkGrid(8, 11, 0.024)
		if occ >= 18 && orow >= 6 && ocol >= 4 && vr <= 0.65 {
			return "sheet-8x11"
		}
	}

	cellAspect4x3 := (float64(w) / 4.0) / math.Max(1.0, float64(h)/3.0)
	if w >= 320 && h >= 240 && cellAspect4x3 >= 0.72 && cellAspect4x3 <= 1.32 {
		occ, orow, ocol, vr := checkGrid(4, 3, 0.03)
		if occ >= 7 && orow == 3 && ocol >= 3 && vr <= 0.55 {
			return "sheet-4x3"
		}
	}
	return ""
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

// weTrySplitQuad2x2 检测并切分 2×2 四宫格（每格独立二次抠图紧裁，确保边缘干净零粘连）
func weTrySplitQuad2x2(rawImg, keyed *image.NRGBA) (quads [4]*image.NRGBA, isQuad bool) {
	w, h := keyed.Bounds().Dx(), keyed.Bounds().Dy()
	aspect := float64(w) / float64(maxInt(1, h))
	if w < 120 || h < 120 || aspect < 0.62 || aspect > 1.62 {
		return quads, false
	}

	rowMass := make([]int, h)
	colMass := make([]int, w)
	for y := 0; y < h; y++ {
		off := y * keyed.Stride
		for x := 0; x < w; x++ {
			if keyed.Pix[off+x*4+3] > 20 {
				rowMass[y]++
				colMass[x]++
			}
		}
	}

	var rects [4]image.Rectangle
	splitFound := false

	gy, gyVal, gyOK := weFindCleanValley(rowMass, int(float64(h)*0.32), int(float64(h)*0.68), 64)
	if gyOK && float64(gyVal) <= math.Max(10.0, float64(w)*0.055) {
		topCol := make([]int, w)
		botCol := make([]int, w)
		for y := 0; y < gy; y++ {
			off := y * keyed.Stride
			for x := 0; x < w; x++ {
				if keyed.Pix[off+x*4+3] > 20 {
					topCol[x]++
				}
			}
		}
		for y := gy; y < h; y++ {
			off := y * keyed.Stride
			for x := 0; x < w; x++ {
				if keyed.Pix[off+x*4+3] > 20 {
					botCol[x]++
				}
			}
		}
		gxT, vT, okT := weFindCleanValley(topCol, int(float64(w)*0.30), int(float64(w)*0.70), 48)
		gxB, vB, okB := weFindCleanValley(botCol, int(float64(w)*0.30), int(float64(w)*0.70), 48)
		if okT && okB && float64(vT) <= math.Max(10.0, float64(gy)*0.06) && float64(vB) <= math.Max(10.0, float64(h-gy)*0.06) {
			rects[0] = image.Rect(0, 0, gxT, gy)
			rects[1] = image.Rect(gxT, 0, w, gy)
			rects[2] = image.Rect(0, gy, gxB, h)
			rects[3] = image.Rect(gxB, gy, w, h)
			splitFound = true
		}
	}

	if !splitFound {
		gx, gxVal, gxOK := weFindCleanValley(colMass, int(float64(w)*0.30), int(float64(w)*0.70), 64)
		if gxOK && float64(gxVal) <= math.Max(10.0, float64(h)*0.055) {
			lRow := make([]int, h)
			rRow := make([]int, h)
			for y := 0; y < h; y++ {
				off := y * keyed.Stride
				for x := 0; x < gx; x++ {
					if keyed.Pix[off+x*4+3] > 20 {
						lRow[y]++
					}
				}
				for x := gx; x < w; x++ {
					if keyed.Pix[off+x*4+3] > 20 {
						rRow[y]++
					}
				}
			}
			gyL, vL, okL := weFindCleanValley(lRow, int(float64(h)*0.25), int(float64(h)*0.76), 48)
			gyR, vR, okR := weFindCleanValley(rRow, int(float64(h)*0.22), int(float64(h)*0.75), 48)
			if okL && okR && float64(vL) <= math.Max(10.0, float64(gx)*0.06) && float64(vR) <= math.Max(10.0, float64(w-gx)*0.06) {
				rects[0] = image.Rect(0, 0, gx, gyL)
				rects[1] = image.Rect(gx, 0, w, gyR)
				rects[2] = image.Rect(0, gyL, gx, h)
				rects[3] = image.Rect(gx, gyR, w, h)
				splitFound = true
			}
		}
	}

	if !splitFound {
		return quads, false
	}

	validCells := 0
	minCellPixels := maxInt(40, (w*h)/260)
	for i := 0; i < 4; i++ {
		rawSub := weCropSubNRGBA(rawImg, rects[i])
		keySub := weCropSubNRGBA(keyed, rects[i])
		// 对每个象限单独再跑一次自适应抠图取更干净的一版，彻底消除局部底色阴影差异
		indepCut := smartCutoutImage(rawSub)
		chosen := keySub
		indepOpaque := weCountOpaquePixels(indepCut)
		keyOpaque := weCountOpaquePixels(keySub)
		if indepOpaque >= minCellPixels && (keyOpaque < minCellPixels || indepOpaque <= int(float64(keyOpaque)*1.15)) {
			chosen = indepCut
		}
		if weCountOpaquePixels(chosen) >= minCellPixels {
			validCells++
			quads[i] = weCropTight(chosen)
		}
	}
	if validCells < 3 {
		return quads, false
	}
	if quads[0] == nil {
		for i := 1; i < 4; i++ {
			if quads[i] != nil {
				quads[0] = quads[i]
				break
			}
		}
	}
	for i := 1; i < 4; i++ {
		if quads[i] == nil {
			quads[i] = quads[0]
		}
	}
	return quads, true
}

// weSynthesizeCodex8x11 将 2×2 四宫格或 1×1 单图纯 Go 合成为完整的 codex-v2-8x11（1536×2288）11 行全动作表
func weSynthesizeCodex8x11(front, side, sleep, hold, greet *image.NRGBA, hasRealSleep, hasRealHold bool) *image.NRGBA {
	if front == nil {
		front = makeFallbackCatImage()
	}
	sideMirrorToRight := false
	if side == nil {
		side = front
	} else if !weDetectSideFacesRight(side) {
		sideMirrorToRight = true
	}
	if greet == nil {
		greet = front
	}
	if sleep == nil {
		sleep = front
	}
	if hold == nil {
		hold = front
	}

	atlas := image.NewNRGBA(image.Rect(0, 0, weAtlasW, weAtlasH))

	// R00 (0..5): 正面待机呼吸与平滑眨眼循环
	r00Specs := []weCellTransform{
		{ScaleX: 1.00, ScaleY: 1.00, BaselineY: 196},
		{ScaleX: 1.01, ScaleY: 0.99, BaselineY: 196, HeadShiftY: 0.8},
		{ScaleX: 1.015, ScaleY: 0.985, BaselineY: 196, SquintBlink: 0.45, HeadShiftY: 1.2},
		{ScaleX: 1.02, ScaleY: 0.98, BaselineY: 196, SquintBlink: 0.92, HeadShiftY: 1.6},
		{ScaleX: 1.01, ScaleY: 0.99, BaselineY: 196, SquintBlink: 0.40, HeadShiftY: 1.0},
		{ScaleX: 1.00, ScaleY: 1.00, BaselineY: 196},
	}
	for c, tf := range r00Specs {
		wePasteCell(atlas, c, 0, weRenderPoseCell(front, tf))
	}

	// R01 (0..7) 右跑追黄蝴蝶 & R02 (0..7) 左跑追黄蝴蝶
	runFrames := []struct {
		sx, sy float64
		dx, dy int
		tilt   float64
		bfX    float64
		bfY    float64
	}{
		{1.03, 0.95, -4, 0, 2.8, 166, 76},
		{0.99, 1.02, -1, -7, 1.2, 169, 72},
		{1.05, 0.96, 3, -15, -2.5, 172, 67},
		{0.97, 1.04, 5, -18, -4.0, 170, 64},
		{1.04, 0.95, 2, -4, 2.2, 167, 71},
		{0.99, 1.02, 0, -10, 0.8, 169, 69},
		{1.03, 0.98, 2, -13, -1.8, 171, 68},
		{1.01, 0.97, -2, -3, 1.6, 167, 74},
	}
	for c, rf := range runFrames {
		cellR := weRenderPoseCell(side, weCellTransform{
			ScaleX: rf.sx, ScaleY: rf.sy, OffsetX: rf.dx, OffsetY: rf.dy,
			BaselineY: 196, MirrorX: sideMirrorToRight, TiltDeg: rf.tilt, HeadShiftX: 2.5,
		})
		weDrawYellowButterfly(cellR, rf.bfX, rf.bfY, float64(c)*1.25)
		wePasteCell(atlas, c, 1, cellR)

		cellL := weCloneNRGBA(cellR)
		flipHorizontalNRGBA(cellL)
		wePasteCell(atlas, c, 2, cellL)
	}

	// R03 (0..3): 开心点头/挥爪卖萌问候
	r03Specs := []weCellTransform{
		{ScaleX: 1.00, ScaleY: 1.00, BaselineY: 196},
		{ScaleX: 1.02, ScaleY: 0.98, OffsetY: -3, BaselineY: 196, TiltDeg: 3.6, SquintBlink: 0.45, HeadShiftY: 2.2},
		{ScaleX: 1.03, ScaleY: 0.97, OffsetY: -5, BaselineY: 196, TiltDeg: -3.2, SquintBlink: 0.88, HeadShiftY: 3.2},
		{ScaleX: 1.01, ScaleY: 0.99, OffsetY: -1, BaselineY: 196, TiltDeg: 1.2, HeadShiftY: 1.0},
	}
	for c, tf := range r03Specs {
		wePasteCell(atlas, c, 3, weRenderPoseCell(greet, tf))
	}

	// R04 (0..4): 5 阶段自然跳跃
	jumpSrc := side
	jumpMirror := sideMirrorToRight
	r04Jump := []weCellTransform{
		{ScaleX: 1.09, ScaleY: 0.84, OffsetY: 2, BaselineY: 196, MirrorX: jumpMirror, TiltDeg: 3.0},
		{ScaleX: 0.93, ScaleY: 1.08, OffsetY: -13, BaselineY: 196, MirrorX: jumpMirror, TiltDeg: -5.0},
		{ScaleX: 0.98, ScaleY: 1.03, OffsetY: -24, BaselineY: 196, MirrorX: jumpMirror, TiltDeg: -1.0},
		{ScaleX: 0.95, ScaleY: 1.05, OffsetY: -11, BaselineY: 196, MirrorX: jumpMirror, TiltDeg: 4.5},
		{ScaleX: 1.07, ScaleY: 0.88, OffsetY: 1, BaselineY: 196, MirrorX: jumpMirror, TiltDeg: 1.5},
	}
	for c, tf := range r04Jump {
		wePasteCell(atlas, c, 4, weRenderPoseCell(jumpSrc, tf))
	}

	// R04H (5..7): 拎起悬空垂挂与左右钟摆晃动（确保 HasHoldCell / HasHoldSwayLeft / HasHoldSwayRight 全部点亮）
	holdSX, holdSY := 0.82, 1.10
	if hasRealHold {
		holdSX, holdSY = 0.96, 1.02
	}
	wePasteCell(atlas, 5, 4, weRenderPoseCell(hold, weCellTransform{
		ScaleX: holdSX, ScaleY: holdSY, PinTop: true, PinTopY: 12,
	}))
	wePasteCell(atlas, 6, 4, weRenderPoseCell(hold, weCellTransform{
		ScaleX: holdSX, ScaleY: holdSY, PinTop: true, PinTopY: 12, TiltDeg: 8.5, HeadShiftX: -5.0,
	}))
	wePasteCell(atlas, 7, 4, weRenderPoseCell(hold, weCellTransform{
		ScaleX: holdSX, ScaleY: holdSY, PinTop: true, PinTopY: 12, TiltDeg: -8.5, HeadShiftX: 5.0,
	}))

	// R05 (0..7): 单峰好奇/晕眩歪头 8 帧循环
	tiltAngles := []float64{0.0, -4.0, -8.0, -12.0, -15.0, -11.0, -7.0, -3.5}
	for c, ang := range tiltAngles {
		wePasteCell(atlas, c, 5, weRenderPoseCell(front, weCellTransform{
			ScaleX: 1.0, ScaleY: 1.0, BaselineY: 196, TiltDeg: ang, HeadShiftX: ang * 0.22,
		}))
	}

	// R06 (0..5): 蜷缩趴睡 6 帧均匀呼吸
	for c := 0; c < 6; c++ {
		phase := math.Sin(float64(c) / 6.0 * math.Pi * 2.0)
		var tf weCellTransform
		if hasRealSleep {
			tf = weCellTransform{
				ScaleX: 1.0 + 0.02*phase, ScaleY: 0.99 - 0.022*phase, BaselineY: 198,
			}
		} else {
			tf = weCellTransform{
				ScaleX: 1.10 + 0.022*phase, ScaleY: 0.76 - 0.022*phase, BaselineY: 198,
				SquintBlink: 0.95, TiltDeg: -4.5,
			}
		}
		wePasteCell(atlas, c, 6, weRenderPoseCell(sleep, tf))
	}

	// R07 (0..5): 拨弄亮粉色毛线球活泼玩耍
	yarnOffsets := []struct {
		dy    int
		tilt  float64
		ballX float64
		ballY float64
	}{
		{0, 2.5, 132, 184},
		{-4, 4.5, 142, 182},
		{-2, 3.0, 148, 184},
		{-7, -2.0, 136, 179},
		{-10, -3.5, 128, 176},
		{-3, 1.5, 130, 183},
	}
	for c, yo := range yarnOffsets {
		playCell := weRenderPoseCell(front, weCellTransform{
			ScaleX: 1.01, ScaleY: 0.98, OffsetY: yo.dy, BaselineY: 196, TiltDeg: yo.tilt, HeadShiftX: 3.0, HeadShiftY: 2.5,
		})
		weDrawPinkYarnBall(playCell, yo.ballX, yo.ballY)
		wePasteCell(atlas, c, 7, playCell)
	}

	// R08 (0..5): 正面安静低头专注查阅/阅读
	readSquint := []float64{0.15, 0.2, 0.75, 0.25, 0.15, 0.15}
	for c := 0; c < 6; c++ {
		breath := math.Sin(float64(c) / 6.0 * math.Pi * 2.0)
		wePasteCell(atlas, c, 8, weRenderPoseCell(front, weCellTransform{
			ScaleX: 1.0 + 0.008*breath, ScaleY: 0.995 - 0.008*breath, BaselineY: 196,
			HeadShiftY: 4.2, TiltDeg: -1.2 + breath*0.8, SquintBlink: readSquint[c],
		}))
	}

	// R09 (0..7) & R10 (0..7): 顺时针 16 方向平滑视线跟随（0°=正上，90°=正右，180°=正下，270°=正左）
	for sector := 0; sector < 16; sector++ {
		deg := float64(sector) * 22.5
		rad := deg * math.Pi / 180.0
		dx := math.Sin(rad) * 5.2
		dy := -math.Cos(rad) * 3.8
		tilt := math.Sin(rad) * 4.2
		gazeCell := weRenderPoseCell(front, weCellTransform{
			ScaleX: 1.0, ScaleY: 1.0, BaselineY: 196,
			HeadShiftX: dx, HeadShiftY: dy, TiltDeg: tilt,
		})
		if sector < 8 {
			wePasteCell(atlas, sector, 9, gazeCell)
		} else {
			wePasteCell(atlas, sector-8, 10, gazeCell)
		}
	}
	return atlas
}

func (e *WorkshopEngine) importResultFromBytes(imgBytes []byte, catName, mode string, elapsedMs int64) (map[string]any, error) {
	start := time.Now()
	im, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_IMAGE", "没有识别到有效的图片格式，请拖入清晰的 PNG / JPG / WebP 图片")
	}
	rawNRGBA := weToNRGBA(im)
	keyed := smartCutoutImage(rawNRGBA)
	if weCountOpaquePixels(keyed) < 36 {
		return nil, newWorkshopErr(http.StatusBadRequest, "EMPTY_IMAGE", "导入的图片去背后没有检测到有效的猫咪角色画面")
	}

	sessionID := "cs-" + weRandomHex(6)
	sessionDir := filepath.Join(e.store.HomeDir, "cache", "cartoon-sessions", sessionID)
	_ = os.MkdirAll(sessionDir, 0o755)

	var finalSheet *image.NRGBA
	var detectedKind, layout string
	var cols, rows int
	var previews []cartoonPreviewEntry
	var frames []string
	var suggestedColor string

	sheetKind := weDetectGridSheetKind(keyed)
	if sheetKind == "sheet-8x11" || sheetKind == "sheet-4x3" {
		detectedKind = sheetKind
		if sheetKind == "sheet-8x11" {
			layout, cols, rows = "codex-v2-8x11", 8, 11
			finalSheet = image.NewNRGBA(image.Rect(0, 0, weAtlasW, weAtlasH))
		} else {
			layout, cols, rows = "compact-4x3", 4, 3
			finalSheet = image.NewNRGBA(image.Rect(0, 0, weCompW, weCompH))
		}
		xdraw.CatmullRom.Scale(finalSheet, finalSheet.Bounds(), keyed, keyed.Bounds(), xdraw.Src, nil)

		cw := finalSheet.Bounds().Dx() / cols
		ch := finalSheet.Bounds().Dy() / rows
		var sampleCuts []*image.NRGBA
		for r := 0; r < rows && len(previews) < 4; r++ {
			for c := 0; c < cols && len(previews) < 4; c++ {
				sub := weCropSubNRGBA(finalSheet, image.Rect(c*cw, r*ch, (c+1)*cw, (r+1)*ch))
				if weCountOpaquePixels(sub) >= 36 {
					tight := weCropTight(sub)
					sampleCuts = append(sampleCuts, tight)
					pv, _ := weEncodeDataURL(weRenderCenteredPreview(tight, 240, 240, 14), 240)
					previews = append(previews, cartoonPreviewEntry{
						Key:     fmt.Sprintf("frame_%d", len(previews)+1),
						Label:   fmt.Sprintf("第 %d 帧", len(previews)+1),
						DataURL: pv,
					})
					frames = append(frames, pv)
				}
			}
		}
		suggestedColor = weExtractSuggestedColor(sampleCuts)
	} else if quads, ok := weTrySplitQuad2x2(rawNRGBA, keyed); ok {
		detectedKind = "quad-2x2"
		layout, cols, rows = "codex-v2-8x11", 8, 11

		tl, tr, bl, br := quads[0], quads[1], quads[2], quads[3]
		blAspect := float64(bl.Bounds().Dy()) / float64(maxInt(1, bl.Bounds().Dx()))
		brAspect := float64(br.Bounds().Dy()) / float64(maxInt(1, br.Bounds().Dx()))

		var sleepAnchor, holdAnchor, greetAnchor *image.NRGBA
		var labels [4]string
		// 自适应识别左下/右下象限：标准指令为「左下趴睡 + 右下竖直拎起」，亦兼容外部画成「左下挥爪 + 右下趴睡」
		if brAspect < 0.88 && blAspect > 1.02 {
			greetAnchor = bl
			sleepAnchor = br
			holdAnchor = tl
			labels = [4]string{"正面待机", "侧面迈步", "挥爪卖萌", "趴睡小憩"}
		} else {
			sleepAnchor = bl
			holdAnchor = br
			greetAnchor = tl
			labels = [4]string{"正面待机", "侧面迈步", "趴睡小憩", "拎起垂挂"}
		}

		finalSheet = weSynthesizeCodex8x11(tl, tr, sleepAnchor, holdAnchor, greetAnchor, true, brAspect >= 0.95)
		keys := [4]string{"front", "side", "sleep", "hold"}
		for i := 0; i < 4; i++ {
			pv, _ := weEncodeDataURL(weRenderCenteredPreview(quads[i], 240, 240, 14), 240)
			previews = append(previews, cartoonPreviewEntry{
				Key:     keys[i],
				Label:   labels[i],
				DataURL: pv,
			})
			frames = append(frames, pv)
		}
		suggestedColor = weExtractSuggestedColor(quads[:])
	} else {
		detectedKind = "single"
		layout, cols, rows = "codex-v2-8x11", 8, 11
		single := weCropTight(keyed)
		finalSheet = weSynthesizeCodex8x11(single, single, single, single, single, false, false)

		sampleCoords := []struct {
			key   string
			label string
			c, r  int
		}{
			{"front", "正面待机", 0, 0},
			{"side", "轻快奔跑", 2, 1},
			{"sleep", "趴睡小憩", 0, 6},
			{"hold", "拎起晃动", 5, 4},
		}
		for _, sc := range sampleCoords {
			sub := weCropSubNRGBA(finalSheet, image.Rect(sc.c*weCellW, sc.r*weCellH, (sc.c+1)*weCellW, (sc.r+1)*weCellH))
			pv, _ := weEncodeDataURL(weRenderCenteredPreview(weCropTight(sub), 240, 240, 14), 240)
			previews = append(previews, cartoonPreviewEntry{Key: sc.key, Label: sc.label, DataURL: pv})
			frames = append(frames, pv)
		}
		suggestedColor = weExtractSuggestedColor([]*image.NRGBA{single})
	}

	sheetPNG, err := weEncodePNG(finalSheet)
	if err != nil {
		return nil, err
	}
	thumbPNG, _ := generateSquareThumbPNG(sheetPNG, cols, rows)
	sheetPreviewURL, _ := weEncodeDataURL(finalSheet, 640)
	primaryPreview := sheetPreviewURL
	if len(previews) > 0 {
		primaryPreview = previews[0].DataURL
	}

	if elapsedMs <= 0 {
		elapsedMs = time.Since(start).Milliseconds()
	}
	summary := map[string]any{
		"mode":      mode,
		"elapsedMs": elapsedMs,
		"catName":   catName,
	}

	sheetPath := filepath.Join(sessionDir, "spritesheet.png")
	thumbPath := filepath.Join(sessionDir, "thumb.png")
	_ = atomicWriteFile(sheetPath, sheetPNG)
	if len(thumbPNG) > 0 {
		_ = atomicWriteFile(thumbPath, thumbPNG)
	}

	entry := &cartoonSessionCache{
		SessionID:           sessionID,
		DetectedKind:        detectedKind,
		Layout:              layout,
		Cols:                cols,
		Rows:                rows,
		SuggestedColor:      suggestedColor,
		SheetPNG:            sheetPNG,
		ThumbPNG:            thumbPNG,
		SheetPath:           sheetPath,
		ThumbPath:           thumbPath,
		SheetPreviewDataURL: sheetPreviewURL,
		Previews:            previews,
		Frames:              frames,
		Summary:             summary,
		CreatedAt:           time.Now().Unix(),
	}
	_ = atomicWriteJSON(filepath.Join(sessionDir, "session.json"), entry)

	e.mu.Lock()
	if len(e.cartoonSessions) > 24 {
		e.cartoonSessions = make(map[string]*cartoonSessionCache)
	}
	e.cartoonSessions[sessionID] = entry
	e.mu.Unlock()

	return map[string]any{
		"ok":                  true,
		"sessionId":           sessionID,
		"detectedKind":        detectedKind,
		"layout":              layout,
		"cols":                cols,
		"rows":                rows,
		"suggestedColor":      suggestedColor,
		"previewDataUrl":      primaryPreview,
		"sheetPreviewDataUrl": sheetPreviewURL,
		"previews":            previews,
		"frames":              frames,
		"summary":             summary,
	}, nil
}

func (e *WorkshopEngine) ImportCartoonResult(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "导入参数格式无效")
	}
	var b64 string
	for _, k := range []string{"imageDataUrl", "dataUrl", "imageBase64", "pngBase64", "base64"} {
		if s, ok := req[k].(string); ok && strings.TrimSpace(s) != "" {
			b64 = s
			break
		}
	}
	if b64 == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "MISSING_IMAGE", "请先拖入或选择画好的卡通图片")
	}
	imgBytes, _, err := decodeBase64Payload(b64)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_BASE64", err.Error())
	}
	catName, _ := req["catName"].(string)
	return e.importResultFromBytes(imgBytes, catName, "import", 0)
}

func (e *WorkshopEngine) loadCartoonSession(sessionID string) (*cartoonSessionCache, error) {
	if !IsValidIdentifier(sessionID) {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_SESSION", "缺少有效的卡通预览会话编号，请重新导入图片")
	}
	e.mu.Lock()
	cached := e.cartoonSessions[sessionID]
	e.mu.Unlock()
	if cached != nil && len(cached.SheetPNG) > 0 {
		return cached, nil
	}

	sessionDir := filepath.Join(e.store.HomeDir, "cache", "cartoon-sessions", sessionID)
	metaBytes, err := os.ReadFile(filepath.Join(sessionDir, "session.json"))
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "SESSION_EXPIRED", "该次卡通预览已过期，请重新生成或拖入卡通图")
	}
	var loaded cartoonSessionCache
	if err := json.Unmarshal(metaBytes, &loaded); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "SESSION_CORRUPT", "预览缓存读取失败，请重新导入卡通图")
	}
	sheetBytes, err := os.ReadFile(filepath.Join(sessionDir, "spritesheet.png"))
	if err != nil || len(sheetBytes) == 0 {
		return nil, newWorkshopErr(http.StatusBadRequest, "SESSION_MISSING_PNG", "预览精灵图已清理，请重新导入卡通图")
	}
	loaded.SheetPNG = sheetBytes
	loaded.ThumbPNG, _ = os.ReadFile(filepath.Join(sessionDir, "thumb.png"))
	return &loaded, nil
}

func (e *WorkshopEngine) CommitCartoonSession(raw []byte) (PetPack, PetVariant, bool, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return PetPack{}, PetVariant{}, false, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "提交参数格式无效")
	}
	sid, _ := req["sessionId"].(string)
	sess, err := e.loadCartoonSession(strings.TrimSpace(sid))
	if err != nil {
		return PetPack{}, PetVariant{}, false, err
	}

	packID, _ := req["packId"].(string)
	packName, _ := req["packName"].(string)
	varID, _ := req["variantId"].(string)
	varName, _ := req["variantName"].(string)
	if strings.TrimSpace(varName) == "" {
		varName, _ = req["name"].(string)
	}
	colHex, _ := req["color"].(string)
	colHex = strings.TrimSpace(colHex)
	if colHex == "" {
		colHex = sess.SuggestedColor
	}
	if colHex == "" {
		colHex = "#005b36"
	}
	asym := true
	if b, ok := req["asymmetric"].(bool); ok {
		asym = b
	}
	activate := true
	if b, ok := req["activate"].(bool); ok {
		activate = b
	}

	impReq := ImportSpriteRequest{
		PackID:            packID,
		PackName:          packName,
		VariantID:         varID,
		VariantName:       varName,
		Color:             colHex,
		Layout:            sess.Layout,
		FrameWidth:        weCellW,
		FrameHeight:       weCellH,
		Cols:              sess.Cols,
		Rows:              sess.Rows,
		Asymmetric:        asym,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(sess.SheetPNG),
		ThumbBase64:       base64.StdEncoding.EncodeToString(sess.ThumbPNG),
		Activate:          activate,
	}
	pack, variant, err := e.store.ImportSprite(impReq)
	if err != nil {
		return PetPack{}, PetVariant{}, false, err
	}
	return pack, variant, activate, nil
}

// ---------------------------------------------------------------------------
// 6. 纯 Go 远端多模态生图客户端（Gemini 原生 + OpenAI 兼容 + SSRF 防护 + Antigravity 直出）
// ---------------------------------------------------------------------------

func weIsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// 拦截共享运营商 NAT 100.64.0.0/10 与云元数据 169.254.0.0/16
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && (ip4[1]&0xC0) == 64 {
			return false
		}
		if ip4[0] == 0 || ip4[0] >= 224 {
			return false
		}
	}
	return true
}

func weValidatePublicHTTPSURL(rawURL string) (*url.URL, error) {
	uStr := strings.TrimSpace(rawURL)
	if uStr == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_URL", "接口地址不能为空")
	}
	parsed, err := url.Parse(uStr)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_URL", "接口地址格式不合法")
	}
	// 仅在本地单元测试显式设置 MEOW_ALLOW_LOCAL_AI_TEST=1 时放行 127.0.0.1 测试桩
	if strings.TrimSpace(os.Getenv("MEOW_ALLOW_LOCAL_AI_TEST")) == "1" &&
		(parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost") {
		return parsed, nil
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return nil, newWorkshopErr(http.StatusBadRequest, "SSRF_BLOCKED", "安全限制：仅支持加密公网 HTTPS 接口地址")
	}
	if parsed.User != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "SSRF_BLOCKED", "安全限制：接口地址不允许内嵌账号凭据")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_URL", "接口地址缺少有效域名")
	}
	for _, suf := range []string{".local", ".internal", ".localhost", ".lan", ".home.arpa", ".corp", ".intranet"} {
		if host == "localhost" || strings.HasSuffix(host, suf) {
			return nil, newWorkshopErr(http.StatusBadRequest, "SSRF_BLOCKED", "安全限制：禁止访问本机或内网接口地址")
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		if !weIsPublicIP(ip) {
			return nil, newWorkshopErr(http.StatusBadRequest, "SSRF_BLOCKED", "安全限制：禁止访问私有或保留网段地址")
		}
		return parsed, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return nil, newWorkshopErr(http.StatusBadGateway, "DNS_ERROR", fmt.Sprintf("无法连接或解析模型接口域名（%s），请检查网络与接口地址", host))
	}
	for _, ip := range ips {
		if !weIsPublicIP(ip) {
			return nil, newWorkshopErr(http.StatusBadRequest, "SSRF_BLOCKED", "安全限制：接口域名解析到了内网地址，已自动拦截")
		}
	}
	return parsed, nil
}

func weNewSafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("重定向次数过多")
			}
			_, err := weValidatePublicHTTPSURL(req.URL.String())
			return err
		},
	}
}

func weDoCheckedHTTPRequest(method, targetURL string, headers map[string]string, body []byte, timeout time.Duration) ([]byte, error) {
	if _, err := weValidatePublicHTTPSURL(targetURL); err != nil {
		return nil, err
	}
	client := weNewSafeHTTPClient(timeout)
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, targetURL, bodyReader)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "REQ_BUILD", "构造接口请求失败："+err.Error())
	}
	req.Header.Set("User-Agent", "MeowPet-Workshop/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		if os.IsTimeout(err) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
			return nil, newWorkshopErr(http.StatusGatewayTimeout, "TIMEOUT", "等待模型出图超时了，请稍后重试或改用外部画图软件接力")
		}
		return nil, newWorkshopErr(http.StatusBadGateway, "NETWORK_ERR", "连接模型接口失败，请检查网络或自定义接口地址是否正确")
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 48*1024*1024))
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "READ_ERR", "读取模型接口响应失败")
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, newWorkshopErr(resp.StatusCode, "API_AUTH", "接口密钥未通过验证，请检查密钥是否填写完整，或确认该账号支持生图")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, newWorkshopErr(http.StatusTooManyRequests, "API_QUOTA", "当前接口额度已用尽或请求太频繁，建议稍后再试，或改选其他画图软件接力")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(respBytes))
		if len(detail) > 200 {
			detail = detail[:200]
		}
		// 提取常见 JSON 错误字段 message
		var errObj struct {
			Error any `json:"error"`
		}
		if json.Unmarshal(respBytes, &errObj) == nil {
			switch ev := errObj.Error.(type) {
			case map[string]any:
				if m, ok := ev["message"].(string); ok && strings.TrimSpace(m) != "" {
					detail = strings.TrimSpace(m)
				}
			case string:
				if strings.TrimSpace(ev) != "" {
					detail = strings.TrimSpace(ev)
				}
			}
		}
		low := strings.ToLower(detail)
		if strings.Contains(low, "api key") || strings.Contains(low, "api_key") || strings.Contains(low, "unauthorized") || strings.Contains(low, "invalid key") {
			return nil, newWorkshopErr(http.StatusUnauthorized, "API_AUTH", "接口密钥未通过验证，请检查密钥是否填写完整，或确认该账号支持生图")
		}
		if strings.Contains(low, "quota") || strings.Contains(low, "rate limit") || strings.Contains(low, "resource_exhausted") {
			return nil, newWorkshopErr(http.StatusTooManyRequests, "API_QUOTA", "当前接口额度已用尽或请求太频繁，建议稍后再试，或改选其他画图软件接力")
		}
		return nil, newWorkshopErr(http.StatusBadGateway, "API_HTTP_ERROR", fmt.Sprintf("模型生图接口返回异常（状态码 %d）：%s", resp.StatusCode, detail))
	}
	return respBytes, nil
}

var (
	weDataURLRe  = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\s]+`)
	weHTTPSImgRe = regexp.MustCompile(`https://[^\s"'<>)]+\.(?:png|jpg|jpeg|webp)(?:\?[^\s"'<>)]*)?`)
)

func weExtractGeneratedImageBytes(payload map[string]any) ([]byte, error) {
	// 1. Gemini candidates[*].content.parts[*].inlineData.data
	if cands, ok := payload["candidates"].([]any); ok {
		for _, c := range cands {
			cm, _ := c.(map[string]any)
			content, _ := cm["content"].(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, pt := range parts {
				pm, _ := pt.(map[string]any)
				inline, _ := pm["inlineData"].(map[string]any)
				if inline == nil {
					inline, _ = pm["inline_data"].(map[string]any)
				}
				if inline != nil {
					if dataStr, ok := inline["data"].(string); ok && strings.TrimSpace(dataStr) != "" {
						b, _, err := decodeBase64Payload(dataStr)
						if err == nil && len(b) > 0 {
							return b, nil
						}
					}
				}
			}
		}
	}

	// 2. OpenAI Images API data[*].b64_json / data[*].url
	if dataArr, ok := payload["data"].([]any); ok {
		for _, it := range dataArr {
			im, _ := it.(map[string]any)
			if b64, ok := im["b64_json"].(string); ok && strings.TrimSpace(b64) != "" {
				b, _, err := decodeBase64Payload(b64)
				if err == nil && len(b) > 0 {
					return b, nil
				}
			}
			if u, ok := im["url"].(string); ok && strings.TrimSpace(u) != "" {
				u = strings.TrimSpace(u)
				if strings.HasPrefix(u, "data:") {
					b, _, err := decodeBase64Payload(u)
					if err == nil && len(b) > 0 {
						return b, nil
					}
				}
				return weDoCheckedHTTPRequest(http.MethodGet, u, nil, nil, 90*time.Second)
			}
		}
	}

	// 3. OpenAI Chat Completions multimodal choices[*].message
	if choices, ok := payload["choices"].([]any); ok {
		for _, ch := range choices {
			cm, _ := ch.(map[string]any)
			msg, _ := cm["message"].(map[string]any)
			if msg == nil {
				continue
			}
			if imgs, ok := msg["images"].([]any); ok {
				for _, entry := range imgs {
					em, _ := entry.(map[string]any)
					iu, _ := em["image_url"].(map[string]any)
					if iu == nil {
						iu, _ = em["imageUrl"].(map[string]any)
					}
					u := ""
					if iu != nil {
						u, _ = iu["url"].(string)
					}
					if u == "" {
						u, _ = em["url"].(string)
					}
					if u == "" {
						u, _ = em["data"].(string)
					}
					u = strings.TrimSpace(u)
					if u != "" {
						if strings.HasPrefix(u, "data:") || !strings.HasPrefix(u, "http") {
							if b, _, err := decodeBase64Payload(u); err == nil && len(b) > 0 {
								return b, nil
							}
						} else {
							return weDoCheckedHTTPRequest(http.MethodGet, u, nil, nil, 90*time.Second)
						}
					}
				}
			}

			switch content := msg["content"].(type) {
			case []any:
				for _, pt := range content {
					pm, _ := pt.(map[string]any)
					iu, _ := pm["image_url"].(map[string]any)
					if iu == nil {
						iu, _ = pm["imageUrl"].(map[string]any)
					}
					if iu != nil {
						if u, ok := iu["url"].(string); ok && strings.TrimSpace(u) != "" {
							u = strings.TrimSpace(u)
							if strings.HasPrefix(u, "data:") {
								if b, _, err := decodeBase64Payload(u); err == nil && len(b) > 0 {
									return b, nil
								}
							} else if strings.HasPrefix(u, "https://") {
								return weDoCheckedHTTPRequest(http.MethodGet, u, nil, nil, 90*time.Second)
							}
						}
					}
					if d, ok := pm["data"].(string); ok && strings.TrimSpace(d) != "" {
						if b, _, err := decodeBase64Payload(d); err == nil && len(b) > 0 {
							return b, nil
						}
					}
				}
			case string:
				if m := weDataURLRe.FindString(content); m != "" {
					if b, _, err := decodeBase64Payload(m); err == nil && len(b) > 0 {
						return b, nil
					}
				}
				if m := weHTTPSImgRe.FindString(content); m != "" {
					return weDoCheckedHTTPRequest(http.MethodGet, m, nil, nil, 90*time.Second)
				}
			}
		}
	}

	return nil, newWorkshopErr(http.StatusBadGateway, "MODEL_EMPTY", "模型响应中未返回有效图片，请确认所填模型名称支持图像生成")
}

func weCallGeminiImageAPI(apiKey, baseURL, modelName, prompt string, refPNGs [][]byte) ([]byte, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	}
	if key == "" {
		return nil, newWorkshopErr(http.StatusUnauthorized, "MISSING_API_KEY", "请先填入有效的 Gemini 接口密钥")
	}
	model := strings.TrimSpace(modelName)
	if model == "" {
		model = "gemini-2.5-flash-image"
	}
	model = strings.TrimPrefix(model, "models/")

	root := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if root == "" {
		root = "https://generativelanguage.googleapis.com/v1beta"
	}
	var endpoint string
	if strings.Contains(root, ":generateContent") {
		endpoint = root
	} else {
		if u, err := url.Parse(root); err == nil && (u.Path == "" || u.Path == "/") {
			root += "/v1beta"
		}
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", root, url.PathEscape(model))
	}

	parts := make([]map[string]any, 0, len(refPNGs)+1)
	for _, pngBytes := range refPNGs {
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": "image/png",
				"data":     base64.StdEncoding.EncodeToString(pngBytes),
			},
		})
	}
	parts = append(parts, map[string]any{"text": prompt})

	bodyObj := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"TEXT", "IMAGE"},
		},
	}
	bodyBytes, _ := json.Marshal(bodyObj)
	respBytes, err := weDoCheckedHTTPRequest(http.MethodPost, endpoint, map[string]string{
		"Content-Type":   "application/json",
		"x-goog-api-key": key,
	}, bodyBytes, 135*time.Second)
	if err != nil {
		return nil, err
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "BAD_API_JSON", "Gemini 接口返回内容无法解析")
	}
	return weExtractGeneratedImageBytes(parsed)
}

func weCallOpenAICompatImageAPI(apiKey, baseURL, modelName, prompt string, refPNGs [][]byte) ([]byte, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	if key == "" {
		return nil, newWorkshopErr(http.StatusUnauthorized, "MISSING_API_KEY", "请先填入有效的接口密钥")
	}
	model := strings.TrimSpace(modelName)
	if model == "" {
		model = "gpt-image-1"
	}
	root := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if root == "" {
		root = "https://api.openai.com/v1"
	}
	if u, err := url.Parse(root); err == nil && (u.Path == "" || u.Path == "/") {
		root += "/v1"
	}

	callEdits := func(editsURL string) ([]byte, error) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("model", model)
		_ = mw.WriteField("prompt", prompt)
		_ = mw.WriteField("size", "1024x1024")
		fieldName := "image"
		if len(refPNGs) > 1 {
			fieldName = "image[]"
		}
		for i, pngBytes := range refPNGs {
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="ref_%d.png"`, fieldName, i+1))
			hdr.Set("Content-Type", "image/png")
			pw, err := mw.CreatePart(hdr)
			if err != nil {
				return nil, err
			}
			_, _ = pw.Write(pngBytes)
		}
		_ = mw.Close()

		respBytes, err := weDoCheckedHTTPRequest(http.MethodPost, editsURL, map[string]string{
			"Authorization": "Bearer " + key,
			"Content-Type":  mw.FormDataContentType(),
		}, buf.Bytes(), 135*time.Second)
		if err != nil {
			return nil, err
		}
		var parsed map[string]any
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, newWorkshopErr(http.StatusBadGateway, "BAD_API_JSON", "图像编辑接口返回内容无法解析")
		}
		return weExtractGeneratedImageBytes(parsed)
	}

	callGenerations := func(genURL string) ([]byte, error) {
		bodyBytes, _ := json.Marshal(map[string]any{
			"model":  model,
			"prompt": prompt,
			"size":   "1024x1024",
		})
		respBytes, err := weDoCheckedHTTPRequest(http.MethodPost, genURL, map[string]string{
			"Authorization": "Bearer " + key,
			"Content-Type":  "application/json",
		}, bodyBytes, 135*time.Second)
		if err != nil {
			return nil, err
		}
		var parsed map[string]any
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return nil, newWorkshopErr(http.StatusBadGateway, "BAD_API_JSON", "图像生成接口返回内容无法解析")
		}
		return weExtractGeneratedImageBytes(parsed)
	}

	if strings.HasSuffix(root, "/images/edits") {
		return callEdits(root)
	}
	if strings.HasSuffix(root, "/images/generations") {
		return callGenerations(root)
	}

	baseRoot := strings.TrimSuffix(root, "/chat/completions")
	chatURL := baseRoot + "/chat/completions"
	editsURL := baseRoot + "/images/edits"
	genURL := baseRoot + "/images/generations"

	lowModel := strings.ToLower(model)
	isNativeImageModel := strings.HasPrefix(lowModel, "gpt-image-") || strings.HasPrefix(lowModel, "dall-e") || strings.Contains(lowModel, "flux")

	if isNativeImageModel {
		if len(refPNGs) > 0 {
			if out, err := callEdits(editsURL); err == nil {
				return out, nil
			} else if stErr, ok := err.(*WorkshopHTTPStatusError); ok && (stErr.Status == 401 || stErr.Status == 403 || stErr.Status == 429 || stErr.Code == "SSRF_BLOCKED") {
				return nil, err
			}
		}
		if out, err := callGenerations(genURL); err == nil {
			return out, nil
		} else if stErr, ok := err.(*WorkshopHTTPStatusError); ok && (stErr.Status == 401 || stErr.Status == 403 || stErr.Status == 429 || stErr.Code == "SSRF_BLOCKED") {
			return nil, err
		}
	}

	// 多模态 Chat Completions（兼容 OpenRouter / Gemini-OpenAI 网关等带参考图生图接口）
	contentParts := make([]map[string]any, 0, len(refPNGs)+1)
	contentParts = append(contentParts, map[string]any{"type": "text", "text": prompt})
	for _, pngBytes := range refPNGs {
		contentParts = append(contentParts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
			},
		})
	}
	chatBody, _ := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]any{{"role": "user", "content": contentParts}},
		"modalities": []string{"text", "image"},
	})
	respBytes, err := weDoCheckedHTTPRequest(http.MethodPost, chatURL, map[string]string{
		"Authorization": "Bearer " + key,
		"Content-Type":  "application/json",
	}, chatBody, 135*time.Second)
	if err == nil {
		var parsed map[string]any
		if json.Unmarshal(respBytes, &parsed) == nil {
			if imgB, ierr := weExtractGeneratedImageBytes(parsed); ierr == nil {
				return imgB, nil
			}
		}
	} else if stErr, ok := err.(*WorkshopHTTPStatusError); ok && (stErr.Status == 401 || stErr.Status == 403 || stErr.Status == 429 || stErr.Code == "SSRF_BLOCKED") {
		return nil, err
	}

	if len(refPNGs) > 0 {
		if out, err2 := callEdits(editsURL); err2 == nil {
			return out, nil
		}
	}
	return callGenerations(genURL)
}

var weWinAbsImgPathRe = regexp.MustCompile(`(?i)(?:[A-Za-z]:[\\/]|/(?:Users|home|tmp|var|private)/)[^\s"'` + "`" + `<>()\[\]{}]+?\.(?:png|jpg|jpeg|webp)`)

func weRunAgyDirectImageJob(agyBin string, refPNGs [][]byte, prompt string) ([]byte, error) {
	if strings.TrimSpace(agyBin) == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "AGY_NOT_FOUND", "本机暂未就绪 Antigravity 直出环境，请改选其他画图软件或使用自填接口")
	}
	stageDir, err := os.MkdirTemp("", "meow-agy-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)

	refPaths := make([]string, 0, len(refPNGs))
	ignored := make(map[string]bool)
	for i, b := range refPNGs {
		p := filepath.Join(stageDir, fmt.Sprintf("ref_%d.png", i+1))
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return nil, err
		}
		absP, _ := filepath.Abs(p)
		refPaths = append(refPaths, absP)
		ignored[strings.ToLower(filepath.Clean(absP))] = true
	}

	pathsJSON, _ := json.Marshal(refPaths)
	fullPrompt := fmt.Sprintf(
		"Generate ONE stylized 2D desktop-pet sprite image using `generate_image` (or `image-generator` subagent ONCE).\n"+
			"Pass `ImagePaths`: %s.\n"+
			"%s\n"+
			"Reply ONLY with the absolute file path of the generated image.",
		string(pathsJSON), prompt,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 210*time.Second)
	defer cancel()
	args := []string{"--output-format", "stream-json", "--dangerously-skip-permissions", "--disable-slash-commands", "--add-dir", stageDir, "-p", fullPrompt}
	cmd := exec.CommandContext(ctx, agyBin, args...)
	configureBackgroundCmd(cmd)
	cmd.Dir = stageDir
	cmd.Env = append(os.Environ(), "MEOWPET_INTERNAL_AI_GEN=1")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	startTime := time.Now().Add(-3 * time.Second)
	_ = cmd.Run()

	combined := stdout.String() + "\n" + stderr.String()
	normalized := strings.ReplaceAll(strings.ReplaceAll(combined, `\/`, `/`), `\\`, `\`)
	matches := weWinAbsImgPathRe.FindAllString(normalized, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		cand := filepath.Clean(strings.TrimRight(matches[i], ".,;:!?"))
		if ignored[strings.ToLower(cand)] {
			continue
		}
		if st, err := os.Stat(cand); err == nil && !st.IsDir() && st.Size() > 0 && st.ModTime().After(startTime) {
			if b, rerr := os.ReadFile(cand); rerr == nil && len(b) > 0 {
				return b, nil
			}
		}
	}

	lowErr := strings.ToLower(stderr.String())
	if strings.Contains(lowErr, "unauthorized") || strings.Contains(lowErr, "not logged in") || strings.Contains(lowErr, "401") {
		return nil, newWorkshopErr(http.StatusBadRequest, "AGY_AUTH", "本机 Antigravity 尚未登录或授权已过期，请先完成登录后重试")
	}
	if ctx.Err() != nil {
		return nil, newWorkshopErr(http.StatusGatewayTimeout, "TIMEOUT", "等待 Antigravity 出图超时了，请稍后重试")
	}
	return nil, newWorkshopErr(http.StatusBadGateway, "MODEL_EMPTY", "Antigravity 未返回有效图像，请稍后重试或改用外部画图软件接力")
}

func weBuildStageAPromptEN(catName, trait, customPrompt, styleText string, hasStyleImg, asymmetric bool) string {
	if strings.TrimSpace(customPrompt) != "" {
		return strings.TrimSpace(customPrompt)
	}
	var lines []string
	if hasStyleImg {
		blend := ""
		if strings.TrimSpace(styleText) != "" {
			blend = fmt.Sprintf(" Blend with style mood: '%s'.", strings.TrimSpace(styleText))
		}
		lines = append(lines,
			"Generate ONE 1:1 square 2x2 four-quadrant stylized 2D desktop-pet character sheet on a 100% pure flat solid #00FF00 chroma-key green background.",
			"- Image #1 is ONLY the art style benchmark (match its lineart weight, shading texture, chibi proportions, and facial style — NEVER copy Image #1's fur colors or markings!)."+blend,
			fmt.Sprintf("- Image #2 shows the real cat '%s' — faithfully reproduce 100%% of this cat's exact coat colors, asymmetric patches, ear shape, eye color, nose, 4 individual paws, and tail.", catName),
		)
	} else {
		st := strings.TrimSpace(styleText)
		if st == "" {
			st = "cute 2D hand-illustrated cartoon desktop-pet style"
		}
		lines = append(lines,
			fmt.Sprintf("Generate ONE 1:1 square 2x2 four-quadrant stylized desktop-pet character sheet in '%s' on a 100%% pure flat solid #00FF00 chroma-key green background.", st),
			fmt.Sprintf("- Image #1 shows the real cat '%s' — redraw strictly in '%s' while faithfully keeping 100%% of its exact fur colors, asymmetric markings, eyes, nose, paws, and tail.", catName, st),
		)
	}
	if strings.TrimSpace(trait) != "" {
		lines = append(lines, "- Priority visual details (MUST NOT MISS): "+strings.TrimSpace(trait))
	}
	if asymmetric {
		lines = append(lines, "- Preserve true left/right asymmetric face and body markings without mirroring.")
	}
	lines = append(lines,
		"- ZERO grid lines, ZERO borders, ZERO text/numbers, ZERO shadows, ZERO white sticker outlines; keep green/olive eyes warm sage so chroma-keying protects them.",
		"- Top-Left quadrant: Front-facing upright seated cat looking ahead, both front paws planted, tail curled low on viewer-right.",
		"- Top-Right quadrant: Right-facing (+X) energetic full-body side trotting/running stride.",
		"- Bottom-Left quadrant: Cozy compact curled sleeping cat low on ground, eyes gently closed.",
		"- Bottom-Right quadrant: Slim elongated vertical dangling cat invisibly lifted by neck scruff, legs hanging straight down (ABSOLUTELY NO human hand, NO fingers, NO collar, NO leash!).",
		"- Keep >= 12% clean empty #00FF00 cross-gutters between all 4 quadrants.",
	)
	return strings.Join(lines, "\n")
}

func (e *WorkshopEngine) GenerateCartoon(raw []byte) (map[string]any, error) {
	start := time.Now()
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "生图请求参数无效")
	}
	photos, _, err := weParseUploadedPhotos(req)
	if err != nil {
		return nil, err
	}
	styleCard, _, styleText, hasStyleImg, err := e.resolveStyleReferenceCard(req["styleRef"])
	if err != nil {
		return nil, err
	}

	provider, _ := req["provider"].(string)
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == "antigravity" {
		provider = "agy"
	} else if provider == "openai" || provider == "api" {
		provider = "openai-compatible"
	}

	catName, _ := req["catName"].(string)
	if strings.TrimSpace(catName) == "" {
		catName = "新猫咪"
	}
	trait, _ := req["trait"].(string)
	customPrompt, _ := req["customPrompt"].(string)
	asym := true
	if b, ok := req["asymmetric"].(bool); ok {
		asym = b
	}
	apiKey, _ := req["apiKey"].(string)
	baseURL, _ := req["baseUrl"].(string)
	modelName, _ := req["model"].(string)

	collage := weBuildMultiPhotoCollage(photos)
	collagePNG, err := weEncodePNG(collage)
	if err != nil {
		return nil, err
	}
	var refPNGs [][]byte
	if hasStyleImg && styleCard != nil {
		stylePNG, serr := weEncodePNG(styleCard)
		if serr != nil {
			return nil, serr
		}
		refPNGs = [][]byte{stylePNG, collagePNG}
	} else {
		refPNGs = [][]byte{collagePNG}
	}

	prompt := weBuildStageAPromptEN(catName, trait, customPrompt, styleText, hasStyleImg, asym)

	var genBytes []byte
	switch provider {
	case "gemini":
		genBytes, err = weCallGeminiImageAPI(apiKey, baseURL, modelName, prompt, refPNGs)
	case "openai-compatible":
		genBytes, err = weCallOpenAICompatImageAPI(apiKey, baseURL, modelName, prompt, refPNGs)
	case "agy":
		genBytes, err = weRunAgyDirectImageJob(findAgyBinary(), refPNGs, prompt)
	default:
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_PROVIDER", "不支持的生图接口类型："+provider)
	}
	if err != nil {
		return nil, err
	}
	return e.importResultFromBytes(genBytes, catName, "direct", time.Since(start).Milliseconds())
}

// ---------------------------------------------------------------------------
// 7. 单行重绘（prepare-bundle / generate / apply）与单帧精细编辑（frame/edit）
// ---------------------------------------------------------------------------

func (e *WorkshopEngine) resolveEditableCatSheet(packID, variantID string) (PetPack, PetVariant, string, *image.NRGBA, error) {
	if !IsValidIdentifier(packID) || !IsValidIdentifier(variantID) {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "INVALID_ID", "目标猫咪标识无效")
	}
	packs := e.store.Packs()
	var foundPack *PetPack
	var foundVar *PetVariant
	for i := range packs {
		if packs[i].ID == packID && !packs[i].IsTemplate {
			foundPack = &packs[i]
			for j := range packs[i].Variants {
				if packs[i].Variants[j].ID == variantID {
					foundVar = &packs[i].Variants[j]
					break
				}
			}
			break
		}
	}
	if foundPack == nil || foundVar == nil {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "CAT_NOT_FOUND", "未找到可编辑的目标猫咪")
	}
	assetPath, ok := ResolveSafeChild(filepath.Join(e.store.PacksDir, foundPack.ID), foundVar.Asset)
	if !ok {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "ASSET_PATH", "猫咪精灵图路径无效")
	}
	rawBytes, err := os.ReadFile(assetPath)
	if err != nil {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "ASSET_READ", "读取猫咪精灵图失败")
	}
	im, _, err := image.Decode(bytes.NewReader(rawBytes))
	if err != nil {
		return PetPack{}, PetVariant{}, "", nil, newWorkshopErr(http.StatusBadRequest, "ASSET_DECODE", "解析猫咪精灵图失败")
	}
	return *foundPack, *foundVar, assetPath, weToNRGBA(im), nil
}

func weBuildChineseRowPrompt(spec weRowSpec, catName, instruction string, hasExtraRef bool) string {
	lines := []string{
		fmt.Sprintf("请参照附上的「%s」基准形象图（01-cat-anchor.png），单独重绘【%s · %s】这一行的动作序列（共 %d 帧）：", catName, spec.Code, spec.TitleZH, spec.Count),
		fmt.Sprintf("- 动作要求：%s。", spec.HintZH),
		"- 角色一致性：必须 100% 保持与基准图完全一致的猫咪毛色、左右不对称斑点、脸部花纹、眼色、头身比例与线条画风。",
	}
	if hasExtraRef {
		lines = append(lines, "- 补充参考：请结合图 2（02-extra-ref.png）的姿态或道具细节。")
	}
	if strings.TrimSpace(instruction) != "" {
		lines = append(lines, "- 本次修改重点（最高优先级）："+strings.TrimSpace(instruction)+"。")
	}
	lines = append(lines,
		fmt.Sprintf("- 排版规范：可按 1×%d 等宽横排条或 %d×%d 网格绘制，纯白干净背景（#FFFFFF）或纯绿幕（#00FF00），严禁画网格线、边框、阴影或文字，各帧体型大小一致、脚底对齐同一水平线。", spec.Count, spec.GridCols, spec.GridRows),
	)
	return strings.Join(lines, "\n")
}

func (e *WorkshopEngine) PrepareRowRedrawBundle(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "单行重绘打包参数无效")
	}
	packID, _ := req["packId"].(string)
	variantID, _ := req["variantId"].(string)
	rowIdx := intFromAny(req["row"], 0)
	rowCode, _ := req["rowCode"].(string)
	instruction, _ := req["instruction"].(string)
	refDataURL, _ := req["refImageDataUrl"].(string)
	reveal := true
	if b, ok := req["revealInFinder"].(bool); ok {
		reveal = b
	}

	_, variant, _, sheetIm, err := e.resolveEditableCatSheet(packID, variantID)
	if err != nil {
		return nil, err
	}
	spec := resolveWeRowSpec(rowIdx, rowCode)
	if variant.Rows < 11 {
		spec.Row = clampInt(rowIdx, 0, maxInt(0, variant.Rows-1))
		spec.Code = fmt.Sprintf("R%02d", spec.Row)
		spec.Count = maxInt(1, variant.Cols)
		spec.GridCols = spec.Count
		spec.GridRows = 1
	}

	sessionID := fmt.Sprintf("row-%s-%s-%s", MakeSafeSlug(variant.ID, "cat"), strings.ToLower(spec.Code), weRandomHex(3))
	bundleDir := filepath.Join(e.store.HomeDir, "workshop-bundles", sessionID)
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		return nil, newWorkshopErr(http.StatusInternalServerError, "FS_ERROR", "创建单行重绘打包目录失败："+err.Error())
	}

	anchorCard := weExtractAnchorCardOnWhite(sheetIm, true, maxInt(1, variant.Cols), maxInt(1, variant.Rows))
	anchorPNG, err := weEncodePNG(anchorCard)
	if err != nil {
		return nil, err
	}
	anchorPath := filepath.Join(bundleDir, "01-cat-anchor.png")
	if err := atomicWriteFile(anchorPath, anchorPNG); err != nil {
		return nil, err
	}
	filesList := []string{anchorPath}

	var refPath string
	if strings.TrimSpace(refDataURL) != "" {
		if refIm, _, rerr := weDecodeImageFromBase64(refDataURL); rerr == nil {
			refCard := weExtractAnchorCardOnWhite(refIm, false, 1, 1)
			if refPNG, perr := weEncodePNG(refCard); perr == nil {
				refPath = filepath.Join(bundleDir, "02-extra-ref.png")
				_ = atomicWriteFile(refPath, refPNG)
				filesList = append(filesList, refPath)
			}
		}
	}

	promptText := weBuildChineseRowPrompt(spec, variant.Name, instruction, refPath != "")
	_ = atomicWriteFile(filepath.Join(bundleDir, "prompt.txt"), []byte(promptText+"\n"))

	revealed := false
	if reveal && !weShouldSuppressExplorerPopup() {
		revealed = revealFileInExplorer(anchorPath)
	}
	anchorPreview, _ := weEncodeDataURL(anchorCard, 480)

	return map[string]any{
		"ok":                   true,
		"sessionId":            sessionID,
		"bundleDir":            bundleDir,
		"files":                filesList,
		"row":                  spec.Row,
		"rowCode":              spec.Code,
		"anchorImagePath":      anchorPath,
		"refImagePath":         refPath,
		"anchorPreviewDataUrl": anchorPreview,
		"prompt":               promptText,
		"revealed":             revealed,
	}, nil
}

func weSplitBandIntoKCols(band *image.NRGBA, k int) []*image.NRGBA {
	if k <= 1 {
		return []*image.NRGBA{band}
	}
	w, h := band.Bounds().Dx(), band.Bounds().Dy()
	colMass := make([]int, w)
	for y := 0; y < h; y++ {
		off := y * band.Stride
		for x := 0; x < w; x++ {
			if band.Pix[off+x*4+3] > 18 {
				colMass[x]++
			}
		}
	}
	cuts := make([]int, k+1)
	cuts[0] = 0
	cuts[k] = w
	for i := 1; i < k; i++ {
		center := float64(w) * float64(i) / float64(k)
		span := float64(w) * (0.34 / float64(k))
		lo := maxInt(cuts[i-1]+6, int(math.Round(center-span)))
		hi := minInt(w-(k-i)*6, int(math.Round(center+span)))
		if hi <= lo+2 {
			cuts[i] = clampInt(int(math.Round(center)), cuts[i-1]+1, w-1)
		} else {
			gx, _, _ := weFindCleanValley(colMass, lo, hi, 16)
			cuts[i] = gx
		}
	}
	out := make([]*image.NRGBA, 0, k)
	for i := 0; i < k; i++ {
		out = append(out, weCropSubNRGBA(band, image.Rect(cuts[i], 0, cuts[i+1], h)))
	}
	return out
}

func weExtractAndNormalizeRowCells(rawRowIm *image.NRGBA, spec weRowSpec, refCell *image.NRGBA, cellW, cellH int) ([]*image.NRGBA, error) {
	keyed := smartCutoutImage(rawRowIm)
	if weCountOpaquePixels(keyed) < 24 {
		return nil, newWorkshopErr(http.StatusBadRequest, "EMPTY_ROW_IMAGE", "重绘图像去背后未检测到有效角色帧，请换一张清晰动作图重试")
	}

	w, h := keyed.Bounds().Dx(), keyed.Bounds().Dy()
	aspect := float64(w) / float64(maxInt(1, h))
	expected := maxInt(1, spec.Count)

	rowMass := make([]int, h)
	for y := 0; y < h; y++ {
		off := y * keyed.Stride
		for x := 0; x < w; x++ {
			if keyed.Pix[off+x*4+3] > 18 {
				rowMass[y]++
			}
		}
	}
	gy, gyVal, gyOK := weFindCleanValley(rowMass, int(float64(h)*0.30), int(float64(h)*0.70), 40)
	isTwoRows := spec.GridRows == 2 && expected >= 4 && spec.Code != "R04H" &&
		aspect < math.Max(2.45, float64(expected)*0.55) && gyOK && float64(gyVal) <= math.Max(10.0, float64(w)*0.05)

	var rawCells []*image.NRGBA
	if isTwoRows {
		topCells := weSplitBandIntoKCols(weCropSubNRGBA(keyed, image.Rect(0, 0, w, gy)), maxInt(1, spec.GridCols))
		botCells := weSplitBandIntoKCols(weCropSubNRGBA(keyed, image.Rect(0, gy, w, h)), maxInt(1, spec.GridCols))
		rawCells = append(rawCells, topCells...)
		rawCells = append(rawCells, botCells...)
	} else {
		rawCells = weSplitBandIntoKCols(keyed, expected)
	}

	validTights := make([]*image.NRGBA, 0, expected)
	heights := make([]int, 0, expected)
	widths := make([]int, 0, expected)
	for _, c := range rawCells {
		if len(validTights) >= expected {
			break
		}
		if weCountOpaquePixels(c) >= 16 {
			t := weCropTight(c)
			validTights = append(validTights, t)
			widths = append(widths, t.Bounds().Dx())
			heights = append(heights, t.Bounds().Dy())
		}
	}
	if len(validTights) == 0 {
		t := weCropTight(keyed)
		validTights = append(validTights, t)
		widths = append(widths, t.Bounds().Dx())
		heights = append(heights, t.Bounds().Dy())
	}
	for len(validTights) < expected {
		validTights = append(validTights, validTights[len(validTights)-1])
	}

	baselineY := int(math.Round(float64(cellH) * (196.0 / 208.0)))
	refH := int(math.Round(float64(cellH) * (162.0 / 208.0)))
	if refCell != nil {
		if bbox, cnt := weForegroundBBox(refCell, 18); cnt >= 32 && bbox.Dy() >= cellH/3 {
			baselineY = clampInt(bbox.Max.Y, int(float64(cellH)*0.82), cellH-4)
			refH = clampInt(bbox.Dy(), int(float64(cellH)*0.48), int(float64(cellH)*0.90))
		}
	}

	sort.Ints(heights)
	sort.Ints(widths)
	medH := float64(maxInt(1, heights[len(heights)/2]))
	medW := float64(maxInt(1, widths[len(widths)/2]))
	maxH := float64(maxInt(1, heights[len(heights)-1]))
	maxW := float64(maxInt(1, widths[len(widths)-1]))

	padX := maxInt(6, cellW/19)
	availW := float64(maxInt(16, cellW-padX*2))
	availH := float64(maxInt(16, baselineY-maxInt(6, cellH/20)))

	var rowScale float64
	if spec.Code == "R04H" {
		targetH := float64(minInt(cellH-14, maxInt(refH, int(float64(cellH)*0.85))))
		rowScale = math.Min(targetH/medH, math.Min(float64(cellW-16)/maxW, float64(cellH-12)/maxH))
	} else if spec.Code == "R06" {
		targetW := math.Min(availW, math.Max(float64(cellW)*0.72, float64(refH)*0.92))
		rowScale = math.Min(math.Min(targetW/medW, (float64(refH)*0.74)/medH), math.Min(availW/maxW, availH/maxH))
	} else {
		rowScale = math.Min(float64(refH)/medH, math.Min(availW/maxW, availH/maxH))
	}

	jumpLifts := []int{0, int(float64(cellH) * 0.03), int(float64(cellH) * 0.08), int(float64(cellH) * 0.03), 0}
	topPinY := maxInt(6, (cellH-int(math.Round(medH*rowScale)))/2)

	cells := make([]*image.NRGBA, 0, expected)
	for i, t := range validTights[:expected] {
		nw := maxInt(1, int(math.Round(float64(t.Bounds().Dx())*rowScale)))
		nh := maxInt(1, int(math.Round(float64(t.Bounds().Dy())*rowScale)))
		canvas := image.NewNRGBA(image.Rect(0, 0, cellW, cellH))
		px := (cellW - nw) / 2
		var py int
		if spec.Code == "R04H" {
			py = clampInt(topPinY, 2, maxInt(2, cellH-nh))
		} else {
			lift := 0
			if spec.Code == "R04" && i < len(jumpLifts) {
				lift = jumpLifts[i]
			}
			py = clampInt(baselineY-lift-nh, 2, maxInt(2, cellH-nh))
		}
		xdraw.CatmullRom.Scale(canvas, image.Rect(px, py, px+nw, py+nh), t, t.Bounds(), xdraw.Over, nil)
		cells = append(cells, canvas)
	}
	return cells, nil
}

func weRenderRowPreviewStrip(cells []*image.NRGBA) *image.NRGBA {
	if len(cells) == 0 {
		return image.NewNRGBA(image.Rect(0, 0, weCellW, weCellH))
	}
	cw, ch := cells[0].Bounds().Dx(), cells[0].Bounds().Dy()
	pad, gap := 10, 8
	strip := image.NewNRGBA(image.Rect(0, 0, pad*2+len(cells)*cw+(len(cells)-1)*gap, pad*2+ch))
	for i, c := range cells {
		ox := pad + i*(cw+gap)
		xdraw.Draw(strip, image.Rect(ox, pad, ox+cw, pad+ch), c, image.Point{}, xdraw.Over)
	}
	return strip
}

func (e *WorkshopEngine) GenerateRowRedraw(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "单行重绘参数格式无效")
	}
	packID, _ := req["packId"].(string)
	variantID, _ := req["variantId"].(string)
	rowIdx := intFromAny(req["row"], 0)
	rowCode, _ := req["rowCode"].(string)
	instruction, _ := req["instruction"].(string)
	refDataURL, _ := req["refImageDataUrl"].(string)
	provider, _ := req["provider"].(string)
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == "antigravity" {
		provider = "agy"
	} else if provider == "openai" || provider == "api" {
		provider = "openai-compatible"
	}
	apiKey, _ := req["apiKey"].(string)
	baseURL, _ := req["baseUrl"].(string)
	modelName, _ := req["model"].(string)

	_, variant, _, sheetIm, err := e.resolveEditableCatSheet(packID, variantID)
	if err != nil {
		return nil, err
	}
	cols := maxInt(1, variant.Cols)
	rows := maxInt(1, variant.Rows)
	spec := resolveWeRowSpec(rowIdx, rowCode)
	if rows < 11 {
		spec.Row = clampInt(rowIdx, 0, rows-1)
		spec.Code = fmt.Sprintf("R%02d", spec.Row)
		spec.Count = cols
		spec.GridCols = cols
		spec.GridRows = 1
		spec.LayoutEN = fmt.Sprintf("%dx1 horizontal strip (%d frames)", cols, cols)
		spec.DescEN = "coherent animation frames matching the character anchor"
	}

	anchorCard := weExtractAnchorCardOnWhite(sheetIm, true, cols, rows)
	anchorPNG, err := weEncodePNG(anchorCard)
	if err != nil {
		return nil, err
	}
	refPNGs := [][]byte{anchorPNG}
	if strings.TrimSpace(refDataURL) != "" {
		if refIm, _, rerr := weDecodeImageFromBase64(refDataURL); rerr == nil {
			if refPNG, perr := weEncodePNG(weExtractAnchorCardOnWhite(refIm, false, 1, 1)); perr == nil {
				refPNGs = append(refPNGs, refPNG)
			}
		}
	}

	promptLines := []string{
		fmt.Sprintf("Redraw ONE sprite animation sheet (%s, %d frames) for the exact 2D desktop-pet character in Image #1.", spec.Code, spec.Count),
		"- Image #1 is the STRICT Character & Art Style Anchor (keep 100% identical colors, asymmetric markings, eyes, lineart, and proportions).",
		fmt.Sprintf("- Action (%s): %s.", spec.Code, spec.DescEN),
		fmt.Sprintf("- Layout: %s on a 100%% pure flat solid #00FF00 chroma-key green background.", spec.LayoutEN),
		"- ZERO grid lines, ZERO borders, ZERO text/numbers, ZERO shadows, generous spacing between frames, uniform character scale.",
	}
	if strings.TrimSpace(instruction) != "" {
		promptLines = append(promptLines, "- User Priority Modification: "+strings.TrimSpace(instruction))
	}
	prompt := strings.Join(promptLines, "\n")

	var genBytes []byte
	switch provider {
	case "gemini":
		genBytes, err = weCallGeminiImageAPI(apiKey, baseURL, modelName, prompt, refPNGs)
	case "openai-compatible":
		genBytes, err = weCallOpenAICompatImageAPI(apiKey, baseURL, modelName, prompt, refPNGs)
	case "agy":
		genBytes, err = weRunAgyDirectImageJob(findAgyBinary(), refPNGs, prompt)
	default:
		return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_PROVIDER", "不支持的重绘接口类型："+provider)
	}
	if err != nil {
		return nil, err
	}

	genIm, _, err := image.Decode(bytes.NewReader(genBytes))
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "BAD_GEN_IMG", "模型返回的重绘图片无法解析")
	}

	cw := maxInt(1, sheetIm.Bounds().Dx()/cols)
	ch := maxInt(1, sheetIm.Bounds().Dy()/rows)
	refCell := smartCutoutImage(weCropSubNRGBA(sheetIm, image.Rect(0, 0, cw, ch)))
	normCells, err := weExtractAndNormalizeRowCells(weToNRGBA(genIm), spec, refCell, weCellW, weCellH)
	if err != nil {
		return nil, err
	}

	rowSessionID := "rs-" + weRandomHex(6)
	rsDir := filepath.Join(e.store.HomeDir, "cache", "row-sessions", rowSessionID)
	_ = os.MkdirAll(rsDir, 0o755)

	cellsPNG := make([][]byte, 0, len(normCells))
	framePaths := make([]string, 0, len(normCells))
	framePreviews := make([]string, 0, len(normCells))
	for i, c := range normCells {
		b, _ := weEncodePNG(c)
		cellsPNG = append(cellsPNG, b)
		fp := filepath.Join(rsDir, fmt.Sprintf("frame_%02d.png", i))
		_ = atomicWriteFile(fp, b)
		framePaths = append(framePaths, fp)
		pv, _ := weEncodeDataURL(c, 208)
		framePreviews = append(framePreviews, pv)
	}
	strip := weRenderRowPreviewStrip(normCells)
	previewURL, _ := weEncodeDataURL(strip, 960)

	entry := &rowSessionCache{
		RowSessionID:   rowSessionID,
		Row:            spec.Row,
		RowCode:        spec.Code,
		FrameCount:     len(normCells),
		CellsPNG:       cellsPNG,
		FramePaths:     framePaths,
		PreviewDataURL: previewURL,
		FramePreviews:  framePreviews,
		CreatedAt:      time.Now().Unix(),
	}
	_ = atomicWriteJSON(filepath.Join(rsDir, "row_session.json"), entry)

	e.mu.Lock()
	if len(e.rowSessions) > 24 {
		e.rowSessions = make(map[string]*rowSessionCache)
	}
	e.rowSessions[rowSessionID] = entry
	e.mu.Unlock()

	return map[string]any{
		"ok":             true,
		"rowSessionId":   rowSessionID,
		"row":            spec.Row,
		"rowCode":        spec.Code,
		"frameCount":     len(normCells),
		"previewDataUrl": previewURL,
		"framePreviews":  framePreviews,
	}, nil
}

func (e *WorkshopEngine) ApplyRowRedraw(raw []byte) (map[string]any, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "应用单行重绘参数无效")
	}
	packID, _ := req["packId"].(string)
	variantID, _ := req["variantId"].(string)
	rowIdx := intFromAny(req["row"], 0)
	rowCode, _ := req["rowCode"].(string)
	rsid, _ := req["rowSessionId"].(string)

	_, variant, assetPath, sheetIm, err := e.resolveEditableCatSheet(packID, variantID)
	if err != nil {
		return nil, err
	}
	cols := maxInt(1, variant.Cols)
	rows := maxInt(1, variant.Rows)
	spec := resolveWeRowSpec(rowIdx, rowCode)
	if rows < 11 {
		spec.Row = clampInt(rowIdx, 0, rows-1)
		spec.Code = fmt.Sprintf("R%02d", spec.Row)
		spec.Count = cols
		spec.GridCols = cols
		spec.GridRows = 1
	}

	cw := maxInt(1, sheetIm.Bounds().Dx()/cols)
	ch := maxInt(1, sheetIm.Bounds().Dy()/rows)
	if sheetIm.Bounds().Dx()%cols != 0 || sheetIm.Bounds().Dy()%rows != 0 {
		cw, ch = weCellW, weCellH
		resized := image.NewNRGBA(image.Rect(0, 0, cols*cw, rows*ch))
		xdraw.CatmullRom.Scale(resized, resized.Bounds(), sheetIm, sheetIm.Bounds(), xdraw.Src, nil)
		sheetIm = resized
	}

	var normCells []*image.NRGBA
	if strings.TrimSpace(rsid) != "" && IsValidIdentifier(strings.TrimSpace(rsid)) {
		e.mu.Lock()
		cached := e.rowSessions[strings.TrimSpace(rsid)]
		e.mu.Unlock()
		if cached != nil && len(cached.CellsPNG) > 0 {
			for _, b := range cached.CellsPNG {
				if im, _, derr := image.Decode(bytes.NewReader(b)); derr == nil {
					normCells = append(normCells, weToNRGBA(im))
				}
			}
		} else {
			rsDir := filepath.Join(e.store.HomeDir, "cache", "row-sessions", strings.TrimSpace(rsid))
			if metaB, rerr := os.ReadFile(filepath.Join(rsDir, "row_session.json")); rerr == nil {
				var meta rowSessionCache
				if json.Unmarshal(metaB, &meta) == nil {
					for _, fp := range meta.FramePaths {
						if fb, ferr := os.ReadFile(fp); ferr == nil {
							if im, _, derr := image.Decode(bytes.NewReader(fb)); derr == nil {
								normCells = append(normCells, weToNRGBA(im))
							}
						}
					}
				}
			}
		}
	}

	if len(normCells) == 0 {
		var b64 string
		for _, k := range []string{"imageDataUrl", "dataUrl", "imageBase64", "pngBase64", "base64"} {
			if s, ok := req[k].(string); ok && strings.TrimSpace(s) != "" {
				b64 = s
				break
			}
		}
		if b64 == "" {
			return nil, newWorkshopErr(http.StatusBadRequest, "MISSING_ROW_SOURCE", "请先拖入重绘好的动作条图片，或先生成预览")
		}
		inIm, _, derr := weDecodeImageFromBase64(b64)
		if derr != nil {
			return nil, newWorkshopErr(http.StatusBadRequest, "INVALID_ROW_IMG", derr.Error())
		}
		refCell := smartCutoutImage(weCropSubNRGBA(sheetIm, image.Rect(0, 0, cw, ch)))
		normCells, err = weExtractAndNormalizeRowCells(inIm, spec, refCell, cw, ch)
		if err != nil {
			return nil, err
		}
	}

	targetRow := clampInt(spec.Row, 0, rows-1)
	var clearCols, writeCols []int
	if rows >= 11 && cols >= 8 && spec.Code == "R04" {
		clearCols = []int{0, 1, 2, 3, 4}
		writeCols = []int{0, 1, 2, 3, 4}
	} else if rows >= 11 && cols >= 8 && spec.Code == "R04H" {
		clearCols = []int{5, 6, 7}
		writeCols = []int{5, 6, 7}
	} else {
		for c := 0; c < cols; c++ {
			clearCols = append(clearCols, c)
		}
		for c := 0; c < minInt(cols, len(normCells)); c++ {
			writeCols = append(writeCols, c)
		}
	}

	updatedSheet := weCloneNRGBA(sheetIm)
	ry0, ry1 := targetRow*ch, (targetRow+1)*ch
	for _, c := range clearCols {
		cx0, cx1 := c*cw, (c+1)*cw
		for y := ry0; y < ry1; y++ {
			clear(updatedSheet.Pix[y*updatedSheet.Stride+cx0*4 : y*updatedSheet.Stride+cx1*4])
		}
	}
	updatedCount := 0
	for i, c := range writeCols {
		if i >= len(normCells) {
			break
		}
		cell := normCells[i]
		if cell.Bounds().Dx() != cw || cell.Bounds().Dy() != ch {
			rs := image.NewNRGBA(image.Rect(0, 0, cw, ch))
			xdraw.CatmullRom.Scale(rs, rs.Bounds(), cell, cell.Bounds(), xdraw.Src, nil)
			cell = rs
		}
		xdraw.Draw(updatedSheet, image.Rect(c*cw, ry0, (c+1)*cw, ry1), cell, image.Point{}, xdraw.Src)
		updatedCount++
	}

	if err := e.saveModifiedVariantSheet(packID, variantID, assetPath, updatedSheet, cols, rows, targetRow == 0); err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":            true,
		"updatedFrames": updatedCount,
		"row":           targetRow,
		"rowCode":       spec.Code,
	}, nil
}

func (e *WorkshopEngine) saveModifiedVariantSheet(packID, variantID, oldAssetPath string, updated *image.NRGBA, cols, rows int, refreshThumb bool) error {
	outPNG, err := weEncodePNG(updated)
	if err != nil {
		return err
	}

	e.store.mu.Lock()
	defer e.store.mu.Unlock()

	packDir := filepath.Join(e.store.PacksDir, packID)
	pjson := filepath.Join(packDir, "pack.json")
	b, err := os.ReadFile(pjson)
	if err != nil {
		return newWorkshopErr(http.StatusBadRequest, "PACK_NOT_FOUND", "猫包清单文件不存在")
	}
	var pack PetPack
	if err := json.Unmarshal(b, &pack); err != nil {
		return err
	}
	idx := -1
	for i := range pack.Variants {
		if pack.Variants[i].ID == variantID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return newWorkshopErr(http.StatusBadRequest, "VAR_NOT_FOUND", "未找到目标猫咪角色")
	}

	dstPath := oldAssetPath
	needManifestUpdate := false
	if strings.ToLower(filepath.Ext(oldAssetPath)) != ".png" {
		newRel := variantID + "/spritesheet.png"
		if resolved, ok := ResolveSafeChild(packDir, newRel); ok {
			dstPath = resolved
			pack.Variants[idx].Asset = newRel
			needManifestUpdate = true
		}
	}
	if err := atomicWriteFile(dstPath, outPNG); err != nil {
		return err
	}
	if refreshThumb {
		if tb, terr := generateSquareThumbPNG(outPNG, cols, rows); terr == nil {
			tRel := pack.Variants[idx].Thumb
			if tRel == "" {
				tRel = "thumbs/" + variantID + ".png"
				pack.Variants[idx].Thumb = tRel
				needManifestUpdate = true
			}
			if td, ok := ResolveSafeChild(packDir, tRel); ok {
				_ = atomicWriteFile(td, tb)
			}
		}
	}
	if needManifestUpdate {
		if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
			return err
		}
	}
	e.store.reloadPacksUnlocked()
	return nil
}

// EditFrameCellOrSheet 同时支持工作台单帧编辑（replace / nudge / clear）与整张精灵图替换
func (e *WorkshopEngine) EditFrameCellOrSheet(raw []byte) error {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "帧编辑参数格式无效")
	}
	packID, _ := body["packId"].(string)
	variantID, _ := body["variantId"].(string)
	action, _ := body["action"].(string)
	action = strings.ToLower(strings.TrimSpace(action))

	// 兼容整张精灵表替换模式
	if action == "" {
		var fullReq EditFrameRequest
		if err := json.Unmarshal(raw, &fullReq); err != nil {
			return newWorkshopErr(http.StatusBadRequest, "BAD_JSON", "帧编辑参数无效")
		}
		return e.store.EditFrame(fullReq)
	}

	_, variant, assetPath, sheetIm, err := e.resolveEditableCatSheet(packID, variantID)
	if err != nil {
		return err
	}
	cols := maxInt(1, variant.Cols)
	rows := maxInt(1, variant.Rows)
	row := intFromAny(body["row"], -1)
	col := intFromAny(body["col"], -1)
	if row < 0 || row >= rows || col < 0 || col >= cols {
		return newWorkshopErr(http.StatusBadRequest, "OUT_OF_RANGE", "单帧行列索引超出范围")
	}

	cw := maxInt(1, sheetIm.Bounds().Dx()/cols)
	ch := maxInt(1, sheetIm.Bounds().Dy()/rows)
	updated := weCloneNRGBA(sheetIm)
	cellRect := image.Rect(col*cw, row*ch, (col+1)*cw, (row+1)*ch)

	clearCell := func() {
		for y := cellRect.Min.Y; y < cellRect.Max.Y; y++ {
			clear(updated.Pix[y*updated.Stride+cellRect.Min.X*4 : y*updated.Stride+cellRect.Max.X*4])
		}
	}

	switch action {
	case "clear":
		clearCell()
	case "nudge":
		dx := intFromAny(body["dx"], 0)
		dy := intFromAny(body["dy"], 0)
		origCell := weCropSubNRGBA(sheetIm, cellRect)
		clearCell()
		shifted := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		xdraw.Draw(shifted, image.Rect(dx, dy, dx+cw, dy+ch), origCell, image.Point{}, xdraw.Src)
		xdraw.Draw(updated, cellRect, shifted, image.Point{}, xdraw.Src)
	case "replace":
		pngB64, _ := body["pngBase64"].(string)
		if strings.TrimSpace(pngB64) == "" {
			pngB64, _ = body["imageDataUrl"].(string)
		}
		repIm, _, derr := weDecodeImageFromBase64(pngB64)
		if derr != nil {
			return newWorkshopErr(http.StatusBadRequest, "INVALID_FRAME", "缺少有效的替换帧图片数据")
		}
		cutRep := smartCutoutImage(repIm)
		scaled := weRenderCenteredPreview(weCropTight(cutRep), cw, ch, 6)
		clearCell()
		xdraw.Draw(updated, cellRect, scaled, image.Point{}, xdraw.Src)
	default:
		return newWorkshopErr(http.StatusBadRequest, "UNKNOWN_ACTION", "不支持的单帧编辑操作")
	}

	return e.saveModifiedVariantSheet(packID, variantID, assetPath, updated, cols, rows, row == 0 && col == 0)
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
