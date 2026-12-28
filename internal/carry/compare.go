package carry

import (
	"errors"
	"sort"
)

const Scope = "Listed host paths: existence and type; device nodes also require matching major:minor. Contents, permissions, hardware identity and application readiness are not verified."

type Result struct {
	Dependency Dependency  `json:"dependency"`
	Expected   string      `json:"expected"`
	Source     Observation `json:"source"`
	Target     Observation `json:"target"`
	Status     string      `json:"status"`
	Hint       string      `json:"hint,omitempty"`
	TargetPath string      `json:"target_path"`
}

type Summary struct {
	Matched          int `json:"matched"`
	TargetMissing    int `json:"target_missing"`
	TargetUnexpected int `json:"target_unexpected,omitempty"`
	TypeMismatch     int `json:"type_mismatch"`
	DeviceMismatch   int `json:"device_mismatch,omitempty"`
	SourceUnverified int `json:"source_unverified"`
	TargetUnverified int `json:"target_unverified"`
	Excluded         int `json:"excluded"`
}

type Report struct {
	Summary  Summary  `json:"summary"`
	Scope    string   `json:"scope"`
	Checked  int      `json:"checked"`
	Excluded int      `json:"excluded"`
	ExitCode int      `json:"exit_code"`
	Results  []Result `json:"results"`
}

// targetStatus compares a destination observation to a usable source baseline.
// In particular, only a confirmed missing path satisfies an absent baseline.
func (e Entry) targetStatus() string {
	switch e.Target.State {
	case "missing":
		if e.Expected == "absent" {
			return "matched"
		}
		return "target_missing"
	case "not_directory":
		return "type_mismatch"
	case "observed":
		if e.Expected == "absent" {
			return "target_unexpected"
		}
		if e.Target.Type != e.Expected {
			return "type_mismatch"
		}
		if e.Dependency.Kind == "device" && e.Source.DeviceNumber != e.Target.DeviceNumber {
			return "device_mismatch"
		}
		return "matched"
	default:
		return "target_unverified"
	}
}

func Compare(source, target Snapshot) (Report, error) {
	report := Report{Scope: Scope, Results: []Result{}}
	if err := source.Validate(); err != nil {
		return report, err
	}
	if err := target.Validate(); err != nil {
		return report, err
	}
	if source.Phase != "source" || target.Phase != "target" || len(source.Entries) != len(target.Entries) {
		return report, errors.New("snapshots do not match: phase or dependency set differs")
	}
	targets := map[string]Entry{}
	for _, e := range target.Entries {
		targets[e.Dependency.ID] = e
	}
	for _, s := range source.Entries {
		t, ok := targets[s.Dependency.ID]
		if !ok || s.Dependency != t.Dependency || s.Expected != t.Expected || s.Source != t.Source {
			return Report{}, errors.New("snapshots do not match: dependency or source evidence differs")
		}
		result := Result{Dependency: s.Dependency, Expected: s.Expected, Source: s.Source, Target: *t.Target, TargetPath: t.targetDependency().Path}
		switch {
		case s.Dependency.Kind == "excluded":
			result.Status = "excluded"
			report.Excluded++
		case !s.SourceOK():
			result.Status = "source_unverified"
		default:
			result.Status = t.targetStatus()
		}
		obs := result.Target
		if result.Status == "source_unverified" {
			obs = result.Source
		}
		result.Hint = pathHint(result.Status, result.Dependency, obs)
		switch result.Status {
		case "matched":
			report.Summary.Matched++
		case "target_missing":
			report.Summary.TargetMissing++
		case "target_unexpected":
			report.Summary.TargetUnexpected++
		case "type_mismatch":
			report.Summary.TypeMismatch++
		case "device_mismatch":
			report.Summary.DeviceMismatch++
		case "source_unverified":
			report.Summary.SourceUnverified++
		case "target_unverified":
			report.Summary.TargetUnverified++
		case "excluded":
			report.Summary.Excluded++
		}
		if result.Status != "excluded" {
			report.Checked++
			if result.Status != "matched" {
				report.ExitCode = 1
			}
		}
		report.Results = append(report.Results, result)
	}
	if report.Checked == 0 {
		report.ExitCode = 1
	}
	sort.Slice(report.Results, func(i, j int) bool {
		a, b := report.Results[i].Dependency, report.Results[j].Dependency
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		return a.ID < b.ID
	})
	return report, nil
}
