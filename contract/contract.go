// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package contract implements the Carnyx rf.* adapter contract: it turns
// format-neutral Event values into OTLP logs.
package contract

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

// Version is the contract version every event carries.
const Version = "0.1"

// Attribute names defined by the contract.
const (
	AttrContractVersion     = "rf.contract.version"
	AttrSourceFormat        = "rf.source.format"
	AttrSourceFormatVersion = "rf.source.format_version"
	AttrSourceID            = "rf.source.id"
	AttrArtifactID          = "rf.artifact.id"
	AttrLocatorKind         = "rf.locator.kind"
	LocatorPrefix           = "rf.locator."
	ResAdapterName          = "rf.adapter.name"
	ResAdapterVersion       = "rf.adapter.version"
)

// Event is one source event, before it becomes an OTLP log record.
type Event struct {
	// Name is "<format>.<event>", e.g. "vita49.context_change".
	Name          string
	Format        string
	FormatVersion string
	SourceID      string
	// SourceTime is the time the source assigns to the event; zero leaves
	// the record's Timestamp unset.
	SourceTime   time.Time
	ObservedTime time.Time
	// Severity defaults to INFO when zero.
	Severity   plog.SeverityNumber
	Body       map[string]any
	ArtifactID string
	Locator    *Locator
}

// Validate reports whether e satisfies the contract.
func (e Event) Validate() error {
	var errs []error
	if e.Name == "" {
		errs = append(errs, errors.New("event name is required"))
	}
	if e.Format == "" {
		errs = append(errs, errors.New("source format is required"))
	}
	if e.SourceID == "" {
		errs = append(errs, errors.New("source id is required"))
	}
	if e.Name != "" && e.Format != "" && !strings.HasPrefix(e.Name, e.Format+".") {
		errs = append(errs, fmt.Errorf("event name %q must start with %q", e.Name, e.Format+"."))
	}
	if e.Locator != nil {
		if e.ArtifactID == "" {
			errs = append(errs, errors.New("a locator requires an artifact id"))
		}
		req, ok := requiredLocatorField[e.Locator.Kind]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("unknown locator kind %q", e.Locator.Kind))
		default:
			if _, has := e.Locator.Fields[req]; !has {
				errs = append(errs, fmt.Errorf("locator kind %q requires field %q", e.Locator.Kind, req))
			}
		}
	}
	return errors.Join(errs...)
}

// NewLogs builds one ResourceLogs for the adapter with one ScopeLogs holding
// a record per event, in order. If any event is invalid it returns an empty
// plog.Logs and the error.
func NewLogs(adapterName, adapterVersion, scopeName string, events []Event) (plog.Logs, error) {
	for i, e := range events {
		if err := e.Validate(); err != nil {
			return plog.NewLogs(), fmt.Errorf("event %d (%s): %w", i, e.Name, err)
		}
	}
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr(ResAdapterName, adapterName)
	rl.Resource().Attributes().PutStr(ResAdapterVersion, adapterVersion)
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().SetName(scopeName)
	sl.Scope().SetVersion(adapterVersion)
	for _, e := range events {
		if err := appendRecord(sl.LogRecords().AppendEmpty(), e); err != nil {
			return plog.NewLogs(), fmt.Errorf("event %s: %w", e.Name, err)
		}
	}
	return ld, nil
}

func appendRecord(lr plog.LogRecord, e Event) error {
	lr.SetEventName(e.Name)
	if !e.SourceTime.IsZero() {
		lr.SetTimestamp(pcommon.NewTimestampFromTime(e.SourceTime))
	}
	lr.SetObservedTimestamp(pcommon.NewTimestampFromTime(e.ObservedTime))
	sev := e.Severity
	if sev == plog.SeverityNumberUnspecified {
		sev = plog.SeverityNumberInfo
	}
	lr.SetSeverityNumber(sev)
	lr.SetSeverityText(severityText(sev))

	a := lr.Attributes()
	a.PutStr(AttrContractVersion, Version)
	a.PutStr(AttrSourceFormat, e.Format)
	if e.FormatVersion != "" {
		a.PutStr(AttrSourceFormatVersion, e.FormatVersion)
	}
	a.PutStr(AttrSourceID, e.SourceID)
	if e.ArtifactID != "" {
		a.PutStr(AttrArtifactID, e.ArtifactID)
	}
	if e.Locator != nil {
		a.PutStr(AttrLocatorKind, string(e.Locator.Kind))
		for k, v := range e.Locator.Fields {
			if err := a.PutEmpty(LocatorPrefix + k).FromRaw(v); err != nil {
				return fmt.Errorf("locator field %s: %w", k, err)
			}
		}
	}
	if err := lr.Body().SetEmptyMap().FromRaw(e.Body); err != nil {
		return fmt.Errorf("body: %w", err)
	}
	return nil
}

func severityText(s plog.SeverityNumber) string {
	switch {
	case s >= plog.SeverityNumberFatal:
		return "FATAL"
	case s >= plog.SeverityNumberError:
		return "ERROR"
	case s >= plog.SeverityNumberWarn:
		return "WARN"
	case s >= plog.SeverityNumberInfo:
		return "INFO"
	case s >= plog.SeverityNumberDebug:
		return "DEBUG"
	default:
		return "TRACE"
	}
}
