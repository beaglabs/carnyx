// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package track turns a stream of position reports into track start, change
// and end decisions (contract §7): a change is emitted only when heading,
// speed or altitude moved beyond a threshold, or a refresh interval passed.
package track

import (
	"math"
	"sort"
	"time"
)

// Thresholds decide when an update is worth an event.
type Thresholds struct {
	HeadingDeg float64       `mapstructure:"heading_deg"`
	SpeedKt    float64       `mapstructure:"speed_kt"`
	AltitudeFt float64       `mapstructure:"altitude_ft"`
	Refresh    time.Duration `mapstructure:"refresh"`
	Timeout    time.Duration `mapstructure:"timeout"`
	MaxTracks  int           `mapstructure:"max_tracks"`
}

// Defaults are the thresholds each format spec documents unless it says otherwise.
func Defaults() Thresholds {
	return Thresholds{HeadingDeg: 15, SpeedKt: 5, AltitudeFt: 500, Refresh: time.Minute, Timeout: 3 * time.Minute, MaxTracks: 20000}
}

// Kinematics is the moving part of a track. Nil fields are unknown.
type Kinematics struct {
	Lat, Lon   *float64
	AltitudeFt *float64
	SpeedKt    *float64
	HeadingDeg *float64
}

// Kind is what an update means.
type Kind int

const (
	None Kind = iota
	Start
	Change
)

// State is one live track.
type State struct {
	ID          string
	First, Last time.Time
	Updates     int64
	Now         Kinematics
	// Info holds format-specific facts that are not kinematics (a ship name,
	// a callsign), kept for the end event.
	Info map[string]any

	emitted     Kinematics
	emittedAt   time.Time
	emittedOnce bool
}

// Tracker holds the live tracks of one source.
type Tracker struct {
	T       Thresholds
	tracks  map[string]*State
	Dropped int64 // updates refused because MaxTracks was reached
}

// New returns an empty tracker.
func New(t Thresholds) *Tracker { return &Tracker{T: t, tracks: map[string]*State{}} }

// Len is the number of live tracks.
func (t *Tracker) Len() int { return len(t.tracks) }

// Get returns a live track or nil.
func (t *Tracker) Get(id string) *State { return t.tracks[id] }

// Touch creates or returns a track without counting a kinematic update (for
// identification messages). ok is false when MaxTracks refused it.
func (t *Tracker) Touch(id string, at time.Time) (s *State, created, ok bool) {
	s = t.tracks[id]
	if s == nil {
		if t.T.MaxTracks > 0 && len(t.tracks) >= t.T.MaxTracks {
			t.Dropped++
			return nil, false, false
		}
		s = &State{ID: id, First: at, Info: map[string]any{}}
		t.tracks[id] = s
		created = true
	}
	if at.After(s.Last) {
		s.Last = at
	}
	return s, created, true
}

// Update applies a report. It returns Start for the first position of a
// track, Change when a threshold was crossed (with the names of what
// changed), otherwise None.
func (t *Tracker) Update(id string, at time.Time, k Kinematics) (Kind, *State, []string) {
	s, _, ok := t.Touch(id, at)
	if !ok {
		return None, nil, nil
	}
	s.Updates++
	merge(&s.Now, k)
	if !s.emittedOnce {
		if s.Now.Lat == nil && s.Now.AltitudeFt == nil && s.Now.SpeedKt == nil {
			return None, s, nil // nothing kinematic yet
		}
		t.mark(s)
		return Start, s, nil
	}
	// A quantity reported for the first time (a velocity after the first
	// position, say) is adopted without counting as a change.
	adopt(&s.emitted.HeadingDeg, s.Now.HeadingDeg)
	adopt(&s.emitted.SpeedKt, s.Now.SpeedKt)
	adopt(&s.emitted.AltitudeFt, s.Now.AltitudeFt)
	var changed []string
	if moved(s.emitted.HeadingDeg, s.Now.HeadingDeg, t.T.HeadingDeg, true) {
		changed = append(changed, "heading")
	}
	if moved(s.emitted.SpeedKt, s.Now.SpeedKt, t.T.SpeedKt, false) {
		changed = append(changed, "speed")
	}
	if moved(s.emitted.AltitudeFt, s.Now.AltitudeFt, t.T.AltitudeFt, false) {
		changed = append(changed, "altitude")
	}
	if len(changed) == 0 && t.T.Refresh > 0 && at.Sub(s.emittedAt) >= t.T.Refresh {
		changed = append(changed, "refresh")
	}
	if len(changed) == 0 {
		return None, s, nil
	}
	t.mark(s)
	return Change, s, changed
}

func (t *Tracker) mark(s *State) {
	s.emitted, s.emittedAt, s.emittedOnce = s.Now, s.Last, true
}

// Expire removes and returns tracks silent for longer than Timeout, sorted by id.
func (t *Tracker) Expire(now time.Time) []*State {
	var out []*State
	for id, s := range t.tracks {
		if now.Sub(s.Last) > t.T.Timeout {
			out = append(out, s)
			delete(t.tracks, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// End removes a track the source itself ended, returning it (or nil).
func (t *Tracker) End(id string) *State {
	s := t.tracks[id]
	delete(t.tracks, id)
	return s
}

func merge(dst *Kinematics, k Kinematics) {
	if k.Lat != nil && k.Lon != nil {
		dst.Lat, dst.Lon = k.Lat, k.Lon
	}
	if k.AltitudeFt != nil {
		dst.AltitudeFt = k.AltitudeFt
	}
	if k.SpeedKt != nil {
		dst.SpeedKt = k.SpeedKt
	}
	if k.HeadingDeg != nil {
		dst.HeadingDeg = k.HeadingDeg
	}
}

func adopt(was **float64, now *float64) {
	if *was == nil && now != nil {
		v := *now
		*was = &v
	}
}

func moved(was, now *float64, limit float64, angle bool) bool {
	if now == nil || limit <= 0 {
		return false
	}
	if was == nil {
		return true
	}
	d := math.Abs(*now - *was)
	if angle && d > 180 {
		d = 360 - d
	}
	return d >= limit
}

// Fields renders kinematics as body fields (lat, lon, altitude_ft, speed_kt, heading_deg).
func (k Kinematics) Fields(into map[string]any) map[string]any {
	if into == nil {
		into = map[string]any{}
	}
	if k.Lat != nil {
		into["lat"], into["lon"] = *k.Lat, *k.Lon
	}
	if k.AltitudeFt != nil {
		into["altitude_ft"] = *k.AltitudeFt
	}
	if k.SpeedKt != nil {
		into["speed_kt"] = *k.SpeedKt
	}
	if k.HeadingDeg != nil {
		into["heading_deg"] = *k.HeadingDeg
	}
	return into
}

// Geo renders the emitter's position as emitter.geo.location.* attributes.
func (k Kinematics) Geo(into map[string]any) {
	if k.Lat != nil {
		into["emitter.geo.location.lat"], into["emitter.geo.location.lon"] = *k.Lat, *k.Lon
	}
	if k.AltitudeFt != nil {
		into["emitter.geo.location.alt_m"] = math.Round(*k.AltitudeFt*0.3048*10) / 10
	}
}

// F returns a pointer to v, for building Kinematics.
func F(v float64) *float64 { return &v }
