package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

type appConfig struct {
	startPath         string
	explicitStartPath bool
	fsMode            fsbrowser.FilesystemMode
	fsSandboxRoot     string
	configDir         string
	fakeNetwork       string
	fakeSFTPRoot      string
}

func loadAppConfigFromEnvAndArgs(env []string, args []string) (appConfig, error) {
	config, err := parseAppConfig(env, args)
	if fakeProvidersAllowed {
		return config, err
	}
	// A normal build must never pretend that a local folder is a server. It
	// refuses to work instead of ignoring the request, so that a test run on
	// the wrong build stops rather than contacting real servers.
	requested := strings.TrimSpace(config.fakeNetwork) != "" || strings.TrimSpace(config.fakeSFTPRoot) != ""
	config.fakeNetwork, config.fakeSFTPRoot = "", ""
	if err == nil && requested {
		err = errors.New("fake SFTP and network locations are only available in rizek_e2e builds")
	}
	return config, err
}

func parseAppConfig(env []string, args []string) (appConfig, error) {
	startPath, explicitStartPath := envValueWithPresence(env, "RIZEK_START_PATH")
	config := appConfig{
		startPath:         startPath,
		explicitStartPath: explicitStartPath,
		fsMode:            fsbrowser.FilesystemMode(envValue(env, "RIZEK_FS_MODE")),
		fsSandboxRoot:     envValue(env, "RIZEK_FS_SANDBOX_ROOT"),
		configDir:         envValue(env, "RIZEK_CONFIG_DIR"),
		fakeNetwork:       envValue(env, "RIZEK_FAKE_NETWORK_LOCATIONS"),
		fakeSFTPRoot:      envValue(env, "RIZEK_FAKE_SFTP_ROOT"),
	}

	for index := 0; index < len(args); index++ {
		arg := args[index]
		name, value, hasInlineValue := strings.Cut(arg, "=")

		switch name {
		case "--rizek-start-path":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.startPath = parsed
			config.explicitStartPath = true
			index = nextIndex
		case "--rizek-fs-mode":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.fsMode = fsbrowser.FilesystemMode(parsed)
			index = nextIndex
		case "--rizek-fs-sandbox-root":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.fsSandboxRoot = parsed
			index = nextIndex
		case "--rizek-config-dir":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.configDir = parsed
			index = nextIndex
		case "--rizek-fake-network-locations":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.fakeNetwork = parsed
			index = nextIndex
		case "--rizek-fake-sftp-root":
			parsed, nextIndex, err := appArgValue(args, index, value, hasInlineValue)
			if err != nil {
				return config, err
			}
			config.fakeSFTPRoot = parsed
			index = nextIndex
		}
	}

	return config, nil
}

func (c appConfig) remoteDialer(policy *fsbrowser.FilesystemPolicy) (fsbrowser.RemoteDialer, error) {
	if strings.TrimSpace(c.fakeSFTPRoot) == "" {
		return nil, nil
	}
	root, err := fsbrowser.ValidateFakeSFTPRoot(policy, c.fakeSFTPRoot)
	if err != nil {
		return nil, err
	}
	return fsbrowser.NewLocalRemoteDialer(root), nil
}

func (c appConfig) filesystemPolicy() (*fsbrowser.FilesystemPolicy, error) {
	return fsbrowser.NewFilesystemPolicy(c.fsMode, c.fsSandboxRoot)
}

func (c appConfig) networkLocationProvider(policy *fsbrowser.FilesystemPolicy) (fsbrowser.NetworkLocationProvider, error) {
	if strings.TrimSpace(c.fakeNetwork) == "" {
		return nil, nil
	}
	provider, err := fsbrowser.NewFakeNetworkLocationProviderFromJSON(c.fakeNetwork)
	if err != nil {
		return nil, err
	}
	if err := fsbrowser.ValidateFakeNetworkMountPaths(policy, provider); err != nil {
		return nil, err
	}
	return provider, nil
}

func (c appConfig) lastPanelPathsEnabled() bool {
	return !c.explicitStartPath &&
		fsbrowser.FilesystemMode(strings.ToLower(strings.TrimSpace(string(c.fsMode)))) != fsbrowser.FilesystemModeSandbox
}

func envValue(env []string, key string) string {
	value, _ := envValueWithPresence(env, key)
	return value
}

func envValueWithPresence(env []string, key string) (string, bool) {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return strings.TrimPrefix(entry, prefix), true
		}
	}
	return "", false
}

func appArgValue(args []string, index int, inlineValue string, hasInlineValue bool) (string, int, error) {
	if hasInlineValue {
		return inlineValue, index, nil
	}
	nextIndex := index + 1
	if nextIndex >= len(args) || strings.HasPrefix(args[nextIndex], "--") {
		return "", index, fmt.Errorf("missing value for %s", args[index])
	}
	return args[nextIndex], nextIndex, nil
}
