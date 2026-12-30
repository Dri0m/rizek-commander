package fsbrowser

func defaultFileLauncherCandidates() []fileLauncherCandidate {
	return []fileLauncherCandidate{
		{
			Launcher: "Default application",
			Command:  "rundll32.exe",
			Args:     []string{"url.dll,FileProtocolHandler"},
		},
	}
}
