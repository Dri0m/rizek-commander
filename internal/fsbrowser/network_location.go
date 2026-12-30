package fsbrowser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	NetworkRootPath = "rizek://network"

	networkVirtualScheme = "rizek"
	networkVirtualHost   = "network"
	networkPathSMB       = "smb"
	networkPathMounted   = "mounted"

	networkListTimeout = 1500 * time.Millisecond
	networkOpenTimeout = 90 * time.Second
)

const networkLocationIconKey = "network:location"

var errNetworkLocationCanceled = errors.New("network location open canceled")

type NetworkLocation struct {
	Name      string
	URL       string
	MountPath string
	Mounted   bool
}

type NetworkLocationProvider interface {
	ListNetworkLocations(context.Context) ([]NetworkLocation, error)
	OpenNetworkLocation(context.Context, NetworkLocation) (NetworkOpenResult, error)
	AllowSandboxNetwork() bool
}

type networkPathKind string

type networkOpenSession struct {
	cancel context.CancelFunc
}

func (b *Browser) ListNetworkDirectory(path string, sortColumn string, sortDirection string) DirectoryListing {
	normalizedPath, ok := normalizeNetworkPath(path)
	if !ok {
		return DirectoryListing{
			Path:         strings.TrimSpace(path),
			LocationKind: string(LocationKindNetwork),
			DisplayPath:  strings.TrimSpace(path),
			Persistable:  false,
			Entries:      make([]FileEntry, 0),
			Error:        networkPathDeniedError("list", path).Error(),
		}
	}
	listing := DirectoryListing{
		Path:         normalizedPath,
		LocationKind: string(LocationKindNetwork),
		DisplayPath:  "Network",
		PathSegments: []PathSegment{{Label: "Network", Target: NetworkRootPath, Root: true}},
		Persistable:  false,
		Entries:      make([]FileEntry, 0),
	}
	if normalizedPath != NetworkRootPath {
		listing.ParentPath = NetworkRootPath
		listing.Error = "network locations are opened by connecting, not listed"
		return listing
	}
	if !b.networkProviderAllowed() {
		return listing
	}

	ctx, cancel := context.WithTimeout(context.Background(), networkListTimeout)
	defer cancel()

	locations, err := b.networkLocationProvider.ListNetworkLocations(ctx)
	if err != nil {
		listing.Error = sanitizeNetworkError(err).Error()
		return listing
	}

	for _, location := range normalizeNetworkLocations(locations) {
		entry, err := fileEntryForNetworkLocation(location)
		if err != nil {
			continue
		}
		listing.Entries = append(listing.Entries, entry)
		listing.DirCount++
	}
	sortEntries(listing.Entries, normalizeSortColumn(sortColumn), normalizeSortDirection(sortDirection))
	return listing
}

func (b *Browser) OpenNetworkLocation(path string) NetworkOpenResult {
	normalizedPath, ok := normalizeNetworkPath(path)
	result := NetworkOpenResult{
		Path:       normalizedPath,
		MountPaths: []string{},
	}
	if !ok {
		result.Path = strings.TrimSpace(path)
		result.Error = networkPathDeniedError("open network location", path).Error()
		return result
	}
	if normalizedPath == NetworkRootPath {
		result.Error = "select a network location to open"
		return result
	}
	if !b.networkProviderAllowed() {
		result.Error = "network locations are unavailable in filesystem sandbox"
		return result
	}

	kind, value, err := decodeNetworkLocationPath(normalizedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if kind == networkPathMounted {
		mountPath, err := b.validateNetworkMountPath(value)
		if err != nil {
			result.Error = err.Error()
			return result
		}
		result.MountPath = mountPath
		result.MountPaths = []string{mountPath}
		return result
	}

	location := NetworkLocation{URL: value}
	ctx, release, err := b.beginNetworkOpen()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer release()

	latestLocation := b.findNetworkLocation(ctx, value)
	if latestLocation.URL != "" {
		location = latestLocation
	}
	if location.MountPath != "" && location.Mounted {
		mountPath, err := b.validateNetworkMountPath(location.MountPath)
		if err != nil {
			result.Error = err.Error()
			return result
		}
		result.MountPath = mountPath
		result.MountPaths = []string{mountPath}
		return result
	}

	openResult, err := b.networkLocationProvider.OpenNetworkLocation(ctx, location)
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, errNetworkLocationCanceled) {
		result.Canceled = true
		return result
	}
	if err != nil {
		result.Error = sanitizeNetworkError(err).Error()
		return result
	}
	if openResult.Canceled {
		result.Canceled = true
		return result
	}

	mountPaths := make([]string, 0, len(openResult.MountPaths)+1)
	if openResult.MountPath != "" {
		mountPaths = append(mountPaths, openResult.MountPath)
	}
	mountPaths = append(mountPaths, openResult.MountPaths...)
	for _, mountPath := range mountPaths {
		validMountPath, err := b.validateNetworkMountPath(mountPath)
		if err != nil {
			result.Error = err.Error()
			return result
		}
		if result.MountPath == "" {
			result.MountPath = validMountPath
		}
		result.MountPaths = appendUniqueString(result.MountPaths, validMountPath)
	}
	if result.MountPath == "" {
		result.Error = "network location did not return a mount path"
	}
	return result
}

func (b *Browser) findNetworkLocation(ctx context.Context, sanitizedURL string) NetworkLocation {
	locations, err := b.networkLocationProvider.ListNetworkLocations(ctx)
	if err != nil {
		return NetworkLocation{}
	}
	for _, location := range normalizeNetworkLocations(locations) {
		if sameNetworkURL(location.URL, sanitizedURL) {
			return location
		}
	}
	return NetworkLocation{}
}

func (b *Browser) beginNetworkOpen() (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), networkOpenTimeout)
	session := &networkOpenSession{cancel: cancel}

	b.networkOpenMutex.Lock()
	if b.networkOpenShutdown {
		b.networkOpenMutex.Unlock()
		cancel()
		return nil, func() {}, errors.New("network location opens are closed")
	}
	if b.networkOpenSessions == nil {
		b.networkOpenSessions = make(map[*networkOpenSession]struct{})
	}
	b.networkOpenSessions[session] = struct{}{}
	b.networkOpenWG.Add(1)
	b.networkOpenMutex.Unlock()

	releaseOnce := sync.Once{}
	release := func() {
		releaseOnce.Do(func() {
			cancel()
			b.networkOpenMutex.Lock()
			delete(b.networkOpenSessions, session)
			b.networkOpenMutex.Unlock()
			b.networkOpenWG.Done()
		})
	}
	return ctx, release, nil
}

func (b *Browser) CloseAllNetworkLocationOpens() {
	b.networkOpenMutex.Lock()
	b.networkOpenShutdown = true
	sessions := make([]*networkOpenSession, 0, len(b.networkOpenSessions))
	for session := range b.networkOpenSessions {
		sessions = append(sessions, session)
	}
	b.networkOpenMutex.Unlock()

	for _, session := range sessions {
		session.cancel()
	}
	b.networkOpenWG.Wait()
}

func (b *Browser) networkProviderAllowed() bool {
	if b.networkLocationProvider == nil {
		return false
	}
	if b.fileOpsPolicy != nil && b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return b.networkLocationProvider.AllowSandboxNetwork()
	}
	return true
}

func (b *Browser) validateNetworkMountPath(path string) (string, error) {
	resolvedPath, err := cleanAbsolutePath(path)
	if err != nil {
		return "", fmt.Errorf("network mount denied: %w", err)
	}
	if err := b.fileOpsPolicy.CheckList(resolvedPath); err != nil {
		return "", fmt.Errorf("network mount denied: %w", err)
	}
	info, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		return "", fmt.Errorf("network mount denied: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("network mount denied: not a directory: %s", resolvedPath)
	}
	return resolvedPath, nil
}

func normalizeNetworkLocations(locations []NetworkLocation) []NetworkLocation {
	type keyedLocation struct {
		location NetworkLocation
		key      string
	}
	byKey := make(map[string]keyedLocation, len(locations))

	for _, location := range locations {
		normalized, key, err := normalizeNetworkLocation(location)
		if err != nil {
			continue
		}
		existing, ok := byKey[key]
		if ok && (!normalized.Mounted || existing.location.Mounted) {
			continue
		}
		byKey[key] = keyedLocation{location: normalized, key: key}
	}

	normalized := make([]NetworkLocation, 0, len(byKey))
	for _, keyed := range byKey {
		normalized = append(normalized, keyed.location)
	}
	sort.SliceStable(normalized, func(i, j int) bool {
		left := strings.ToLower(normalized[i].Name)
		right := strings.ToLower(normalized[j].Name)
		if left == right {
			return strings.ToLower(normalized[i].URL+normalized[i].MountPath) < strings.ToLower(normalized[j].URL+normalized[j].MountPath)
		}
		return left < right
	})
	return normalized
}

func normalizeNetworkLocation(location NetworkLocation) (NetworkLocation, string, error) {
	location.Name = strings.TrimSpace(location.Name)
	location.MountPath = TrimPathStart(location.MountPath)
	if location.URL != "" {
		sanitizedURL, err := sanitizeSMBURL(location.URL)
		if err != nil {
			return NetworkLocation{}, "", err
		}
		location.URL = sanitizedURL
	}
	if location.MountPath != "" {
		resolvedPath, err := cleanAbsolutePath(location.MountPath)
		if err != nil {
			return NetworkLocation{}, "", err
		}
		location.MountPath = resolvedPath
	}
	if location.Name == "" {
		location.Name = networkLocationDisplayName(location)
	}
	switch {
	case location.URL != "":
		return location, "url:" + strings.ToLower(location.URL), nil
	case location.Mounted && location.MountPath != "":
		return location, "mounted:" + strings.ToLower(location.MountPath), nil
	case location.MountPath != "":
		location.Mounted = true
		return location, "mounted:" + strings.ToLower(location.MountPath), nil
	default:
		return NetworkLocation{}, "", errors.New("network location requires url or mount path")
	}
}

func fileEntryForNetworkLocation(location NetworkLocation) (FileEntry, error) {
	networkPath, err := pathForNetworkLocation(location)
	if err != nil {
		return FileEntry{}, err
	}
	return FileEntry{
		Name:         location.Name,
		IconKey:      networkLocationIconKey,
		Kind:         string(FileKindNetworkLocation),
		LocationKind: string(LocationKindNetwork),
		IsDir:        true,
		Path:         networkPath,
	}, nil
}

func pathForNetworkLocation(location NetworkLocation) (string, error) {
	if location.Mounted && location.MountPath != "" {
		return encodeNetworkLocationPath(networkPathMounted, location.MountPath), nil
	}
	if location.URL == "" {
		return "", errors.New("network location has no smb url")
	}
	sanitizedURL, err := sanitizeSMBURL(location.URL)
	if err != nil {
		return "", err
	}
	return encodeNetworkLocationPath(networkPathSMB, sanitizedURL), nil
}

func encodeNetworkLocationPath(kind networkPathKind, value string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(value))
	return NetworkRootPath + "/" + string(kind) + "/" + encoded
}

func decodeNetworkLocationPath(value string) (networkPathKind, string, error) {
	normalizedPath, ok := normalizeNetworkPath(value)
	if !ok || normalizedPath == NetworkRootPath {
		return "", "", networkPathDeniedError("decode network location", value)
	}
	trimmed := strings.TrimPrefix(normalizedPath, NetworkRootPath+"/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid network location path: %s", normalizedPath)
	}
	kind := networkPathKind(parts[0])
	if kind != networkPathSMB && kind != networkPathMounted {
		return "", "", fmt.Errorf("unsupported network location path: %s", normalizedPath)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", fmt.Errorf("invalid network location path: %w", err)
	}
	decodedValue := string(decoded)
	if kind == networkPathSMB {
		sanitizedURL, err := sanitizeSMBURL(decodedValue)
		if err != nil {
			return "", "", err
		}
		decodedValue = sanitizedURL
	}
	return kind, decodedValue, nil
}

func normalizeNetworkPath(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if strings.ToLower(parsed.Scheme) != networkVirtualScheme || strings.ToLower(parsed.Host) != networkVirtualHost {
		return "", false
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	cleanPath := path.Clean(parsed.EscapedPath())
	if cleanPath == "." || cleanPath == "/" {
		return NetworkRootPath, true
	}
	return NetworkRootPath + cleanPath, true
}

func IsNetworkPath(value string) bool {
	_, ok := normalizeNetworkPath(value)
	return ok
}

func isVirtualPathCandidate(value string) bool {
	trimmed := strings.TrimSpace(value)
	parsed, err := url.Parse(trimmed)
	return err == nil && strings.ToLower(parsed.Scheme) == networkVirtualScheme
}

func networkPathDeniedError(operation string, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s denied: path is required", operation)
	}
	return fmt.Errorf("%s denied: virtual network path is not a filesystem path", operation)
}

func virtualPathDeniedError(operation string, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s denied: path is required", operation)
	}
	if IsNetworkPath(trimmed) {
		return networkPathDeniedError(operation, trimmed)
	}
	if IsArchivePath(trimmed) {
		return fmt.Errorf("%s denied: virtual archive path is not a filesystem path", operation)
	}
	return fmt.Errorf("%s denied: virtual path is not a filesystem path", operation)
}

func sanitizeSMBURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errors.New("smb url is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid smb url: %w", err)
	}
	if strings.ToLower(parsed.Scheme) != "smb" {
		return "", fmt.Errorf("unsupported network url scheme %q", parsed.Scheme)
	}
	if parsed.User != nil {
		return "", errors.New("smb url must not include credentials")
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("smb url requires a host")
	}
	parsed.Scheme = "smb"
	parsed.Host = strings.ToLower(parsed.Host)
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.ForceQuery = false
	if parsed.Path == "/" || parsed.Path == "." {
		parsed.Path = ""
	}
	return parsed.String(), nil
}

func sameNetworkURL(left string, right string) bool {
	leftURL, leftErr := sanitizeSMBURL(left)
	rightURL, rightErr := sanitizeSMBURL(right)
	return leftErr == nil && rightErr == nil && strings.EqualFold(leftURL, rightURL)
}

func networkLocationDisplayName(location NetworkLocation) string {
	if location.MountPath != "" {
		return filepath.Base(location.MountPath)
	}
	parsed, err := url.Parse(location.URL)
	if err != nil {
		return location.URL
	}
	host := parsed.Hostname()
	if host == "" {
		host = parsed.Host
	}
	share := strings.Trim(parsed.EscapedPath(), "/")
	if share == "" {
		return host
	}
	segments := strings.Split(share, "/")
	last, err := url.PathUnescape(segments[len(segments)-1])
	if err != nil || last == "" {
		last = segments[len(segments)-1]
	}
	return fmt.Sprintf("%s on %s", last, host)
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func sanitizeNetworkError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	if strings.Contains(strings.ToLower(message), "smb://") {
		return errors.New(redactSMBURLs(message))
	}
	return err
}

func redactSMBURLs(message string) string {
	fields := strings.Fields(message)
	for index, field := range fields {
		if strings.Contains(strings.ToLower(field), "smb://") {
			fields[index] = "smb://<redacted>"
		}
	}
	return strings.Join(fields, " ")
}

type staticNetworkLocationProvider struct {
	locations    []NetworkLocation
	err          error
	openDelay    time.Duration
	allowSandbox bool
}

func NewFakeNetworkLocationProviderFromJSON(value string) (NetworkLocationProvider, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	var locations []NetworkLocation
	if err := json.Unmarshal([]byte(trimmed), &locations); err != nil {
		return nil, fmt.Errorf("parse fake network locations: %w", err)
	}
	normalized, err := normalizeFakeNetworkLocations(locations)
	if err != nil {
		return nil, fmt.Errorf("parse fake network locations: %w", err)
	}
	return &staticNetworkLocationProvider{locations: normalized, allowSandbox: true}, nil
}

func normalizeFakeNetworkLocations(locations []NetworkLocation) ([]NetworkLocation, error) {
	normalized := make([]NetworkLocation, 0, len(locations))
	for _, location := range locations {
		nextLocation, _, err := normalizeNetworkLocation(location)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, nextLocation)
	}
	return normalizeNetworkLocations(normalized), nil
}

func (p *staticNetworkLocationProvider) ListNetworkLocations(ctx context.Context) ([]NetworkLocation, error) {
	if p.err != nil {
		return nil, p.err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	return append([]NetworkLocation(nil), p.locations...), nil
}

func (p *staticNetworkLocationProvider) OpenNetworkLocation(ctx context.Context, location NetworkLocation) (NetworkOpenResult, error) {
	if p.openDelay > 0 {
		timer := time.NewTimer(p.openDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return NetworkOpenResult{Canceled: true}, errNetworkLocationCanceled
		case <-timer.C:
		}
	}
	for _, candidate := range p.locations {
		if location.URL != "" && candidate.URL != "" && sameNetworkURL(candidate.URL, location.URL) {
			return NetworkOpenResult{
				Path:       location.URL,
				MountPath:  candidate.MountPath,
				MountPaths: []string{candidate.MountPath},
			}, nil
		}
		if location.MountPath != "" && candidate.MountPath == location.MountPath {
			return NetworkOpenResult{
				Path:       location.MountPath,
				MountPath:  candidate.MountPath,
				MountPaths: []string{candidate.MountPath},
			}, nil
		}
	}
	return NetworkOpenResult{}, errors.New("network location is no longer available")
}

func (p *staticNetworkLocationProvider) AllowSandboxNetwork() bool {
	return p.allowSandbox
}

type emptyNetworkLocationProvider struct{}

func NewUnavailableNetworkLocationProvider() NetworkLocationProvider {
	return emptyNetworkLocationProvider{}
}

func (emptyNetworkLocationProvider) ListNetworkLocations(context.Context) ([]NetworkLocation, error) {
	return []NetworkLocation{}, nil
}

func (emptyNetworkLocationProvider) OpenNetworkLocation(context.Context, NetworkLocation) (NetworkOpenResult, error) {
	return NetworkOpenResult{}, errors.New("network locations are not configured for this platform")
}

func (emptyNetworkLocationProvider) AllowSandboxNetwork() bool {
	return false
}

func ValidateFakeNetworkMountPaths(policy *FilesystemPolicy, provider NetworkLocationProvider) error {
	if provider == nil {
		return nil
	}
	locations, err := provider.ListNetworkLocations(context.Background())
	if err != nil {
		return err
	}
	for _, location := range locations {
		if strings.TrimSpace(location.MountPath) == "" {
			continue
		}
		resolvedPath, err := cleanAbsolutePath(location.MountPath)
		if err != nil {
			return err
		}
		if policy != nil {
			if err := policy.CheckList(resolvedPath); err != nil {
				return err
			}
		}
		info, err := os.Stat(resolvedPath)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("fake network mount path is not a directory: %s", resolvedPath)
		}
	}
	return nil
}
