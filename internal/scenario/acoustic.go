// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package scenario

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/beaglabs/carnyx/formats/bwf"
)

// Hydrophone is a two-channel hydrophone at Thimble Shoal recording a
// passing ship (blade-rate tonal on channel 1) and a dolphin whistle
// (channel 2).
type Hydrophone struct {
	Start   time.Time
	Rate    uint32
	Seconds int
}

// Recording returns the Broadcast Wave file.
func (h Hydrophone) Recording() []byte {
	n := int(h.Rate) * h.Seconds
	frames := make([][]int16, n)
	for i := range frames {
		t := float64(i) / float64(h.Rate)
		ship := 0.0
		if t >= 2 && t < 6 {
			ship = 6000 * math.Sin(2*math.Pi*120*t) * (1 + 0.5*math.Sin(2*math.Pi*7.5*t))
		}
		whistle := 0.0
		if t >= 7.25 && t < 7.5 {
			whistle = 5000 * math.Sin(2*math.Pi*(1500+12000*(t-7.25))*t)
		}
		noise := float64((i*7919)%201 - 100)
		frames[i] = []int16{int16(ship + noise), int16(whistle + noise)}
	}
	return bwf.Write(h.Rate, 2, frames, h.Start, "Hydrophone H1, deployment 7", "Thimble Shoal", 36.9817, -76.1219)
}

// Selections is the Raven table an analyst saved for the recording.
func (h Hydrophone) Selections(sound string) string {
	var sb strings.Builder
	sb.WriteString("Selection\tView\tChannel\tBegin Time (s)\tEnd Time (s)\tLow Freq (Hz)\tHigh Freq (Hz)\tBegin File\tAnnotation\tBlade Rate (Hz)\tConfidence\n")
	row := func(n int, view string, ch int, b, e float64, lo, hi string, label, blade, conf string) {
		sb.WriteString(fmt.Sprintf("%d\t%s\t%d\t%.4f\t%.4f\t%s\t%s\t%s\t%s\t%s\t%s\n", n, view, ch, b, e, lo, hi, sound, label, blade, conf))
	}
	row(1, "Waveform 1", 1, 2.0, 6.0, "", "", "cargo ship", "7.5", "0.92")
	row(1, "Spectrogram 1", 1, 2.0, 6.0, "60", "480", "cargo ship", "7.5", "0.92")
	row(2, "Spectrogram 1", 2, 7.25, 7.5, "1400", "5200", "dolphin whistle", "", "0.7")
	return sb.String()
}
