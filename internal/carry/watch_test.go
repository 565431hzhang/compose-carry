package carry

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestWatchOptIn(t *testing.T) {
	data := []byte(`{"services":{"web":{"build":{"context":"/app"},"develop":{"watch":[
		{"action":"sync","path":"/app/src","target":"/private-container","ignore":["private-pattern"]},
		{"action":"sync+exec","path":"/app/config","exec":{"command":"private-command"}},
		{"action":"rebuild","path":"/app/src"}]}}}}`)
	if deps, err := ParseCompose(data); err != nil || len(deps) != 0 {
		t.Fatal("runtime inventory must not require development inputs", deps, err)
	}
	want := []Dependency{
		dependency("web", "watch", "develop.watch[0]", "/app/src"),
		dependency("web", "watch", "develop.watch[1]", "/app/config"),
		dependency("web", "watch", "develop.watch[2]", "/app/src"),
	}
	for _, build := range []bool{false, true} {
		if build {
			want = append(want, dependency("web", "build_context", "build.context", "/app"),
				dependency("web", "dockerfile", "build.dockerfile", "/app/Dockerfile"))
		}
		deps, err := (ComposeOptions{IncludeWatch: true, IncludeBuild: build}).ParseCompose(data)
		if err != nil || len(deps) != len(want) {
			t.Fatal(deps, err)
		}
		for _, d := range want {
			if !slices.Contains(deps, d) {
				t.Fatal("missing dependency", d)
			}
		}
	}
}

func TestInvalidWatchPath(t *testing.T) {
	for _, develop := range []string{`null`, `false`, `{"watch":{}}`, `{"watch":null}`, `{"watch":[{}]}`,
		`{"watch":[null]}`, `{"watch":[{"path":1}]}`, `{"watch":[{"path":"./private"}]}`,
		`{"watch":[{"path":"/app/../private"}]}`, `{"watch":[{"path":"/$private"}]}`} {
		data := []byte(`{"services":{"private-app":{"develop":` + develop + `}}}`)
		if _, err := ParseCompose(data); err != nil {
			t.Fatal("watch validation must be opt-in", err)
		}
		deps, err := (ComposeOptions{IncludeWatch: true}).ParseCompose(data)
		if err == nil || deps != nil || !strings.Contains(err.Error(), "develop.watch") || strings.Contains(err.Error(), "private") {
			t.Fatal("expected safe watch diagnostic", err)
		}
	}
}

func TestWatchEvidence(t *testing.T) {
	d := dependency("app", "watch", "develop.watch[0]", "/app/src")
	for _, kind := range []string{"file", "directory"} {
		o := Observation{State: "observed", Type: kind}
		e := Entry{Dependency: d, Expected: kind, Source: o}
		source := Snapshot{Version: Version, Phase: "source", Entries: []Entry{e}}
		paths, err := ExpandMoves(source, nil, []string{"/app=/new"})
		if err != nil || paths[d.Path] != "/new/src" {
			t.Fatal(paths, err)
		}
		e.Target = &Observation{State: "observed", Type: "file"}
		dst := paths[d.Path]
		e.TargetPath = &dst
		data, _ := json.Marshal(Snapshot{Version: MappedVersion, Phase: "target", Entries: []Entry{e}})
		target, err := DecodeSnapshot(data)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Compare(source, target)
		if err != nil || (kind == "file" && r.Summary.Matched != 1) || (kind == "directory" && r.Summary.TypeMismatch != 1) {
			t.Fatal(r, err)
		}
	}
}
