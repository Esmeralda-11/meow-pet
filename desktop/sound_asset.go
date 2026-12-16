package main

import (
	"encoding/binary"
	"math"
	"sync"
)

const (
	chimeSampleRate    = 22050
	chimeBitsPerSample = 16
	chimeChannels      = 1
	chimeSampleCount   = 7717
	chimeWAVHeaderSize = 44
	// -12 dBFS 峰值幅度（10^(-12/20) ≈ 0.2511886），温暖柔和且绝不削波。
	chimeTargetPeak = 0.2511886
)

var (
	attentionChimeOnce sync.Once
	attentionChimeWAV  []byte
)

// AttentionChimeWAV 返回包级常驻的双音木琴/风铃标准 RIFF/WAVE PCM 字节切片（约 15.4KB）。
// 底层数组在整个进程生命周期内永不释放，确保 Windows PlaySoundW(SND_MEMORY|SND_ASYNC) 异步播放绝对安全。
func AttentionChimeWAV() []byte {
	attentionChimeOnce.Do(func() {
		attentionChimeWAV = buildAttentionChimeWAV()
	})
	return attentionChimeWAV
}

func buildAttentionChimeWAV() []byte {
	raw := make([]float64, chimeSampleCount)
	const (
		note1Freq  = 587.33 // D5 温暖木琴基音
		note2Freq  = 880.00 // A5 纯五度风铃泛音
		note2Start = 0.095
		attackSec  = 0.006
		tailSec    = 0.014
		totalDur   = float64(chimeSampleCount) / float64(chimeSampleRate)
	)

	maxAbs := 0.0
	for i := 0; i < chimeSampleCount; i++ {
		t := float64(i) / float64(chimeSampleRate)
		s := chimeToneSample(t, note1Freq, 13.5, 0.18, attackSec)
		if t >= note2Start {
			s += 0.92 * chimeToneSample(t-note2Start, note2Freq, 12.8, 0.14, attackSec)
		}
		if rem := totalDur - t; rem < tailSec {
			u := clampFloat(rem/tailSec, 0.0, 1.0)
			s *= u * u * (3.0 - 2.0*u)
		}
		raw[i] = s
		if a := math.Abs(s); a > maxAbs {
			maxAbs = a
		}
	}

	gain := 0.0
	if maxAbs > 1e-9 {
		gain = (chimeTargetPeak * 32767.0) / maxAbs
	}

	dataSize := chimeSampleCount * (chimeBitsPerSample / 8) * chimeChannels
	buf := make([]byte, chimeWAVHeaderSize+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], chimeChannels)
	binary.LittleEndian.PutUint32(buf[24:28], chimeSampleRate)
	byteRate := uint32(chimeSampleRate * chimeChannels * (chimeBitsPerSample / 8))
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	blockAlign := uint16(chimeChannels * (chimeBitsPerSample / 8))
	binary.LittleEndian.PutUint16(buf[32:34], blockAlign)
	binary.LittleEndian.PutUint16(buf[34:36], chimeBitsPerSample)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))

	off := chimeWAVHeaderSize
	for i := 0; i < chimeSampleCount; i++ {
		pcm := int(math.Round(raw[i] * gain))
		pcm = clampInt(pcm, -32767, 32767)
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(int16(pcm)))
		off += 2
	}
	return buf
}

func chimeToneSample(localT, freq, decayRate, overtoneMix, attackSec float64) float64 {
	if localT < 0 {
		return 0
	}
	env := math.Exp(-localT * decayRate)
	if localT < attackSec {
		env *= 0.5 * (1.0 - math.Cos(math.Pi*localT/attackSec))
	}
	w := 2.0 * math.Pi * freq * localT
	fundamental := math.Sin(w)
	harmonic2 := overtoneMix * math.Sin(2.0*w) * math.Exp(-localT*decayRate*0.65)
	harmonic3 := (overtoneMix * 0.35) * math.Sin(3.0*w) * math.Exp(-localT*decayRate*1.2)
	return env * (fundamental + harmonic2 + harmonic3)
}
