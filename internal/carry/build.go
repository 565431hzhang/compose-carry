package carry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Build inputs matter only when rebuilding. They are not runtime requirements.
type ComposeOptions struct{ IncludeBuild bool }

var errBuildInput = errors.New("invalid build input: use rendered absolute Linux contexts and a local Dockerfile or dockerfile_inline")

// Keep remote locations, inline definitions, build arguments and context names
// out of the bundle. A rendered local context must be an absolute directory.
func buildPaths(service string, raw json.RawMessage) ([]Dependency, json.RawMessage, error) {
	var build map[string]json.RawMessage
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
		build = map[string]json.RawMessage{"context": raw}
	} else {
		var err error
		build, err = object(raw)
		if err != nil {
			return nil, nil, errBuildInput
		}
	}
	deps := []Dependency{}
	addContext := func(ref, p string) error {
		switch {
		case validPath(p):
			deps = append(deps, dependency(service, "build_context", ref, p))
		case !strings.HasPrefix(p, "/") && (strings.Contains(p, "://") || strings.HasPrefix(p, "service:") || (strings.Contains(p, "@") && strings.Contains(p, ":"))):
			deps = append(deps, dependency(service, "excluded", ref, ""))
		default:
			return errBuildInput
		}
		return nil
	}
	context, err := text(build, "context", true)
	if err != nil || addContext("build.context", context) != nil {
		return nil, nil, errBuildInput
	}
	_, inline := build["dockerfile_inline"]
	_, explicit := build["dockerfile"]
	if inline {
		if _, err := text(build, "dockerfile_inline", true); err != nil || explicit {
			return nil, nil, errBuildInput
		}
	} else if validPath(context) {
		file := "Dockerfile"
		if explicit {
			file, err = text(build, "dockerfile", true)
			if err != nil || strings.Contains(file, "://") || strings.HasSuffix(file, "/") || strings.ContainsAny(file, "\x00$\\") {
				return nil, nil, errBuildInput
			}
		}
		if !path.IsAbs(file) {
			file = path.Join(context, file)
		}
		if !validPath(file) {
			return nil, nil, errBuildInput
		}
		deps = append(deps, dependency(service, "dockerfile", "build.dockerfile", file))
	}
	if extra, ok := build["additional_contexts"]; ok {
		// Compose renders a map. Accept NAME=VALUE lists too, without using
		// user-supplied context names as public reference labels.
		contexts := map[string]string{}
		if bytes.HasPrefix(bytes.TrimSpace(extra), []byte("[")) {
			var entries []string
			if json.Unmarshal(extra, &entries) != nil {
				return nil, nil, errBuildInput
			}
			for _, entry := range entries {
				key, value, ok := strings.Cut(entry, "=")
				if _, exists := contexts[key]; !ok || exists {
					return nil, nil, errBuildInput
				}
				contexts[key] = value
			}
		} else if json.Unmarshal(extra, &contexts) != nil || contexts == nil {
			return nil, nil, errBuildInput
		}
		names := make([]string, 0, len(contexts))
		for name := range contexts {
			names = append(names, name)
		}
		sort.Strings(names)
		for i, name := range names {
			if name == "" || addContext(fmt.Sprintf("build.additional_contexts[%d]", i), contexts[name]) != nil {
				return nil, nil, errBuildInput
			}
		}
	}
	return deps, build["secrets"], nil
}
