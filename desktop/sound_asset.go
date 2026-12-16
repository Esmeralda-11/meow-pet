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
	chimeTargetPeak    = 0.2511886 // -12 dBFS 温暖柔和峰值幅度
)

var (
	attentionChimeOnce sync.Once
	attentionChimeWAV  []byte
)

// AttentionChimeWAV 返回包级常驻的双音木琴/风铃 RIFF/WAVE PCM 字节切片（进程生命周期内常驻，供异步播放安全复用）。
func AttentionChimeWAV() []byte {
	attentionChimeOnce.Do(func() { attentionChimeWAV = buildAttentionChimeWAV() })
	return attentionChimeWAV
}

func buildAttentionChimeWAV() []byte {
	const (
		note1Freq, note2Freq = 587.33, 880.00
		note2Start           = 0.095
		attackSec, tailSec   = 0.006, 0.014
		totalDur             = float64(chimeSampleCount) / float64(chimeSampleRate)
		bytesPerSample       = (chimeBitsPerSample / 8) * chimeChannels
		dataSize             = chimeSampleCount * bytesPerSample
	)
	raw := make([]float64, chimeSampleCount)
	maxAbs := 0.0
	for i := range raw {
		t := float64(i) / float64(chimeSampleRate)
		s := chimeToneSample(t, note1Freq, 13.5, 0.18, attackSec)
		if t >= note2Start {
			s += 0.92 * chimeToneSample(t-note2Start, note2Freq, 12.8, 0.14, attackSec)
		}
		if rem := totalDur - t; rem < tailSec {
			u := clampFloat(rem/tailSec, 0.0, 1.0)
			s *= u * u * (3.0 - 2.0*u)
		}
		raw[i], maxAbs = s, math.Max(maxAbs, math.Abs(s))
	}
	gain := 0.0
	if maxAbs > 1e-9 {
		gain = (chimeTargetPeak * 32767.0) / maxAbs
	}
	buf := make([]byte, chimeWAVHeaderSize+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], chimeChannels)
	binary.LittleEndian.PutUint32(buf[24:28], chimeSampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], uint32(chimeSampleRate*bytesPerSample))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(bytesPerSample))
	binary.LittleEndian.PutUint16(buf[34:36], chimeBitsPerSample)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range raw {
		pcm := clampInt(int(math.Round(s*gain)), -32767, 32767)
		binary.LittleEndian.PutUint16(buf[chimeWAVHeaderSize+i*2:], uint16(int16(pcm)))
	}
	return buf
}

func chimeToneSample(t, freq, decay, mix, attack float64) float64 {
	if t < 0 {
		return 0
	}
	env := math.Exp(-t * decay)
	if t < attack {
		env *= 0.5 * (1.0 - math.Cos(math.Pi*t/attack))
	}
	w := 2.0 * math.Pi * freq * t
	h2 := mix * math.Sin(2.0*w) * math.Exp(-t*decay*0.65)
	h3 := (mix * 0.35) * math.Sin(3.0*w) * math.Exp(-t*decay*1.2)
	return env * (math.Sin(w) + h2 + h3)
}
