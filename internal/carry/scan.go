package carry

import (
	"errors"
	"path"
	"runtime"
	"strings"
)

func validPath(p string) bool {
	return strings.HasPrefix(p, "/") && path.Clean(p) == p && !strings.ContainsAny(p, "\x00$\\")
}

// One observation per distinct path per scan, never shared across hosts.
type observations map[string]Observation

func (cache observations) observe(d Dependency) Observation {
	if d.Kind == "excluded" {
		return Observation{State: "excluded", Type: "unknown"}
	}
	if !validPath(d.Path) {
		return Observation{State: "invalid_path", Type: "unknown"}
	}
	o, ok := cache[d.Path]
	if !ok {
		o = inspectPath(d.Path)
		cache[d.Path] = o
	}
	// Cache the raw stat result. An ordinary bind or file sharing a device
	// path must still see an unsupported special file, in either scan order.
	if d.Kind != "device" {
		return o.regularPath()
	}
	return o
}

func (o Observation) regularPath() Observation {
	if o.isDevice() {
		return Observation{State: "special", Type: "unknown"}
	}
	return o
}

func Source(deps []Dependency) (Snapshot, error) {
	if runtime.GOOS != "linux" {
		return Snapshot{}, errors.New("host scanning requires Linux; offline compare works on other platforms")
	}
	s := Snapshot{Version: Version, Phase: "source", Entries: []Entry{}}
	cache := observations{}
	for _, d := range deps {
		o := cache.observe(d)
		s.Entries = append(s.Entries, Entry{Dependency: d, Expected: expectedType(d, o), Source: o})
	}
	return s, s.Validate()
}

func ParsePathMap(data []byte) (map[string]string, error) {
	invalid := errors.New("invalid path map: expected unique canonical absolute source-to-target path pairs")
	if err := checkJSON(data); err != nil {
		return nil, invalid
	}
	obj, err := object(data)
	if err != nil {
		return nil, invalid
	}
	paths := make(map[string]string, len(obj))
	for source := range obj {
		target, err := text(obj, source, true)
		if err != nil || !validPath(source) || !validPath(target) {
			return nil, invalid
		}
		paths[source] = target
	}
	return paths, nil
}

func Target(source Snapshot) (Snapshot, error) {
	return TargetWithPaths(source, nil)
}

func mappedPath(d Dependency, paths map[string]string) string {
	if mapped, ok := paths[d.Path]; ok {
		return mapped
	}
	return d.Path
}

func TargetWithPaths(source Snapshot, paths map[string]string) (Snapshot, error) {
	if runtime.GOOS != "linux" {
		return Snapshot{}, errors.New("host scanning requires Linux; offline compare works on other platforms")
	}
	if err := ValidatePathMap(source, paths); err != nil {
		return Snapshot{}, err
	}
	target := Snapshot{Version: Version, Phase: "target", Entries: make([]Entry, len(source.Entries))}
	if paths != nil {
		target.Version = MappedVersion
	}
	cache := observations{}
	for i, e := range source.Entries {
		if paths != nil {
			p := mappedPath(e.Dependency, paths)
			e.TargetPath = &p
		}
		o := cache.observe(e.targetDependency())
		e.Target = &o
		target.Entries[i] = e
	}
	return target, target.Validate()
}

func ValidatePathMap(source Snapshot, paths map[string]string) error {
	if err := source.Validate(); err != nil {
		return err
	}
	if source.Phase != "source" {
		return errors.New("target requires a source snapshot")
	}
	if len(paths) == 0 {
		return nil
	}
	assignments := newAssignments()
	for _, e := range source.Entries {
		if e.Dependency.Kind != "excluded" {
			if err := assignments.add(e.Dependency.Path, mappedPath(e.Dependency, paths)); err != nil {
				return err
			}
		}
	}
	for from, to := range paths {
		if _, known := assignments.bySource[from]; !known || !validPath(from) || !validPath(to) {
			return errors.New("path map contains an unknown source or invalid path")
		}
	}
	return nil
}

func SnapshotExitCode(s Snapshot) int {
	checked := 0
	for _, e := range s.Entries {
		if e.Dependency.Kind == "excluded" {
			continue
		}
		checked++
		if !e.SourceOK() || (e.Target != nil && e.targetStatus() != "matched") {
			return 1
		}
	}
	if checked == 0 {
		return 1
	}
	return 0
}
