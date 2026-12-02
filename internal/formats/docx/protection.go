package docx

import "strings"

func documentProtection(settings *node, err error) Protection {
	if err != nil {
		return ProtectionReadOnly
	}
	if settings == nil {
		return ""
	}
	if settings.has("writeProtection") || countChild(settings, "documentProtection") > 1 {
		return ProtectionReadOnly
	}
	for _, setting := range settings.children {
		if !setting.is("documentProtection") && setting.has("documentProtection") {
			return ProtectionReadOnly
		}
	}
	lock := settings.child("documentProtection")
	if lock == nil {
		return ""
	}
	if len(lock.children) != 0 || strings.TrimSpace(lock.text.String()) != "" {
		return ProtectionReadOnly
	}
	// Word can enforce the lock when enforcement is omitted. Explicitly
	// disabled restrictions remain part of the package without limiting edits.
	switch lock.attr("enforcement") {
	case "0", "false", "off":
		return ""
	case "", "1", "true", "on":
	default:
		return ProtectionReadOnly
	}
	// Foloom cannot currently apply a distinct style permission policy.
	switch lock.attr("formatting") {
	case "", "0", "false", "off":
	default:
		return ProtectionReadOnly
	}
	switch lock.attr("edit") {
	case "none":
		return ""
	case "comments":
		return ProtectionComments
	case "trackedChanges":
		return ProtectionTrackedChanges
	case "forms":
		return ProtectionForms
	default:
		return ProtectionReadOnly
	}
}

func (mode Protection) allows(operation string) bool {
	switch mode {
	case "":
		return true
	case ProtectionComments:
		switch operation {
		case "add_comment", "reply_comment", "resolve_comment", "reopen_comment":
			return true
		}
	case ProtectionTrackedChanges:
		switch operation {
		case "track_run_text", "track_run_bold", "track_run_format", "track_paragraph_alignment", "track_paragraph_break", "track_paragraph_merge":
			return true
		}
	}
	return false
}
