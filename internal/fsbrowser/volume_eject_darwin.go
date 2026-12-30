//go:build darwin

package fsbrowser

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

func defaultVolumeEjectRunner(ctx context.Context, mountPath string) error {
	plan := darwinVolumeEjectPlan(mountPath)
	output, err := exec.CommandContext(ctx, plan.command, plan.args...).CombinedOutput()
	if err != nil {
		if detail := strings.TrimSpace(string(output)); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
	}
	return err
}

type volumeEjectCommandPlan struct {
	command string
	args    []string
}

func darwinVolumeEjectPlan(mountPath string) volumeEjectCommandPlan {
	cleanPath := filepath.Clean(mountPath)
	records, err := platformMountRecords()
	if err != nil {
		return diskutilEjectPlan(cleanPath)
	}
	return darwinVolumeEjectPlanForRecords(cleanPath, records)
}

func darwinVolumeEjectPlanForRecords(mountPath string, records []mountRecord) volumeEjectCommandPlan {
	cleanPath := filepath.Clean(mountPath)
	for _, record := range records {
		if filepath.Clean(record.path) == cleanPath && record.kind.network() {
			return volumeEjectCommandPlan{command: "diskutil", args: []string{"unmount", cleanPath}}
		}
	}
	return diskutilEjectPlan(cleanPath)
}

func diskutilEjectPlan(mountPath string) volumeEjectCommandPlan {
	return volumeEjectCommandPlan{command: "diskutil", args: []string{"eject", mountPath}}
}
