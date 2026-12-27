package carry

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ResourceScope = "Only service-referenced external volumes/networks in the selected Docker context; existence, not contents, drivers, connectivity, host paths, or application readiness."

type ResourceReference struct {
	Service string `json:"service"`
	Key     string `json:"key"`
}

type Resource struct {
	Kind       string              `json:"kind"`
	Name       string              `json:"name"`
	References []ResourceReference `json:"references"`
}

type QueryError string

const (
	QueryCommandNotFound QueryError = "command_not_found"
	QueryTimeout         QueryError = "timeout"
	QueryOutputLimit     QueryError = "output_limit"
	QueryCommandFailed   QueryError = "command_failed"
	QueryCanceled        QueryError = "query_canceled"
	QueryIOError         QueryError = "io_error"
)

func (QueryError) Error() string { return "Docker query unavailable" }

func queryReason(err error) string {
	var failure QueryError
	if errors.As(err, &failure) {
		switch failure {
		case QueryCommandNotFound, QueryTimeout, QueryOutputLimit, QueryCommandFailed, QueryCanceled, QueryIOError:
			return string(failure)
		}
	}
	return "query_failed"
}

func resourceHint(reason string) string {
	switch reason {
	case "command_not_found":
		return "Install Docker CLI and ensure it is available on PATH."
	case "timeout":
		return "Check the selected Docker context and daemon connectivity; retry when the daemon responds."
	case "output_limit":
		return "The Docker inventory exceeds 16 MiB; inspect it locally or use a context with a smaller inventory."
	case "command_failed":
		return "Check the selected context, daemon access and credentials with Docker CLI locally; raw diagnostics are not included."
	case "query_canceled":
		return "The query was canceled; retry when ready."
	case "io_error":
		return "Check Docker CLI executable permissions and local process or pipe failures."
	case "query_failed":
		return "Check the selected Docker context with Docker CLI locally; the query could not be verified."
	case "invalid_inventory":
		return "Check Docker CLI compatibility and projected list output locally; the inventory could not be parsed."
	case "ambiguous_reference":
		return "Use an unambiguous full network ID or resource name and regenerate the Compose JSON."
	case "unresolved_name":
		return "Render Compose variables and inspect the resource name before retrying."
	case "not_found":
		return "Verify the resource name and selected Docker context; resource contents and readiness are not checked."
	default:
		return ""
	}
}

type ResourceResult struct {
	Resource
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	Hint        string `json:"hint,omitempty"`
	CheckedName string `json:"checked_name"`
}

type ResourceSummary struct {
	Present    int `json:"present"`
	Missing    int `json:"missing"`
	Unverified int `json:"unverified"`
}

type ResourceReport struct {
	Scope         string           `json:"scope"`
	DockerContext string           `json:"docker_context"`
	Summary       ResourceSummary  `json:"summary"`
	ExitCode      int              `json:"exit_code"`
	Results       []ResourceResult `json:"results"`
}

func ParseResources(data []byte) ([]Resource, error) {
	resources, err := parseResources(data)
	if err != nil {
		return nil, errors.New("invalid external resource references; use docker compose config --no-env-resolution --format json with boolean external definitions")
	}
	return resources, nil
}

func isExternal(def map[string]json.RawMessage) (bool, error) {
	var external bool
	if flag, exists := def["external"]; exists {
		if bytes.Equal(bytes.TrimSpace(flag), []byte("null")) || json.Unmarshal(flag, &external) != nil {
			return false, errors.New("invalid external flag")
		}
	}
	return external, nil
}

// An empty name means the definition is managed by Compose, not external.
func externalResourceName(raw json.RawMessage, key string) (string, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	def, err := object(raw)
	if err != nil {
		return "", err
	}
	external, err := isExternal(def)
	if err != nil || !external {
		return "", err
	}
	if _, exists := def["name"]; exists {
		return text(def, "name", true)
	}
	return key, nil
}

func parseResources(data []byte) ([]Resource, error) {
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
	found := map[[2]string]*Resource{}
	definitionsByKind := map[string]map[string]json.RawMessage{}
	resolvedNames := map[[2]string]string{}
	add := func(service, kind, key string, implicit bool) error {
		definitions, exists := root[kind+"s"]
		if !exists && implicit {
			return nil
		}
		defs := definitionsByKind[kind]
		if defs == nil {
			var err error
			defs, err = object(definitions)
			if err != nil {
				return err
			}
			definitionsByKind[kind] = defs
		}
		raw, exists := defs[key]
		if !exists {
			if implicit {
				return nil
			}
			return errors.New("unknown resource reference")
		}
		ref := [2]string{kind, key}
		name, cached := resolvedNames[ref]
		if !cached {
			var err error
			name, err = externalResourceName(raw, key)
			if err != nil {
				return err
			}
			resolvedNames[ref] = name
		}
		if name == "" {
			return nil
		}
		id := [2]string{kind, name}
		resource := found[id]
		if resource == nil {
			resource = &Resource{Kind: kind, Name: name}
			found[id] = resource
		}
		resource.References = append(resource.References, ResourceReference{Service: service, Key: key})
		return nil
	}
	for service, raw := range services {
		if service == "" {
			return nil, errors.New("empty service")
		}
		svc, err := object(raw)
		if err != nil {
			return nil, err
		}
		mounts, err := array(svc, "volumes")
		if err != nil {
			return nil, err
		}
		for _, raw := range mounts {
			mount, err := object(raw)
			if err != nil {
				return nil, err
			}
			kind, err := text(mount, "type", true)
			if err != nil {
				return nil, err
			}
			if kind != "volume" {
				continue
			}
			key, err := text(mount, "source", false)
			if err != nil {
				return nil, err
			}
			if key != "" {
				if err := add(service, "volume", key, false); err != nil {
					return nil, err
				}
			}
		}
		mode, err := text(svc, "network_mode", false)
		if err != nil {
			return nil, err
		}
		keys := []string{}
		if raw, exists := svc["networks"]; exists && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			raw = bytes.TrimSpace(raw)
			if len(raw) > 0 && raw[0] == '[' {
				if json.Unmarshal(raw, &keys) != nil {
					return nil, errors.New("invalid network references")
				}
			} else {
				networks, err := object(raw)
				if err != nil {
					return nil, err
				}
				for key, value := range networks {
					if !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
						if _, err := object(value); err != nil {
							return nil, err
						}
					}
					keys = append(keys, key)
				}
			}
		}
		if mode != "" {
			if len(keys) > 0 {
				return nil, errors.New("networks and network mode conflict")
			}
			continue
		}
		implicit := len(keys) == 0
		if implicit {
			keys = []string{"default"}
		}
		for _, key := range keys {
			if key == "" {
				return nil, errors.New("empty network reference")
			}
			if err := add(service, "network", key, implicit); err != nil {
				return nil, err
			}
		}
	}
	resources := make([]Resource, 0, len(found))
	for _, r := range found {
		sort.Slice(r.References, func(i, j int) bool {
			a, b := r.References[i], r.References[j]
			if a.Service != b.Service {
				return a.Service < b.Service
			}
			return a.Key < b.Key
		})
		r.References = slices.Compact(r.References)
		resources = append(resources, *r)
	}
	sort.Slice(resources, func(i, j int) bool {
		if resources[i].Kind != resources[j].Kind {
			return resources[i].Kind < resources[j].Kind
		}
		return resources[i].Name < resources[j].Name
	})
	return resources, nil
}

type networkEntry struct{ id, name string }

type resourceInventory struct {
	names    map[string]int
	networks []networkEntry // sorted by ID so all matches for a prefix are adjacent
}

func parseInventory(kind string, data []byte) (resourceInventory, error) {
	invalid := errors.New("invalid inventory")
	if len(data) > MaxInputBytes || !utf8.Valid(data) {
		return resourceInventory{}, invalid
	}
	inv := resourceInventory{names: make(map[string]int)}
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		// Each projection is one string or a pair of strings. Unmarshal checks
		// the full line, and neither shape admits objects with duplicate keys.
		if kind == "volume" {
			var name string
			if json.Unmarshal(line, &name) != nil || name == "" {
				return resourceInventory{}, invalid
			}
			inv.names[name]++
		} else {
			var pair []string
			if json.Unmarshal(line, &pair) != nil || len(pair) != 2 || pair[1] == "" || pair[0] == "" || strings.Trim(pair[0], "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
				return resourceInventory{}, invalid
			}
			inv.names[pair[1]]++
			inv.networks = append(inv.networks, networkEntry{id: pair[0], name: pair[1]})
		}
	}
	slices.SortFunc(inv.networks, func(a, b networkEntry) int { return strings.Compare(a.id, b.id) })
	for i := 1; i < len(inv.networks); i++ {
		if inv.networks[i-1].id == inv.networks[i].id {
			return resourceInventory{}, invalid
		}
	}
	return inv, nil
}

// Count distinct candidates only until the reference is known to be ambiguous.
func (inv resourceInventory) matches(name string) int {
	count := inv.names[name]
	if len(inv.networks) == 0 || count > 1 {
		return count
	}
	start := sort.Search(len(inv.networks), func(i int) bool { return inv.networks[i].id >= name })
	for _, network := range inv.networks[start:] {
		if count > 1 || !strings.HasPrefix(network.id, name) {
			break
		}
		if network.name != name { // already counted exact names above
			count++
		}
	}
	return count
}

// UnresolvedName reports whether a resource name must be resolved before querying Docker.
func UnresolvedName(name string) bool {
	return name == "" || strings.Contains(name, "$") || strings.IndexFunc(name, unicode.IsControl) >= 0
}

func CheckResources(resources []Resource, dockerContext string, query func(string) ([]byte, error)) ResourceReport {
	return checkResources(resources, dockerContext, nil, query)
}

func CheckResourcesWithMap(resources []Resource, dockerContext string, mapping ResourceMap, query func(string) ([]byte, error)) (ResourceReport, error) {
	if err := mapping.Validate(resources); err != nil {
		return ResourceReport{}, err
	}
	return checkResources(resources, dockerContext, mapping, query), nil
}

func checkResources(resources []Resource, dockerContext string, mapping ResourceMap, query func(string) ([]byte, error)) ResourceReport {
	report := ResourceReport{Scope: ResourceScope, DockerContext: dockerContext, Results: make([]ResourceResult, 0, len(resources))}
	inventories := map[string]resourceInventory{}
	reasons := map[string]string{}
	for _, kind := range []string{"volume", "network"} {
		needed := false
		for _, r := range resources {
			if r.Kind == kind && !UnresolvedName(r.Name) {
				needed = true
			}
		}
		if !needed {
			continue
		}
		data, err := query(kind)
		if err != nil {
			reasons[kind] = queryReason(err)
			continue
		}
		inventory, err := parseInventory(kind, data)
		if err != nil {
			reasons[kind] = "invalid_inventory"
			continue
		}
		inventories[kind] = inventory
	}
	for _, r := range resources {
		result := ResourceResult{Resource: r, CheckedName: mapping.checkedName(r), Status: "unverified", Reason: reasons[r.Kind]}
		switch {
		case r.Kind != "volume" && r.Kind != "network":
			result.Reason = "unsupported_kind"
		case UnresolvedName(r.Name):
			result.Reason = "unresolved_name"
		case result.Reason != "":
		default:
			switch inventories[r.Kind].matches(result.CheckedName) {
			case 0:
				result.Status = "missing"
				result.Reason = "not_found"
			case 1:
				result.Status = "present"
				result.Reason = "found"
			default:
				result.Reason = "ambiguous_reference"
			}
		}
		result.Hint = resourceHint(result.Reason)
		switch result.Status {
		case "present":
			report.Summary.Present++
		case "missing":
			report.Summary.Missing++
		default:
			report.Summary.Unverified++
		}
		report.Results = append(report.Results, result)
	}
	if len(resources) == 0 || report.Summary.Missing > 0 || report.Summary.Unverified > 0 {
		report.ExitCode = 1
	}
	return report
}
