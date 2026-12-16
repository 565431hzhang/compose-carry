package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func TestInspectCLI(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("PATH", "")
	deps, err := carry.ParseCompose([]byte(`{"services":{"api":{"volumes":[{"type":"volume","source":"db","target":"/db"}]}},"volumes":{"db":{"driver_opts":{"type":"none","o":"bind","device":"/source"}}}}`))
	if err != nil || len(deps) != 1 {
		t.Fatal(deps, err)
	}
	b := carry.Bundle{Kind: carry.BundleKind, Version: 1,
		Paths: carry.Snapshot{Version: carry.Version, Phase: "source", Entries: []carry.Entry{
			{Dependency: deps[0], Expected: "directory", Source: carry.Observation{State: "missing", Type: "unknown"}},
		}},
		Resources: carry.ResourceManifest{Kind: carry.ResourceManifestKind, Version: 1, Resources: []carry.Resource{
			{Kind: "network", Name: "old", References: []carry.ResourceReference{{Service: "api", Key: "edge"}}},
		}},
	}
	if err := carry.WriteBundle("carry.json", b); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile("carry.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"paths.json": `{"/source":"/destination"}`, "names.json": `{"networks":{"old":"new"}}`,
		"unknown.json": `{"/not-in-bundle":"/destination"}`, "bad.json": `{"private-data":null}`,
	} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	never := func(context.Context, ...string) ([]byte, error) {
		t.Fatal("offline command queried Docker")
		return nil, nil
	}
	var out, stderr bytes.Buffer
	args := []string{"--path-map", "paths.json", "--resource-map", "names.json"}
	if code := runBundle("inspect", args, &out, &stderr, never); code != 0 {
		t.Fatal(code, stderr.String())
	}
	for _, text := range []string{"OFFLINE PREVIEW", "destination not checked", "source_unverified=1", "kind=named_bind", `source_path="/source" target_path="/destination"`, `name="old" checked_name="new"`, "Review source issues"} {
		if !strings.Contains(out.String(), text) {
			t.Fatal("missing", text, out.String())
		}
	}
	out.Reset()
	jsonArgs := append([]string{"inspect", "--format", "json"}, args...)
	if run(jsonArgs, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	var view carry.Inspection
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || len(view.Paths) != 1 || view.Paths[0].Status != "source_unverified" || view.Paths[0].TargetPath != "/destination" || len(view.Resources) != 1 || view.Resources[0].Status != "planned" || view.Resources[0].CheckedName != "new" {
		t.Fatal(err, out.String())
	}
	for _, field := range []string{`"target":`, `"exit_code":`, `"matched"`, `"present"`} {
		if strings.Contains(out.String(), field) {
			t.Fatal("preview fabricated destination evidence", out.String())
		}
	}
	for _, invalid := range [][]string{{"--bundle", "bad.json"}, {"--path-map", "unknown.json"}, {"--resource-map", "bad.json"}, {"--path-map="}, {"--resource-map="}, {"--docker-context", "default"}, {"--all"}, {"--fail-on-excluded"}, {"--format", "yaml"}} {
		out.Reset()
		stderr.Reset()
		if runBundle("inspect", invalid, &out, &stderr, never) != 2 || out.Len() != 0 || strings.Contains(stderr.String(), "private-data") {
			t.Fatal(invalid, out.String(), stderr.String())
		}
	}
	for _, format := range []string{"text", "json"} {
		if runBundle("inspect", []string{"--format", format}, brokenWriter{}, &stderr, never) != 2 {
			t.Fatal("ignored preview write error")
		}
	}
	after, err := os.ReadFile(filepath.Join(root, "carry.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inspection modified the input")
	}
}
