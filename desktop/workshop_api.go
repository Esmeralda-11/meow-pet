package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (b *BridgeServer) handleWorkshopAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	switch {
	case r.Method == http.MethodPost && p == "/api/workshop/batch-slice":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			ImageBase64  string   `json:"imageBase64"`
			PNGBase64    string   `json:"pngBase64"`
			ImageDataURL string   `json:"imageDataUrl"`
			DataURL      string   `json:"dataUrl"`
			BatchIndex   int      `json:"batchIndex"`
			Keys         []string `json:"keys"`
		}
		if json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return true
		}
		im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		cells, hadAlpha, stripped, messy, domHex := SliceBatch2x2(im)
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		specs, batchIdx := BatchPoseSpecsForIndex(in.BatchIndex)
		outCells := make([]BatchSliceCell, 4)
		for i := 0; i < 4; i++ {
			durl, err := encodePNGDataURL(cells[i])
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			key := specs[i].Key
			if i < len(in.Keys) && strings.TrimSpace(in.Keys[i]) != "" {
				key = CanonicalPoseKey(in.Keys[i])
			}
			outCells[i] = BatchSliceCell{
				Slot:          specs[i].Slot,
				Key:           key,
				Label:         specs[i].Label,
				PreviewBase64: durl,
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"batchIndex":    batchIdx,
			"hadAlpha":      hadAlpha,
			"bgStripped":    stripped,
			"dominantColor": domHex,
			"cells":         outCells,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/normalize-poses":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			Poses []struct {
				Key          string `json:"key"`
				ImageBase64  string `json:"imageBase64"`
				PNGBase64    string `json:"pngBase64"`
				ImageDataURL string `json:"imageDataUrl"`
				DataURL      string `json:"dataUrl"`
			} `json:"poses"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效: "+err.Error())
			return true
		}
		if len(in.Poses) == 0 {
			writeJSONError(w, http.StatusBadRequest, "请至少传入 1 张动作帧")
			return true
		}
		poseMap := make(map[string]*image.NRGBA, len(in.Poses))
		orderedKeys := make([]string, 0, len(in.Poses))
		for _, item := range in.Poses {
			rawImg := firstNonEmpty(item.ImageBase64, item.PNGBase64, item.ImageDataURL, item.DataURL)
			key := strings.TrimSpace(item.Key)
			if key == "" || rawImg == "" {
				continue
			}
			im, err := decodeNRGBAFromBase64(rawImg)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
				return true
			}
			norm, err := normalizePoseCell192x208(im)
			if err != nil {
				writeWorkshopError(w, err)
				return true
			}
			if _, seen := poseMap[key]; !seen {
				orderedKeys = append(orderedKeys, key)
			}
			poseMap[key] = norm
		}
		normImgs, scales := NormalizeAcrossPoses(poseMap)
		outList := make([]map[string]any, 0, len(orderedKeys))
		for _, key := range orderedKeys {
			durl, err := encodePNGDataURL(normImgs[key])
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			outList = append(outList, map[string]any{
				"key":          key,
				"imageBase64":  durl,
				"scaleApplied": math.Round(scales[key]*10000.0) / 10000.0,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"poses": outList,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/refine-cell":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			ImageBase64  string   `json:"imageBase64"`
			PNGBase64    string   `json:"pngBase64"`
			ImageDataURL string   `json:"imageDataUrl"`
			DataURL      string   `json:"dataUrl"`
			DX           int      `json:"dx"`
			DY           int      `json:"dy"`
			Scale        *float64 `json:"scale"`
			FlipX        bool     `json:"flipX"`
			StripBg      bool     `json:"stripBg"`
		}
		if json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return true
		}
		im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		scale := 1.0
		if in.Scale != nil {
			scale = *in.Scale
		}
		outCell, messy, err := TransformSingleCell(im, in.DX, in.DY, scale, in.FlipX, in.StripBg)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		durl, err := encodePNGDataURL(outCell)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"previewBase64": durl,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/commit-batches":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var req CommitBatchesRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "提交参数无效: "+err.Error())
			return true
		}
		pack, variant, err := b.controller.Store().CommitBatchesCat(req)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		b.finishPackMutation(w, pack, variant, req.Activate)
		return true

	case r.Method == http.MethodGet && p == "/api/workshop/cat-poses":
		packID := strings.TrimSpace(r.URL.Query().Get("packId"))
		variantID := strings.TrimSpace(r.URL.Query().Get("variantId"))
		res, err := b.controller.Store().ReadCatPoses(packID, variantID)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		writeJSON(w, http.StatusOK, res)
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/preview-cat":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			ImageBase64  string `json:"imageBase64"`
			PNGBase64    string `json:"pngBase64"`
			ImageDataURL string `json:"imageDataUrl"`
			DataURL      string `json:"dataUrl"`
		}
		if json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return true
		}
		im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		clean, hadAlpha, stripped, domHex, messy := StripSolidBackground(im)
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		pngBytes, err := encodePNGBytes(clean)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return true
		}
		b64 := base64.StdEncoding.EncodeToString(pngBytes)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "hadAlpha": hadAlpha, "bgStripped": stripped,
			"dominantColor": domHex, "suggestedColor": domHex,
			"previewBase64": b64, "previewUrl": "data:image/png;base64," + b64,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/import-cat":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var req ImportSingleCatRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "导入参数无效: "+err.Error())
			return true
		}
		pack, variant, err := b.controller.Store().ImportSingleCat(req)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		b.finishPackMutation(w, pack, variant, req.Activate)
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/ai-generate":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		res, err := handleAIGenerateProxy(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		writeJSON(w, http.StatusOK, res)
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/cutout":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			ImageBase64  string `json:"imageBase64"`
			PNGBase64    string `json:"pngBase64"`
			ImageDataURL string `json:"imageDataUrl"`
			DataURL      string `json:"dataUrl"`
		}
		if json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return true
		}
		im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fallbackClientCanvas": true, "error": err.Error()})
			return true
		}
		clean, _, _, _, _ := StripSolidBackground(im)
		outPNG, err := encodePNGBytes(clean)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fallbackClientCanvas": true, "error": err.Error()})
			return true
		}
		b64 := base64.StdEncoding.EncodeToString(outPNG)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pngBase64": b64, "dataUrl": "data:image/png;base64," + b64})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/import":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var req ImportSpriteRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "导入参数无效: "+err.Error())
			return true
		}
		pack, variant, err := b.controller.Store().ImportSpriteSheet(req)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		b.finishPackMutation(w, pack, variant, req.Activate)
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/pack/rename":
		var req PackManageRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		if err := b.controller.Store().RenamePack(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/pack/move":
		var req PackManageRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		moved, err := b.controller.Store().MoveVariant(req)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		b.controller.NotifyPackMoved(moved)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot(), "moved": moved})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/pack/delete":
		var req PackManageRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		if err := b.controller.Store().DeleteVariant(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		b.controller.NotifyPackMutated(req.PackID, req.VariantID)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/pack/restore-dahei":
		packs := b.controller.Store().RestoreDahei()
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": packs})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/frame/edit":
		var req EditFrameRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		if err := b.controller.Store().EditFrame(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return true

	case r.Method == http.MethodGet && p == "/api/workshop/capabilities":
		writeJSON(w, http.StatusOK, detectWorkshopCapabilities())
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/open-app":
		raw, _ := readBodyLimited(w, r)
		var in struct {
			AppID    string `json:"appId"`
			ClientID string `json:"clientId"`
			URL      string `json:"url"`
		}
		_ = json.Unmarshal(raw, &in)
		opened, err := openExternalClientApp(firstNonEmpty(in.AppID, in.ClientID), in.URL)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": opened})
		return true
	}
	return false
}

func (b *BridgeServer) decodeReq(w http.ResponseWriter, r *http.Request, dst any) bool {
	raw, err := readBodyLimited(w, r)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
		return false
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		writeJSONError(w, http.StatusBadRequest, "参数格式无效")
		return false
	}
	return true
}

func (b *BridgeServer) finishPackMutation(w http.ResponseWriter, pack PetPack, variant PetVariant, activate bool) {
	b.controller.NotifyPackMutated("", "")
	if activate {
		pid, vid, hidden := pack.ID, variant.ID, false
		_, _ = b.controller.ApplySettingsPatch(PetSettingsPatch{PackID: &pid, VariantID: &vid, PetHidden: &hidden})
	}
	b.BroadcastSSE("state", b.controller.StateSnapshot())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "packId": pack.ID, "variantId": variant.ID, "layout": variant.Layout,
		"pack": pack, "variant": variant, "packs": b.controller.PacksSnapshot(),
	})
}

type aiGenerateInput struct {
	Provider             string   `json:"provider"`
	APIKey               string   `json:"apiKey"`
	BaseURL              string   `json:"baseUrl"`
	Model                string   `json:"model"`
	Prompt               string   `json:"prompt"`
	ImageBase64          string   `json:"imageBase64"`
	ReferenceImageBase64 string   `json:"referenceImageBase64"`
	Images               []string `json:"images"`
	ReferenceImages      []string `json:"referenceImages"`
}

func validateRemoteEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, newWorkshopErr(http.StatusBadRequest, "invalid_url", "接口地址格式无效")
	}
	host := strings.ToLower(u.Hostname())
	isLocal := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocal) {
		return nil, newWorkshopErr(http.StatusBadRequest, "insecure_url", "远端生图接口必须使用 HTTPS 协议")
	}
	if !isLocal {
		if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
			return nil, newWorkshopErr(http.StatusBadRequest, "blocked_ip", "禁止向内网地址发送生图请求")
		}
	}
	return u, nil
}

func handleAIGenerateProxy(raw []byte) (map[string]any, error) {
	var in aiGenerateInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, newWorkshopErr(http.StatusBadRequest, "invalid_json", "生图参数无效")
	}
	if strings.TrimSpace(in.APIKey) == "" {
		return nil, newWorkshopErr(http.StatusUnauthorized, "missing_api_key", "请先填入接口密钥")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		prompt = "请把这只猫咪画成 Q 萌可爱的全身立绘贴纸，背景完全透明或纯白色，完整露出双耳四爪与尾巴，严禁文字与阴影边框。"
	}
	var refs []*image.NRGBA
	refInputs := append([]string{in.ImageBase64, in.ReferenceImageBase64}, in.Images...)
	refInputs = append(refInputs, in.ReferenceImages...)
	for _, s := range refInputs {
		if strings.TrimSpace(s) != "" {
			if im, err := decodeNRGBAFromBase64(s); err == nil {
				refs = append(refs, im)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 120 * time.Second}

	prov, model := strings.ToLower(strings.TrimSpace(in.Provider)), strings.TrimSpace(in.Model)
	isOpenAI := strings.Contains(prov, "openai") || strings.HasPrefix(strings.ToLower(model), "gpt-image") || strings.HasPrefix(strings.ToLower(model), "dall-e")
	if isOpenAI {
		baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		if model == "" {
			model = "gpt-image-1"
		}
		isGPTImage1 := strings.EqualFold(model, "gpt-image-1")
		var req *http.Request
		if len(refs) > 0 {
			u, err := validateRemoteEndpoint(baseURL + "/images/edits")
			if err != nil {
				return nil, err
			}
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			_ = mw.WriteField("model", model)
			_ = mw.WriteField("prompt", prompt)
			_ = mw.WriteField("size", "1024x1024")
			if isGPTImage1 {
				_ = mw.WriteField("background", "transparent")
			}
			for i, im := range refs {
				pngBytes, _ := encodePNGBytes(im)
				fw, _ := mw.CreateFormFile("image[]", fmt.Sprintf("ref-%d.png", i+1))
				_, _ = fw.Write(pngBytes)
			}
			_ = mw.Close()
			req, _ = http.NewRequestWithContext(ctx, http.MethodPost, u.String(), &body)
			req.Header.Set("Content-Type", mw.FormDataContentType())
		} else {
			u, err := validateRemoteEndpoint(baseURL + "/images/generations")
			if err != nil {
				return nil, err
			}
			payload := map[string]any{"model": model, "prompt": prompt, "size": "1024x1024", "response_format": "b64_json"}
			if isGPTImage1 {
				delete(payload, "response_format")
				payload["background"] = "transparent"
			}
			jb, _ := json.Marshal(payload)
			req, _ = http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(jb))
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(in.APIKey))
		return doAIImageRequest(client, req)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	if model == "" {
		model = "gemini-2.5-flash-image-preview"
	}
	var endpoint string
	if strings.HasSuffix(baseURL, "/v1beta") || strings.HasSuffix(baseURL, "/v1") {
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", baseURL, url.PathEscape(model))
	} else {
		endpoint = fmt.Sprintf("%s/v1beta/models/%s:generateContent", baseURL, url.PathEscape(model))
	}
	u, err := validateRemoteEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	parts := []map[string]any{{"text": prompt}}
	for _, im := range refs {
		pngBytes, _ := encodePNGBytes(im)
		parts = append(parts, map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(pngBytes)}})
	}
	jb, _ := json.Marshal(map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{"responseModalities": []string{"IMAGE", "TEXT"}},
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(jb))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", strings.TrimSpace(in.APIKey))
	return doAIImageRequest(client, req)
}

func doAIImageRequest(client *http.Client, req *http.Request) (map[string]any, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "network_error", "连接生图接口失败: "+err.Error())
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 40*1024*1024))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, newWorkshopErr(resp.StatusCode, "api_auth", "接口密钥未通过验证，请检查密钥是否填写完整")
	}
	if resp.StatusCode == 429 {
		return nil, newWorkshopErr(429, "rate_limit", "当前接口额度已用尽或请求太频繁")
	}
	if resp.StatusCode >= 400 {
		return nil, newWorkshopErr(resp.StatusCode, "api_error", fmt.Sprintf("生图接口返回错误 (%d)", resp.StatusCode))
	}

	var obj map[string]any
	if json.Unmarshal(rawResp, &obj) != nil {
		return nil, newWorkshopErr(http.StatusBadGateway, "bad_response", "无法解析生图接口返回内容")
	}
	var outB64 string
	if arr, ok := obj["data"].([]any); ok && len(arr) > 0 {
		if m, ok := arr[0].(map[string]any); ok {
			outB64, _ = m["b64_json"].(string)
		}
	}
	if outB64 == "" {
		if cands, ok := obj["candidates"].([]any); ok {
			for _, c := range cands {
				cm, _ := c.(map[string]any)
				content, _ := cm["content"].(map[string]any)
				parts, _ := content["parts"].([]any)
				for _, pt := range parts {
					pm, _ := pt.(map[string]any)
					inl, _ := pm["inlineData"].(map[string]any)
					if inl == nil {
						inl, _ = pm["inline_data"].(map[string]any)
					}
					if s, _ := inl["data"].(string); s != "" {
						outB64 = s
						break
					}
				}
			}
		}
	}
	if outB64 == "" {
		return nil, newWorkshopErr(http.StatusBadGateway, "no_image", "生图接口未返回有效图片")
	}
	return map[string]any{"ok": true, "imageBase64": outB64, "dataUrl": "data:image/png;base64," + outB64}, nil
}

func detectWorkshopCapabilities() map[string]any {
	home, _ := os.UserHomeDir()
	hasDir := func(name string) bool {
		if home == "" {
			return false
		}
		st, err := os.Stat(filepath.Join(home, name))
		return err == nil && st.IsDir()
	}
	agyBin, _ := exec.LookPath("agy")
	clients := []map[string]any{
		{"id": "antigravity", "name": "Antigravity", "mode": "guided", "installed": findInstalledClientAppPath("antigravity") != "" || agyBin != "" || hasDir(".gemini"), "ready": true, "canOpenApp": findInstalledClientAppPath("antigravity") != ""},
		{"id": "workbuddy", "name": "WorkBuddy", "mode": "guided", "installed": findInstalledClientAppPath("workbuddy") != "" || hasDir(".workbuddy"), "ready": true, "canOpenApp": findInstalledClientAppPath("workbuddy") != ""},
		{"id": "qoder", "name": "Qoder", "mode": "guided", "installed": findInstalledClientAppPath("qoder") != "" || hasDir(".qoder"), "ready": true, "canOpenApp": findInstalledClientAppPath("qoder") != ""},
		{"id": "codex", "name": "Codex", "mode": "guided", "installed": findInstalledClientAppPath("codex") != "" || hasDir(".codex"), "ready": true, "canOpenApp": findInstalledClientAppPath("codex") != ""},
		{"id": "doubao", "name": "豆包", "mode": "guided", "installed": findInstalledClientAppPath("doubao") != "", "ready": true, "canOpenApp": true},
		{"id": "web", "name": "其他画图", "mode": "guided", "installed": true, "ready": true, "canOpenApp": false},
		{"id": "api", "name": "自填接口", "mode": "direct", "installed": true, "ready": true, "canOpenApp": false},
	}
	return map[string]any{
		"ok": true, "platform": runtime.GOOS, "engine": EngineName, "version": AppVersion,
		"singleImage2": true, "batchSlice2x2": true, "pythonReady": true, "agyAvailable": agyBin != "", "agyPath": agyBin, "clients": clients,
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
