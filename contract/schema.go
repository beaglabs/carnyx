// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

package contract

import (
	"encoding/json"
	"slices"
)

// Classifications are the marking.classification values, lowest first.
var Classifications = []string{"U", "CUI", "C", "S", "TS"}

// Schema returns spec/event.schema.json: the canonical record of contract
// v0.2 for every registered domain. An event belongs to exactly one domain.
// TestSchemaFile keeps the file equal to this.
func Schema() ([]byte, error) {
	var domains []any
	for _, d := range Domains {
		domains = append(domains, domainSchema(d))
	}
	attrs := map[string]any{
		"type":  "object",
		"oneOf": domains,
		"properties": map[string]any{
			"emitter.id":               map[string]any{"type": "string", "pattern": "^[a-z0-9_]+:.+$"},
			"emitter.class":            map[string]any{"enum": EmitterClasses},
			"emitter.type":             map[string]any{"type": "string"},
			"emitter.confidence":       map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"track.id":                 map[string]any{"type": "string", "minLength": 1},
			"track.source":             map[string]any{"type": "string"},
			"marking.classification":   map[string]any{"enum": Classifications},
			"marking.controls":         map[string]any{"type": "string"},
			"marking.releasability":    map[string]any{"type": "string"},
			"marking.banner":           map[string]any{"type": "string"},
			"custody.sha256":           map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
			"custody.prev_sha256":      map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
			"custody.signature":        map[string]any{"type": "string"},
			"custody.key_id":           map[string]any{"type": "string"},
			"emitter.geo.location.lat": map[string]any{"type": "number", "minimum": -90, "maximum": 90},
			"emitter.geo.location.lon": map[string]any{"type": "number", "minimum": -180, "maximum": 180},
		},
		"dependentRequired": map[string]any{
			"track.source":      []string{"track.id"},
			"custody.signature": []string{"custody.sha256", "custody.key_id"},
		},
	}
	doc := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$id":                  "https://carnyx.dev/spec/event.schema.json",
		"title":                "Carnyx sensing contract v0.2 canonical log record",
		"type":                 "object",
		"required":             []string{"event_name", "time_unix_nano", "severity_number", "attributes", "body"},
		"additionalProperties": false,
		"properties": map[string]any{
			"event_name":      map[string]any{"type": "string", "pattern": `^[a-z0-9_]+\.[a-z0-9_]+$`},
			"time_unix_nano":  map[string]any{"type": "integer", "minimum": 0},
			"severity_number": map[string]any{"type": "integer", "minimum": 1, "maximum": 24},
			"body":            map[string]any{},
			"attributes":      attrs,
		},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func domainSchema(d string) map[string]any {
	a := func(n string) string { return Attr(d, n) }
	version := map[string]any{"const": Version}
	if d == DefaultDomain {
		version = map[string]any{"enum": []string{"0.1", Version}} // v0.1 rf output stays valid
	}
	kinds := make([]string, 0, len(requiredLocatorField))
	for k := range requiredLocatorField {
		kinds = append(kinds, string(k))
	}
	slices.Sort(kinds)
	var ifs []any
	for _, k := range kinds {
		ifs = append(ifs, map[string]any{
			"if":   map[string]any{"properties": map[string]any{a(LocatorKindName): map[string]any{"const": k}}, "required": []string{a(LocatorKindName)}},
			"then": map[string]any{"required": []string{d + ".locator." + requiredLocatorField[LocatorKind(k)]}},
		})
	}
	return map[string]any{
		"title":    d,
		"required": []string{a(ContractVersion), a(SourceFormat), a(SourceID)},
		"properties": map[string]any{
			a(ContractVersion):     version,
			a(SourceFormat):        map[string]any{"type": "string", "pattern": "^[a-z0-9_]+$"},
			a(SourceFormatVersion): map[string]any{"type": "string"},
			a(SourceID):            map[string]any{"type": "string", "minLength": 1},
			a(ArtifactID):          map[string]any{"type": "string", "minLength": 1},
			a(ArtifactSHA256):      map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
			a(LocatorKindName):     map[string]any{"enum": kinds},
		},
		"dependentRequired": map[string]any{
			a(LocatorKindName): []string{a(ArtifactID)},
			a(ArtifactSHA256):  []string{a(ArtifactID)},
		},
		"allOf": ifs,
	}
}
