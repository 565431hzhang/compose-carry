package carry

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestServiceFiles(t *testing.T) {
	data := []byte(`{"services":{
		"web":{"env_file":["/srv/base.env",{"path":"/srv/local.env","required":false,"format":"raw"},
			{"path":"/srv/base.env"},{"path":"/srv/app env","required":true}],
			"label_file":["/srv/common.labels","/srv/web.labels"],
			"environment":{"TOKEN":"private-value"},"labels":{"role":"private-label"}},
		"worker":{"env_file":"/srv/base.env","label_file":"/srv/common.labels"},
		"other":{"environment":{"env_file":"/private-inline"},"labels":{"label_file":"/private-inline"}}
	},"include":[{"env_file":"/private-project"}]}`)
	want := []Dependency{
		dependency("web", "env_file", "env_file[0]", "/srv/base.env"),
		dependency("web", "optional_env_file", "env_file[1]", "/srv/local.env"),
		dependency("web", "env_file", "env_file[2]", "/srv/base.env"),
		dependency("web", "env_file", "env_file[3]", "/srv/app env"),
		dependency("web", "label_file", "label_file[0]", "/srv/common.labels"),
		dependency("web", "label_file", "label_file[1]", "/srv/web.labels"),
		dependency("worker", "env_file", "env_file[0]", "/srv/base.env"),
		dependency("worker", "label_file", "label_file[0]", "/srv/common.labels"),
	}
	deps, err := ParseCompose(data)
	if err != nil || len(deps) != len(want) {
		t.Fatalf("got %d service file references, want %d: %v", len(deps), len(want), err)
	}
	for _, d := range want {
		if !slices.Contains(deps, d) {
			t.Fatal("lost service, index, requirement or path", d)
		}
	}
	again, err := ParseCompose(data)
	if err != nil || !slices.Equal(deps, again) {
		t.Fatal("unstable service file identity")
	}
	if rs, err := ParseResources(data); err != nil || len(rs) != 0 {
		t.Fatal("service files are not Docker resources", err, rs)
	}
}

func TestInvalidServiceFiles(t *testing.T) {
	for _, field := range []string{
		`"env_file":null`, `"env_file":""`, `"env_file":{"path":"/private"}`,
		`"env_file":[null]`, `"env_file":[""]`, `"env_file":[{}]`, `"env_file":[{"path":42}]`,
		`"env_file":[{"path":""}]`, `"env_file":[{"path":null}]`, `"env_file":[{"path":"/private","path":"/other"}]`,
		`"env_file":[{"path":"/private","required":"false"}]`, `"env_file":[{"path":"/private","required":null}]`,
		`"env_file":[{"path":"/private","required":0}]`, `"env_file":[{"path":"/private","format":false}]`,
		`"env_file":[{"path":"/private","Required":false}]`, `"label_file":[{"path":"/private"}]`,
		`"label_file":null`, `"label_file":["/valid",null]`, `"label_file":[42]`, `"label_file":""`,
	} {
		data := []byte(`{"services":{"private-service":{` + field + `}}}`)
		if deps, err := ParseCompose(data); err == nil || deps != nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid service file accepted or leaked: %s: %v", field, err)
		}
	}
}

func TestServiceFileComparison(t *testing.T) {
	file, dir := Observation{State: "observed", Type: "file"}, Observation{State: "observed", Type: "directory"}
	missing, denied := Observation{State: "missing", Type: "unknown"}, Observation{State: "permission_denied", Type: "unknown"}
	link := Observation{State: "symlink", Type: "unknown"}
	for _, tc := range []struct {
		kind             string
		source, target   Observation
		expected, status string
	}{
		{"env_file", file, file, "file", "matched"},
		{"env_file", missing, missing, "file", "source_unverified"},
		{"env_file", dir, dir, "file", "source_unverified"},
		{"env_file", file, dir, "file", "type_mismatch"},
		{"label_file", file, missing, "file", "target_missing"},
		{"label_file", link, file, "file", "source_unverified"},
		{"optional_env_file", dir, dir, "file", "source_unverified"},
		{"optional_env_file", denied, missing, "file", "source_unverified"},
		{"optional_env_file", file, file, "file", "matched"},
		{"optional_env_file", file, missing, "file", "target_missing"},
		{"optional_env_file", missing, missing, "absent", "matched"},
		{"optional_env_file", missing, file, "absent", "target_unexpected"},
		{"optional_env_file", missing, dir, "absent", "target_unexpected"},
		{"optional_env_file", missing, link, "absent", "target_unverified"},
		{"optional_env_file", missing, denied, "absent", "target_unverified"},
		{"optional_env_file", missing, Observation{State: "not_directory", Type: "unknown"}, "absent", "type_mismatch"},
	} {
		d := dependency("app", tc.kind, strings.TrimPrefix(tc.kind, "optional_")+"[0]", "/srv/input")
		e := Entry{Dependency: d, Expected: tc.expected, Source: tc.source}
		src := Snapshot{Version: Version, Phase: "source", Entries: []Entry{e}}
		mapped := "/new/input"
		e.Target, e.TargetPath = &tc.target, &mapped
		dst := Snapshot{Version: MappedVersion, Phase: "target", Entries: []Entry{e}}
		raw, _ := json.Marshal(dst)
		decoded, err := DecodeSnapshot(raw)
		if err != nil {
			t.Fatal(tc, err)
		}
		r, err := Compare(src, decoded)
		if err != nil || len(r.Results) != 1 || r.Results[0].Status != tc.status || r.Results[0].TargetPath != mapped || r.Checked != 1 {
			t.Fatal(tc, r, err)
		}
		combined := CombineReports(r, ResourceReport{}, false, true)
		if (SnapshotExitCode(src) == 1) != (tc.status == "source_unverified") || SnapshotExitCode(dst) != r.ExitCode || combined.ExitCode != r.ExitCode ||
			(r.ExitCode == 0) != (tc.status == "matched") || len(combined.Paths.Results) != r.ExitCode {
			t.Fatal(tc, r, combined)
		}
		counts, _ := json.Marshal(r.Summary)
		var fields map[string]int
		if json.Unmarshal(counts, &fields) != nil || fields[tc.status] != 1 {
			t.Fatal(tc, fields)
		}
		src.Entries[0].Expected = "absent"
		if tc.expected == "absent" {
			src.Entries[0].Expected = "file"
		}
		if src.Validate() == nil {
			t.Fatal("accepted forged service file expectation", tc)
		}
	}
}
