package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func TestStrictPackAndTreeMove(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	root := filepath.Join(dir, "src")
	dest := filepath.Join(dir, "dst")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{"services":{"app":{"build":{"context":%q,"args":{"X":"private-arg"}},"env_file":[{"path":%q,"required":false}],"label_file":%q}}}`, root, root+"/local.env", root+"/labels")
	if err := os.WriteFile("config.json", []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	invoke := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		stderr.Reset()
		code := run(args, &out, &stderr)
		s := out.String() + stderr.String()
		if code != want || strings.Contains(s, "private-") {
			t.Fatalf("%v: %d want %d: %s", args, code, want, s)
		}
		return s
	}
	for _, name := range []string{"Dockerfile", "labels"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("private-file"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		data   string
		args   []string
		code   int
		marker string
	}{
		{`{"services":{}}`, nil, 1, "in_scope=0"},
		{`{"services":{"app":{"volumes":[{"type":"tmpfs","target":"/data"}]}}}`, nil, 1, "path_excluded=1"},
		{`{"services":{"app":{"networks":["edge"]}},"networks":{"edge":{"external":true,"name":"${NET}"}}}`, nil, 1, "unresolved_names=1"},
		{strings.Replace(input, "/labels", "/missing", 1), nil, 1, "source_unverified=1"},
		{input, []string{"--expect-label-files=0"}, 2, "expected 0, got 1"},
		{input, []string{"--expect-env-files=2"}, 2, "expected 2, got 1"},
	} {
		if err := os.WriteFile("bad.json", []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(invoke(tc.code, append([]string{"export", "--config", "bad.json", "--strict"}, tc.args...)...), tc.marker) {
			t.Fatal(tc.marker)
		}
		if _, err := os.Stat("carry.json"); !os.IsNotExist(err) {
			t.Fatal("wrote rejected output")
		}
	}
	options := exportOptions{output: "carry.json", strict: true, opts: carry.ComposeOptions{IncludeBuild: true}}
	code := options.export("pack", &out, &stderr, func(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
		if in != nil {
			data, _ := probeResponse(t, in, args)
			return data, nil
		}
		return []byte(input), nil
	})
	if code != 0 {
		t.Fatal(stderr.String())
	}
	original, err := os.ReadFile("carry.json")
	if err != nil || bytes.Contains(original, []byte("private-")) {
		t.Fatal(err)
	}
	invoke(0, "export", "--config", "config.json", "--expect-env-files=1", "--expect-label-files=1", "--strict", "--include-build", "--out", "explicit.json")
	if other, err := os.ReadFile("explicit.json"); err != nil || !bytes.Equal(original, other) {
		t.Fatal("manual and direct outputs differ", err)
	}
	invoke(0, "source", "--config", "config.json", "--include-build", "--out", "source.json")
	if err := os.Rename(root, dest); err != nil {
		t.Fatal(err)
	}
	move := root + "=" + dest
	if !strings.Contains(invoke(1, "check"), "hint:") {
		t.Fatal("missing diagnostic")
	}
	var view carry.Inspection
	if err := json.Unmarshal([]byte(invoke(0, "inspect", "--move", move, "--format", "json")), &view); err != nil || len(view.Paths) != 4 {
		t.Fatal(err, view)
	}
	for _, p := range view.Paths {
		if !strings.HasPrefix(p.TargetPath, dest) {
			t.Fatal(p)
		}
	}
	if !strings.Contains(invoke(0, "check", "--move", move), "matched=4") {
		t.Fatal(out.String())
	}
	invoke(0, "target", "--manifest", "source.json", "--move", move, "--out", "target.json")
	invoke(0, "compare", "--source", "source.json", "--target", "target.json")
	if err := os.Remove(dest + "/Dockerfile"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest+"/Dockerfile", 0700); err != nil {
		t.Fatal(err)
	}
	var report carry.BundleReport
	if err := json.Unmarshal([]byte(invoke(1, "check", "--move", move, "--format", "json")), &report); err != nil || report.Paths.Summary.TypeMismatch != 1 || report.Paths.Results[0].Hint == "" {
		t.Fatal(err, report)
	}
	invoke(2, "check", "--move", "/unused=/x")
	if after, err := os.ReadFile("carry.json"); err != nil || !bytes.Equal(original, after) {
		t.Fatal("changed bundle")
	}
}
