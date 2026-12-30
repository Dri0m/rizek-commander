//go:build !rizek_e2e

package main

import "github.com/Dri0m/rizek-commander/internal/fsbrowser"

func configureE2ETrash(*fsbrowser.BrowserOptions, string) {}
