// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package feed

import "bytes"

// Line is one newline-terminated line, without its line ending.
type Line struct {
	Text []byte
	// Offset is the line's byte offset in its file, or -1 for sockets.
	Offset int64
	// Len is the line's length in the file including its line ending.
	Len int64
}

// Lines splits chunks from many sources into lines, keeping each source's
// partial last line until the rest arrives.
type Lines struct {
	partial map[string][]byte
	start   map[string]int64
	// Max bounds a partial line; longer ones are dropped.
	Max int
}

// NewLines returns a splitter that drops lines longer than max bytes.
func NewLines(max int) *Lines {
	return &Lines{partial: map[string][]byte{}, start: map[string]int64{}, Max: max}
}

// Add splits c, returning its complete lines. A datagram is a set of whole lines.
func (l *Lines) Add(c Chunk) []Line {
	if c.Reset {
		delete(l.partial, c.From)
	}
	buf := c.B
	off := c.Offset
	if p, ok := l.partial[c.From]; ok {
		buf = append(p, c.B...)
		off = l.start[c.From]
		delete(l.partial, c.From)
	}
	var out []Line
	for len(buf) > 0 {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			if c.Datagram {
				i = len(buf) - 1
			} else {
				if len(buf) <= l.Max {
					l.partial[c.From] = append([]byte(nil), buf...)
					l.start[c.From] = off
				}
				break
			}
		}
		text := bytes.TrimRight(buf[:i+1], "\r\n")
		if len(text) > 0 {
			ln := Line{Text: text, Offset: off, Len: int64(i + 1)}
			if off < 0 {
				ln.Offset = -1
			}
			out = append(out, ln)
		}
		buf = buf[i+1:]
		if off >= 0 {
			off += int64(i + 1)
		}
	}
	return out
}
