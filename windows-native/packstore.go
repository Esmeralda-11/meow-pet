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
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var validIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type PackStore struct {
	mu           sync.Mutex
	HomeDir      string
	PacksDir     string
	SettingsPath string
	RepoRoot     string
	ToolsDir     string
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
	ps.ToolsDir = detectToolsDir(home, ps.RepoRoot)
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
	rtPath := filepath.Join(homeDir, "runtime.json")
	if b, err := os.ReadFile(rtPath); err == nil {
		var obj struct {
			RepoRoot string `json:"repoRoot"`
		}
		if json.Unmarshal(b, &obj) == nil && obj.RepoRoot != "" {
			if _, err := os.Stat(filepath.Join(obj.RepoRoot, "workshop", "index.html")); err == nil {
				return obj.RepoRoot
			}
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
	return homeDir
}

func detectToolsDir(homeDir, repoRoot string) string {
	var cands []string
	cands = append(cands, filepath.Join(homeDir, "tools"))
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "tools"))
	}
	cands = append(cands, filepath.Join(repoRoot, "tools"))
	for _, c := range cands {
		if _, err := os.Stat(filepath.Join(c, "cartoon_pipeline.py")); err == nil {
			return c
		}
	}
	return filepath.Join(repoRoot, "tools")
}

func IsValidIdentifier(id string) bool {
	return validIDRe.MatchString(id)
}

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
	if out == "" || out == "dahei" {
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
	norm := strings.ReplaceAll(cleaned, "\\", "/")
	parts := strings.Split(norm, "/")
	var safeParts []string
	for _, p := range parts {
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
	elems := append([]string{absBase}, safeParts...)
	absTarget, err := filepath.Abs(filepath.Join(elems...))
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
	// Windows 上 os.Rename 若目标已存在某些旧文件系统会报错，先尝试 Rename 失败则移除再重命名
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
	b = append(b, '\n')
	return atomicWriteFile(dst, b)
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
	norm := strings.ReplaceAll(cleaned, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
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
	// 1. 用户目录模板
	if p, ok := ResolveSafeChild(filepath.Join(ps.HomeDir, "templates", packID), rel); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	// 2. 仓库目录模板
	if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "assets", "templates", packID), rel); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	// 3. 嵌入式内置模板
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
	if p, ok := ResolveSafeChild(filepath.Join(ps.HomeDir, "workshop"), norm); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "workshop"), norm); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	return readEmbeddedFile("workshop/" + norm)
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
	pack.ID = "dahei"
	pack.IsTemplate = false
	if pack.Name == "" {
		pack.Name = "大黑"
	}
	if pack.SlotLabel == "" {
		pack.SlotLabel = pack.Name
	}
	if err := atomicWriteFile(filepath.Join(dstDir, "spritesheet.webp"), spriteBytes); err != nil {
		return
	}
	if thumbBytes, ok := ps.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		_ = atomicWriteFile(filepath.Join(dstDir, "thumbs", "dahei.png"), thumbBytes)
	}
	if err := atomicWriteJSON(dstJSON, pack.StrippedForDisk()); err == nil {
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
		if !ent.IsDir() {
			continue
		}
		pid := ent.Name()
		if !IsValidIdentifier(pid) {
			continue
		}
		pjson := filepath.Join(ps.PacksDir, pid, "pack.json")
		b, err := os.ReadFile(pjson)
		if err != nil {
			continue
		}
		var p PetPack
		if err := json.Unmarshal(b, &p); err != nil || len(p.Variants) == 0 {
			continue
		}
		p.ID = pid
		p.IsTemplate = false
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
				Asset: "spritesheet.webp", Layout: "codex-v2-8x11",
				FrameWidth: 192, FrameHeight: 208, Cols: 8, Rows: 11, Asymmetric: true,
			}},
		}.EnrichedForAPI())
	}
	sort.Slice(loaded, func(i, j int) bool {
		ai := loaded[i].ID == "dahei"
		aj := loaded[j].ID == "dahei"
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
			chosenPack = p
			found = true
			break
		}
	}
	if !found && len(packs) > 0 {
		chosenPack = packs[0]
		found = true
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
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(s)
		if err != nil {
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

func generateSquareThumbPNG(srcBytes []byte, cols, rows int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	cellW := b.Dx() / cols
	cellH := b.Dy() / rows
	if cellW < 1 {
		cellW = b.Dx()
	}
	if cellH < 1 {
		cellH = b.Dy()
	}
	srcRect := image.Rect(b.Min.X, b.Min.Y, b.Min.X+cellW, b.Min.Y+cellH)
	dst := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	scale := math.Min(116.0/float64(cellW), 116.0/float64(cellH))
	tw := int(math.Max(1, math.Round(float64(cellW)*scale)))
	th := int(math.Max(1, math.Round(float64(cellH)*scale)))
	ox := (128 - tw) / 2
	oy := (128 - th) / 2
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+tw, oy+th), img, srcRect, xdraw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (ps *PackStore) ImportSprite(req ImportSpriteRequest) (PetPack, PetVariant, error) {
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

	packID := strings.TrimSpace(req.PackID)
	if !IsValidIdentifier(packID) {
		packID = MakeSafeSlug(req.PackName, "my-cats")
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
		layout = "compact-4x3"
	}
	cols, rows := req.Cols, req.Rows
	if cols <= 0 || rows <= 0 {
		switch layout {
		case "codex-v2-8x11":
			cols, rows = 8, 11
		case "single-image":
			cols, rows = 1, 1
		default:
			cols, rows = 4, 3
		}
	}
	fw, fh := req.FrameWidth, req.FrameHeight
	if fw <= 0 {
		fw = 192
	}
	if fh <= 0 {
		fh = 208
	}
	colHex := strings.TrimSpace(req.Color)
	if colHex == "" {
		colHex = "#0d7a4f"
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
				pack.Variants[i] = newVar
				replaced = true
				break
			}
		}
		if !replaced {
			pack.Variants = append(pack.Variants, newVar)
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
			ID: packID, Name: pTitle, SlotLabel: pTitle, Type: "sprite",
			DefaultVariant: varID, Variants: []PetVariant{newVar},
		}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	return pack.EnrichedForAPI(), newVar, nil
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
				pack.Variants[i].Name = next
				found = true
				break
			}
		}
		if !found {
			return errors.New("未找到待改名角色")
		}
	} else {
		pack.Name = next
		pack.SlotLabel = next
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

	srcDir := filepath.Join(ps.PacksDir, req.PackID)
	dstDir := filepath.Join(ps.PacksDir, dstID)
	srcJSON := filepath.Join(srcDir, "pack.json")
	dstJSON := filepath.Join(dstDir, "pack.json")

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
			prefixMax := 64 - len(suffix)
			if prefixMax < 1 {
				prefixMax = 1
			}
			prefix := req.VariantID
			if len(prefix) > prefixMax {
				prefix = prefix[:prefixMax]
			}
			cand := prefix + suffix
			if !existing[cand] && IsValidIdentifier(cand) {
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
	var srcAssetToDel, srcThumbToDel string
	var normThumbRel string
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
			copiedDst = append(copiedDst, dstAsset)
			srcAssetToDel = srcAsset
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
					copiedDst = append(copiedDst, dstThumb)
					srcThumbToDel = srcThumb
					normThumbRel = cand
				}
			}
		}
	}

	moving.ID = nextVarID
	moving.Asset = normAssetRel
	moving.Thumb = normThumbRel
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
	}

	ps.reloadPacksUnlocked()
	return MoveResult{FromPackID: req.PackID, FromVariantID: req.VariantID, ToPackID: dstID, ToVariantID: nextVarID}, nil
}

func containsVariant(list []PetVariant, id string) bool {
	if id == "" {
		return false
	}
	for _, v := range list {
		if v.ID == id {
			return true
		}
	}
	return false
}

func (ps *PackStore) DeletePack(req PackManageRequest) error {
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

func (ps *PackStore) EditFrame(req EditFrameRequest) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) || !IsValidIdentifier(req.VariantID) {
		return errors.New("分组或角色标识无效")
	}
	imgBytes, ext, err := decodeBase64Payload(req.SpritesheetBase64)
	if err != nil {
		return err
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

// Pure-Go corner-flood chroma cutout (zero Python dependency for instant basic cutout!)
func SmartCornerCutout(rawB64 string) ([]byte, error) {
	imgBytes, _, err := decodeBase64Payload(rawB64)
	if err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.Draw(out, out.Bounds(), src, b.Min, xdraw.Src)

	// 若图像四周已有明显透明像素，直接原样输出 PNG
	corners := [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}}
	transparentCorners := 0
	var bgR, bgG, bgB int
	opaqueCorners := 0
	for _, c := range corners {
		p := out.NRGBAAt(c[0], c[1])
		if p.A < 32 {
			transparentCorners++
		} else {
			bgR += int(p.R)
			bgG += int(p.G)
			bgB += int(p.B)
			opaqueCorners++
		}
	}
	if transparentCorners < 3 && opaqueCorners > 0 {
		tr := uint8(bgR / opaqueCorners)
		tg := uint8(bgG / opaqueCorners)
		tb := uint8(bgB / opaqueCorners)
		visited := make([]bool, w*h)
		queue := make([]int, 0, w*2+h*2)
		isBg := func(x, y int) bool {
			p := out.NRGBAAt(x, y)
			if p.A < 32 {
				return true
			}
			dr := int(p.R) - int(tr)
			dg := int(p.G) - int(tg)
			db := int(p.B) - int(tb)
			return dr*dr+dg*dg+db*db <= 38*38
		}
		push := func(x, y int) {
			idx := y*w + x
			if !visited[idx] && isBg(x, y) {
				visited[idx] = true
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
			out.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 0})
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
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func findPythonExe() string {
	cands := []string{"python3", "python", "py"}
	if runtime.GOOS == "windows" {
		cands = []string{"python", "py", "python3"}
	}
	for _, c := range cands {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

func (ps *PackStore) RunPythonTool(scriptName string, extraArgs []string, payload []byte, timeout time.Duration) ([]byte, error) {
	scriptPath := filepath.Join(ps.ToolsDir, scriptName)
	if _, err := os.Stat(scriptPath); err != nil {
		return nil, fmt.Errorf("未找到本地辅助脚本 %s（纯养猫与导入精灵图无需此组件）", scriptName)
	}
	py := findPythonExe()
	if py == "" {
		return nil, errors.New("当前电脑未安装 Python 3（此功能需要 Python 3 + Pillow，纯桌面养猫与直接导入精灵图不受影响）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := append([]string{scriptPath}, extraArgs...)
	cmd := exec.CommandContext(ctx, py, args...)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = append(os.Environ(),
		"MEOW_PET_HOME="+ps.HomeDir,
		"MEOW_PET_REPO_ROOT="+ps.RepoRoot,
		"PYTHONIOENCODING=utf-8",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if stdout.Len() > 0 {
		trimmed := bytes.TrimSpace(stdout.Bytes())
		if len(trimmed) > 0 && trimmed[0] == '{' {
			return trimmed, nil
		}
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("照片处理工具执行失败：%s", msg)
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}
