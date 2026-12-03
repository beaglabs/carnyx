// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package vita49

import "testing"

func FuzzDecode(f *testing.F) {
	f.Add(handVector)
	f.Add(append(append([]byte{}, handVector...), handVector...))
	f.Add([]byte{0x40, 0, 0, 1})
	f.Add(contextHandVector)
	f.Fuzz(func(t *testing.T, b []byte) {
		pkts, _ := Split(b)
		for _, p := range pkts {
			if dp, err := Decode(p); err == nil && dp.Header.Type == IFContext {
				_, _ = DecodeContext(dp)
			}
		}
		_, _ = Decode(b)
	})
}
