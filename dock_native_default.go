//go:build !darwin

package main

func nativeDockSupported() bool { return false }
func installNativeDock()        {}
func updateNativeDock(string)   {}
func uninstallNativeDock()      {}
