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
	Status    int
	Code, Msg string
}

func (e *WorkshopHTTPStatusError) Error() string { return e.Msg }

func newWorkshopErr(status int, code, msg string) *WorkshopHTTPStatusError {
	return &WorkshopHTTPStatusError{Status: status, Code: code, Msg: msg}
}

const messyPhotoGuidance = "检测到这是一张实拍生活照，背景较复杂。请先把照片和上方指令发给豆包/Gemini 等 AI 变成 Q 萌全身立绘，再粘贴回来，效果好 100 倍！"

type PackStore struct {
	mu                              sync.Mutex
	HomeDir, PacksDir, SettingsPath string
	RepoRoot                        string
	packs                           []PetPack
}

func NewPackStore() *PackStore {
	home := trimStr(os.Getenv("MEOW_PET_HOME"))
	if home == "" {
		uh, err := os.UserHomeDir()
		if err != nil {
			uh = "."
		}
		home = filepath.Join(uh, ".meow-pet")
	}
	home, _ = filepath.Abs(home)
	ps := &PackStore{
		HomeDir: home, PacksDir: filepath.Join(home, "packs"),
		SettingsPath: filepath.Join(home, "settings.json"), RepoRoot: detectRepoRoot(home),
	}
	_ = os.MkdirAll(ps.PacksDir, 0o755)
	ps.ReloadPacks()
	return ps
}

func detectRepoRoot(homeDir string) string {
	if explicit := trimStr(os.Getenv("MEOW_PET_REPO_ROOT")); explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
	}
	var cands []string
	if cwd, err := os.Getwd(); err == nil {
		cands = append(cands, cwd, filepath.Dir(cwd))
	}
	if exe, err := os.Executable(); err == nil {
		for dir, i := filepath.Dir(exe), 0; i < 4; i++ {
			cands, dir = append(cands, dir), filepath.Dir(dir)
		}
	}
	for _, c := range cands {
		if fileExistsRegular(filepath.Join(c, "assets", "templates", "dahei", "pack.json")) {
			return c
		}
	}
	return homeDir
}

func IsValidIdentifier(id string) bool { return validIDRe.MatchString(id) }

func MakeSafeSlug(raw, fallback string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(trimStr(raw)) {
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
		var rnd [3]byte
		_, _ = rand.Read(rnd[:])
		out = fmt.Sprintf("%s-%s", firstNonEmpty(fallback, "cat"), hex.EncodeToString(rnd[:]))
	}
	return out[:minInt(len(out), 32)]
}

func resolvePackAndVarSlug(rawPackID, packName, emptyDefaultPack, rawVarID, varName string) (string, string) {
	pid := trimStr(rawPackID)
	if pid == "" && trimStr(packName) == "" && emptyDefaultPack != "" {
		pid = emptyDefaultPack
	} else if pid == "__new__" || !IsValidIdentifier(pid) {
		pid = MakeSafeSlug(packName, "custom-pack")
	}
	vid := trimStr(rawVarID)
	if !IsValidIdentifier(vid) {
		vid = MakeSafeSlug(varName, "cat")
	}
	return pid, vid
}

func isSafeRelSubpath(rel string) bool {
	cleaned := trimStr(rel)
	if cleaned == "" || strings.ContainsRune(cleaned, 0) || cleaned[0] == '/' || cleaned[0] == '\\' {
		return false
	}
	hasPart := false
	for _, seg := range strings.Split(strings.ReplaceAll(cleaned, "\\", "/"), "/") {
		if seg == "." || seg == ".." {
			return false
		}
		hasPart = hasPart || seg != ""
	}
	return hasPart
}

func ResolveSafeChild(baseDir, relPath string) (string, bool) {
	if !isSafeRelSubpath(relPath) {
		return "", false
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, filepath.FromSlash(strings.ReplaceAll(trimStr(relPath), "\\", "/"))))
	if err != nil {
		return "", false
	}
	if absTarget != absBase && !strings.HasPrefix(strings.ToLower(absTarget), strings.ToLower(absBase+string(filepath.Separator))) {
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
	if os.Rename(tmp, dst) != nil {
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

func readPackJSON(pjson string) (PetPack, bool) {
	var pack PetPack
	b, err := os.ReadFile(pjson)
	return pack, err == nil && json.Unmarshal(b, &pack) == nil
}

func writeOrRemovePackDir(dir string, pack PetPack) error {
	if len(pack.Variants) == 0 {
		_ = os.RemoveAll(dir)
		return nil
	}
	if !containsVariant(pack.Variants, pack.DefaultVariant) {
		pack.DefaultVariant = pack.Variants[0].ID
	}
	return atomicWriteJSON(filepath.Join(dir, "pack.json"), pack.StrippedForDisk())
}

func (ps *PackStore) LoadSettings() PetSettings {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	def := DefaultPetSettings()
	def.Sanitize()
	b, err := os.ReadFile(ps.SettingsPath)
	var rawKeys map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &rawKeys) != nil {
		return def
	}
	var disk struct {
		PetSettings
		LegacyPackID    string `json:"packId,omitempty"`
		LegacyVariantID string `json:"variantId,omitempty"`
	}
	disk.PetSettings = DefaultPetSettings()
	disk.SettingsVersion, disk.ActiveCats = 0, nil
	if json.Unmarshal(b, &disk) != nil {
		return def
	}
	s, origVer := disk.PetSettings, disk.SettingsVersion
	legPack, legVar := trimStr(disk.LegacyPackID), trimStr(disk.LegacyVariantID)
	_, hasPackKey := rawKeys["packId"]
	_, hasVarKey := rawKeys["variantId"]
	if origVer < 2 {
		s.PowerSaverFps = 60
	}
	if origVer <= 2 {
		s.GeekCompanionEnabled, s.ShowStatusPill, s.ShowSpeechBubble = true, false, true
	}
	if len(s.ActiveCats) > 0 && legPack != "" && legVar != "" {
		hasPrim := false
		for _, ac := range s.ActiveCats {
			hasPrim = hasPrim || ac.Primary
		}
		if !hasPrim {
			for i := range s.ActiveCats {
				if trimStr(s.ActiveCats[i].PackID) == legPack && trimStr(s.ActiveCats[i].VariantID) == legVar {
					s.ActiveCats[i].Primary = true
					break
				}
			}
		}
	}
	s.ActiveCats = sanitizeActiveCatPlacements(s.ActiveCats, legPack, legVar)
	s.SettingsVersion = 4
	s.Sanitize()
	if origVer < 4 || hasPackKey || hasVarKey || legPack != "" || legVar != "" {
		_ = atomicWriteJSON(ps.SettingsPath, s)
	}
	return s
}

func (ps *PackStore) SaveSettings(s PetSettings) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	s.Sanitize()
	return atomicWriteJSON(ps.SettingsPath, s)
}

func (ps *PackStore) ReadTemplateBytes(packID, rel string) ([]byte, bool) {
	if !IsValidIdentifier(packID) || !isSafeRelSubpath(rel) {
		return nil, false
	}
	for _, base := range []string{filepath.Join(ps.HomeDir, "templates", packID), filepath.Join(ps.RepoRoot, "assets", "templates", packID)} {
		if p, ok := ResolveSafeChild(base, rel); ok {
			if b, err := os.ReadFile(p); err == nil {
				return b, true
			}
		}
	}
	return readEmbeddedFile("templates/" + packID + "/" + strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, "\\", "/")), "/"))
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
	readRepo := func() ([]byte, bool) {
		if p, ok := ResolveSafeChild(filepath.Join(ps.RepoRoot, "workshop"), norm); ok {
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				return b, true
			}
		}
		return nil, false
	}
	if trimStr(os.Getenv("MEOW_DEV_WORKSHOP")) == "1" {
		if b, ok := readRepo(); ok {
			return b, true
		}
	}
	if b, ok := readEmbeddedFile("workshop/" + norm); ok {
		return b, true
	}
	if !hasEmbeddedFile("workshop/index.html") && ps.RepoRoot != "" && ps.RepoRoot != ps.HomeDir {
		return readRepo()
	}
	return nil, false
}

func (ps *PackStore) ensureInitialDaheiSeededUnlocked(force bool) {
	packBytes, ok1 := ps.ReadTemplateBytes("dahei", "pack.json")
	spriteBytes, ok2 := ps.ReadTemplateBytes("dahei", "spritesheet.webp")
	if !ok1 || !ok2 {
		return
	}
	h := sha256.New()
	_, _ = h.Write(packBytes)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(spriteBytes)
	wantHash := hex.EncodeToString(h.Sum(nil))

	marker := filepath.Join(ps.HomeDir, ".dahei-seeded")
	dstDir := filepath.Join(ps.PacksDir, "dahei")
	dstJSON := filepath.Join(dstDir, "pack.json")
	if !force {
		if mb, err := os.ReadFile(marker); err == nil {
			if trimStr(string(mb)) == wantHash {
				return
			}
			if _, jerr := os.Stat(dstJSON); jerr != nil {
				_ = atomicWriteFile(marker, []byte(wantHash+"\n"))
				return
			}
		}
	}
	var pack PetPack
	if json.Unmarshal(packBytes, &pack) != nil || len(pack.Variants) == 0 {
		return
	}
	pack.ID, pack.IsTemplate, pack.Name = "dahei", false, firstNonEmpty(pack.Name, "大黑")
	if atomicWriteFile(filepath.Join(dstDir, "spritesheet.webp"), spriteBytes) != nil {
		return
	}
	if tb, ok := ps.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		_ = atomicWriteFile(filepath.Join(dstDir, "thumbs", "dahei.png"), tb)
	}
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
		pid := ent.Name()
		if !ent.IsDir() || !IsValidIdentifier(pid) {
			continue
		}
		packDir := filepath.Join(ps.PacksDir, pid)
		p, ok := readPackJSON(filepath.Join(packDir, "pack.json"))
		if !ok || len(p.Variants) == 0 {
			continue
		}
		p.ID, p.IsTemplate = pid, false
		p.Name, p.Type, p.DefaultVariant = firstNonEmpty(p.Name, pid), firstNonEmpty(p.Type, "sprite"), firstNonEmpty(p.DefaultVariant, p.Variants[0].ID)
		for i := range p.Variants {
			v := &p.Variants[i]
			if !v.SingleImage && v.PoseSchema == 0 && len(v.ProvidedPoses) == 0 &&
				v.WalkFrames == 1 && v.JumpFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 &&
				!dirExists(filepath.Join(packDir, "poses", v.ID)) {
				v.SingleImage = true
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
			ID: "dahei", Name: "大黑", Type: "sprite", IsTemplate: true, DefaultVariant: "dahei",
			Variants: []PetVariant{{
				ID: "dahei", Name: "大黑", Color: "#6e584b", Thumb: "thumbs/dahei.png",
				Asset: "spritesheet.webp", Layout: "codex-v2-8x11", FrameWidth: 192, FrameHeight: 208, Cols: 8, Rows: 11,
				WalkFrames: 8, YarnFrames: 4, GazeDirs: 8, JumpFrames: 4, Asymmetric: true,
			}},
		}.EnrichedForAPI())
	}
	sort.Slice(loaded, func(i, j int) bool {
		if (loaded[i].ID == "dahei") != (loaded[j].ID == "dahei") {
			return loaded[i].ID != "dahei"
		}
		return loaded[i].ID < loaded[j].ID
	})
	ps.packs = loaded
	return ps.copyPacksUnlocked()
}

func (ps *PackStore) copyPacksUnlocked() []PetPack {
	out := make([]PetPack, len(ps.packs))
	for i, p := range ps.packs {
		out[i] = p
		out[i].Variants = make([]PetVariant, len(p.Variants))
		for j, v := range p.Variants {
			out[i].Variants[j] = v.Clone()
		}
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
	if len(packs) == 0 {
		return PetPack{}, PetVariant{}, nil
	}
	chosenPack := packs[0]
	for _, p := range packs {
		if p.ID == packID {
			chosenPack = p
			break
		}
	}
	if len(chosenPack.Variants) == 0 {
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
	cw, ch := maxInt(1, b.Dx()/maxInt(1, cols)), maxInt(1, b.Dy()/maxInt(1, rows))
	dst := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	sc := math.Min(116.0/float64(cw), 116.0/float64(ch))
	tw, th := maxInt(1, int(math.Round(float64(cw)*sc))), maxInt(1, int(math.Round(float64(ch)*sc)))
	ox, oy := (128-tw)/2, (128-th)/2
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+tw, oy+th), img, image.Rect(b.Min.X, b.Min.Y, b.Min.X+cw, b.Min.Y+ch), xdraw.Over, nil)
	return encodePNGBytes(dst)
}

func writeVariantThumb(packDir, varID, thumbBase64 string, sheetBytes []byte, cols, rows int) string {
	if thumbBase64 != "" {
		if tb, ext, err := decodeBase64Payload(thumbBase64); err == nil {
			rel := "thumbs/" + varID + ext
			if td, ok := ResolveSafeChild(packDir, rel); ok && atomicWriteFile(td, tb) == nil {
				return rel
			}
		}
	}
	if tb, err := generateSquareThumbPNG(sheetBytes, cols, rows); err == nil {
		rel := "thumbs/" + varID + ".png"
		if td, ok := ResolveSafeChild(packDir, rel); ok {
			_ = atomicWriteFile(td, tb)
		}
		return rel
	}
	return ""
}

func (ps *PackStore) saveUpsertedVariantUnlocked(packID, rawPackID, packName string, newVar PetVariant, keepOldJump bool) (PetPack, PetVariant, error) {
	packDir := filepath.Join(ps.PacksDir, packID)
	pjson := filepath.Join(packDir, "pack.json")
	assetDst, _ := ResolveSafeChild(packDir, newVar.Asset)
	var pack PetPack
	if existing, ok := readPackJSON(pjson); ok {
		pack, pack.ID = existing, packID
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == newVar.ID {
				oldAsset := pack.Variants[i].Asset
				if keepOldJump && !newVar.SingleImage && !newVar.DirectionalJump && !newVar.FrontJump {
					newVar.DirectionalJump, newVar.FrontJump = pack.Variants[i].DirectionalJump, pack.Variants[i].FrontJump
				}
				pack.Variants[i], replaced = newVar, true
				if oldAsset != "" && oldAsset != newVar.Asset {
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
		if pTitle := trimStr(packName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name = pTitle
		}
		pack.DefaultVariant = firstNonEmpty(pack.DefaultVariant, newVar.ID)
	} else {
		pack = PetPack{ID: packID, Name: firstNonEmpty(packName, "我的猫咪"), Type: "sprite", DefaultVariant: newVar.ID, Variants: []PetVariant{newVar}}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	enriched := pack.EnrichedForAPI()
	outVar := newVar
	for _, v := range enriched.Variants {
		if v.ID == newVar.ID {
			outVar = v
			break
		}
	}
	return enriched, outVar, nil
}

func prepareSingleCatIdleCell(im *image.NRGBA, skipStripIfStdAlpha bool) (aligned *image.NRGBA, hadAlpha, stripped bool, domHex string, scale float64, err error) {
	var cell *image.NRGBA
	if skipStripIfStdAlpha && im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		cell, hadAlpha, domHex = cloneNRGBACell(im), true, dominantColorHex(im)
	} else {
		var clean *image.NRGBA
		var messy bool
		clean, hadAlpha, stripped, domHex, messy = StripSolidBackground(im)
		if messy {
			return nil, false, false, "", 0, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
		}
		if cell, err = normalizePoseCell192x208(clean); err != nil {
			return nil, false, false, "", 0, err
		}
	}
	normPoses, scales := NormalizeAcrossPoses(map[string]*image.NRGBA{"idle_open": cell})
	if aligned = normPoses["idle_open"]; aligned == nil {
		aligned = cell
	}
	return aligned, hadAlpha, stripped, domHex, math.Round(scales["idle_open"]*10000.0) / 10000.0, nil
}

func (ps *PackStore) ImportSingleCat(req ImportSingleCatRequest) (PetPack, PetVariant, error) {
	im, err := decodeNRGBAFromBase64(req.ImageBase64)
	if err != nil {
		if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
			return PetPack{}, PetVariant{}, wsErr
		}
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", err.Error())
	}
	cell, _, _, domHex, _, err := prepareSingleCatIdleCell(im, true)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	pngBytes, err := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": cell}))
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	return ps.ImportSpriteSheet(ImportSpriteRequest{
		PackID: req.PackID, PackName: req.PackName, VariantID: req.VariantID,
		Name: req.Name, VariantName: req.Name, Color: firstNonEmpty(req.Color, domHex),
		Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: 8, Rows: 11, WalkFrames: 1, FrontJump: true, SingleImage: true,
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
	varName := firstNonEmpty(req.VariantName, req.Name, "新猫咪")
	rawPackID := trimStr(req.PackID)
	packID, varID := resolvePackAndVarSlug(rawPackID, req.PackName, "", req.VariantID, varName)

	cols, rows, walkFrames, jumpFrames := req.Cols, req.Rows, req.WalkFrames, req.JumpFrames
	directionalJump, frontJump, singleImage := req.DirectionalJump, req.FrontJump, req.SingleImage
	if firstNonEmpty(req.Layout, "codex-v2-8x11") == "single-image" || (cols == 1 && rows == 1) {
		if im, _, derr := image.Decode(bytes.NewReader(imgBytes)); derr == nil {
			baseCell := toNRGBA(im)
			if aligned, _, _, _, _, nerr := prepareSingleCatIdleCell(baseCell, true); nerr == nil && aligned != nil {
				baseCell = aligned
			}
			if sb, serr := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": baseCell})); serr == nil {
				imgBytes, ext = sb, ".png"
			}
		}
		cols, rows, walkFrames, frontJump, singleImage = 8, 11, 1, true, true
	} else if cols <= 0 || rows <= 0 {
		cols, rows = 8, 11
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
	newVar := PetVariant{
		ID: varID, Name: varName, Color: firstNonEmpty(req.Color, "#3c6117"),
		Thumb: writeVariantThumb(packDir, varID, req.ThumbBase64, imgBytes, cols, rows), Asset: assetRel,
		Layout: "codex-v2-8x11", FrameWidth: fw, FrameHeight: fh, Cols: cols, Rows: rows, Asymmetric: req.Asymmetric,
		WalkFrames: walkFrames, JumpFrames: jumpFrames, DirectionalJump: directionalJump, FrontJump: frontJump, SingleImage: singleImage,
	}
	return ps.saveUpsertedVariantUnlocked(packID, rawPackID, req.PackName, newVar, true)
}

func (ps *PackStore) RenamePack(req PackManageRequest) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) {
		return errors.New("分组标识无效")
	}
	pjson := filepath.Join(ps.PacksDir, req.PackID, "pack.json")
	pack, ok := readPackJSON(pjson)
	if !ok {
		return errors.New("猫包不存在或清单格式无效")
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
		pack.Name = next
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return err
	}
	ps.reloadPacksUnlocked()
	return nil
}

func removeVariantFiles(packDir, varID string, v PetVariant, emptyParentOnly bool) {
	if a, ok := ResolveSafeChild(packDir, v.Asset); ok {
		parent := filepath.Dir(a)
		inSub := parent != packDir && strings.HasPrefix(strings.ToLower(parent), strings.ToLower(packDir+string(filepath.Separator)))
		if !emptyParentOnly && inSub {
			_ = os.RemoveAll(parent)
		} else {
			_ = os.Remove(a)
			if inSub {
				if ents, err := os.ReadDir(parent); err == nil && len(ents) == 0 {
					_ = os.Remove(parent)
				}
			}
		}
	}
	if v.Thumb != "" {
		if t, ok := ResolveSafeChild(packDir, v.Thumb); ok {
			_ = os.Remove(t)
		}
	}
	if pDir, ok := ResolveSafeChild(packDir, path.Join("poses", varID)); ok {
		_ = os.RemoveAll(pDir)
	}
}

func (ps *PackStore) MoveVariant(req PackManageRequest) (MoveResult, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if !IsValidIdentifier(req.PackID) || !IsValidIdentifier(req.VariantID) {
		return MoveResult{}, errors.New("源分组或角色标识无效")
	}
	dstID := trimStr(req.TargetPackID)
	if dstID == "" {
		dstID = MakeSafeSlug(req.TargetPackName, "group")
	}
	if !IsValidIdentifier(dstID) {
		return MoveResult{}, errors.New("目标分组标识无效")
	}
	if req.PackID == dstID {
		return MoveResult{FromPackID: req.PackID, FromVariantID: req.VariantID, ToPackID: dstID, ToVariantID: req.VariantID}, nil
	}

	srcDir, dstDir := filepath.Join(ps.PacksDir, req.PackID), filepath.Join(ps.PacksDir, dstID)
	srcPack, ok := readPackJSON(filepath.Join(srcDir, "pack.json"))
	if !ok {
		return MoveResult{}, errors.New("源猫包不存在")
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

	dstPack, hasDst := readPackJSON(filepath.Join(dstDir, "pack.json"))
	if hasDst {
		dstPack.ID = dstID
	} else {
		dstPack = PetPack{ID: dstID, Name: firstNonEmpty(req.TargetPackName, dstID), Type: "sprite", DefaultVariant: req.VariantID}
	}

	nextVarID := req.VariantID
	for n := 2; containsVariant(dstPack.Variants, nextVarID); n++ {
		suf := fmt.Sprintf("-%d", n)
		cand := req.VariantID[:minInt(len(req.VariantID), maxInt(1, 64-len(suf)))] + suf
		if !containsVariant(dstPack.Variants, cand) && IsValidIdentifier(cand) {
			nextVarID = cand
			break
		}
	}

	origVar := srcPack.Variants[idx].Clone()
	moving := origVar.Clone()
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

	var copied []string
	rollback := func() {
		for _, f := range copied {
			_ = os.Remove(f)
		}
	}
	copySafe := func(srcRel, dstPath string, reqErr bool) (bool, error) {
		sp, ok := ResolveSafeChild(srcDir, srcRel)
		if !ok {
			return false, nil
		}
		b, err := os.ReadFile(sp)
		if err != nil {
			return false, nil
		}
		if err := atomicWriteFile(dstPath, b); err != nil {
			if reqErr {
				return false, err
			}
			return false, nil
		}
		copied = append(copied, dstPath)
		return true, nil
	}

	if _, err := copySafe(moving.Asset, dstAsset, true); err != nil {
		rollback()
		return MoveResult{}, err
	}
	var normThumbRel string
	if moving.Thumb != "" {
		cand := "thumbs/" + nextVarID + firstNonEmpty(path.Ext(strings.ReplaceAll(moving.Thumb, "\\", "/")), ".png")
		if dstThumb, ok := ResolveSafeChild(dstDir, cand); ok {
			okCopy, err := copySafe(moving.Thumb, dstThumb, true)
			if err != nil {
				rollback()
				return MoveResult{}, err
			}
			if okCopy {
				normThumbRel = cand
			}
		}
	}
	if srcPosesDir, ok := ResolveSafeChild(srcDir, path.Join("poses", req.VariantID)); ok {
		if ents, err := os.ReadDir(srcPosesDir); err == nil {
			for _, ent := range ents {
				if !ent.IsDir() {
					if dstPose, ok := ResolveSafeChild(dstDir, path.Join("poses", nextVarID, ent.Name())); ok {
						_, _ = copySafe(path.Join("poses", req.VariantID, ent.Name()), dstPose, false)
					}
				}
			}
		}
	}

	moving.ID, moving.Asset, moving.Thumb = nextVarID, normAssetRel, normThumbRel
	dstPack.Variants = append(dstPack.Variants, moving)
	if err := writeOrRemovePackDir(dstDir, dstPack); err != nil {
		rollback()
		return MoveResult{}, err
	}
	if err := writeOrRemovePackDir(srcDir, srcPack); err != nil {
		rollback()
		return MoveResult{}, err
	}
	if len(srcPack.Variants) > 0 {
		removeVariantFiles(srcDir, req.VariantID, origVar, true)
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
	if req.VariantID == "" {
		_ = os.RemoveAll(dir)
		ps.reloadPacksUnlocked()
		return nil
	}
	pack, ok := readPackJSON(filepath.Join(dir, "pack.json"))
	if !ok {
		return errors.New("猫包不存在")
	}
	var kept []PetVariant
	for _, v := range pack.Variants {
		if v.ID == req.VariantID {
			removeVariantFiles(dir, v.ID, v, false)
		} else {
			kept = append(kept, v)
		}
	}
	pack.Variants = kept
	if err := writeOrRemovePackDir(dir, pack); err != nil {
		return err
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

func (ps *PackStore) ReadCatPosesWithAnchors(packID, variantID string) (CatPosesResponse, error) {
	res, err := ps.ReadCatPoses(packID, variantID)
	if err != nil || len(res.Frames) == 0 {
		return res, err
	}
	anchors := make(map[string]FootAnchor, len(res.Frames))
	poseImgs := make(map[string]*image.NRGBA, len(res.Frames))
	for key, raw := range res.Frames {
		if trimStr(raw) == "" {
			continue
		}
		if cellImg, derr := decodeNRGBAFromBase64(raw); derr == nil && cellImg != nil {
			poseImgs[key], anchors[key] = cellImg, ComputeImageFootAnchor(cellImg)
		} else {
			anchors[key] = ComputeImageFootAnchor(nil)
		}
	}
	res.Anchors, res.WalkWarning = anchors, DetectWalkWarningFromMap(poseImgs)
	if idleAnchor, ok := anchors["idle_open"]; ok {
		res.FootY, res.FootL, res.FootR = idleAnchor.FootY, idleAnchor.FootL, idleAnchor.FootR
	}
	return res, nil
}
