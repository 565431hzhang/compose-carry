package main

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

// Only --config opts into stream input. Bundles, maps and snapshots are files.
func readConfig(path string) ([]byte, error) {
	if path != "-" {
		return carry.ReadInput(path)
	}
	return readConfigStream(os.Stdin)
}

func readConfigStream(in io.Reader) ([]byte, error) {
	data, err := carry.ReadLimited(in)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("no Compose JSON on stdin; pipe docker compose config --no-env-resolution --format json to --config -")
	}
	return data, nil
}
