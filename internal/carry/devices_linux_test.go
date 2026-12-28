package carry

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDeviceScan(t *testing.T) {
	dev := dependency("app", "device", "devices[0]", "/dev/null")
	bind := dependency("app", "bind", "volumes[0]", dev.Path)
	for _, deps := range [][]Dependency{{dev, bind}, {bind, dev}} {
		s, err := Source(deps)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range s.Entries {
			if e.Dependency.Kind == "device" {
				if !e.SourceOK() || e.Expected != "char_device" || e.Source.DeviceNumber != "1:3" {
					t.Fatal(e)
				}
			} else if e.SourceOK() || e.Source != (Observation{State: "special", Type: "unknown"}) {
				t.Fatal("device leaked into regular bind evidence", e)
			}
		}
	}
	s, err := Source([]Dependency{dev})
	if err != nil || SnapshotExitCode(s) != 0 {
		t.Fatal(s, err)
	}
	root := t.TempDir()
	link, fifo := filepath.Join(root, "link"), filepath.Join(root, "pipe")
	if err := os.Symlink(dev.Path, link); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, status string }{
		{dev.Path, "matched"}, {"/dev/zero", "device_mismatch"}, {link, "target_unverified"},
		{fifo, "target_unverified"}, {root, "type_mismatch"}, {filepath.Join(root, "absent"), "target_missing"},
	} {
		target, err := TargetWithPaths(s, map[string]string{dev.Path: tc.path})
		if err != nil {
			t.Fatal(tc, err)
		}
		r, err := Compare(s, target)
		if err != nil || r.Results[0].Status != tc.status || r.Results[0].TargetPath != tc.path {
			t.Fatal(tc, r, err)
		}
	}
}

func TestLinuxDeviceNumbers(t *testing.T) {
	// No privileged mknod or physical disk is needed to exercise a block
	// device and the high bits of Linux's split minor number encoding.
	if got := deviceObservation(syscall.S_IFBLK, 0x123abc45); got.Type != "block_device" || got.DeviceNumber != "2748:74565" {
		t.Fatal(got)
	}
}
