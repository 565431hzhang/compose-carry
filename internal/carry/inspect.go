package carry

// Inspection projects a bundle and optional maps without observing the destination.
// Its shape deliberately has no target observations or check exit code.
type Inspection struct {
	Kind      string            `json:"kind"`
	Version   int               `json:"version"`
	Summary   InspectionSummary `json:"summary"`
	Paths     []PlannedPath     `json:"paths"`
	Resources []PlannedResource `json:"resources"`
}

type InspectionSummary struct {
	SourceOK          int `json:"source_ok"`
	OptionalAbsent    int `json:"optional_absent,omitempty"`
	SourceUnverified  int `json:"source_unverified"`
	Excluded          int `json:"excluded"`
	ExternalResources int `json:"external_resources"`
	UnresolvedNames   int `json:"unresolved_names"`
}

type PlannedPath struct {
	Dependency Dependency  `json:"dependency"`
	Expected   string      `json:"expected"`
	Source     Observation `json:"source"`
	Status     string      `json:"status"`
	Hint       string      `json:"hint,omitempty"`
	TargetPath string      `json:"target_path"`
}

type PlannedResource struct {
	Resource
	CheckedName string `json:"checked_name"`
	Status      string `json:"status"`
}

func InspectBundle(b Bundle, paths map[string]string, mapping ResourceMap) (Inspection, error) {
	if err := b.validateMaps(paths, mapping); err != nil {
		return Inspection{}, err
	}
	view := Inspection{
		Kind: "compose-carry.inspect", Version: 1,
		Paths:     make([]PlannedPath, 0, len(b.Paths.Entries)),
		Resources: make([]PlannedResource, 0, len(b.Resources.Resources)),
	}
	for _, e := range b.Paths.Entries {
		p := PlannedPath{Dependency: e.Dependency, Expected: e.Expected, Source: e.Source, TargetPath: mappedPath(e.Dependency, paths)}
		switch {
		case e.Dependency.Kind == "excluded":
			p.Status = "excluded"
			view.Summary.Excluded++
		case e.Expected == "absent":
			p.Status = "optional_absent"
			view.Summary.OptionalAbsent++
		case !e.SourceOK():
			p.Status = "source_unverified"
			view.Summary.SourceUnverified++
		default:
			p.Status = "source_ok"
			view.Summary.SourceOK++
		}
		p.Hint = pathHint(p.Status, p.Dependency, p.Source)
		view.Paths = append(view.Paths, p)
	}
	view.Summary.ExternalResources = len(b.Resources.Resources)
	for _, resource := range b.Resources.Resources {
		r := PlannedResource{Resource: resource, CheckedName: mapping.checkedName(resource), Status: "planned"}
		if UnresolvedName(r.CheckedName) {
			r.Status = "unresolved_name"
			view.Summary.UnresolvedNames++
		}
		view.Resources = append(view.Resources, r)
	}
	return view, nil
}
