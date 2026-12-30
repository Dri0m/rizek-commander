//go:build !darwin && !windows

package fsbrowser

func defaultFileLauncherCandidates() []fileLauncherCandidate {
	return []fileLauncherCandidate{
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
