package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func TestConfigStreamLimits(t *testing.T) {
	full := bytes.Repeat([]byte("x"), carry.MaxInputBytes)
	if data, err := readConfigStream(bytes.NewReader(full)); err != nil || !bytes.Equal(data, full) {
		t.Fatal("rejected limit", err)
	}
	for _, input := range []io.Reader{
		strings.NewReader(" \r\n"),
		io.MultiReader(bytes.NewReader(full), strings.NewReader("x")),
		io.MultiReader(strings.NewReader(`{"services":{}}`), iotest.ErrReader(errors.New("private-error"))),
	} {
		if data, err := readConfigStream(input); err == nil || data != nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("accepted a partial, oversized or empty stream", err)
		}
	}
}

func TestConfigPipeBinary(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "compose-carry")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	invoke := func(code int, data string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir, cmd.Stdin = root, strings.NewReader(data)
		cmd.Env = []string{"PATH=", "HOME=" + root}
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || bytes.Contains(out, []byte("private-")) {
			t.Fatalf("%v: %v, output: %s", args, err, out)
		}
		return out
	}
	input := `{"services":{"api":{"environment":{"TOKEN":"private-env"},"volumes":[{"type":"volume","source":"data","target":"/db"}]}},"volumes":{"data":{"external":true,"name":"database"}}}`
	invoke(0, input, "resource-manifest", "--config", "-", "--out", "resources.json")
	data, err := os.ReadFile(filepath.Join(root, "resources.json"))
	if err != nil || bytes.Contains(data, []byte("private-")) || !bytes.Contains(data, []byte("database")) {
		t.Fatal(err, string(data))
	}
	out := invoke(1, input, "resources", "--config", "-", "--docker-context", "default", "--format", "json")
	var report carry.ResourceReport
	if json.Unmarshal(out, &report) != nil || len(report.Results) != 1 || report.Results[0].Name != "database" || report.Results[0].Reason != "command_not_found" {
		t.Fatal(string(out))
	}
	for _, invalid := range []string{"", `{"private-field":`, input + input, `{"services":{},"services":{}}`, strings.Replace(input, "database", "db\xff", 1)} {
		invoke(2, invalid, "resource-manifest", "--config", "-", "--out", "bad.json")
	}
	if _, err := os.Stat(filepath.Join(root, "bad.json")); !os.IsNotExist(err) {
		t.Fatal("invalid stream created output")
	}
	if runtime.GOOS == "linux" {
		config := `{"services":{"app":{"volumes":[{"type":"volume","source":"db","target":"/db"}]}},"volumes":{"db":{"driver":"local","driver_opts":{"type":"none","o":"bind","device":"/"}}}}`
		unresolved := strings.Replace(input, "database", "${DB}", 1)
		summary := invoke(0, unresolved, "export", "--config", "-", "--out", "unresolved.json")
		if !bytes.Contains(summary, []byte("unresolved_names=1")) || !bytes.Contains(summary, []byte("compose-carry inspect")) || bytes.Contains(summary, []byte("--docker-context")) {
			t.Fatal(string(summary))
		}
		invoke(0, config, "source", "--config", "-", "--out", "source.json")
		invoke(0, config, "export", "--config", "-")
		invoke(2, config, "export", "--config", "-")
		out := invoke(0, "", "inspect", "--format", "json")
		var view carry.Inspection
		if json.Unmarshal(out, &view) != nil || view.Summary.SourceOK != 1 || len(view.Paths) != 1 || view.Paths[0].Dependency.Kind != "named_bind" {
			t.Fatal(string(out))
		}
		invoke(0, "", "check", "--fail-on-excluded")
	}
	if _, err := os.Stat(filepath.Join(root, "compose.json")); !os.IsNotExist(err) {
		t.Fatal("stream persisted raw configuration")
	}
}
