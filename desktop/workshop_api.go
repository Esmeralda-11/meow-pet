package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func (b *BridgeServer) handleWorkshopAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	switch {
	case r.Method == http.MethodPost && p == "/api/workshop/batch-slice":
		releaseSlot, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer releaseSlot()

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
			Cols         int      `json:"cols"`
			Rows         int      `json:"rows"`
			Keys         []string `json:"keys"`
		}
		if json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return true
		}
		im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		normBatchIdx := NormalizeBatchIndex(in.BatchIndex)
		cols, rows := in.Cols, in.Rows
		if cols <= 0 || rows <= 0 {
			isWalkBatch := normBatchIdx == 3 || normBatchIdx == 7
			isWideAspect := im.Bounds().Dy() > 0 && float64(im.Bounds().Dx())/float64(im.Bounds().Dy()) >= 1.32
			if isWideAspect && (len(in.Keys) >= 8 || isWalkBatch) {
				cols, rows = 4, 2
			} else {
				cols, rows = 2, 2
			}
		}
		preserveLift := (normBatchIdx == 3 || normBatchIdx == 7) && cols*rows >= 8
		cells, hadAlpha, stripped, messy, domHex := SliceBatchGrid(im, cols, rows, preserveLift)
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		specs, batchIdx := BatchPoseSpecsSliceForIndex(normBatchIdx, len(cells))
		outCells := make([]BatchSliceCell, len(cells))
		for i := 0; i < len(cells); i++ {
			durl, err := encodePNGDataURL(cells[i])
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			key := fmt.Sprintf("cell_%d", i)
			slotName, label := fmt.Sprintf("格%d", i+1), fmt.Sprintf("动作 %d", i+1)
			if i < len(specs) {
				key, slotName, label = specs[i].Key, specs[i].Slot, specs[i].Label
			}
			if i < len(in.Keys) && strings.TrimSpace(in.Keys[i]) != "" {
				key = CanonicalPoseKey(in.Keys[i])
			}
			outCells[i] = BatchSliceCell{
				Slot:          slotName,
				Key:           key,
				Label:         label,
				PreviewBase64: durl,
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"batchIndex":    batchIdx,
			"cols":          cols,
			"rows":          rows,
			"hadAlpha":      hadAlpha,
			"bgStripped":    stripped,
			"dominantColor": domHex,
			"cells":         outCells,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/normalize-poses":
		releaseSlot, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer releaseSlot()

		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return true
		}
		var in struct {
			Frames map[string]string `json:"frames"`
			Poses  []CommitPoseEntry `json:"poses"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效: "+err.Error())
			return true
		}
		type rawPosePair struct {
			key    string
			rawImg string
		}
		var pairs []rawPosePair
		seenRawKey := make(map[string]bool, len(in.Poses)+len(in.Frames))
		for i, item := range in.Poses {
			rawImg := strings.TrimSpace(item.ImageBase64)
			if rawImg == "" {
				continue
			}
			key := strings.TrimSpace(item.Key)
			if key == "" && i < len(AllBatchPoseSpecs) {
				key = AllBatchPoseSpecs[i].Key
			}
			if key == "" || seenRawKey[key] {
				continue
			}
			seenRawKey[key] = true
			pairs = append(pairs, rawPosePair{key: key, rawImg: rawImg})
		}
		if len(in.Frames) > 0 {
			frameKeys := make([]string, 0, len(in.Frames))
			for k := range in.Frames {
				frameKeys = append(frameKeys, k)
			}
			// 保持 frames 字典遍历顺序确定性
			sort.Strings(frameKeys)
			for _, k := range frameKeys {
				key := strings.TrimSpace(k)
				rawImg := strings.TrimSpace(in.Frames[k])
				if key == "" || rawImg == "" || seenRawKey[key] {
					continue
				}
				seenRawKey[key] = true
				pairs = append(pairs, rawPosePair{key: key, rawImg: rawImg})
			}
		}
		if len(pairs) == 0 {
			writeJSONError(w, http.StatusBadRequest, "请至少传入 1 张动作帧")
			return true
		}
		poseMap := make(map[string]*image.NRGBA, len(pairs))
		orderedKeys := make([]string, 0, len(pairs))
		for _, item := range pairs {
			im, err := decodeNRGBAFromBase64(item.rawImg)
			if err != nil {
				if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
					writeWorkshopError(w, wsErr)
					return true
				}
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("动作槽位 %s 图片无效: %v", item.key, err))
				return true
			}
			norm, err := normalizePoseCell192x208(im)
			if err != nil {
				writeWorkshopError(w, err)
				return true
			}
			orderedKeys = append(orderedKeys, item.key)
			poseMap[item.key] = norm
		}
		normImgs, scales := NormalizeAcrossPoses(poseMap)
		outList := make([]map[string]any, 0, len(orderedKeys))
		outFrames := make(map[string]string, len(orderedKeys))
		outScales := make(map[string]float64, len(orderedKeys))
		for _, key := range orderedKeys {
			durl, err := encodePNGDataURL(normImgs[key])
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			sc := math.Round(scales[key]*10000.0) / 10000.0
			outList = append(outList, map[string]any{
				"key":          key,
				"imageBase64":  durl,
				"scaleApplied": sc,
			})
			outFrames[key] = durl
			outScales[key] = sc
			if ck := CanonicalPoseKey(key); ck != key && outFrames[ck] == "" {
				outFrames[ck] = durl
				outScales[ck] = sc
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"poses":  outList,
			"frames": outFrames,
			"scales": outScales,
		})
		return true

	case r.Method == http.MethodPost && p == "/api/workshop/commit-batches":
		releaseSlot, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer releaseSlot()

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
		releaseSlot, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer releaseSlot()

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
			writeWorkshopError(w, err)
			return true
		}
		clean, hadAlpha, stripped, domHex, messy := StripSolidBackground(im)
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		cell, err := normalizePoseCell192x208(clean)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		normPoses, scales := NormalizeAcrossPoses(map[string]*image.NRGBA{"idle_open": cell})
		aligned := normPoses["idle_open"]
		if aligned == nil {
			aligned = cell
		}
		pngBytes, err := encodePNGBytes(aligned)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return true
		}
		b64 := base64.StdEncoding.EncodeToString(pngBytes)
		sc := math.Round(scales["idle_open"]*10000.0) / 10000.0
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "hadAlpha": hadAlpha, "bgStripped": stripped,
			"dominantColor": domHex, "suggestedColor": domHex,
			"previewBase64": b64, "previewUrl": "data:image/png;base64," + b64,
			"width": aligned.Bounds().Dx(), "height": aligned.Bounds().Dy(), "scaleApplied": sc,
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
		releaseSlot, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer releaseSlot()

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
			if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
				writeWorkshopError(w, wsErr)
				return true
			}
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
			writeWorkshopError(w, err)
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
			writeWorkshopError(w, err)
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
		raw, err := readBodyLimited(w, r)
		if err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			} else {
				writeJSONError(w, http.StatusBadRequest, "读取请求体失败")
			}
			return true
		}
		var in struct {
			AppID    string `json:"appId"`
			ClientID string `json:"clientId"`
			URL      string `json:"url"`
		}
		if len(bytes.TrimSpace(raw)) == 0 || json.Unmarshal(raw, &in) != nil {
			writeJSONError(w, http.StatusBadRequest, "参数格式无效")
			return true
		}
		appID, targetURL, verr := validateOpenAppRequest(in.AppID, in.ClientID, in.URL)
		if verr != nil {
			writeJSONError(w, http.StatusBadRequest, verr.Error())
			return true
		}
		opened, err := openExternalClientApp(appID, targetURL)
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
