package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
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
	b, err := os.ReadFile(ps.SettingsPath)
	if err != nil {
		s.Sanitize()
		return s
	}
	s.SettingsVersion = 0
	s.ActiveCats = nil
	if jerr := json.Unmarshal(b, &s); jerr != nil {
		d := DefaultSettings()
		d.Sanitize()
		return d
	}
	origVer := s.SettingsVersion
	if origVer < 2 {
		s.PowerSaverFps = 60
		s.GeekCompanionEnabled = true
		s.ShowStatusPill = false
		s.ShowSpeechBubble = true
		s.ActiveCats = sanitizeActiveCatPlacements(s.ActiveCats, s.PackID, s.VariantID)
		s.SettingsVersion = 3
		s.Sanitize()
		_ = atomicWriteJSON(ps.SettingsPath, s)
		return s
	}
	if origVer == 2 {
		s.GeekCompanionEnabled = true
		s.ShowStatusPill = false
		s.ShowSpeechBubble = true
		s.ActiveCats = sanitizeActiveCatPlacements(s.ActiveCats, s.PackID, s.VariantID)
		s.SettingsVersion = 3
		s.Sanitize()
		_ = atomicWriteJSON(ps.SettingsPath, s)
		return s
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
	if !hasEmbeddedFile("workshop/index.html") && ps.RepoRoot != "" && ps.RepoRoot != ps.HomeDir {
		if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "workshop"), norm); ok {
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				return b, true
			}
		}
	}
	return nil, false
}

func (ps *PackStore) daheiTemplateFingerprint(packBytes, spriteBytes []byte) string {
	h := sha256.New()
	_, _ = h.Write(packBytes)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(spriteBytes)
	return hex.EncodeToString(h.Sum(nil))
}

func (ps *PackStore) ensureInitialDaheiSeededUnlocked(force bool) {
	packBytes, ok1 := ps.ReadTemplateBytes("dahei", "pack.json")
	spriteBytes, ok2 := ps.ReadTemplateBytes("dahei", "spritesheet.webp")
	if !ok1 || !ok2 {
		return
	}
	wantHash := ps.daheiTemplateFingerprint(packBytes, spriteBytes)

	marker := filepath.Join(ps.HomeDir, ".dahei-seeded")
	dstDir := filepath.Join(ps.PacksDir, "dahei")
	dstJSON := filepath.Join(dstDir, "pack.json")
	dstSprite := filepath.Join(dstDir, "spritesheet.webp")
	if !force {
		if mb, err := os.ReadFile(marker); err == nil {
			if strings.TrimSpace(string(mb)) == wantHash {
				// 本版大黑模板已完成过播种：尊重用户后续主动删除或工坊编辑（若全部猫被删空则 reloadPacksUnlocked 会以 force=true 兜底，亦可通过「恢复默认大黑」还原）
				return
			}
			// 模板指纹升级时：若旧标记已存在且大黑目录本身已被用户主动删去，仅刷新标记不凭空复活
			if _, jerr := os.Stat(dstJSON); jerr != nil {
				_ = atomicWriteFile(marker, []byte(wantHash+"\n"))
				return
			}
		}
	}
	var pack PetPack
	if err := json.Unmarshal(packBytes, &pack); err != nil || len(pack.Variants) == 0 {
		return
	}
	pack.ID, pack.IsTemplate = "dahei", false
	pack.Name = firstNonEmpty(pack.Name, "大黑")
	pack.SlotLabel = firstNonEmpty(pack.SlotLabel, pack.Name)
	if atomicWriteFile(dstSprite, spriteBytes) != nil {
		return
	}
	if thumbBytes, ok := ps.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		_ = atomicWriteFile(filepath.Join(dstDir, "thumbs", "dahei.png"), thumbBytes)
	}
	// 清理历史版本大黑遗留旧图与单帧备份（仅限 packs/dahei 自身，绝不触碰其他猫包）
	_ = os.Remove(filepath.Join(dstDir, "spritesheet.png"))
	_ = os.RemoveAll(filepath.Join(dstDir, "dahei"))
	_ = os.RemoveAll(filepath.Join(dstDir, "poses", "dahei"))
	if atomicWriteJSON(dstJSON, pack.StrippedForDisk()) == nil {
		_ = atomicWriteFile(marker, []byte(wantHash+"\n"))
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
		p.Name = firstNonEmpty(p.Name, pid)
		p.SlotLabel = firstNonEmpty(p.SlotLabel, p.Name)
		p.Type = firstNonEmpty(p.Type, "sprite")
		p.DefaultVariant = firstNonEmpty(p.DefaultVariant, p.Variants[0].ID)
		packDir := filepath.Join(ps.PacksDir, pid)
		for i := range p.Variants {
			v := &p.Variants[i]
			if !v.SingleImage && v.PoseSchema == 0 && len(v.ProvidedPoses) == 0 &&
				v.WalkFrames == 1 && v.JumpFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 {
				if _, statErr := os.Stat(filepath.Join(packDir, "poses", v.ID)); statErr != nil {
					v.SingleImage = true
				}
			}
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
				ID: "dahei", Name: "大黑", Color: "#6e584b", Thumb: "thumbs/dahei.png",
				Asset: "spritesheet.webp", Layout: "codex-v2-8x11", FrameWidth: 192, FrameHeight: 208, Cols: 8, Rows: 11,
				WalkFrames: 8, YarnFrames: 4, GazeDirs: 8, JumpFrames: 4, Asymmetric: true,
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
	for i, p := range ps.packs {
		cp := p
		if len(p.Variants) > 0 {
			cp.Variants = make([]PetVariant, len(p.Variants))
			for j, v := range p.Variants {
				cp.Variants[j] = v.Clone()
			}
		}
		out[i] = cp
	}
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
		if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
			return PetPack{}, PetVariant{}, wsErr
		}
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", err.Error())
	}
	var cell *image.NRGBA
	var domHex string
	if im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		cell = cloneNRGBACell(im)
		domHex = dominantColorHex(cell)
	} else {
		clean, _, _, hexColor, messy := StripSolidBackground(im)
		if messy {
			return PetPack{}, PetVariant{}, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
		}
		cell, err = normalizePoseCell192x208(clean)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		domHex = hexColor
	}
	normPoses, _ := NormalizeAcrossPoses(map[string]*image.NRGBA{"idle_open": cell})
	if aligned := normPoses["idle_open"]; aligned != nil {
		cell = aligned
	}
	sheet := BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": cell})
	pngBytes, err := encodePNGBytes(sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	return ps.ImportSpriteSheet(ImportSpriteRequest{
		PackID: req.PackID, PackName: req.PackName, VariantID: req.VariantID,
		Name: req.Name, VariantName: req.Name, Color: firstNonEmpty(req.Color, domHex), Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 1, FrontJump: true, SingleImage: true,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(pngBytes), Activate: req.Activate,
	})
}

func (ps *PackStore) ImportSpriteSheet(req ImportSpriteRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	imgBytes, ext, err := decodeBase64Payload(firstNonEmpty(req.SpritesheetBase64, req.PNGBase64, req.ImageBase64))
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	if _, err := validateImageDimensionsFromBytes(imgBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}

	rawPackID := strings.TrimSpace(req.PackID)
	packID := rawPackID
	if packID == "__new__" || !IsValidIdentifier(packID) {
		packID = MakeSafeSlug(req.PackName, "custom-pack")
	}
	varName := firstNonEmpty(req.VariantName, req.Name, "新猫咪")
	varID := strings.TrimSpace(req.VariantID)
	if !IsValidIdentifier(varID) {
		varID = MakeSafeSlug(varName, "cat")
	}

	layout := firstNonEmpty(req.Layout, "codex-v2-8x11")
	cols, rows, walkFrames, jumpFrames := req.Cols, req.Rows, req.WalkFrames, req.JumpFrames
	directionalJump, frontJump, singleImage := req.DirectionalJump, req.FrontJump, req.SingleImage
	if layout == "single-image" || (cols == 1 && rows == 1) {
		if im, _, derr := image.Decode(bytes.NewReader(imgBytes)); derr == nil {
			baseCell := toNRGBA(im)
			if normCell, nerr := normalizePoseCell192x208(baseCell); nerr == nil && normCell != nil {
				normPoses, _ := NormalizeAcrossPoses(map[string]*image.NRGBA{"idle_open": normCell})
				if aligned := normPoses["idle_open"]; aligned != nil {
					baseCell = aligned
				}
			}
			sheet := BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": baseCell})
			if sb, serr := encodePNGBytes(sheet); serr == nil {
				imgBytes, ext = sb, ".png"
			}
		}
		layout, cols, rows, walkFrames, frontJump, singleImage = "codex-v2-8x11", 8, 11, 1, true, true
	} else {
		layout = "codex-v2-8x11"
		if cols <= 0 || rows <= 0 {
			cols, rows = 8, 11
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

	packDir := filepath.Join(ps.PacksDir, packID)
	assetRel := varID + "/spritesheet" + ext
	assetDst, ok := ResolveSafeChild(packDir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标资源路径无效")
	}
	if err := atomicWriteFile(assetDst, imgBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	if singleImage {
		if pDir, ok := ResolveSafeChild(packDir, path.Join("poses", varID)); ok {
			_ = os.RemoveAll(pDir)
		}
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
		ID: varID, Name: varName, Color: firstNonEmpty(req.Color, "#3c6117"), Thumb: thumbRel, Asset: assetRel,
		Layout: layout, FrameWidth: fw, FrameHeight: fh, Cols: cols, Rows: rows, Asymmetric: req.Asymmetric,
		WalkFrames: walkFrames, JumpFrames: jumpFrames, DirectionalJump: directionalJump, FrontJump: frontJump, SingleImage: singleImage,
	}
	pjson := filepath.Join(packDir, "pack.json")
	var pack PetPack
	if b, err := os.ReadFile(pjson); err == nil && json.Unmarshal(b, &pack) == nil {
		pack.ID = packID
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == varID {
				oldAsset := pack.Variants[i].Asset
				if !singleImage && !newVar.DirectionalJump && !newVar.FrontJump {
					newVar.DirectionalJump = pack.Variants[i].DirectionalJump
					newVar.FrontJump = pack.Variants[i].FrontJump
				}
				pack.Variants[i], replaced = newVar, true
				if oldAsset != "" && oldAsset != assetRel {
					if oldPath, ok := ResolveSafeChild(packDir, oldAsset); ok && oldPath != assetDst {
						_ = os.Remove(oldPath)
					}
				}
				break
			}
		}
		if !replaced {
			pack.Variants = append(pack.Variants, newVar)
		}
		if pTitle := strings.TrimSpace(req.PackName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name, pack.SlotLabel = pTitle, pTitle
		}
		pack.DefaultVariant = firstNonEmpty(pack.DefaultVariant, varID)
	} else {
		pTitle := firstNonEmpty(req.PackName, "我的猫咪")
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
	next := firstNonEmpty(req.VariantName, req.Name)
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

	title := firstNonEmpty(req.TargetPackName, dstID)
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
			prefix := req.VariantID
			if maxP := maxInt(1, 64-len(suffix)); len(prefix) > maxP {
				prefix = prefix[:maxP]
			}
			if cand := prefix + suffix; !existing[cand] && IsValidIdentifier(cand) {
				nextVarID = cand
				break
			}
		}
	}

	moving := srcPack.Variants[idx].Clone()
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
				ext := firstNonEmpty(path.Ext(strings.ReplaceAll(moving.Thumb, "\\", "/")), ".png")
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
						if atomicWriteFile(dstPose, b) == nil {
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

func (ps *PackStore) RestoreDahei() []PetPack {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.ensureInitialDaheiSeededUnlocked(true)
	return ps.reloadPacksUnlocked()
}

func poseKeyForSheetCell(row, col int) string {
	switch row {
	case 0:
		if col == 0 {
			return "idle_open"
		}
		if col >= 2 && col <= 4 {
			return "idle_blink"
		}
	case 1:
		if col >= 0 && col < 8 {
			return fmt.Sprintf("walk_right_%d", col)
		}
	case 2:
		if col >= 0 && col < 8 {
			return fmt.Sprintf("walk_left_%d", col)
		}
	case 3:
		if col >= 1 && col <= 6 && col != 5 {
			return "wave"
		}
	case 4:
		switch col {
		case 0:
			return "jump_rise"
		case 1:
			return "jump"
		case 2:
			return "jump_apex"
		case 3:
			return "jump_fall"
		case 4:
			return "jump_land"
		case 5, 6, 7:
			return "hold"
		}
	case 5:
		return "tilt"
	case 6:
		return "sleep"
	case 7:
		if col >= 0 && col < 8 {
			return fmt.Sprintf("yarn_%d", col/2)
		}
	case 8:
		return "read"
	case 9:
		switch col {
		case 0, 1:
			return "gaze_up"
		case 2:
			return "gaze_ur"
		case 3, 4, 5:
			return "gaze_right"
		case 6, 7:
			return "gaze_dr"
		}
	case 10:
		switch col {
		case 0, 1:
			return "gaze_down"
		case 2:
			return "gaze_dl"
		case 3, 4, 5:
			return "gaze_left"
		case 6:
			return "gaze_ul"
		case 7:
			return "gaze_up"
		}
	}
	return ""
}

func countNonEmptySheetCells(sheet *image.NRGBA, cols, rows int) int {
	if sheet == nil || cols <= 0 || rows <= 0 {
		return 0
	}
	b := sheet.Bounds()
	cw, ch := maxInt(1, b.Dx()/cols), maxInt(1, b.Dy()/rows)
	nonEmpty := 0
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			rect := image.Rect(b.Min.X+c*cw, b.Min.Y+r*ch, minInt(b.Max.X, b.Min.X+(c+1)*cw), minInt(b.Max.Y, b.Min.Y+(r+1)*ch))
			cnt := 0
			for y := rect.Min.Y; y < rect.Max.Y; y += 2 {
				rowOff := y * sheet.Stride
				for x := rect.Min.X; x < rect.Max.X; x += 2 {
					if sheet.Pix[rowOff+x*4+3] > 20 {
						cnt++
					}
				}
			}
			if cnt >= 20 {
				nonEmpty++
			}
		}
	}
	return nonEmpty
}

func recomputeVariantCapabilitiesFromSheet(v *PetVariant, sheet *image.NRGBA) {
	if v == nil || sheet == nil {
		return
	}
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	probe := &SpriteAtlas{
		Variant:         *v,
		Cols:            cols,
		Rows:            rows,
		CellW:           maxInt(1, sheet.Bounds().Dx()/cols),
		CellH:           maxInt(1, sheet.Bounds().Dy()/rows),
		sheet:           sheet,
		topYRatios:      make([]float64, cols*rows),
		bottomYRatios:   make([]float64, cols*rows),
		footYRatios:     make([]float64, cols*rows),
		footLeftRatios:  make([]float64, cols*rows),
		footRightRatios: make([]float64, cols*rows),
		cellNonEmpty:    make([]bool, cols*rows),
		rowValidCols:    make([][]int, rows),
	}
	// 使用无 Schema 探针按精灵表真实像素重算能力元信息
	probe.Variant.PoseSchema = 0
	probe.Variant.ProvidedPoses = nil
	probe.Variant.SingleImage = false
	probe.computeBounds()

	anyDiffFromIdle := false
	for r := 0; r < rows && !anyDiffFromIdle; r++ {
		for c := 0; c < cols; c++ {
			if (r != 0 || c != 0) && probe.IsCellNonEmpty(r, c) && probe.cellsHaveVisualDiff(r, c, 0, 0) {
				anyDiffFromIdle = true
				break
			}
		}
	}
	if !anyDiffFromIdle && len(v.ProvidedPoses) <= 1 {
		v.SingleImage = true
		v.WalkFrames, v.YarnFrames, v.GazeDirs, v.JumpFrames = 1, 0, 0, 0
		v.Asymmetric = false
		if !v.DirectionalJump {
			v.FrontJump = true
		}
		return
	}
	v.SingleImage = false

	// 步态帧数与左右不对称探测
	walkActive := 0
	if rows >= 2 {
		for c := 0; c < minInt(8, cols); c++ {
			if probe.IsCellNonEmpty(1, c) && (probe.cellsHaveVisualDiff(1, c, 0, 0) || (c > 0 && probe.cellsHaveVisualDiff(1, c, 1, 0))) {
				walkActive++
			}
		}
	}
	if walkActive >= 5 {
		if probe.cellsHaveVisualDiff(1, 4, 1, 0) || probe.cellsHaveVisualDiff(1, 5, 1, 1) {
			v.WalkFrames = 8
		} else {
			v.WalkFrames = 4
		}
	} else if walkActive >= 2 {
		v.WalkFrames = walkActive
	} else {
		v.WalkFrames = 0
	}

	asym := false
	if rows >= 3 && v.WalkFrames >= 2 {
		leftNonEmpty := 0
		for c := 0; c < minInt(8, cols); c++ {
			if probe.IsCellNonEmpty(2, c) && probe.cellsHaveVisualDiff(2, c, 0, 0) {
				leftNonEmpty++
			}
		}
		if leftNonEmpty >= 2 {
			c0R := extractNormalizedSheetCell(sheet, cols, rows, 1, 0, true)
			c0L := extractNormalizedSheetCell(sheet, cols, rows, 2, 0, false)
			diffPx := 0
			for i := 0; i < len(c0R.Pix) && i < len(c0L.Pix); i += 16 {
				if absInt(int(c0R.Pix[i])-int(c0L.Pix[i]))+absInt(int(c0R.Pix[i+3])-int(c0L.Pix[i+3])) > 32 {
					diffPx++
				}
			}
			asym = diffPx > 12
		}
	}
	v.Asymmetric = asym

	// 毛线帧数探测
	yarnActive := 0
	if rows >= 8 {
		for i := 0; i < 4 && i*2 < cols; i++ {
			if probe.IsCellNonEmpty(7, i*2) && probe.cellsHaveVisualDiff(7, i*2, 0, 0) {
				yarnActive++
			}
		}
	}
	if yarnActive >= 2 {
		v.YarnFrames = yarnActive
	} else {
		v.YarnFrames = 0
	}

	// 张望方向数探测
	if rows >= 11 && cols >= 7 && (probe.cellsHaveVisualDiff(9, 0, 9, 4) || probe.cellsHaveVisualDiff(9, 0, 10, 0) || probe.cellsHaveVisualDiff(9, 4, 10, 4)) {
		if probe.cellsHaveVisualDiff(9, 2, 9, 0) && probe.cellsHaveVisualDiff(9, 2, 9, 4) {
			v.GazeDirs = 8
		} else {
			v.GazeDirs = 4
		}
	} else {
		v.GazeDirs = 0
	}

	// 跳跃帧数探测
	jumpParts := 0
	if rows >= 5 && cols >= 5 {
		for _, c := range []int{0, 2, 3, 4} {
			if probe.IsCellNonEmpty(4, c) && probe.cellsHaveVisualDiff(4, c, 0, 0) {
				jumpParts++
			}
		}
	}
	if jumpParts >= 2 && (probe.cellsHaveVisualDiff(4, 0, 4, 1) || probe.cellsHaveVisualDiff(4, 4, 0, 0)) {
		v.JumpFrames = jumpParts
		if !v.DirectionalJump {
			v.FrontJump = false
		}
	} else {
		v.JumpFrames = 0
		if !v.DirectionalJump {
			v.FrontJump = true
		}
	}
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

	v := &pack.Variants[idx]
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	oldAsset := v.Asset

	var imgBytes []byte
	var ext string
	var updatedSheet *image.NRGBA

	if strings.TrimSpace(req.SpritesheetBase64) != "" {
		if imgBytes, ext, err = decodeBase64Payload(req.SpritesheetBase64); err != nil {
			return err
		}
		if _, err := validateImageDimensionsFromBytes(imgBytes); err != nil {
			return err
		}
		im, _, derr := image.Decode(bytes.NewReader(imgBytes))
		if derr != nil {
			return fmt.Errorf("无法解析精灵表图片: %w", derr)
		}
		updatedSheet = toNRGBA(im)
		if countNonEmptySheetCells(updatedSheet, cols, rows) < 1 {
			return errors.New("精灵表至少需保留 1 个非空动作帧")
		}
		if pDir, ok := ResolveSafeChild(dir, path.Join("poses", v.ID)); ok {
			_ = os.RemoveAll(pDir)
		}
		v.PoseSchema = 0
		v.ProvidedPoses = nil
	} else {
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
		if req.Row < 0 || req.Row >= rows || req.Col < 0 || req.Col >= cols {
			return errors.New("目标帧坐标越界")
		}
		action := strings.ToLower(strings.TrimSpace(req.Action))
		if action == "clear" && req.Row == 0 && req.Col == 0 {
			return errors.New("不能清空基础端坐帧 (0,0)，请使用单帧替换")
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

		var replacedNormCell *image.NRGBA
		switch action {
		case "clear":
			clearCell()
			if countNonEmptySheetCells(updated, cols, rows) < 1 {
				return errors.New("至少需保留 1 个非空动作帧，不能清空最后一个非空格")
			}
		case "replace":
			repIm, err := decodeNRGBAFromBase64(firstNonEmpty(req.PNGBase64, req.ImageDataURL))
			if err != nil {
				return err
			}
			normCell, err := normalizePoseCell192x208(repIm)
			if err != nil {
				return err
			}
			if countCellOpaquePixels(normCell) < 20 {
				return errors.New("替换帧不能为全透明空白图片")
			}
			replacedNormCell = normCell
			clearCell()
			xdraw.CatmullRom.Scale(updated, cellRect, normCell, normCell.Bounds(), xdraw.Over, nil)
		default:
			return errors.New("不支持的单帧操作")
		}

		if imgBytes, err = encodePNGBytes(updated); err != nil {
			return err
		}
		ext = ".png"
		updatedSheet = updated

		// 同步 poses/<varID>/ 单帧备份与 ProvidedPoses 清单
		mappedKey := poseKeyForSheetCell(req.Row, req.Col)
		if mappedKey != "" {
			posesDir, okDir := ResolveSafeChild(dir, path.Join("poses", v.ID))
			hasPosesDir := false
			if okDir {
				if st, serr := os.Stat(posesDir); serr == nil && st.IsDir() {
					hasPosesDir = true
				}
			}
			if action == "clear" {
				// 仅当该动作关联的主格均已为空时，同步移除单帧备份与 ProvidedPoses 键
				keyStillHasOpaque := false
				for r := 0; r < rows && !keyStillHasOpaque; r++ {
					for c := 0; c < cols; c++ {
						if poseKeyForSheetCell(r, c) == mappedKey {
							sub := extractNormalizedSheetCell(updated, cols, rows, r, c, false)
							if countCellOpaquePixels(sub) >= 20 {
								keyStillHasOpaque = true
								break
							}
						}
					}
				}
				if !keyStillHasOpaque {
					if hasPosesDir {
						_ = os.Remove(filepath.Join(posesDir, mappedKey+".png"))
						if mappedKey == "jump" {
							_ = os.Remove(filepath.Join(posesDir, "jump_hop.png"))
						}
					}
					if len(v.ProvidedPoses) > 0 {
						kept := make([]string, 0, len(v.ProvidedPoses))
						for _, pk := range v.ProvidedPoses {
							ck := CanonicalPoseKey(pk)
							if ck != mappedKey && !(mappedKey == "jump" && ck == "jump_hop") {
								kept = append(kept, ck)
							}
						}
						v.ProvidedPoses = kept
					}
				}
			} else if action == "replace" && replacedNormCell != nil {
				if hasPosesDir {
					if poseDst, okP := ResolveSafeChild(dir, path.Join("poses", v.ID, mappedKey+".png")); okP {
						if pb, perr := encodePNGBytes(replacedNormCell); perr == nil {
							_ = atomicWriteFile(poseDst, pb)
						}
					}
				}
				if v.PoseSchema >= 2 || len(v.ProvidedPoses) > 0 {
					foundKey := false
					for _, pk := range v.ProvidedPoses {
						if CanonicalPoseKey(pk) == mappedKey {
							foundKey = true
							break
						}
					}
					if !foundKey {
						v.ProvidedPoses = append(v.ProvidedPoses, mappedKey)
						sort.Strings(v.ProvidedPoses)
					}
				}
			}
		}
	}

	assetRel := v.ID + "/spritesheet" + ext
	dst, ok := ResolveSafeChild(dir, assetRel)
	if !ok {
		return errors.New("资源路径越界")
	}
	if err := atomicWriteFile(dst, imgBytes); err != nil {
		return err
	}
	if oldAsset != "" && oldAsset != assetRel {
		if oldPath, ok := ResolveSafeChild(dir, oldAsset); ok && oldPath != dst {
			_ = os.Remove(oldPath)
		}
	}
	v.Asset = assetRel
	recomputeVariantCapabilitiesFromSheet(v, updatedSheet)

	if req.ThumbBase64 != "" {
		if tb, text, terr := decodeBase64Payload(req.ThumbBase64); terr == nil {
			tRel := "thumbs/" + v.ID + text
			if td, ok := ResolveSafeChild(dir, tRel); ok {
				_ = atomicWriteFile(td, tb)
				v.Thumb = tRel
			}
		}
	} else if req.Row == 0 && req.Col == 0 {
		if tb, terr := generateSquareThumbPNG(imgBytes, cols, rows); terr == nil {
			tRel := "thumbs/" + v.ID + ".png"
			if td, ok := ResolveSafeChild(dir, tRel); ok {
				_ = atomicWriteFile(td, tb)
				v.Thumb = tRel
			}
		}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return err
	}
	ps.reloadPacksUnlocked()
	return nil
}
