package main

import "encoding/json"

const (
	AppVersion       = "2.0.0"
	EngineName       = "meow-go-native"
	DefaultPort      = 17920
	TemplatePackID   = "dahei"
	MaxJSONBodyBytes = 160 * 1024 * 1024

	StandardCellW = 192
	StandardCellH = 208
	FootBaselineY = 200
)

type PetSettings struct {
	PackID               string  `json:"packId"`
	VariantID            string  `json:"variantId"`
	PetHidden            bool    `json:"petHidden"`
	TrayHidden           bool    `json:"trayHidden"`
	Roam                 string  `json:"roam"`
	Temperament          string  `json:"temperament"`
	MainScale            float64 `json:"mainScale"`
	SubagentScale        float64 `json:"subagentScale"`
	ShowTelemetryBar     bool    `json:"showTelemetryBar"`
	ShowSpeechBubble     bool    `json:"showSpeechBubble"`
	ShowStatusPill       bool    `json:"showStatusPill"`
	ShowSubagentHud      bool    `json:"showSubagentHud"`
	ShowSubagentName     bool    `json:"showSubagentName"`
	ShowSubagentProgress bool    `json:"showSubagentProgress"`
	ShowSubagentBar      bool    `json:"showSubagentBar"`
	SoundOn              bool    `json:"soundOn"`
	SafetyGateEnabled    bool    `json:"safetyGateEnabled"`
	InterceptRiskyOnly   bool    `json:"interceptRiskyOnly"`
	InterceptAllCommands bool    `json:"interceptAllCommands"`
	ClickThroughLocked   bool    `json:"clickThroughLocked"`
	ClientFilter         string  `json:"clientFilter"`

	PerchOnWindows       bool `json:"perchOnWindows"`
	PowerSaverFps        int  `json:"powerSaverFps"`
	HydrationMinutes     int  `json:"hydrationMinutes"`
	BedtimeHour          int  `json:"bedtimeHour"`
	GeekCompanionEnabled bool `json:"geekCompanionEnabled"`
}

func DefaultPetSettings() PetSettings {
	return PetSettings{
		PackID: "dahei", VariantID: "dahei", PetHidden: false, TrayHidden: false,
		Roam: "free", Temperament: "daily", MainScale: 1.0, SubagentScale: 0.75,
		ShowTelemetryBar: true, ShowSpeechBubble: true, ShowStatusPill: true,
		ShowSubagentHud: true, ShowSubagentName: true, ShowSubagentProgress: true, ShowSubagentBar: true,
		SoundOn: false, SafetyGateEnabled: true, InterceptRiskyOnly: true, InterceptAllCommands: false,
		ClickThroughLocked: false, ClientFilter: "auto",
		PerchOnWindows: true, PowerSaverFps: 60, HydrationMinutes: 0, BedtimeHour: -1, GeekCompanionEnabled: false,
	}
}

func DefaultSettings() PetSettings { return DefaultPetSettings() }

func (s *PetSettings) Sanitize() {
	s.MainScale = clampFloat(s.MainScale, 0.35, 1.40)
	s.SubagentScale = clampFloat(s.SubagentScale, 0.30, 1.35)
	if s.Roam != "free" && s.Roam != "off" {
		s.Roam = "free"
	}
	switch s.Temperament {
	case "quiet", "daily", "lively":
	default:
		s.Temperament = "daily"
	}
	switch s.ClientFilter {
	case "auto", "antigravity", "codex", "qoder", "workbuddy", "doubao", "standalone":
	default:
		s.ClientFilter = "auto"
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
	PackID               *string  `json:"packId"`
	VariantID            *string  `json:"variantId"`
	PetHidden            *bool    `json:"petHidden"`
	TrayHidden           *bool    `json:"trayHidden"`
	Roam                 *string  `json:"roam"`
	Temperament          *string  `json:"temperament"`
	MainScale            *float64 `json:"mainScale"`
	SubagentScale        *float64 `json:"subagentScale"`
	ShowTelemetryBar     *bool    `json:"showTelemetryBar"`
	ShowSpeechBubble     *bool    `json:"showSpeechBubble"`
	ShowStatusPill       *bool    `json:"showStatusPill"`
	ShowSubagentHud      *bool    `json:"showSubagentHud"`
	ShowSubagentName     *bool    `json:"showSubagentName"`
	ShowSubagentProgress *bool    `json:"showSubagentProgress"`
	ShowSubagentBar      *bool    `json:"showSubagentBar"`
	SoundOn              *bool    `json:"soundOn"`
	SafetyGateEnabled    *bool    `json:"safetyGateEnabled"`
	InterceptRiskyOnly   *bool    `json:"interceptRiskyOnly"`
	InterceptAllCommands *bool    `json:"interceptAllCommands"`
	ClickThroughLocked   *bool    `json:"clickThroughLocked"`
	ClientFilter         *string  `json:"clientFilter"`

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
	if p.SubagentScale != nil {
		t.SubagentScale = *p.SubagentScale
	}
	if p.ShowTelemetryBar != nil {
		t.ShowTelemetryBar = *p.ShowTelemetryBar
	}
	if p.ShowSpeechBubble != nil {
		t.ShowSpeechBubble = *p.ShowSpeechBubble
	}
	if p.ShowStatusPill != nil {
		t.ShowStatusPill = *p.ShowStatusPill
	}
	if p.ShowSubagentHud != nil {
		t.ShowSubagentHud = *p.ShowSubagentHud
	}
	if p.ShowSubagentName != nil {
		t.ShowSubagentName = *p.ShowSubagentName
	}
	if p.ShowSubagentProgress != nil {
		t.ShowSubagentProgress = *p.ShowSubagentProgress
	}
	if p.ShowSubagentBar != nil {
		t.ShowSubagentBar = *p.ShowSubagentBar
	}
	if p.SoundOn != nil {
		t.SoundOn = *p.SoundOn
	}
	if p.SafetyGateEnabled != nil {
		t.SafetyGateEnabled = *p.SafetyGateEnabled
	}
	if p.InterceptRiskyOnly != nil {
		t.InterceptRiskyOnly = *p.InterceptRiskyOnly
	}
	if p.InterceptAllCommands != nil {
		t.InterceptAllCommands = *p.InterceptAllCommands
	}
	if p.ClickThroughLocked != nil {
		t.ClickThroughLocked = *p.ClickThroughLocked
	}
	if p.ClientFilter != nil {
		t.ClientFilter = *p.ClientFilter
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
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Thumb       string `json:"thumb,omitempty"`
	Asset       string `json:"asset"`
	Layout      string `json:"layout"`
	FrameWidth  int    `json:"frameWidth"`
	FrameHeight int    `json:"frameHeight"`
	Cols        int    `json:"cols"`
	Rows        int    `json:"rows"`
	Asymmetric  bool   `json:"asymmetric,omitempty"`
	ThumbURL    string `json:"thumbUrl,omitempty"`
	AssetURL    string `json:"assetUrl,omitempty"`
}

func (v PetVariant) StrippedForDisk() PetVariant {
	v.ThumbURL, v.AssetURL = "", ""
	return v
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
		v.AssetURL = prefix + "/" + trimLeadingSlash(v.Asset)
		if v.Thumb != "" {
			v.ThumbURL = prefix + "/" + trimLeadingSlash(v.Thumb)
		} else {
			v.ThumbURL = v.AssetURL
		}
		out.Variants[i] = v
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

type TelemetryInfo struct {
	ContextUsed      int     `json:"contextUsed"`
	ContextLimit     int     `json:"contextLimit"`
	ContextPercent   float64 `json:"contextPercent"`
	Compacted        bool    `json:"compacted"`
	StreamTokPerSec  float64 `json:"streamTokPerSec"`
	OverallTokPerSec float64 `json:"overallTokPerSec"`
	OutputTokens     int     `json:"outputTokens"`
	InputTokens      int     `json:"inputTokens"`
	CacheReadTokens  int     `json:"cacheReadTokens"`
	TtftSec          float64 `json:"ttftSec"`
}

type TelemetryPatch struct {
	ContextUsed      *int     `json:"contextUsed"`
	ContextLimit     *int     `json:"contextLimit"`
	ContextPercent   *float64 `json:"contextPercent"`
	Compacted        *bool    `json:"compacted"`
	StreamTokPerSec  *float64 `json:"streamTokPerSec"`
	OverallTokPerSec *float64 `json:"overallTokPerSec"`
	OutputTokens     *int     `json:"outputTokens"`
	InputTokens      *int     `json:"inputTokens"`
	CacheReadTokens  *int     `json:"cacheReadTokens"`
	TtftSec          *float64 `json:"ttftSec"`
}

func (p TelemetryPatch) Apply(t *TelemetryInfo) {
	if p.ContextUsed != nil {
		t.ContextUsed = *p.ContextUsed
	}
	if p.ContextLimit != nil {
		t.ContextLimit = *p.ContextLimit
	}
	if p.ContextPercent != nil {
		t.ContextPercent = *p.ContextPercent
	} else if t.ContextLimit > 0 {
		t.ContextPercent = float64(t.ContextUsed) / float64(t.ContextLimit) * 100.0
	}
	if p.Compacted != nil {
		t.Compacted = *p.Compacted
	}
	if p.StreamTokPerSec != nil {
		t.StreamTokPerSec = *p.StreamTokPerSec
	}
	if p.OverallTokPerSec != nil {
		t.OverallTokPerSec = *p.OverallTokPerSec
	}
	if p.OutputTokens != nil {
		t.OutputTokens = *p.OutputTokens
	}
	if p.InputTokens != nil {
		t.InputTokens = *p.InputTokens
	}
	if p.CacheReadTokens != nil {
		t.CacheReadTokens = *p.CacheReadTokens
	}
	if p.TtftSec != nil {
		t.TtftSec = *p.TtftSec
	}
}

type SubagentItem struct {
	ID              string  `json:"id"`
	Name            string  `json:"name,omitempty"`
	Role            string  `json:"role"`
	Status          string  `json:"status"`
	Source          string  `json:"source,omitempty"`
	SlotIndex       *int    `json:"slotIndex,omitempty"`
	ProgressText    string  `json:"progressText,omitempty"`
	ProgressPercent *int    `json:"progressPercent,omitempty"`
	StartedAt       float64 `json:"startedAt,omitempty"`
	UpdatedAt       float64 `json:"updatedAt,omitempty"`
}

type PetEvent struct {
	Source       string          `json:"source"`
	Event        string          `json:"event"`
	Status       string          `json:"status"`
	Badge        string          `json:"badge"`
	Text         string          `json:"text"`
	ThinkingText string          `json:"thinkingText"`
	Expression   string          `json:"expression"`
	Motion       string          `json:"motion"`
	WorkHint     string          `json:"workHint"`
	ToolName     string          `json:"toolName"`
	ToolArgs     json.RawMessage `json:"toolArgs,omitempty"`
	Subagent     *SubagentItem   `json:"subagent,omitempty"`
	Telemetry    *TelemetryPatch `json:"telemetry,omitempty"`
}

type ApprovalRequest struct {
	ID         string  `json:"id"`
	Command    string  `json:"command"`
	Title      string  `json:"title,omitempty"`
	Summary    string  `json:"summary,omitempty"`
	ToolName   string  `json:"toolName,omitempty"`
	Source     string  `json:"source,omitempty"`
	RiskReason string  `json:"riskReason,omitempty"`
	CreatedAt  float64 `json:"createdAt"`
	TimeoutSec float64 `json:"timeoutSec"`
}

type ApprovalRequestInput struct {
	ID         string  `json:"id"`
	Command    string  `json:"command"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	ToolName   string  `json:"toolName"`
	Source     string  `json:"source"`
	RiskReason string  `json:"riskReason"`
	TimeoutSec float64 `json:"timeoutSec"`
	TimeoutMs  float64 `json:"timeoutMs"`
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
	UptimeSec    int    `json:"uptimeSec"`
}

type AppStateSnapshot struct {
	OK               bool              `json:"ok"`
	Settings         PetSettings       `json:"settings"`
	Packs            []PetPack         `json:"packs"`
	ActivePack       *PetPack          `json:"activePack,omitempty"`
	Status           string            `json:"status"`
	Badge            string            `json:"badge,omitempty"`
	ThinkingText     string            `json:"thinkingText,omitempty"`
	SpeechText       string            `json:"speechText,omitempty"`
	ClientSource     string            `json:"clientSource"`
	Telemetry        TelemetryInfo     `json:"telemetry"`
	Subagents        []SubagentItem    `json:"subagents"`
	PendingApprovals []ApprovalRequest `json:"pendingApprovals"`
}

type RenderSnapshot struct {
	Settings     PetSettings
	Status       string
	Badge        string
	ThinkingText string
	SpeechText   string
	Telemetry    TelemetryInfo
	Subagents    []SubagentItem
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
	DX                int    `json:"dx"`
	DY                int    `json:"dy"`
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
	{BatchIndex: 1, Slot: "右上", Key: "idle_blink", Label: "正面温柔眨眼（闭眼/半眯）"},
	{BatchIndex: 1, Slot: "左下", Key: "walk_right", Label: "向右走侧身"},
	{BatchIndex: 1, Slot: "右下", Key: "walk_left", Label: "向左走侧身"},
	{BatchIndex: 2, Slot: "左上", Key: "wave", Label: "举爪招手打招呼"},
	{BatchIndex: 2, Slot: "右上", Key: "jump", Label: "蓄力跃起腾空跳"},
	{BatchIndex: 2, Slot: "左下", Key: "hold", Label: "被拎起后颈自然垂挂"},
	{BatchIndex: 2, Slot: "右下", Key: "tilt", Label: "晕眩/困惑歪头"},
	{BatchIndex: 3, Slot: "左上", Key: "sleep", Label: "蜷缩安静趴睡（闭眼）"},
	{BatchIndex: 3, Slot: "右上", Key: "yarn", Label: "开心扑玩毛线球"},
	{BatchIndex: 3, Slot: "左下", Key: "read", Label: "低头专注审阅"},
	{BatchIndex: 3, Slot: "右下", Key: "gaze", Label: "抬头/侧望好奇"},
}

func NormalizeBatchIndex(idx int) int {
	if idx <= 1 {
		return 1
	}
	if idx >= 3 {
		return 3
	}
	return 2
}

func BatchPoseSpecsForIndex(batchIndex int) ([4]BatchPoseSpec, int) {
	norm := NormalizeBatchIndex(batchIndex)
	base := (norm - 1) * 4
	var out [4]BatchPoseSpec
	copy(out[:], AllBatchPoseSpecs[base:base+4])
	return out, norm
}

func IsKnownPoseKey(key string) bool {
	for _, spec := range AllBatchPoseSpecs {
		if spec.Key == key {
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

type CommitBatchesRequest struct {
	Name        string            `json:"name"`
	VariantName string            `json:"variantName,omitempty"`
	PackID      string            `json:"packId"`
	PackName    string            `json:"packName"`
	VariantID   string            `json:"variantId"`
	Color       string            `json:"color"`
	Activate    bool              `json:"activate"`
	Frames      map[string]string `json:"frames"`
	Poses       []string          `json:"poses,omitempty"`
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

func NearestMainScaleTier(scale float64) int {
	if scale <= 0 {
		return 1
	}
	if scale < 0.875 {
		return 0
	}
	if scale >= 1.125 {
		return 2
	}
	return 1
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

	scaleTier := NearestMainScaleTier(st.MainScale)
	scaleSub := []TrayMenuItem{
		{Title: "小 (75%)", Action: "scale:0.75", Checked: scaleTier == 0},
		{Title: "标准 (100%)", Action: "scale:1.00", Checked: scaleTier == 1},
		{Title: "大 (125%)", Action: "scale:1.25", Checked: scaleTier == 2},
	}

	hideTitle := "隐藏桌面猫咪"
	if st.PetHidden {
		hideTitle = "显示桌面猫咪"
	}

	return []TrayMenuItem{
		{Title: "切换猫咪", Submenu: catSub},
		{Title: "猫咪体型", Submenu: scaleSub},
		{Title: "打开猫咪工坊…", Action: "open_workshop"},
		{Sep: true},
		{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		{Title: hideTitle, Action: "toggle_hide"},
		{Title: "回到桌角", Action: "reset_pos"},
		{Sep: true},
		{Title: "退出 MeowPet", Action: "quit"},
	}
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
