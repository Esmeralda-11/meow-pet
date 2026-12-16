package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"net/http"
	"sort"
	"strings"
)

type workshopImageInput struct {
	ImageBase64, PNGBase64, ImageDataURL, DataURL string
}

func (in workshopImageInput) decode() (*image.NRGBA, error) {
	return decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
}

func (b *BridgeServer) handleWorkshopAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	if r.Method == http.MethodGet && p == "/api/workshop/cat-poses" {
		q := r.URL.Query()
		if res, err := b.controller.Store().ReadCatPosesWithAnchors(trimStr(q.Get("packId")), trimStr(q.Get("variantId"))); err != nil {
			writeWorkshopError(w, err)
		} else {
			writeJSON(w, http.StatusOK, res)
		}
		return true
	}
	if r.Method != http.MethodPost {
		return false
	}

	switch p {
	case "/api/workshop/batch-slice", "/api/workshop/normalize-poses", "/api/workshop/commit-batches", "/api/workshop/preview-cat", "/api/workshop/cutout":
		release, ok := b.acquireHeavyImageSlot(r.Context())
		if !ok {
			writeJSONError(w, http.StatusServiceUnavailable, "图像处理请求已取消")
			return true
		}
		defer release()
	}

	switch p {
	case "/api/workshop/batch-slice":
		var in struct {
			workshopImageInput
			BatchIndex, Cols, Rows int
			Keys                   []string
		}
		if !b.decodeReq(w, r, &in) {
			return true
		}
		im, err := in.decode()
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		normBatchIdx := NormalizeBatchIndex(in.BatchIndex)
		cols, rows := in.Cols, in.Rows
		if cols <= 0 || rows <= 0 {
			isWide := im.Bounds().Dy() > 0 && float64(im.Bounds().Dx())/float64(im.Bounds().Dy()) >= 1.32
			if isWide && (len(in.Keys) >= 8 || normBatchIdx == 3 || normBatchIdx == 7) {
				cols, rows = 4, 2
			} else {
				cols, rows = 2, 2
			}
		}
		cells, hadAlpha, stripped, messy, domHex := SliceBatchGrid(im, cols, rows, (normBatchIdx == 3 || normBatchIdx == 7) && cols*rows >= 8)
		if messy {
			writeWorkshopError(w, newWorkshopErr(http.StatusUnprocessableEntity, "messy_photo", messyPhotoGuidance))
			return true
		}
		specs, batchIdx := BatchPoseSpecsSliceForIndex(normBatchIdx, len(cells))
		outCells := make([]BatchSliceCell, len(cells))
		anchors := make(map[string]FootAnchor, len(cells))
		poseImgs := make(map[string]*image.NRGBA, len(cells))
		for i, cell := range cells {
			durl, err := encodePNGDataURL(cell)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			key, slotName, label := fmt.Sprintf("cell_%d", i), fmt.Sprintf("格%d", i+1), fmt.Sprintf("动作 %d", i+1)
			if i < len(specs) {
				key, slotName, label = specs[i].Key, specs[i].Slot, specs[i].Label
			}
			if i < len(in.Keys) && trimStr(in.Keys[i]) != "" {
				key = CanonicalPoseKey(in.Keys[i])
			}
			anc := ComputeImageFootAnchor(cell)
			ck := firstNonEmpty(CanonicalPoseKey(key), key)
			anchors[ck], poseImgs[ck] = anc, cell
			outCells[i] = BatchSliceCell{Slot: slotName, Key: key, Label: label, PreviewBase64: durl, FootY: anc.FootY, FootL: anc.FootL, FootR: anc.FootR}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "batchIndex": batchIdx, "cols": cols, "rows": rows,
			"hadAlpha": hadAlpha, "bgStripped": stripped, "dominantColor": domHex,
			"cells": outCells, "anchors": anchors, "walkWarning": DetectWalkWarningFromMap(poseImgs),
		})

	case "/api/workshop/normalize-poses":
		var in struct {
			Frames map[string]string
			Poses  []CommitPoseEntry
		}
		if !b.decodeReq(w, r, &in) {
			return true
		}
		var orderedKeys []string
		rawByKey := map[string]string{}
		addPair := func(k, raw string) {
			k, raw = trimStr(k), trimStr(raw)
			if k != "" && raw != "" && rawByKey[k] == "" {
				rawByKey[k], orderedKeys = raw, append(orderedKeys, k)
			}
		}
		frameKeys := make([]string, 0, len(in.Frames))
		for k := range in.Frames {
			frameKeys = append(frameKeys, k)
		}
		sort.Strings(frameKeys)
		for _, k := range frameKeys {
			addPair(k, in.Frames[k])
		}
		for i, item := range in.Poses {
			key := trimStr(item.Key)
			if key == "" && i < len(AllBatchPoseSpecs) {
				key = AllBatchPoseSpecs[i].Key
			}
			addPair(key, item.ImageBase64)
		}
		if len(orderedKeys) == 0 {
			writeJSONError(w, http.StatusBadRequest, "请至少传入 1 张动作帧")
			return true
		}
		poseMap := make(map[string]*image.NRGBA, len(orderedKeys))
		for _, key := range orderedKeys {
			norm, err := decodeAndNormalizePoseSlot(key, rawByKey[key])
			if err != nil {
				writeWorkshopError(w, err)
				return true
			}
			poseMap[key] = norm
		}
		normImgs, scales := NormalizeAcrossPoses(poseMap)
		outFrames := make(map[string]string, len(orderedKeys))
		outScales := make(map[string]float64, len(orderedKeys))
		outAnchors := make(map[string]FootAnchor, len(orderedKeys))
		canonImgs := make(map[string]*image.NRGBA, len(orderedKeys))
		for _, key := range orderedKeys {
			durl, err := encodePNGDataURL(normImgs[key])
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return true
			}
			sc, anc := math.Round(scales[key]*10000.0)/10000.0, ComputeImageFootAnchor(normImgs[key])
			outFrames[key], outScales[key], outAnchors[key] = durl, sc, anc
			if ck := CanonicalPoseKey(key); ck != "" {
				if ck == key || canonImgs[ck] == nil {
					canonImgs[ck] = normImgs[key]
				}
				if ck != key && outFrames[ck] == "" {
					outFrames[ck], outScales[ck], outAnchors[ck] = durl, sc, anc
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "frames": outFrames, "scales": outScales,
			"anchors": outAnchors, "walkWarning": DetectWalkWarningFromMap(canonImgs),
		})

	case "/api/workshop/preview-cat":
		var in workshopImageInput
		if !b.decodeReq(w, r, &in) {
			return true
		}
		im, err := in.decode()
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		aligned, hadAlpha, stripped, domHex, sc, err := prepareSingleCatIdleCell(im, false)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		durl, err := encodePNGDataURL(aligned)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return true
		}
		anc := ComputeImageFootAnchor(aligned)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "hadAlpha": hadAlpha, "bgStripped": stripped, "dominantColor": domHex,
			"previewUrl": durl, "width": aligned.Bounds().Dx(), "height": aligned.Bounds().Dy(),
			"scaleApplied": sc, "anchor": anc,
			"footY": anc.FootY, "footL": anc.FootL, "footR": anc.FootR, "walkWarning": "",
		})

	case "/api/workshop/cutout":
		var in struct {
			workshopImageInput
			NormalizeCell bool
		}
		if !b.decodeReq(w, r, &in) {
			return true
		}
		im, err := in.decode()
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		var outImg *image.NRGBA
		if in.NormalizeCell {
			if outImg, err = normalizePoseCell192x208(im); err != nil {
				writeWorkshopError(w, err)
				return true
			}
		} else {
			outImg, _, _, _, _ = StripSolidBackground(im)
		}
		durl, err := encodePNGDataURL(outImg)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dataUrl": durl, "width": outImg.Bounds().Dx(), "height": outImg.Bounds().Dy()})

	case "/api/workshop/commit-batches":
		var req CommitBatchesRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return b.controller.Store().CommitBatchesCat(req) })
		}
	case "/api/workshop/import-cat":
		var req ImportSingleCatRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return b.controller.Store().ImportSingleCat(req) })
		}
	case "/api/workshop/import":
		var req ImportSpriteRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return b.controller.Store().ImportSpriteSheet(req) })
		}
	case "/api/workshop/pack/rename", "/api/workshop/pack/move", "/api/workshop/pack/delete":
		var req PackManageRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		if p == "/api/workshop/pack/move" {
			moved, err := b.controller.Store().MoveVariant(req)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
			} else {
				b.controller.NotifyPackMoved(moved)
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot(), "moved": moved})
			}
			return true
		}
		var err error
		if p == "/api/workshop/pack/rename" {
			err = b.controller.Store().RenamePack(req)
		} else {
			err = b.controller.Store().DeleteVariant(req)
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
		} else {
			if p == "/api/workshop/pack/delete" {
				b.controller.NotifyPackMutated(req.PackID, req.VariantID)
			} else {
				b.controller.NotifyPackMutated("", "")
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		}
	case "/api/workshop/pack/restore-dahei":
		packs := b.controller.Store().RestoreDahei()
		b.controller.NotifyPackMutated("dahei", "dahei")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": packs})
	default:
		return false
	}
	return true
}

func (b *BridgeServer) decodeReqBody(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) bool {
	raw, err := readBodyLimited(w, r)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
		return false
	}
	if allowEmpty && len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		writeJSONError(w, http.StatusBadRequest, "参数格式无效: "+err.Error())
		return false
	}
	return true
}

func (b *BridgeServer) decodeReq(w http.ResponseWriter, r *http.Request, dst any) bool {
	return b.decodeReqBody(w, r, dst, false)
}

func (b *BridgeServer) decodeOptionalReq(w http.ResponseWriter, r *http.Request, dst any) bool {
	return b.decodeReqBody(w, r, dst, true)
}

func (b *BridgeServer) finishImportResult(w http.ResponseWriter, activate bool, fn func() (PetPack, PetVariant, error)) {
	pack, variant, err := fn()
	if err != nil {
		writeWorkshopError(w, err)
		return
	}
	b.finishPackMutation(w, pack, variant, activate)
}

func (b *BridgeServer) finishPackMutation(w http.ResponseWriter, pack PetPack, variant PetVariant, activate bool) {
	b.controller.NotifyPackMutated(pack.ID, variant.ID)
	if activate {
		cur := b.controller.StateSnapshot().Settings
		nextCats := upsertPrimaryCatPlacement(cur.ActiveCats, pack.ID, variant.ID)
		_, _ = b.controller.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &nextCats, PetHidden: boolPtr(false)})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "packId": pack.ID, "variantId": variant.ID, "layout": variant.Layout,
		"pack": pack, "variant": variant, "packs": b.controller.PacksSnapshot(),
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
