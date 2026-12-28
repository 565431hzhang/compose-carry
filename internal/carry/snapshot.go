package carry

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

const Version = 1
const MappedVersion = 2
const MaxInputBytes = 16 << 20

type Observation struct {
	State        string `json:"state"`
	Type         string `json:"type"`
	DeviceNumber string `json:"device_number,omitempty"`
}

func (o Observation) isDevice() bool {
	return o.Type == "char_device" || o.Type == "block_device"
}

func (o Observation) String() string {
	s := o.State + "/" + o.Type
	if o.DeviceNumber != "" {
		s += "(" + o.DeviceNumber + ")"
	}
	return s
}

// A canonical Linux major:minor pair. Use the same validation for offline
// readers on other platforms, regardless of their native dev_t layout.
func validDeviceNumber(number string) bool {
	major, minor, ok := strings.Cut(number, ":")
	if !ok {
		return false
	}
	valid := func(part string, bits int) bool {
		n, err := strconv.ParseUint(part, 10, bits)
		return err == nil && strconv.FormatUint(n, 10) == part
	}
	return valid(major, 12) && valid(minor, 20)
}

type Entry struct {
	Dependency Dependency   `json:"dependency"`
	Expected   string       `json:"expected"`
	Source     Observation  `json:"source"`
	Target     *Observation `json:"target"`
	TargetPath *string      `json:"target_path,omitempty"`
}

// SourceOK reports whether the saved source observation supplies a usable baseline.
// A confirmed absence matters: adding an optional file can change the environment.
func (e Entry) SourceOK() bool {
	if e.Expected == "absent" {
		return e.Dependency.Kind == "optional_env_file" && e.Source.State == "missing"
	}
	return e.Source.State == "observed" && e.Source.Type == e.Expected
}

func (e Entry) targetDependency() Dependency {
	d := e.Dependency
	if e.TargetPath != nil {
		d.Path = *e.TargetPath
	}
	return d
}

type Snapshot struct {
	Version int     `json:"version"`
	Phase   string  `json:"phase"`
	Entries []Entry `json:"entries"`
}

func expectedType(d Dependency, o Observation) string {
	switch d.Kind {
	case "named_bind", "build_context":
		return "directory"
	case "config", "secret", "dockerfile", "env_file", "label_file", "optional_env_file":
		if d.Kind == "optional_env_file" && o.State == "missing" {
			return "absent"
		}
		return "file"
	case "device":
		if o.State == "observed" && o.isDevice() {
			return o.Type
		}
		return "device"
	case "bind", "watch":
		if o.State == "observed" {
			return o.Type
		}
	}
	return "unknown"
}

func validObservation(o Observation, d Dependency) bool {
	if o.isDevice() {
		return d.Kind == "device" && validPath(d.Path) && o.State == "observed" && validDeviceNumber(o.DeviceNumber)
	}
	if o.DeviceNumber != "" {
		return false
	}
	if d.Kind == "excluded" {
		return o == (Observation{State: "excluded", Type: "unknown"})
	}
	if !validPath(d.Path) {
		return o == (Observation{State: "invalid_path", Type: "unknown"})
	}
	switch o.State {
	case "observed":
		return o.Type == "file" || o.Type == "directory"
	case "missing", "permission_denied", "symlink", "special", "not_directory", "io_error":
		return o.Type == "unknown"
	}
	return false
}

// A scan observes each path once. All references must agree on its ordinary
// projection; device declarations must agree on the full metadata as well.
type evidenceSet struct {
	paths, devices observations
}

func (seen *evidenceSet) add(d Dependency, o Observation) bool {
	if d.Kind == "excluded" {
		return true
	}
	if seen.paths == nil {
		seen.paths = observations{}
	}
	regular := o.regularPath()
	if prior, ok := seen.paths[d.Path]; ok && prior != regular {
		return false
	}
	seen.paths[d.Path] = regular
	if d.Kind == "device" {
		if seen.devices == nil {
			seen.devices = observations{}
		}
		if prior, ok := seen.devices[d.Path]; ok && prior != o {
			return false
		}
		seen.devices[d.Path] = o
	}
	return true
}

func (s Snapshot) Validate() error {
	invalid := errors.New("invalid snapshot structure or state")
	if (s.Version != Version && s.Version != MappedVersion) || (s.Phase != "source" && s.Phase != "target") || s.Entries == nil {
		return invalid
	}
	if s.Version == MappedVersion && s.Phase != "target" {
		return invalid
	}
	seen := map[string]bool{}
	var sources, targets evidenceSet
	var assignments pathAssignments
	if s.Version == MappedVersion {
		assignments = newAssignments()
	}
	for _, e := range s.Entries {
		d := e.Dependency
		if d.Service == "" || d.Reference == "" || seen[d.ID] || d != dependency(d.Service, d.Kind, d.Reference, d.Path) {
			return invalid
		}
		seen[d.ID] = true
		switch d.Kind {
		case "named_bind", "build_context", "dockerfile", "device", "watch":
			if !validPath(d.Path) {
				return invalid
			}
		case "bind", "config", "secret", "env_file", "optional_env_file", "label_file":
			if d.Path == "" {
				return invalid
			}
		case "excluded":
			if d.Path != "" {
				return invalid
			}
		default:
			return invalid
		}
		if !validObservation(e.Source, d) || e.Expected != expectedType(d, e.Source) || !sources.add(d, e.Source) {
			return invalid
		}
		if s.Version == Version && e.TargetPath != nil {
			return invalid
		}
		if s.Version == MappedVersion {
			if e.TargetPath == nil {
				return invalid
			}
			if d.Kind == "excluded" {
				if *e.TargetPath != "" {
					return invalid
				}
			} else if assignments.add(d.Path, *e.TargetPath) != nil {
				return invalid
			}
			if *e.TargetPath != d.Path && (!validPath(d.Path) || !validPath(*e.TargetPath)) {
				return invalid
			}
		}
		if s.Phase == "source" && e.Target != nil {
			return invalid
		}
		if s.Phase == "target" {
			dest := e.targetDependency()
			if e.Target == nil || !validObservation(*e.Target, dest) || !targets.add(dest, *e.Target) {
				return invalid
			}
		}
	}
	return nil
}

func ReadInput(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("input must be an accessible regular file")
	}
	f, err := openInput(path)
	if err != nil {
		return nil, errors.New("cannot open input file")
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("input must be a regular file")
	}
	return ReadLimited(f)
}

// ReadLimited applies the same byte limit to opened files and explicit stdin.
func ReadLimited(in io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(in, MaxInputBytes+1))
	if err != nil {
		return nil, errors.New("cannot read input")
	}
	if len(data) > MaxInputBytes {
		return nil, errors.New("input exceeds 16 MiB limit")
	}
	return data, nil
}

func DecodeSnapshot(data []byte) (Snapshot, error) {
	var s Snapshot
	if checkJSON(data) != nil || !snapshotKeys(data) {
		return s, errors.New("invalid snapshot JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, errors.New("invalid snapshot JSON")
	}
	if err := s.Validate(); err != nil {
		return s, err
	}
	sort.Slice(s.Entries, func(i, j int) bool { return s.Entries[i].Dependency.ID < s.Entries[j].Dependency.ID })
	return s, nil
}

func exactKeys(raw json.RawMessage, keys ...string) (map[string]json.RawMessage, bool) {
	obj, err := object(raw)
	if err != nil || len(obj) != len(keys) {
		return nil, false
	}
	for _, key := range keys {
		if _, ok := obj[key]; !ok {
			return nil, false
		}
	}
	return obj, true
}

func observationKeys(raw json.RawMessage) bool {
	obj, err := object(raw)
	if err != nil || obj["state"] == nil || obj["type"] == nil {
		return false
	}
	if len(obj) == 2 {
		return true
	}
	// Empty strings and null cannot stand in for an omitted optional field.
	_, err = text(obj, "device_number", true)
	return len(obj) == 3 && err == nil
}

func snapshotKeys(data []byte) bool {
	root, ok := exactKeys(data, "version", "phase", "entries")
	if !ok {
		return false
	}
	var entries []json.RawMessage
	if json.Unmarshal(root["entries"], &entries) != nil || entries == nil {
		return false
	}
	var version int
	if json.Unmarshal(root["version"], &version) != nil || (version != Version && version != MappedVersion) {
		return false
	}
	keys := []string{"dependency", "expected", "source", "target"}
	if version == MappedVersion {
		keys = append(keys, "target_path")
	}
	for _, raw := range entries {
		e, ok := exactKeys(raw, keys...)
		if !ok {
			return false
		}
		dep, ok := exactKeys(e["dependency"], "id", "service", "kind", "reference", "path")
		if !ok || bytes.Equal(bytes.TrimSpace(dep["path"]), []byte("null")) {
			return false
		}
		if !observationKeys(e["source"]) {
			return false
		}
		if !bytes.Equal(bytes.TrimSpace(e["target"]), []byte("null")) {
			if !observationKeys(e["target"]) {
				return false
			}
		}
	}
	return true
}

func WriteSnapshot(path string, s Snapshot) error {
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return errors.New("cannot encode snapshot")
	}
	if len(data)+1 > MaxInputBytes {
		return errors.New("snapshot exceeds 16 MiB limit")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create output (existing files are never overwritten)")
	}
	_, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("cannot write snapshot; output may be incomplete")
	}
	return nil
}
