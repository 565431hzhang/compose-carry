package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func TestDeviceAndWatchWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	runCLI := func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		code := run(args, &out, &stderr)
		if code != want || strings.Contains(out.String()+stderr.String(), "private-") {
			t.Fatalf("%v: got %d, want %d: %s %s", args, code, want, out.String(), stderr.String())
		}
		return out.String() + stderr.String()
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	config := fmt.Sprintf(`{"services":{"app":{"devices":[{"source":"/dev/null","target":"/private-target","permissions":"rw"}],"develop":{"watch":[{"action":"sync","path":%q,"target":"/private-sync"}]}}}}`, dir+"/src")
	write("config.json", config)
	write("invalid.json", strings.Replace(config, "/dev/null", dir+"/config.json", 1))
	write("cdi.json", `{"services":{"app":{"devices":["vendor.example/gpu=private-id"]}}}`)
	for _, tc := range []struct{ file, marker string }{{"config.json", "source_unverified=1"}, {"invalid.json", "source_unverified=2"}, {"cdi.json", "path_excluded=1"}} {
		if !strings.Contains(runCLI(1, "export", "--config", tc.file, "--strict", "--include-watch"), tc.marker) {
			t.Fatal(tc)
		}
		if _, err := os.Stat("carry.json"); !os.IsNotExist(err) {
			t.Fatal("strict export wrote a bundle")
		}
	}
	runCLI(0, "export", "--config", "config.json", "--strict", "--out", "runtime.json")
	runCLI(0, "check", "--bundle", "runtime.json")
	if err := os.Mkdir("src", 0700); err != nil {
		t.Fatal(err)
	}
	summary := runCLI(0, "export", "--config", "config.json", "--strict", "--include-watch")
	if !strings.Contains(summary, "devices=1") || !strings.Contains(summary, "watch=1") {
		t.Fatal(summary)
	}
	original, err := os.ReadFile("carry.json")
	if err != nil || bytes.Contains(original, []byte("private-")) {
		t.Fatal("bundle contains unexpected data", err)
	}
	preview := runCLI(0, "inspect", "--move", "/dev/null=/dev/zero")
	if !strings.Contains(preview, "char_device(1:3)") || !strings.Contains(preview, `target_path="/dev/zero"`) {
		t.Fatal(preview)
	}
	if s := runCLI(0, "check"); !strings.Contains(s, "matched=2") {
		t.Fatal(s)
	}
	write("paths.json", `{"/dev/null":"/dev/zero"}`)
	var r carry.BundleReport
	if err := json.Unmarshal([]byte(runCLI(1, "check", "--path-map", "paths.json", "--format", "json")), &r); err != nil || r.Paths.Summary.DeviceMismatch != 1 || len(r.Paths.Results) != 1 || r.Paths.Results[0].Target.DeviceNumber != "1:5" || r.Paths.Results[0].Hint == "" {
		t.Fatal(err, r)
	}
	runCLI(0, "source", "--config", "config.json", "--include-watch", "--out", "source.json")
	runCLI(1, "target", "--manifest", "source.json", "--out", "target.json", "--move", "/dev/null=/dev/zero")
	compare := runCLI(1, "compare", "--source", "source.json", "--target", "target.json", "--only-problems")
	if !strings.Contains(compare, "device_mismatch=1") || !strings.Contains(compare, "char_device(1:5)") || !strings.Contains(compare, "matched=1") {
		t.Fatal(compare)
	}
	if err := os.Rename("src", "moved"); err != nil {
		t.Fatal(err)
	}
	if s := runCLI(1, "check"); !strings.Contains(s, "kind=watch") || !strings.Contains(s, "target_missing") {
		t.Fatal(s)
	}
	runCLI(0, "check", "--move", dir+"/src="+dir+"/moved")
	if after, err := os.ReadFile("carry.json"); err != nil || !bytes.Equal(after, original) {
		t.Fatal("changed bundle", err)
	}
}
