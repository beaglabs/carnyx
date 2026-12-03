// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package bwf reads the header of WAV and Broadcast Wave (EBU Tech 3285)
// files: the fmt chunk, the bext chunk's origination time and time
// reference, and iXML's location, without reading the samples.
package bwf

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Header is what Carnyx reports about a recording.
type Header struct {
	Format        uint16 // 1 PCM, 3 IEEE float, 0xFFFE extensible
	Channels      uint16
	SampleRate    uint32
	BitsPerSample uint16
	BlockAlign    uint16
	DataOffset    int64
	DataBytes     int64
	RIFFBytes     int64 // the file size the RIFF header declares

	HasBext       bool
	Description   string
	Originator    string
	OriginatorRef string
	Origination   time.Time // date + time reference (or time) of the first sample, UTC unless the recorder says otherwise
	TimeReference uint64    // samples since midnight
	CodingHistory string

	LocationName string
	Lat, Lon     *float64
}

// Samples is the number of sample frames in the data chunk.
func (h Header) Samples() int64 {
	if h.BlockAlign == 0 {
		return 0
	}
	return h.DataBytes / int64(h.BlockAlign)
}

// Complete reports whether a file of size bytes holds everything its RIFF
// header declares (a recorder still writing usually has not patched it).
func (h Header) Complete(size int64) bool { return h.RIFFBytes > 0 && size >= h.RIFFBytes && h.DataBytes > 0 }

// FormatName names the sample format.
func (h Header) FormatName() string {
	switch h.Format {
	case 1:
		return "pcm"
	case 3:
		return "ieee_float"
	case 0xFFFE:
		return "extensible"
	}
	return fmt.Sprintf("format_%d", h.Format)
}

// Read parses the chunks before and around the data chunk. r must be seekable.
func Read(r io.ReadSeeker) (Header, error) {
	var h Header
	head := make([]byte, 12)
	if _, err := io.ReadFull(r, head); err != nil {
		return h, fmt.Errorf("bwf: %w", err)
	}
	if string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		if string(head[:4]) == "RF64" {
			return h, errors.New("bwf: RF64 is not supported")
		}
		return h, errors.New("bwf: not a RIFF/WAVE file")
	}
	h.RIFFBytes = int64(binary.LittleEndian.Uint32(head[4:])) + 8
	off := int64(12)
	var haveFmt bool
	for {
		ch := make([]byte, 8)
		if _, err := io.ReadFull(r, ch); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return h, err
		}
		id, n := string(ch[:4]), int64(binary.LittleEndian.Uint32(ch[4:]))
		off += 8
		switch id {
		case "fmt ", "bext", "iXML":
			if n > 1<<20 {
				return h, fmt.Errorf("bwf: %q chunk of %d bytes", id, n)
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(r, b); err != nil {
				return h, fmt.Errorf("bwf: %s chunk: %w", id, err)
			}
			switch id {
			case "fmt ":
				if n < 16 {
					return h, errors.New("bwf: short fmt chunk")
				}
				h.Format, h.Channels = binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:])
				h.SampleRate = binary.LittleEndian.Uint32(b[4:])
				h.BlockAlign, h.BitsPerSample = binary.LittleEndian.Uint16(b[12:]), binary.LittleEndian.Uint16(b[14:])
				haveFmt = true
			case "bext":
				h.bext(b)
			case "iXML":
				h.ixml(b)
			}
		case "data":
			h.DataOffset, h.DataBytes = off, n
			if _, err := r.Seek(n, io.SeekCurrent); err != nil {
				return h, err
			}
		default:
			if _, err := r.Seek(n, io.SeekCurrent); err != nil {
				return h, err
			}
		}
		off += n
		if n%2 == 1 { // chunks are word aligned
			if _, err := r.Seek(1, io.SeekCurrent); err != nil {
				return h, err
			}
			off++
		}
	}
	if !haveFmt {
		return h, errors.New("bwf: no fmt chunk")
	}
	if h.SampleRate > 0 && h.HasBext && !h.Origination.IsZero() && h.TimeReference > 0 {
		day := h.Origination.Truncate(24 * time.Hour)
		h.Origination = day.Add(time.Duration(float64(h.TimeReference) / float64(h.SampleRate) * float64(time.Second)))
	}
	return h, nil
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func (h *Header) bext(b []byte) {
	if len(b) < 348 {
		return
	}
	h.HasBext = true
	h.Description = cstr(b[0:256])
	h.Originator = cstr(b[256:288])
	h.OriginatorRef = cstr(b[288:320])
	date, clock := cstr(b[320:330]), cstr(b[330:338])
	// EBU allows any of - _ : space . as separators.
	norm := strings.NewReplacer("_", "-", ":", "-", " ", "-", ".", "-").Replace(date) + " " + strings.NewReplacer("-", ":", "_", ":", " ", ":", ".", ":").Replace(clock)
	if t, err := time.Parse("2006-01-02 15:04:05", norm); err == nil {
		h.Origination = t
	}
	h.TimeReference = uint64(binary.LittleEndian.Uint32(b[338:])) | uint64(binary.LittleEndian.Uint32(b[342:]))<<32
	if len(b) > 602 {
		h.CodingHistory = cstr(b[602:])
	}
}

// ixml reads LOCATION_NAME and, when a recorder writes one, LOCATION_GPS as
// "lat,lon".
func (h *Header) ixml(b []byte) {
	var doc struct {
		Location struct {
			Name string `xml:"LOCATION_NAME"`
			GPS  string `xml:"LOCATION_GPS"`
		} `xml:"LOCATION"`
	}
	if err := xml.Unmarshal(bytes.TrimRight(b, "\x00"), &doc); err != nil {
		return
	}
	h.LocationName = strings.TrimSpace(doc.Location.Name)
	if parts := strings.Split(doc.Location.GPS, ","); len(parts) == 2 {
		lat, e1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lon, e2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if e1 == nil && e2 == nil && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
			h.Lat, h.Lon = &lat, &lon
		}
	}
}

// Write builds a 16-bit PCM Broadcast Wave file (for simulators and tests).
func Write(rate uint32, channels uint16, samples [][]int16, origin time.Time, description, locationName string, lat, lon float64) []byte {
	le := binary.LittleEndian
	chunk := func(id string, b []byte) []byte {
		out := append([]byte(id), le.AppendUint32(nil, uint32(len(b)))...)
		out = append(out, b...)
		if len(b)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	fmtc := le.AppendUint16(nil, 1)
	fmtc = le.AppendUint16(fmtc, channels)
	fmtc = le.AppendUint32(fmtc, rate)
	fmtc = le.AppendUint32(fmtc, rate*uint32(channels)*2)
	fmtc = le.AppendUint16(fmtc, channels*2)
	fmtc = le.AppendUint16(fmtc, 16)
	bext := make([]byte, 602)
	copy(bext, description)
	copy(bext[256:], "Carnyx simulator")
	day := origin.UTC().Truncate(24 * time.Hour)
	copy(bext[320:], origin.UTC().Format("2006-01-02"))
	copy(bext[330:], origin.UTC().Format("15:04:05"))
	ref := uint64(origin.UTC().Sub(day).Seconds() * float64(rate))
	le.PutUint32(bext[338:], uint32(ref))
	le.PutUint32(bext[342:], uint32(ref>>32))
	le.PutUint16(bext[346:], 1)
	ixml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><BWFXML><LOCATION><LOCATION_NAME>%s</LOCATION_NAME><LOCATION_GPS>%.6f,%.6f</LOCATION_GPS></LOCATION></BWFXML>`, locationName, lat, lon)
	var data []byte
	for _, frame := range samples {
		for _, s := range frame {
			data = le.AppendUint16(data, uint16(s))
		}
	}
	body := []byte("WAVE")
	body = append(body, chunk("fmt ", fmtc)...)
	body = append(body, chunk("bext", bext)...)
	body = append(body, chunk("iXML", []byte(ixml))...)
	body = append(body, chunk("data", data)...)
	return append(append([]byte("RIFF"), le.AppendUint32(nil, uint32(len(body)))...), body...)
}
