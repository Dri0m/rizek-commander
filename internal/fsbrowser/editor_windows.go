package fsbrowser

func defaultEditorLauncherCandidates() []editorLauncherCandidate {
	return []editorLauncherCandidate{
		{
			Launcher: "Visual Studio Code",
			Command:  "code.cmd",
			Args:     []string{"--reuse-window"},
		},
		{
			Launcher: "Default application",
			Command:  "rundll32.exe",
			Args:     []string{"url.dll,FileProtocolHandler"},
		},
	}
}
