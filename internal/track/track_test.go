// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package track

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestTrackLifecycle(t *testing.T) {
	tr := New(Thresholds{HeadingDeg: 15, SpeedKt: 5, AltitudeFt: 500, Refresh: time.Minute, Timeout: time.Minute, MaxTracks: 2})
	t0 := time.Unix(0, 0)
	k, _, _ := tr.Update("a", t0, Kinematics{Lat: F(1), Lon: F(2), HeadingDeg: F(350), SpeedKt: F(10)})
	assert.Equal(t, Start, k)
	k, _, _ = tr.Update("a", t0.Add(time.Second), Kinematics{HeadingDeg: F(4), SpeedKt: F(12)})
	assert.Equal(t, None, k, "350° to 4° is a 14° turn, across north")
	k, _, ch := tr.Update("a", t0.Add(2*time.Second), Kinematics{HeadingDeg: F(30)})
	assert.Equal(t, Change, k)
	assert.Equal(t, []string{"heading"}, ch)
	k, _, ch = tr.Update("a", t0.Add(2*time.Minute), Kinematics{HeadingDeg: F(31)})
	assert.Equal(t, Change, k)
	assert.Equal(t, []string{"refresh"}, ch)

	tr.Update("b", t0, Kinematics{Lat: F(1), Lon: F(1)})
	k, s, _ := tr.Update("c", t0, Kinematics{Lat: F(1), Lon: F(1)})
	assert.Equal(t, None, k)
	assert.Nil(t, s)
	assert.EqualValues(t, 1, tr.Dropped)

	ended := tr.Expire(t0.Add(150 * time.Second))
	assert.Len(t, ended, 1)
	assert.Equal(t, "b", ended[0].ID)
	assert.Equal(t, 1, tr.Len())
}
