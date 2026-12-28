package carry

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func volumeConfig(definition string) []byte {
	return []byte(fmt.Sprintf(`{
		"services":{
			"api":{"volumes":[{"type":"volume","source":"data","target":"/db"}]},
			"worker":{"volumes":[{"type":"volume","source":"data","target":"/mnt"}]}
		},
		"volumes":{"data":%s,"unused":{"driver_opts":{"type":"none","o":"bind","device":"/private-unused"}}}
	}`, definition))
}

func TestNamedBindMounts(t *testing.T) {
	for _, definition := range []string{
		`{"driver":"local","name":"other-name","driver_opts":{"type":"none","o":"bind","device":"/srv/shared data"}}`,
		`{"external":false,"driver_opts":{"type":"none","o":"ro,bind,nosuid","device":"/srv/shared data"}}`,
		`{"driver":"local","driver_opts":{"type":"none","o":"rbind,ro","device":"/srv/shared data"}}`,
	} {
		data := volumeConfig(definition)
		deps, err := ParseCompose(data)
		if err != nil || len(deps) != 2 {
			t.Fatal(err, deps)
		}
		refs := map[string]string{"api": "volumes[0]:/db (volume:data)", "worker": "volumes[0]:/mnt (volume:data)"}
		for _, d := range deps {
			if d != dependency(d.Service, "named_bind", refs[d.Service], "/srv/shared data") {
				t.Fatalf("wrong named bind: %+v", d)
			}
			delete(refs, d.Service)
		}
		if rs, err := ParseResources(data); err != nil || len(rs) != 0 {
			t.Fatal("local mount classified as an external resource", rs, err)
		}
	}
}

func TestNamedBindExclusions(t *testing.T) {
	for _, definition := range []string{
		`null`, `{}`, `{"driver":"local"}`, `{"driver":"local","driver_opts":{}}`,
		`{"external":true,"driver_opts":{"type":"none","o":"bind","device":"/private-external"}}`,
		`{"driver":"other","driver_opts":{"type":"none","o":"bind","device":"/private-plugin"}}`,
		`{"driver_opts":{"type":"nfs","o":"addr=private-nfs,bind","device":":/private-nfs"}}`,
		`{"driver_opts":{"type":"cifs","o":"password=private-password","device":"//private-cifs/share"}}`,
		`{"driver_opts":{"type":"none","o":"nobind,rbindx,option=bind","device":"/private-data"}}`,
		`{"driver_opts":{"type":"none","o":"ro, bind","device":"/private-data"}}`,
	} {
		deps, err := ParseCompose(volumeConfig(definition))
		if err != nil || len(deps) != 2 {
			t.Fatal(err, deps)
		}
		for _, d := range deps {
			if d.Kind != "excluded" || d.Path != "" || strings.Contains(d.Reference, "private-") {
				t.Fatal(d)
			}
		}
	}
}

func TestInvalidNamedBindDevice(t *testing.T) {
	for _, device := range []string{``, `,"device":null`, `,"device":42`, `,"device":""`, `,"device":"./private-data"`, `,"device":"/srv/../private-data"`, `,"device":"/${PRIVATE}"`, `,"device":"//private-host/share"`, `,"device":"/srv/data/"`, `,"device":"/srv/\\share"`} {
		data := volumeConfig(`{"driver":"local","driver_opts":{"type":"none","o":"bind,ro"` + device + `}}`)
		if deps, err := ParseCompose(data); err == nil || deps != nil || !strings.Contains(err.Error(), "device") || strings.Contains(strings.ToLower(err.Error()), "private") {
			t.Fatalf("expected a safe device diagnostic; got %v %v", deps, err)
		}
	}
}

func TestNamedBindDirectoryRequired(t *testing.T) {
	dep := dependency("app", "named_bind", "volumes[0]:/db (volume:data)", "/srv/db")
	dir, file := Observation{State: "observed", Type: "directory"}, Observation{State: "observed", Type: "file"}
	for _, tc := range []struct {
		source, target Observation
		status         string
	}{
		{dir, dir, "matched"}, {dir, file, "type_mismatch"},
		{file, file, "source_unverified"}, {Observation{State: "missing", Type: "unknown"}, dir, "source_unverified"},
		{dir, Observation{State: "symlink", Type: "unknown"}, "target_unverified"},
		{dir, Observation{State: "missing", Type: "unknown"}, "target_missing"},
	} {
		e := Entry{Dependency: dep, Expected: "directory", Source: tc.source}
		source := Snapshot{Version: Version, Phase: "source", Entries: []Entry{e}}
		e.Target = &tc.target
		target := Snapshot{Version: Version, Phase: "target", Entries: []Entry{e}}
		encoded, _ := json.Marshal(source)
		decoded, err := DecodeSnapshot(encoded)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Compare(decoded, target)
		if err != nil || len(r.Results) != 1 || r.Results[0].Status != tc.status || (r.ExitCode == 0) != (tc.status == "matched") || r.ExitCode != SnapshotExitCode(target) {
			t.Fatal(tc.status, r, err)
		}
		source.Entries[0].Expected = "file"
		if source.Validate() == nil {
			t.Fatal("named bind accepted a file expectation")
		}
	}
}
