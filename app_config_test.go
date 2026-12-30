package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestLoadAppConfigUsesEnvDefaults(t *testing.T) {
	root := t.TempDir()
	startPath := filepath.Join(root, "start")
	sandboxRoot := filepath.Join(root, "sandbox")

	config, err := parseAppConfig([]string{
		"RIZEK_START_PATH=" + startPath,
		"RIZEK_FS_MODE=sandbox",
		"RIZEK_FS_SANDBOX_ROOT=" + sandboxRoot,
		"RIZEK_CONFIG_DIR=" + filepath.Join(root, "config"),
		`RIZEK_FAKE_NETWORK_LOCATIONS=[{"name":"NAS","url":"smb://nas.local/Public","mountPath":"` + startPath + `"}]`,
	}, nil)
	if err != nil {
		t.Fatalf("expected env config to parse: %v", err)
	}

	if config.startPath != startPath {
		t.Fatalf("expected start path %q, got %q", startPath, config.startPath)
	}
	if !config.explicitStartPath {
		t.Fatal("expected env start path to be tracked as explicit")
	}
	if config.fsMode != fsbrowser.FilesystemModeSandbox {
		t.Fatalf("expected sandbox mode, got %q", config.fsMode)
	}
	if config.fsSandboxRoot != sandboxRoot {
		t.Fatalf("expected sandbox root %q, got %q", sandboxRoot, config.fsSandboxRoot)
	}
	if config.configDir != filepath.Join(root, "config") {
		t.Fatalf("expected config dir %q, got %q", filepath.Join(root, "config"), config.configDir)
	}
	if config.fakeNetwork == "" {
		t.Fatal("expected fake network config from env")
	}
}

func TestLoadAppConfigAppArgsOverrideEnv(t *testing.T) {
	envRoot := t.TempDir()
	argRoot := t.TempDir()

	config, err := parseAppConfig([]string{
		"RIZEK_START_PATH=" + filepath.Join(envRoot, "start"),
		"RIZEK_FS_MODE=normal",
		"RIZEK_FS_SANDBOX_ROOT=" + filepath.Join(envRoot, "sandbox"),
		"RIZEK_CONFIG_DIR=" + filepath.Join(envRoot, "config"),
	}, []string{
		"--rizek-start-path", filepath.Join(argRoot, "start"),
		"--rizek-fs-mode=sandbox",
		"--rizek-fs-sandbox-root", argRoot,
		"--rizek-config-dir=" + filepath.Join(argRoot, "config"),
		`--rizek-fake-network-locations=[{"name":"NAS","url":"smb://nas.local/Public","mountPath":"` + argRoot + `"}]`,
	})
	if err != nil {
		t.Fatalf("expected app args to parse: %v", err)
	}

	if config.startPath != filepath.Join(argRoot, "start") {
		t.Fatalf("expected app arg start path, got %q", config.startPath)
	}
	if !config.explicitStartPath {
		t.Fatal("expected app arg start path to be tracked as explicit")
	}
	if config.fsMode != fsbrowser.FilesystemModeSandbox {
		t.Fatalf("expected app arg sandbox mode, got %q", config.fsMode)
	}
	if config.fsSandboxRoot != argRoot {
		t.Fatalf("expected app arg sandbox root, got %q", config.fsSandboxRoot)
	}
	if config.configDir != filepath.Join(argRoot, "config") {
		t.Fatalf("expected app arg config dir, got %q", config.configDir)
	}
	if config.fakeNetwork == "" || config.fakeNetwork == `[]` {
		t.Fatalf("expected fake network app arg, got %q", config.fakeNetwork)
	}
}

func TestLoadAppConfigRejectsMissingAppArgValue(t *testing.T) {
	_, err := loadAppConfigFromEnvAndArgs(nil, []string{"--rizek-fs-mode"})
	if err == nil {
		t.Fatal("expected missing app arg value to fail")
	}
}

func TestLoadAppConfigTracksExplicitEmptyStartPath(t *testing.T) {
	envConfig, err := loadAppConfigFromEnvAndArgs([]string{"RIZEK_START_PATH="}, nil)
	if err != nil {
		t.Fatalf("expected empty env start path to parse: %v", err)
	}
	if !envConfig.explicitStartPath || envConfig.startPath != "" {
		t.Fatalf("expected explicit empty env start path, got path=%q explicit=%v", envConfig.startPath, envConfig.explicitStartPath)
	}

	argConfig, err := loadAppConfigFromEnvAndArgs(nil, []string{"--rizek-start-path="})
	if err != nil {
		t.Fatalf("expected empty arg start path to parse: %v", err)
	}
	if !argConfig.explicitStartPath || argConfig.startPath != "" {
		t.Fatalf("expected explicit empty arg start path, got path=%q explicit=%v", argConfig.startPath, argConfig.explicitStartPath)
	}
}

func TestAppConfigLastPanelPathsEnabled(t *testing.T) {
	if !((appConfig{}).lastPanelPathsEnabled()) {
		t.Fatal("expected last panel paths to be enabled by default")
	}
	if (appConfig{explicitStartPath: true}).lastPanelPathsEnabled() {
		t.Fatal("expected explicit start path to disable last panel paths")
	}
	if (appConfig{fsMode: fsbrowser.FilesystemModeSandbox}).lastPanelPathsEnabled() {
		t.Fatal("expected sandbox mode to disable last panel paths")
	}
	if (appConfig{fsMode: fsbrowser.FilesystemMode(" SANDBOX ")}).lastPanelPathsEnabled() {
		t.Fatal("expected normalized sandbox mode to disable last panel paths")
	}
}

func TestAppConfigCreatesSandboxPolicy(t *testing.T) {
	root := t.TempDir()
	config := appConfig{
		fsMode:        fsbrowser.FilesystemModeSandbox,
		fsSandboxRoot: root,
	}

	policy, err := config.filesystemPolicy()
	if err != nil {
		t.Fatalf("expected sandbox policy: %v", err)
	}
	defer func() {
		if err := policy.Close(); err != nil {
			t.Fatalf("close policy: %v", err)
		}
	}()

	if policy.Mode() != fsbrowser.FilesystemModeSandbox {
		t.Fatalf("expected sandbox policy, got %q", policy.Mode())
	}
	if policy.SandboxRoot() != root {
		t.Fatalf("expected sandbox root %q, got %q", root, policy.SandboxRoot())
	}
}

func TestAppConfigCreatesValidatedFakeNetworkProvider(t *testing.T) {
	root := t.TempDir()
	mountPath := filepath.Join(root, "fake-network", "Public")
	if err := os.MkdirAll(mountPath, 0o755); err != nil {
		t.Fatalf("mkdir fake mount: %v", err)
	}
	config := appConfig{
		fsMode:        fsbrowser.FilesystemModeSandbox,
		fsSandboxRoot: root,
		fakeNetwork:   `[{"name":"Public","url":"smb://nas.local/Public","mountPath":"` + mountPath + `"}]`,
	}
	policy, err := config.filesystemPolicy()
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	defer policy.Close()

	provider, err := config.networkLocationProvider(policy)
	if err != nil {
		t.Fatalf("fake network provider: %v", err)
	}
	if provider == nil || !provider.AllowSandboxNetwork() {
		t.Fatalf("expected sandbox-capable fake provider, got %#v", provider)
	}
}

func TestAppConfigRejectsFakeNetworkOutsideSandbox(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	config := appConfig{
		fsMode:        fsbrowser.FilesystemModeSandbox,
		fsSandboxRoot: root,
		fakeNetwork:   `[{"name":"Outside","url":"smb://nas.local/Outside","mountPath":"` + outside + `"}]`,
	}
	policy, err := config.filesystemPolicy()
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	defer policy.Close()

	if _, err := config.networkLocationProvider(policy); err == nil {
		t.Fatal("expected fake network provider outside sandbox to be rejected")
	}
}

func TestAppConfigRejectsFakeNetworkCredentials(t *testing.T) {
	root := t.TempDir()
	mountPath := filepath.Join(root, "fake-network", "Public")
	if err := os.MkdirAll(mountPath, 0o755); err != nil {
		t.Fatalf("mkdir fake mount: %v", err)
	}
	config := appConfig{
		fsMode:        fsbrowser.FilesystemModeSandbox,
		fsSandboxRoot: root,
		fakeNetwork:   `[{"name":"Public","url":"smb://user:secret@nas.local/Public","mountPath":"` + mountPath + `"}]`,
	}
	policy, err := config.filesystemPolicy()
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	defer policy.Close()

	if _, err := config.networkLocationProvider(policy); err == nil {
		t.Fatal("expected fake network URL with credentials to be rejected")
	}
}

func TestNewAppInvalidFakeNetworkConfigFailsClosed(t *testing.T) {
	root := t.TempDir()
	configDir := filepath.Join(root, "config")
	t.Setenv("RIZEK_FS_MODE", "sandbox")
	t.Setenv("RIZEK_FS_SANDBOX_ROOT", root)
	t.Setenv("RIZEK_CONFIG_DIR", configDir)
	t.Setenv("RIZEK_START_PATH", root)
	t.Setenv("RIZEK_FAKE_NETWORK_LOCATIONS", `[{"name":"Public","url":"smb://user:secret@nas.local/Public","mountPath":"`+root+`"}]`)

	app := NewApp()
	defer app.browser.Close()

	result := app.CreateDirectory(root, "blocked")
	want := "smb url must not include credentials"
	if !fakeProvidersAllowed {
		want = "only available in rizek_e2e builds"
	}
	if !strings.Contains(result.Error, want) {
		t.Fatalf("expected invalid fake network config to fail closed, got %#v", result)
	}
	opened := app.OpenDirectory(fsbrowser.DirectoryOpenRequest{
		RequestID: "invalid-network-config",
		Path:      fsbrowser.NetworkRootPath,
		Sort: fsbrowser.VirtualResultSort{
			Column:    string(fsbrowser.SortName),
			Direction: string(fsbrowser.SortAscending),
		},
	})
	if opened.Error != "" || opened.Listing == nil || len(opened.Listing.Entries) != 0 {
		t.Fatalf("expected invalid fake network config to disable network provider, got %#v", opened)
	}
	if _, err := os.Stat(filepath.Join(root, "blocked")); !os.IsNotExist(err) {
		t.Fatalf("readonly fail-closed app unexpectedly created directory, stat err=%v", err)
	}
}

// Whatever keeps the app from starting correctly also has to keep it away
// from servers: the read-only policy covers local files only.
func TestNewAppConfigErrorRefusesSFTP(t *testing.T) {
	for name, env := range map[string][2]string{
		"bad mode":  {"RIZEK_FS_MODE", "nonsense"},
		"fake SFTP": {"RIZEK_FAKE_SFTP_ROOT", "relative/path"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RIZEK_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
			t.Setenv(env[0], env[1])
			app := NewApp()
			defer app.browser.Close()
			result := app.browser.OpenSFTPSession(context.Background(), fsbrowser.SFTPProfile{
				ID: "test", Name: "Test", Host: "127.0.0.1", Port: 1, Username: "user", AuthMethod: fsbrowser.SFTPAuthPassword,
			}, fsbrowser.SFTPSecrets{Password: "secret"}, fsbrowser.SFTPConnectRequest{})
			if !strings.Contains(result.Error, "SFTP is unavailable") {
				t.Fatalf("connect = %#v", result)
			}
		})
	}
}
