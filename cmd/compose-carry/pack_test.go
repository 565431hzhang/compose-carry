package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func probeResponse(t *testing.T, stdin io.Reader, args []string) ([]byte, string) {
	t.Helper()
	if stdin == nil || len(args) < 9 || args[3] != "--project-directory" || args[7] != "-f" || args[8] != "-" {
		t.Fatal("expected isolated capability probe", args)
	}
	data, err := io.ReadAll(stdin)
	if err != nil || (string(data) != probeProject && string(data) != probeWatchProject) {
		t.Fatal(err)
	}
	dir := args[4]
	for _, name := range []string{"probe.env", "probe.labels"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Size() != 0 {
			t.Fatal("invalid probe", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "optional.env")); !os.IsNotExist(err) {
		t.Fatal("probe should lack optional file")
	}
	var project map[string]any
	if err := json.Unmarshal(data, &project); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"probe.env", "probe.labels", "optional.env"} {
		absolute, _ := json.Marshal(filepath.Join(dir, name))
		data = bytes.ReplaceAll(data, []byte(`"./`+name+`"`), absolute)
	}
	return data, dir
}

func TestPackFlagsAndProbe(t *testing.T) {
	var opt exportOptions
	f := flag.NewFlagSet("pack", flag.ContinueOnError)
	opt.register(f, "pack")
	if err := f.Parse([]string{"-f", "base file.yaml", "--file", "override.yaml", "--profile", "api", "--profile", "web", "--env-file", "vars.env", "--project-directory", "work dir", "-p", "move", "--expect-env-files", "0", "--expect-label-files=1", "--strict", "--include-build"}); err != nil || emptyOption(f) != "" || *opt.expectedEnv != 0 || *opt.expectedLabels != 1 || !opt.strict || !opt.opts.IncludeBuild {
		t.Fatal(err, emptyOption(f))
	}
	calls := 0
	var dir string
	got, err := opt.compose.render(func(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing deadline")
		}
		if calls == 1 {
			response, path := probeResponse(t, in, args)
			dir = path
			return response, nil
		}
		want := []string{"compose", "-f", "base file.yaml", "-f", "override.yaml", "--env-file", "vars.env", "--profile", "api", "--profile", "web", "--project-directory", "work dir", "-p", "move", "config", "--no-env-resolution", "--format", "json"}
		if in != nil || !reflect.DeepEqual(want, args) {
			t.Fatal(args)
		}
		return []byte(`{"services":{}}`), nil
	}, false)
	if err != nil || calls != 2 || string(got) != `{"services":{}}` {
		t.Fatal(calls, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("probe not cleaned")
	}
}

func TestPackStopsOnUnsupportedRenderer(t *testing.T) {
	for _, tc := range []struct {
		data string
		err  error
		want string
	}{
		{`{"services":{"probe":{"environment":{"KEY":"private-value"}}}}`, nil, "upgrade Compose"},
		{"", carry.QueryCommandNotFound, "Docker CLI"}, {"", carry.QueryTimeout, "timed out"}, {"", carry.QueryOutputLimit, "16 MiB"}, {"private-partial", errors.New("private-info"), "config failed"},
	} {
		calls := 0
		result, err := (composeFlags{}).render(func(context.Context, io.Reader, ...string) ([]byte, error) { calls++; return []byte(tc.data), tc.err }, false)
		if calls != 1 || result != nil || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-") {
			t.Fatal(calls, err)
		}
	}
	var out, stderr bytes.Buffer
	if run([]string{"pack", "--help"}, &out, &stderr) != 0 || !strings.Contains(out.String(), "--include-build") {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{{"pack", "--config", "private-file"}, {"pack", "-f", "-"}, {"export", "--config=private-input", "--expect-env-files=-1"}, {"pack", "--expect-label-files=1", "--expect-label-files=2"}, {"pack", "--profile="}, {"check", "--move="}, {"inspect", "--move="}} {
		stderr.Reset()
		if run(args, &out, &stderr) != 2 || !strings.Contains(stderr.String(), "invalid") || strings.Contains(stderr.String(), "private-") {
			t.Fatal(args, stderr.String())
		}
	}
	if runtime.GOOS != "linux" {
		stderr.Reset()
		if run([]string{"pack", "-f", "test.yaml"}, &out, &stderr) != 2 || !strings.Contains(stderr.String(), "requires Linux") {
			t.Fatal(stderr.String())
		}
	}
}

func TestPackProbeRejectsLostInputs(t *testing.T) {
	for _, watch := range []bool{false, true} {
		calls := 0
		_, err := (composeFlags{}).render(func(_ context.Context, stdin io.Reader, args ...string) ([]byte, error) {
			calls++
			if calls != 1 {
				t.Fatal("rendered project after incomplete probe")
			}
			data, _ := probeResponse(t, stdin, args)
			if watch {
				if !bytes.Contains(data, []byte(`"develop"`)) {
					t.Fatal("missing watch probe")
				}
				return bytes.Replace(data, []byte(`"develop"`), []byte(`"ignored"`), 1), nil
			}
			if bytes.Contains(data, []byte(`"develop"`)) {
				t.Fatal("unexpected watch probe")
			}
			return bytes.Replace(data, []byte(`"devices"`), []byte(`"ignored"`), 1), nil
		}, watch)
		if calls != 1 || err == nil || !strings.Contains(err.Error(), "upgrade Compose") {
			t.Fatal(calls, err)
		}
	}
}
