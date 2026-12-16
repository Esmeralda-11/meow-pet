package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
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
	"slices"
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
	mu                                        sync.Mutex
	HomeDir, PacksDir, SettingsPath, RepoRoot string
	packs                                     []PetPack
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
	repo := home
	if exp := trimStr(os.Getenv("MEOW_PET_REPO_ROOT")); exp != "" {
		if abs, err := filepath.Abs(exp); err == nil {
			repo = abs
		}
	} else {
		cands := make([]string, 0, 6)
		if cwd, err := os.Getwd(); err == nil {
			cands = append(cands, cwd, filepath.Dir(cwd))
		}
		if exe, err := os.Executable(); err == nil {
			for d, i := filepath.Dir(exe), 0; i < 4; i++ {
				cands, d = append(cands, d), filepath.Dir(d)
			}
		}
		for _, c := range cands {
			if fileExistsRegular(filepath.Join(c, "assets", "templates", "dahei", "pack.json")) {
				repo = c
				break
			}
		}
	}
	ps := &PackStore{
		HomeDir: home, PacksDir: filepath.Join(home, "packs"),
		SettingsPath: filepath.Join(home, "settings.json"), RepoRoot: repo,
	}
	_ = os.MkdirAll(ps.PacksDir, 0o755)
	ps.ReloadPacks()
	return ps
}

func IsValidIdentifier(id string) bool { return validIDRe.MatchString(id) }

func MakeSafeSlug(raw, fb string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(trimStr(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" || out == "dahei" || out == "__new__" {
		var rnd [3]byte
		_, _ = rand.Read(rnd[:])
		out = fmt.Sprintf("%s-%s", firstNonEmpty(fb, "cat"), hex.EncodeToString(rnd[:]))
	}
	return out[:min(len(out), 32)]
}

func resolvePackAndVarSlug(rawPID, pName, emptyDef, rawVID, vName string) (string, string) {
	pid, vid := trimStr(rawPID), trimStr(rawVID)
	if pid == "" && trimStr(pName) == "" && emptyDef != "" {
		pid = emptyDef
	} else if pid == "__new__" || !IsValidIdentifier(pid) {
		pid = MakeSafeSlug(pName, "custom-pack")
	}
	if !IsValidIdentifier(vid) {
		vid = MakeSafeSlug(vName, "cat")
	}
	return pid, vid
}

func isSafeRelSubpath(rel string) bool {
	c := trimStr(rel)
	if c == "" || strings.ContainsRune(c, 0) || c[0] == '/' || c[0] == '\\' {
		return false
	}
	has := false
	for _, seg := range strings.Split(strings.ReplaceAll(c, "\\", "/"), "/") {
		if seg == "." || seg == ".." {
			return false
		}
		has = has || seg != ""
	}
	return has
}

func ResolveSafeChild(baseDir, rel string) (string, bool) {
	if !isSafeRelSubpath(rel) {
		return "", false
	}
	base, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	dst, err := filepath.Abs(filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(trimStr(rel), "\\", "/"))))
	if err != nil || (dst != base && !strings.HasPrefix(strings.ToLower(dst), strings.ToLower(base+string(filepath.Separator)))) {
		return "", false
	}
	return dst, true
}

func readSafeChildBytes(baseDir, rel string) ([]byte, bool) {
	if p, ok := ResolveSafeChild(baseDir, rel); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, true
		}
	}
	return nil, false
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
	var p PetPack
	b, err := os.ReadFile(pjson)
	return p, err == nil && json.Unmarshal(b, &p) == nil
}

func writeOrRemovePackDir(dir string, p PetPack) error {
	if len(p.Variants) == 0 {
		_ = os.RemoveAll(dir)
		return nil
	}
	if !containsVariant(p.Variants, p.DefaultVariant) {
		p.DefaultVariant = p.Variants[0].ID
	}
	return atomicWriteJSON(filepath.Join(dir, "pack.json"), p.StrippedForDisk())
}

func (ps *PackStore) LoadSettings() PetSettings {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	def := DefaultPetSettings()
	def.Sanitize()
	b, err := os.ReadFile(ps.SettingsPath)
	var keys map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &keys) != nil {
		return def
	}
	var disk struct {
		PetSettings
		LP string `json:"packId,omitempty"`
		LV string `json:"variantId,omitempty"`
	}
	disk.PetSettings = DefaultPetSettings()
	disk.SettingsVersion, disk.ActiveCats = 0, nil
	if json.Unmarshal(b, &disk) != nil {
		return def
	}
	s, ver, lp, lv := disk.PetSettings, disk.SettingsVersion, trimStr(disk.LP), trimStr(disk.LV)
	if ver < 2 {
		s.PowerSaverFps = 60
	}
	if ver <= 2 {
		s.GeekCompanionEnabled, s.ShowStatusPill, s.ShowSpeechBubble = true, false, true
	}
	if len(s.ActiveCats) > 0 && lp != "" && lv != "" && !slices.ContainsFunc(s.ActiveCats, func(a ActiveCatPlacement) bool { return a.Primary }) {
		for i := range s.ActiveCats {
			if trimStr(s.ActiveCats[i].PackID) == lp && trimStr(s.ActiveCats[i].VariantID) == lv {
				s.ActiveCats[i].Primary = true
				break
			}
		}
	}
	s.ActiveCats, s.SettingsVersion = sanitizeActiveCatPlacements(s.ActiveCats, lp, lv), 4
	s.Sanitize()
	if ver < 4 || keys["packId"] != nil || keys["variantId"] != nil || lp != "" || lv != "" {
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
	for _, base := range [2]string{filepath.Join(ps.HomeDir, "templates", packID), filepath.Join(ps.RepoRoot, "assets", "templates", packID)} {
		if b, ok := readSafeChildBytes(base, rel); ok {
			return b, true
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
	wsDir := filepath.Join(ps.RepoRoot, "workshop")
	if trimStr(os.Getenv("MEOW_DEV_WORKSHOP")) == "1" {
		if b, ok := readSafeChildBytes(wsDir, norm); ok && len(b) > 0 {
			return b, true
		}
	}
	if b, ok := readEmbeddedFile("workshop/" + norm); ok {
		return b, true
	}
	if !hasEmbeddedFile("workshop/index.html") && ps.RepoRoot != "" && ps.RepoRoot != ps.HomeDir {
		if b, ok := readSafeChildBytes(wsDir, norm); ok && len(b) > 0 {
			return b, true
		}
	}
	return nil, false
}

func defaultDaheiPack() PetPack {
	return PetPack{
		ID: "dahei", Name: "大黑", Type: "sprite", IsTemplate: true, DefaultVariant: "dahei",
		Variants: []PetVariant{{
			ID: "dahei", Name: "大黑", Color: "#6e584b", Thumb: "thumbs/dahei.png",
			Asset: "spritesheet.webp", Layout: "codex-v2-8x11", FrameWidth: 192, FrameHeight: 208, Cols: 8, Rows: 11,
			WalkFrames: 8, YarnFrames: 4, GazeDirs: 8, JumpFrames: 4, Asymmetric: true,
			PoseSchema: 2, ProvidedPoses: allCanonicalPoseKeys(),
		}},
	}
}

func (ps *PackStore) ensureInitialDaheiSeededUnlocked(force bool) {
	pb, ok1 := ps.ReadTemplateBytes("dahei", "pack.json")
	sb, ok2 := ps.ReadTemplateBytes("dahei", "spritesheet.webp")
	if !ok1 || !ok2 {
		return
	}
	h := sha256.New()
	_, _ = h.Write(pb)
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(sb)
	hash := hex.EncodeToString(h.Sum(nil))

	marker, dstDir := filepath.Join(ps.HomeDir, ".dahei-seeded"), filepath.Join(ps.PacksDir, "dahei")
	dstJSON := filepath.Join(dstDir, "pack.json")
	if !force {
		if mb, err := os.ReadFile(marker); err == nil {
			if trimStr(string(mb)) == hash {
				return
			}
			if _, jerr := os.Stat(dstJSON); jerr != nil {
				_ = atomicWriteFile(marker, []byte(hash+"\n"))
				return
			}
		}
	}
	var pack PetPack
	if json.Unmarshal(pb, &pack) != nil || len(pack.Variants) == 0 {
		return
	}
	pack.ID, pack.IsTemplate, pack.Name = "dahei", false, firstNonEmpty(pack.Name, "大黑")
	for i := range pack.Variants {
		if pack.Variants[i].ID == "dahei" && pack.Variants[i].PoseSchema == 0 {
			pack.Variants[i].PoseSchema, pack.Variants[i].ProvidedPoses = 2, allCanonicalPoseKeys()
		}
	}
	if atomicWriteFile(filepath.Join(dstDir, "spritesheet.webp"), sb) != nil {
		return
	}
	if tb, ok := ps.ReadTemplateBytes("dahei", "thumbs/dahei.png"); ok {
		_ = atomicWriteFile(filepath.Join(dstDir, "thumbs", "dahei.png"), tb)
	}
	for _, rm := range []string{"spritesheet.png", "dahei", filepath.Join("poses", "dahei")} {
		_ = os.RemoveAll(filepath.Join(dstDir, rm))
	}
	if atomicWriteJSON(dstJSON, pack.StrippedForDisk()) == nil {
		_ = atomicWriteFile(marker, []byte(hash+"\n"))
	}
}

func (ps *PackStore) scanLocalPacksUnlocked() []PetPack {
	ents, err := os.ReadDir(ps.PacksDir)
	if err != nil {
		return nil
	}
	var out []PetPack
	for _, ent := range ents {
		pid := ent.Name()
		if !ent.IsDir() || !IsValidIdentifier(pid) {
			continue
		}
		dir := filepath.Join(ps.PacksDir, pid)
		p, ok := readPackJSON(filepath.Join(dir, "pack.json"))
		if !ok || len(p.Variants) == 0 {
			continue
		}
		p.ID, p.IsTemplate = pid, false
		p.Name, p.Type, p.DefaultVariant = firstNonEmpty(p.Name, pid), firstNonEmpty(p.Type, "sprite"), firstNonEmpty(p.DefaultVariant, p.Variants[0].ID)
		for i := range p.Variants {
			v := &p.Variants[i]
			if !v.SingleImage && v.PoseSchema == 0 && len(v.ProvidedPoses) == 0 &&
				v.WalkFrames == 1 && v.JumpFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 &&
				!dirExists(filepath.Join(dir, "poses", v.ID)) {
				v.SingleImage = true
			}
		}
		out = append(out, p.EnrichedForAPI())
	}
	return out
}

func (ps *PackStore) reloadPacksUnlocked() []PetPack {
	ps.ensureInitialDaheiSeededUnlocked(false)
	loaded := ps.scanLocalPacksUnlocked()
	if len(loaded) == 0 {
		ps.ensureInitialDaheiSeededUnlocked(true)
		loaded = ps.scanLocalPacksUnlocked()
	}
	if len(loaded) == 0 {
		loaded = append(loaded, defaultDaheiPack().EnrichedForAPI())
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
	out := slices.Clone(ps.packs)
	for i := range out {
		out[i].Variants = slices.Clone(out[i].Variants)
		for j := range out[i].Variants {
			out[i].Variants[j] = out[i].Variants[j].Clone()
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
	cp := packs[0]
	if i := slices.IndexFunc(packs, func(p PetPack) bool { return p.ID == packID }); i >= 0 {
		cp = packs[i]
	}
	if len(cp.Variants) == 0 {
		return PetPack{}, PetVariant{}, nil
	}
	cv := cp.Variants[0]
	if i := slices.IndexFunc(cp.Variants, func(v PetVariant) bool { return v.ID == variantID }); i >= 0 {
		cv = cp.Variants[i]
	}
	if cp.IsTemplate {
		b, _ := ps.ReadTemplateBytes(cp.ID, cv.Asset)
		return cp, cv, b
	}
	b, _ := readSafeChildBytes(filepath.Join(ps.PacksDir, cp.ID), cv.Asset)
	return cp, cv, b
}

func writeVariantThumb(packDir, varID, thumbB64 string, sheetBytes []byte, cols, rows int) string {
	if thumbB64 != "" {
		if tb, ext, err := decodeBase64Payload(thumbB64); err == nil {
			rel := "thumbs/" + varID + ext
			if td, ok := ResolveSafeChild(packDir, rel); ok && atomicWriteFile(td, tb) == nil {
				return rel
			}
		}
	}
	img, _, err := image.Decode(bytes.NewReader(sheetBytes))
	if err != nil {
		return ""
	}
	b := img.Bounds()
	cw, ch := max(1, b.Dx()/max(1, cols)), max(1, b.Dy()/max(1, rows))
	dst, sc := image.NewNRGBA(image.Rect(0, 0, 128, 128)), math.Min(116.0/float64(cw), 116.0/float64(ch))
	tw, th := max(1, int(math.Round(float64(cw)*sc))), max(1, int(math.Round(float64(ch)*sc)))
	xdraw.CatmullRom.Scale(dst, image.Rect((128-tw)/2, (128-th)/2, (128+tw)/2, (128+th)/2), img, image.Rect(b.Min.X, b.Min.Y, b.Min.X+cw, b.Min.Y+ch), xdraw.Over, nil)
	if tb, err := encodePNGBytes(dst); err == nil {
		rel := "thumbs/" + varID + ".png"
		if td, ok := ResolveSafeChild(packDir, rel); ok {
			_ = atomicWriteFile(td, tb)
		}
		return rel
	}
	return ""
}

func (ps *PackStore) saveUpsertedVariantUnlocked(packID, rawPID, packName string, nv PetVariant, keepJump bool) (PetPack, PetVariant, error) {
	dir, pjson := filepath.Join(ps.PacksDir, packID), filepath.Join(ps.PacksDir, packID, "pack.json")
	assetDst, _ := ResolveSafeChild(dir, nv.Asset)
	pack, ok := readPackJSON(pjson)
	if ok {
		pack.ID = packID
		if idx := slices.IndexFunc(pack.Variants, func(v PetVariant) bool { return v.ID == nv.ID }); idx >= 0 {
			old := pack.Variants[idx].Asset
			if keepJump && !nv.SingleImage && !nv.DirectionalJump && !nv.FrontJump {
				nv.DirectionalJump, nv.FrontJump = pack.Variants[idx].DirectionalJump, pack.Variants[idx].FrontJump
			}
			pack.Variants[idx] = nv
			if old != "" && old != nv.Asset {
				if op, ok := ResolveSafeChild(dir, old); ok && op != assetDst {
					_ = os.Remove(op)
				}
			}
		} else {
			pack.Variants = append(pack.Variants, nv)
		}
		if t := trimStr(packName); t != "" && (rawPID == "" || rawPID == "__new__") {
			pack.Name = t
		}
		pack.DefaultVariant = firstNonEmpty(pack.DefaultVariant, nv.ID)
	} else {
		pack = PetPack{ID: packID, Name: firstNonEmpty(packName, "我的猫咪"), Type: "sprite", DefaultVariant: nv.ID, Variants: []PetVariant{nv}}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	en := pack.EnrichedForAPI()
	out := nv
	if i := slices.IndexFunc(en.Variants, func(v PetVariant) bool { return v.ID == nv.ID }); i >= 0 {
		out = en.Variants[i]
	}
	return en, out, nil
}

func (ps *PackStore) writeSparseVariantUnlocked(
	packID, rawPID, packName, varID, varName, colHex, thumbB64 string,
	poses map[string]*image.NRGBA, dropPoses bool,
) (PetPack, PetVariant, error) {
	sheet, cols, rows, fIdx, fAnch := composeSparseV3Sheet(poses)
	pngBytes, err := encodePNGBytes(sheet)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	dir, assetRel := filepath.Join(ps.PacksDir, packID), varID+"/spritesheet.png"
	assetDst, ok := ResolveSafeChild(dir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标资源路径无效")
	}
	if err := atomicWriteFile(assetDst, pngBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	if dropPoses {
		if pDir, ok := ResolveSafeChild(dir, path.Join("poses", varID)); ok {
			_ = os.RemoveAll(pDir)
		}
	}
	prov, set := make([]string, 0, len(fIdx)), make(map[string]bool, len(fIdx))
	for k := range fIdx {
		prov, set[k] = append(prov, k), true
	}
	sort.Strings(prov)
	walkF, yarnF, gazeD, jumpF, asym, frontJ, single := summarizeSparsePosesMeta(set)
	sample := poses["idle_open"]
	if sample == nil && len(prov) > 0 {
		sample = poses[prov[0]]
	}
	return ps.saveUpsertedVariantUnlocked(packID, rawPID, packName, PetVariant{
		ID: varID, Name: varName, Color: firstNonEmpty(colHex, dominantColorHex(sample), "#3c6117"),
		Thumb: writeVariantThumb(dir, varID, thumbB64, pngBytes, cols, rows), Asset: assetRel,
		Layout: "sparse-v3", FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: cols, Rows: rows, Asymmetric: asym,
		WalkFrames: walkF, YarnFrames: yarnF, GazeDirs: gazeD, JumpFrames: jumpF,
		FrontJump: frontJ, SingleImage: single,
		PoseSchema: 3, ProvidedPoses: prov, FrameIndex: fIdx, FrameAnchors: fAnch,
	}, false)
}

func prepareSingleCatIdleCell(im *image.NRGBA, skipIfStd bool) (aligned *image.NRGBA, hadAlpha, stripped bool, domHex string, scale float64, err error) {
	var cell *image.NRGBA
	if skipIfStd && im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		cell, hadAlpha, domHex = cloneNRGBACell(im), true, dominantColorHex(im)
	} else {
		var clean *image.NRGBA
		var messy bool
		if clean, hadAlpha, stripped, domHex, messy = StripSolidBackground(im); messy {
			return nil, false, false, "", 0, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
		}
		if cell, err = normalizePoseCell192x208(clean); err != nil {
			return nil, false, false, "", 0, err
		}
	}
	norm, scales := NormalizeAcrossPoses(map[string]*image.NRGBA{"idle_open": cell})
	if aligned = norm["idle_open"]; aligned == nil {
		aligned = cell
	}
	return aligned, hadAlpha, stripped, domHex, math.Round(scales["idle_open"]*10000.0) / 10000.0, nil
}

func (ps *PackStore) ImportSingleCat(req ImportSingleCatRequest) (PetPack, PetVariant, error) {
	im, err := decodeNRGBAFromBase64(req.ImageBase64)
	if err != nil {
		var wsErr *WorkshopHTTPStatusError
		if errors.As(err, &wsErr) {
			return PetPack{}, PetVariant{}, wsErr
		}
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", err.Error())
	}
	cell, _, _, domHex, _, err := prepareSingleCatIdleCell(im, true)
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	vName, rawPID := firstNonEmpty(req.Name, "新猫咪"), trimStr(req.PackID)
	pid, vid := resolvePackAndVarSlug(rawPID, req.PackName, "", req.VariantID, vName)
	return ps.writeSparseVariantUnlocked(pid, rawPID, req.PackName, vid, vName, firstNonEmpty(req.Color, domHex), "", map[string]*image.NRGBA{"idle_open": cell}, true)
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
	vName, rawPID := firstNonEmpty(req.VariantName, req.Name, "新猫咪"), trimStr(req.PackID)
	pid, vid := resolvePackAndVarSlug(rawPID, req.PackName, "", req.VariantID, vName)
	layout := firstNonEmpty(req.Layout, "codex-v2-8x11")
	if layout == "single-image" || (req.Cols == 1 && req.Rows == 1) {
		im, _, derr := image.Decode(bytes.NewReader(imgBytes))
		if derr != nil {
			return PetPack{}, PetVariant{}, fmt.Errorf("无法解析图片: %w", derr)
		}
		cell, domHex := toNRGBA(im), ""
		if aligned, _, _, dh, _, nerr := prepareSingleCatIdleCell(cell, true); nerr == nil && aligned != nil {
			cell, domHex = aligned, dh
		}
		return ps.writeSparseVariantUnlocked(pid, rawPID, req.PackName, vid, vName, firstNonEmpty(req.Color, domHex), req.ThumbBase64, map[string]*image.NRGBA{"idle_open": cell}, true)
	}

	cols, rows := req.Cols, req.Rows
	if cols <= 0 || rows <= 0 {
		cols, rows = 8, 11
	}
	fw, fh := req.FrameWidth, req.FrameHeight
	if fw <= 0 || fh <= 0 {
		fw, fh = StandardCellW, StandardCellH
		if im, _, derr := image.Decode(bytes.NewReader(imgBytes)); derr == nil {
			fw, fh = max(1, im.Bounds().Dx()/cols), max(1, im.Bounds().Dy()/rows)
		}
	}

	dir, assetRel := filepath.Join(ps.PacksDir, pid), vid+"/spritesheet"+ext
	assetDst, ok := ResolveSafeChild(dir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标资源路径无效")
	}
	if err := atomicWriteFile(assetDst, imgBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	if req.SingleImage {
		if pDir, ok := ResolveSafeChild(dir, path.Join("poses", vid)); ok {
			_ = os.RemoveAll(pDir)
		}
	}
	outLayout := "codex-v2-8x11"
	if layout == "sparse-v3" {
		outLayout = "sparse-v3"
	}
	return ps.saveUpsertedVariantUnlocked(pid, rawPID, req.PackName, PetVariant{
		ID: vid, Name: vName, Color: firstNonEmpty(req.Color, "#3c6117"),
		Thumb: writeVariantThumb(dir, vid, req.ThumbBase64, imgBytes, cols, rows), Asset: assetRel,
		Layout: outLayout, FrameWidth: fw, FrameHeight: fh, Cols: cols, Rows: rows, Asymmetric: req.Asymmetric,
		WalkFrames: req.WalkFrames, JumpFrames: req.JumpFrames,
		DirectionalJump: req.DirectionalJump, FrontJump: req.FrontJump, SingleImage: req.SingleImage,
	}, true)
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
	if req.VariantID == "" {
		pack.Name = next
	} else if idx := slices.IndexFunc(pack.Variants, func(v PetVariant) bool { return v.ID == req.VariantID }); idx >= 0 {
		pack.Variants[idx].Name = next
	} else {
		return errors.New("未找到待改名角色")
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
	dstID := firstNonEmpty(req.TargetPackID, MakeSafeSlug(req.TargetPackName, "group"))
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
	idx := slices.IndexFunc(srcPack.Variants, func(v PetVariant) bool { return v.ID == req.VariantID })
	if idx < 0 {
		return MoveResult{}, errors.New("未找到待移动角色")
	}
	dstPack, hasDst := readPackJSON(filepath.Join(dstDir, "pack.json"))
	if hasDst {
		dstPack.ID = dstID
	} else {
		dstPack = PetPack{ID: dstID, Name: firstNonEmpty(req.TargetPackName, dstID), Type: "sprite", DefaultVariant: req.VariantID}
	}

	nextID := req.VariantID
	for n := 2; containsVariant(dstPack.Variants, nextID); n++ {
		suf := fmt.Sprintf("-%d", n)
		if cand := req.VariantID[:min(len(req.VariantID), max(1, 64-len(suf)))] + suf; !containsVariant(dstPack.Variants, cand) && IsValidIdentifier(cand) {
			nextID = cand
			break
		}
	}

	orig := srcPack.Variants[idx].Clone()
	mv := orig.Clone()
	srcPack.Variants = slices.Delete(srcPack.Variants, idx, idx+1)
	base := path.Base(strings.ReplaceAll(mv.Asset, "\\", "/"))
	if base == "" || base == "." || base == ".." {
		base = "spritesheet.webp"
	}
	normAsset := nextID + "/" + base
	if _, ok := ResolveSafeChild(dstDir, normAsset); !ok {
		return MoveResult{}, errors.New("目标精灵图路径越界")
	}

	var copied []string
	rollback := func(err error) (MoveResult, error) {
		for _, f := range copied {
			_ = os.Remove(f)
		}
		return MoveResult{}, err
	}
	copyRel := func(sRel, dRel string, must bool) (bool, error) {
		dp, okD := ResolveSafeChild(dstDir, dRel)
		b, okS := readSafeChildBytes(srcDir, sRel)
		if !okD || !okS {
			return false, nil
		}
		if err := atomicWriteFile(dp, b); err != nil {
			if must {
				return false, err
			}
			return false, nil
		}
		copied = append(copied, dp)
		return true, nil
	}

	if _, err := copyRel(mv.Asset, normAsset, true); err != nil {
		return rollback(err)
	}
	var normThumb string
	if mv.Thumb != "" {
		cand := "thumbs/" + nextID + firstNonEmpty(path.Ext(strings.ReplaceAll(mv.Thumb, "\\", "/")), ".png")
		okC, err := copyRel(mv.Thumb, cand, true)
		if err != nil {
			return rollback(err)
		}
		if okC {
			normThumb = cand
		}
	}
	if srcP, ok := ResolveSafeChild(srcDir, path.Join("poses", req.VariantID)); ok {
		if ents, err := os.ReadDir(srcP); err == nil {
			for _, ent := range ents {
				if !ent.IsDir() {
					_, _ = copyRel(path.Join("poses", req.VariantID, ent.Name()), path.Join("poses", nextID, ent.Name()), false)
				}
			}
		}
	}

	mv.ID, mv.Asset, mv.Thumb = nextID, normAsset, normThumb
	dstPack.Variants = append(dstPack.Variants, mv)
	if err := writeOrRemovePackDir(dstDir, dstPack); err != nil {
		return rollback(err)
	}
	if err := writeOrRemovePackDir(srcDir, srcPack); err != nil {
		return rollback(err)
	}
	if len(srcPack.Variants) > 0 {
		removeVariantFiles(srcDir, req.VariantID, orig, true)
	}
	ps.reloadPacksUnlocked()
	return MoveResult{FromPackID: req.PackID, FromVariantID: req.VariantID, ToPackID: dstID, ToVariantID: nextID}, nil
}

func containsVariant(list []PetVariant, id string) bool {
	return id != "" && slices.ContainsFunc(list, func(v PetVariant) bool { return v.ID == id })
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
	total, rem := 0, 0
	var target *PetPack
	for i := range ps.packs {
		total += len(ps.packs[i].Variants)
		if ps.packs[i].ID == req.PackID {
			target = &ps.packs[i]
		}
	}
	if target == nil {
		return errors.New("未找到目标猫咪分组")
	}
	if req.VariantID == "" {
		rem = len(target.Variants)
	} else if containsVariant(target.Variants, req.VariantID) {
		rem = 1
	}
	if total-rem < 1 {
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
	pack.Variants = slices.DeleteFunc(pack.Variants, func(v PetVariant) bool {
		if v.ID == req.VariantID {
			removeVariantFiles(dir, v.ID, v, false)
			return true
		}
		return false
	})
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
	anchors, imgs := make(map[string]FootAnchor, len(res.Frames)), make(map[string]*image.NRGBA, len(res.Frames))
	for key, raw := range res.Frames {
		if trimStr(raw) == "" {
			continue
		}
		if img, derr := decodeNRGBAFromBase64(raw); derr == nil && img != nil {
			imgs[key], anchors[key] = img, ComputeImageFootAnchor(img)
		} else {
			anchors[key] = defaultFootAnchor
		}
	}
	res.Anchors, res.WalkWarning = anchors, DetectWalkWarningFromMap(imgs)
	if a, ok := anchors["idle_open"]; ok {
		res.FootY, res.FootL, res.FootR = a.FootY, a.FootL, a.FootR
	}
	return res, nil
}
