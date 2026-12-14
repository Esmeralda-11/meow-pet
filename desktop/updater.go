package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultUpdateAPIEndpoint = "https://api.github.com/repos/Esmeralda-11/meow-pet/releases/latest"
	OfficialReleasesPageURL  = "https://github.com/Esmeralda-11/meow-pet/releases/latest"
	UpdateCheckTimeout       = 8 * time.Second
	UpdateCheckCooldown      = 24 * time.Hour
	UpdateStateFilename      = "update-state.json"
	maxReleaseSummaryRunes   = 160
)

type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	HasUpdate      bool   `json:"hasUpdate"`
	Dismissed      bool   `json:"dismissed,omitempty"`
	ReleaseName    string `json:"releaseName,omitempty"`
	ReleaseNotes   string `json:"releaseNotes,omitempty"`
	ReleaseURL     string `json:"releaseUrl,omitempty"`
	DownloadURL    string `json:"downloadUrl,omitempty"`
	PublishedAt    string `json:"publishedAt,omitempty"`
	CheckedAt      string `json:"checkedAt,omitempty"`
	Status         string `json:"status"` // "idle" | "checking" | "up_to_date" | "available" | "no_release" | "error"
	Error          string `json:"error,omitempty"`
}

type persistedUpdateState struct {
	LastCheckedUnix  int64  `json:"lastCheckedUnix"`
	LatestVersion    string `json:"latestVersion,omitempty"`
	ReleaseName      string `json:"releaseName,omitempty"`
	ReleaseNotes     string `json:"releaseNotes,omitempty"`
	ReleaseURL       string `json:"releaseUrl,omitempty"`
	DownloadURL      string `json:"downloadUrl,omitempty"`
	PublishedAt      string `json:"publishedAt,omitempty"`
	DismissedVersion string `json:"dismissedVersion,omitempty"`
	NotifiedVersion  string `json:"notifiedVersion,omitempty"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubReleasePayload struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	HTMLURL     string               `json:"html_url"`
	Draft       bool                 `json:"draft"`
	Prerelease  bool                 `json:"prerelease"`
	PublishedAt string               `json:"published_at"`
	Assets      []githubReleaseAsset `json:"assets"`
}

type parsedSemver struct {
	nums  []int
	pre   []string
	valid bool
}

func NormalizeVersionString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = strings.TrimSpace(s[1:])
	}
	if plus := strings.IndexByte(s, '+'); plus >= 0 {
		s = strings.TrimSpace(s[:plus])
	}
	return s
}

func isValidPrereleaseSegment(seg string) bool {
	if seg == "" {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		isAlphaNum := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
		if !isAlphaNum {
			return false
		}
	}
	return true
}

func parseSemver(raw string) parsedSemver {
	s := NormalizeVersionString(raw)
	if s == "" || len(s) > 64 {
		return parsedSemver{}
	}
	corePart := s
	var preParts []string
	if dash := strings.IndexByte(s, '-'); dash >= 0 {
		corePart = s[:dash]
		preStr := strings.TrimSpace(s[dash+1:])
		if preStr == "" {
			return parsedSemver{}
		}
		preParts = strings.Split(preStr, ".")
		for _, seg := range preParts {
			if !isValidPrereleaseSegment(seg) {
				return parsedSemver{}
			}
		}
	}
	if corePart == "" {
		return parsedSemver{}
	}
	rawSegs := strings.Split(corePart, ".")
	nums := make([]int, 0, maxInt(3, len(rawSegs)))
	for _, seg := range rawSegs {
		if seg == "" {
			return parsedSemver{}
		}
		for i := 0; i < len(seg); i++ {
			if seg[i] < '0' || seg[i] > '9' {
				return parsedSemver{}
			}
		}
		n, err := strconv.Atoi(seg)
		if err != nil || n < 0 {
			return parsedSemver{}
		}
		nums = append(nums, n)
	}
	for len(nums) < 3 {
		nums = append(nums, 0)
	}
	return parsedSemver{nums: nums, pre: preParts, valid: true}
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareDigitsStrings(a, b string) int {
	ta := strings.TrimLeft(a, "0")
	tb := strings.TrimLeft(b, "0")
	if len(ta) != len(tb) {
		if len(ta) > len(tb) {
			return 1
		}
		return -1
	}
	if ta == tb {
		return 0
	}
	if ta > tb {
		return 1
	}
	return -1
}

// CompareSemver 对比两个语义化版本号（支持可选 v 前缀、二段如 2.1 与预发布后缀如 v2.1.0-beta.1；稳定版 > 同号预发布版）。
func CompareSemver(a, b string) int {
	pa, pb := parseSemver(a), parseSemver(b)
	if !pa.valid && !pb.valid {
		na, nb := NormalizeVersionString(a), NormalizeVersionString(b)
		switch {
		case na > nb:
			return 1
		case na < nb:
			return -1
		default:
			return 0
		}
	}
	if pa.valid != pb.valid {
		if pa.valid {
			return 1
		}
		return -1
	}
	maxLen := maxInt(len(pa.nums), len(pb.nums))
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(pa.nums) {
			va = pa.nums[i]
		}
		if i < len(pb.nums) {
			vb = pb.nums[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0
	}
	if len(pa.pre) == 0 {
		return 1
	}
	if len(pb.pre) == 0 {
		return -1
	}
	minPre := minInt(len(pa.pre), len(pb.pre))
	for i := 0; i < minPre; i++ {
		sa, sb := pa.pre[i], pb.pre[i]
		if sa == sb {
			continue
		}
		da, db := isDigitsOnly(sa), isDigitsOnly(sb)
		if da && db {
			if c := compareDigitsStrings(sa, sb); c != 0 {
				return c
			}
			continue
		}
		if da != db {
			if da {
				return -1
			}
			return 1
		}
		if sa > sb {
			return 1
		}
		return -1
	}
	if len(pa.pre) > len(pb.pre) {
		return 1
	}
	if len(pa.pre) < len(pb.pre) {
		return -1
	}
	return 0
}

// IsAllowedUpdateURL 严格校验更新与下载链接白名单，仅允许官方仓库 GitHub HTTPS 与官方资产分发域名。
func IsAllowedUpdateURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.IndexFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	lowRawPath := strings.ToLower(u.EscapedPath())
	if strings.Contains(u.Path, "..") || strings.Contains(lowRawPath, "..") || strings.Contains(lowRawPath, "%2e") || strings.Contains(u.Path, `\`) || strings.Contains(lowRawPath, "%5c") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	cleanPath := strings.ToLower(path.Clean("/" + strings.TrimPrefix(u.Path, "/")))
	switch host {
	case "github.com":
		const repoPrefix = "/esmeralda-11/meow-pet/"
		if !strings.HasPrefix(strings.ToLower(u.Path), repoPrefix) {
			return false
		}
		return cleanPath == "/esmeralda-11/meow-pet" || strings.HasPrefix(cleanPath, repoPrefix)
	case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return u.Path != "" && u.Path != "/" && cleanPath != "/"
	default:
		return false
	}
}

func SanitizeUpdateURL(raw string) string {
	if IsAllowedUpdateURL(raw) {
		return strings.TrimSpace(raw)
	}
	return OfficialReleasesPageURL
}

// SelectPlatformDownloadURL 按运行平台挑选对应 .zip 下载包链接，未命中或不合法时安全回退。
func SelectPlatformDownloadURL(goos string, assets []githubReleaseAsset, fallbackHTMLURL string) string {
	plat := strings.ToLower(strings.TrimSpace(goos))
	if plat == "darwin" || plat == "windows" {
		// Windows 优先精确匹配含 "windows" 的 .zip，再匹配去除 "darwin" 后含 "win" 的 .zip，避免误伤 darwin 包名
		if plat == "windows" {
			for _, a := range assets {
				low := strings.ToLower(strings.TrimSpace(a.Name))
				if strings.HasSuffix(low, ".zip") && strings.Contains(low, "windows") && IsAllowedUpdateURL(a.BrowserDownloadURL) {
					return strings.TrimSpace(a.BrowserDownloadURL)
				}
			}
			for _, a := range assets {
				low := strings.ToLower(strings.TrimSpace(a.Name))
				withoutDarwin := strings.ReplaceAll(low, "darwin", "")
				if strings.HasSuffix(low, ".zip") && strings.Contains(withoutDarwin, "win") && IsAllowedUpdateURL(a.BrowserDownloadURL) {
					return strings.TrimSpace(a.BrowserDownloadURL)
				}
			}
		} else {
			for _, a := range assets {
				low := strings.ToLower(strings.TrimSpace(a.Name))
				if strings.HasSuffix(low, ".zip") && (strings.Contains(low, "macos") || strings.Contains(low, "darwin")) && IsAllowedUpdateURL(a.BrowserDownloadURL) {
					return strings.TrimSpace(a.BrowserDownloadURL)
				}
			}
		}
	}
	return SanitizeUpdateURL(fallbackHTMLURL)
}

var (
	mdImageRe       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`)
	mdLinkRe        = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	htmlTagRe       = regexp.MustCompile(`<[^>]+>`)
	mdOrderedListRe = regexp.MustCompile(`^\d+[.)]\s+`)
	mdSpaceRunRe    = regexp.MustCompile(`\s+`)
)

// SummarizeReleaseNotes 清理 Markdown 标记与多余空行，提炼 1~2 行不超过 160 字符的简洁纯文本摘要。
func SummarizeReleaseNotes(raw string) string {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	rawLines := strings.Split(norm, "\n")
	var picked []string
	inFence := false
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || trimmed == "" {
			continue
		}
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			continue
		}
		if strings.HasPrefix(trimmed, "|") && strings.Contains(trimmed, "---") {
			continue
		}
		for strings.HasPrefix(trimmed, ">") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
		}
		if strings.HasPrefix(trimmed, "#") {
			trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
		for _, pfx := range []string{"- [ ] ", "- [x] ", "- [X] ", "* [ ] ", "* [x] ", "- ", "* ", "+ ", "• "} {
			if strings.HasPrefix(trimmed, pfx) {
				trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, pfx))
				break
			}
		}
		trimmed = mdOrderedListRe.ReplaceAllString(trimmed, "")
		trimmed = mdImageRe.ReplaceAllString(trimmed, "$1")
		trimmed = mdLinkRe.ReplaceAllString(trimmed, "$1")
		trimmed = htmlTagRe.ReplaceAllString(trimmed, "")
		for _, tok := range []string{"**", "__", "~~", "`"} {
			trimmed = strings.ReplaceAll(trimmed, tok, "")
		}
		trimmed = strings.TrimSpace(mdSpaceRunRe.ReplaceAllString(trimmed, " "))
		if trimmed == "" {
			continue
		}
		picked = append(picked, trimmed)
		if len(picked) >= 2 {
			break
		}
	}
	if len(picked) == 0 {
		return ""
	}
	joined := strings.Join(picked, "\n")
	runes := []rune(joined)
	if len(runes) <= maxReleaseSummaryRunes {
		return joined
	}
	cut := strings.TrimRight(string(runes[:maxReleaseSummaryRunes-1]), " \t\n")
	return cut + "…"
}

type UpdateManager struct {
	checkMu          sync.Mutex
	mu               sync.Mutex
	statePath        string
	httpClient       *http.Client
	apiEndpoint      string
	goos             string
	nowFn            func() time.Time
	currentVersionFn func() string
	persisted        persistedUpdateState
	lastManualResult *UpdateInfo
}

func isLoopbackHTTPURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || strings.IndexFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func isAllowedUpdateRedirectTarget(u *url.URL, allowLoopback bool) bool {
	if u == nil || u.User != nil {
		return false
	}
	if allowLoopback && isLoopbackHTTPURL(u.String()) {
		return true
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "api.github.com", "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return true
	default:
		return false
	}
}

func defaultUpdateHTTPClient() *http.Client {
	return &http.Client{
		Timeout: UpdateCheckTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("更新服务重定向次数过多")
			}
			allowLoopback := len(via) > 0 && via[0] != nil && via[0].URL != nil && isLoopbackHTTPURL(via[0].URL.String())
			if !isAllowedUpdateRedirectTarget(req.URL, allowLoopback) {
				return fmt.Errorf("拒绝跳转至非官方更新域名")
			}
			return nil
		},
	}
}

func NewUpdateManager(homeDir string) *UpdateManager {
	m := &UpdateManager{
		statePath:        filepath.Join(homeDir, UpdateStateFilename),
		httpClient:       defaultUpdateHTTPClient(),
		goos:             runtime.GOOS,
		nowFn:            time.Now,
		currentVersionFn: func() string { return AppVersion },
	}
	m.loadFromDisk()
	return m
}

func (m *UpdateManager) loadFromDisk() {
	if strings.TrimSpace(m.statePath) == "" {
		return
	}
	b, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	var st persistedUpdateState
	if json.Unmarshal(b, &st) != nil {
		return
	}
	st.LatestVersion = NormalizeVersionString(st.LatestVersion)
	st.DismissedVersion = NormalizeVersionString(st.DismissedVersion)
	st.NotifiedVersion = NormalizeVersionString(st.NotifiedVersion)
	if st.ReleaseURL != "" {
		st.ReleaseURL = SanitizeUpdateURL(st.ReleaseURL)
	}
	if st.DownloadURL != "" {
		st.DownloadURL = SanitizeUpdateURL(st.DownloadURL)
	}
	m.persisted = st
}

func (m *UpdateManager) saveLocked() {
	if strings.TrimSpace(m.statePath) == "" {
		return
	}
	_ = atomicWriteJSON(m.statePath, m.persisted)
}

func (m *UpdateManager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *UpdateManager) currentVersion() string {
	raw := AppVersion
	if m.currentVersionFn != nil {
		if v := strings.TrimSpace(m.currentVersionFn()); v != "" {
			raw = v
		}
	}
	if norm := NormalizeVersionString(raw); norm != "" {
		return norm
	}
	return "2.0.0"
}

func (m *UpdateManager) effectiveGOOS() string {
	if g := strings.TrimSpace(m.goos); g != "" {
		return g
	}
	return runtime.GOOS
}

func (m *UpdateManager) effectiveEndpoint() string {
	if ep := strings.TrimSpace(m.apiEndpoint); ep != "" {
		return ep
	}
	if envEP := strings.TrimSpace(os.Getenv("MEOW_UPDATE_API_URL")); envEP != "" && isLoopbackHTTPURL(envEP) {
		return envEP
	}
	return DefaultUpdateAPIEndpoint
}

func (m *UpdateManager) effectiveHTTPClient() *http.Client {
	if m.httpClient != nil {
		return m.httpClient
	}
	return defaultUpdateHTTPClient()
}

func (m *UpdateManager) snapshotLocked() UpdateInfo {
	curVer := m.currentVersion()
	if m.lastManualResult != nil {
		cp := *m.lastManualResult
		cp.CurrentVersion = curVer
		return cp
	}
	st := m.persisted
	var checkedAt string
	if st.LastCheckedUnix > 0 {
		checkedAt = time.Unix(st.LastCheckedUnix, 0).UTC().Format(time.RFC3339)
	}
	if st.LatestVersion != "" && CompareSemver(st.LatestVersion, curVer) > 0 {
		return UpdateInfo{
			CurrentVersion: curVer,
			LatestVersion:  st.LatestVersion,
			HasUpdate:      true,
			Dismissed:      st.DismissedVersion != "" && CompareSemver(st.DismissedVersion, st.LatestVersion) == 0,
			ReleaseName:    st.ReleaseName,
			ReleaseNotes:   st.ReleaseNotes,
			ReleaseURL:     SanitizeUpdateURL(st.ReleaseURL),
			DownloadURL:    SanitizeUpdateURL(firstNonEmpty(st.DownloadURL, st.ReleaseURL)),
			PublishedAt:    st.PublishedAt,
			CheckedAt:      checkedAt,
			Status:         "available",
		}
	}
	if st.LastCheckedUnix > 0 {
		return UpdateInfo{
			CurrentVersion: curVer,
			LatestVersion:  st.LatestVersion,
			HasUpdate:      false,
			CheckedAt:      checkedAt,
			Status:         "up_to_date",
		}
	}
	return UpdateInfo{
		CurrentVersion: curVer,
		HasUpdate:      false,
		Status:         "idle",
	}
}

func (m *UpdateManager) Snapshot() UpdateInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *UpdateManager) SafeDownloadURL() string {
	snap := m.Snapshot()
	return SanitizeUpdateURL(firstNonEmpty(snap.DownloadURL, snap.ReleaseURL))
}

func (m *UpdateManager) Dismiss(version string) UpdateInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	target := NormalizeVersionString(version)
	if target == "" {
		target = m.persisted.LatestVersion
	}
	if target != "" {
		m.persisted.DismissedVersion = target
		m.lastManualResult = nil
		m.saveLocked()
	}
	return m.snapshotLocked()
}

func (m *UpdateManager) recordManualOutcomeLocked(status, errMsg string, now time.Time) UpdateInfo {
	curVer := m.currentVersion()
	if status == "error" && m.persisted.LatestVersion != "" && CompareSemver(m.persisted.LatestVersion, curVer) > 0 {
		st := m.persisted
		res := UpdateInfo{
			CurrentVersion: curVer,
			LatestVersion:  st.LatestVersion,
			HasUpdate:      true,
			Dismissed:      st.DismissedVersion != "" && CompareSemver(st.DismissedVersion, st.LatestVersion) == 0,
			ReleaseName:    st.ReleaseName,
			ReleaseNotes:   st.ReleaseNotes,
			ReleaseURL:     SanitizeUpdateURL(st.ReleaseURL),
			DownloadURL:    SanitizeUpdateURL(firstNonEmpty(st.DownloadURL, st.ReleaseURL)),
			PublishedAt:    st.PublishedAt,
			CheckedAt:      now.UTC().Format(time.RFC3339),
			Status:         "available",
			Error:          errMsg,
		}
		m.lastManualResult = &res
		return res
	}
	res := UpdateInfo{
		CurrentVersion: curVer,
		HasUpdate:      false,
		CheckedAt:      now.UTC().Format(time.RFC3339),
		Status:         status,
		Error:          errMsg,
	}
	m.lastManualResult = &res
	return res
}

// Check 执行新版本检测。当后台静默检测首次发现未被忽略的新版本时，返回非空的 notifyVersion 供控制器轻弹一次气泡。
func (m *UpdateManager) Check(ctx context.Context, manual bool) (UpdateInfo, string) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	now := m.now()
	if !manual && m.persisted.LastCheckedUnix > 0 {
		elapsed := now.Sub(time.Unix(m.persisted.LastCheckedUnix, 0))
		if elapsed >= 0 && elapsed < UpdateCheckCooldown {
			snap := m.snapshotLocked()
			m.mu.Unlock()
			return snap, ""
		}
	}
	curVer := m.currentVersion()
	endpoint := m.effectiveEndpoint()
	client := m.effectiveHTTPClient()
	goos := m.effectiveGOOS()
	m.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, UpdateCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "暂时无法连接更新服务，请稍后重试", now), ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", fmt.Sprintf("MeowPet/%s", curVer))

	resp, err := client.Do(req)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if !manual || ctx.Err() == context.Canceled {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "暂时无法连接更新服务，请稍后重试", now), ""
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	_ = resp.Body.Close()

	m.mu.Lock()
	defer m.mu.Unlock()
	now = m.now()

	if rerr != nil {
		if !manual || ctx.Err() == context.Canceled {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "暂时无法连接更新服务，请稍后重试", now), ""
	}

	switch {
	case resp.StatusCode == http.StatusNotFound:
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("no_release", "暂未发布公开版本", now), ""
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "检查过于频繁，请稍后再试", now), ""
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "暂时无法连接更新服务，请稍后重试", now), ""
	}

	var rel githubReleasePayload
	if err := json.Unmarshal(body, &rel); err != nil {
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("error", "暂时无法连接更新服务，请稍后重试", now), ""
	}

	latestVer := NormalizeVersionString(rel.TagName)
	latestParsed := parseSemver(latestVer)
	curVer = m.currentVersion()
	curParsed := parseSemver(curVer)
	if rel.Draft || rel.Prerelease || !latestParsed.valid || (len(curParsed.pre) == 0 && len(latestParsed.pre) > 0) {
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked("no_release", "暂未发布公开版本", now), ""
	}

	relURL := SanitizeUpdateURL(rel.HTMLURL)
	dlURL := SanitizeUpdateURL(SelectPlatformDownloadURL(goos, rel.Assets, relURL))
	relName := firstNonEmpty(strings.TrimSpace(rel.Name), "MeowPet v"+latestVer)
	notes := SummarizeReleaseNotes(rel.Body)

	m.lastManualResult = nil
	m.persisted.LastCheckedUnix = now.Unix()
	m.persisted.LatestVersion = latestVer
	m.persisted.ReleaseName = relName
	m.persisted.ReleaseNotes = notes
	m.persisted.ReleaseURL = relURL
	m.persisted.DownloadURL = dlURL
	m.persisted.PublishedAt = strings.TrimSpace(rel.PublishedAt)

	var notifyVer string
	if CompareSemver(latestVer, curVer) > 0 {
		if manual {
			m.persisted.DismissedVersion = ""
			m.persisted.NotifiedVersion = latestVer
		} else {
			if m.persisted.DismissedVersion != "" && CompareSemver(m.persisted.DismissedVersion, latestVer) != 0 {
				m.persisted.DismissedVersion = ""
			}
			isDismissed := m.persisted.DismissedVersion != "" && CompareSemver(m.persisted.DismissedVersion, latestVer) == 0
			alreadyNotified := m.persisted.NotifiedVersion != "" && CompareSemver(m.persisted.NotifiedVersion, latestVer) == 0
			if !isDismissed && !alreadyNotified {
				m.persisted.NotifiedVersion = latestVer
				notifyVer = latestVer
			}
		}
	}
	m.saveLocked()
	return m.snapshotLocked(), notifyVer
}
