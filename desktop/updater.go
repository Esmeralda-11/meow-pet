package main

import (
	"cmp"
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
	errUpdateConnectMsg      = "暂时无法连接更新服务，请稍后重试"
	errUpdateNoReleaseMsg    = "暂未发布公开版本"
	errUpdateRateLimitMsg    = "检查过于频繁，请稍后再试"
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
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
}

type persistedUpdateState struct {
	UpdateInfo
	LastCheckedUnix  int64  `json:"lastCheckedUnix"`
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
	s := trimStr(raw)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = trimStr(s[1:])
	}
	if plus := strings.IndexByte(s, '+'); plus >= 0 {
		s = trimStr(s[:plus])
	}
	return s
}

func isDigitsOnly(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

func parseSemver(raw string) parsedSemver {
	s := NormalizeVersionString(raw)
	if s == "" || len(s) > 64 {
		return parsedSemver{}
	}
	corePart := s
	var preParts []string
	if dash := strings.IndexByte(s, '-'); dash >= 0 {
		corePart, preParts = s[:dash], strings.Split(trimStr(s[dash+1:]), ".")
		for _, seg := range preParts {
			if seg == "" || strings.IndexFunc(seg, func(r rune) bool {
				return !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-')
			}) >= 0 {
				return parsedSemver{}
			}
		}
	}
	if corePart == "" {
		return parsedSemver{}
	}
	rawSegs := strings.Split(corePart, ".")
	nums := make([]int, 0, max(3, len(rawSegs)))
	for _, seg := range rawSegs {
		n, err := strconv.Atoi(seg)
		if !isDigitsOnly(seg) || err != nil || n < 0 {
			return parsedSemver{}
		}
		nums = append(nums, n)
	}
	for len(nums) < 3 {
		nums = append(nums, 0)
	}
	return parsedSemver{nums: nums, pre: preParts, valid: true}
}

func sameSemver(a, b string) bool { return a != "" && b != "" && CompareSemver(a, b) == 0 }

func CompareSemver(a, b string) int {
	pa, pb := parseSemver(a), parseSemver(b)
	if !pa.valid && !pb.valid {
		return cmp.Compare(NormalizeVersionString(a), NormalizeVersionString(b))
	}
	if !pa.valid {
		return -1
	}
	if !pb.valid {
		return 1
	}
	numAt := func(s []int, i int) int {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	for i := 0; i < max(len(pa.nums), len(pb.nums)); i++ {
		if c := cmp.Compare(numAt(pa.nums, i), numAt(pb.nums, i)); c != 0 {
			return c
		}
	}
	if len(pa.pre) == 0 && len(pb.pre) > 0 {
		return 1
	}
	if len(pa.pre) > 0 && len(pb.pre) == 0 {
		return -1
	}
	for i := 0; i < min(len(pa.pre), len(pb.pre)); i++ {
		sa, sb := pa.pre[i], pb.pre[i]
		if sa == sb {
			continue
		}
		da, db := isDigitsOnly(sa), isDigitsOnly(sb)
		if da && db {
			ta, tb := strings.TrimLeft(sa, "0"), strings.TrimLeft(sb, "0")
			if c := cmp.Or(cmp.Compare(len(ta), len(tb)), cmp.Compare(ta, tb)); c != 0 {
				return c
			}
			continue
		}
		if da {
			return -1
		}
		if db {
			return 1
		}
		return cmp.Compare(sa, sb)
	}
	return cmp.Compare(len(pa.pre), len(pb.pre))
}

func parseSafeURL(raw string) (*url.URL, bool) {
	s := trimStr(raw)
	if s == "" || strings.IndexFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f }) >= 0 {
		return nil, false
	}
	u, err := url.Parse(s)
	return u, err == nil && u.User == nil
}

func isHTTPSDefaultPort(u *url.URL) bool {
	return u != nil && u.User == nil && strings.EqualFold(u.Scheme, "https") && (u.Port() == "" || u.Port() == "443")
}

func IsAllowedUpdateURL(raw string) bool {
	u, ok := parseSafeURL(raw)
	if !ok || !isHTTPSDefaultPort(u) {
		return false
	}
	lowRaw := strings.ToLower(u.EscapedPath())
	if strings.Contains(u.Path, "..") || strings.Contains(lowRaw, "..") || strings.Contains(lowRaw, "%2e") ||
		strings.Contains(u.Path, `\`) || strings.Contains(lowRaw, "%5c") {
		return false
	}
	cleanPath := strings.ToLower(path.Clean("/" + strings.TrimPrefix(u.Path, "/")))
	switch strings.ToLower(u.Hostname()) {
	case "github.com":
		const repoPrefix = "/esmeralda-11/meow-pet/"
		return strings.HasPrefix(strings.ToLower(u.Path), repoPrefix) &&
			(cleanPath == "/esmeralda-11/meow-pet" || strings.HasPrefix(cleanPath, repoPrefix))
	case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return u.Path != "" && u.Path != "/" && cleanPath != "/"
	default:
		return false
	}
}

func SanitizeUpdateURL(raw string) string {
	if IsAllowedUpdateURL(raw) {
		return trimStr(raw)
	}
	return OfficialReleasesPageURL
}

func SelectPlatformDownloadURL(goos string, assets []githubReleaseAsset, fallbackHTMLURL string) string {
	pickZip := func(match func(low string) bool) string {
		for _, a := range assets {
			if low := strings.ToLower(trimStr(a.Name)); strings.HasSuffix(low, ".zip") && match(low) && IsAllowedUpdateURL(a.BrowserDownloadURL) {
				return trimStr(a.BrowserDownloadURL)
			}
		}
		return ""
	}
	switch strings.ToLower(trimStr(goos)) {
	case "windows":
		if u := firstNonEmpty(
			pickZip(func(low string) bool { return strings.Contains(low, "windows") }),
			pickZip(func(low string) bool { return strings.Contains(strings.ReplaceAll(low, "darwin", ""), "win") }),
		); u != "" {
			return u
		}
	case "darwin":
		if u := pickZip(func(low string) bool { return strings.Contains(low, "macos") || strings.Contains(low, "darwin") }); u != "" {
			return u
		}
	}
	return SanitizeUpdateURL(fallbackHTMLURL)
}

var (
	mdLinkOrImgRe   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]+\)`)
	htmlTagRe       = regexp.MustCompile(`<[^>]+>`)
	mdOrderedListRe = regexp.MustCompile(`^\d+[.)]\s+`)
	mdSpaceRunRe    = regexp.MustCompile(`\s+`)
	mdTokenStripper = strings.NewReplacer("**", "", "__", "", "~~", "", "`", "")
)

func SummarizeReleaseNotes(raw string) string {
	var picked []string
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"), "\n") {
		t := trimStr(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || t == "" || t == "---" || t == "***" || t == "___" || (strings.HasPrefix(t, "|") && strings.Contains(t, "---")) {
			continue
		}
		for strings.HasPrefix(t, ">") {
			t = trimStr(strings.TrimPrefix(t, ">"))
		}
		t = trimStr(strings.TrimLeft(t, "#"))
		for _, pfx := range []string{"- [ ] ", "- [x] ", "- [X] ", "* [ ] ", "* [x] ", "- ", "* ", "+ ", "• "} {
			if strings.HasPrefix(t, pfx) {
				t = trimStr(strings.TrimPrefix(t, pfx))
				break
			}
		}
		t = htmlTagRe.ReplaceAllString(mdLinkOrImgRe.ReplaceAllString(mdOrderedListRe.ReplaceAllString(t, ""), "$1"), "")
		if t = trimStr(mdSpaceRunRe.ReplaceAllString(mdTokenStripper.Replace(t), " ")); t != "" {
			if picked = append(picked, t); len(picked) >= 2 {
				break
			}
		}
	}
	joined := strings.Join(picked, "\n")
	if runes := []rune(joined); len(runes) > maxReleaseSummaryRunes {
		return strings.TrimRight(string(runes[:maxReleaseSummaryRunes-1]), " \t\n") + "…"
	}
	return joined
}

type UpdateManager struct {
	checkMu, mu      sync.Mutex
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
	u, ok := parseSafeURL(raw)
	if !ok || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func defaultUpdateHTTPClient() *http.Client {
	return &http.Client{
		Timeout: UpdateCheckTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("更新服务重定向次数过多")
			}
			allowLoop := len(via) > 0 && via[0] != nil && via[0].URL != nil && isLoopbackHTTPURL(via[0].URL.String())
			if u := req.URL; u != nil && u.User == nil {
				if allowLoop && isLoopbackHTTPURL(u.String()) {
					return nil
				}
				if isHTTPSDefaultPort(u) {
					switch strings.ToLower(u.Hostname()) {
					case "api.github.com", "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com":
						return nil
					}
				}
			}
			return fmt.Errorf("拒绝跳转至非官方更新域名")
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
	if b, err := os.ReadFile(m.statePath); err == nil {
		var st persistedUpdateState
		if json.Unmarshal(b, &st) == nil {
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
	}
	return m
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
		raw = firstNonEmpty(trimStr(m.currentVersionFn()), raw)
	}
	return firstNonEmpty(NormalizeVersionString(raw), "2.0.0")
}

func (m *UpdateManager) effectiveEndpoint() string {
	if ep := trimStr(m.apiEndpoint); ep != "" {
		return ep
	}
	if envEP := trimStr(os.Getenv("MEOW_UPDATE_API_URL")); isLoopbackHTTPURL(envEP) {
		return envEP
	}
	return DefaultUpdateAPIEndpoint
}

func (m *UpdateManager) saveDiskLocked() {
	if trimStr(m.statePath) != "" {
		_ = atomicWriteJSON(m.statePath, m.persisted)
	}
}

func (m *UpdateManager) availableInfoLocked(curVer, checkedAt, errMsg string) UpdateInfo {
	info := m.persisted.UpdateInfo
	info.CurrentVersion, info.HasUpdate, info.Status = curVer, true, "available"
	info.Dismissed = sameSemver(m.persisted.DismissedVersion, info.LatestVersion)
	info.ReleaseURL = SanitizeUpdateURL(info.ReleaseURL)
	info.DownloadURL = SanitizeUpdateURL(firstNonEmpty(info.DownloadURL, info.ReleaseURL))
	info.CheckedAt, info.Error = checkedAt, errMsg
	return info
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
		return m.availableInfoLocked(curVer, checkedAt, "")
	}
	if st.LastCheckedUnix > 0 {
		return UpdateInfo{CurrentVersion: curVer, LatestVersion: st.LatestVersion, CheckedAt: checkedAt, Status: "up_to_date"}
	}
	return UpdateInfo{CurrentVersion: curVer, Status: "idle"}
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
	if target := firstNonEmpty(NormalizeVersionString(version), m.persisted.LatestVersion); target != "" {
		m.persisted.DismissedVersion, m.lastManualResult = target, nil
		m.saveDiskLocked()
	}
	return m.snapshotLocked()
}

func (m *UpdateManager) recordManualOutcomeLocked(status, errMsg string, now time.Time) UpdateInfo {
	curVer, checkedAt := m.currentVersion(), now.UTC().Format(time.RFC3339)
	res := UpdateInfo{CurrentVersion: curVer, CheckedAt: checkedAt, Status: status, Error: errMsg}
	if status == "error" && m.persisted.LatestVersion != "" && CompareSemver(m.persisted.LatestVersion, curVer) > 0 {
		res = m.availableInfoLocked(curVer, checkedAt, errMsg)
	}
	m.lastManualResult = &res
	return res
}

func fetchLatestReleasePayload(ctx context.Context, client *http.Client, endpoint, curVer string) (*githubReleasePayload, bool, string, string) {
	reqCtx, cancel := context.WithTimeout(ctx, UpdateCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, "error", errUpdateConnectMsg
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MeowPet/"+curVer)
	resp, err := client.Do(req)
	if err != nil {
		return nil, ctx.Err() == context.Canceled, "error", errUpdateConnectMsg
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	_ = resp.Body.Close()
	if rerr != nil {
		return nil, ctx.Err() == context.Canceled, "error", errUpdateConnectMsg
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, false, "no_release", errUpdateNoReleaseMsg
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, false, "error", errUpdateRateLimitMsg
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, false, "error", errUpdateConnectMsg
	}
	var rel githubReleasePayload
	if json.Unmarshal(body, &rel) != nil {
		return nil, false, "error", errUpdateConnectMsg
	}
	return &rel, false, "", ""
}

func (m *UpdateManager) Check(ctx context.Context, manual bool) (UpdateInfo, string) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	now := m.now()
	if !manual && m.persisted.LastCheckedUnix > 0 {
		if elapsed := now.Sub(time.Unix(m.persisted.LastCheckedUnix, 0)); elapsed >= 0 && elapsed < UpdateCheckCooldown {
			snap := m.snapshotLocked()
			m.mu.Unlock()
			return snap, ""
		}
	}
	curVer, endpoint, client := m.currentVersion(), m.effectiveEndpoint(), m.httpClient
	if client == nil {
		client = defaultUpdateHTTPClient()
	}
	goos := firstNonEmpty(trimStr(m.goos), runtime.GOOS)
	m.mu.Unlock()

	rel, canceled, failStatus, failMsg := fetchLatestReleasePayload(ctx, client, endpoint, curVer)

	m.mu.Lock()
	defer m.mu.Unlock()
	now = m.now()
	fail := func(st, msg string) (UpdateInfo, string) {
		if !manual {
			return m.snapshotLocked(), ""
		}
		return m.recordManualOutcomeLocked(st, msg, now), ""
	}
	if rel == nil {
		if canceled {
			return m.snapshotLocked(), ""
		}
		return fail(failStatus, failMsg)
	}
	latestVer, curVer := NormalizeVersionString(rel.TagName), m.currentVersion()
	latestParsed, curParsed := parseSemver(latestVer), parseSemver(curVer)
	if rel.Draft || rel.Prerelease || !latestParsed.valid || (len(curParsed.pre) == 0 && len(latestParsed.pre) > 0) {
		return fail("no_release", errUpdateNoReleaseMsg)
	}
	relURL := SanitizeUpdateURL(rel.HTMLURL)
	m.lastManualResult, m.persisted.LastCheckedUnix = nil, now.Unix()
	m.persisted.UpdateInfo = UpdateInfo{
		LatestVersion: latestVer,
		ReleaseName:   firstNonEmpty(trimStr(rel.Name), "MeowPet v"+latestVer),
		ReleaseNotes:  SummarizeReleaseNotes(rel.Body),
		ReleaseURL:    relURL,
		DownloadURL:   SanitizeUpdateURL(SelectPlatformDownloadURL(goos, rel.Assets, relURL)),
		PublishedAt:   trimStr(rel.PublishedAt),
	}
	var notifyVer string
	if CompareSemver(latestVer, curVer) > 0 {
		if manual {
			m.persisted.DismissedVersion, m.persisted.NotifiedVersion = "", latestVer
		} else {
			if !sameSemver(m.persisted.DismissedVersion, latestVer) {
				m.persisted.DismissedVersion = ""
			}
			if !sameSemver(m.persisted.DismissedVersion, latestVer) && !sameSemver(m.persisted.NotifiedVersion, latestVer) {
				m.persisted.NotifiedVersion, notifyVer = latestVer, latestVer
			}
		}
	}
	m.saveDiskLocked()
	return m.snapshotLocked(), notifyVer
}
