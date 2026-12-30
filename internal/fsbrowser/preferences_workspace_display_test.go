package fsbrowser

import "testing"

func TestResolveStartupPanelPathsPrecedence(t *testing.T) {
	restored := LastPanelPaths{LeftPath: "/restored-left", RightPath: "/restored-right"}
	for _, test := range []struct {
		name     string
		override bool
		policy   StartupPanelsPolicy
		want     LastPanelPaths
	}{
		{"explicit beats restore", true, StartupPanelsRestore, LastPanelPaths{}},
		{"explicit beats fixed", true, StartupPanelsFixed, LastPanelPaths{}},
		{"explicit beats default", true, StartupPanelsDefault, LastPanelPaths{}},
		{"restore", false, StartupPanelsRestore, restored},
		{"fixed", false, StartupPanelsFixed, LastPanelPaths{LeftPath: "/fixed-left", RightPath: "/fixed-right"}},
		{"application default", false, StartupPanelsDefault, LastPanelPaths{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			preferences := DefaultStartupWorkspacePreferences()
			preferences.StartupPanels = test.policy
			preferences.FixedLeftPath = "/fixed-left"
			preferences.FixedRightPath = "/fixed-right"
			if got := ResolveStartupPanelPaths(test.override, preferences, restored); got != test.want {
				t.Fatalf("resolved paths = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestWorkspaceAndDisplayPreferenceValidation(t *testing.T) {
	startup := DefaultStartupWorkspacePreferences()
	if err := ValidateStartupWorkspacePreferences(startup); err != nil {
		t.Fatalf("default startup preferences: %v", err)
	}
	startup.FramePolicy = "future"
	if err := ValidateStartupWorkspacePreferences(startup); err == nil {
		t.Fatal("expected invalid frame policy to fail")
	}

	display := DefaultPanelsDisplayPreferences()
	if err := ValidatePanelsDisplayPreferences(display); err != nil {
		t.Fatalf("default display preferences: %v", err)
	}
	display.FileSizeStyle = "custom"
	if err := ValidatePanelsDisplayPreferences(display); err == nil {
		t.Fatal("expected custom file-size style to fail")
	}
}
