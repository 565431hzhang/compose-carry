package carry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"
)

type Dependency struct {
	ID        string `json:"id"`
	Service   string `json:"service"`
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Path      string `json:"path"`
}

func dependency(service, kind, reference, path string) Dependency {
	d := Dependency{Service: service, Kind: kind, Reference: reference, Path: path}
	identity, _ := json.Marshal([]string{service, kind, reference, path})
	sum := sha256.Sum256(identity)
	d.ID = hex.EncodeToString(sum[:])
	return d
}

// Reject duplicate keys instead of accepting the last value of an ambiguous input.
func checkJSON(data []byte) error {
	// encoding/json would otherwise replace invalid bytes in paths and names.
	if !utf8.Valid(data) {
		return errors.New("JSON must be UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 128 {
			return errors.New("JSON nesting exceeds limit")
		}
		token, err := dec.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			keys := map[string]bool{}
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || keys[name] {
					return errors.New("duplicate or invalid JSON key")
				}
				keys[name] = true
				if err := value(depth + 1); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := value(depth + 1); err != nil {
					return err
				}
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		_, err = dec.Token()
		return err
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func object(data json.RawMessage) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, errors.New("expected object")
	}
	return obj, nil
}

func text(obj map[string]json.RawMessage, key string, required bool) (string, error) {
	raw, exists := obj[key]
	if !exists {
		if required {
			return "", errors.New("missing field")
		}
		return "", nil
	}
	var s string
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &s) != nil || (required && s == "") {
		return "", errors.New("invalid string field")
	}
	return s, nil
}

func array(obj map[string]json.RawMessage, key string) ([]json.RawMessage, error) {
	raw, exists := obj[key]
	if !exists {
		return nil, nil
	}
	return rawArray(raw)
}

func rawArray(raw json.RawMessage) ([]json.RawMessage, error) {
	var a []json.RawMessage
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &a) != nil {
		return nil, errors.New("invalid array")
	}
	return a, nil
}

var errNamedBindDevice = errors.New("local named bind requires a canonical absolute Linux path in driver_opts.device; check the rendered Compose JSON")

// Only the local driver's bind syntax makes device a host path. Other drivers
// may store remote endpoints or credentials in their options.
func namedBindDevice(raw json.RawMessage) (string, error) {
	if raw == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	def, err := object(raw)
	if err != nil {
		return "", err
	}
	external, err := isExternal(def)
	if err != nil || external {
		return "", err
	}
	driver, err := text(def, "driver", false)
	if err != nil || (driver != "" && driver != "local") || def["driver_opts"] == nil {
		return "", err
	}
	opts, err := object(def["driver_opts"])
	if err != nil {
		return "", err
	}
	fs, err := text(opts, "type", false)
	if err != nil || fs != "none" {
		return "", err
	}
	flags, err := text(opts, "o", false)
	if err != nil {
		return "", err
	}
	for flag := range strings.SplitSeq(flags, ",") {
		if flag == "bind" || flag == "rbind" {
			device, err := text(opts, "device", true)
			if err != nil || !validPath(device) {
				return "", errNamedBindDevice
			}
			return device, nil
		}
	}
	return "", nil
}

// Compose versions differ in whether required env files render as strings
// or objects. Never infer a file from expanded environment or label values.
func serviceFile(field string, raw json.RawMessage) (kind, path string, err error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", "", errors.New("empty file declaration")
	}
	if raw[0] == '"' {
		if json.Unmarshal(raw, &path) != nil || path == "" {
			return "", "", errors.New("invalid file path")
		}
		return field, path, nil
	}
	if field != "env_file" {
		return "", "", errors.New("expected label file path")
	}
	obj, err := object(raw)
	if err != nil {
		return "", "", err
	}
	kind = field
	for key, value := range obj {
		switch key {
		case "path":
			path, err = text(obj, key, true)
		case "format":
			// Parsing the file (including raw format) is Compose's job.
			_, err = text(obj, key, true)
		case "required":
			switch string(bytes.TrimSpace(value)) {
			case "true":
			case "false":
				kind = "optional_env_file"
			default:
				return "", "", errors.New("expected boolean required")
			}
		default:
			return "", "", errors.New("unknown env_file attribute")
		}
		if err != nil {
			return "", "", err
		}
	}
	if path == "" {
		return "", "", errors.New("missing env_file path")
	}
	return kind, path, nil
}

// Build and development inputs are independent of normal runtime checks.
type ComposeOptions struct {
	IncludeBuild bool
	IncludeWatch bool
}

func ParseCompose(data []byte) ([]Dependency, error) {
	return ComposeOptions{}.ParseCompose(data)
}

func (opts ComposeOptions) ParseCompose(data []byte) ([]Dependency, error) {
	deps, err := opts.parseCompose(data)
	// Only these fixed diagnostics may cross the boundary from rendered
	// input. Never echo values or raw decoder errors.
	switch err {
	case errBuildInput, errNamedBindDevice, errDevice, errWatch:
		return nil, err
	}
	if err != nil {
		return nil, errors.New("invalid Compose JSON; use docker compose config --no-env-resolution --format json and check service dependency definitions")
	}
	return deps, nil
}

func (opts ComposeOptions) parseCompose(data []byte) ([]Dependency, error) {
	if err := checkJSON(data); err != nil {
		return nil, err
	}
	root, err := object(data)
	if err != nil {
		return nil, err
	}
	services, err := object(root["services"])
	if err != nil {
		return nil, err
	}
	deps := []Dependency{}
	definitionsByKind := map[string]map[string]json.RawMessage{}
	lookup := func(field, key string) (json.RawMessage, error) {
		definitions := definitionsByKind[field]
		if definitions == nil {
			var err error
			definitions, err = object(root[field])
			if err != nil {
				return nil, err
			}
			definitionsByKind[field] = definitions
		}
		return definitions[key], nil
	}
	devices := map[string]string{}
	volumeDevice := func(key string) (string, error) {
		if key == "" || root["volumes"] == nil {
			return "", nil
		}
		if device, cached := devices[key]; cached {
			return device, nil
		}
		raw, err := lookup("volumes", key)
		if err != nil {
			return "", err
		}
		device, err := namedBindDevice(raw)
		if err != nil {
			return "", err
		}
		devices[key] = device
		return device, nil
	}
	for service, raw := range services {
		if service == "" {
			return nil, errors.New("empty service")
		}
		svc, err := object(raw)
		if err != nil {
			return nil, err
		}
		for _, field := range []string{"env_file", "label_file"} {
			raw, ok := svc[field]
			if !ok {
				continue
			}
			files := []json.RawMessage{raw}
			if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
				files, err = array(svc, field)
				if err != nil {
					return nil, err
				}
			}
			for i, file := range files {
				kind, path, err := serviceFile(field, file)
				if err != nil {
					return nil, err
				}
				deps = append(deps, dependency(service, kind, fmt.Sprintf("%s[%d]", field, i), path))
			}
		}
		mappings, err := array(svc, "devices")
		if err != nil {
			return nil, errDevice
		}
		for i, raw := range mappings {
			d, err := deviceDependency(service, i, raw)
			if err != nil {
				return nil, err
			}
			deps = append(deps, d)
		}
		if raw, ok := svc["develop"]; ok && opts.IncludeWatch {
			paths, err := watchPaths(service, raw)
			if err != nil {
				return nil, err
			}
			deps = append(deps, paths...)
		}
		mounts, err := array(svc, "volumes")
		if err != nil {
			return nil, err
		}
		for i, raw := range mounts {
			mount, err := object(raw)
			if err != nil {
				return nil, err
			}
			kind, err := text(mount, "type", true)
			if err != nil {
				return nil, err
			}
			target, err := text(mount, "target", true)
			if err != nil {
				return nil, err
			}
			reference := fmt.Sprintf("volumes[%d]:%s", i, target)
			var source string
			switch kind {
			case "bind":
				source, err = text(mount, "source", true)
				if err != nil {
					return nil, err
				}
			case "volume":
				key, err := text(mount, "source", false)
				if err != nil {
					return nil, err
				}
				device, err := volumeDevice(key)
				if err != nil {
					return nil, err
				}
				if device != "" {
					kind, source = "named_bind", device
					reference += " (volume:" + key + ")"
				}
			}
			if source == "" {
				kind = "excluded"
			}
			deps = append(deps, dependency(service, kind, reference, source))
		}
		// Build secrets reference the same top-level definitions as runtime
		// secrets but have independent references and identities.
		type refsGroup struct {
			field, ref string
			raw        json.RawMessage
		}
		groups := []refsGroup{{"configs", "configs", svc["configs"]}, {"secrets", "secrets", svc["secrets"]}}
		if raw, ok := svc["build"]; ok && opts.IncludeBuild {
			paths, secrets, err := buildPaths(service, raw)
			if err != nil {
				return nil, err
			}
			deps = append(deps, paths...)
			groups = append(groups, refsGroup{"secrets", "build.secrets", secrets})
		}
		for _, group := range groups {
			if group.raw == nil {
				continue
			}
			field := group.field
			refs, err := rawArray(group.raw)
			if err != nil {
				return nil, err
			}
			for i, raw := range refs {
				var name string
				if err := json.Unmarshal(raw, &name); err != nil {
					ref, err := object(raw)
					if err != nil {
						return nil, err
					}
					name, err = text(ref, "source", true)
					if err != nil {
						return nil, err
					}
				}
				if name == "" {
					return nil, errors.New("empty reference")
				}
				definition, err := lookup(field, name)
				if err != nil {
					return nil, err
				}
				def, err := object(definition)
				if err != nil {
					return nil, err
				}
				reference := fmt.Sprintf("%s[%d]:%s", group.ref, i, name)
				path, err := text(def, "file", false)
				if err != nil {
					return nil, err
				}
				excluded, err := isExternal(def)
				if err != nil {
					return nil, err
				}
				for _, key := range []string{"environment", "content", "driver", "template_driver"} {
					if _, ok := def[key]; ok {
						excluded = true
					}
				}
				if excluded {
					deps = append(deps, dependency(service, "excluded", reference, ""))
					continue
				}
				if path == "" {
					return nil, errors.New("missing dependency file")
				}
				kind := "config"
				if field == "secrets" {
					kind = "secret"
				}
				deps = append(deps, dependency(service, kind, reference, path))
			}
		}
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].ID < deps[j].ID })
	return deps, nil
}
