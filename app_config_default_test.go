//go:build !rizek_e2e

package main

import "testing"

func TestNormalBuildRefusesFakeProviders(t *testing.T) {
	for _, request := range []struct{ env, args []string }{
		{env: []string{"RIZEK_FAKE_SFTP_ROOT=/tmp"}},
		{env: []string{"RIZEK_FAKE_NETWORK_LOCATIONS=[]"}},
		{args: []string{"--rizek-fake-sftp-root=/tmp"}},
		{args: []string{"--rizek-fake-network-locations", "[]"}},
		{env: []string{"RIZEK_FAKE_SFTP_ROOT=/tmp"}, args: []string{"--rizek-fs-mode"}},
	} {
		config, err := loadAppConfigFromEnvAndArgs(request.env, request.args)
		if err == nil || config.fakeSFTPRoot != "" || config.fakeNetwork != "" {
			t.Errorf("%v %v: config %#v, error %v", request.env, request.args, config, err)
		}
	}
	if _, err := loadAppConfigFromEnvAndArgs([]string{"RIZEK_FAKE_SFTP_ROOT= ", "RIZEK_FAKE_NETWORK_LOCATIONS="}, nil); err != nil {
		t.Errorf("blank values: %v", err)
	}
}
