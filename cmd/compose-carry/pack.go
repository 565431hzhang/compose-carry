package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

// Direct Compose rendering is opt-in. export --config remains usable without
// Docker, and no configuration is ever sent to a shell or saved as a file.
type composeRunner func(context.Context, io.Reader, ...string) ([]byte, error)

func runCompose(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	// Preserve the deployment's interpolation environment. The environment
	// filtering for explicit Docker resource queries must not affect Compose.
	return runBounded(ctx, carry.MaxInputBytes, os.Environ(), stdin, "docker", args...)
}

type composeFlags struct {
	files, profiles, envFiles []string
	directory, project        string
}

func repeated(flags *flag.FlagSet, name string, dest *[]string) {
	flags.Func(name, "repeatable value", func(s string) error {
		if s == "" || strings.HasPrefix(s, "-") {
			return errors.New("invalid value")
		}
		*dest = append(*dest, s)
		return nil
	})
}

func (c *composeFlags) register(f *flag.FlagSet) {
	repeated(f, "f", &c.files)
	repeated(f, "file", &c.files)
	repeated(f, "profile", &c.profiles)
	repeated(f, "env-file", &c.envFiles)
	f.StringVar(&c.directory, "project-directory", "", "project directory")
	f.StringVar(&c.project, "p", "", "project name")
}

func (c composeFlags) args() []string {
	var args []string
	for _, file := range c.files {
		args = append(args, "-f", file)
	}
	for _, file := range c.envFiles {
		args = append(args, "--env-file", file)
	}
	for _, profile := range c.profiles {
		args = append(args, "--profile", profile)
	}
	if c.directory != "" {
		args = append(args, "--project-directory", c.directory)
	}
	if c.project != "" {
		args = append(args, "-p", c.project)
	}
	return args
}

// Some plugins accept --no-env-resolution but silently flatten env_file or
// label_file. Check the actual renderer, not a guessed minimum version.
const probeStart = `{"services":{"probe":{"image":"busybox","env_file":["./probe.env",{"path":"./optional.env","required":false}],"label_file":["./probe.labels"],"devices":["/dev/null:/dev/carry-probe:r"]`
const probeProject = probeStart + `}}}`
const probeWatchProject = probeStart + `,"develop":{"watch":[{"action":"sync","path":"./probe.env","target":"/carry-probe"}]}}}}`

func preservesPaths(data []byte, dir string, watch bool) bool {
	deps, err := (carry.ComposeOptions{IncludeWatch: watch}).ParseCompose(data)
	want := map[string]string{
		"env_file":          filepath.Join(dir, "probe.env"),
		"optional_env_file": filepath.Join(dir, "optional.env"),
		"label_file":        filepath.Join(dir, "probe.labels"),
		"device":            "/dev/null",
	}
	if watch {
		want["watch"] = want["env_file"]
	}
	if err != nil || len(deps) != len(want) {
		return false
	}
	for _, d := range deps {
		if d.Service != "probe" || want[d.Kind] != d.Path || d.Path == "" {
			return false
		}
		delete(want, d.Kind)
	}
	return len(want) == 0
}

func (c composeFlags) render(run composeRunner, watch bool) ([]byte, error) {
	if strings.HasPrefix(c.directory, "-") || strings.HasPrefix(c.project, "-") {
		return nil, errors.New("invalid Compose project options")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	config := func(input io.Reader, opts ...string) ([]byte, error) {
		args := append([]string{"compose"}, opts...)
		args = append(args, "config", "--no-env-resolution", "--format", "json")
		data, err := run(ctx, input, args...)
		switch {
		case errors.Is(err, carry.QueryCommandNotFound):
			return nil, errors.New("pack needs Docker CLI with Compose; install it or use export --config FILE")
		case errors.Is(err, carry.QueryTimeout):
			return nil, errors.New("Compose rendering timed out after 60 seconds; check the project locally")
		case errors.Is(err, carry.QueryOutputLimit) || len(data) > carry.MaxInputBytes:
			return nil, errors.New("rendered Compose JSON exceeds 16 MiB")
		case err != nil || len(bytes.TrimSpace(data)) == 0:
			return nil, errors.New("Compose config failed; check the plugin, project files and variables locally with docker compose config --no-env-resolution --format json; output may be sensitive")
		}
		return data, nil
	}
	// Old Compose versions may actually read the referenced files. Probe only
	// empty files under a private temporary root, not the user's project.
	dir, err := os.MkdirTemp("", "carry-probe-")
	if err != nil {
		return nil, errors.New("cannot create a private Compose probe directory; check TMPDIR")
	}
	defer os.RemoveAll(dir)
	for _, name := range []string{"probe.env", "probe.labels"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			return nil, errors.New("cannot prepare Compose probe files")
		}
	}
	project := probeProject
	if watch {
		project = probeWatchProject
	}
	probe, err := config(strings.NewReader(project), "-p", "carry-render-probe", "--project-directory", dir, "--env-file", filepath.Join(dir, "probe.env"), "-f", "-")
	if err != nil {
		return nil, fmt.Errorf("Compose capability check: %w", err)
	}
	if !preservesPaths(probe, dir, watch) {
		return nil, errors.New("Compose discarded or changed service files, devices or requested watch paths; upgrade Compose (tested with 5.8.1) or review rendered input and use export --config FILE")
	}
	return config(nil, c.args()...)
}

type exportOptions struct {
	compose                     composeFlags
	input, output               string
	strict                      bool
	opts                        carry.ComposeOptions
	expectedEnv, expectedLabels *int
}

func expectCount(f *flag.FlagSet, name string, dest **int) {
	f.Func(name, "expected number of references", func(s string) error {
		n, err := strconv.ParseUint(s, 10, 31)
		if err != nil || *dest != nil {
			return errors.New("expected a single nonnegative decimal count")
		}
		v := int(n)
		*dest = &v
		return nil
	})
}

func registerInputs(f *flag.FlagSet, opts *carry.ComposeOptions) {
	f.BoolVar(&opts.IncludeBuild, "include-build", false, "include local build inputs")
	f.BoolVar(&opts.IncludeWatch, "include-watch", false, "include local develop.watch paths")
}

func (o *exportOptions) register(f *flag.FlagSet, command string) {
	if command == "pack" {
		o.compose.register(f)
	} else {
		f.StringVar(&o.input, "config", "", "rendered Compose JSON")
	}
	f.StringVar(&o.output, "out", "carry.json", "new check bundle")
	registerInputs(f, &o.opts)
	f.BoolVar(&o.strict, "strict", false, "reject incomplete source observations")
	expectCount(f, "expect-env-files", &o.expectedEnv)
	expectCount(f, "expect-label-files", &o.expectedLabels)
}

func (o exportOptions) export(command string, out, errOut io.Writer, render composeRunner) int {
	fail := func(err error) int { fmt.Fprintln(errOut, "error:", err); return 2 }
	var data []byte
	var err error
	if command == "pack" {
		data, err = o.compose.render(render, o.opts.IncludeWatch)
	} else {
		if o.input == "" {
			return fail(errors.New("export requires --config FILE or --config -; use pack in a trusted Compose project"))
		}
		data, err = readConfig(o.input)
	}
	if err != nil {
		return fail(err)
	}
	b, err := o.opts.ExportBundle(data)
	if err != nil {
		return fail(err)
	}
	var unverified, excluded, checked, envFiles, labelFiles, optionalAbsent, devices, watches int
	for _, e := range b.Paths.Entries {
		switch e.Dependency.Kind {
		case "excluded":
			excluded++
			continue
		case "env_file", "optional_env_file":
			envFiles++
			if e.Expected == "absent" {
				optionalAbsent++
			}
		case "label_file":
			labelFiles++
		case "device":
			devices++
		case "watch":
			watches++
		}
		checked++
		if !e.SourceOK() {
			unverified++
		}
	}
	unresolved := 0
	for _, r := range b.Resources.Resources {
		if carry.UnresolvedName(r.Name) {
			unresolved++
		}
	}
	for _, check := range []struct {
		kind string
		want *int
		got  int
	}{{"env_file", o.expectedEnv, envFiles}, {"label_file", o.expectedLabels, labelFiles}} {
		if check.want != nil && *check.want != check.got {
			return fail(fmt.Errorf("%s reference count: expected %d, got %d; verify profiles and Compose rendering; no bundle written", check.kind, *check.want, check.got))
		}
	}
	empty := checked+len(b.Resources.Resources) == 0
	if o.strict && (empty || unverified+unresolved > 0 || excluded > 0) {
		if _, err := fmt.Fprintf(errOut, "Strict export stopped: in_scope=%d source_unverified=%d unresolved_names=%d path_excluded=%d. No bundle written. Review exclusions and source paths or omit --strict to inspect a diagnostic bundle.\n", checked+len(b.Resources.Resources), unverified, unresolved, excluded); err != nil {
			return 2
		}
		return 1
	}
	if err := carry.WriteBundle(o.output, b); err != nil {
		return fail(err)
	}
	_, err = fmt.Fprintf(out, "Exported %q: paths=%d source_unverified=%d path_excluded=%d external_resources=%d (not queried) unresolved_names=%d.\nService file references: env_file=%d (optional_absent=%d) label_file=%d. Host devices=%d. Only paths retained by Compose are checked. Build inputs requested: %t. Watch paths requested: %t (watch=%d).\nExport is not verification. Names and paths may be sensitive.\n", o.output, checked, unverified, excluded, len(b.Resources.Resources), unresolved, envFiles, optionalAbsent, labelFiles, devices, o.opts.IncludeBuild, o.opts.IncludeWatch, watches)
	if err != nil {
		return fail(errors.New("cannot write export summary; bundle was already written"))
	}
	next := "Transfer this file, then run compose-carry check on the destination."
	switch {
	case empty:
		next = "No in-scope dependencies to check."
	case unverified+unresolved != 0:
		next = "Run compose-carry inspect to review source issues before transfer."
	case len(b.Resources.Resources) > 0:
		next = "Transfer this file, then run compose-carry check --docker-context NAME on the destination."
	}
	if o.output != "carry.json" && !empty {
		next += " For a custom filename, add --bundle PATH."
	}
	if _, err = fmt.Fprintln(out, next); err != nil {
		return fail(errors.New("cannot write export summary; bundle was already written"))
	}
	return 0
}
