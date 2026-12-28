package carry

import (
	"errors"
	"strings"
)

// A destination must not silently stand in for two independent source paths.
// Multiple services can share a path, but must agree on its destination.
type pathAssignments struct{ bySource, byTarget map[string]string }

func newAssignments() pathAssignments {
	return pathAssignments{map[string]string{}, map[string]string{}}
}

func (a pathAssignments) add(from, to string) error {
	if known, ok := a.bySource[from]; ok && known != to {
		return errors.New("conflicting destinations for one source path")
	}
	if known, ok := a.byTarget[to]; ok && known != from {
		return errors.New("path map collision: different source paths share a destination; check unmapped paths too")
	}
	a.bySource[from], a.byTarget[to] = to, from
	return nil
}

// ExpandMoves returns a normal exact path map for all three consumers. Match
// component boundaries, on the original path only. Explicit file maps win.
func ExpandMoves(source Snapshot, exact map[string]string, moves []string) (map[string]string, error) {
	if len(moves) == 0 {
		return exact, nil
	}
	rules := map[string]string{}
	used := map[string]bool{}
	for _, move := range moves {
		from, to, ok := strings.Cut(move, "=")
		if !ok || !validPath(from) || !validPath(to) || rules[from] != "" {
			return nil, errors.New("--move requires unique absolute Linux paths: --move /old=/new")
		}
		rules[from] = to
	}
	paths := make(map[string]string, len(exact))
	for from, to := range exact {
		paths[from] = to
	}
	for _, entry := range source.Entries {
		p := entry.Dependency.Path
		if entry.Dependency.Kind == "excluded" || !validPath(p) {
			continue
		}
		best := ""
		for from := range rules {
			if p == from || from == "/" || strings.HasPrefix(p, from+"/") {
				used[from] = true
				if len(from) > len(best) {
					best = from
				}
			}
		}
		if best == "" {
			continue
		}
		if _, override := paths[p]; override {
			continue
		}
		suffix := strings.TrimPrefix(strings.TrimPrefix(p, best), "/")
		target := rules[best]
		if suffix != "" {
			target = strings.TrimSuffix(target, "/") + "/" + suffix
		}
		paths[p] = target
	}
	if len(used) != len(rules) {
		return nil, errors.New("--move did not match any source path for at least one prefix; review inspect without mappings")
	}
	if err := ValidatePathMap(source, paths); err != nil {
		return nil, err
	}
	return paths, nil
}
