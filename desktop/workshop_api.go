package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"net/http"
	"sort"
)

type workshopImageInput struct {
	ImageBase64, PNGBase64, ImageDataURL, DataURL string
}

func (in workshopImageInput) decodeOrWrite(w http.ResponseWriter) (*image.NRGBA, bool) {
	im, err := decodeNRGBAFromBase64(firstNonEmpty(in.ImageBase64, in.PNGBase64, in.ImageDataURL, in.DataURL))
	if err != nil {
		writeWorkshopError(w, err)
		return nil, false
	}
	return im, true
}

func encodePNGOr500(w http.ResponseWriter, im image.Image) (string, bool) {
	u, err := encodePNGDataURL(im)
	if err != nil {
		writeErr500(w, err)
		return "", false
	}
	return u, true
}

func (b *BridgeServer) handleWorkshopAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	ctrl, st := b.controller, b.controller.Store()
	if r.Method == http.MethodGet && p == "/api/workshop/cat-poses" {
		q := r.URL.Query()
		if res, err := st.ReadCatPosesWithAnchors(trimStr(q.Get("packId")), trimStr(q.Get("variantId"))); err != nil {
			writeWorkshopError(w, err)
		} else {
			writeOK(w, res)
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
		im, ok := in.decodeOrWrite(w)
		if !ok {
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
			durl, ok := encodePNGOr500(w, cell)
			if !ok {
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
		writeOKMap(w, jsonMap{
			"batchIndex": batchIdx, "cols": cols, "rows": rows,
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
			writeBadReq(w, "请至少传入 1 张动作帧")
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
			durl, ok := encodePNGOr500(w, normImgs[key])
			if !ok {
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
		writeOKMap(w, jsonMap{
			"frames": outFrames, "scales": outScales,
			"anchors": outAnchors, "walkWarning": DetectWalkWarningFromMap(canonImgs),
		})

	case "/api/workshop/preview-cat":
		var in workshopImageInput
		if !b.decodeReq(w, r, &in) {
			return true
		}
		im, ok := in.decodeOrWrite(w)
		if !ok {
			return true
		}
		aligned, hadAlpha, stripped, domHex, sc, err := prepareSingleCatIdleCell(im, false)
		if err != nil {
			writeWorkshopError(w, err)
			return true
		}
		durl, ok := encodePNGOr500(w, aligned)
		if !ok {
			return true
		}
		anc := ComputeImageFootAnchor(aligned)
		writeOKMap(w, jsonMap{
			"hadAlpha": hadAlpha, "bgStripped": stripped, "dominantColor": domHex,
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
		im, ok := in.decodeOrWrite(w)
		if !ok {
			return true
		}
		var outImg *image.NRGBA
		var err error
		if in.NormalizeCell {
			if outImg, err = normalizePoseCell192x208(im); err != nil {
				writeWorkshopError(w, err)
				return true
			}
		} else {
			outImg, _, _, _, _ = StripSolidBackground(im)
		}
		if durl, ok := encodePNGOr500(w, outImg); ok {
			writeOKMap(w, jsonMap{"dataUrl": durl, "width": outImg.Bounds().Dx(), "height": outImg.Bounds().Dy()})
		}

	case "/api/workshop/commit-batches":
		var req CommitBatchesRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return st.CommitBatchesCat(req) })
		}
	case "/api/workshop/import-cat":
		var req ImportSingleCatRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return st.ImportSingleCat(req) })
		}
	case "/api/workshop/import":
		var req ImportSpriteRequest
		if b.decodeReq(w, r, &req) {
			b.finishImportResult(w, req.Activate, func() (PetPack, PetVariant, error) { return st.ImportSpriteSheet(req) })
		}
	case "/api/workshop/pack/rename", "/api/workshop/pack/move", "/api/workshop/pack/delete":
		var req PackManageRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		if p == "/api/workshop/pack/move" {
			if moved, err := st.MoveVariant(req); err != nil {
				writeBadReq(w, err.Error())
			} else {
				ctrl.NotifyPackMoved(moved)
				writeOKMap(w, jsonMap{"packs": ctrl.PacksSnapshot(), "moved": moved})
			}
			return true
		}
		var err error
		if p == "/api/workshop/pack/rename" {
			err = st.RenamePack(req)
		} else {
			err = st.DeleteVariant(req)
		}
		if err != nil {
			writeBadReq(w, err.Error())
		} else {
			if p == "/api/workshop/pack/delete" {
				ctrl.NotifyPackMutated(req.PackID, req.VariantID)
			} else {
				ctrl.NotifyPackMutated("", "")
			}
			writeOKMap(w, jsonMap{"packs": ctrl.PacksSnapshot()})
		}
	case "/api/workshop/pack/restore-dahei":
		packs := st.RestoreDahei()
		ctrl.NotifyPackMutated("dahei", "dahei")
		writeOKMap(w, jsonMap{"packs": packs})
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
		writeBadReq(w, "参数格式无效: "+err.Error())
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
	writeOKMap(w, jsonMap{
		"packId": pack.ID, "variantId": variant.ID, "layout": variant.Layout,
		"pack": pack, "variant": variant, "packs": b.controller.PacksSnapshot(),
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := trimStr(v); s != "" {
			return s
		}
	}
	return ""
}
