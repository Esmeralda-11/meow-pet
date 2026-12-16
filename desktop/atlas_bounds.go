package main

import (
	"fmt"
	"math"
	"strings"
)

func quantileIndexFromHist(hist []int, total int, p float64) int {
	if len(hist) == 0 || total <= 0 {
		return 0
	}
	target := clampInt(int(math.Ceil(float64(total)*p)), 1, total)
	acc := 0
	for i, c := range hist {
		acc += c
		if acc >= target {
			return i
		}
	}
	return len(hist) - 1
}

func (a *SpriteAtlas) cellsHaveVisualDiff(r1, c1, r2, c2 int) bool {
	if a.sheet == nil || r1 < 0 || r1 >= a.Rows || r2 < 0 || r2 >= a.Rows || c1 < 0 || c1 >= a.Cols || c2 < 0 || c2 >= a.Cols {
		return false
	}
	b := a.sheet.Bounds()
	cw, ch := minInt(a.CellW, b.Dx()-maxInt(c1, c2)*a.CellW), minInt(a.CellH, b.Dy()-maxInt(r1, r2)*a.CellH)
	if cw <= 2 || ch <= 2 {
		return false
	}
	diffCnt, samples := 0, 0
	for y := 0; y < ch; y += 2 {
		row1 := (b.Min.Y + r1*a.CellH + y) * a.sheet.Stride
		row2 := (b.Min.Y + r2*a.CellH + y) * a.sheet.Stride
		for x := 0; x < cw; x += 2 {
			p1 := row1 + (b.Min.X+c1*a.CellW+x)*4
			p2 := row2 + (b.Min.X+c2*a.CellW+x)*4
			a1, a2 := int(a.sheet.Pix[p1+3]), int(a.sheet.Pix[p2+3])
			if a1 < 16 && a2 < 16 {
				continue
			}
			samples++
			d := absInt(int(a.sheet.Pix[p1])-int(a.sheet.Pix[p2])) +
				absInt(int(a.sheet.Pix[p1+1])-int(a.sheet.Pix[p2+1])) +
				absInt(int(a.sheet.Pix[p1+2])-int(a.sheet.Pix[p2+2])) +
				absInt(a1-a2)
			if d > 32 {
				diffCnt++
			}
		}
	}
	return samples > 0 && diffCnt > maxInt(10, samples/45)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (a *SpriteAtlas) computeBounds() {
	if a.sheet == nil {
		return
	}
	a.HasHoldCell, a.HasHoldSwayLeft, a.HasHoldSwayRight = false, false, false
	a.HasBlink, a.HasWalk, a.HasWave = false, false, false
	a.HasHopCell, a.HasFullJump, a.HasCustomHold = false, false, false
	a.HasTilt, a.HasSleep, a.HasYarnRow = false, false, false
	a.HasRead, a.HasGazeRows = false, false
	a.HasDirectionalJump, a.HasFrontJump = false, false
	a.IsSingleImage, a.hasDedicatedHop, a.hasValidFallback = false, false, false

	b := a.sheet.Bounds()
	w, h := b.Dx(), b.Dy()
	rawBottom := make([]float64, a.Rows*a.Cols)
	for i := range rawBottom {
		rawBottom[i] = -1
	}

	maxCellPixels := maxInt(1, a.CellW*a.CellH)
	hPass := make([]bool, maxCellPixels)
	coreMask := make([]bool, maxCellPixels)
	rowHist := make([]int, maxInt(1, a.CellH))
	colHist := make([]int, maxInt(1, a.CellW))

	for r := 0; r < a.Rows; r++ {
		a.rowValidCols[r] = a.rowValidCols[r][:0]
		y0, y1 := r*a.CellH, minInt(h, (r+1)*a.CellH)
		cellH := y1 - y0
		if cellH <= 0 {
			continue
		}
		for c := 0; c < a.Cols; c++ {
			x0, x1 := c*a.CellW, minInt(w, (c+1)*a.CellW)
			cellW := x1 - x0
			if cellW <= 0 {
				continue
			}

			firstY, maxLocalY, opaque := -1, -1, 0
			er := maxInt(2, minInt(cellW, cellH)/32)
			winLen := 2*er + 1
			clear(hPass[:cellW*cellH])
			clear(coreMask[:cellW*cellH])

			for ly := 0; ly < cellH; ly++ {
				rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
				run := 0
				for lx := 0; lx < cellW; lx++ {
					alpha := a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3]
					if alpha > 20 {
						opaque++
						if firstY < 0 {
							firstY = y0 + ly
						}
					}
					if alpha > 24 {
						maxLocalY = ly
					}
					if alpha >= 128 {
						run++
					} else {
						run = 0
					}
					if lx >= er && run >= winLen {
						hPass[ly*cellW+(lx-er)] = true
					}
				}
			}

			coreCnt := 0
			for lx := 0; lx < cellW; lx++ {
				run := 0
				for ly := 0; ly < cellH; ly++ {
					if hPass[ly*cellW+lx] {
						run++
					} else {
						run = 0
					}
					if ly >= er && run >= winLen {
						coreMask[(ly-er)*cellW+lx] = true
						coreCnt++
					}
				}
			}

			idx := r*a.Cols + c
			a.cellNonEmpty[idx] = false
			if opaque >= 20 {
				a.cellNonEmpty[idx] = true
				a.rowValidCols[r] = append(a.rowValidCols[r], c)
			}
			if firstY >= 0 {
				a.topYRatios[idx] = float64(firstY-y0) / float64(cellH)
			}
			if maxLocalY >= 0 && a.CellH > 0 {
				rawBottom[idx] = float64(maxLocalY+1) / float64(a.CellH)
			}

			// 去尾巴核心掩码测量（若核心为空则回退整格非透明像素）
			useCore := coreCnt >= 8
			clear(rowHist[:cellH])
			activeTotal := 0
			if useCore {
				for ly := 0; ly < cellH; ly++ {
					base := ly * cellW
					for lx := 0; lx < cellW; lx++ {
						if coreMask[base+lx] {
							rowHist[ly]++
							activeTotal++
						}
					}
				}
			} else if opaque > 0 {
				for ly := 0; ly < cellH; ly++ {
					rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
					for lx := 0; lx < cellW; lx++ {
						if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 20 {
							rowHist[ly]++
							activeTotal++
						}
					}
				}
			}

			if activeTotal > 0 {
				yTop := quantileIndexFromHist(rowHist[:cellH], activeTotal, 0.02)
				y98 := quantileIndexFromHist(rowHist[:cellH], activeTotal, 0.98)
				coreSpan := maxInt(1, y98-yTop+1)
				bandH := maxInt(2, int(math.Ceil(float64(coreSpan)*0.15)))
				bandStart := maxInt(0, y98+1-bandH)

				clear(colHist[:cellW])
				bandTotal := 0
				accumulateBand := func(yLo, yHi int) {
					for ly := yLo; ly <= yHi && ly < cellH; ly++ {
						if useCore {
							base := ly * cellW
							for lx := 0; lx < cellW; lx++ {
								if coreMask[base+lx] {
									colHist[lx]++
									bandTotal++
								}
							}
						} else {
							rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
							for lx := 0; lx < cellW; lx++ {
								if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 20 {
									colHist[lx]++
									bandTotal++
								}
							}
						}
					}
				}
				accumulateBand(bandStart, y98)
				if bandTotal < 4 {
					clear(colHist[:cellW])
					bandTotal = 0
					accumulateBand(0, cellH-1)
				}
				pawBottomY := y98
				if bandTotal > 0 {
					x05 := quantileIndexFromHist(colHist[:cellW], bandTotal, 0.05)
					x95 := quantileIndexFromHist(colHist[:cellW], bandTotal, 0.95)
					fl := clampFloat(float64(x05)/float64(cellW), 0.02, 0.90)
					fr := clampFloat(float64(x95+1)/float64(cellW), fl+0.06, 0.98)
					a.footLeftRatios[idx] = fl
					a.footRightRatios[idx] = fr

					xLo, xHi := clampInt(x05, 0, cellW-1), clampInt(maxInt(x05, x95), 0, cellW-1)
					for ly := cellH - 1; ly >= 0; ly-- {
						rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
						found := false
						for lx := xLo; lx <= xHi; lx++ {
							if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 32 {
								pawBottomY, found = ly, true
								break
							}
						}
						if found {
							break
						}
					}
				}
				if a.CellH > 0 {
					a.footYRatios[idx] = clampFloat(float64(pawBottomY+1)/float64(a.CellH), 0.50, 1.00)
				}
			}

			if r == 4 && opaque >= 24 {
				if c == 5 {
					a.HasHoldCell = true
				} else if c == 6 {
					a.HasHoldSwayLeft = true
				} else if c == 7 {
					a.HasHoldSwayRight = true
				}
			}
		}
	}

	rest := 0.94
	if len(rawBottom) > 0 && rawBottom[0] > 0 {
		rest = clampFloat(rawBottom[0], 0.72, 1.00)
	}
	a.restBottomYRatio = rest
	foundFallback := false
	if a.IsCellNonEmpty(0, 0) {
		a.fallbackRow, a.fallbackCol, foundFallback = 0, 0, true
	} else {
		for r := 0; r < a.Rows && !foundFallback; r++ {
			if len(a.rowValidCols[r]) > 0 {
				a.fallbackRow, a.fallbackCol, foundFallback = r, a.rowValidCols[r][0], true
			}
		}
	}
	a.hasValidFallback = foundFallback
	for i, v := range rawBottom {
		if v > 0 {
			a.bottomYRatios[i] = clampFloat(v, 0.72, 1.00)
		} else {
			a.bottomYRatios[i] = rest
		}
	}

	if a.Rows >= 5 {
		a.HasDirectionalJump = a.Variant.DirectionalJump
		a.HasFrontJump = a.Variant.FrontJump
	}

	rowNonEmptyCount := func(r int) int {
		if r < 0 || r >= a.Rows {
			return 0
		}
		return len(a.rowValidCols[r])
	}
	rowHasNonEmpty := func(r int) bool {
		return rowNonEmptyCount(r) > 0
	}

	isSchema2 := a.Variant.PoseSchema >= 2 || len(a.Variant.ProvidedPoses) > 0
	if a.Variant.SingleImage {
		a.IsSingleImage = true
	} else if !isSchema2 && a.Variant.WalkFrames == 1 && a.Variant.JumpFrames == 0 && a.Variant.YarnFrames == 0 && a.Variant.GazeDirs == 0 {
		hasAnyDiff := false
		for _, rc := range [][2]int{{0, 2}, {1, 0}, {1, 1}, {3, 1}, {4, 1}, {4, 5}, {5, 1}, {6, 0}, {7, 0}, {8, 1}, {9, 0}, {9, 4}, {10, 0}, {10, 4}} {
			if rc[0] < a.Rows && rc[1] < a.Cols && a.IsCellNonEmpty(rc[0], rc[1]) && a.cellsHaveVisualDiff(rc[0], rc[1], 0, 0) {
				hasAnyDiff = true
				break
			}
		}
		a.IsSingleImage = !hasAnyDiff
	}

	if a.IsSingleImage {
		return
	}

	if isSchema2 {
		providedSet := make(map[string]bool, len(a.Variant.ProvidedPoses))
		for _, rawKey := range a.Variant.ProvidedPoses {
			trimmed := strings.TrimSpace(rawKey)
			if trimmed == "" {
				continue
			}
			providedSet[trimmed] = true
			if ck := CanonicalPoseKey(trimmed); ck != "" {
				providedSet[ck] = true
			}
		}

		a.HasBlink = providedSet["idle_blink"] && a.IsCellNonEmpty(0, 2)

		wrCnt, wlCnt := 0, 0
		for i := 0; i < 8; i++ {
			if providedSet[fmt.Sprintf("walk_right_%d", i)] {
				wrCnt++
			}
			if providedSet[fmt.Sprintf("walk_left_%d", i)] {
				wlCnt++
			}
		}
		a.HasWalk = (wrCnt >= 2 || wlCnt >= 2) && rowNonEmptyCount(1) >= 2
		a.HasWave = providedSet["wave"] && a.IsCellNonEmpty(3, 1)

		fullJumpCnt := 0
		for _, jk := range [4]string{"jump_rise", "jump_apex", "jump_fall", "jump_land"} {
			if providedSet[jk] {
				fullJumpCnt++
			}
		}
		a.HasFullJump = fullJumpCnt >= 2 && rowHasNonEmpty(4)
		a.hasDedicatedHop = (providedSet["jump"] || providedSet["jump_hop"]) && a.IsCellNonEmpty(4, 1)
		a.HasHopCell = a.hasDedicatedHop || a.HasFullJump

		a.HasCustomHold = providedSet["hold"] && a.IsCellNonEmpty(4, 5)
		a.HasTilt = providedSet["tilt"] && a.IsCellNonEmpty(5, 1)
		a.HasSleep = providedSet["sleep"] && a.IsCellNonEmpty(6, 0)

		yarnCnt := 0
		for i := 0; i < 4; i++ {
			if providedSet[fmt.Sprintf("yarn_%d", i)] {
				yarnCnt++
			}
		}
		a.HasYarnRow = yarnCnt >= 2 && rowHasNonEmpty(7)
		a.HasRead = providedSet["read"] && a.IsCellNonEmpty(8, 1)

		gazeCnt := 0
		for _, gk := range [8]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"} {
			if providedSet[gk] {
				gazeCnt++
			}
		}
		a.HasGazeRows = (gazeCnt >= 2 || providedSet["gaze_right"] || providedSet["gaze_left"]) && (rowHasNonEmpty(9) || rowHasNonEmpty(10))
		return
	}

	a.HasWalk = a.Rows >= 2 && (a.Variant.WalkFrames >= 2 ||
		(a.Variant.WalkFrames == 0 && rowNonEmptyCount(1) >= 2 &&
			(a.cellsHaveVisualDiff(1, 0, 0, 0) || a.cellsHaveVisualDiff(1, 1, 1, 0) ||
				a.cellsHaveVisualDiff(1, 2, 1, 0) || a.cellsHaveVisualDiff(1, 4, 1, 0))))
	a.HasBlink = a.IsCellNonEmpty(0, 2) && a.cellsHaveVisualDiff(0, 2, 0, 0)
	a.HasWave = a.IsCellNonEmpty(3, 1) && a.cellsHaveVisualDiff(3, 1, 0, 0)
	a.HasFullJump = a.Rows >= 5 && a.Variant.JumpFrames >= 2 && rowHasNonEmpty(4)
	a.hasDedicatedHop = a.Rows >= 5 && a.IsCellNonEmpty(4, 1) && a.cellsHaveVisualDiff(4, 1, 0, 0)
	a.HasHopCell = a.HasFullJump || a.hasDedicatedHop
	a.HasCustomHold = a.IsCellNonEmpty(4, 5) && a.cellsHaveVisualDiff(4, 5, 0, 0)
	a.HasTilt = a.IsCellNonEmpty(5, 1) && a.cellsHaveVisualDiff(5, 1, 0, 0)
	a.HasSleep = a.IsCellNonEmpty(6, 0) && a.cellsHaveVisualDiff(6, 0, 0, 0)
	a.HasYarnRow = a.Rows >= 8 && rowHasNonEmpty(7) && (a.Variant.YarnFrames >= 2 ||
		(a.Variant.WalkFrames == 0 && a.IsCellNonEmpty(7, 0) && a.cellsHaveVisualDiff(7, 0, 0, 0)))
	a.HasRead = a.IsCellNonEmpty(8, 1) && a.cellsHaveVisualDiff(8, 1, 0, 0)
	a.HasGazeRows = a.Rows >= 11 && (rowHasNonEmpty(9) || rowHasNonEmpty(10)) && (a.Variant.GazeDirs >= 4 ||
		(a.Variant.GazeDirs == 0 && (a.cellsHaveVisualDiff(9, 0, 9, 4) || a.cellsHaveVisualDiff(9, 0, 10, 0) || a.cellsHaveVisualDiff(9, 4, 10, 4))))
}
