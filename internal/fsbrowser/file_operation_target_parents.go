package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// targetParentDepthLimit bounds how many missing levels one operation creates.
const targetParentDepthLimit = 64

// targetParentMode is the mode of a created target ancestor; nothing is
// copied onto it.
const targetParentMode fs.FileMode = 0o755

// plannedTargetParent is a missing ancestor of the operation target. The plan
// lists them outermost first and execution creates exactly those.
type plannedTargetParent struct {
	Endpoint plannedCopyEndpoint
	Display  string
}

// planTargetParents returns the missing directories up to and including
// directory. An existing ancestor may be a symlink to a directory, as before;
// a missing level is never created through one that appears later.
func (b *Browser) planTargetParents(ctx context.Context, directory plannedCopyEndpoint, display string) ([]plannedTargetParent, error) {
	var missing []plannedTargetParent
	current, currentDisplay := directory, display
	for depth := 0; ; depth++ {
		if depth > targetParentDepthLimit {
			return nil, fmt.Errorf("target folder is nested too deeply to create: %s", display)
		}
		info, err := b.copyEndpointStat(ctx, current, currentDisplay)
		if err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("target parent is not a folder: %s", currentDisplay)
			}
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("inspect target parent %s: %w", currentDisplay, redactCopyEndpointError(current, err))
		}
		if _, lstatErr := b.copyEndpointLstat(ctx, current, currentDisplay); lstatErr == nil {
			return nil, fmt.Errorf("target parent is a broken link: %s", currentDisplay)
		}
		missing = append([]plannedTargetParent{{Endpoint: current, Display: currentDisplay}}, missing...)
		parent := copyEndpointDir(current, currentDisplay)
		parentDisplay := copyEndpointDisplay(parent, copyDisplayDir(currentDisplay))
		if copyEndpointsEqual(parent, parentDisplay, current, currentDisplay) {
			return nil, fmt.Errorf("target parent does not exist: %s", display)
		}
		current, currentDisplay = parent, parentDisplay
	}
	if len(missing) == 0 {
		return nil, nil
	}
	first := missing[0]
	if !first.Endpoint.isRemote() {
		// A mistyped volume name must not become a folder on the boot disk.
		if err := refuseVolumesFirstLevel(first.Display); err != nil {
			return nil, err
		}
		// The rest lies below this one, which execution checks level by level.
		if err := b.fileOpsPolicy.CheckCreate(first.Display); err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// refuseVolumesFirstLevel keeps a mistyped volume name from becoming a folder
// on the boot disk. The default volume is case-insensitive.
func refuseVolumesFirstLevel(path string) error {
	if strings.EqualFold(filepath.Dir(filepath.Clean(path)), "/Volumes") {
		return fmt.Errorf("refusing to create a folder directly under /Volumes; is the volume mounted? %s", path)
	}
	return nil
}

// checkCreateTargetFolder authorizes creating a local target folder whose
// missing ancestors, if any, are parents.
func (b *Browser) checkCreateTargetFolder(parents []plannedTargetParent, target string) error {
	if len(parents) == 0 {
		if err := refuseVolumesFirstLevel(target); err != nil {
			return err
		}
	}
	return b.fileOpsPolicy.CheckCreate(targetParentPolicyPath(parents, target))
}

// targetParentPolicyPath is the path planning authorizes in place of a target
// whose parents do not exist yet.
func targetParentPolicyPath(parents []plannedTargetParent, target string) string {
	if len(parents) > 0 {
		return parents[0].Display
	}
	return target
}

// createTargetParents creates the planned ancestors one level at a time. A
// level that appeared since planning is accepted only as a real directory.
func (b *Browser) createTargetParents(ctx context.Context, session *fileOperationSession, parents []plannedTargetParent, ops operationFileOps) error {
	if len(parents) > 0 && b.localCopyHooks.beforeTargetParents != nil {
		b.localCopyHooks.beforeTargetParents()
	}
	for _, parent := range parents {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		err := b.copyEndpointMkdir(ctx, parent.Endpoint, parent.Display, targetParentMode, ops)
		if err == nil {
			shown := parent.Display
			if parent.Endpoint.isRemote() {
				shown = parent.Endpoint.RemotePath
			}
			session.noteCreatedTargetParent(shown)
			continue
		}
		// Lstat: a link that appeared here is not followed.
		info, lstatErr := b.copyEndpointLstat(ctx, parent.Endpoint, parent.Display)
		if lstatErr == nil && info.IsDir() {
			continue
		}
		return fmt.Errorf("create target folder %s: %w", parent.Display, redactCopyEndpointError(parent.Endpoint, err))
	}
	return nil
}

func (session *fileOperationSession) noteCreatedTargetParent(display string) {
	session.mu.Lock()
	session.createdTargetParents = append(session.createdTargetParents, display)
	session.mu.Unlock()
}

// createdTargetParentsMessage names the created ancestors in the result, so a
// mistyped target is visible. Callers hold session.mu.
func (session *fileOperationSession) createdTargetParentsMessage() string {
	created := session.createdTargetParents
	switch len(created) {
	case 0:
		return ""
	case 1:
		return "Created folder " + created[0] + "."
	}
	shown := created
	if len(shown) > 3 {
		shown = append([]string{created[0], "…"}, created[len(created)-1])
	}
	return fmt.Sprintf("Created %d folders: %s.", len(created), strings.Join(shown, ", "))
}
