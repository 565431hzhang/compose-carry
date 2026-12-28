package carry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var errDevice = errors.New("invalid service devices: use canonical absolute Linux host paths or CDI selectors in rendered Compose JSON")
var errWatch = errors.New("invalid develop.watch: each rule needs a rendered canonical absolute Linux path")

// CDI selectors name runtime-provided devices, not files. Keep neither the
// selector nor a container path in the inventory, even when target == source.
var cdiSelector = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9_.-]*[a-zA-Z0-9])?/[a-zA-Z0-9]([a-zA-Z0-9_.-]*[a-zA-Z0-9])?=[a-zA-Z0-9_][a-zA-Z0-9_.:-]*$`)

func deviceDependency(service string, index int, raw json.RawMessage) (Dependency, error) {
	var source, target, permissions string
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
		// Legacy renderers may retain HOST[:CONTAINER[:PERMISSIONS]].
		// A CDI selector may itself contain a colon; never split it as a path.
		if json.Unmarshal(raw, &source) != nil {
			return Dependency{}, errDevice
		}
		if strings.HasPrefix(source, "/") {
			var rest string
			source, rest, _ = strings.Cut(source, ":")
			target, permissions, _ = strings.Cut(rest, ":")
		}
	} else {
		obj, err := object(raw)
		if err != nil {
			return Dependency{}, errDevice
		}
		for key := range obj {
			switch key {
			case "source":
				source, err = text(obj, key, true)
			case "target":
				target, err = text(obj, key, true)
			case "permissions":
				permissions, err = text(obj, key, true)
			default:
				return Dependency{}, errDevice
			}
			if err != nil {
				return Dependency{}, errDevice
			}
		}
	}
	ref := fmt.Sprintf("devices[%d]", index)
	if cdiSelector.MatchString(source) {
		return dependency(service, "excluded", ref+" (CDI)", ""), nil
	}
	if !validPath(source) || (target != "" && !strings.HasPrefix(target, "/")) || strings.Trim(permissions, "rwm") != "" {
		return Dependency{}, errDevice
	}
	return dependency(service, "device", ref, source), nil
}

func watchPaths(service string, raw json.RawMessage) ([]Dependency, error) {
	develop, err := object(raw)
	if err != nil {
		return nil, errWatch
	}
	rules, err := array(develop, "watch")
	if err != nil {
		return nil, errWatch
	}
	deps := make([]Dependency, 0, len(rules))
	for i, rule := range rules {
		obj, err := object(rule)
		if err != nil {
			return nil, errWatch
		}
		p, err := text(obj, "path", true)
		if err != nil || !validPath(p) {
			return nil, errWatch
		}
		deps = append(deps, dependency(service, "watch", fmt.Sprintf("develop.watch[%d]", i), p))
	}
	return deps, nil
}
