package fsbrowser

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// MultiRenameOptions is the bounded v1 rename language. Masks are evaluated
// independently for the base name and extension, then the optional replacement
// and case conversion are applied.
type MultiRenameOptions struct {
	NameMask      string                 `json:"nameMask"`
	ExtensionMask string                 `json:"extensionMask"`
	Replacement   MultiRenameReplacement `json:"replacement"`
	NameCase      string                 `json:"nameCase"`
	ExtensionCase string                 `json:"extensionCase"`
	Counter       MultiRenameCounter     `json:"counter"`
}

type MultiRenameReplacement struct {
	Enabled           bool   `json:"enabled"`
	Find              string `json:"find"`
	Replace           string `json:"replace"`
	RegularExpression bool   `json:"regularExpression"`
	CaseSensitive     bool   `json:"caseSensitive"`
	ReplaceAll        bool   `json:"replaceAll"`
	Scope             string `json:"scope"`
}

type MultiRenameCounter struct {
	Start     int64 `json:"start"`
	Step      int64 `json:"step"`
	Padding   int   `json:"padding"`
	PerParent bool  `json:"perParent"`
}

type MultiRenamePreset struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Options MultiRenameOptions `json:"options"`
	Builtin bool               `json:"builtin,omitempty"`
}

type MultiRenamePreferences struct {
	Presets          []MultiRenamePreset `json:"presets"`
	LastUsed         MultiRenameOptions  `json:"lastUsed"`
	SelectedPresetID string              `json:"selectedPresetId,omitempty"`
}

type MultiRenamePreferencesResult struct {
	Preferences MultiRenamePreferences `json:"preferences"`
	Error       string                 `json:"error,omitempty"`
}

type MultiRenamePreviewRequest struct {
	Entries       []FileEntry        `json:"entries"`
	Options       MultiRenameOptions `json:"options"`
	ExcludedPaths []string           `json:"excludedPaths,omitempty"`
	NowUnixMillis int64              `json:"nowUnixMillis,omitempty"`
}

type MultiRenamePreviewStatus string

const (
	multiRenameSelectionLimit                                = 10_000
	multiRenameRemoteSelectionLimit                          = 1_000
	MultiRenamePreviewReady         MultiRenamePreviewStatus = "ready"
	MultiRenamePreviewUnchanged     MultiRenamePreviewStatus = "unchanged"
	MultiRenamePreviewExcluded      MultiRenamePreviewStatus = "excluded"
	MultiRenamePreviewInvalid       MultiRenamePreviewStatus = "invalid"
	MultiRenamePreviewCollision     MultiRenamePreviewStatus = "collision"
	MultiRenamePreviewUnsupported   MultiRenamePreviewStatus = "unsupported"
)

type MultiRenamePreviewRow struct {
	Index             int                      `json:"index"`
	Included          bool                     `json:"included"`
	OldPath           string                   `json:"oldPath"`
	OldName           string                   `json:"oldName"`
	NewPath           string                   `json:"newPath"`
	NewName           string                   `json:"newName"`
	ParentPath        string                   `json:"parentPath"`
	DisplayParentPath string                   `json:"displayParentPath,omitempty"`
	IsDir             bool                     `json:"isDir"`
	Status            MultiRenamePreviewStatus `json:"status"`
	Message           string                   `json:"message,omitempty"`
	requestedPath     string
}

type MultiRenamePreviewResult struct {
	Rows           []MultiRenamePreviewRow `json:"rows"`
	IncludedCount  int                     `json:"includedCount"`
	ChangedCount   int                     `json:"changedCount"`
	UnchangedCount int                     `json:"unchangedCount"`
	ErrorCount     int                     `json:"errorCount"`
	CanApply       bool                    `json:"canApply"`
	Error          string                  `json:"error,omitempty"`
}

func DefaultMultiRenameOptions() MultiRenameOptions {
	return MultiRenameOptions{
		NameMask: "[N]", ExtensionMask: "[E]",
		Replacement: MultiRenameReplacement{Scope: "name", ReplaceAll: true, CaseSensitive: true},
		NameCase:    "none", ExtensionCase: "none",
		Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 1},
	}
}

// previewMultiRename is side-effect free and backend-owned so the exact same
// token, validation, and collision rules can be reused by Apply.
func previewMultiRename(request MultiRenamePreviewRequest) MultiRenamePreviewResult {
	options := normalizeMultiRenameOptions(request.Options)
	result := MultiRenamePreviewResult{Rows: make([]MultiRenamePreviewRow, len(request.Entries))}
	now := time.Now()
	if request.NowUnixMillis != 0 {
		now = time.UnixMilli(request.NowUnixMillis)
	}
	replacer, err := compileMultiRenameReplacement(options.Replacement)
	if err != nil {
		result.Error = err.Error()
		result.ErrorCount = len(request.Entries)
		for index, entry := range request.Entries {
			result.Rows[index] = baseMultiRenamePreviewRow(index, entry)
			result.Rows[index].Status = MultiRenamePreviewInvalid
			result.Rows[index].Message = err.Error()
		}
		return result
	}
	excluded := make(map[string]struct{}, len(request.ExcludedPaths))
	for _, value := range request.ExcludedPaths {
		excluded[TrimPathStart(value)] = struct{}{}
	}
	parentCounters := make(map[string]int64)
	globalCounter := options.Counter.Start
	for index, entry := range request.Entries {
		row := baseMultiRenamePreviewRow(index, entry)
		result.Rows[index] = row
		if _, ok := excluded[entry.Path]; ok {
			result.Rows[index].Included = false
			result.Rows[index].Status = MultiRenamePreviewExcluded
			continue
		}
		result.IncludedCount++
		if entry.IsParent || FileKind(entry.Kind) == FileKindNetworkLocation || LocationKind(entry.LocationKind) == LocationKindArchive || IsArchivePath(entry.Path) || IsNetworkPath(entry.Path) {
			result.Rows[index].Status = MultiRenamePreviewUnsupported
			result.Rows[index].Message = "This location cannot be renamed."
			result.ErrorCount++
			continue
		}
		counter := globalCounter
		parentKey := multiRenameParentPath(entry)
		if options.Counter.PerParent {
			if value, ok := parentCounters[parentKey]; ok {
				counter = value
			} else {
				counter = options.Counter.Start
			}
			parentCounters[parentKey] = counter + options.Counter.Step
		} else {
			globalCounter += options.Counter.Step
		}
		baseName, extension := multiRenameNameParts(entry)
		context := multiRenameTokenContext{entry: entry, baseName: baseName, extension: extension, counter: counter, options: options, now: now}
		newBase, tokenErr := expandMultiRenameMask(options.NameMask, context)
		if tokenErr == nil {
			newBase, tokenErr = replacer.apply(newBase, "name")
		}
		newExtension := ""
		if tokenErr == nil && !entry.IsDir {
			newExtension, tokenErr = expandMultiRenameMask(options.ExtensionMask, context)
			if tokenErr == nil {
				newExtension, tokenErr = replacer.apply(newExtension, "extension")
			}
		}
		if tokenErr != nil {
			result.Rows[index].Status = MultiRenamePreviewInvalid
			result.Rows[index].Message = tokenErr.Error()
			result.ErrorCount++
			continue
		}
		newBase = convertMultiRenameCase(newBase, options.NameCase)
		newExtension = convertMultiRenameCase(newExtension, options.ExtensionCase)
		newName := newBase
		if newExtension != "" && !entry.IsDir {
			newName += "." + strings.TrimPrefix(newExtension, ".")
		}
		newPath, pathErr := multiRenameTargetPath(entry.Path, newName)
		result.Rows[index].NewName = newName
		result.Rows[index].NewPath = newPath
		result.Rows[index].requestedPath = newPath
		if pathErr != nil {
			result.Rows[index].Status = MultiRenamePreviewInvalid
			result.Rows[index].Message = pathErr.Error()
			result.ErrorCount++
			continue
		}
		if multiRenamePathsEqual(entry.Path, newPath) {
			result.Rows[index].Status = MultiRenamePreviewUnchanged
			result.UnchangedCount++
			continue
		}
		result.Rows[index].Status = MultiRenamePreviewReady
		result.ChangedCount++
	}
	rewriteMultiRenameDescendantTargets(&result)
	detectMultiRenamePlanCollisions(&result)
	result.CanApply = result.IncludedCount > 0 && result.ChangedCount > 0 && result.ErrorCount == 0
	return result
}

func normalizeMultiRenameOptions(options MultiRenameOptions) MultiRenameOptions {
	if options.NameMask == "" {
		options.NameMask = "[N]"
	}
	if options.ExtensionMask == "" {
		options.ExtensionMask = "[E]"
	}
	if options.Counter.Step == 0 {
		options.Counter.Step = 1
	}
	if options.Counter.Padding < 1 {
		options.Counter.Padding = 1
	}
	if options.Counter.Padding > 18 {
		options.Counter.Padding = 18
	}
	if options.Replacement.Scope == "" {
		options.Replacement.Scope = "name"
	}
	return options
}

func baseMultiRenamePreviewRow(index int, entry FileEntry) MultiRenamePreviewRow {
	return MultiRenamePreviewRow{Index: index, Included: true, OldPath: entry.Path, OldName: entry.Name, NewPath: entry.Path, NewName: entry.Name, ParentPath: multiRenameParentPath(entry), DisplayParentPath: entry.DisplayParentPath, IsDir: entry.IsDir, Status: MultiRenamePreviewReady}
}

func multiRenameParentPath(entry FileEntry) string {
	if strings.TrimSpace(entry.ParentPath) != "" {
		return entry.ParentPath
	}
	if IsRemotePath(entry.Path) {
		if sessionID, remotePath, err := decodeRemotePath(entry.Path); err == nil {
			return encodeRemotePath(sessionID, path.Dir(remotePath))
		}
	}
	return filepath.Dir(entry.Path)
}

func multiRenameNameParts(entry FileEntry) (string, string) {
	if entry.IsDir {
		return entry.Name, ""
	}
	extension := strings.TrimPrefix(entry.Extension, ".")
	if extension == "" {
		return entry.Name, ""
	}
	suffix := "." + extension
	if strings.HasSuffix(entry.Name, suffix) {
		return strings.TrimSuffix(entry.Name, suffix), extension
	}
	return entry.Name, extension
}

type multiRenameTokenContext struct {
	entry     FileEntry
	baseName  string
	extension string
	counter   int64
	options   MultiRenameOptions
	now       time.Time
}

var multiRenameTokenPattern = regexp.MustCompile(`\[([^\[\]]+)\]`)

func expandMultiRenameMask(mask string, context multiRenameTokenContext) (string, error) {
	leftSentinel, rightSentinel := "\x00LBRACKET\x00", "\x00RBRACKET\x00"
	input := strings.ReplaceAll(strings.ReplaceAll(mask, "[[", leftSentinel), "]]", rightSentinel)
	var expansionErr error
	result := multiRenameTokenPattern.ReplaceAllStringFunc(input, func(raw string) string {
		if expansionErr != nil {
			return ""
		}
		token := strings.TrimSpace(raw[1 : len(raw)-1])
		upper := strings.ToUpper(token)
		switch upper {
		case "N":
			return context.baseName
		case "E":
			return context.extension
		case "C":
			return formatMultiRenameCounter(context.counter, context.options.Counter.Padding)
		case "P":
			return multiRenameParentName(context.entry, 1)
		}
		if strings.HasPrefix(upper, "P") {
			level, err := strconv.Atoi(strings.TrimSpace(token[1:]))
			if err == nil && level >= 1 {
				return multiRenameParentName(context.entry, level)
			}
		}
		parts := strings.SplitN(token, ":", 2)
		if len(parts) == 2 {
			var value time.Time
			switch strings.ToUpper(strings.TrimSpace(parts[0])) {
			case "MOD", "MODIFIED":
				value = time.UnixMilli(context.entry.ModifiedUnixMillis)
			case "CREATED":
				if context.entry.Metadata.Available&FileEntryMetadataCreated == 0 {
					expansionErr = errors.New("created date is unavailable")
					return ""
				}
				value = time.UnixMilli(context.entry.Metadata.CreatedUnixMillis)
			case "NOW", "DATE":
				value = context.now
			default:
				expansionErr = fmt.Errorf("unknown token %s", raw)
				return ""
			}
			return value.Format(multiRenameDateLayout(parts[1]))
		}
		expansionErr = fmt.Errorf("unknown token %s", raw)
		return ""
	})
	if expansionErr != nil {
		return "", expansionErr
	}
	return strings.ReplaceAll(strings.ReplaceAll(result, leftSentinel, "["), rightSentinel, "]"), nil
}

func formatMultiRenameCounter(value int64, padding int) string {
	if value < 0 {
		return "-" + fmt.Sprintf("%0*d", padding, -value)
	}
	return fmt.Sprintf("%0*d", padding, value)
}

func multiRenameParentName(entry FileEntry, level int) string {
	parent := multiRenameParentPath(entry)
	for index := 1; index < level; index++ {
		if IsRemotePath(parent) {
			sessionID, remotePath, err := decodeRemotePath(parent)
			if err != nil {
				return ""
			}
			parent = encodeRemotePath(sessionID, path.Dir(remotePath))
		} else {
			parent = filepath.Dir(parent)
		}
	}
	if IsRemotePath(parent) {
		_, remotePath, err := decodeRemotePath(parent)
		if err != nil || remotePath == "/" {
			return ""
		}
		return path.Base(remotePath)
	}
	return filepath.Base(parent)
}

func multiRenameDateLayout(pattern string) string {
	replacer := strings.NewReplacer("yyyy", "2006", "yy", "06", "MM", "01", "dd", "02", "HH", "15", "mm", "04", "ss", "05")
	return replacer.Replace(pattern)
}

type multiRenameReplacer struct {
	options MultiRenameReplacement
	pattern *regexp.Regexp
	literal bool
}

func compileMultiRenameReplacement(options MultiRenameReplacement) (multiRenameReplacer, error) {
	result := multiRenameReplacer{options: options}
	if !options.Enabled || options.Find == "" {
		return result, nil
	}
	pattern := options.Find
	if !options.RegularExpression {
		result.literal = true
		pattern = regexp.QuoteMeta(pattern)
	}
	if !options.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return result, fmt.Errorf("invalid regular expression: %w", err)
	}
	result.pattern = compiled
	return result, nil
}

func (r multiRenameReplacer) apply(value, scope string) (string, error) {
	if !r.options.Enabled || r.pattern == nil || (r.options.Scope != scope && r.options.Scope != "both") {
		return value, nil
	}
	if r.literal {
		if r.options.CaseSensitive {
			limit := 1
			if r.options.ReplaceAll {
				limit = -1
			}
			return strings.Replace(value, r.options.Find, r.options.Replace, limit), nil
		}
		if r.options.ReplaceAll {
			return r.pattern.ReplaceAllStringFunc(value, func(string) string { return r.options.Replace }), nil
		}
		location := r.pattern.FindStringIndex(value)
		if location == nil {
			return value, nil
		}
		return value[:location[0]] + r.options.Replace + value[location[1]:], nil
	}
	if r.options.ReplaceAll {
		return r.pattern.ReplaceAllString(value, r.options.Replace), nil
	}
	location := r.pattern.FindStringSubmatchIndex(value)
	if location == nil {
		return value, nil
	}
	destination := append([]byte{}, value[:location[0]]...)
	destination = r.pattern.ExpandString(destination, r.options.Replace, value, location)
	return string(destination) + value[location[1]:], nil
}

func convertMultiRenameCase(value, mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "lower":
		return strings.ToLower(value)
	case "upper":
		return strings.ToUpper(value)
	case "title":
		runes := []rune(strings.ToLower(value))
		atWordStart := true
		for index, r := range runes {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				if atWordStart {
					runes[index] = unicode.ToTitle(r)
				}
				atWordStart = false
			} else {
				atWordStart = true
			}
		}
		return string(runes)
	case "sentence":
		runes := []rune(strings.ToLower(value))
		for index, r := range runes {
			if unicode.IsLetter(r) {
				runes[index] = unicode.ToUpper(r)
				break
			}
		}
		return string(runes)
	default:
		return value
	}
}

func multiRenameTargetPath(sourcePath, name string) (string, error) {
	if IsRemotePath(sourcePath) {
		if err := validateRemoteChildName(name); err != nil {
			return "", err
		}
		sessionID, remotePath, err := decodeRemotePath(sourcePath)
		if err != nil {
			return "", err
		}
		return encodeRemotePath(sessionID, remoteJoin(path.Dir(remotePath), name)), nil
	}
	return renameTargetPath(sourcePath, name)
}

func multiRenamePathsEqual(left, right string) bool {
	if IsRemotePath(left) || IsRemotePath(right) {
		return left == right
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func detectMultiRenamePlanCollisions(result *MultiRenamePreviewResult) {
	targetRows := make(map[string][]int)
	for index, row := range result.Rows {
		if !row.Included || row.Status != MultiRenamePreviewReady {
			continue
		}
		key := row.NewPath
		if !IsRemotePath(key) {
			key = filepath.Clean(key)
			if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
				key = strings.ToLower(key)
			}
		}
		targetRows[key] = append(targetRows[key], index)
	}
	for _, indexes := range targetRows {
		if len(indexes) < 2 {
			continue
		}
		for _, index := range indexes {
			if result.Rows[index].Status == MultiRenamePreviewReady {
				result.Rows[index].Status = MultiRenamePreviewCollision
				result.Rows[index].Message = "More than one item would have the same name."
				result.ErrorCount++
				result.ChangedCount--
			}
		}
	}
}

func rewriteMultiRenameDescendantTargets(result *MultiRenamePreviewResult) {
	type directoryRename struct {
		oldPath string
		newPath string
		depth   int
	}
	directories := make([]directoryRename, 0)
	for _, row := range result.Rows {
		if row.Included && row.IsDir && row.Status == MultiRenamePreviewReady {
			directories = append(directories, directoryRename{oldPath: row.OldPath, newPath: row.requestedPath, depth: multiRenamePathDepth(row.OldPath)})
		}
	}
	// Resolve selected directory destinations from the outermost ancestor to
	// the innermost so each mapping already contains its final parent spelling.
	slices.SortStableFunc(directories, func(left, right directoryRename) int { return left.depth - right.depth })
	directoryIndexes := make(map[string]int, len(directories))
	for index := range directories {
		directoryIndexes[directories[index].oldPath] = index
	}
	for index := range directories {
		ancestorPath, ok := multiRenamePathParent(directories[index].oldPath)
		for ok {
			if ancestor, selected := directoryIndexes[ancestorPath]; selected {
				if rewritten, rewrittenOK := rewriteMultiRenamePathUnder(directories[index].newPath, directories[ancestor].oldPath, directories[ancestor].newPath); rewrittenOK {
					directories[index].newPath = rewritten
				}
				break
			}
			ancestorPath, ok = multiRenamePathParent(ancestorPath)
		}
	}
	for index := range result.Rows {
		row := &result.Rows[index]
		if !row.Included || (row.Status != MultiRenamePreviewReady && row.Status != MultiRenamePreviewUnchanged) {
			continue
		}
		candidate := row.requestedPath
		// The nearest selected ancestor is sufficient because its resolved target
		// already includes all selected ancestors above it.
		ancestorPath, ok := multiRenamePathParent(row.OldPath)
		for ok {
			if directoryIndex, selected := directoryIndexes[ancestorPath]; selected {
				directory := directories[directoryIndex]
				if rewritten, rewrittenOK := rewriteMultiRenamePathUnder(candidate, directory.oldPath, directory.newPath); rewrittenOK {
					candidate = rewritten
				}
				break
			}
			ancestorPath, ok = multiRenamePathParent(ancestorPath)
		}
		row.NewPath = candidate
	}
}

func multiRenamePathParent(value string) (string, bool) {
	if IsRemotePath(value) {
		sessionID, remotePath, err := decodeRemotePath(value)
		if err != nil {
			return "", false
		}
		parent := path.Dir(remotePath)
		if parent == remotePath {
			return "", false
		}
		return encodeRemotePath(sessionID, parent), true
	}
	cleaned := filepath.Clean(value)
	parent := filepath.Dir(cleaned)
	if parent == cleaned {
		return "", false
	}
	return parent, true
}

func rewriteMultiRenamePathUnder(value, oldAncestor, newAncestor string) (string, bool) {
	if IsRemotePath(value) || IsRemotePath(oldAncestor) || IsRemotePath(newAncestor) {
		valueSession, valuePath, valueErr := decodeRemotePath(value)
		oldSession, oldPath, oldErr := decodeRemotePath(oldAncestor)
		newSession, newPath, newErr := decodeRemotePath(newAncestor)
		if valueErr != nil || oldErr != nil || newErr != nil || valueSession != oldSession || valueSession != newSession || valuePath == oldPath {
			return value, false
		}
		relative := strings.TrimPrefix(valuePath, oldPath+"/")
		if relative == valuePath {
			return value, false
		}
		return encodeRemotePath(valueSession, remoteJoin(newPath, relative)), true
	}
	cleanValue, cleanOld := filepath.Clean(value), filepath.Clean(oldAncestor)
	if cleanValue == cleanOld {
		return value, false
	}
	relative, err := filepath.Rel(cleanOld, cleanValue)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return value, false
	}
	return filepath.Join(newAncestor, relative), true
}

func multiRenamePathDepth(value string) int {
	if IsRemotePath(value) {
		_, remotePath, err := decodeRemotePath(value)
		if err == nil {
			return len(strings.Split(strings.Trim(remotePath, "/"), "/"))
		}
	}
	return len(strings.Split(filepath.Clean(value), string(filepath.Separator)))
}
