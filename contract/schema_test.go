// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package contract_test

import (
	"flag"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/beaglabs/carnyx/contract"
)

var updateSchema = flag.Bool("update-schema", false, "rewrite spec/event.schema.json")

// spec/event.schema.json is generated from the contract package.
func TestSchemaFile(t *testing.T) {
	want, err := contract.Schema()
	require.NoError(t, err)
	if *updateSchema {
		require.NoError(t, os.WriteFile("../spec/event.schema.json", want, 0o644))
		return
	}
	got, err := os.ReadFile("../spec/event.schema.json")
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), "run: go test ./contract -run TestSchemaFile -update-schema")
}
