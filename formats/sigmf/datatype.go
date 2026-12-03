// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmf

import (
	"fmt"
	"regexp"
)

// Datatype is a parsed core:datatype.
type Datatype struct {
	Complex           bool
	BytesPerComponent int
}

var datatypeRE = regexp.MustCompile(`^([cr])(f32|f64|i32|i16|u32|u16|i8|u8)(_le|_be)?$`)

var componentBytes = map[string]int{"f32": 4, "f64": 8, "i32": 4, "u32": 4, "i16": 2, "u16": 2, "i8": 1, "u8": 1}

// ParseDatatype parses strings such as "cf32_le", "ri8" or "cu16_be".
// Multi-byte types require an endianness suffix.
func ParseDatatype(s string) (Datatype, error) {
	m := datatypeRE.FindStringSubmatch(s)
	if m == nil {
		return Datatype{}, fmt.Errorf("sigmf: unknown datatype %q", s)
	}
	n := componentBytes[m[2]]
	if n > 1 && m[3] == "" {
		return Datatype{}, fmt.Errorf("sigmf: datatype %q needs _le or _be", s)
	}
	return Datatype{Complex: m[1] == "c", BytesPerComponent: n}, nil
}

// BytesPerSample is the size of one sample across all channels.
func (d Datatype) BytesPerSample(channels int) int {
	n := d.BytesPerComponent * channels
	if d.Complex {
		n *= 2
	}
	return n
}
