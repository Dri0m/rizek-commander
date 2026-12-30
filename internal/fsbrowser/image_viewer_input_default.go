//go:build !darwin

package fsbrowser

func SetImageViewerNativeInput(bool) bool { return false }
