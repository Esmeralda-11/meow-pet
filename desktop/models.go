package main

import (
	"bytes"
	"encoding/json"
)

var AppVersion = "2.0.0"

const (
	EngineName       = "meow-go-native"
	DefaultPort      = 17920
	TemplatePackID   = "dahei"
	MaxJSONBodyBytes = 160 * 1024 * 1024

	StandardCellW = 192
	StandardCellH = 208
	FootBaselineY = 200
)

type PetSettings struct {
	PackID             string  `json:"packId"`
	VariantID          string  `json:"variantId"`
	PetHidden          bool    `json:"petHidden"`
	TrayHidden         bool    `json:"trayHidden"`
	Roam               string  `json:"roam"`
	Temperament        string  `json:"temperament"`
	MainScale          float64 `json:"mainScale"`
	ShowSpeechBubble   bool    `json:"showSpeechBubble"`
	ShowStatusPill     bool    `json:"showStatusPill"`
	SoundOn            bool    `json:"soundOn"`
	ClickThroughLocked bool    `json:"clickThroughLocked"`

	SettingsVersion      int  `json:"settingsVersion,omitempty"`
	PerchOnWindows       bool `json:"perchOnWindows"`
	PowerSaverFps        int  `json:"powerSaverFps"`
	HydrationMinutes     int  `json:"hydrationMinutes"`
	BedtimeHour          int  `json:"bedtimeHour"`
	GeekCompanionEnabled bool `json:"geekCompanionEnabled"`
}

func DefaultPetSettings() PetSettings {
	return PetSettings{
		PackID: "dahei", VariantID: "dahei", PetHidden: false, TrayHidden: false,
		Roam: "free", Temperament: "daily", MainScale: 1.0,
		ShowSpeechBubble: true, ShowStatusPill: false,
		SoundOn: false, ClickThroughLocked: false,
		SettingsVersion: 2, PerchOnWindows: true, PowerSaverFps: 60, HydrationMinutes: 0, BedtimeHour: -1, GeekCompanionEnabled: true,
	}
}

func DefaultSettings() PetSettings { return DefaultPetSettings() }

func (s *PetSettings) Sanitize() {
	if s.SettingsVersion < 2 {
		s.SettingsVersion = 2
	}
	s.MainScale = clampFloat(s.MainScale, 0.35, 1.40)
	if s.Roam != "free" && s.Roam != "off" {
		s.Roam = "free"
	}
	switch s.Temperament {
	case "quiet", "daily", "lively":
	default:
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
	if trimStr(s.PackID) == "" {
		s.PackID = "dahei"
	} else {
		s.PackID = trimStr(s.PackID)
	}
	if trimStr(s.VariantID) == "" {
		s.VariantID = "dahei"
	} else {
		s.VariantID = trimStr(s.VariantID)
	}
}

type PetSettingsPatch struct {
	PackID             *string  `json:"packId"`
	VariantID          *string  `json:"variantId"`
	PetHidden          *bool    `json:"petHidden"`
	TrayHidden         *bool    `json:"trayHidden"`
	Roam               *string  `json:"roam"`
	Temperament        *string  `json:"temperament"`
	MainScale          *float64 `json:"mainScale"`
	ShowSpeechBubble   *bool    `json:"showSpeechBubble"`
	ShowStatusPill     *bool    `json:"showStatusPill"`
	SoundOn            *bool    `json:"soundOn"`
	ClickThroughLocked *bool    `json:"clickThroughLocked"`

	PerchOnWindows       *bool `json:"perchOnWindows"`
	PowerSaverFps        *int  `json:"powerSaverFps"`
	HydrationMinutes     *int  `json:"hydrationMinutes"`
	BedtimeHour          *int  `json:"bedtimeHour"`
	GeekCompanionEnabled *bool `json:"geekCompanionEnabled"`
}

func (p PetSettingsPatch) Apply(t *PetSettings) {
	if p.PackID != nil {
		t.PackID = *p.PackID
	}
	if p.VariantID != nil {
		t.VariantID = *p.VariantID
	}
	if p.PetHidden != nil {
		t.PetHidden = *p.PetHidden
	}
	if p.TrayHidden != nil {
		t.TrayHidden = *p.TrayHidden
	}
	if p.Roam != nil {
		t.Roam = *p.Roam
	}
	if p.Temperament != nil {
		t.Temperament = *p.Temperament
	}
	if p.MainScale != nil {
		t.MainScale = *p.MainScale
	}
	if p.ShowSpeechBubble != nil {
		t.ShowSpeechBubble = *p.ShowSpeechBubble
	}
	if p.ShowStatusPill != nil {
		t.ShowStatusPill = *p.ShowStatusPill
	}
	if p.SoundOn != nil {
		t.SoundOn = *p.SoundOn
	}
	if p.ClickThroughLocked != nil {
		t.ClickThroughLocked = *p.ClickThroughLocked
	}
	if p.PerchOnWindows != nil {
		t.PerchOnWindows = *p.PerchOnWindows
	}
	if p.PowerSaverFps != nil {
		t.PowerSaverFps = *p.PowerSaverFps
	}
	if p.HydrationMinutes != nil {
		t.HydrationMinutes = *p.HydrationMinutes
	}
	if p.BedtimeHour != nil {
		t.BedtimeHour = *p.BedtimeHour
	}
	if p.GeekCompanionEnabled != nil {
		t.GeekCompanionEnabled = *p.GeekCompanionEnabled
	}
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
		cp := make([]string, len(v.ProvidedPoses))
		copy(cp, v.ProvidedPoses)
		v.ProvidedPoses = cp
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
	SlotLabel      string       `json:"slotLabel,omitempty"`
	Type           string       `json:"type"`
	IsTemplate     bool         `json:"isTemplate,omitempty"`
	DefaultVariant string       `json:"defaultVariant"`
	Variants       []PetVariant `json:"variants"`
}

func (p PetPack) EnrichedForAPI() PetPack {
	prefix := "/local-packs/" + p.ID
	if p.IsTemplate {
		prefix = "/templates/" + p.ID
	}
	out := p
	out.Variants = make([]PetVariant, len(p.Variants))
	for i, v := range p.Variants {
		vc := v.Clone()
		vc.AssetURL = prefix + "/" + trimLeadingSlash(vc.Asset)
		if vc.Thumb != "" {
			vc.ThumbURL = prefix + "/" + trimLeadingSlash(vc.Thumb)
		} else {
			vc.ThumbURL = vc.AssetURL
		}
		out.Variants[i] = vc
	}
	return out
}

func (p PetPack) StrippedForDisk() PetPack {
	out := p
	out.IsTemplate = false
	out.Variants = make([]PetVariant, len(p.Variants))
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
	Expression       string          `json:"expression"`
	Motion           string          `json:"motion"`
	WorkHint         string          `json:"workHint"`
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
	Valid bool
	Left  float64
	Right float64
	TopY  float64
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
	ActivePack   *PetPack           `json:"activePack,omitempty"`
	Status       string             `json:"status"`
	Badge        string             `json:"badge,omitempty"`
	ThinkingText string             `json:"thinkingText,omitempty"`
	SpeechText   string             `json:"speechText,omitempty"`
	ClientSource string             `json:"clientSource"`
	EventSeq     uint64             `json:"eventSeq"`
	Attention    AttentionCardState `json:"attention"`
}

type RenderSnapshot struct {
	Settings     PetSettings
	Status       string
	Badge        string
	ThinkingText string
	SpeechText   string
	EventSeq     uint64
	Attention    AttentionCardState
	ShouldChime  bool
}

type PackManageRequest struct {
	PackID         string `json:"packId"`
	VariantID      string `json:"variantId"`
	Name           string `json:"name"`
	VariantName    string `json:"variantName"`
	TargetPackID   string `json:"targetPackId"`
	TargetPackName string `json:"targetPackName"`
}

type MoveResult struct {
	FromPackID    string `json:"fromPackId"`
	FromVariantID string `json:"fromVariantId"`
	ToPackID      string `json:"toPackId"`
	ToVariantID   string `json:"toVariantId"`
}

type ImportSingleCatRequest struct {
	Name        string `json:"name"`
	VariantID   string `json:"variantId"`
	PackID      string `json:"packId"`
	PackName    string `json:"packName"`
	Color       string `json:"color"`
	ImageBase64 string `json:"imageBase64"`
	Activate    bool   `json:"activate"`
}

type ImportSpriteRequest struct {
	PackID            string `json:"packId"`
	PackName          string `json:"packName"`
	VariantID         string `json:"variantId"`
	Name              string `json:"name"`
	VariantName       string `json:"variantName"`
	Color             string `json:"color"`
	Layout            string `json:"layout"`
	FrameWidth        int    `json:"frameWidth"`
	FrameHeight       int    `json:"frameHeight"`
	Cols              int    `json:"cols"`
	Rows              int    `json:"rows"`
	Asymmetric        bool   `json:"asymmetric"`
	WalkFrames        int    `json:"walkFrames,omitempty"`
	JumpFrames        int    `json:"jumpFrames,omitempty"`
	DirectionalJump   bool   `json:"directionalJump,omitempty"`
	FrontJump         bool   `json:"frontJump,omitempty"`
	SingleImage       bool   `json:"singleImage,omitempty"`
	PNGBase64         string `json:"pngBase64"`
	ImageBase64       string `json:"imageBase64"`
	SpritesheetBase64 string `json:"spritesheetBase64"`
	ThumbBase64       string `json:"thumbBase64"`
	Activate          bool   `json:"activate"`
}

type EditFrameRequest struct {
	PackID            string `json:"packId"`
	VariantID         string `json:"variantId"`
	Row               int    `json:"row"`
	Col               int    `json:"col"`
	Action            string `json:"action"`
	PNGBase64         string `json:"pngBase64"`
	ImageDataURL      string `json:"imageDataUrl"`
	SpritesheetBase64 string `json:"spritesheetBase64"`
	ThumbBase64       string `json:"thumbBase64"`
}

type BatchPoseSpec struct {
	BatchIndex int    `json:"batchIndex"`
	Slot       string `json:"slot"`
	Key        string `json:"key"`
	Label      string `json:"label"`
}

var AllBatchPoseSpecs = [12]BatchPoseSpec{
	{BatchIndex: 1, Slot: "左上", Key: "idle_open", Label: "正面端坐待机（睁眼）"},
	{BatchIndex: 1, Slot: "右上", Key: "idle_blink", Label: "正面自然眨眼（平静轻闭）"},
	{BatchIndex: 1, Slot: "左下", Key: "read", Label: "安静趴卧专注陪伴"},
	{BatchIndex: 1, Slot: "右下", Key: "sleep", Label: "蜷缩安静熟睡（闭眼）"},
	{BatchIndex: 2, Slot: "左上", Key: "wave", Label: "正面眯眼呼噜（惬意轻眯）"},
	{BatchIndex: 2, Slot: "右上", Key: "jump", Label: "欢快轻盈小跳跃起"},
	{BatchIndex: 2, Slot: "左下", Key: "hold", Label: "正面悬空拎起垂挂"},
	{BatchIndex: 2, Slot: "右下", Key: "tilt", Label: "晕眩/困惑歪头"},
	{BatchIndex: 3, Slot: "左上", Key: "walk_right_0", Label: "向右走步态 1"},
	{BatchIndex: 3, Slot: "右上", Key: "walk_right_1", Label: "向右走步态 2"},
	{BatchIndex: 3, Slot: "左下", Key: "walk_right_2", Label: "向右走步态 3"},
	{BatchIndex: 3, Slot: "右下", Key: "walk_right_3", Label: "向右走步态 4"},
}

// ExtendedWalkPoseSpecs 为 4×2 八格追蝴蝶轻跑的后 4 帧（第 5~8 帧），兼容旧版 4 格猫包并支持原生 8 帧丝滑步态。
var ExtendedWalkPoseSpecs = [8]BatchPoseSpec{
	{BatchIndex: 3, Slot: "下排1", Key: "walk_right_4", Label: "向右走步态 5"},
	{BatchIndex: 3, Slot: "下排2", Key: "walk_right_5", Label: "向右走步态 6"},
	{BatchIndex: 3, Slot: "下排3", Key: "walk_right_6", Label: "向右走步态 7"},
	{BatchIndex: 3, Slot: "下排4", Key: "walk_right_7", Label: "向右走步态 8"},
	{BatchIndex: 7, Slot: "下排1", Key: "walk_left_4", Label: "向左走步态 5"},
	{BatchIndex: 7, Slot: "下排2", Key: "walk_left_5", Label: "向左走步态 6"},
	{BatchIndex: 7, Slot: "下排3", Key: "walk_left_6", Label: "向左走步态 7"},
	{BatchIndex: 7, Slot: "下排4", Key: "walk_left_7", Label: "向左走步态 8"},
}

var OptionalBatchPoseSpecs = [20]BatchPoseSpec{
	{BatchIndex: 4, Slot: "左上", Key: "yarn_0", Label: "玩毛线蓄力"},
	{BatchIndex: 4, Slot: "右上", Key: "yarn_1", Label: "玩毛线快拍"},
	{BatchIndex: 4, Slot: "左下", Key: "yarn_2", Label: "玩毛线扑抓"},
	{BatchIndex: 4, Slot: "右下", Key: "yarn_3", Label: "玩毛线搂回"},
	{BatchIndex: 5, Slot: "左上", Key: "gaze_up", Label: "向上好奇张望"},
	{BatchIndex: 5, Slot: "右上", Key: "gaze_right", Label: "向右好奇张望"},
	{BatchIndex: 5, Slot: "左下", Key: "gaze_down", Label: "向下好奇张望"},
	{BatchIndex: 5, Slot: "右下", Key: "gaze_left", Label: "向左好奇张望"},
	{BatchIndex: 6, Slot: "左上", Key: "gaze_ur", Label: "向右上斜望"},
	{BatchIndex: 6, Slot: "右上", Key: "gaze_dr", Label: "向右下斜望"},
	{BatchIndex: 6, Slot: "左下", Key: "gaze_dl", Label: "向左下斜望"},
	{BatchIndex: 6, Slot: "右下", Key: "gaze_ul", Label: "向左上斜望"},
	{BatchIndex: 7, Slot: "左上", Key: "walk_left_0", Label: "向左走步态 1"},
	{BatchIndex: 7, Slot: "右上", Key: "walk_left_1", Label: "向左走步态 2"},
	{BatchIndex: 7, Slot: "左下", Key: "walk_left_2", Label: "向左走步态 3"},
	{BatchIndex: 7, Slot: "右下", Key: "walk_left_3", Label: "向左走步态 4"},
	{BatchIndex: 8, Slot: "左上", Key: "jump_rise", Label: "起跳上升"},
	{BatchIndex: 8, Slot: "右上", Key: "jump_apex", Label: "空中滞空"},
	{BatchIndex: 8, Slot: "左下", Key: "jump_fall", Label: "优雅扑落"},
	{BatchIndex: 8, Slot: "右下", Key: "jump_land", Label: "稳健落地"},
}

var LegacyPoseKeyAliases = map[string]string{
	"walk_right":  "walk_right_0",
	"walk_left":   "walk_left_0",
	"yarn":        "yarn_0",
	"gaze":        "gaze_up",
	"jump_crouch": "jump_rise",
	"jump_leap":   "jump_apex",
	"jump_right":  "jump_apex",
	"jump_left":   "jump_fall",
}

func CanonicalPoseKey(key string) string {
	k := trimStr(key)
	if mapped, ok := LegacyPoseKeyAliases[k]; ok {
		return mapped
	}
	return k
}

func NormalizeBatchIndex(idx int) int {
	if idx <= 1 {
		return 1
	}
	if idx >= 8 {
		return 8
	}
	return idx
}

func BatchPoseSpecsForIndex(batchIndex int) ([4]BatchPoseSpec, int) {
	norm := NormalizeBatchIndex(batchIndex)
	var out [4]BatchPoseSpec
	if norm <= 3 {
		base := (norm - 1) * 4
		copy(out[:], AllBatchPoseSpecs[base:base+4])
	} else {
		base := (norm - 4) * 4
		copy(out[:], OptionalBatchPoseSpecs[base:base+4])
	}
	return out, norm
}

func BatchPoseSpecsSliceForIndex(batchIndex int, wantCount int) ([]BatchPoseSpec, int) {
	base4, norm := BatchPoseSpecsForIndex(batchIndex)
	if wantCount >= 8 && (norm == 3 || norm == 7) {
		out := make([]BatchPoseSpec, 0, 8)
		slots := [4]string{"上排1", "上排2", "上排3", "上排4"}
		for i, sp := range base4 {
			sp.Slot = slots[i]
			out = append(out, sp)
		}
		for _, sp := range ExtendedWalkPoseSpecs {
			if sp.BatchIndex == norm {
				out = append(out, sp)
			}
		}
		return out, norm
	}
	out := make([]BatchPoseSpec, 4)
	copy(out, base4[:])
	return out, norm
}

func IsKnownPoseKey(key string) bool {
	ck := CanonicalPoseKey(key)
	if ck == "jump_hop" {
		return true
	}
	for _, spec := range AllBatchPoseSpecs {
		if spec.Key == ck {
			return true
		}
	}
	for _, spec := range OptionalBatchPoseSpecs {
		if spec.Key == ck {
			return true
		}
	}
	for _, spec := range ExtendedWalkPoseSpecs {
		if spec.Key == ck {
			return true
		}
	}
	return false
}

type BatchSliceCell struct {
	Slot          string `json:"slot"`
	Key           string `json:"key"`
	Label         string `json:"label"`
	PreviewBase64 string `json:"previewBase64"`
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
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		e.Key, e.ImageBase64 = "", s
		return nil
	}
	var obj struct {
		Key          string `json:"key"`
		ImageBase64  string `json:"imageBase64"`
		PNGBase64    string `json:"pngBase64"`
		ImageDataURL string `json:"imageDataUrl"`
		DataURL      string `json:"dataUrl"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	e.Key = trimStr(obj.Key)
	e.ImageBase64 = firstNonEmpty(obj.ImageBase64, obj.PNGBase64, obj.ImageDataURL, obj.DataURL)
	return nil
}

type CommitBatchesRequest struct {
	Name              string            `json:"name"`
	VariantName       string            `json:"variantName,omitempty"`
	PackID            string            `json:"packId"`
	PackName          string            `json:"packName"`
	VariantID         string            `json:"variantId"`
	Color             string            `json:"color"`
	Activate          bool              `json:"activate"`
	SkipAutoNormalize bool              `json:"skipAutoNormalize,omitempty"`
	ReplaceAllPoses   bool              `json:"replaceAllPoses,omitempty"`
	ClearedKeys       []string          `json:"clearedKeys,omitempty"`
	Frames            map[string]string `json:"frames"`
	Poses             []CommitPoseEntry `json:"poses,omitempty"`
}

type CatPosesResponse struct {
	OK        bool              `json:"ok"`
	PackID    string            `json:"packId"`
	VariantID string            `json:"variantId"`
	Name      string            `json:"name"`
	Color     string            `json:"color"`
	Layout    string            `json:"layout"`
	Frames    map[string]string `json:"frames"`
	Poses     []string          `json:"poses"`
}

type TrayMenuItem struct {
	Title    string         `json:"title,omitempty"`
	Action   string         `json:"action,omitempty"`
	Checked  bool           `json:"checked,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	Sep      bool           `json:"sep,omitempty"`
	Submenu  []TrayMenuItem `json:"submenu,omitempty"`
}

func ResolveActiveCatName(snap AppStateSnapshot) string {
	for _, p := range snap.Packs {
		if p.ID == snap.Settings.PackID {
			for _, v := range p.Variants {
				if v.ID == snap.Settings.VariantID && trimStr(v.Name) != "" {
					return trimStr(v.Name)
				}
			}
		}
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

func BuildTrayMenuItems(snap AppStateSnapshot) []TrayMenuItem {
	st := snap.Settings
	var catSub []TrayMenuItem
	for pi, p := range snap.Packs {
		if pi > 0 {
			catSub = append(catSub, TrayMenuItem{Sep: true})
		}
		grpTitle := trimStr(p.SlotLabel)
		if grpTitle == "" {
			grpTitle = trimStr(p.Name)
		}
		if grpTitle == "" {
			grpTitle = p.ID
		}
		catSub = append(catSub, TrayMenuItem{Title: grpTitle, Disabled: true})
		for _, v := range p.Variants {
			catSub = append(catSub, TrayMenuItem{
				Title:   v.Name,
				Action:  "cat:" + p.ID + "/" + v.ID,
				Checked: p.ID == st.PackID && v.ID == st.VariantID,
			})
		}
	}

	hideTitle := "隐藏桌面猫咪"
	if st.PetHidden {
		hideTitle = "显示桌面猫咪"
	}

	items := make([]TrayMenuItem, 0, 10)
	items = append(items,
		TrayMenuItem{Title: "切换猫咪", Submenu: catSub},
		TrayMenuItem{Title: "打开猫咪工坊…", Action: "open_workshop"},
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		TrayMenuItem{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		TrayMenuItem{Title: hideTitle, Action: "toggle_hide"},
		TrayMenuItem{Title: "回到桌角", Action: "reset_pos"},
	)
	if st.ClickThroughLocked {
		items = append(items, TrayMenuItem{Title: "解除鼠标穿透锁定", Action: "unlock_click_through"})
	}
	if snap.Update != nil && snap.Update.HasUpdate && !snap.Update.Dismissed && trimStr(snap.Update.LatestVersion) != "" {
		items = append(items, TrayMenuItem{
			Title:  "发现新版本 v" + trimStr(snap.Update.LatestVersion) + "…",
			Action: "open_update",
		})
	}
	items = append(items,
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "退出 MeowPet", Action: "quit"},
	)
	return items
}

func trimStr(s string) string {
	i, j := 0, len(s)
	for i < j && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	for j > i && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\r' || s[j-1] == '\n') {
		j--
	}
	return s[i:j]
}

func trimLeadingSlash(s string) string {
	for len(s) > 0 && s[0] == '/' {
		s = s[1:]
	}
	return s
}
