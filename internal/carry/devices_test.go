package carry

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestServiceDevices(t *testing.T) {
	data := []byte(`{"services":{"app":{
		"devices":[{"source":"/dev/null","target":"/private-container","permissions":"rw"},
			"/dev/zero:/private-target:rwm", "/dev/null", "vendor.example/gpu=private-id",
			{"source":"vendor.example/gpu=private-name","target":"vendor.example/gpu=private-name"}],
		"deploy":{"resources":{"reservations":{"devices":[{"driver":"private-driver"}]}}}},
		"other":{"devices":[{"source":"/dev/null"}]}}}`)
	want := []Dependency{
		dependency("app", "device", "devices[0]", "/dev/null"),
		dependency("app", "device", "devices[1]", "/dev/zero"),
		dependency("app", "device", "devices[2]", "/dev/null"),
		dependency("app", "excluded", "devices[3] (CDI)", ""),
		dependency("app", "excluded", "devices[4] (CDI)", ""),
		dependency("other", "device", "devices[0]", "/dev/null"),
	}
	deps, err := ParseCompose(data)
	if err != nil || len(deps) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(deps), len(want), err)
	}
	for _, d := range want {
		if !slices.Contains(deps, d) {
			t.Errorf("lost device identity: %+v", d)
		}
	}
	encoded, err := json.Marshal(deps)
	if err != nil || strings.Contains(string(encoded), "private-") {
		t.Fatal("retained container or CDI details", err)
	}
	if rs, err := ParseResources(data); err != nil || len(rs) != 0 {
		t.Fatal("devices are not Docker inventory queries", err, rs)
	}
}

func TestDeviceEvidence(t *testing.T) {
	d := dependency("app", "device", "devices[0]", "/dev/null")
	char := Observation{State: "observed", Type: "char_device", DeviceNumber: "1:3"}
	block := Observation{State: "observed", Type: "block_device", DeviceNumber: "8:0"}
	other := Observation{State: "observed", Type: "char_device", DeviceNumber: "1:5"}
	file := Observation{State: "observed", Type: "file"}
	dir := Observation{State: "observed", Type: "directory"}
	missing := Observation{State: "missing", Type: "unknown"}
	for _, tc := range []struct {
		src, dst Observation
		status   string
	}{
		{char, char, "matched"}, {block, block, "matched"}, {char, other, "device_mismatch"},
		{char, block, "type_mismatch"}, {char, file, "type_mismatch"}, {block, dir, "type_mismatch"},
		{file, file, "source_unverified"}, {dir, dir, "source_unverified"}, {missing, char, "source_unverified"},
		{char, missing, "target_missing"}, {char, Observation{State: "symlink", Type: "unknown"}, "target_unverified"},
	} {
		e := Entry{Dependency: d, Source: tc.src, Expected: expectedType(d, tc.src)}
		s := Snapshot{Version: Version, Phase: "source", Entries: []Entry{e}}
		mapped := "/dev/remapped"
		e.TargetPath, e.Target = &mapped, &tc.dst
		raw, _ := json.Marshal(Snapshot{Version: MappedVersion, Phase: "target", Entries: []Entry{e}})
		dst, err := DecodeSnapshot(raw)
		if err != nil {
			t.Fatal(tc, err)
		}
		report, err := Compare(s, dst)
		if err != nil || len(report.Results) != 1 || report.Results[0].Status != tc.status || report.Results[0].TargetPath != mapped {
			t.Fatal(tc, report, err)
		}
		if report.ExitCode != SnapshotExitCode(dst) || (report.ExitCode == 0) != (tc.status == "matched") || (report.Results[0].Hint == "") != (tc.status == "matched") {
			t.Fatal("inconsistent exit or guidance", tc, report)
		}
		counts, _ := json.Marshal(report.Summary)
		var fields map[string]int
		if json.Unmarshal(counts, &fields) != nil || fields[tc.status] != 1 {
			t.Fatal(tc, fields)
		}
		dst.Entries[0].Source = other
		if _, err := Compare(s, dst); err == nil {
			t.Fatal("accepted changed source evidence")
		}
	}
}

func TestDeviceSnapshotValidation(t *testing.T) {
	d := dependency("app", "device", "devices[0]", "/dev/null")
	o := Observation{State: "observed", Type: "char_device", DeviceNumber: "1:3"}
	s := Snapshot{Version: Version, Phase: "source", Entries: []Entry{{Dependency: d, Expected: o.Type, Source: o}}}
	raw, _ := json.Marshal(s)
	if decoded, err := DecodeSnapshot(raw); err != nil || decoded.Entries[0] != s.Entries[0] {
		t.Fatal(decoded, err)
	}
	for _, number := range []string{`null`, `""`, `"1:03"`, `"-1:0"`, `"4096:1"`, `"0:1048576"`, `"1:2:3"`, `"1:3\n"`, `3`} {
		if _, err := DecodeSnapshot([]byte(strings.Replace(string(raw), `"1:3"`, number, 1))); err == nil {
			t.Errorf("accepted device number %s", number)
		}
	}
	for _, mutation := range []string{
		strings.Replace(string(raw), `,"device_number":"1:3"`, "", 1),
		strings.Replace(string(raw), `"device_number"`, `"Device_Number"`, 1),
		strings.Replace(string(raw), `"expected":"char_device"`, `"expected":"file"`, 1),
		strings.Replace(string(raw), `"type":"char_device"`, `"type":"file"`, 1),
	} {
		if _, err := DecodeSnapshot([]byte(mutation)); err == nil {
			t.Error("accepted inconsistent observation")
		}
	}
	for _, kind := range []string{"bind", "env_file", "watch", "named_bind"} {
		if validObservation(o, dependency("app", kind, "ref", d.Path)) {
			t.Error("accepted device evidence for", kind)
		}
	}
	normal, _ := fixtures()
	raw, _ = json.Marshal(normal)
	for _, value := range []string{`null`, `""`, `"1:3"`} {
		if _, err := DecodeSnapshot([]byte(strings.Replace(string(raw), `"state":`, `"device_number":`+value+`,"state":`, 1))); err == nil {
			t.Fatal("unexpected device field on a bind", value)
		}
	}
}

func TestInvalidServiceDevices(t *testing.T) {
	for _, list := range []string{
		`null`, `{}`, `"/dev/null"`, `[null]`, `[{}]`, `[42]`, `[""]`, `[{"source":null}]`,
		`[{"target":"/private"}]`, `[{"source":12}]`, `[{"source":""}]`, `["relative"]`,
		`["/dev/../private"]`, `["/dev/${PRIVATE}"]`, `[{"source":"/dev/\\private"}]`,
		`["/dev/x:/private:rw:extra"]`, `["/dev/x:private"]`, `["/dev/x:/private:bad"]`,
		`["vendor.example/gpu="]`, `["../gpu=private"]`, `[{"source":"/dev/null","target":42}]`,
	} {
		deps, err := ParseCompose([]byte(`{"services":{"private-app":{"devices":` + list + `}}}`))
		if err == nil || deps != nil || !strings.Contains(err.Error(), "devices") || strings.Contains(err.Error(), "private") {
			t.Errorf("expected safe device diagnostic for %s: %v", list, err)
		}
	}
}
