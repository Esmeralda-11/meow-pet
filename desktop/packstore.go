package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var validIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type WorkshopHTTPStatusError struct {
	Status int
	Code   string
	Msg    string
}

func (e *WorkshopHTTPStatusError) Error() string { return e.Msg }

func newWorkshopErr(status int, code, msg string) *WorkshopHTTPStatusError {
	return &WorkshopHTTPStatusError{Status: status, Code: code, Msg: msg}
}

const messyPhotoGuidance = "检测到这是一张实拍生活照，背景较复杂。请先把照片和上方指令发给豆包/Gemini 等 AI 变成 Q 萌全身立绘，再粘贴回来，效果好 100 倍！"

type PackStore struct {
	mu           sync.Mutex
	HomeDir      string
	PacksDir     string
	SettingsPath string
	RepoRoot     string
	packs        []PetPack
}

func NewPackStore() *PackStore {
	home := strings.TrimSpace(os.Getenv("MEOW_PET_HOME"))
	if home == "" {
		uh, err := os.UserHomeDir()
		if err != nil {
			uh = "."
		}
		home = filepath.Join(uh, ".meow-pet")
	}
	home, _ = filepath.Abs(home)
	ps := &PackStore{
		HomeDir:      home,
		PacksDir:     filepath.Join(home, "packs"),
		SettingsPath: filepath.Join(home, "settings.json"),
		RepoRoot:     detectRepoRoot(home),
	}
	_ = os.MkdirAll(ps.PacksDir, 0o755)
	ps.ReloadPacks()
	return ps
}

func detectRepoRoot(homeDir string) string {
	if explicit := strings.TrimSpace(os.Getenv("MEOW_PET_REPO_ROOT")); explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
	}
	var cands []string
	if cwd, err := os.Getwd(); err == nil {
		cands = append(cands, cwd, filepath.Dir(cwd))
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for i := 0; i < 4; i++ {
			cands = append(cands, dir)
			dir = filepath.Dir(dir)
		}
	}
	for _, c := range cands {
		if _, err := os.Stat(filepath.Join(c, "assets", "templates", "dahei", "pack.json")); err == nil {
			return c
		}
	}
	if b, err := os.ReadFile(filepath.Join(homeDir, "runtime.json")); err == nil {
		var obj struct {
			RepoRoot string `json:"repoRoot"`
		}
		if json.Unmarshal(b, &obj) == nil && obj.RepoRoot != "" {
			if _, err := os.Stat(filepath.Join(obj.RepoRoot, "workshop", "index.html")); err == nil {
				return obj.RepoRoot
			}
		}
	}
	return homeDir
}

func IsValidIdentifier(id string) bool { return validIDRe.MatchString(id) }

func MakeSafeSlug(raw, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" || out == "dahei" || out == "__new__" {
		if fallback == "" {
			fallback = "cat"
		}
		var rnd [3]byte
		_, _ = rand.Read(rnd[:])
		out = fmt.Sprintf("%s-%s", fallback, hex.EncodeToString(rnd[:]))
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

func ResolveSafeChild(baseDir, relPath string) (string, bool) {
	cleaned := strings.TrimSpace(relPath)
	if cleaned == "" || strings.ContainsRune(cleaned, 0) || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "\\") {
		return "", false
	}
	var safeParts []string
	for _, p := range strings.Split(strings.ReplaceAll(cleaned, "\\", "/"), "/") {
		if p == "" {
			continue
		}
		if p == "." || p == ".." {
			return "", false
		}
		safeParts = append(safeParts, p)
	}
	if len(safeParts) == 0 {
		return "", false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(append([]string{absBase}, safeParts...)...))
	if err != nil {
		return "", false
	}
	sep := string(filepath.Separator)
	if absTarget != absBase && !strings.HasPrefix(strings.ToLower(absTarget), strings.ToLower(absBase+sep)) {
		return "", false
	}
	return absTarget, true
}

func atomicWriteFile(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	tmp := fmt.Sprintf("%s.%d.%s.tmp", dst, os.Getpid(), hex.EncodeToString(rnd[:]))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(dst)
		if err2 := os.Rename(tmp, dst); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

func atomicWriteJSON(dst string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(dst, append(b, '\n'))
}

func (ps *PackStore) LoadSettings() PetSettings {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	s := DefaultSettings()
	if b, err := os.ReadFile(ps.SettingsPath); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	s.Sanitize()
	return s
}

func (ps *PackStore) SaveSettings(s PetSettings) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	s.Sanitize()
	return atomicWriteJSON(ps.SettingsPath, s)
}

func isSafeRelSubpath(rel string) bool {
	cleaned := strings.TrimSpace(rel)
	if cleaned == "" || strings.ContainsRune(cleaned, 0) || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "\\") {
		return false
	}
	for _, seg := range strings.Split(strings.ReplaceAll(cleaned, "\\", "/"), "/") {
		if seg == ".." || seg == "." {
			return false
		}
	}
	return true
}

func (ps *PackStore) ReadTemplateBytes(packID, rel string) ([]byte, bool) {
	if !IsValidIdentifier(packID) || !isSafeRelSubpath(rel) {
		return nil, false
	}
	if p, ok := ResolveSafeChild(filepath.Join(ps.HomeDir, "templates", packID), rel); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "assets", "templates", packID), rel); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	norm := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, "\\", "/")), "/")
	return readEmbeddedFile("templates/" + packID + "/" + norm)
}

// ReadWorkshopBytes 默认优先读取内嵌 2.0 工坊资源；仅当显式开启 MEOW_DEV_WORKSHOP=1 时才读取 RepoRoot/workshop/，绝不再读取 ~/.meow-pet/workshop/。
func (ps *PackStore) ReadWorkshopBytes(rel string) ([]byte, bool) {
	if rel != "" && !isSafeRelSubpath(rel) {
		return nil, false
	}
	norm := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, "\\", "/")), "/")
	if norm == "" || norm == "." {
		norm = "index.html"
	}
	if strings.HasPrefix(norm, "..") {
		return nil, false
	}
	if strings.TrimSpace(os.Getenv("MEOW_DEV_WORKSHOP")) == "1" {
		if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "workshop"), norm); ok {
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				return b, true
			}
		}
	}
	if b, ok := readEmbeddedFile("workshop/" + norm); ok {
		return b, true
	}
	// 仅在源码裸测（未执行 prepare-desktop-embed 生成内嵌目录）时回退当前仓库的 workshop/，严禁读取 HomeDir/workshop/
	if !hasEmbeddedFile("workshop/index.html") && ps.RepoRoot != "" && ps.RepoRoot != ps.HomeDir {
		if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "workshop"), norm); ok {
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				return b, true
			}
		}
	}
	return nil, false
}

func (ps *PackStore) ensureInitialDaheiSeededUnlocked(force bool) {
	marker := filepath.Join(ps.HomeDir, ".dahei-seeded")
	dstDir := filepath.Join(ps.PacksDir, "dahei")
	dstJSON := filepath.Join(dstDir, "pack.json")
	if !force {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		if _, err := os.Stat(dstJSON); err == nil {
			_ = os.WriteFile(marker, []byte("1\n"), 0o644)
			return
		}
	}
	packBytes, ok1 := ps.ReadTemplateBytes("dahei", "pack.json")
	spriteBytes, ok2 := ps.ReadTemplateBytes("dahei", "spritesheet.webp")
	if !ok1 || !ok2 {
		return
	}
	var pack PetPack
	if err := json.Unmarshal(packBytes, &pack); err != nil || len(pack.Variants) == 0 {
		return
	}
	pack.ID, pack.IsTemplate = "dahei", false
	if pack.Name == "" {
		pack.Name = "大黑"
	}
	if pack.SlotLabel == "" {
		pack.SlotLabel = pack.Name
	}
	if atomicWriteFile(filepath.Join(dstDir, "spritesheet.webp"), spriteBytes) != nil {
		return
	}
	if thumbBytes, ok := ps.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		_ = atomicWriteFile(filepath.Join(dstDir, "thumbs", "dahei.png"), thumbBytes)
	}
	if atomicWriteJSON(dstJSON, pack.StrippedForDisk()) == nil {
		_ = os.WriteFile(marker, []byte("1\n"), 0o644)
	}
}

func (ps *PackStore) scanLocalPacksUnlocked() []PetPack {
	entries, err := os.ReadDir(ps.PacksDir)
	if err != nil {
		return nil
	}
	var loaded []PetPack
	for _, ent := range entries {
		if !ent.IsDir() || !IsValidIdentifier(ent.Name()) {
			continue
		}
		pid := ent.Name()
		b, err := os.ReadFile(filepath.Join(ps.PacksDir, pid, "pack.json"))
		if err != nil {
			continue
		}
		var p PetPack
		if json.Unmarshal(b, &p) != nil || len(p.Variants) == 0 {
			continue
		}
		p.ID, p.IsTemplate = pid, false
		if p.Name == "" {
			p.Name = pid
		}
		if p.SlotLabel == "" {
			p.SlotLabel = p.Name
		}
		if p.Type == "" {
			p.Type = "sprite"
		}
		if p.DefaultVariant == "" {
			p.DefaultVariant = p.Variants[0].ID
		}
		loaded = append(loaded, p.EnrichedForAPI())
	}
	return loaded
}

func (ps *PackStore) reloadPacksUnlocked() []PetPack {
	ps.ensureInitialDaheiSeededUnlocked(false)
	loaded := ps.scanLocalPacksUnlocked()
	if len(loaded) == 0 {
		ps.ensureInitialDaheiSeededUnlocked(true)
		loaded = ps.scanLocalPacksUnlocked()
	}
	if len(loaded) == 0 {
		loaded = append(loaded, PetPack{
			ID: "dahei", Name: "大黑", SlotLabel: "大黑", Type: "sprite", IsTemplate: true, DefaultVariant: "dahei",
			Variants: []PetVariant{{
				ID: "dahei", Name: "大黑", Color: "#443736", Thumb: "thumbs/dahei.png",
				Asset: "spritesheet.webp", Layout: "codex-v2-8x11", FrameWidth: 192, FrameHeight: 208, Cols: 8, Rows: 11, Asymmetric: true,
			}},
		}.EnrichedForAPI())
	}
	sort.Slice(loaded, func(i, j int) bool {
		ai, aj := loaded[i].ID == "dahei", loaded[j].ID == "dahei"
		if ai != aj {
			return !ai
		}
		return loaded[i].ID < loaded[j].ID
	})
	ps.packs = loaded
	return ps.copyPacksUnlocked()
}

func (ps *PackStore) copyPacksUnlocked() []PetPack {
	out := make([]PetPack, len(ps.packs))
	copy(out, ps.packs)
	return out
}

func (ps *PackStore) ReloadPacks() []PetPack {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.reloadPacksUnlocked()
}

func (ps *PackStore) Packs() []PetPack {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.packs) == 0 {
		return ps.reloadPacksUnlocked()
	}
	return ps.copyPacksUnlocked()
}

func (ps *PackStore) ResolveVariant(packID, variantID string) (PetPack, PetVariant, []byte) {
	packs := ps.Packs()
	var chosenPack PetPack
	found := false
	for _, p := range packs {
		if p.ID == packID {
			chosenPack, found = p, true
			break
		}
	}
	if !found && len(packs) > 0 {
		chosenPack, found = packs[0], true
	}
	if !found || len(chosenPack.Variants) == 0 {
		return PetPack{}, PetVariant{}, nil
	}
	chosenVar := chosenPack.Variants[0]
	for _, v := range chosenPack.Variants {
		if v.ID == variantID {
			chosenVar = v
			break
		}
	}
	if chosenPack.IsTemplate {
		b, _ := ps.ReadTemplateBytes(chosenPack.ID, chosenVar.Asset)
		return chosenPack, chosenVar, b
	}
	if p, ok := ResolveSafeChild(filepath.Join(ps.PacksDir, chosenPack.ID), chosenVar.Asset); ok {
		b, _ := os.ReadFile(p)
		return chosenPack, chosenVar, b
	}
	return chosenPack, chosenVar, nil
}

func decodeBase64Payload(raw string) ([]byte, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "", errors.New("缺少图片数据")
	}
	ext := ".png"
	if strings.HasPrefix(s, "data:") {
		idx := strings.Index(s, ",")
		if idx < 0 {
			return nil, "", errors.New("无效的 DataURL 图片数据")
		}
		meta := strings.ToLower(s[:idx])
		if strings.Contains(meta, "webp") {
			ext = ".webp"
		} else if strings.Contains(meta, "jpeg") || strings.Contains(meta, "jpg") {
			ext = ".jpg"
		} else if strings.Contains(meta, "gif") {
			ext = ".gif"
		}
		s = s[idx+1:]
	}
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		if b, err = base64.RawStdEncoding.DecodeString(s); err != nil {
			return nil, "", fmt.Errorf("图片 Base64 解码失败: %w", err)
		}
	}
	if len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		ext = ".webp"
	} else if len(b) >= 4 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G' {
		ext = ".png"
	} else if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		ext = ".jpg"
	}
	return b, ext, nil
}

func decodeNRGBAFromBase64(raw string) (*image.NRGBA, error) {
	b, _, err := decodeBase64Payload(raw)
	if err != nil {
		return nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("无法解析图片: %w", err)
	}
	return toNRGBA(im), nil
}

func encodePNGBytes(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodePNGDataURL(im image.Image) (string, error) {
	b, err := encodePNGBytes(im)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

func generateSquareThumbPNG(srcBytes []byte, cols, rows int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	cols, rows = maxInt(1, cols), maxInt(1, rows)
	cellW, cellH := maxInt(1, b.Dx()/cols), maxInt(1, b.Dy()/rows)
	srcRect := image.Rect(b.Min.X, b.Min.Y, b.Min.X+cellW, b.Min.Y+cellH)
	dst := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	scale := math.Min(116.0/float64(cellW), 116.0/float64(cellH))
	tw, th := maxInt(1, int(math.Round(float64(cellW)*scale))), maxInt(1, int(math.Round(float64(cellH)*scale)))
	ox, oy := (128-tw)/2, (128-th)/2
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+tw, oy+th), img, srcRect, xdraw.Over, nil)
	return encodePNGBytes(dst)
}

func (ps *PackStore) ImportSingleCat(req ImportSingleCatRequest) (PetPack, PetVariant, error) {
	im, err := decodeNRGBAFromBase64(req.ImageBase64)
	if err != nil {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", err.Error())
	}
	clean, _, _, domHex, messy := StripSolidBackground(im)
	if messy {
		return PetPack{}, PetVariant{}, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
	}
	pngBytes, err := encodePNGBytes(clean)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	colHex := strings.TrimSpace(req.Color)
	if colHex == "" {
		colHex = domHex
	}
	return ps.ImportSpriteSheet(ImportSpriteRequest{
		PackID: req.PackID, PackName: req.PackName, VariantID: req.VariantID,
		Name: req.Name, VariantName: req.Name, Color: colHex, Layout: "single-image",
		FrameWidth: clean.Bounds().Dx(), FrameHeight: clean.Bounds().Dy(), Cols: 1, Rows: 1,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(pngBytes), Activate: req.Activate,
	})
}

func (ps *PackStore) ImportSpriteSheet(req ImportSpriteRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	rawB64 := req.SpritesheetBase64
	if rawB64 == "" {
		rawB64 = req.PNGBase64
	}
	if rawB64 == "" {
		rawB64 = req.ImageBase64
	}
	imgBytes, ext, err := decodeBase64Payload(rawB64)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}

	rawPackID := strings.TrimSpace(req.PackID)
	packID := rawPackID
	if packID == "__new__" || !IsValidIdentifier(packID) {
		packID = MakeSafeSlug(req.PackName, "custom-pack")
	}
	varName := strings.TrimSpace(req.VariantName)
	if varName == "" {
		varName = strings.TrimSpace(req.Name)
	}
	if varName == "" {
		varName = "新猫咪"
	}
	varID := strings.TrimSpace(req.VariantID)
	if !IsValidIdentifier(varID) {
		varID = MakeSafeSlug(varName, "cat")
	}

	layout := strings.TrimSpace(req.Layout)
	if layout == "" {
		layout = "single-image"
	}
	cols, rows := req.Cols, req.Rows
	if cols <= 0 || rows <= 0 {
		switch layout {
		case "codex-v2-8x11":
			cols, rows = 8, 11
		case "compact-4x3":
			cols, rows = 4, 3
		default:
			layout, cols, rows = "single-image", 1, 1
		}
	}
	fw, fh := req.FrameWidth, req.FrameHeight
	if fw <= 0 || fh <= 0 {
		if im, _, derr := image.Decode(bytes.NewReader(imgBytes)); derr == nil {
			fw, fh = maxInt(1, im.Bounds().Dx()/cols), maxInt(1, im.Bounds().Dy()/rows)
		} else {
			fw, fh = StandardCellW, StandardCellH
		}
	}
	colHex := strings.TrimSpace(req.Color)
	if colHex == "" {
		colHex = "#3c6117"
	}

	packDir := filepath.Join(ps.PacksDir, packID)
	assetRel := varID + "/spritesheet" + ext
	assetDst, ok := ResolveSafeChild(packDir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标资源路径无效")
	}
	if err := atomicWriteFile(assetDst, imgBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}

	var thumbRel string
	if req.ThumbBase64 != "" {
		if tb, text, terr := decodeBase64Payload(req.ThumbBase64); terr == nil {
			thumbRel = "thumbs/" + varID + text
			if td, ok := ResolveSafeChild(packDir, thumbRel); ok {
				_ = atomicWriteFile(td, tb)
			}
		}
	}
	if thumbRel == "" {
		if tb, terr := generateSquareThumbPNG(imgBytes, cols, rows); terr == nil {
			thumbRel = "thumbs/" + varID + ".png"
			if td, ok := ResolveSafeChild(packDir, thumbRel); ok {
				_ = atomicWriteFile(td, tb)
			}
		}
	}

	newVar := PetVariant{
		ID: varID, Name: varName, Color: colHex, Thumb: thumbRel, Asset: assetRel,
		Layout: layout, FrameWidth: fw, FrameHeight: fh, Cols: cols, Rows: rows, Asymmetric: req.Asymmetric,
	}
	pjson := filepath.Join(packDir, "pack.json")
	var pack PetPack
	if b, err := os.ReadFile(pjson); err == nil && json.Unmarshal(b, &pack) == nil {
		pack.ID = packID
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == varID {
				pack.Variants[i], replaced = newVar, true
				break
			}
		}
		if !replaced {
			pack.Variants = append(pack.Variants, newVar)
		}
		if pTitle := strings.TrimSpace(req.PackName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name, pack.SlotLabel = pTitle, pTitle
		}
		if pack.DefaultVariant == "" {
			pack.DefaultVariant = varID
		}
	} else {
		pTitle := strings.TrimSpace(req.PackName)
		if pTitle == "" {
			pTitle = "我的猫咪"
		}
		pack = PetPack{ID: packID, Name: pTitle, SlotLabel: pTitle, Type: "sprite", DefaultVariant: varID, Variants: []PetVariant{newVar}}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	enriched := pack.EnrichedForAPI()
	outVar := newVar
	for _, v := range enriched.Variants {
		if v.ID == varID {
			outVar = v
			break
		}
	}
	return enriched, outVar, nil
}

func (ps *PackStore) ImportSprite(req ImportSpriteRequest) (PetPack, PetVariant, error) {
	return ps.ImportSpriteSheet(req)
}

func cloneNRGBACell(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func mirrorNRGBACell(src *image.NRGBA) *image.NRGBA {
	cp := cloneNRGBACell(src)
	flipHorizontalNRGBA(cp)
	return cp
}

func normalizePoseCell192x208(im *image.NRGBA) (*image.NRGBA, error) {
	if im == nil {
		return nil, errors.New("缺少动作帧图片")
	}
	if im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		return cloneNRGBACell(im), nil
	}
	out, messy, err := TransformSingleCell(im, 0, 0, 1.0, false, !HasAlphaTransparency(im))
	if err != nil {
		return nil, err
	}
	if messy {
		return nil, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
	}
	return out, nil
}

func poseTransformCell(src *image.NRGBA, dx, dy int, sx, sy, deg, pivotYRatio float64) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
	if dx == 0 && dy == 0 && math.Abs(sx-1.0) < 0.001 && math.Abs(sy-1.0) < 0.001 && math.Abs(deg) < 0.1 {
		return cloneNRGBACell(src)
	}
	w, h := StandardCellW, StandardCellH
	stage := image.NewNRGBA(image.Rect(0, 0, w, h))
	bb, ok := findOpaqueBoundsInRect(src, src.Bounds(), 12)
	if !ok {
		return stage
	}
	dw := maxInt(1, int(math.Round(float64(bb.Dx())*sx)))
	dh := maxInt(1, int(math.Round(float64(bb.Dy())*sy)))
	cx := float64(bb.Min.X+bb.Max.X) * 0.5
	dstX := int(math.Round(cx-float64(dw)*0.5)) + dx
	dstY := bb.Max.Y - dh + dy
	xdraw.CatmullRom.Scale(stage, image.Rect(dstX, dstY, dstX+dw, dstY+dh), src, bb, xdraw.Over, nil)

	if math.Abs(deg) < 0.1 {
		return stage
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	px, py := float64(w)*0.5, float64(h)*clampFloat(pivotYRatio, 0.10, 0.98)
	rad := -deg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rx, ry := float64(x)-px, float64(y)-py
			u, v := rx*cosR-ry*sinR+px, rx*sinR+ry*cosR+py
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 {
				continue
			}
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*stage.Stride + iu*4
			p10, p01, p11 := p00+4, p00+stage.Stride, p00+stage.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a := w00*float64(stage.Pix[p00+3]) + w10*float64(stage.Pix[p10+3]) + w01*float64(stage.Pix[p01+3]) + w11*float64(stage.Pix[p11+3])
			if a < 1.0 {
				continue
			}
			di := y*out.Stride + x*4
			for k := 0; k < 3; k++ {
				num := w00*float64(stage.Pix[p00+k])*float64(stage.Pix[p00+3]) +
					w10*float64(stage.Pix[p10+k])*float64(stage.Pix[p10+3]) +
					w01*float64(stage.Pix[p01+k])*float64(stage.Pix[p01+3]) +
					w11*float64(stage.Pix[p11+k])*float64(stage.Pix[p11+3])
				out.Pix[di+k] = uint8(clampFloat(math.Round(num/a), 0, 255))
			}
			out.Pix[di+3] = uint8(clampFloat(math.Round(a), 0, 255))
		}
	}
	return out
}

func resolveTwelvePoses(provided map[string]*image.NRGBA) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 12)
	var baseIdle *image.NRGBA
	if im, ok := provided["idle_open"]; ok && im != nil {
		baseIdle = im
	} else {
		for _, spec := range AllBatchPoseSpecs {
			if im, ok := provided[spec.Key]; ok && im != nil {
				baseIdle = im
				break
			}
		}
	}
	if baseIdle == nil {
		baseIdle = makeFallbackCatImage()
	}

	out["idle_open"] = cloneNRGBACell(baseIdle)
	if im, ok := provided["idle_blink"]; ok && im != nil {
		out["idle_blink"] = cloneNRGBACell(im)
	} else {
		bl := poseTransformCell(out["idle_open"], 0, 0, 1.01, 0.985, 0, 0.95)
		applyProceduralBlinkHint(bl)
		out["idle_blink"] = bl
	}

	if im, ok := provided["walk_right"]; ok && im != nil {
		out["walk_right"] = cloneNRGBACell(im)
	} else if imL, okL := provided["walk_left"]; okL && imL != nil {
		out["walk_right"] = mirrorNRGBACell(imL)
	} else {
		out["walk_right"] = poseTransformCell(out["idle_open"], 2, -2, 1.01, 0.99, -2.5, 0.92)
	}

	if im, ok := provided["walk_left"]; ok && im != nil {
		// 保留真实左侧花纹，绝不镜像覆盖
		out["walk_left"] = cloneNRGBACell(im)
	} else {
		out["walk_left"] = mirrorNRGBACell(out["walk_right"])
	}

	if im, ok := provided["wave"]; ok && im != nil {
		out["wave"] = cloneNRGBACell(im)
	} else {
		out["wave"] = poseTransformCell(out["idle_open"], 0, -2, 1.0, 1.01, -3.5, 0.85)
	}

	if im, ok := provided["jump"]; ok && im != nil {
		out["jump"] = cloneNRGBACell(im)
	} else {
		out["jump"] = poseTransformCell(out["idle_open"], 0, -8, 0.96, 1.05, 0, 0.78)
	}

	if im, ok := provided["hold"]; ok && im != nil {
		out["hold"] = cloneNRGBACell(im)
	} else {
		out["hold"] = poseTransformCell(out["idle_open"], 0, -4, 0.91, 1.08, 0, 0.22)
	}

	if im, ok := provided["tilt"]; ok && im != nil {
		out["tilt"] = cloneNRGBACell(im)
	} else {
		out["tilt"] = poseTransformCell(out["idle_open"], 0, 0, 1.0, 1.0, 6.0, 0.82)
	}

	if im, ok := provided["sleep"]; ok && im != nil {
		out["sleep"] = cloneNRGBACell(im)
	} else {
		out["sleep"] = poseTransformCell(out["idle_blink"], 0, 0, 1.07, 0.89, 0, 0.96)
	}

	if im, ok := provided["yarn"]; ok && im != nil {
		out["yarn"] = cloneNRGBACell(im)
	} else if imW, okW := provided["wave"]; okW && imW != nil {
		out["yarn"] = poseTransformCell(imW, 0, -1, 1.02, 0.98, 2.5, 0.88)
	} else {
		out["yarn"] = poseTransformCell(out["walk_right"], 0, -1, 1.02, 0.98, 2.0, 0.88)
	}

	if im, ok := provided["read"]; ok && im != nil {
		out["read"] = cloneNRGBACell(im)
	} else {
		out["read"] = poseTransformCell(out["idle_open"], 0, 0, 1.01, 0.97, 0, 0.95)
	}

	if im, ok := provided["gaze"]; ok && im != nil {
		out["gaze"] = cloneNRGBACell(im)
	} else {
		out["gaze"] = poseTransformCell(out["idle_open"], 0, -1, 1.0, 1.01, 2.5, 0.82)
	}
	return out
}

func composeCodex8x11Sheet(poses map[string]*image.NRGBA) *image.NRGBA {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	put := func(row, col int, cell *image.NRGBA) {
		if cell == nil || row < 0 || row >= rows || col < 0 || col >= cols {
			return
		}
		dstRect := image.Rect(col*StandardCellW, row*StandardCellH, (col+1)*StandardCellW, (row+1)*StandardCellH)
		xdraw.Draw(sheet, dstRect, cell, cell.Bounds().Min, xdraw.Src)
	}

	idleOpen := poses["idle_open"]
	idleBlink := poses["idle_blink"]
	walkR := poses["walk_right"]
	walkL := poses["walk_left"]
	wave := poses["wave"]
	jump := poses["jump"]
	hold := poses["hold"]
	tilt := poses["tilt"]
	sleep := poses["sleep"]
	yarn := poses["yarn"]
	read := poses["read"]
	gaze := poses["gaze"]

	// 第 0 行：待机睁眼/眨眼平滑呼吸循环
	put(0, 0, idleOpen)
	put(0, 1, poseTransformCell(idleOpen, 0, 0, 1.006, 0.992, 0, 0.96))
	put(0, 2, idleBlink)
	put(0, 3, poseTransformCell(idleBlink, 0, 0, 1.012, 0.984, 0, 0.96))
	put(0, 4, idleBlink)
	put(0, 5, poseTransformCell(idleOpen, 0, 0, 0.995, 1.008, 0, 0.96))
	put(0, 6, idleOpen)
	put(0, 7, poseTransformCell(idleOpen, 0, 0, 1.004, 0.995, 0, 0.96))

	// 第 1 行：右跑 8 帧微起伏循环；第 2 行：左跑 8 帧保留真实左侧花纹不镜像
	runDX := [8]int{0, 1, 2, 1, 0, -1, -2, -1}
	runDY := [8]int{0, -3, -5, -2, 0, -3, -5, -2}
	runSX := [8]float64{1.0, 0.985, 0.975, 1.01, 1.02, 0.985, 0.975, 1.01}
	runSY := [8]float64{1.0, 1.02, 1.03, 0.99, 0.975, 1.02, 1.03, 0.99}
	runDeg := [8]float64{0, -2.2, -1.0, 1.8, 0, 2.0, 1.0, -1.6}
	for c := 0; c < 8; c++ {
		if c == 0 {
			put(1, 0, walkR)
			put(2, 0, walkL)
		} else {
			put(1, c, poseTransformCell(walkR, runDX[c], runDY[c], runSX[c], runSY[c], runDeg[c], 0.90))
			put(2, c, poseTransformCell(walkL, -runDX[c], runDY[c], runSX[c], runSY[c], -runDeg[c], 0.90))
		}
	}

	// 第 3 行：举爪招手
	waveDY := [8]int{0, -2, -3, -2, 0, -2, -3, -1}
	waveDeg := [8]float64{0, -3.5, 0, 3.5, 0, -3.0, 0, 2.5}
	for c := 0; c < 8; c++ {
		if c == 1 {
			put(3, c, wave)
		} else {
			put(3, c, poseTransformCell(wave, 0, waveDY[c], 1.0, 1.0, waveDeg[c], 0.88))
		}
	}

	// 第 4 行：前 5 格跳跃（蓄力、上升、顶点、下落、缓冲落地）+ 后 3 格拎起垂挂与左右微摆
	put(4, 0, poseTransformCell(idleOpen, 0, 0, 1.08, 0.88, 0, 0.96))
	put(4, 1, poseTransformCell(jump, 0, -4, 0.96, 1.04, -3.5, 0.60))
	put(4, 2, jump)
	put(4, 3, poseTransformCell(jump, 0, -2, 0.98, 1.02, 3.5, 0.60))
	put(4, 4, poseTransformCell(idleOpen, 0, 0, 1.06, 0.92, 0, 0.96))
	put(4, 5, hold)
	put(4, 6, poseTransformCell(hold, -2, 0, 1.0, 1.0, 7.0, 0.18))
	put(4, 7, poseTransformCell(hold, 2, 0, 1.0, 1.0, -7.0, 0.18))

	// 第 5 行：歪头困惑
	tiltDeg := [8]float64{0, 0, 3.5, 5.5, 3.0, 0, -3.5, -2.5}
	for c := 0; c < 8; c++ {
		if c == 1 {
			put(5, c, tilt)
		} else {
			put(5, c, poseTransformCell(tilt, 0, 0, 1.0, 1.0, tiltDeg[c], 0.84))
		}
	}

	// 第 6 行：蜷缩熟睡呼吸
	sleepSY := [8]float64{1.0, 1.012, 1.026, 1.032, 1.024, 1.010, 0.994, 0.990}
	sleepSX := [8]float64{1.0, 0.995, 0.988, 0.985, 0.989, 0.996, 1.004, 1.006}
	for c := 0; c < 8; c++ {
		if c == 0 {
			put(6, 0, sleep)
		} else {
			put(6, c, poseTransformCell(sleep, 0, 0, sleepSX[c], sleepSY[c], 0, 0.96))
		}
	}

	// 第 7 行：玩毛线球
	yarnDY := [8]int{0, 0, -2, -3, -1, 0, -2, -1}
	yarnDeg := [8]float64{-1.5, 0, 2.5, 3.5, 1.0, -2.0, -3.0, -1.0}
	for c := 0; c < 8; c++ {
		if c == 1 {
			put(7, c, yarn)
		} else {
			put(7, c, poseTransformCell(yarn, 0, yarnDY[c], 1.0, 1.0, yarnDeg[c], 0.90))
		}
	}

	// 第 8 行：低头专注查阅
	readDX := [8]int{-1, 0, 1, 1, 0, -1, -1, 0}
	readSY := [8]float64{0.995, 1.0, 1.006, 1.010, 1.005, 0.998, 0.992, 0.995}
	for c := 0; c < 8; c++ {
		if c == 1 {
			put(8, c, read)
		} else {
			put(8, c, poseTransformCell(read, readDX[c], 0, 1.0, readSY[c], 0, 0.95))
		}
	}

	// 第 9-10 行：16 扇区环视注视
	gaze9DX := [8]int{0, 0, 2, 3, 3, 2, 1, 0}
	gaze9DY := [8]int{-2, 0, -1, 0, 1, 1, 1, 1}
	gaze9Deg := [8]float64{0, 0, -2.0, -3.0, -2.5, -1.5, -1.0, 0}
	gaze10DX := [8]int{0, -1, -2, -3, -3, -2, -1, 0}
	gaze10DY := [8]int{1, 1, 1, 0, -1, -1, -2, -2}
	gaze10Deg := [8]float64{0, 1.0, 1.8, 2.8, 3.0, 2.2, 1.2, 0.5}
	for c := 0; c < 8; c++ {
		if c == 1 {
			put(9, c, gaze)
		} else {
			put(9, c, poseTransformCell(gaze, gaze9DX[c], gaze9DY[c], 1.0, 1.0, gaze9Deg[c], 0.86))
		}
		put(10, c, poseTransformCell(gaze, gaze10DX[c], gaze10DY[c], 1.0, 1.0, gaze10Deg[c], 0.86))
	}

	return sheet
}

// CommitBatchesCat 支持传入 1~3 批（4~12 格）标准动作槽位，同步无损备份 poses/<variantId>/<key>.png 并合成标准 codex-v2-8x11 (1536×2288) 精灵表。
func (ps *PackStore) CommitBatchesCat(req CommitBatchesRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	rawPackID := strings.TrimSpace(req.PackID)
	packID := rawPackID
	if packID == "" && strings.TrimSpace(req.PackName) == "" {
		packID = "my-cats"
	} else if packID == "__new__" || !IsValidIdentifier(packID) {
		packID = MakeSafeSlug(req.PackName, "custom-pack")
	}

	packDir := filepath.Join(ps.PacksDir, packID)
	pjson := filepath.Join(packDir, "pack.json")
	var existingPack PetPack
	hasExistingPack := false
	if b, err := os.ReadFile(pjson); err == nil && json.Unmarshal(b, &existingPack) == nil {
		existingPack.ID = packID
		hasExistingPack = true
	}

	rawVarID := strings.TrimSpace(req.VariantID)
	var existingVar *PetVariant
	if hasExistingPack && IsValidIdentifier(rawVarID) {
		for i := range existingPack.Variants {
			if existingPack.Variants[i].ID == rawVarID {
				cp := existingPack.Variants[i]
				existingVar = &cp
				break
			}
		}
	}

	varName := firstNonEmpty(req.VariantName, req.Name)
	if varName == "" && existingVar != nil {
		varName = existingVar.Name
	}
	if varName == "" {
		varName = "新猫咪"
	}
	varID := rawVarID
	if !IsValidIdentifier(varID) {
		varID = MakeSafeSlug(varName, "cat")
	}

	mergedPoses := make(map[string]*image.NRGBA, 12)
	// 若是原地精修既有猫咪，先载入已持久化的 poses/<varID>/<key>.png，再由本次传入帧覆盖
	for _, spec := range AllBatchPoseSpecs {
		if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", varID, spec.Key+".png")); ok {
			if raw, err := os.ReadFile(pPath); err == nil {
				if im, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
					if norm, nerr := normalizePoseCell192x208(toNRGBA(im)); nerr == nil {
						mergedPoses[spec.Key] = norm
					}
				}
			}
		}
	}

	frameInputs := make(map[string]string, 12)
	for i, rawB64 := range req.Poses {
		if i < len(AllBatchPoseSpecs) && strings.TrimSpace(rawB64) != "" {
			frameInputs[AllBatchPoseSpecs[i].Key] = rawB64
		}
	}
	for k, rawB64 := range req.Frames {
		if strings.TrimSpace(rawB64) != "" {
			frameInputs[strings.TrimSpace(k)] = rawB64
		}
	}

	incomingCount := 0
	for k, rawB64 := range frameInputs {
		key := strings.TrimSpace(k)
		if !IsKnownPoseKey(key) || strings.TrimSpace(rawB64) == "" {
			continue
		}
		im, err := decodeNRGBAFromBase64(rawB64)
		if err != nil {
			return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
		}
		norm, err := normalizePoseCell192x208(im)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		mergedPoses[key] = norm
		incomingCount++
	}
	if incomingCount == 0 && len(mergedPoses) == 0 {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "missing_frames", "请至少传入 1 张有效动作帧")
	}

	resolved := resolveTwelvePoses(mergedPoses)

	// 无损备份 12 格高清透明单帧到 poses/<variantId>/<key>.png
	for _, spec := range AllBatchPoseSpecs {
		poseDst, ok := ResolveSafeChild(packDir, path.Join("poses", varID, spec.Key+".png"))
		if !ok {
			return PetPack{}, PetVariant{}, errors.New("动作帧备份路径无效")
		}
		pngBytes, err := encodePNGBytes(resolved[spec.Key])
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if err := atomicWriteFile(poseDst, pngBytes); err != nil {
			return PetPack{}, PetVariant{}, err
		}
	}

	sheet := composeCodex8x11Sheet(resolved)
	sheetBytes, err := encodePNGBytes(sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}

	assetRel := varID + "/spritesheet.png"
	assetDst, ok := ResolveSafeChild(packDir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标精灵表路径无效")
	}
	if err := atomicWriteFile(assetDst, sheetBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}

	var thumbRel string
	if tb, terr := generateSquareThumbPNG(sheetBytes, 8, 11); terr == nil {
		thumbRel = "thumbs/" + varID + ".png"
		if td, ok := ResolveSafeChild(packDir, thumbRel); ok {
			_ = atomicWriteFile(td, tb)
		}
	}

	colHex := strings.TrimSpace(req.Color)
	if colHex == "" && existingVar != nil && existingVar.Color != "" {
		colHex = existingVar.Color
	}
	if colHex == "" {
		colHex = dominantColorHex(resolved["idle_open"])
	}

	newVar := PetVariant{
		ID:          varID,
		Name:        varName,
		Color:       colHex,
		Thumb:       thumbRel,
		Asset:       assetRel,
		Layout:      "codex-v2-8x11",
		FrameWidth:  StandardCellW,
		FrameHeight: StandardCellH,
		Cols:        8,
		Rows:        11,
		Asymmetric:  true,
	}

	var pack PetPack
	if hasExistingPack {
		pack = existingPack
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == varID {
				pack.Variants[i], replaced = newVar, true
				break
			}
		}
		if !replaced {
			pack.Variants = append(pack.Variants, newVar)
		}
		if pTitle := strings.TrimSpace(req.PackName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name, pack.SlotLabel = pTitle, pTitle
		}
		if pack.DefaultVariant == "" {
			pack.DefaultVariant = varID
		}
	} else {
		pTitle := strings.TrimSpace(req.PackName)
		if pTitle == "" {
			pTitle = "我的猫咪"
		}
		pack = PetPack{
			ID:             packID,
			Name:           pTitle,
			SlotLabel:      pTitle,
			Type:           "sprite",
			DefaultVariant: varID,
			Variants:       []PetVariant{newVar},
		}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	enriched := pack.EnrichedForAPI()
	outVar := newVar
	for _, v := range enriched.Variants {
		if v.ID == varID {
			outVar = v
			break
		}
	}
	return enriched, outVar, nil
}

func countCellOpaquePixels(im *image.NRGBA) int {
	if im == nil {
		return 0
	}
	w, h, cnt := im.Bounds().Dx(), im.Bounds().Dy(), 0
	for y := 0; y < h; y += 2 {
		row := y * im.Stride
		for x := 0; x < w; x += 2 {
			if im.Pix[row+x*4+3] > 20 {
				cnt++
			}
		}
	}
	return cnt
}

func extractNormalizedSheetCell(sheet *image.NRGBA, cols, rows, row, col int, flipX bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	if sheet == nil {
		return dst
	}
	cols, rows = maxInt(1, cols), maxInt(1, rows)
	row, col = clampInt(row, 0, rows-1), clampInt(col, 0, cols-1)
	b := sheet.Bounds()
	cw, ch := maxInt(1, b.Dx()/cols), maxInt(1, b.Dy()/rows)
	srcRect := image.Rect(b.Min.X+col*cw, b.Min.Y+row*ch, minInt(b.Max.X, b.Min.X+(col+1)*cw), minInt(b.Max.Y, b.Min.Y+(row+1)*ch))
	if srcRect.Dx() == StandardCellW && srcRect.Dy() == StandardCellH {
		xdraw.Draw(dst, dst.Bounds(), sheet, srcRect.Min, xdraw.Src)
	} else {
		if bb, ok := findOpaqueBoundsInRect(sheet, srcRect, 16); ok {
			sc := math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
			dw := clampInt(int(math.Round(float64(bb.Dx())*sc)), 1, StandardCellW)
			dh := clampInt(int(math.Round(float64(bb.Dy())*sc)), 1, FootBaselineY)
			ox, oy := (StandardCellW-dw)/2, FootBaselineY-dh
			xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), sheet, bb, xdraw.Over, nil)
		}
	}
	if flipX {
		flipHorizontalNRGBA(dst)
	}
	return dst
}

func extractTwelvePosesFromSheet(sheet *image.NRGBA, v PetVariant) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 12)
	layout := strings.TrimSpace(v.Layout)
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	if layout == "single-image" || (cols == 1 && rows == 1) {
		base := extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)
		blink := cloneNRGBACell(base)
		applyProceduralBlinkHint(blink)
		walkL := mirrorNRGBACell(base)
		out["idle_open"] = base
		out["idle_blink"] = blink
		out["walk_right"] = cloneNRGBACell(base)
		out["walk_left"] = walkL
		out["wave"] = cloneNRGBACell(base)
		out["jump"] = cloneNRGBACell(base)
		out["hold"] = cloneNRGBACell(base)
		out["tilt"] = cloneNRGBACell(base)
		out["sleep"] = cloneNRGBACell(blink)
		out["yarn"] = cloneNRGBACell(base)
		out["read"] = cloneNRGBACell(base)
		out["gaze"] = cloneNRGBACell(base)
		return out
	}

	if layout == "compact-4x3" || (cols == 4 && rows == 3) {
		c, r := maxInt(4, cols), maxInt(3, rows)
		idle := extractNormalizedSheetCell(sheet, c, r, 0, 0, false)
		pickOrIdle := func(rr, cc int, flip bool) *image.NRGBA {
			cell := extractNormalizedSheetCell(sheet, c, r, rr, cc, flip)
			if countCellOpaquePixels(cell) < 6 {
				if flip {
					return mirrorNRGBACell(idle)
				}
				return cloneNRGBACell(idle)
			}
			return cell
		}
		out["idle_open"] = idle
		out["idle_blink"] = pickOrIdle(0, 1, false)
		out["walk_right"] = pickOrIdle(1, 0, false)
		out["walk_left"] = pickOrIdle(1, 0, true)
		out["wave"] = pickOrIdle(0, 2, false)
		out["jump"] = pickOrIdle(0, 2, false)
		out["hold"] = pickOrIdle(0, 3, false)
		out["tilt"] = pickOrIdle(0, 3, false)
		out["sleep"] = pickOrIdle(2, 2, false)
		out["yarn"] = pickOrIdle(2, 0, false)
		out["read"] = pickOrIdle(2, 1, false)
		out["gaze"] = cloneNRGBACell(idle)
		return out
	}

	// codex-v2-8x11 及其他多帧网格精灵表提取
	idle := extractNormalizedSheetCell(sheet, cols, rows, 0, 0, false)
	pick := func(cands [][2]int, flip bool) *image.NRGBA {
		for _, rc := range cands {
			if rc[0] < 0 || rc[0] >= rows || rc[1] < 0 || rc[1] >= cols {
				continue
			}
			cell := extractNormalizedSheetCell(sheet, cols, rows, rc[0], rc[1], flip)
			if countCellOpaquePixels(cell) >= 6 {
				return cell
			}
		}
		if flip {
			return mirrorNRGBACell(idle)
		}
		return cloneNRGBACell(idle)
	}

	out["idle_open"] = idle
	out["idle_blink"] = pick([][2]int{{0, 2}, {0, 1}, {0, 0}}, false)
	out["walk_right"] = pick([][2]int{{1, 0}, {1, 1}}, false)
	if (v.Asymmetric || layout == "codex-v2-8x11") && rows >= 3 {
		wl := extractNormalizedSheetCell(sheet, cols, rows, 2, 0, false)
		if countCellOpaquePixels(wl) >= 6 {
			out["walk_left"] = wl
		} else {
			out["walk_left"] = mirrorNRGBACell(out["walk_right"])
		}
	} else {
		out["walk_left"] = mirrorNRGBACell(out["walk_right"])
	}
	out["wave"] = pick([][2]int{{3, 1}, {3, 0}}, false)
	out["jump"] = pick([][2]int{{4, 2}, {4, 1}, {4, 0}}, false)
	out["hold"] = pick([][2]int{{4, 5}, {4, 6}, {4, 2}}, false)
	out["tilt"] = pick([][2]int{{5, 1}, {5, 0}}, false)
	out["sleep"] = pick([][2]int{{6, 0}, {6, 1}}, false)
	out["yarn"] = pick([][2]int{{7, 1}, {7, 0}}, false)
	out["read"] = pick([][2]int{{8, 1}, {8, 0}}, false)
	out["gaze"] = pick([][2]int{{9, 1}, {9, 0}, {10, 1}}, false)
	return out
}

// ReadCatPoses 读取任意猫咪（含大黑、8x11、4x3、单图老猫及 2.0 分批精修猫）的 12 个精修动作槽位 PNG Base64 DataURL。
func (ps *PackStore) ReadCatPoses(packID, variantID string) (CatPosesResponse, error) {
	reqPackID := strings.TrimSpace(packID)
	reqVarID := strings.TrimSpace(variantID)
	if reqPackID == "" && reqVarID == "" {
		st := ps.LoadSettings()
		reqPackID, reqVarID = st.PackID, st.VariantID
	}

	packs := ps.Packs()
	var chosenPack *PetPack
	if reqPackID != "" {
		for i := range packs {
			if packs[i].ID == reqPackID {
				chosenPack = &packs[i]
				break
			}
		}
		if chosenPack == nil {
			return CatPosesResponse{}, newWorkshopErr(404, "pack_not_found", "未找到指定猫咪分组")
		}
	} else {
		for i := range packs {
			for _, v := range packs[i].Variants {
				if v.ID == reqVarID {
					chosenPack = &packs[i]
					break
				}
			}
			if chosenPack != nil {
				break
			}
		}
		if chosenPack == nil && len(packs) > 0 {
			chosenPack = &packs[0]
		}
	}
	if chosenPack == nil || len(chosenPack.Variants) == 0 {
		return CatPosesResponse{}, newWorkshopErr(404, "cat_not_found", "未找到可用猫咪")
	}

	var chosenVar *PetVariant
	targetVarID := reqVarID
	if targetVarID == "" {
		targetVarID = firstNonEmpty(chosenPack.DefaultVariant, chosenPack.Variants[0].ID)
	}
	for i := range chosenPack.Variants {
		if chosenPack.Variants[i].ID == targetVarID {
			chosenVar = &chosenPack.Variants[i]
			break
		}
	}
	if chosenVar == nil {
		return CatPosesResponse{}, newWorkshopErr(404, "variant_not_found", "未找到指定猫咪角色")
	}

	frames := make(map[string]string, 12)
	if !chosenPack.IsTemplate {
		packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
		for _, spec := range AllBatchPoseSpecs {
			if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", chosenVar.ID, spec.Key+".png")); ok {
				if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
					frames[spec.Key] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
				}
			}
		}
	}

	if len(frames) < len(AllBatchPoseSpecs) {
		var rawAsset []byte
		if chosenPack.IsTemplate {
			rawAsset, _ = ps.ReadTemplateBytes(chosenPack.ID, chosenVar.Asset)
		} else if p, ok := ResolveSafeChild(filepath.Join(ps.PacksDir, chosenPack.ID), chosenVar.Asset); ok {
			rawAsset, _ = os.ReadFile(p)
		}
		var sheet *image.NRGBA
		if len(rawAsset) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(rawAsset)); err == nil {
				sheet = toNRGBA(im)
			}
		}
		if sheet == nil {
			sheet = makeFallbackCatImage()
		}
		extracted := extractTwelvePosesFromSheet(sheet, *chosenVar)
		for _, spec := range AllBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists {
				continue
			}
			cell := extracted[spec.Key]
			if cell == nil {
				cell = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
			}
			durl, err := encodePNGDataURL(cell)
			if err != nil {
				return CatPosesResponse{}, err
			}
			frames[spec.Key] = durl
		}
	}

	posesOrdered := make([]string, len(AllBatchPoseSpecs))
	for i, spec := range AllBatchPoseSpecs {
		posesOrdered[i] = frames[spec.Key]
	}

	return CatPosesResponse{
		OK:        true,
		PackID:    chosenPack.ID,
		VariantID: chosenVar.ID,
		Name:      chosenVar.Name,
		Color:     chosenVar.Color,
		Layout:    chosenVar.Layout,
		Frames:    frames,
		Poses:     posesOrdered,
	}, nil
}

func (ps *PackStore) RenamePack(req PackManageRequest) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) {
		return errors.New("分组标识无效")
	}
	pjson := filepath.Join(ps.PacksDir, req.PackID, "pack.json")
	b, err := os.ReadFile(pjson)
	if err != nil {
		return errors.New("猫包不存在")
	}
	var pack PetPack
	if err := json.Unmarshal(b, &pack); err != nil {
		return errors.New("猫包清单格式无效")
	}
	next := strings.TrimSpace(req.VariantName)
	if next == "" {
		next = strings.TrimSpace(req.Name)
	}
	if next == "" {
		return errors.New("名称不能为空")
	}
	if req.VariantID != "" {
		found := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == req.VariantID {
				pack.Variants[i].Name, found = next, true
				break
			}
		}
		if !found {
			return errors.New("未找到待改名角色")
		}
	} else {
		pack.Name, pack.SlotLabel = next, next
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return err
	}
	ps.reloadPacksUnlocked()
	return nil
}

func (ps *PackStore) MoveVariant(req PackManageRequest) (MoveResult, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) || !IsValidIdentifier(req.VariantID) {
		return MoveResult{}, errors.New("源分组或角色标识无效")
	}
	rawTargetID := strings.TrimSpace(req.TargetPackID)
	var dstID string
	if rawTargetID != "" {
		if !IsValidIdentifier(rawTargetID) {
			return MoveResult{}, errors.New("目标分组标识无效")
		}
		dstID = rawTargetID
	} else {
		dstID = MakeSafeSlug(req.TargetPackName, "group")
	}
	if !IsValidIdentifier(dstID) {
		return MoveResult{}, errors.New("目标分组标识无效")
	}
	if req.PackID == dstID {
		return MoveResult{FromPackID: req.PackID, FromVariantID: req.VariantID, ToPackID: dstID, ToVariantID: req.VariantID}, nil
	}

	srcDir, dstDir := filepath.Join(ps.PacksDir, req.PackID), filepath.Join(ps.PacksDir, dstID)
	srcJSON, dstJSON := filepath.Join(srcDir, "pack.json"), filepath.Join(dstDir, "pack.json")
	sd, err := os.ReadFile(srcJSON)
	if err != nil {
		return MoveResult{}, errors.New("源猫包不存在")
	}
	var srcPack PetPack
	if err := json.Unmarshal(sd, &srcPack); err != nil {
		return MoveResult{}, errors.New("源猫包清单解析失败")
	}
	idx := -1
	for i, v := range srcPack.Variants {
		if v.ID == req.VariantID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return MoveResult{}, errors.New("未找到待移动角色")
	}

	title := strings.TrimSpace(req.TargetPackName)
	if title == "" {
		title = dstID
	}
	var dstPack PetPack
	if dd, derr := os.ReadFile(dstJSON); derr == nil && json.Unmarshal(dd, &dstPack) == nil {
		dstPack.ID = dstID
	} else {
		dstPack = PetPack{ID: dstID, Name: title, SlotLabel: title, Type: "sprite", DefaultVariant: req.VariantID}
	}

	existing := make(map[string]bool, len(dstPack.Variants))
	for _, v := range dstPack.Variants {
		existing[v.ID] = true
	}
	nextVarID := req.VariantID
	if existing[nextVarID] {
		for n := 2; ; n++ {
			suffix := fmt.Sprintf("-%d", n)
			prefixMax := maxInt(1, 64-len(suffix))
			prefix := req.VariantID
			if len(prefix) > prefixMax {
				prefix = prefix[:prefixMax]
			}
			if cand := prefix + suffix; !existing[cand] && IsValidIdentifier(cand) {
				nextVarID = cand
				break
			}
		}
	}

	moving := srcPack.Variants[idx]
	srcPack.Variants = append(srcPack.Variants[:idx], srcPack.Variants[idx+1:]...)
	rawBase := path.Base(strings.ReplaceAll(moving.Asset, "\\", "/"))
	if rawBase == "" || rawBase == "." || rawBase == ".." {
		rawBase = "spritesheet.webp"
	}
	normAssetRel := nextVarID + "/" + rawBase
	dstAsset, ok := ResolveSafeChild(dstDir, normAssetRel)
	if !ok {
		return MoveResult{}, errors.New("目标精灵图路径越界")
	}

	var copiedDst []string
	var srcAssetToDel, srcThumbToDel, srcPosesDirToDel, normThumbRel string
	rollback := func() {
		for _, f := range copiedDst {
			_ = os.Remove(f)
		}
	}

	if srcAsset, ok := ResolveSafeChild(srcDir, moving.Asset); ok {
		if b, err := os.ReadFile(srcAsset); err == nil {
			if err := atomicWriteFile(dstAsset, b); err != nil {
				rollback()
				return MoveResult{}, err
			}
			copiedDst, srcAssetToDel = append(copiedDst, dstAsset), srcAsset
		}
	}
	if moving.Thumb != "" {
		if srcThumb, ok := ResolveSafeChild(srcDir, moving.Thumb); ok {
			if b, err := os.ReadFile(srcThumb); err == nil {
				ext := path.Ext(strings.ReplaceAll(moving.Thumb, "\\", "/"))
				if ext == "" {
					ext = ".png"
				}
				cand := "thumbs/" + nextVarID + ext
				if dstThumb, ok := ResolveSafeChild(dstDir, cand); ok {
					if err := atomicWriteFile(dstThumb, b); err != nil {
						rollback()
						return MoveResult{}, err
					}
					copiedDst, srcThumbToDel, normThumbRel = append(copiedDst, dstThumb), srcThumb, cand
				}
			}
		}
	}
	if srcPosesDir, ok := ResolveSafeChild(srcDir, path.Join("poses", req.VariantID)); ok {
		if ents, err := os.ReadDir(srcPosesDir); err == nil {
			for _, ent := range ents {
				if ent.IsDir() {
					continue
				}
				if b, err := os.ReadFile(filepath.Join(srcPosesDir, ent.Name())); err == nil {
					if dstPose, ok := ResolveSafeChild(dstDir, path.Join("poses", nextVarID, ent.Name())); ok {
						if err := atomicWriteFile(dstPose, b); err == nil {
							copiedDst = append(copiedDst, dstPose)
						}
					}
				}
			}
			srcPosesDirToDel = srcPosesDir
		}
	}

	moving.ID, moving.Asset, moving.Thumb = nextVarID, normAssetRel, normThumbRel
	dstPack.Variants = append(dstPack.Variants, moving)
	if !containsVariant(dstPack.Variants, dstPack.DefaultVariant) {
		dstPack.DefaultVariant = dstPack.Variants[0].ID
	}
	if err := atomicWriteJSON(dstJSON, dstPack.StrippedForDisk()); err != nil {
		rollback()
		return MoveResult{}, err
	}
	if len(srcPack.Variants) > 0 {
		if !containsVariant(srcPack.Variants, srcPack.DefaultVariant) {
			srcPack.DefaultVariant = srcPack.Variants[0].ID
		}
		if err := atomicWriteJSON(srcJSON, srcPack.StrippedForDisk()); err != nil {
			rollback()
			return MoveResult{}, err
		}
	}
	if len(srcPack.Variants) == 0 {
		_ = os.RemoveAll(srcDir)
	} else {
		if srcAssetToDel != "" {
			_ = os.Remove(srcAssetToDel)
			parent := filepath.Dir(srcAssetToDel)
			if parent != srcDir && strings.HasPrefix(strings.ToLower(parent), strings.ToLower(srcDir+string(filepath.Separator))) {
				if ents, err := os.ReadDir(parent); err == nil && len(ents) == 0 {
					_ = os.Remove(parent)
				}
			}
		}
		if srcThumbToDel != "" {
			_ = os.Remove(srcThumbToDel)
		}
		if srcPosesDirToDel != "" {
			_ = os.RemoveAll(srcPosesDirToDel)
		}
	}
	ps.reloadPacksUnlocked()
	return MoveResult{FromPackID: req.PackID, FromVariantID: req.VariantID, ToPackID: dstID, ToVariantID: nextVarID}, nil
}

func containsVariant(list []PetVariant, id string) bool {
	for _, v := range list {
		if id != "" && v.ID == id {
			return true
		}
	}
	return false
}

func (ps *PackStore) DeleteVariant(req PackManageRequest) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) {
		return errors.New("分组标识无效")
	}
	if len(ps.packs) == 0 {
		ps.reloadPacksUnlocked()
	}
	totalVariants := 0
	var target *PetPack
	for i := range ps.packs {
		totalVariants += len(ps.packs[i].Variants)
		if ps.packs[i].ID == req.PackID {
			target = &ps.packs[i]
		}
	}
	if target == nil {
		return errors.New("未找到目标猫咪分组")
	}
	removing := len(target.Variants)
	if req.VariantID != "" {
		removing = 0
		if containsVariant(target.Variants, req.VariantID) {
			removing = 1
		}
	}
	if totalVariants-removing < 1 {
		return errors.New("桌面至少需保留 1 只猫咪，请先添加其他猫咪后再删除最后一只")
	}

	dir := filepath.Join(ps.PacksDir, req.PackID)
	pjson := filepath.Join(dir, "pack.json")
	if req.VariantID != "" {
		b, err := os.ReadFile(pjson)
		if err != nil {
			return errors.New("猫包不存在")
		}
		var pack PetPack
		if err := json.Unmarshal(b, &pack); err != nil {
			return err
		}
		var kept []PetVariant
		for _, v := range pack.Variants {
			if v.ID == req.VariantID {
				if a, ok := ResolveSafeChild(dir, v.Asset); ok {
					parent := filepath.Dir(a)
					if parent != dir && strings.HasPrefix(strings.ToLower(parent), strings.ToLower(dir+string(filepath.Separator))) {
						_ = os.RemoveAll(parent)
					} else {
						_ = os.Remove(a)
					}
				}
				if v.Thumb != "" {
					if t, ok := ResolveSafeChild(dir, v.Thumb); ok {
						_ = os.Remove(t)
					}
				}
				if pDir, ok := ResolveSafeChild(dir, path.Join("poses", v.ID)); ok {
					_ = os.RemoveAll(pDir)
				}
				continue
			}
			kept = append(kept, v)
		}
		pack.Variants = kept
		if len(pack.Variants) == 0 {
			_ = os.RemoveAll(dir)
		} else {
			if !containsVariant(pack.Variants, pack.DefaultVariant) {
				pack.DefaultVariant = pack.Variants[0].ID
			}
			if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
				return err
			}
		}
	} else {
		_ = os.RemoveAll(dir)
	}
	ps.reloadPacksUnlocked()
	return nil
}

func (ps *PackStore) DeletePack(req PackManageRequest) error { return ps.DeleteVariant(req) }

func (ps *PackStore) RestoreDahei() []PetPack {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.ensureInitialDaheiSeededUnlocked(true)
	return ps.reloadPacksUnlocked()
}

func (ps *PackStore) EditFrame(req EditFrameRequest) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) || !IsValidIdentifier(req.VariantID) {
		return errors.New("分组或角色标识无效")
	}
	dir := filepath.Join(ps.PacksDir, req.PackID)
	pjson := filepath.Join(dir, "pack.json")
	b, err := os.ReadFile(pjson)
	if err != nil {
		return errors.New("猫包不存在")
	}
	var pack PetPack
	if err := json.Unmarshal(b, &pack); err != nil {
		return err
	}
	idx := -1
	for i, v := range pack.Variants {
		if v.ID == req.VariantID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("未找到目标猫咪")
	}

	var imgBytes []byte
	var ext string
	if strings.TrimSpace(req.SpritesheetBase64) != "" {
		if imgBytes, ext, err = decodeBase64Payload(req.SpritesheetBase64); err != nil {
			return err
		}
	} else {
		v := pack.Variants[idx]
		srcPath, ok := ResolveSafeChild(dir, v.Asset)
		if !ok {
			return errors.New("资源路径越界")
		}
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		im, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		sheet := toNRGBA(im)
		cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
		if req.Row < 0 || req.Row >= rows || req.Col < 0 || req.Col >= cols {
			return errors.New("目标帧坐标越界")
		}
		cw, ch := maxInt(1, sheet.Bounds().Dx()/cols), maxInt(1, sheet.Bounds().Dy()/rows)
		cellRect := image.Rect(req.Col*cw, req.Row*ch, (req.Col+1)*cw, (req.Row+1)*ch)
		updated := image.NewNRGBA(sheet.Bounds())
		copy(updated.Pix, sheet.Pix)
		clearCell := func() {
			for y := cellRect.Min.Y; y < cellRect.Max.Y; y++ {
				clear(updated.Pix[y*updated.Stride+cellRect.Min.X*4 : y*updated.Stride+cellRect.Max.X*4])
			}
		}
		switch strings.ToLower(strings.TrimSpace(req.Action)) {
		case "clear":
			clearCell()
		case "nudge":
			sub := image.NewNRGBA(image.Rect(0, 0, cw, ch))
			xdraw.Draw(sub, sub.Bounds(), sheet, cellRect.Min, xdraw.Src)
			clearCell()
			xdraw.Draw(updated, cellRect.Add(image.Pt(req.DX, req.DY)).Intersect(cellRect), sub, image.Pt(maxInt(0, -req.DX), maxInt(0, -req.DY)), xdraw.Src)
		case "replace":
			repRaw := req.PNGBase64
			if repRaw == "" {
				repRaw = req.ImageDataURL
			}
			repIm, err := decodeNRGBAFromBase64(repRaw)
			if err != nil {
				return err
			}
			clean, _, _, _, _ := StripSolidBackground(repIm)
			clearCell()
			xdraw.CatmullRom.Scale(updated, cellRect, clean, clean.Bounds(), xdraw.Over, nil)
		default:
			return errors.New("不支持的单帧操作")
		}
		if imgBytes, err = encodePNGBytes(updated); err != nil {
			return err
		}
		ext = ".png"
	}

	assetRel := pack.Variants[idx].ID + "/spritesheet" + ext
	dst, ok := ResolveSafeChild(dir, assetRel)
	if !ok {
		return errors.New("资源路径越界")
	}
	if err := atomicWriteFile(dst, imgBytes); err != nil {
		return err
	}
	pack.Variants[idx].Asset = assetRel
	if req.ThumbBase64 != "" {
		if tb, text, terr := decodeBase64Payload(req.ThumbBase64); terr == nil {
			tRel := "thumbs/" + pack.Variants[idx].ID + text
			if td, ok := ResolveSafeChild(dir, tRel); ok {
				_ = atomicWriteFile(td, tb)
				pack.Variants[idx].Thumb = tRel
			}
		}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return err
	}
	ps.reloadPacksUnlocked()
	return nil
}
