package fsbrowser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// OpenWithAffinityStore persists Rizek-local application choices. Implementations
// must match content types exactly; macOS' conformance hierarchy is intentionally
// not used for preferences.
type OpenWithAffinityStore interface {
	ListOpenWithAffinities() ([]OpenWithAffinity, error)
	OpenWithAffinity(contentType string) (string, error)
	SaveOpenWithAffinity(contentType string, applicationID string) error
	DeleteOpenWithAffinity(contentType string) (bool, error)
}

type nativeOpenWithApplication struct {
	ApplicationID      string
	Name               string
	Path               string
	IconDataURL        string
	Identity           os.FileInfo
	ExecutablePath     string
	ExecutableIdentity os.FileInfo
}

type openWithLaunchIndeterminateError struct{ message string }

func (e *openWithLaunchIndeterminateError) Error() string { return e.message }

type openWithFileIdentity struct {
	leaf        os.FileInfo
	target      os.FileInfo
	contentType string
}

type nativeOpenWithChoice struct {
	Application nativeOpenWithApplication
	Remember    bool
	Canceled    bool
}

type openWithProvider interface {
	ContentType(path string) (string, error)
	ContentTypeInfo(identifier string) (OpenWithContentTypeInfo, error)
	ContentTypeForExtension(extension string) (OpenWithContentTypeInfo, error)
	Applications(path string) ([]nativeOpenWithApplication, string, error)
	ApplicationsForContentType(contentType string) ([]nativeOpenWithApplication, string, error)
	Application(applicationID string) (nativeOpenWithApplication, bool, error)
	Open(path string, application nativeOpenWithApplication) error
	Choose(path string, recommended []nativeOpenWithApplication) (nativeOpenWithChoice, error)
	ValidateApplication(path string) (nativeOpenWithApplication, error)
}

func (b *Browser) ListOpenWithAffinities() OpenWithAffinitiesResult {
	result := OpenWithAffinitiesResult{Affinities: []OpenWithAffinityDetail{}}
	if b.openWithAffinityStore == nil {
		result.Error = "Open With preferences are unavailable"
		return result
	}
	affinities, err := b.openWithAffinityStore.ListOpenWithAffinities()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Affinities, result.Warning = b.enrichOpenWithAffinities(affinities)
	return result
}

func (b *Browser) ResolveOpenWithContentTypeForPath(path string) OpenWithContentTypeResult {
	result := OpenWithContentTypeResult{Applications: []OpenWithApplication{}}
	resolvedPath, err := b.validateLocalOpenWithMetadataPath(path)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	contentType, err := b.openWithContentType(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	info, err := b.openWithProvider.ContentTypeInfo(contentType)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.ContentType = info
	return b.openWithContentTypeResult(info)
}

func (b *Browser) ResolveOpenWithContentTypeForExtension(extension string) OpenWithContentTypeResult {
	result := OpenWithContentTypeResult{Applications: []OpenWithApplication{}}
	info, err := b.openWithProvider.ContentTypeForExtension(extension)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	return b.openWithContentTypeResult(info)
}

func (b *Browser) ResolveOpenWithContentTypeIdentifier(identifier string) OpenWithContentTypeResult {
	result := OpenWithContentTypeResult{Applications: []OpenWithApplication{}}
	identifier = strings.TrimSpace(identifier)
	info, err := b.openWithProvider.ContentTypeInfo(identifier)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	return b.openWithContentTypeResult(info)
}

func (b *Browser) SaveOpenWithAffinity(contentType string, applicationID string) OpenWithAffinityMutationResult {
	result := OpenWithAffinityMutationResult{Affinities: []OpenWithAffinityDetail{}}
	contentType = strings.TrimSpace(contentType)
	applicationID = strings.TrimSpace(applicationID)
	if b.openWithAffinityStore == nil {
		result.Error = "Open With preferences are unavailable"
		return result
	}
	if contentType == "" || applicationID == "" {
		result.Error = "content type and application id are required"
		return result
	}
	if _, err := b.openWithProvider.ContentTypeInfo(contentType); err != nil {
		result.Error = err.Error()
		return result
	}
	application, installed, err := b.openWithProvider.Application(applicationID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if !installed {
		result.Error = "the selected application is not currently installed"
		return result
	}
	if strings.TrimSpace(application.ApplicationID) == "" {
		result.Error = "the selected application has no bundle identifier"
		return result
	}
	if err := b.openWithAffinityStore.SaveOpenWithAffinity(contentType, application.ApplicationID); err != nil {
		result.Error = err.Error()
		return result
	}
	b.clearFileIconCache()
	result.Saved = true
	return b.openWithAffinityMutationResult(result)
}

func (b *Browser) DeleteOpenWithAffinity(contentType string) OpenWithAffinityMutationResult {
	result := OpenWithAffinityMutationResult{Affinities: []OpenWithAffinityDetail{}}
	contentType = strings.TrimSpace(contentType)
	if b.openWithAffinityStore == nil {
		result.Error = "Open With preferences are unavailable"
		return result
	}
	if contentType == "" {
		result.Error = "content type is required"
		return result
	}
	deleted, err := b.openWithAffinityStore.DeleteOpenWithAffinity(contentType)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if deleted {
		b.clearFileIconCache()
	}
	result.Deleted = deleted
	return b.openWithAffinityMutationResult(result)
}

func (b *Browser) openWithContentTypeResult(info OpenWithContentTypeInfo) OpenWithContentTypeResult {
	result := OpenWithContentTypeResult{ContentType: info, Applications: []OpenWithApplication{}}
	applications, defaultID, err := b.openWithProvider.ApplicationsForContentType(info.Identifier)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	for _, application := range deduplicateOpenWithApplications(moveOpenWithApplicationFirst(applications, defaultID)) {
		result.Applications = append(result.Applications, openWithApplicationDTO(application, application.ApplicationID == defaultID))
	}
	return result
}

func (b *Browser) openWithAffinityMutationResult(result OpenWithAffinityMutationResult) OpenWithAffinityMutationResult {
	list := b.ListOpenWithAffinities()
	result.Affinities = list.Affinities
	result.Warning = list.Warning
	if result.Error == "" {
		result.Error = list.Error
	}
	return result
}

func (b *Browser) enrichOpenWithAffinities(affinities []OpenWithAffinity) ([]OpenWithAffinityDetail, string) {
	details := make([]OpenWithAffinityDetail, 0, len(affinities))
	warning := ""
	for _, affinity := range affinities {
		contentType := strings.TrimSpace(affinity.ContentTypeIdentifier)
		applicationID := strings.TrimSpace(affinity.ApplicationBundleIdentifier)
		if contentType == "" || applicationID == "" {
			continue
		}
		detail := OpenWithAffinityDetail{ApplicationID: applicationID}
		info, err := b.openWithProvider.ContentTypeInfo(contentType)
		if err != nil {
			detail.ContentType = OpenWithContentTypeInfo{Identifier: contentType, FilenameExtensions: []string{}, MIMETypes: []string{}}
			detail.Warning = err.Error()
			warning = joinOpenWithWarning(warning, err.Error())
		} else {
			detail.ContentType = info
		}
		application, installed, err := b.openWithProvider.Application(applicationID)
		detail.Installed = installed
		switch {
		case err != nil:
			detail.Warning = joinOpenWithWarning(detail.Warning, err.Error())
			warning = joinOpenWithWarning(warning, err.Error())
		case !installed:
			detail.Application = OpenWithApplication{ApplicationID: applicationID, Name: applicationID}
			detail.ApplicationName = applicationID
			detail.Warning = joinOpenWithWarning(detail.Warning, "The saved Open With application is not currently installed")
		default:
			detail.Application = openWithApplicationDTO(application, true)
			detail.ApplicationID = application.ApplicationID
			detail.ApplicationName = application.Name
		}
		details = append(details, detail)
	}
	return details, warning
}

func openWithApplicationDTO(application nativeOpenWithApplication, isDefault bool) OpenWithApplication {
	return OpenWithApplication{
		ApplicationID: application.ApplicationID,
		Name:          application.Name,
		IconDataURL:   application.IconDataURL,
		Default:       isDefault,
	}
}

func (b *Browser) validateLocalOpenWithPath(path string) (string, error) {
	resolvedPath, err := b.validateLocalOpenWithMetadataPath(path)
	if err != nil {
		return resolvedPath, err
	}
	if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
		return resolvedPath, err
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return resolvedPath, errors.New("launch denied: host path launches are disabled in filesystem sandbox")
	}
	return resolvedPath, nil
}

func (b *Browser) validateLocalOpenWithMetadataPath(path string) (string, error) {
	if IsRemotePath(path) || IsArchivePath(path) || IsNetworkPath(path) || isVirtualPathCandidate(path) {
		return strings.TrimSpace(path), errors.New("Open With is only available for local files")
	}
	resolvedPath, err := cleanAbsolutePath(path)
	if err != nil {
		return resolvedPath, err
	}
	if err := b.fileOpsPolicy.CheckRead(resolvedPath); err != nil {
		return resolvedPath, err
	}
	info, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		return resolvedPath, err
	}
	if info.IsDir() {
		return resolvedPath, fmt.Errorf("%s is a directory", resolvedPath)
	}
	if !info.Mode().IsRegular() {
		return resolvedPath, fmt.Errorf("%s is not a regular file", resolvedPath)
	}
	return resolvedPath, nil
}

func (b *Browser) ListOpenWithApplications(path string) OpenWithApplicationsResult {
	result := OpenWithApplicationsResult{Path: strings.TrimSpace(path), Applications: []OpenWithApplication{}}
	resolvedPath, err := b.validateLocalOpenWithPath(path)
	result.Path = resolvedPath
	if err != nil {
		result.Error = err.Error()
		return result
	}
	contentType, err := b.openWithContentType(resolvedPath)
	if err != nil {
		result.Warning = err.Error()
	}
	result.ContentType = contentType
	applications, systemDefaultID, err := b.openWithProvider.Applications(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	affinityID := ""
	if contentType != "" && b.openWithAffinityStore != nil {
		affinityID, err = b.openWithAffinityStore.OpenWithAffinity(contentType)
		if err != nil {
			result.Warning = joinOpenWithWarning(result.Warning, "Rizek could not read the saved Open With preference: "+err.Error())
			affinityID = ""
		}
	}
	if affinityID != "" {
		affinityApp, installed, resolveErr := b.openWithProvider.Application(affinityID)
		if resolveErr != nil {
			result.Warning = joinOpenWithWarning(result.Warning, resolveErr.Error())
		} else if !installed {
			result.Warning = joinOpenWithWarning(result.Warning, "The saved Open With application is not currently installed")
		} else {
			applications = prependUniqueOpenWithApplication(applications, affinityApp)
		}
	}

	defaultID := systemDefaultID
	if affinityID != "" && hasOpenWithApplication(applications, affinityID) {
		defaultID = affinityID
	}
	applications = moveOpenWithApplicationFirst(applications, defaultID)
	for _, application := range deduplicateOpenWithApplications(applications) {
		if application.ApplicationID == "" {
			continue
		}
		result.Applications = append(result.Applications, OpenWithApplication{
			ApplicationID: application.ApplicationID,
			Name:          application.Name,
			IconDataURL:   application.IconDataURL,
			Default:       application.ApplicationID == defaultID,
		})
	}
	return result
}

func moveOpenWithApplicationFirst(applications []nativeOpenWithApplication, applicationID string) []nativeOpenWithApplication {
	for _, application := range applications {
		if application.ApplicationID == applicationID {
			return prependUniqueOpenWithApplication(applications, application)
		}
	}
	return applications
}

func (b *Browser) OpenFileWithApplication(path string, applicationID string) OpenWithActionResult {
	result := OpenWithActionResult{Path: strings.TrimSpace(path), ApplicationID: strings.TrimSpace(applicationID)}
	resolvedPath, err := b.validateLocalOpenWithPath(path)
	result.Path = resolvedPath
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if result.ApplicationID == "" {
		result.Error = "application id is required"
		return result
	}
	identity, err := b.captureOpenWithFileIdentity(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	applications := b.ListOpenWithApplications(resolvedPath)
	if applications.Error != "" {
		result.Error = applications.Error
		return result
	}
	if !containsOpenWithApplication(applications.Applications, result.ApplicationID) {
		result.Error = "the application is no longer available for this file"
		return result
	}
	application, installed, err := b.openWithProvider.Application(result.ApplicationID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if !installed {
		result.Error = "the application is no longer installed"
		return result
	}
	if applications.ContentType != identity.contentType {
		result.Error = "the file type changed before it could be opened"
		return result
	}
	if err := b.revalidateOpenWithFileIdentity(resolvedPath, identity); err != nil {
		result.Error = err.Error()
		return result
	}
	if err := b.openWithProvider.Open(resolvedPath, application); err != nil {
		result.Error = err.Error()
		return result
	}
	result.Launcher = application.Name
	result.Launched = true
	result.Warning = applications.Warning
	return result
}

func (b *Browser) OpenFileWithOtherApplication(path string) OpenWithActionResult {
	result := OpenWithActionResult{Path: strings.TrimSpace(path)}
	resolvedPath, err := b.validateLocalOpenWithPath(path)
	result.Path = resolvedPath
	if err != nil {
		result.Error = err.Error()
		return result
	}

	if !b.openWithChooserMutex.TryLock() {
		result.Error = "another Open With chooser is already open"
		return result
	}
	defer b.openWithChooserMutex.Unlock()

	identity, contentTypeErr := b.captureOpenWithFileIdentity(resolvedPath)
	if identity.leaf == nil || identity.target == nil {
		result.Error = contentTypeErr.Error()
		return result
	}
	contentType := identity.contentType
	recommended, _, err := b.openWithProvider.Applications(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	choice, err := b.openWithProvider.Choose(resolvedPath, recommended)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if choice.Canceled {
		result.Canceled = true
		return result
	}
	application, err := chooseOpenWithApplication(b.openWithProvider, choice, recommended)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if contentTypeErr == nil {
		if err := b.revalidateOpenWithContentType(resolvedPath, identity.contentType); err != nil {
			result.Error = err.Error()
			return result
		}
	}
	if err := b.revalidateOpenWithFileStructure(resolvedPath, identity); err != nil {
		result.Error = err.Error()
		return result
	}
	result.ApplicationID = application.ApplicationID
	result.Launcher = application.Name
	if contentTypeErr != nil {
		result.Warning = contentTypeErr.Error()
	}
	if choice.Remember {
		switch {
		case contentType == "":
			result.Warning = joinOpenWithWarning(result.Warning, "Rizek cannot remember an application for an unknown file type")
		case application.ApplicationID == "":
			result.Warning = joinOpenWithWarning(result.Warning, "Rizek cannot remember the selected application because it has no bundle identifier")
		case b.openWithAffinityStore == nil:
			result.Warning = joinOpenWithWarning(result.Warning, "Open With preferences are unavailable")
		default:
			if err := b.openWithAffinityStore.SaveOpenWithAffinity(contentType, application.ApplicationID); err != nil {
				result.Warning = joinOpenWithWarning(result.Warning, "The Open With preference was not saved: "+err.Error())
			} else {
				b.clearFileIconCache()
				result.AffinitySaved = true
			}
		}
	}
	if err := b.openWithProvider.Open(resolvedPath, application); err != nil {
		result.Error = err.Error()
		return result
	}
	result.Launched = true
	return result
}

func chooseOpenWithApplication(provider openWithProvider, choice nativeOpenWithChoice, recommended []nativeOpenWithApplication) (nativeOpenWithApplication, error) {
	for _, application := range recommended {
		if sameOpenWithApplicationPath(choice.Application.Path, application.Path) {
			return application, nil
		}
	}
	return provider.ValidateApplication(choice.Application.Path)
}

func sameOpenWithApplicationPath(left string, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" {
		return false
	}
	leftInfo, leftErr := os.Stat(left)
	rightInfo, rightErr := os.Stat(right)
	if leftErr == nil && rightErr == nil && os.SameFile(leftInfo, rightInfo) {
		return true
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func joinOpenWithWarning(current string, next string) string {
	if strings.TrimSpace(current) == "" {
		return strings.TrimSpace(next)
	}
	if strings.TrimSpace(next) == "" {
		return current
	}
	return current + "; " + strings.TrimSpace(next)
}

func (b *Browser) openWithContentType(path string) (string, error) {
	info, err := b.fileOpsPolicy.Lstat(path)
	if err != nil {
		return "", err
	}
	return b.openWithContentTypeForKnownEntry(path, info.Mode()&os.ModeSymlink != 0)
}

func (b *Browser) openWithContentTypeForKnownEntry(path string, isSymlink bool) (string, error) {
	typePath := path
	var err error
	if isSymlink {
		typePath, err = filepath.EvalSymlinks(path)
		if err != nil {
			return "", err
		}
	}
	return b.openWithProvider.ContentType(typePath)
}

func (b *Browser) captureOpenWithFileIdentity(path string) (openWithFileIdentity, error) {
	if _, err := b.validateLocalOpenWithPath(path); err != nil {
		return openWithFileIdentity{}, err
	}
	leaf, err := b.fileOpsPolicy.Lstat(path)
	if err != nil {
		return openWithFileIdentity{}, err
	}
	target, err := b.fileOpsPolicy.Stat(path)
	if err != nil {
		return openWithFileIdentity{}, err
	}
	contentType, err := b.openWithContentType(path)
	return openWithFileIdentity{leaf: leaf, target: target, contentType: contentType}, err
}

func (b *Browser) revalidateOpenWithFileIdentity(path string, expected openWithFileIdentity) error {
	if err := b.revalidateOpenWithContentType(path, expected.contentType); err != nil {
		return err
	}
	return b.revalidateOpenWithFileStructure(path, expected)
}

func (b *Browser) revalidateOpenWithFileStructure(path string, expected openWithFileIdentity) error {
	if _, err := b.validateLocalOpenWithPath(path); err != nil {
		return err
	}
	leaf, err := b.fileOpsPolicy.Lstat(path)
	if err != nil {
		return err
	}
	target, err := b.fileOpsPolicy.Stat(path)
	if err != nil {
		return err
	}
	if expected.leaf == nil || expected.target == nil || !os.SameFile(expected.leaf, leaf) || !os.SameFile(expected.target, target) {
		return errors.New("the file changed before it could be opened")
	}
	return nil
}

func (b *Browser) revalidateOpenWithContentType(path string, expected string) error {
	contentType, err := b.openWithContentType(path)
	if err != nil {
		return fmt.Errorf("recheck file type: %w", err)
	}
	if contentType != expected {
		return errors.New("the file type changed before it could be opened")
	}
	return nil
}

func prependUniqueOpenWithApplication(applications []nativeOpenWithApplication, application nativeOpenWithApplication) []nativeOpenWithApplication {
	next := []nativeOpenWithApplication{application}
	for _, candidate := range applications {
		if candidate.ApplicationID != application.ApplicationID {
			next = append(next, candidate)
		}
	}
	return next
}

func deduplicateOpenWithApplications(applications []nativeOpenWithApplication) []nativeOpenWithApplication {
	seen := map[string]struct{}{}
	result := make([]nativeOpenWithApplication, 0, len(applications))
	for _, application := range applications {
		id := strings.TrimSpace(application.ApplicationID)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		application.ApplicationID = id
		result = append(result, application)
	}
	return result
}

func hasOpenWithApplication(applications []nativeOpenWithApplication, applicationID string) bool {
	for _, application := range applications {
		if application.ApplicationID == applicationID {
			return true
		}
	}
	return false
}

func containsOpenWithApplication(applications []OpenWithApplication, applicationID string) bool {
	for _, application := range applications {
		if application.ApplicationID == applicationID {
			return true
		}
	}
	return false
}
