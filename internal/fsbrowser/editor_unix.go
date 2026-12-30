//go:build !darwin && !windows

package fsbrowser

func defaultEditorLauncherCandidates() []editorLauncherCandidate {
	return []editorLauncherCandidate{
		{
			Launcher: "Visual Studio Code",
			Command:  "code",
			Args:     []string{"--reuse-window"},
		},
		{
			Launcher: "Default application",
			Command:  "xdg-open",
		},
		{
			Launcher: "Default application",
			Command:  "gio",
			Args:     []string{"open"},
		},
	}
}
