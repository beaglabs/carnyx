// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

package sigmfreceiver

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension/xextension/storage"
)

// stateStore persists seen sets keyed by metadata path. A nil client means
// in-memory only.
type stateStore struct{ client storage.Client }

func openStore(ctx context.Context, host component.Host, id *component.ID, self component.ID) (stateStore, error) {
	if id == nil {
		return stateStore{}, nil
	}
	ext, ok := host.GetExtensions()[*id]
	if !ok {
		return stateStore{}, fmt.Errorf("storage extension %s not found", id)
	}
	se, ok := ext.(storage.Extension)
	if !ok {
		return stateStore{}, fmt.Errorf("extension %s is not a storage extension", id)
	}
	c, err := se.GetClient(ctx, component.KindReceiver, self, "")
	if err != nil {
		return stateStore{}, err
	}
	return stateStore{client: c}, nil
}

func (s stateStore) load(ctx context.Context, path string) (seenSet, error) {
	if s.client == nil {
		return nil, nil
	}
	b, err := s.client.Get(ctx, path)
	if err != nil || b == nil {
		return nil, err
	}
	var keys []string
	if err := json.Unmarshal(b, &keys); err != nil {
		return nil, err
	}
	out := seenSet{}
	for _, k := range keys {
		out[k] = struct{}{}
	}
	return out, nil
}

func (s stateStore) save(ctx context.Context, path string, seen seenSet) error {
	if s.client == nil {
		return nil
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, path, b)
}

func (s stateStore) forget(ctx context.Context, path string) error {
	if s.client == nil {
		return nil
	}
	return s.client.Delete(ctx, path)
}

func (s stateStore) close(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	return s.client.Close(ctx)
}
