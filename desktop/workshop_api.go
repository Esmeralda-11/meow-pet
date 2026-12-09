package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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

	case r.Method == http.MethodPost && p == "/api/workshop/cutout":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			ImageBase64   string `json:"imageBase64"`
			PNGBase64     string `json:"pngBase64"`
			ImageDataURL  string `json:"imageDataUrl"`
			DataURL       string `json:"dataUrl"`
			NormalizeCell bool   `json:"normalizeCell"`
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
		var outImg *image.NRGBA
		if in.NormalizeCell {
			norm, nerr := normalizePoseCell192x208(im)
			if nerr != nil {
				writeWorkshopError(w, nerr)
				return true
			}
			outImg = norm
		} else {
			outImg, _, _, _, _ = StripSolidBackground(im)
		}
		outPNG, err := encodePNGBytes(outImg)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fallbackClientCanvas": true, "error": err.Error()})
			return true
		}
		b64 := base64.StdEncoding.EncodeToString(outPNG)
		durl := "data:image/png;base64," + b64
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"pngBase64":     b64,
			"dataUrl":       durl,
			"previewBase64": durl,
			"width":         outImg.Bounds().Dx(),
			"height":        outImg.Bounds().Dy(),
		})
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
