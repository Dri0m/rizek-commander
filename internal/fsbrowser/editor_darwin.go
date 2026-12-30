package fsbrowser

func defaultEditorLauncherCandidates() []editorLauncherCandidate {
	return []editorLauncherCandidate{
		{
			Launcher: "Visual Studio Code bundle",
			Command:  "open",
			Args:     []string{"-b", "com.microsoft.VSCode"},
		},
		{
			Launcher: "Visual Studio Code",
			Command:  "open",
			Args:     []string{"-a", "Visual Studio Code"},
		},
		{
			Launcher: "Default text editor",
			Command:  "open",
			Args:     []string{"-t"},
		},
	}
}
