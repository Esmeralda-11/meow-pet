package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

var AppVersion = "2.0.0"

const (
	EngineName       = "meow-go-native"
	DefaultPort      = 17920
	TemplatePackID   = "dahei"
	MaxJSONBodyBytes = 160 * 1024 * 1024
	StandardCellW    = 192
	StandardCellH    = 208
	FootBaselineY    = 200
)

type ActiveCatPlacement struct {
	PackID    string  `json:"packId"`
	VariantID string  `json:"variantId"`
	Primary   bool    `json:"primary"`
	DisplayID string  `json:"displayId,omitempty"`
	AnchorX   float64 `json:"anchorX"`
	AnchorY   float64 `json:"anchorY"`
}

type PetSettings struct {
	ActiveCats           []ActiveCatPlacement `json:"activeCats,omitempty"`
	PetHidden            bool                 `json:"petHidden"`
	TrayHidden           bool                 `json:"trayHidden"`
	Roam                 string               `json:"roam"`
	Temperament          string               `json:"temperament"`
	MainScale            float64              `json:"mainScale"`
	ShowSpeechBubble     bool                 `json:"showSpeechBubble"`
	ShowStatusPill       bool                 `json:"showStatusPill"`
	SoundOn              bool                 `json:"soundOn"`
	ClickThroughLocked   bool                 `json:"clickThroughLocked"`
	SettingsVersion      int                  `json:"settingsVersion,omitempty"`
	PerchOnWindows       bool                 `json:"perchOnWindows"`
	PowerSaverFps        int                  `json:"powerSaverFps"`
	HydrationMinutes     int                  `json:"hydrationMinutes"`
	BedtimeHour          int                  `json:"bedtimeHour"`
	GeekCompanionEnabled bool                 `json:"geekCompanionEnabled"`
}

func (s PetSettings) Clone() PetSettings {
	out := s
	if len(s.ActiveCats) > 0 {
		out.ActiveCats = append([]ActiveCatPlacement(nil), s.ActiveCats...)
	}
	return out
}

func (s PetSettings) PrimaryCat() ActiveCatPlacement {
	for _, wantPrim := range []bool{true, false} {
		for _, ac := range s.ActiveCats {
			if (!wantPrim || ac.Primary) && trimStr(ac.PackID) != "" && trimStr(ac.VariantID) != "" {
				return ac
			}
		}
	}
	return ActiveCatPlacement{PackID: "dahei", VariantID: "dahei", Primary: true, AnchorX: 0.90, AnchorY: 1.0}
}

func (s PetSettings) Equal(other PetSettings) bool {
	return s.PetHidden == other.PetHidden && s.TrayHidden == other.TrayHidden &&
		s.Roam == other.Roam && s.Temperament == other.Temperament &&
		s.MainScale == other.MainScale && s.ShowSpeechBubble == other.ShowSpeechBubble &&
		s.ShowStatusPill == other.ShowStatusPill && s.SoundOn == other.SoundOn &&
		s.ClickThroughLocked == other.ClickThroughLocked && s.SettingsVersion == other.SettingsVersion &&
		s.PerchOnWindows == other.PerchOnWindows && s.PowerSaverFps == other.PowerSaverFps &&
		s.HydrationMinutes == other.HydrationMinutes && s.BedtimeHour == other.BedtimeHour &&
		s.GeekCompanionEnabled == other.GeekCompanionEnabled && slices.Equal(s.ActiveCats, other.ActiveCats)
}

func DefaultPetSettings() PetSettings {
	return PetSettings{
		ActiveCats:           []ActiveCatPlacement{{PackID: "dahei", VariantID: "dahei", Primary: true, AnchorX: 0.90, AnchorY: 1.0}},
		Roam:                 "free",
		Temperament:          "daily",
		MainScale:            1.0,
		ShowSpeechBubble:     true,
		SettingsVersion:      4,
		PerchOnWindows:       true,
		PowerSaverFps:        60,
		BedtimeHour:          -1,
		GeekCompanionEnabled: true,
	}
}

func normAnchor(v, def, lo, hi float64) float64 {
	if !isFiniteFloat(v) || v == 0 {
		return def
	}
	return clampFloat(v, lo, hi)
}

func dedupeActiveCatPlacements(list []ActiveCatPlacement) []ActiveCatPlacement {
	if len(list) == 0 {
		return nil
	}
	seen, out, primIdx := make(map[string]bool, len(list)), make([]ActiveCatPlacement, 0, len(list)), -1
	for _, raw := range list {
		pid, vid := trimStr(raw.PackID), trimStr(raw.VariantID)
		if pid == "" || vid == "" || seen[pid+"/"+vid] {
			continue
		}
		seen[pid+"/"+vid] = true
		if raw.Primary && primIdx < 0 {
			primIdx = len(out)
		}
		out = append(out, ActiveCatPlacement{
			PackID: pid, VariantID: vid, DisplayID: trimStr(raw.DisplayID),
			AnchorX: normAnchor(raw.AnchorX, 0.90, 0.04, 0.96), AnchorY: normAnchor(raw.AnchorY, 1.0, 0.05, 1.00),
		})
	}
	if len(out) == 0 {
		return nil
	}
	out[maxInt(0, primIdx)].Primary = true
	return out
}

func sanitizeActiveCatPlacements(list []ActiveCatPlacement, fallbackPackID, fallbackVariantID string) []ActiveCatPlacement {
	if out := dedupeActiveCatPlacements(list); len(out) > 0 {
		return out
	}
	return []ActiveCatPlacement{{
		PackID: firstNonEmpty(fallbackPackID, "dahei"), VariantID: firstNonEmpty(fallbackVariantID, "dahei"),
		Primary: true, AnchorX: 0.90, AnchorY: 1.0,
	}}
}

func upsertPrimaryCatPlacement(list []ActiveCatPlacement, packID, variantID string) []ActiveCatPlacement {
	pid, vid := trimStr(packID), trimStr(variantID)
	if pid == "" || vid == "" {
		return list
	}
	clean, found := sanitizeActiveCatPlacements(list, pid, vid), false
	for i := range clean {
		hit := clean[i].PackID == pid && clean[i].VariantID == vid
		clean[i].Primary, found = hit, found || hit
	}
	if !found {
		clean = append(clean, ActiveCatPlacement{PackID: pid, VariantID: vid, Primary: true, AnchorX: 0.90, AnchorY: 1.0})
	}
	return clean
}

func (s *PetSettings) Sanitize() {
	s.SettingsVersion = maxInt(4, s.SettingsVersion)
	s.MainScale = clampFloat(s.MainScale, 0.35, 1.40)
	if s.Roam != "free" && s.Roam != "off" {
		s.Roam = "free"
	}
	if s.Temperament != "quiet" && s.Temperament != "daily" && s.Temperament != "lively" {
		s.Temperament = "daily"
	}
	if s.PowerSaverFps != 24 && s.PowerSaverFps != 60 {
		s.PowerSaverFps = 60
	}
	if s.HydrationMinutes != 0 && s.HydrationMinutes != 60 && s.HydrationMinutes != 90 {
		s.HydrationMinutes = 0
	}
	if s.BedtimeHour < -1 || s.BedtimeHour > 23 {
		s.BedtimeHour = -1
	}
	s.ActiveCats = sanitizeActiveCatPlacements(s.ActiveCats, "dahei", "dahei")
}

type PetSettingsPatch struct {
	PackID, VariantID    *string
	ActiveCats           *[]ActiveCatPlacement
	PreserveHidden       bool
	PetHidden            *bool
	TrayHidden           *bool
	Roam, Temperament    *string
	MainScale            *float64
	ShowSpeechBubble     *bool
	ShowStatusPill       *bool
	SoundOn              *bool
	ClickThroughLocked   *bool
	PerchOnWindows       *bool
	PowerSaverFps        *int
	HydrationMinutes     *int
	BedtimeHour          *int
	GeekCompanionEnabled *bool
}

func applyPtr[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (p PetSettingsPatch) Apply(t *PetSettings) {
	if p.ActiveCats != nil {
		t.ActiveCats = append([]ActiveCatPlacement(nil), (*p.ActiveCats)...)
	} else if p.PackID != nil || p.VariantID != nil {
		cur := t.PrimaryCat()
		nextPack, nextVar := cur.PackID, cur.VariantID
		if p.PackID != nil && trimStr(*p.PackID) != "" {
			nextPack = trimStr(*p.PackID)
		}
		if p.VariantID != nil && trimStr(*p.VariantID) != "" {
			nextVar = trimStr(*p.VariantID)
		}
		t.ActiveCats = upsertPrimaryCatPlacement(sanitizeActiveCatPlacements(t.ActiveCats, cur.PackID, cur.VariantID), nextPack, nextVar)
	}
	applyPtr(&t.PetHidden, p.PetHidden)
	applyPtr(&t.TrayHidden, p.TrayHidden)
	applyPtr(&t.Roam, p.Roam)
	applyPtr(&t.Temperament, p.Temperament)
	applyPtr(&t.MainScale, p.MainScale)
	applyPtr(&t.ShowSpeechBubble, p.ShowSpeechBubble)
	applyPtr(&t.ShowStatusPill, p.ShowStatusPill)
	applyPtr(&t.SoundOn, p.SoundOn)
	applyPtr(&t.ClickThroughLocked, p.ClickThroughLocked)
	applyPtr(&t.PerchOnWindows, p.PerchOnWindows)
	applyPtr(&t.PowerSaverFps, p.PowerSaverFps)
	applyPtr(&t.HydrationMinutes, p.HydrationMinutes)
	applyPtr(&t.BedtimeHour, p.BedtimeHour)
	applyPtr(&t.GeekCompanionEnabled, p.GeekCompanionEnabled)
	t.Sanitize()
}

type PetVariant struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Color           string   `json:"color"`
	Thumb           string   `json:"thumb,omitempty"`
	Asset           string   `json:"asset"`
	Layout          string   `json:"layout"`
	FrameWidth      int      `json:"frameWidth"`
	FrameHeight     int      `json:"frameHeight"`
	Cols            int      `json:"cols"`
	Rows            int      `json:"rows"`
	Asymmetric      bool     `json:"asymmetric,omitempty"`
	WalkFrames      int      `json:"walkFrames,omitempty"`
	YarnFrames      int      `json:"yarnFrames,omitempty"`
	GazeDirs        int      `json:"gazeDirs,omitempty"`
	JumpFrames      int      `json:"jumpFrames,omitempty"`
	DirectionalJump bool     `json:"directionalJump,omitempty"`
	FrontJump       bool     `json:"frontJump,omitempty"`
	SingleImage     bool     `json:"singleImage,omitempty"`
	PoseSchema      int      `json:"poseSchema,omitempty"`
	ProvidedPoses   []string `json:"providedPoses,omitempty"`
	ThumbURL        string   `json:"thumbUrl,omitempty"`
	AssetURL        string   `json:"assetUrl,omitempty"`
}

func (v PetVariant) Clone() PetVariant {
	if len(v.ProvidedPoses) > 0 {
		v.ProvidedPoses = append([]string(nil), v.ProvidedPoses...)
	}
	return v
}

func (v PetVariant) StrippedForDisk() PetVariant {
	out := v.Clone()
	out.ThumbURL, out.AssetURL = "", ""
	return out
}

type PetPack struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Type           string       `json:"type"`
	IsTemplate     bool         `json:"isTemplate,omitempty"`
	DefaultVariant string       `json:"defaultVariant"`
	Variants       []PetVariant `json:"variants"`
}

func (p PetPack) EnrichedForAPI() PetPack {
	pfx := "/local-packs/" + p.ID
	if p.IsTemplate {
		pfx = "/templates/" + p.ID
	}
	out := p
	out.Variants = make([]PetVariant, len(p.Variants))
	for i, v := range p.Variants {
		vc := v.Clone()
		vc.AssetURL = pfx + "/" + strings.TrimLeft(vc.Asset, "/")
		vc.ThumbURL = vc.AssetURL
		if vc.Thumb != "" {
			vc.ThumbURL = pfx + "/" + strings.TrimLeft(vc.Thumb, "/")
		}
		out.Variants[i] = vc
	}
	return out
}

func (p PetPack) StrippedForDisk() PetPack {
	out := p
	out.IsTemplate, out.Variants = false, make([]PetVariant, len(p.Variants))
	for i, v := range p.Variants {
		out.Variants[i] = v.StrippedForDisk()
	}
	return out
}

type PetEvent struct {
	Source           string          `json:"source"`
	Event            string          `json:"event"`
	Status           string          `json:"status"`
	Badge            string          `json:"badge"`
	Text             string          `json:"text"`
	ThinkingText     string          `json:"thinkingText"`
	ToolName         string          `json:"toolName"`
	ToolArgs         json.RawMessage `json:"toolArgs,omitempty"`
	SessionID        string          `json:"sessionId,omitempty"`
	HostPID          int             `json:"hostPid,omitempty"`
	HostBundleID     string          `json:"hostBundleId,omitempty"`
	TermProgram      string          `json:"termProgram,omitempty"`
	NotificationType string          `json:"notificationType,omitempty"`
	AlertLevel       string          `json:"alertLevel,omitempty"`
}

type ActiveWindowTopBar struct {
	Valid             bool
	Left, Right, TopY float64
}

type HealthResponse struct {
	OK           bool   `json:"ok"`
	Engine       string `json:"engine"`
	Version      string `json:"version"`
	PID          int    `json:"pid"`
	Port         int    `json:"port"`
	ClientSource string `json:"clientSource"`
	PetHidden    bool   `json:"petHidden"`
	Headless     bool   `json:"headless"`
	UptimeSec    int    `json:"uptimeSec"`
}

type AppStateSnapshot struct {
	OK           bool               `json:"ok"`
	Version      string             `json:"version"`
	Update       *UpdateInfo        `json:"update,omitempty"`
	Settings     PetSettings        `json:"settings"`
	Packs        []PetPack          `json:"packs"`
	Status       string             `json:"status"`
	Badge        string             `json:"badge,omitempty"`
	ThinkingText string             `json:"thinkingText,omitempty"`
	SpeechText   string             `json:"speechText,omitempty"`
	ClientSource string             `json:"clientSource"`
	EventSeq     uint64             `json:"eventSeq"`
	Attention    AttentionCardState `json:"attention"`
}

type RenderSnapshot struct {
	Settings                                PetSettings
	Status, Badge, ThinkingText, SpeechText string
	EventSeq                                uint64
	Attention                               AttentionCardState
	ShouldChime                             bool
}

type PackManageRequest struct {
	PackID, VariantID, Name, VariantName, TargetPackID, TargetPackName string
}

type MoveResult struct {
	FromPackID    string `json:"fromPackId"`
	FromVariantID string `json:"fromVariantId"`
	ToPackID      string `json:"toPackId"`
	ToVariantID   string `json:"toVariantId"`
}

type ImportSingleCatRequest struct {
	Name, VariantID, PackID, PackName, Color, ImageBase64 string
	Activate                                              bool
}

type ImportSpriteRequest struct {
	PackID, PackName, VariantID, Name, VariantName, Color, Layout string
	FrameWidth, FrameHeight, Cols, Rows, WalkFrames, JumpFrames   int
	Asymmetric, DirectionalJump, FrontJump, SingleImage, Activate bool
	PNGBase64, ImageBase64, SpritesheetBase64, ThumbBase64        string
}

type BatchPoseSpec struct {
	BatchIndex int    `json:"batchIndex"`
	Slot       string `json:"slot"`
	Key        string `json:"key"`
	Label      string `json:"label"`
}

var AllBatchPoseSpecs = [12]BatchPoseSpec{
	{1, "左上", "idle_open", "正面端坐待机（睁眼）"},
	{1, "右上", "idle_blink", "正面自然眨眼（平静轻闭）"},
	{1, "左下", "read", "安静趴卧专注陪伴"},
	{1, "右下", "sleep", "蜷缩安静熟睡（闭眼）"},
	{2, "左上", "wave", "正面眯眼呼噜（惬意轻眯）"},
	{2, "右上", "jump", "欢快轻盈小跳跃起"},
	{2, "左下", "hold", "正面悬空拎起垂挂"},
	{2, "右下", "tilt", "晕眩/困惑歪头"},
	{3, "左上", "walk_right_0", "向右走步态 1"},
	{3, "右上", "walk_right_1", "向右走步态 2"},
	{3, "左下", "walk_right_2", "向右走步态 3"},
	{3, "右下", "walk_right_3", "向右走步态 4"},
}

var ExtendedWalkPoseSpecs = [8]BatchPoseSpec{
	{3, "下排1", "walk_right_4", "向右走步态 5"},
	{3, "下排2", "walk_right_5", "向右走步态 6"},
	{3, "下排3", "walk_right_6", "向右走步态 7"},
	{3, "下排4", "walk_right_7", "向右走步态 8"},
	{7, "下排1", "walk_left_4", "向左走步态 5"},
	{7, "下排2", "walk_left_5", "向左走步态 6"},
	{7, "下排3", "walk_left_6", "向左走步态 7"},
	{7, "下排4", "walk_left_7", "向左走步态 8"},
}

var OptionalBatchPoseSpecs = [20]BatchPoseSpec{
	{4, "左上", "yarn_0", "玩毛线蓄力"},
	{4, "右上", "yarn_1", "玩毛线快拍"},
	{4, "左下", "yarn_2", "玩毛线扑抓"},
	{4, "右下", "yarn_3", "玩毛线搂回"},
	{5, "左上", "gaze_up", "向上好奇张望"},
	{5, "右上", "gaze_right", "向右好奇张望"},
	{5, "左下", "gaze_down", "向下好奇张望"},
	{5, "右下", "gaze_left", "向左好奇张望"},
	{6, "左上", "gaze_ur", "向右上斜望"},
	{6, "右上", "gaze_dr", "向右下斜望"},
	{6, "左下", "gaze_dl", "向左下斜望"},
	{6, "右下", "gaze_ul", "向左上斜望"},
	{7, "左上", "walk_left_0", "向左走步态 1"},
	{7, "右上", "walk_left_1", "向左走步态 2"},
	{7, "左下", "walk_left_2", "向左走步态 3"},
	{7, "右下", "walk_left_3", "向左走步态 4"},
	{8, "左上", "jump_rise", "起跳上升"},
	{8, "右上", "jump_apex", "空中滞空"},
	{8, "左下", "jump_fall", "优雅扑落"},
	{8, "右下", "jump_land", "稳健落地"},
}

var allKnownPoseSpecs = slices.Concat(AllBatchPoseSpecs[:], OptionalBatchPoseSpecs[:], ExtendedWalkPoseSpecs[:])

var LegacyPoseKeyAliases = map[string]string{
	"walk_right": "walk_right_0", "walk_left": "walk_left_0", "yarn": "yarn_0", "gaze": "gaze_up",
	"jump_crouch": "jump_rise", "jump_leap": "jump_apex", "jump_right": "jump_apex", "jump_left": "jump_fall",
}

func CanonicalPoseKey(key string) string {
	k := trimStr(key)
	if mapped := LegacyPoseKeyAliases[k]; mapped != "" {
		return mapped
	}
	return k
}

func NormalizeBatchIndex(idx int) int { return clampInt(idx, 1, 8) }

func BatchPoseSpecsForIndex(batchIndex int) ([4]BatchPoseSpec, int) {
	norm := NormalizeBatchIndex(batchIndex)
	var out [4]BatchPoseSpec
	if norm <= 3 {
		copy(out[:], AllBatchPoseSpecs[(norm-1)*4:])
	} else {
		copy(out[:], OptionalBatchPoseSpecs[(norm-4)*4:])
	}
	return out, norm
}

func BatchPoseSpecsSliceForIndex(batchIndex, wantCount int) ([]BatchPoseSpec, int) {
	base4, norm := BatchPoseSpecsForIndex(batchIndex)
	if wantCount >= 8 && (norm == 3 || norm == 7) {
		out := make([]BatchPoseSpec, 0, 8)
		for i, sp := range base4 {
			sp.Slot = [4]string{"上排1", "上排2", "上排3", "上排4"}[i]
			out = append(out, sp)
		}
		for _, sp := range ExtendedWalkPoseSpecs {
			if sp.BatchIndex == norm {
				out = append(out, sp)
			}
		}
		return out, norm
	}
	return append([]BatchPoseSpec(nil), base4[:]...), norm
}

func IsKnownPoseKey(key string) bool {
	ck := CanonicalPoseKey(key)
	return ck == "jump_hop" || slices.ContainsFunc(allKnownPoseSpecs, func(s BatchPoseSpec) bool { return s.Key == ck })
}

type FootAnchor struct {
	FootY       float64 `json:"footY"`
	FootL       float64 `json:"footL"`
	FootR       float64 `json:"footR"`
	WalkWarning string  `json:"walkWarning,omitempty"`
}

type BatchSliceCell struct {
	Slot          string  `json:"slot"`
	Key           string  `json:"key"`
	Label         string  `json:"label"`
	PreviewBase64 string  `json:"previewBase64"`
	FootY         float64 `json:"footY"`
	FootL         float64 `json:"footL"`
	FootR         float64 `json:"footR"`
}

type CommitPoseEntry struct {
	Key         string `json:"key,omitempty"`
	ImageBase64 string `json:"imageBase64,omitempty"`
}

func (e *CommitPoseEntry) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	if trimmed[0] == '"' {
		e.Key = ""
		return json.Unmarshal(trimmed, &e.ImageBase64)
	}
	var obj struct{ Key, ImageBase64, PNGBase64, ImageDataURL, DataURL string }
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	e.Key, e.ImageBase64 = trimStr(obj.Key), firstNonEmpty(obj.ImageBase64, obj.PNGBase64, obj.ImageDataURL, obj.DataURL)
	return nil
}

type CommitBatchesRequest struct {
	Name, VariantName, PackID, PackName, VariantID, Color string
	Activate, ReplaceAllPoses                             bool
	ClearedKeys                                           []string
	Frames                                                map[string]string
	Poses                                                 []CommitPoseEntry
}

type CatPosesResponse struct {
	OK          bool                  `json:"ok"`
	PackID      string                `json:"packId"`
	VariantID   string                `json:"variantId"`
	Name        string                `json:"name"`
	Color       string                `json:"color"`
	Layout      string                `json:"layout"`
	Frames      map[string]string     `json:"frames"`
	Poses       []string              `json:"poses"`
	Anchors     map[string]FootAnchor `json:"anchors,omitempty"`
	WalkWarning string                `json:"walkWarning"`
	FootY       float64               `json:"footY,omitempty"`
	FootL       float64               `json:"footL,omitempty"`
	FootR       float64               `json:"footR,omitempty"`
}

type TrayMenuItem struct {
	Title    string         `json:"title,omitempty"`
	Action   string         `json:"action,omitempty"`
	Checked  bool           `json:"checked,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	Sep      bool           `json:"sep,omitempty"`
	Submenu  []TrayMenuItem `json:"submenu,omitempty"`
}

func findVariantName(packs []PetPack, pid, vid string) string {
	for _, p := range packs {
		if p.ID == pid {
			for _, v := range p.Variants {
				if v.ID == vid && trimStr(v.Name) != "" {
					return trimStr(v.Name)
				}
			}
		}
	}
	return ""
}

func ResolveActiveCatName(snap AppStateSnapshot) string {
	prim := snap.Settings.PrimaryCat()
	if name := findVariantName(snap.Packs, prim.PackID, prim.VariantID); name != "" {
		return name
	}
	for _, p := range snap.Packs {
		for _, v := range p.Variants {
			if trimStr(v.Name) != "" {
				return trimStr(v.Name)
			}
		}
	}
	return "大黑"
}

func trimStr(s string) string { return strings.TrimSpace(s) }
