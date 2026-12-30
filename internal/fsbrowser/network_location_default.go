//go:build !darwin

package fsbrowser

func newNetworkLocationProvider(VolumeProvider) NetworkLocationProvider {
	return emptyNetworkLocationProvider{}
}
