package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/565431hzhang/compose-carry/internal/carry"
)

func writePathHint(out io.Writer, hint string) error {
	if hint == "" {
		return nil
	}
	_, err := fmt.Fprintln(out, "  hint:", hint)
	return err
}

func writeInspection(out io.Writer, view carry.Inspection, format string) error {
	if format == "json" {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(view)
	}
	s := view.Summary
	if _, err := fmt.Fprintf(out, "OFFLINE PREVIEW — saved source observations; destination not checked.\nPaths: source_ok=%d optional_absent=%d source_unverified=%d excluded=%d\nExternal resources: total=%d unresolved_names=%d\n", s.SourceOK, s.OptionalAbsent, s.SourceUnverified, s.Excluded, s.ExternalResources, s.UnresolvedNames); err != nil {
		return err
	}
	for _, p := range view.Paths {
		d := p.Dependency
		if _, err := fmt.Fprintf(out, "path %-18s service=%q kind=%s ref=%q source_path=%q target_path=%q expected=%s source=%s/%s\n", p.Status, d.Service, d.Kind, d.Reference, d.Path, p.TargetPath, p.Expected, p.Source.State, p.Source.Type); err != nil {
			return err
		}
		if err := writePathHint(out, p.Hint); err != nil {
			return err
		}
	}
	for _, r := range view.Resources {
		refs, _ := json.Marshal(r.References)
		if _, err := fmt.Fprintf(out, "resource %-15s kind=%s name=%q checked_name=%q references=%s\n", r.Status, r.Kind, r.Name, r.CheckedName, refs); err != nil {
			return err
		}
	}
	if s.SourceOK+s.OptionalAbsent+s.SourceUnverified+s.ExternalResources == 0 {
		_, err := fmt.Fprintln(out, "No in-scope dependencies to check.")
		return err
	}
	if s.SourceUnverified+s.UnresolvedNames > 0 {
		_, err := fmt.Fprintln(out, "Review source issues and export a new bundle before checking the destination.")
		return err
	}
	return nil
}
