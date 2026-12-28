package carry

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBuildInputsAreOptIn(t *testing.T) {
	input := []byte(`{"services":{
 "app":{"build":{"context":"/srv/src","dockerfile":"../images/app.Dockerfile","secrets":[{"source":"token","target":"private-target"}],"args":{"X":"private-value"},"additional_contexts":{"private-name":"/shared","other":"service:worker"}},"secrets":["token"]},
 "worker":{"build":{"context":"/worker","dockerfile_inline":"FROM private-image"}},
 "cli":{"build":"/cli"},
 "remote":{"build":{"context":"https://private-host/remote.git","additional_contexts":["external=docker-image://private-image","base=/base"]}}
 },"secrets":{"token":{"file":"/srv/token"}}}`)
	plain, err := ParseCompose(input)
	if err != nil || len(plain) != 1 || plain[0].Kind != "secret" {
		t.Fatal(plain, err)
	}
	opts := ComposeOptions{IncludeBuild: true}
	deps, err := opts.ParseCompose(input)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"app:build.context": "build_context:/srv/src", "app:build.dockerfile": "dockerfile:/srv/images/app.Dockerfile", "app:build.secrets[0]:token": "secret:/srv/token", "app:secrets[0]:token": "secret:/srv/token", "app:build.additional_contexts[0]": "excluded:", "app:build.additional_contexts[1]": "build_context:/shared", "worker:build.context": "build_context:/worker", "cli:build.context": "build_context:/cli", "cli:build.dockerfile": "dockerfile:/cli/Dockerfile", "remote:build.context": "excluded:", "remote:build.additional_contexts[0]": "build_context:/base", "remote:build.additional_contexts[1]": "excluded:"}
	for _, d := range deps {
		key := d.Service + ":" + d.Reference
		if want[key] != d.Kind+":"+d.Path {
			t.Fatalf("wrong dependency %q: %+v", key, d)
		}
		delete(want, key)
		switch d.Kind {
		case "build_context":
			if expectedType(d, Observation{}) != "directory" {
				t.Fatal(d)
			}
		case "dockerfile":
			if expectedType(d, Observation{}) != "file" {
				t.Fatal(d)
			}
		}
	}
	if len(want) != 0 {
		t.Fatal("missing dependencies", want)
	}
	again, err := opts.ParseCompose(input)
	if err != nil || !reflect.DeepEqual(again, deps) {
		t.Fatal("unstable identity")
	}
	raw, _ := json.Marshal(deps)
	if strings.Contains(string(raw), "private-") {
		t.Fatal("leaked non-path metadata")
	}
}

func TestMalformedBuildInputs(t *testing.T) {
	for _, build := range []string{`null`, `{}`, `"relative"`, `{"context":"/unresolved/$VAR"}`, `{"context":"/x","dockerfile":"private-protocol://private-host/path"}`, `{"context":"/x","dockerfile":""}`, `{"context":"/x","dockerfile_inline":true}`, `{"context":"/x","dockerfile":"Dockerfile","dockerfile_inline":"private-body"}`, `{"context":"/x","additional_contexts":["x=/a","x=/b"]}`, `{"context":"/x","additional_contexts":{"private-name":null}}`, `{"context":"/x","secrets":["private-undefined"]}`} {
		data := []byte(`{"services":{"app":{"build":` + build + `}}}`)
		deps, err := (ComposeOptions{IncludeBuild: true}).ParseCompose(data)
		if err == nil || deps != nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid or leaked build", build, err)
		}
	}
	if _, err := ParseCompose([]byte(`{"services":{"a":{"secrets":["s"]}},"secrets":{"s":{"file":"/file","external":"false"}}}`)); err == nil {
		t.Fatal("invalid external silently excluded")
	}
}

func TestMoveRules(t *testing.T) {
	s := Snapshot{Phase: "source", Version: 1}
	for i, p := range []string{"/app", "/app/data", "/app/config/settings", "/app/config/other", "/app2", "/existing", "/app/data"} {
		s.Entries = append(s.Entries, Entry{Dependency: dependency("app", "bind", string(rune('a'+i)), p), Expected: "directory", Source: Observation{State: "observed", Type: "directory"}})
	}
	exact := map[string]string{"/app/config/settings": "/etc/settings"}
	m, err := ExpandMoves(s, exact, []string{"/app=/srv", "/app/config=/custom", "/existing=/app"})
	if err != nil || len(exact) != 1 || !reflect.DeepEqual(m, map[string]string{"/app": "/srv", "/app/data": "/srv/data", "/app/config/settings": "/etc/settings", "/app/config/other": "/custom/other", "/existing": "/app"}) {
		t.Fatal(m, err)
	}
	m, err = ExpandMoves(s, nil, []string{"/=/host"})
	if err != nil || m["/app"] != "/host/app" {
		t.Fatal(m, err)
	}
	m, err = ExpandMoves(s, nil, []string{"/app=/"})
	if err != nil || m["/app/data"] != "/data" || m["/app"] != "/" {
		t.Fatal(m, err)
	}
	for _, rules := range [][]string{{"/unknown=/x"}, {"/app=/existing"}, {"/app=/x", "/app=/y"}, {"/app=/x", "/app2=/x"}, {"/app=relative"}, {"/app=/x/../y"}, {"/app="}, {"/app"}} {
		if _, err := ExpandMoves(s, nil, rules); err == nil {
			t.Fatalf("accepted %+v", rules)
		}
	}
	if err := ValidatePathMap(s, map[string]string{"/app/data": "/app2"}); err == nil {
		t.Fatal("unmapped collision")
	}
	s.Phase = "target"
	s.Version = MappedVersion
	for i := range s.Entries {
		e := &s.Entries[i]
		p := e.Dependency.Path
		e.TargetPath = &p
		e.Target = &e.Source
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Entries[0].TargetPath = s.Entries[1].TargetPath
	if s.Validate() == nil {
		t.Fatal("accepted forged collision")
	}
	s.Entries[0].TargetPath = &s.Entries[0].Dependency.Path
	other := "/unrelated"
	s.Entries[len(s.Entries)-1].TargetPath = &other
	if s.Validate() == nil {
		t.Fatal("accepted inconsistent shared destination")
	}
}
