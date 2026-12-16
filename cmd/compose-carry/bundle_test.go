package main

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"testing"
)

func TestEmptyMapOptions(t *testing.T) {
	for _, args := range [][]string{
		{"resources", "--config", "unused", "--docker-context", "default", "--resource-map="},
		{"target", "--manifest", "unused", "--out", "unused", "--path-map="},
		{"check", "--resource-map="}, {"inspect", "--path-map="},
	} {
		var out, stderr bytes.Buffer
		if run(args, &out, &stderr) != 2 || !strings.Contains(stderr.String(), strings.TrimSuffix(args[len(args)-1], "=")+" requires a nonempty value") {
			t.Fatal(args, stderr.String())
		}
	}
}

func TestBundleArguments(t *testing.T) {
	for _, args := range [][]string{{"export", "--help"}, {"check", "--help"}, {"inspect", "--help"}} {
		var out, stderr bytes.Buffer
		if run(args, &out, &stderr) != 0 || !strings.Contains(out.String(), "carry.json") {
			t.Fatal(out.String(), stderr.String())
		}
		if run(args, brokenWriter{}, &stderr) != 2 {
			t.Fatal("ignored help output failure")
		}
	}
	for _, args := range [][]string{{"export", "--unknown=private-value"}, {"check", "extra"}, {"check", "--format", "xml"}, {"export"}} {
		var out, stderr bytes.Buffer
		if run(args, &out, &stderr) != 2 || strings.Contains(stderr.String(), "private-value") {
			t.Fatal(args, stderr.String())
		}
	}
	if runtime.GOOS != "linux" {
		var out, stderr bytes.Buffer
		never := func(context.Context, ...string) ([]byte, error) {
			t.Fatal("queried Docker outside Linux")
			return nil, nil
		}
		if runBundle("check", nil, &out, &stderr, never) != 2 || !strings.Contains(stderr.String(), "requires Linux") {
			t.Fatal(stderr.String())
		}
	}
}
