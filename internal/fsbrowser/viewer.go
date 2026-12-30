package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"
	"github.com/pkg/sftp"
)

const (
	FileChunkSize         = 8 * 1024
	ViewerSampleSize      = 64 * 1024
	ViewerDefaultRange    = 64 * 1024
	ViewerMaxRange        = 512 * 1024
	ViewerToolOutputMax   = 4 * 1024 * 1024
	ViewerToolInputMax    = 64 * 1024 * 1024
	viewerHexRowBytes     = 16
	viewerMaxRows         = 600
	viewerMaxTextRowBytes = 512
	fileDescriptionMax    = 16 * 1024
)

const (
	ViewerModeUTF8   = "utf8"
	ViewerModeSyntax = "syntax"
	ViewerModeHex    = "hex"
)

type fileDescriptionRunner func(context.Context, string) (string, error)
type viewerToolRunner func(context.Context, string, string) ([]byte, bool, error)

var errViewerSourceChanged = errors.New("viewer source changed; refresh to reopen it")

type viewerRangeSource interface {
	io.ReaderAt
	io.Closer
	Stat() (os.FileInfo, error)
}

type viewerSourceState struct {
	mutex sync.Mutex
	err   error
}

var viewerToolFallbackDirs = []string{
	"/opt/homebrew/bin",
	"/usr/local/bin",
	"/opt/local/bin",
}

type viewerSession struct {
	ID           string
	Path         string
	TotalBytes   int64
	Mode         string
	Language     string
	Syntax       *viewerSyntaxState
	CleanupPath  string
	Data         []byte
	Release      func() error
	Source       viewerRangeSource
	SourceInfo   os.FileInfo
	SourceRemote bool
	SourceState  *viewerSourceState
	reads        *sync.WaitGroup
}

func (b *Browser) OpenViewer(path string) ViewerOpenResult {
	if IsArchivePath(path) {
		return b.OpenArchiveEntryViewer(path)
	}
	if IsRemotePath(path) {
		return b.OpenRemoteViewer(path)
	}
	resolvedPath, err := cleanAbsolutePath(path)
	result := ViewerOpenResult{
		Path: resolvedPath,
		Mode: ViewerModeHex,
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}

	info, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		if b.isBrokenSymlinkPath(resolvedPath) {
			result.ErrorCode = "broken_symlink"
		}
		result.Error = err.Error()
		return result
	}
	result.TotalBytes = info.Size()
	if info.IsDir() {
		result.ErrorCode = "directory"
		result.Error = fmt.Sprintf("%s is a directory", resolvedPath)
		return result
	}
	if !info.Mode().IsRegular() {
		result.ErrorCode = "non_regular"
		result.Error = fmt.Sprintf("%s is not a regular file", resolvedPath)
		return result
	}
	file, err := b.fileOpsPolicy.Open(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	openedInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		result.Error = err.Error()
		return result
	}
	if !os.SameFile(info, openedInfo) || !sameViewerSourceMetadata(openedInfo, info) {
		_ = file.Close()
		result.ErrorCode = "source_changed"
		result.Error = errViewerSourceChanged.Error()
		return result
	}
	info = openedInfo

	mode := ViewerModeHex
	language := ""
	if info.Size() > 0 {
		sample, sampleErr := readViewerSourceRange(file, info, 0, clampInt64(info.Size(), ViewerSampleSize))
		if errors.Is(sampleErr, errViewerSourceChanged) {
			_ = file.Close()
			result.ErrorCode = "source_changed"
			result.Error = sampleErr.Error()
			return result
		}
		if sampleErr == nil && isUTF8TextSample(sample) {
			mode, language = viewerTextMode(resolvedPath, sample)
		}
	}

	session := b.createViewerSessionWithSource(resolvedPath, info.Size(), mode, language, file, info, false)
	result.SessionID = session.ID
	result.Mode = mode
	result.Language = language
	return result
}

func (b *Browser) OpenRemoteViewer(path string) ViewerOpenResult {
	result := ViewerOpenResult{
		Path: strings.TrimSpace(path),
		Mode: ViewerModeHex,
	}
	session, remotePath, err := b.resolveRemotePath(path)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	info, err := session.Stat(context.Background(), remotePath)
	if err != nil {
		result.Error = redactRemoteError(err).Error()
		return result
	}
	result.Path = encodeRemotePath(session.info.SessionID, remotePath)
	result.TotalBytes = info.Size()
	if info.IsDir() {
		result.ErrorCode = "directory"
		result.Error = fmt.Sprintf("%s is a directory", remotePath)
		return result
	}
	if !info.Mode().IsRegular() {
		result.ErrorCode = "non_regular"
		result.Error = fmt.Sprintf("%s is not a regular file", remotePath)
		return result
	}
	file, err := session.OpenFile(context.Background(), remotePath, os.O_RDONLY, 0)
	if err != nil {
		result.Error = redactRemoteError(err).Error()
		return result
	}
	openedInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		result.Error = redactRemoteError(err).Error()
		return result
	}
	if !sameViewerSourceMetadata(openedInfo, info) {
		_ = file.Close()
		result.ErrorCode = "source_changed"
		result.Error = errViewerSourceChanged.Error()
		return result
	}
	info = openedInfo
	mode := ViewerModeHex
	language := ""
	if info.Size() > 0 {
		sample, sampleErr := readViewerSourceRange(file, info, 0, clampInt64(info.Size(), ViewerSampleSize))
		if sampleErr != nil {
			sampleErr = redactRemoteError(sampleErr)
		}
		if errors.Is(sampleErr, errViewerSourceChanged) {
			_ = file.Close()
			result.ErrorCode = "source_changed"
			result.Error = sampleErr.Error()
			return result
		}
		if sampleErr == nil && isUTF8TextSample(sample) {
			mode, language = viewerTextMode(remotePath, sample)
		}
	}
	viewer := b.createViewerSessionWithSource(result.Path, info.Size(), mode, language, file, info, true)
	result.SessionID = viewer.ID
	result.Mode = mode
	result.Language = language
	return result
}

func (b *Browser) OpenArchiveEntryViewer(path string) (result ViewerOpenResult) {
	result = ViewerOpenResult{
		Path: strings.TrimSpace(path),
		Mode: ViewerModeHex,
	}
	_, node, release, found := b.leaseArchiveBrowseEntryForExistingOwner(path)
	if !found {
		result.ErrorCode = "archive"
		result.Error = b.archiveViewerLeaseError(path)
		return result
	}
	releaseLease := true
	defer func() {
		if releaseLease {
			if releaseErr := release(); releaseErr != nil {
				result.ErrorCode = "cleanup_failed"
				if result.Error == "" {
					result.Error = releaseErr.Error()
				} else {
					result.Error = errors.Join(errors.New(result.Error), releaseErr).Error()
				}
			}
		}
	}()
	if node.Kind == FileKindDirectory {
		result.ErrorCode = "directory"
		result.Error = fmt.Sprintf("%s is a directory", path)
		return result
	}
	if node.Kind != FileKindRegular {
		result.ErrorCode = "non_regular"
		result.Error = fmt.Sprintf("%s is not a regular file", path)
		return result
	}
	if node.Size > b.currentArchiveTemporaryPreferences().ViewerMaxEntryBytes {
		result.ErrorCode = "too_large"
		result.Error = fmt.Sprintf("%s is too large to view from archive", node.Name)
		return result
	}
	sample, err := b.readArchiveEntryRange(path, 0, minInt64(node.Size, ViewerSampleSize))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	mode := ViewerModeHex
	language := ""
	if len(sample) > 0 {
		if isUTF8TextSample(sample) {
			mode, language = viewerTextMode(node.Name, sample)
		}
	}
	viewer := b.createViewerSessionWithRelease(path, node.Size, mode, language, release)
	releaseLease = false
	result.SessionID = viewer.ID
	result.TotalBytes = node.Size
	result.Mode = mode
	result.Language = language
	return result
}

func (b *Browser) archiveViewerLeaseError(value string) string {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return fmt.Sprintf("archive entry not found: %s", value)
	}
	b.archiveBrowseMutex.Lock()
	session := b.archiveBrowseSessions[parsed.SessionID]
	_, closing := b.archiveBrowseClosePending[parsed.SessionID]
	b.archiveBrowseMutex.Unlock()
	if closing {
		return "archive browse session is closing"
	}
	if session == nil {
		return "archive browse session is not open"
	}
	if _, found, err := session.Index.lookup(parsed.EntryPath); err != nil {
		return err.Error()
	} else if !found {
		return fmt.Sprintf("archive entry not found: %s", value)
	}
	return "archive entry could not be leased"
}

func (b *Browser) OpenViewerTool(path string, tool string) ViewerOpenResult {
	if IsRemotePath(path) {
		return b.openRemoteViewerTool(path, tool)
	}
	resolvedPath, err := cleanAbsolutePath(path)
	result := ViewerOpenResult{
		Path: resolvedPath,
		Mode: ViewerModeUTF8,
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}

	taskCtx, releaseTask, err := b.beginToolTask()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer releaseTask()

	ctx, cancel := context.WithTimeout(taskCtx, 10*time.Second)
	defer cancel()

	if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
		if b.isBrokenSymlinkPath(resolvedPath) {
			result.ErrorCode = "broken_symlink"
		}
		result.Error = err.Error()
		return result
	}
	if _, err := b.fileOpsPolicy.Stat(resolvedPath); err != nil {
		if b.isBrokenSymlinkPath(resolvedPath) {
			result.ErrorCode = "broken_symlink"
		}
		result.Error = err.Error()
		return result
	}

	if !isAllowedViewerTool(tool) {
		result.Error = fmt.Sprintf("unsupported viewer tool %q", tool)
		return result
	}
	toolInput, err := b.hostPathForToolInput(ctx, resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer toolInput.Cleanup()

	runner := b.viewerToolRunner
	if runner == nil {
		runner = defaultViewerToolRunner
	}

	output, truncated, runErr := runner(ctx, tool, toolInput.Path)
	output, outputTruncated := capViewerToolOutput(output, ViewerToolOutputMax)
	truncated = truncated || outputTruncated
	if runErr != nil {
		output = viewerToolErrorOutput(tool, runErr, output)
		output, outputTruncated = capViewerToolOutput(output, ViewerToolOutputMax)
		truncated = truncated || outputTruncated
	}
	if len(output) == 0 {
		output = []byte("(no output)\n")
	}
	if toolInput.Notice != "" {
		output = prependViewerToolInputNotice(output, toolInput.Notice)
		output, outputTruncated = capViewerToolOutput(output, ViewerToolOutputMax)
		truncated = truncated || outputTruncated
	}
	if truncated {
		output = appendViewerToolTruncationFooter(output, ViewerToolOutputMax)
	}
	result.ToolOutputTruncated = truncated

	tempRoot, err := b.toolTempDir(ctx)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	tempFile, err := os.CreateTemp(tempRoot, "rizek-viewer-"+tool+"-*.txt")
	if err != nil {
		result.Error = err.Error()
		return result
	}
	tempPath := tempFile.Name()
	_, writeErr := tempFile.Write(output)
	closeErr := tempFile.Close()
	if writeErr != nil {
		_ = os.Remove(tempPath)
		result.Error = writeErr.Error()
		return result
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		result.Error = closeErr.Error()
		return result
	}

	info, err := os.Stat(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		result.Error = err.Error()
		return result
	}

	session := b.createViewerSessionWithCleanup(tempPath, info.Size(), ViewerModeUTF8, tempPath)
	result.SessionID = session.ID
	result.Path = resolvedPath
	result.TotalBytes = info.Size()
	return result
}

func (b *Browser) openRemoteViewerTool(path string, tool string) ViewerOpenResult {
	result := ViewerOpenResult{
		Path: strings.TrimSpace(path),
		Mode: ViewerModeUTF8,
	}
	if !isAllowedViewerTool(tool) {
		result.Error = fmt.Sprintf("unsupported viewer tool %q", tool)
		return result
	}
	taskCtx, releaseTask, err := b.beginToolTask()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer releaseTask()
	ctx, cancel := context.WithTimeout(taskCtx, 30*time.Second)
	defer cancel()
	toolInput, err := b.hostPathForToolInput(ctx, path)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer toolInput.Cleanup()
	runner := b.viewerToolRunner
	if runner == nil {
		runner = defaultViewerToolRunner
	}
	output, truncated, runErr := runner(ctx, tool, toolInput.Path)
	output, outputTruncated := capViewerToolOutput(output, ViewerToolOutputMax)
	truncated = truncated || outputTruncated
	if runErr != nil {
		output = viewerToolErrorOutput(tool, runErr, output)
		output, outputTruncated = capViewerToolOutput(output, ViewerToolOutputMax)
		truncated = truncated || outputTruncated
	}
	if len(output) == 0 {
		output = []byte("(no output)\n")
	}
	if toolInput.Notice != "" {
		output = prependViewerToolInputNotice(output, toolInput.Notice)
		output, outputTruncated = capViewerToolOutput(output, ViewerToolOutputMax)
		truncated = truncated || outputTruncated
	}
	if truncated {
		output = appendViewerToolTruncationFooter(output, ViewerToolOutputMax)
	}
	result.ToolOutputTruncated = truncated
	tempRoot, err := b.toolTempDir(ctx)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	tempFile, err := os.CreateTemp(tempRoot, "rizek-viewer-"+tool+"-*.txt")
	if err != nil {
		result.Error = err.Error()
		return result
	}
	tempPath := tempFile.Name()
	_, writeErr := tempFile.Write(output)
	closeErr := tempFile.Close()
	if writeErr != nil {
		_ = os.Remove(tempPath)
		result.Error = writeErr.Error()
		return result
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		result.Error = closeErr.Error()
		return result
	}
	info, err := os.Stat(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		result.Error = err.Error()
		return result
	}
	viewer := b.createViewerSessionWithCleanup(tempPath, info.Size(), ViewerModeUTF8, tempPath)
	result.SessionID = viewer.ID
	result.TotalBytes = info.Size()
	return result
}

func (b *Browser) ReadViewerRange(sessionID string, offset int64, length int, mode string) ViewerRange {
	viewerMode := normalizeViewerMode(mode)
	if viewerMode == ViewerModeHex {
		return b.ReadViewerHexWindow(sessionID, offset/int64(viewerHexRowBytes), min(viewerMaxRows, max(1, length/viewerHexRowBytes)))
	}
	return b.ReadViewerTextWindow(sessionID, offset, 0, viewerMaxRows, length)
}

func (b *Browser) ReadViewerHexWindow(sessionID string, firstRow int64, rowCount int) (result ViewerRange) {
	session, finishRead, ok := b.beginViewerRead(sessionID)
	if !ok {
		return ViewerRange{
			SessionID: sessionID,
			Mode:      ViewerModeHex,
			ErrorCode: "session",
			Error:     "viewer session is not open",
		}
	}
	defer func() {
		if err := finishRead(); err != nil {
			result.ErrorCode = "cleanup_failed"
			if result.Error == "" {
				result.Error = err.Error()
			} else {
				result.Error = errors.Join(errors.New(result.Error), err).Error()
			}
		}
	}()
	if err := b.validateViewerSessionSource(session); err != nil {
		return viewerSourceErrorRange(session, ViewerModeHex, err)
	}

	totalRows := hexTotalRows(session.TotalBytes)
	firstRow = clampViewerFirstRow(firstRow, totalRows)
	rowCount = clampViewerRowCount(rowCount)
	offset := firstRow * viewerHexRowBytes
	if offset >= session.TotalBytes {
		return ViewerRange{
			SessionID:  session.ID,
			Path:       session.Path,
			Offset:     session.TotalBytes,
			TotalBytes: session.TotalBytes,
			Mode:       ViewerModeHex,
			FirstRow:   totalRows,
			TotalRows:  totalRows,
			Rows:       []ViewerRow{},
		}
	}

	readLength := minInt64(int64(rowCount*viewerHexRowBytes), session.TotalBytes-offset)
	data, err := b.readViewerSessionRange(session, offset, readLength)
	if err != nil {
		return ViewerRange{
			SessionID:  session.ID,
			Path:       session.Path,
			Offset:     offset,
			TotalBytes: session.TotalBytes,
			Mode:       ViewerModeHex,
			FirstRow:   firstRow,
			TotalRows:  totalRows,
			ErrorCode:  viewerSourceErrorCode(err),
			Error:      err.Error(),
		}
	}

	rows := hexRows(data, offset)
	return ViewerRange{
		SessionID:  session.ID,
		Path:       session.Path,
		Offset:     offset,
		BytesRead:  len(data),
		TotalBytes: session.TotalBytes,
		Mode:       ViewerModeHex,
		FirstRow:   firstRow,
		RowCount:   len(rows),
		TotalRows:  totalRows,
		Rows:       rows,
	}
}

func (b *Browser) ReadViewerTextWindow(sessionID string, anchorOffset int64, beforeRows int, afterRows int, maxBytes int) ViewerRange {
	return b.readViewerTextWindow(sessionID, anchorOffset, beforeRows, afterRows, maxBytes, false)
}

// ReadViewerSyntaxWindow is ReadViewerTextWindow with per-row syntax spans for
// sessions whose file matched a language at open.
func (b *Browser) ReadViewerSyntaxWindow(sessionID string, anchorOffset int64, beforeRows int, afterRows int, maxBytes int) ViewerRange {
	result := b.readViewerTextWindow(sessionID, anchorOffset, beforeRows, afterRows, maxBytes, true)
	result.Mode = ViewerModeSyntax
	return result
}

func (b *Browser) readViewerTextWindow(sessionID string, anchorOffset int64, beforeRows int, afterRows int, maxBytes int, syntax bool) (result ViewerRange) {
	session, finishRead, ok := b.beginViewerRead(sessionID)
	if !ok {
		return ViewerRange{
			SessionID: sessionID,
			Mode:      ViewerModeUTF8,
			ErrorCode: "session",
			Error:     "viewer session is not open",
		}
	}
	defer func() {
		if err := finishRead(); err != nil {
			result.ErrorCode = "cleanup_failed"
			if result.Error == "" {
				result.Error = err.Error()
			} else {
				result.Error = errors.Join(errors.New(result.Error), err).Error()
			}
		}
	}()
	if err := b.validateViewerSessionSource(session); err != nil {
		return viewerSourceErrorRange(session, ViewerModeUTF8, err)
	}

	if session.TotalBytes <= 0 {
		return ViewerRange{
			SessionID:  session.ID,
			Path:       session.Path,
			Offset:     0,
			TotalBytes: 0,
			Mode:       ViewerModeUTF8,
			Rows:       []ViewerRow{},
		}
	}

	if anchorOffset < 0 {
		anchorOffset = 0
	}
	if anchorOffset >= session.TotalBytes {
		anchorOffset = session.TotalBytes - 1
	}

	beforeRows = max(0, min(beforeRows, viewerMaxRows-1))
	afterRows = max(1, min(afterRows, viewerMaxRows))
	if beforeRows+afterRows > viewerMaxRows {
		afterRows = viewerMaxRows - beforeRows
	}
	readLength := clampViewerRangeLength(maxBytes)
	readStart := maxInt64(0, anchorOffset-int64(readLength/2))
	if session.TotalBytes-readStart < int64(readLength) && session.TotalBytes > int64(readLength) {
		readStart = session.TotalBytes - int64(readLength)
	}
	data, err := b.readViewerSessionRange(session, readStart, minInt64(int64(readLength)+utf8.UTFMax, session.TotalBytes-readStart))
	if err != nil {
		return ViewerRange{
			SessionID:  session.ID,
			Path:       session.Path,
			Offset:     anchorOffset,
			TotalBytes: session.TotalBytes,
			Mode:       ViewerModeUTF8,
			ErrorCode:  viewerSourceErrorCode(err),
			Error:      err.Error(),
		}
	}

	// The byte window is not rune-aligned: keep cut-off sequences at either
	// end from being reported as invalid bytes.
	if readStart+int64(len(data)) < session.TotalBytes {
		data = trimIncompleteTrailingRune(data)
	}
	if readStart > 0 {
		skip := 0
		for skip < len(data) && skip < utf8.UTFMax && !utf8.RuneStart(data[skip]) {
			skip++
		}
		if skip < utf8.UTFMax {
			data = data[skip:]
			readStart += int64(skip)
		}
	}

	allRows, replacements := utf8DisplayRows(data, readStart)
	if len(allRows) == 0 {
		return ViewerRange{
			SessionID:    session.ID,
			Path:         session.Path,
			Offset:       anchorOffset,
			BytesRead:    len(data),
			TotalBytes:   session.TotalBytes,
			Mode:         ViewerModeUTF8,
			Rows:         []ViewerRow{},
			Replacements: replacements,
		}
	}

	anchorIndex := 0
	for index, row := range allRows {
		if row.Offset <= anchorOffset && anchorOffset < row.Offset+int64(max(1, row.Bytes)) {
			anchorIndex = index
			break
		}
		if row.Offset <= anchorOffset {
			anchorIndex = index
		}
	}
	startIndex := max(0, anchorIndex-beforeRows)
	endIndex := min(len(allRows), max(anchorIndex+1, anchorIndex+afterRows))
	rows := append([]ViewerRow(nil), allRows[startIndex:endIndex]...)
	if syntax {
		applyViewerSyntaxSpans(session.Language, b.viewerSyntaxFileClasses(session), data, readStart, rows)
	}
	displayOffset := rows[0].Offset
	bytesRead := 0
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		bytesRead = int(last.Offset-displayOffset) + last.Bytes
	}
	result = ViewerRange{
		SessionID:    session.ID,
		Path:         session.Path,
		Offset:       displayOffset,
		BytesRead:    bytesRead,
		TotalBytes:   session.TotalBytes,
		Mode:         ViewerModeUTF8,
		Rows:         rows,
		RowCount:     len(rows),
		Replacements: replacements,
	}
	return result
}

func (b *Browser) CloseViewer(sessionID string) error {
	b.viewerSessionMutex.Lock()
	session, ok := b.viewerSessions[sessionID]
	if ok {
		delete(b.viewerSessions, sessionID)
	}
	b.viewerSessionMutex.Unlock()
	// No new read can claim the removed session. Keep its archive/session owner
	// alive until existing reads drain so this close owns the final release.
	var closeErr error
	if session.reads != nil {
		session.reads.Wait()
	}
	if ok && session.Source != nil {
		sourceErr := session.Source.Close()
		if session.SourceRemote && sourceErr != nil {
			sourceErr = redactRemoteError(sourceErr)
		}
		closeErr = errors.Join(closeErr, sourceErr)
	}
	if ok && session.CleanupPath != "" {
		closeErr = errors.Join(closeErr, os.Remove(session.CleanupPath))
	}
	if ok && session.Release != nil {
		closeErr = errors.Join(closeErr, session.Release())
	}
	return closeErr
}

func (b *Browser) closeAllViewers(remoteSessionsClosed bool) error {
	b.viewerSessionMutex.Lock()
	b.viewerClosing = true
	sessions := make([]viewerSession, 0, len(b.viewerSessions))
	for _, session := range b.viewerSessions {
		sessions = append(sessions, session)
	}
	b.viewerSessions = make(map[string]viewerSession)
	b.viewerSessionMutex.Unlock()

	// Session owners remain pinned while reads drain. Browser shutdown closes
	// remote transports before this wait so blocked SFTP reads can unwind;
	// sftp.File.Close cannot interrupt a ReadAt that already holds its read lock.
	b.viewerReadWG.Wait()
	var closeErr error
	for _, session := range sessions {
		if session.Source != nil {
			sourceErr := session.Source.Close()
			if session.SourceRemote && sourceErr != nil {
				if remoteSessionsClosed {
					sourceErr = nil
				} else {
					sourceErr = redactRemoteError(sourceErr)
				}
			}
			closeErr = errors.Join(closeErr, sourceErr)
		}
		if session.CleanupPath != "" {
			closeErr = errors.Join(closeErr, os.Remove(session.CleanupPath))
		}
		if session.Release != nil {
			closeErr = errors.Join(closeErr, session.Release())
		}
	}
	return closeErr
}

// ReadFileChunk is retained for compatibility with older generated bindings.
// New viewer UI should use OpenViewer and ReadViewerRange.
func (b *Browser) ReadFileChunk(path string, offset int64, length int) FileChunk {
	open := b.OpenViewer(path)
	chunk := FileChunk{
		Path:       open.Path,
		Offset:     offset,
		TotalBytes: open.TotalBytes,
		Mode:       "text",
		ErrorCode:  open.ErrorCode,
		Error:      open.Error,
	}
	if open.Error != "" || open.SessionID == "" {
		return chunk
	}
	defer b.CloseViewer(open.SessionID)

	viewerMode := open.Mode
	rangeResult := b.ReadViewerRange(open.SessionID, offset, length, viewerMode)
	chunk.Offset = rangeResult.Offset
	chunk.BytesRead = rangeResult.BytesRead
	chunk.TotalBytes = rangeResult.TotalBytes
	chunk.ErrorCode = rangeResult.ErrorCode
	chunk.Error = rangeResult.Error
	chunk.Truncated = rangeResult.Offset+int64(rangeResult.BytesRead) < rangeResult.TotalBytes
	if viewerMode == ViewerModeHex {
		chunk.Mode = "binary"
		chunk.Content = strings.TrimRight(renderRowsAsText(rangeResult.Rows), "\n")
	} else {
		chunk.Content = strings.TrimRight(renderRowsAsText(rangeResult.Rows), "\n")
	}
	return chunk
}

func (b *Browser) isBrokenSymlinkPath(path string) bool {
	info, err := b.fileOpsPolicy.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink != 0
}

func (b *Browser) DescribeFile(path string) FileDescription {
	if IsRemotePath(path) {
		return b.describeRemoteFile(path)
	}
	resolvedPath, err := cleanAbsolutePath(path)
	description := FileDescription{Path: resolvedPath}
	if err != nil {
		description.Error = err.Error()
		return description
	}

	taskCtx, releaseTask, err := b.beginToolTask()
	if err != nil {
		description.Error = err.Error()
		return description
	}
	defer releaseTask()

	ctx, cancel := context.WithTimeout(taskCtx, 1500*time.Millisecond)
	defer cancel()

	if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
		description.Error = err.Error()
		return description
	}

	runner := b.fileDescriptionRunner
	if runner == nil {
		runner = defaultFileDescriptionRunner
	}
	toolInput, err := b.hostPathForToolInput(ctx, resolvedPath)
	if err != nil {
		description.Error = err.Error()
		return description
	}
	defer toolInput.Cleanup()

	output, err := runner(ctx, toolInput.Path)
	if err != nil {
		description.Error = err.Error()
		return description
	}

	output = strings.TrimSpace(output)
	if toolInput.Notice != "" {
		if output == "" {
			output = toolInput.Notice
		} else {
			output = toolInput.Notice + "\n\n" + output
		}
	}
	if len(output) > fileDescriptionMax {
		output = output[:fileDescriptionMax] + "…"
	}
	description.Description = output
	return description
}

func (b *Browser) describeRemoteFile(path string) FileDescription {
	description := FileDescription{Path: strings.TrimSpace(path)}
	taskCtx, releaseTask, err := b.beginToolTask()
	if err != nil {
		description.Error = err.Error()
		return description
	}
	defer releaseTask()
	ctx, cancel := context.WithTimeout(taskCtx, 30*time.Second)
	defer cancel()
	toolInput, err := b.hostPathForToolInput(ctx, path)
	if err != nil {
		description.Error = err.Error()
		return description
	}
	defer toolInput.Cleanup()
	runner := b.fileDescriptionRunner
	if runner == nil {
		runner = defaultFileDescriptionRunner
	}
	output, err := runner(ctx, toolInput.Path)
	if err != nil {
		description.Error = err.Error()
		return description
	}
	output = strings.TrimSpace(output)
	if toolInput.Notice != "" {
		if output == "" {
			output = toolInput.Notice
		} else {
			output = toolInput.Notice + "\n\n" + output
		}
	}
	if len(output) > fileDescriptionMax {
		output = output[:fileDescriptionMax] + "…"
	}
	description.Description = output
	return description
}

func defaultFileDescriptionRunner(ctx context.Context, path string) (string, error) {
	cmd := exec.CommandContext(ctx, "file", "-b", "--", path)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if detail := strings.TrimSpace(string(exitErr.Stderr)); detail != "" {
				return "", fmt.Errorf("%w: %s", err, detail)
			}
		}
		return "", err
	}
	return string(output), nil
}

type toolInputPath struct {
	Path    string
	Cleanup func()
	Notice  string
}

func (b *Browser) beginToolTask() (context.Context, func(), error) {
	b.toolTaskMutex.Lock()
	defer b.toolTaskMutex.Unlock()

	if b.toolTaskClosing {
		return nil, nil, errors.New("metadata tools are closing")
	}
	if b.toolTaskContext == nil || b.toolTaskCancel == nil {
		b.toolTaskContext, b.toolTaskCancel = context.WithCancel(context.Background())
	}
	ctx, cancel := context.WithCancel(b.toolTaskContext)
	b.toolTaskWG.Add(1)
	var once sync.Once
	release := func() {
		once.Do(func() {
			cancel()
			b.toolTaskWG.Done()
		})
	}
	return ctx, release, nil
}

func (b *Browser) closeAllToolTasks() {
	b.toolTaskMutex.Lock()
	b.toolTaskClosing = true
	cancel := b.toolTaskCancel
	b.toolTaskMutex.Unlock()

	if cancel != nil {
		cancel()
	}
	b.toolTaskWG.Wait()
}

func (b *Browser) removeToolTempRoot() error {
	b.toolTaskMutex.Lock()
	tempRoot := b.toolTempRoot
	b.toolTaskMutex.Unlock()

	if tempRoot == "" {
		return nil
	}
	if err := os.RemoveAll(tempRoot); err != nil {
		return err
	}

	b.toolTaskMutex.Lock()
	if b.toolTempRoot == tempRoot {
		b.toolTempRoot = ""
	}
	b.toolTaskContext = nil
	b.toolTaskCancel = nil
	b.toolTaskMutex.Unlock()
	return nil
}

func (b *Browser) toolTempDir(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	b.toolTaskMutex.Lock()
	defer b.toolTaskMutex.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}
	if b.toolTaskClosing {
		return "", errors.New("metadata tools are closing")
	}
	if b.toolTempRoot != "" {
		return b.toolTempRoot, nil
	}
	tempRoot, err := os.MkdirTemp("", "rizek-tools-*")
	if err != nil {
		return "", err
	}
	b.toolTempRoot = tempRoot
	return tempRoot, nil
}

func (b *Browser) hostPathForToolInput(ctx context.Context, path string) (toolInputPath, error) {
	if err := ctx.Err(); err != nil {
		return toolInputPath{}, err
	}
	if IsRemotePath(path) {
		return b.hostPathForRemoteToolInput(ctx, path)
	}
	if b.fileOpsPolicy.Mode() != FilesystemModeSandbox {
		return toolInputPath{
			Path:    path,
			Cleanup: func() {},
		}, nil
	}

	info, err := b.fileOpsPolicy.Stat(path)
	if err != nil {
		return toolInputPath{}, err
	}
	if info.IsDir() {
		return toolInputPath{}, fmt.Errorf("%s is a directory", path)
	}
	if !info.Mode().IsRegular() {
		return toolInputPath{}, fmt.Errorf("%s is not a regular file", path)
	}
	if err := ctx.Err(); err != nil {
		return toolInputPath{}, err
	}

	source, err := b.fileOpsPolicy.Open(path)
	if err != nil {
		return toolInputPath{}, err
	}
	defer source.Close()

	tempRoot, err := b.toolTempDir(ctx)
	if err != nil {
		return toolInputPath{}, err
	}
	tempFile, err := os.CreateTemp(tempRoot, "rizek-tool-input-*"+filepath.Ext(path))
	if err != nil {
		return toolInputPath{}, err
	}
	tempPath := tempFile.Name()
	writer := &boundedToolInputWriter{
		dst:   tempFile,
		limit: ViewerToolInputMax,
	}
	_, copyErr := streamcopy.Copy(ctx, writer, io.LimitReader(source, ViewerToolInputMax+1), streamcopy.Options{
		BufferSize:  FileChunkSize,
		BeforeChunk: b.toolInputCopyBeforeChunk,
	})
	closeErr := tempFile.Close()
	if copyErr != nil {
		_ = os.Remove(tempPath)
		return toolInputPath{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return toolInputPath{}, closeErr
	}

	notice := ""
	if writer.Truncated() {
		notice = toolInputLimitNotice(maxInt64(info.Size(), writer.BytesRead()))
	}
	return toolInputPath{
		Path: tempPath,
		Cleanup: func() {
			_ = os.Remove(tempPath)
		},
		Notice: notice,
	}, nil
}

func (b *Browser) hostPathForRemoteToolInput(ctx context.Context, value string) (toolInputPath, error) {
	session, remotePath, err := b.resolveRemotePath(value)
	if err != nil {
		return toolInputPath{}, err
	}
	info, err := session.Stat(ctx, remotePath)
	if err != nil {
		return toolInputPath{}, redactRemoteError(err)
	}
	if info.IsDir() {
		return toolInputPath{}, fmt.Errorf("%s is a directory", remotePath)
	}
	if !info.Mode().IsRegular() {
		return toolInputPath{}, fmt.Errorf("%s is not a regular file", remotePath)
	}
	source, err := session.Open(ctx, remotePath)
	if err != nil {
		return toolInputPath{}, redactRemoteError(err)
	}
	defer source.Close()
	tempRoot, err := b.toolTempDir(ctx)
	if err != nil {
		return toolInputPath{}, err
	}
	tempFile, err := os.CreateTemp(tempRoot, "rizek-remote-tool-input-*"+filepath.Ext(remotePath))
	if err != nil {
		return toolInputPath{}, err
	}
	tempPath := tempFile.Name()
	writer := &boundedToolInputWriter{
		dst:   tempFile,
		limit: remoteToolInputMax,
	}
	_, copyErr := streamcopy.Copy(ctx, writer, io.LimitReader(source, remoteToolInputMax+1), streamcopy.Options{
		BufferSize: FileChunkSize,
	})
	closeErr := tempFile.Close()
	if copyErr != nil {
		_ = os.Remove(tempPath)
		return toolInputPath{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return toolInputPath{}, closeErr
	}
	notice := ""
	if writer.Truncated() {
		notice = fmt.Sprintf("[remote tool input limited to first %d of %d bytes]", remoteToolInputMax, maxInt64(info.Size(), writer.BytesRead()))
	}
	return toolInputPath{
		Path: tempPath,
		Cleanup: func() {
			_ = os.Remove(tempPath)
		},
		Notice: notice,
	}, nil
}

type boundedToolInputWriter struct {
	dst       io.Writer
	limit     int64
	bytesRead int64
	copied    int64
	truncated bool
}

func (w *boundedToolInputWriter) Write(data []byte) (int, error) {
	w.bytesRead += int64(len(data))
	remaining := w.limit - w.copied
	if remaining <= 0 {
		w.truncated = w.truncated || len(data) > 0
		return len(data), nil
	}
	if int64(len(data)) > remaining {
		w.truncated = true
		written, err := w.dst.Write(data[:remaining])
		w.copied += int64(written)
		if err != nil {
			return written, err
		}
		if int64(written) != remaining {
			return written, io.ErrShortWrite
		}
		return len(data), nil
	}
	written, err := w.dst.Write(data)
	w.copied += int64(written)
	return written, err
}

func (w *boundedToolInputWriter) Truncated() bool {
	return w.truncated
}

func (w *boundedToolInputWriter) BytesRead() int64 {
	return w.bytesRead
}

func toolInputLimitNotice(totalBytes int64) string {
	return fmt.Sprintf("[metadata tool input limited to first %d of %d bytes]", ViewerToolInputMax, totalBytes)
}

func prependViewerToolInputNotice(output []byte, notice string) []byte {
	prefix := []byte(notice + "\n\n")
	result := make([]byte, 0, len(prefix)+len(output))
	result = append(result, prefix...)
	result = append(result, output...)
	return result
}

func (b *Browser) createViewerSessionWithRelease(path string, totalBytes int64, mode string, language string, release func() error) viewerSession {
	return b.createViewerSessionLocked(path, totalBytes, mode, language, "", nil, release, nil, nil, false)
}

func (b *Browser) createViewerSessionWithCleanup(path string, totalBytes int64, mode string, cleanupPath string) viewerSession {
	return b.createViewerSessionLocked(path, totalBytes, mode, "", cleanupPath, nil, nil, nil, nil, false)
}

func (b *Browser) createViewerSessionWithSource(path string, totalBytes int64, mode string, language string, source viewerRangeSource, sourceInfo os.FileInfo, remote bool) viewerSession {
	return b.createViewerSessionLocked(path, totalBytes, mode, language, "", nil, nil, source, sourceInfo, remote)
}

func (b *Browser) createViewerSessionLocked(path string, totalBytes int64, mode string, language string, cleanupPath string, data []byte, release func() error, source viewerRangeSource, sourceInfo os.FileInfo, sourceRemote bool) viewerSession {
	b.viewerSessionMutex.Lock()
	defer b.viewerSessionMutex.Unlock()

	b.nextViewerSessionID++
	session := viewerSession{
		ID:           fmt.Sprintf("viewer-%d", b.nextViewerSessionID),
		Path:         path,
		TotalBytes:   totalBytes,
		Mode:         mode,
		Language:     language,
		Syntax:       newViewerSyntaxState(language, totalBytes),
		CleanupPath:  cleanupPath,
		Data:         data,
		Release:      release,
		Source:       source,
		SourceInfo:   sourceInfo,
		SourceRemote: sourceRemote,
		reads:        &sync.WaitGroup{},
	}
	if source != nil {
		session.SourceState = &viewerSourceState{}
	}
	b.viewerSessions[session.ID] = session
	return session
}

func isAllowedViewerTool(tool string) bool {
	return tool == "mediainfo" || tool == "exiftool"
}

func defaultViewerToolRunner(ctx context.Context, tool string, path string) ([]byte, bool, error) {
	command, err := resolveViewerToolCommand(tool)
	if err != nil {
		return nil, false, err
	}
	cmd := exec.CommandContext(ctx, command, path)
	output := newCappedWriter(ViewerToolOutputMax)
	cmd.Stdout = output
	cmd.Stderr = output
	err = cmd.Run()
	if ctx.Err() != nil {
		return output.Bytes(), output.Truncated(), ctx.Err()
	}
	return output.Bytes(), output.Truncated(), err
}

func resolveViewerToolCommand(tool string) (string, error) {
	if command, err := exec.LookPath(tool); err == nil {
		return command, nil
	}
	for _, dir := range viewerToolFallbackDirs {
		candidate := filepath.Join(dir, tool)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate, nil
	}
	return "", exec.ErrNotFound
}

type cappedWriter struct {
	mutex     sync.Mutex
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func newCappedWriter(limit int) *cappedWriter {
	return &cappedWriter{limit: max(0, limit)}
}

func (w *cappedWriter) Write(data []byte) (int, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	remaining := w.limit - w.buffer.Len()
	if remaining <= 0 {
		if len(data) > 0 {
			w.truncated = true
		}
		return len(data), nil
	}
	if len(data) > remaining {
		w.buffer.Write(data[:remaining])
		w.truncated = true
		return len(data), nil
	}
	w.buffer.Write(data)
	return len(data), nil
}

func (w *cappedWriter) Bytes() []byte {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	return append([]byte(nil), w.buffer.Bytes()...)
}

func (w *cappedWriter) Truncated() bool {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	return w.truncated
}

func capViewerToolOutput(output []byte, limit int) ([]byte, bool) {
	if limit < 0 {
		limit = 0
	}
	if len(output) <= limit {
		return output, false
	}
	return output[:limit], true
}

func appendViewerToolTruncationFooter(output []byte, limit int) []byte {
	footer := fmt.Sprintf("\n[output truncated after %d bytes]\n", limit)
	return append(append([]byte(nil), output...), []byte(footer)...)
}

func viewerToolErrorOutput(tool string, err error, output []byte) []byte {
	var builder strings.Builder
	builder.WriteString(tool)
	builder.WriteString(" failed: ")
	if errors.Is(err, exec.ErrNotFound) {
		builder.WriteString("command not found")
	} else {
		builder.WriteString(err.Error())
	}
	builder.WriteByte('\n')
	if len(output) > 0 {
		builder.WriteByte('\n')
		builder.Write(bytes.ToValidUTF8(output, []byte("\uFFFD")))
		if output[len(output)-1] != '\n' {
			builder.WriteByte('\n')
		}
	}
	return []byte(builder.String())
}

func (b *Browser) viewerSession(sessionID string) (viewerSession, bool) {
	b.viewerSessionMutex.Lock()
	defer b.viewerSessionMutex.Unlock()

	session, ok := b.viewerSessions[sessionID]
	return session, ok
}

func (b *Browser) beginViewerRead(sessionID string) (viewerSession, func() error, bool) {
	b.viewerSessionMutex.Lock()
	if b.viewerClosing {
		b.viewerSessionMutex.Unlock()
		return viewerSession{}, nil, false
	}
	session, ok := b.viewerSessions[sessionID]
	if !ok {
		b.viewerSessionMutex.Unlock()
		return viewerSession{}, nil, false
	}
	var releaseArchive func() error
	if IsArchivePath(session.Path) {
		_, _, release, found := b.leaseArchiveBrowseEntryForExistingOwner(session.Path)
		if !found {
			b.viewerSessionMutex.Unlock()
			return viewerSession{}, nil, false
		}
		releaseArchive = release
	}
	b.viewerReadWG.Add(1)
	if session.reads != nil {
		session.reads.Add(1)
	}
	b.viewerSessionMutex.Unlock()
	var once sync.Once
	var finishErr error
	finish := func() error {
		once.Do(func() {
			if releaseArchive != nil {
				finishErr = releaseArchive()
			}
			b.viewerReadWG.Done()
			if session.reads != nil {
				session.reads.Done()
			}
		})
		return finishErr
	}
	return session, finish, true
}

func (b *Browser) readViewerSessionRange(session viewerSession, offset int64, length int64) ([]byte, error) {
	if session.Data != nil {
		if length <= 0 || offset >= int64(len(session.Data)) {
			return []byte{}, nil
		}
		if offset < 0 {
			offset = 0
		}
		end := minInt64(int64(len(session.Data)), offset+length)
		return append([]byte(nil), session.Data[offset:end]...), nil
	}
	if session.Source != nil {
		data, err := readViewerSourceRange(session.Source, session.SourceInfo, offset, length)
		if session.SourceRemote && err != nil {
			err = redactRemoteError(err)
		}
		if errors.Is(err, errViewerSourceChanged) {
			err = latchViewerSourceError(session, err)
		}
		return data, err
	}
	if IsArchivePath(session.Path) {
		return b.readArchiveEntryRange(session.Path, offset, length)
	}
	if IsRemotePath(session.Path) {
		remoteSession, remotePath, err := b.resolveRemotePath(session.Path)
		if err != nil {
			return nil, err
		}
		return b.readRemotePathRange(remoteSession, remotePath, offset, length)
	}
	if session.CleanupPath != "" {
		return readPathRange(session.Path, offset, length)
	}
	return b.readPathRange(session.Path, offset, length)
}

func (b *Browser) validateViewerSessionSource(session viewerSession) error {
	if session.Source == nil {
		return nil
	}
	if err := viewerSourceError(session); err != nil {
		return err
	}
	info, err := session.Source.Stat()
	if session.SourceRemote && err != nil {
		err = redactRemoteError(err)
	}
	if err != nil {
		return err
	}
	if !sameViewerSourceMetadata(info, session.SourceInfo) {
		return latchViewerSourceError(session, errViewerSourceChanged)
	}
	return nil
}

func readViewerSourceRange(source viewerRangeSource, expected os.FileInfo, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}
	if offset < 0 {
		offset = 0
	}
	if err := validateViewerRangeSource(source, expected); err != nil {
		return nil, err
	}
	buffer := make([]byte, length)
	n, readErr := source.ReadAt(buffer, offset)
	if err := validateViewerRangeSource(source, expected); err != nil {
		return nil, err
	}
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, readErr
	}
	if n != len(buffer) {
		return nil, errViewerSourceChanged
	}
	return buffer, nil
}

func validateViewerRangeSource(source viewerRangeSource, expected os.FileInfo) error {
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !sameViewerSourceMetadata(info, expected) {
		return errViewerSourceChanged
	}
	return nil
}

func sameViewerSourceMetadata(info os.FileInfo, expected os.FileInfo) bool {
	return info != nil && expected != nil &&
		info.Mode().IsRegular() && expected.Mode().IsRegular() &&
		info.Size() == expected.Size() && info.ModTime().Equal(expected.ModTime())
}

func viewerSourceError(session viewerSession) error {
	if session.SourceState == nil {
		return nil
	}
	session.SourceState.mutex.Lock()
	defer session.SourceState.mutex.Unlock()
	return session.SourceState.err
}

func latchViewerSourceError(session viewerSession, err error) error {
	if session.SourceState == nil {
		return err
	}
	session.SourceState.mutex.Lock()
	defer session.SourceState.mutex.Unlock()
	if session.SourceState.err == nil {
		session.SourceState.err = err
	}
	return session.SourceState.err
}

func viewerSourceErrorCode(err error) string {
	if errors.Is(err, errViewerSourceChanged) {
		return "source_changed"
	}
	return ""
}

func viewerSourceErrorRange(session viewerSession, mode string, err error) ViewerRange {
	return ViewerRange{
		SessionID:  session.ID,
		Path:       session.Path,
		TotalBytes: session.TotalBytes,
		Mode:       mode,
		ErrorCode:  viewerSourceErrorCode(err),
		Error:      err.Error(),
	}
}

func (b *Browser) readRemotePathRange(session *remoteSession, remotePath string, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}
	if offset < 0 {
		offset = 0
	}
	file, err := session.OpenFile(context.Background(), remotePath, os.O_RDONLY, 0)
	if err != nil {
		return nil, redactRemoteError(err)
	}
	defer file.Close()
	buf := make([]byte, length)
	n, readErr := file.ReadAt(buf, offset)
	// A lost connection also matches io.EOF, but is not the end of the file.
	if readErr != nil && (!errors.Is(readErr, io.EOF) || errors.Is(readErr, sftp.ErrSSHFxConnectionLost)) {
		return nil, redactRemoteError(readErr)
	}
	return buf[:n], nil
}

func (b *Browser) readArchiveEntryRange(path string, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}
	if offset < 0 {
		offset = 0
	}
	reader, err := b.openArchiveEntryReader(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if offset > 0 {
		if _, err := io.CopyN(io.Discard, reader, offset); err != nil {
			if errors.Is(err, io.EOF) {
				return []byte{}, nil
			}
			return nil, err
		}
	}
	buf := make([]byte, length)
	n, err := io.ReadFull(reader, buf)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return buf[:n], nil
	}
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

func (b *Browser) readPathRange(path string, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}

	file, err := b.fileOpsPolicy.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	buf := make([]byte, length)
	n, readErr := file.ReadAt(buf, offset)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, readErr
	}
	return buf[:n], nil
}

func readPathRange(path string, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	buf := make([]byte, length)
	n, readErr := file.ReadAt(buf, offset)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, readErr
	}
	return buf[:n], nil
}

func clampViewerRangeLength(length int) int {
	if length <= 0 {
		return ViewerDefaultRange
	}
	if length > ViewerMaxRange {
		return ViewerMaxRange
	}
	return length
}

func normalizeViewerMode(mode string) string {
	if strings.EqualFold(mode, ViewerModeHex) {
		return ViewerModeHex
	}
	return ViewerModeUTF8
}

func isUTF8TextSample(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if len(data) >= ViewerSampleSize {
		// The sample is a prefix of a larger file and may end inside a rune.
		data = trimIncompleteTrailingRune(data)
	}
	return utf8.Valid(data) && !isBinaryChunk(data)
}

// trimIncompleteTrailingRune drops a multibyte sequence that the end of a
// partial read cut short.
func trimIncompleteTrailingRune(data []byte) []byte {
	for size := 1; size < utf8.UTFMax && size <= len(data); size++ {
		start := len(data) - size
		if utf8.RuneStart(data[start]) {
			if !utf8.FullRune(data[start:]) {
				return data[:start]
			}
			return data
		}
	}
	return data
}

func isBinaryChunk(data []byte) bool {
	if len(data) == 0 {
		return false
	}

	controlCount := 0
	for _, b := range data {
		if b == 0 {
			return true
		}
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			controlCount++
		}
	}
	return controlCount*100/len(data) > 10
}

func hexTotalRows(totalBytes int64) int64 {
	if totalBytes <= 0 {
		return 0
	}
	return (totalBytes + viewerHexRowBytes - 1) / viewerHexRowBytes
}

func clampViewerFirstRow(firstRow int64, totalRows int64) int64 {
	if firstRow < 0 || totalRows <= 0 {
		return 0
	}
	if firstRow >= totalRows {
		return totalRows
	}
	return firstRow
}

func clampViewerRowCount(rowCount int) int {
	if rowCount <= 0 {
		return viewerMaxRows
	}
	return min(rowCount, viewerMaxRows)
}

func hexRows(data []byte, offset int64) []ViewerRow {
	rows := make([]ViewerRow, 0, min((len(data)+viewerHexRowBytes-1)/viewerHexRowBytes, viewerMaxRows))
	for start := 0; start < len(data) && len(rows) < viewerMaxRows; start += viewerHexRowBytes {
		end := min(start+viewerHexRowBytes, len(data))
		rowData := data[start:end]
		rows = append(rows, ViewerRow{
			Offset:  offset + int64(start),
			Bytes:   len(rowData),
			Hex:     formatHexBytes(rowData),
			Preview: formatHexPreview(rowData),
		})
	}
	return rows
}

func formatHexBytes(data []byte) string {
	parts := make([]string, viewerHexRowBytes)
	for index := 0; index < viewerHexRowBytes; index++ {
		if index < len(data) {
			parts[index] = fmt.Sprintf("%02x", data[index])
		} else {
			parts[index] = "  "
		}
	}
	return strings.Join(parts[:8], " ") + "  " + strings.Join(parts[8:], " ")
}

func formatHexPreview(data []byte) string {
	var builder strings.Builder
	builder.Grow(len(data))
	for _, value := range data {
		if value >= 0x20 && value <= 0x7e {
			builder.WriteByte(value)
		} else {
			builder.WriteByte('.')
		}
	}
	return builder.String()
}

func utf8DisplayRows(data []byte, offset int64) ([]ViewerRow, int) {
	rows := make([]ViewerRow, 0)
	replacements := 0
	start := 0
	for start < len(data) && len(rows) < viewerMaxRows {
		lineEnd := bytes.IndexByte(data[start:], '\n')
		nextLineStart := len(data)
		if lineEnd >= 0 {
			nextLineStart = start + lineEnd + 1
		}
		lineBytes := data[start:nextLineStart]
		textBytes := bytes.TrimRight(lineBytes, "\r\n")
		if len(textBytes) == 0 {
			rows = append(rows, ViewerRow{
				Offset: offset + int64(start),
				Bytes:  len(lineBytes),
				Text:   "",
			})
			start = nextLineStart
			continue
		}

		segmentStart := 0
		for segmentStart < len(textBytes) && len(rows) < viewerMaxRows {
			segmentEnd := min(segmentStart+viewerMaxTextRowBytes, len(textBytes))
			for segmentEnd < len(textBytes) && segmentEnd > segmentStart && !utf8.RuneStart(textBytes[segmentEnd]) {
				segmentEnd--
			}
			if segmentEnd <= segmentStart {
				segmentEnd = min(segmentStart+viewerMaxTextRowBytes, len(textBytes))
			}
			segmentBytes := textBytes[segmentStart:segmentEnd]
			text := string(bytes.ToValidUTF8(segmentBytes, []byte("\uFFFD")))
			replacements += strings.Count(text, "\uFFFD")
			rowBytes := len(segmentBytes)
			if segmentEnd == len(textBytes) {
				rowBytes += len(lineBytes) - len(textBytes)
			}
			rows = append(rows, ViewerRow{
				Offset:    offset + int64(start+segmentStart),
				Bytes:     rowBytes,
				Text:      text,
				Truncated: segmentEnd < len(textBytes),
			})
			segmentStart = segmentEnd
		}
		start = nextLineStart
	}
	return rows, replacements
}

func renderRowsAsText(rows []ViewerRow) string {
	var builder strings.Builder
	for _, row := range rows {
		if row.Text != "" {
			builder.WriteString(row.Text)
		} else {
			builder.WriteString(row.Hex)
			if row.Preview != "" {
				builder.WriteString("  |")
				builder.WriteString(row.Preview)
				builder.WriteByte('|')
			}
		}
		builder.WriteByte('\n')
	}
	return builder.String()
}

func clampInt64(value int64, maximum int64) int64 {
	if value < maximum {
		return value
	}
	return maximum
}

func minInt64(left int64, right int64) int64 {
	if left < right {
		return left
	}
	return right
}

func maxInt64(left int64, right int64) int64 {
	if left > right {
		return left
	}
	return right
}
