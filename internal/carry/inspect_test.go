package carry

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestInspectBundle(t *testing.T) {
	b := bundleFixture()
	b.Paths.Entries = append(b.Paths.Entries,
		Entry{Dependency: dependency("app", "named_bind", "db", "/srv/db"), Expected: "directory", Source: Observation{State: "observed", Type: "file"}},
		Entry{Dependency: dependency("worker", "secret", "auth", "/srv/auth"), Expected: "file", Source: Observation{State: "missing", Type: "unknown"}},
		Entry{Dependency: dependency("app", "excluded", "tmpfs", ""), Expected: "unknown", Source: Observation{State: "excluded", Type: "unknown"}},
	)
	b.Resources.Resources[1].Name = "${NETWORK}"
	before, _ := json.Marshal(b)
	view, err := InspectBundle(b, map[string]string{"/srv/db": "/new/db"}, ResourceMap{"volumes": {"old": "new"}})
	if err != nil || view.Kind != "compose-carry.inspect" || view.Version != 1 || view.Summary != (InspectionSummary{SourceOK: 1, SourceUnverified: 2, Excluded: 1, ExternalResources: 2, UnresolvedNames: 1}) {
		t.Fatal(view, err)
	}
	if len(view.Paths) != 4 || len(view.Resources) != 2 {
		t.Fatal(view)
	}
	for i, status := range []string{"source_ok", "source_unverified", "source_unverified", "excluded"} {
		p, e := view.Paths[i], b.Paths.Entries[i]
		if p.Status != status || p.Dependency != e.Dependency || p.Source != e.Source || p.Expected != e.Expected {
			t.Fatal(p)
		}
	}
	if view.Paths[1].TargetPath != "/new/db" || view.Paths[0].TargetPath != "/srv/data" || view.Paths[3].TargetPath != "" {
		t.Fatal(view.Paths)
	}
	if r := view.Resources[0]; r.Status != "planned" || r.CheckedName != "new" || !reflect.DeepEqual(r.Resource, b.Resources.Resources[0]) {
		t.Fatal(r)
	}
	if view.Resources[1].Status != "unresolved_name" {
		t.Fatal(view.Resources)
	}
	after, _ := json.Marshal(b)
	if string(before) != string(after) {
		t.Fatal("inspection changed bundle")
	}
	if _, err := InspectBundle(b, map[string]string{"/unknown": "/tmp"}, nil); err == nil {
		t.Fatal("accepted unknown path")
	}
	if _, err := InspectBundle(b, nil, ResourceMap{"volumes": {"other": "new"}}); err == nil {
		t.Fatal("accepted unknown resource")
	}
	b.Paths.Entries[0].Dependency.ID = "wrong"
	if _, err := InspectBundle(b, nil, nil); err == nil {
		t.Fatal("accepted invalid source evidence")
	}
}
