package fsbrowser

func defaultFileLauncherCandidates() []fileLauncherCandidate {
	return []fileLauncherCandidate{
		{
			Launcher: "Default application",
			Command:  "open",
		},
	}
}
