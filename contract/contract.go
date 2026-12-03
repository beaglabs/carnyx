// Copyright The Carnyx Authors
// SPDX-License-Identifier: MIT

// Package contract implements the Carnyx sensing contract: it turns
// format-neutral Event values from any sensing domain (rf, gnss, cyber, ais,
// adsb, acoustic, radar, …) into OTLP logs.
package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

// Version is the contract version every event carries.
const Version = "0.2"

// Domains are the sensing domains registered by the contract (spec/registry.md).
var Domains = []string{"rf", "gnss", "cyber", "ais", "adsb", "acoustic", "radar", "eoir", "bus", "ot", "seismic", "metoc", "cbrn"}

// DefaultDomain is the domain of an Event that names none: v0.1 events were all rf.
const DefaultDomain = "rf"

// Attribute names of the rf domain, kept for v0.1 callers. Other domains use
// Attr(domain, …).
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

// Reserved names, each under "<domain>.".
const (
	ContractVersion     = "contract.version"
	SourceFormat        = "source.format"
	SourceFormatVersion = "source.format_version"
	SourceID            = "source.id"
	ArtifactID          = "artifact.id"
	ArtifactSHA256      = "artifact.sha256"
	LocatorKindName     = "locator.kind"
	AdapterName         = "adapter.name"
	AdapterVersion      = "adapter.version"
)

// Attr returns "<domain>.<name>".
func Attr(domain, name string) string { return domain + "." + name }

// EmitterClasses is the closed list of emitter.class values.
var EmitterClasses = []string{"vessel", "aircraft", "uas", "vehicle", "person", "host", "radar", "comms", "navigation", "weather", "unknown"}

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9_]+$`)
	reservedRe = regexp.MustCompile(`^[a-z0-9_]+\.(contract|source|artifact|locator|adapter)\.`)
	sha256Re   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Event is one source event, before it becomes an OTLP log record.
type Event struct {
	// Domain is the sensing domain, e.g. "gnss". Empty means "rf".
	Domain string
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
	// ArtifactSHA256 is the hex SHA-256 of the artifact, set on the event
	// that closes it.
	ArtifactSHA256 string
	Locator        *Locator
	// Attributes are the cross-cutting record attributes: emitter.*,
	// track.*, <domain>.emitter.*, and OpenTelemetry names such as
	// source.address or network.transport. Reserved names may not be set here.
	Attributes map[string]any
	// Resource holds resource attributes describing the sensor, such as
	// geo.location.lat/lon. Consecutive events with equal Resource share one
	// ResourceLogs.
	Resource map[string]any
}

// EventDomain returns the event's domain, defaulting to rf.
func (e Event) EventDomain() string {
	if e.Domain == "" {
		return DefaultDomain
	}
	return e.Domain
}

// Validate reports whether e satisfies the contract.
func (e Event) Validate() error {
	var errs []error
	d := e.EventDomain()
	if !slices.Contains(Domains, d) {
		errs = append(errs, fmt.Errorf("unknown domain %q", d))
	}
	if e.Name == "" {
		errs = append(errs, errors.New("event name is required"))
	}
	if e.Format == "" {
		errs = append(errs, errors.New("source format is required"))
	} else if !nameRe.MatchString(e.Format) {
		errs = append(errs, fmt.Errorf("source format %q must match [a-z0-9_]+", e.Format))
	}
	if e.SourceID == "" {
		errs = append(errs, errors.New("source id is required"))
	}
	if e.Name != "" && e.Format != "" && !strings.HasPrefix(e.Name, e.Format+".") {
		errs = append(errs, fmt.Errorf("event name %q must start with %q", e.Name, e.Format+"."))
	}
	if e.ArtifactSHA256 != "" {
		if e.ArtifactID == "" {
			errs = append(errs, errors.New("an artifact hash requires an artifact id"))
		}
		if !sha256Re.MatchString(e.ArtifactSHA256) {
			errs = append(errs, fmt.Errorf("artifact hash %q is not 64 lowercase hex digits", e.ArtifactSHA256))
		}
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
	errs = append(errs, validateAttributes(d, e.Attributes)...)
	return errors.Join(errs...)
}

func validateAttributes(domain string, attrs map[string]any) []error {
	var errs []error
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := attrs[k]
		switch {
		case reservedRe.MatchString(k):
			errs = append(errs, fmt.Errorf("attribute %q is reserved by the contract", k))
		case strings.HasPrefix(k, "custody."):
			errs = append(errs, fmt.Errorf("attribute %q is set only by the custody processor", k))
		}
		if head, _, ok := strings.Cut(k, "."); ok && head != domain && slices.Contains(Domains, head) {
			errs = append(errs, fmt.Errorf("attribute %q belongs to domain %q, not %q", k, head, domain))
		}
		switch k {
		case "emitter.class":
			if s, _ := v.(string); !slices.Contains(EmitterClasses, s) {
				errs = append(errs, fmt.Errorf("emitter.class %v is not one of %s", v, strings.Join(EmitterClasses, ", ")))
			}
		case "emitter.confidence":
			if f, ok := v.(float64); !ok || f < 0 || f > 1 {
				errs = append(errs, fmt.Errorf("emitter.confidence %v must be a double from 0 to 1", v))
			}
		case "track.source":
			if _, ok := attrs["track.id"]; !ok {
				errs = append(errs, errors.New("track.source requires track.id"))
			}
		}
	}
	return errs
}

// Adapter identifies the receiver producing events.
type Adapter struct {
	Name, Version, Scope string
}

// NewLogs builds the logs for events from one adapter. Kept for v0.1
// callers; equivalent to Build.
func NewLogs(adapterName, adapterVersion, scopeName string, events []Event) (plog.Logs, error) {
	return Build(Adapter{Name: adapterName, Version: adapterVersion, Scope: scopeName}, events)
}

// Build turns events into OTLP logs, in order. Consecutive events of the same
// domain and Resource share a ResourceLogs carrying <domain>.adapter.* and the
// Resource attributes. If any event is invalid it returns an empty plog.Logs
// and the error.
func Build(a Adapter, events []Event) (plog.Logs, error) {
	for i, e := range events {
		if err := e.Validate(); err != nil {
			return plog.NewLogs(), fmt.Errorf("event %d (%s): %w", i, e.Name, err)
		}
	}
	ld := plog.NewLogs()
	var sl plog.ScopeLogs
	lastKey := "\x00"
	for _, e := range events {
		key, err := groupKey(e)
		if err != nil {
			return plog.NewLogs(), fmt.Errorf("event %s: resource: %w", e.Name, err)
		}
		if key != lastKey {
			rl := ld.ResourceLogs().AppendEmpty()
			res := rl.Resource().Attributes()
			if err := res.FromRaw(cloneMap(e.Resource)); err != nil {
				return plog.NewLogs(), fmt.Errorf("event %s: resource: %w", e.Name, err)
			}
			res.PutStr(Attr(e.EventDomain(), AdapterName), a.Name)
			res.PutStr(Attr(e.EventDomain(), AdapterVersion), a.Version)
			sl = rl.ScopeLogs().AppendEmpty()
			sl.Scope().SetName(a.Scope)
			sl.Scope().SetVersion(a.Version)
			lastKey = key
		}
		if err := appendRecord(sl.LogRecords().AppendEmpty(), e); err != nil {
			return plog.NewLogs(), fmt.Errorf("event %s: %w", e.Name, err)
		}
	}
	return ld, nil
}

func groupKey(e Event) (string, error) {
	b, err := json.Marshal(e.Resource)
	return e.EventDomain() + "|" + string(b), err
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func appendRecord(lr plog.LogRecord, e Event) error {
	d := e.EventDomain()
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
	for k, v := range e.Attributes {
		if err := a.PutEmpty(k).FromRaw(v); err != nil {
			return fmt.Errorf("attribute %s: %w", k, err)
		}
	}
	a.PutStr(Attr(d, ContractVersion), Version)
	a.PutStr(Attr(d, SourceFormat), e.Format)
	if e.FormatVersion != "" {
		a.PutStr(Attr(d, SourceFormatVersion), e.FormatVersion)
	}
	a.PutStr(Attr(d, SourceID), e.SourceID)
	if e.ArtifactID != "" {
		a.PutStr(Attr(d, ArtifactID), e.ArtifactID)
	}
	if e.ArtifactSHA256 != "" {
		a.PutStr(Attr(d, ArtifactSHA256), e.ArtifactSHA256)
	}
	if e.Locator != nil {
		a.PutStr(Attr(d, LocatorKindName), string(e.Locator.Kind))
		for k, v := range e.Locator.Fields {
			if err := a.PutEmpty(d + ".locator." + k).FromRaw(v); err != nil {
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
