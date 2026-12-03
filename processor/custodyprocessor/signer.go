// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package custodyprocessor

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"sync"

	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/beaglabs/carnyx/contract"
	"github.com/beaglabs/carnyx/internal/custody"
)

// signer chains records in the order the pipeline hands them over. The chain
// starts again (no custody.prev_sha256) whenever the collector starts.
type signer struct {
	key   ed25519.PrivateKey
	keyID string
	mu    sync.Mutex
	prev  string
}

func newSigner(key ed25519.PrivateKey) *signer {
	return &signer{key: key, keyID: custody.KeyID(key.Public().(ed25519.PublicKey))}
}

func (s *signer) process(_ context.Context, ld plog.Logs) (plog.Logs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rl := range ld.ResourceLogs().All() {
		for _, sl := range rl.ScopeLogs().All() {
			for _, lr := range sl.LogRecords().All() {
				s.sign(lr)
			}
		}
	}
	return ld, nil
}

// sign adds custody.* to one record. A record whose canonical form can't be
// computed (a NaN double, say) is passed on unsigned, without breaking the chain.
func (s *signer) sign(lr plog.LogRecord) {
	a := lr.Attributes()
	for _, k := range []string{"custody.sha256", "custody.prev_sha256", "custody.signature", "custody.key_id"} {
		a.Remove(k)
	}
	sha, err := contract.RecordHash(lr)
	if err != nil {
		return
	}
	a.PutStr("custody.sha256", sha)
	if s.prev != "" {
		a.PutStr("custody.prev_sha256", s.prev)
	}
	a.PutStr("custody.signature", base64.StdEncoding.EncodeToString(ed25519.Sign(s.key, custody.Message(sha, s.prev))))
	a.PutStr("custody.key_id", s.keyID)
	s.prev = sha
}
