package carry

// Only fixed guidance is returned: never echo command output, file values or
// untrusted metadata into a shell command.
func pathHint(status string, d Dependency, obs Observation) string {
	if d.Kind == "device" {
		switch status {
		case "target_missing":
			return "Check that the device and driver are available on the destination host; use --move or --path-map if its path changed."
		case "device_mismatch":
			return "The device major:minor numbers differ. Check the mapping and driver; numbering can change between hosts. Verify hardware identity separately."
		case "type_mismatch":
			return "Check the destination path and its parents. The same kind of device node (character or block) is required."
		case "source_unverified":
			if obs.State == "observed" || obs.State == "missing" || obs.State == "special" {
				return "Check the source device and driver. Only individual character or block nodes are checked, not directories of devices."
			}
		}
	}
	switch status {
	case "excluded":
		return "Review separately: this reference is outside host path checks."
	case "target_missing":
		return "Transfer the missing item or correct its destination with --move or --path-map."
	case "target_unexpected":
		return "The source had no optional file. Check whether the extra destination item changes the service environment."
	case "type_mismatch":
		return "Check the mapped path and parent directories; the required file or directory type differs."
	case "source_unverified", "target_unverified":
		switch obs.State {
		case "symlink":
			return "A path component is a symlink. Check the real location; links are not followed."
		case "permission_denied":
			return "Check directory traversal permissions for the scanning user."
		case "missing":
			return "Restore the missing source item or correct the Compose path, then export again."
		case "not_directory":
			return "A parent component is not a directory. Check the path and its parents."
		case "invalid_path":
			return "Render variables and use a canonical absolute Linux path on the source."
		case "special":
			return "Special files are outside regular file and directory checks. Review this item separately."
		case "observed":
			return "The source type conflicts with the declaration. Fix the path and export again."
		default:
			return "Check the filesystem and retry; an unreadable path is not proof of absence."
		}
	}
	return ""
}
