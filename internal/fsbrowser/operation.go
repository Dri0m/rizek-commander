package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const operationAuditLimit = 100

type operationAuditLog struct {
	mutex   sync.Mutex
	entries []OperationAuditEntry
}

func newOperationAuditLog() *operationAuditLog {
	return &operationAuditLog{entries: make([]OperationAuditEntry, 0, operationAuditLimit)}
}

func (l *operationAuditLog) add(entry OperationAuditEntry) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	entries := make([]OperationAuditEntry, 0, len(l.entries)+1)
	entries = append(entries, entry)
	entries = append(entries, l.entries...)
	l.entries = entries
	if len(l.entries) > operationAuditLimit {
		l.entries = l.entries[:operationAuditLimit]
	}
}

func (l *operationAuditLog) list() []OperationAuditEntry {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	entries := make([]OperationAuditEntry, len(l.entries))
	copy(entries, l.entries)
	return entries
}

func (b *Browser) SFTPReconnectOperationProfile(request SFTPReconnectOperationRequest) (SFTPProfile, error) {
	session, err := b.sftpReconnectSessionForOperation(request)
	if err != nil {
		return SFTPProfile{}, err
	}
	profile := session.profileSnapshot()
	if err := validateSFTPProfile(profile); err != nil {
		return SFTPProfile{}, err
	}
	return profile, nil
}

func (b *Browser) ReconnectSFTPOperation(ctx context.Context, request SFTPReconnectOperationRequest, secrets SFTPSecrets) SFTPReconnectOperationResult {
	session, err := b.sftpReconnectSessionForOperation(request)
	if err != nil {
		return sftpReconnectFailure(err)
	}
	profile := session.profileSnapshot()
	remoteFS, challenge, err := b.openSFTPRemoteFS(ctx, profile, secrets, request.ChallengeID, request.TrustDecision)
	if challenge != nil {
		return SFTPReconnectOperationResult{Challenge: challenge}
	}
	if err != nil {
		return sftpReconnectFailure(err)
	}
	sessionID, action, ok := b.consumeSFTPReconnectPrompt(request)
	if !ok {
		_ = remoteFS.Close()
		return sftpReconnectFailure(errors.New("file search is no longer waiting for reconnect"))
	}
	if sessionID != session.info.SessionID {
		_ = remoteFS.Close()
		sendOperationPromptAction(action, OperationPromptActionCancel)
		return sftpReconnectFailure(errors.New("file search reconnect session changed"))
	}
	previous, swapped := b.swapRegisteredRemoteSessionFilesystem(sessionID, session, remoteFS)
	if !swapped {
		_ = remoteFS.Close()
		sendOperationPromptAction(action, OperationPromptActionCancel)
		return sftpReconnectFailure(errors.New("remote SFTP session is no longer available"))
	}
	if previous != nil {
		_ = previous.Close()
	}
	sendOperationPromptAction(action, OperationPromptActionReconnectRetry)

	if search := b.fileSearchSession(strings.TrimSpace(request.OperationID)); search != nil {
		snapshot := search.snapshot()
		return SFTPReconnectOperationResult{FileSearchSnapshot: &snapshot}
	}
	return sftpReconnectFailure(errors.New("file search is no longer waiting for reconnect"))
}

func (b *Browser) consumeSFTPReconnectPrompt(request SFTPReconnectOperationRequest) (string, chan OperationPromptActionID, bool) {
	if strings.TrimSpace(request.OperationKind) != "file-search" {
		return "", nil, false
	}
	operationID := strings.TrimSpace(request.OperationID)
	promptID := strings.TrimSpace(request.PromptID)
	if operationID == "" || promptID == "" {
		return "", nil, false
	}
	if search := b.fileSearchSession(operationID); search != nil {
		return search.consumeReconnectPrompt(promptID)
	}
	return "", nil, false
}

func (b *Browser) sftpReconnectSessionForOperation(request SFTPReconnectOperationRequest) (*remoteSession, error) {
	if strings.TrimSpace(request.OperationKind) != "file-search" {
		return nil, fmt.Errorf("unsupported SFTP reconnect operation kind: %s", request.OperationKind)
	}
	operationID := strings.TrimSpace(request.OperationID)
	promptID := strings.TrimSpace(request.PromptID)
	if operationID == "" || promptID == "" {
		return nil, errors.New("operation id and prompt id are required")
	}
	if search := b.fileSearchSession(operationID); search != nil {
		if session, ok := search.reconnectSessionForPrompt(promptID); ok {
			return session, nil
		}
	}
	return nil, errors.New("file search is not waiting for reconnect")
}

func sftpReconnectFailure(err error) SFTPReconnectOperationResult {
	message := errString(redactRemoteError(err))
	issue := NewSFTPFailureIssue(err, message, OperationFailureStageConnect)
	return SFTPReconnectOperationResult{Error: message, Failure: &issue}
}

func sendOperationPromptAction(action chan OperationPromptActionID, actionID OperationPromptActionID) {
	if action == nil {
		return
	}
	select {
	case action <- actionID:
	default:
	}
}

func (b *Browser) ListOperationAudits() []OperationAuditEntry {
	if b.operationAudit == nil {
		return nil
	}
	return b.operationAudit.list()
}

func (b *Browser) RecordSFTPHostKeyAudit(kind string, host string, port int, fingerprint string) {
	if b == nil || b.operationAudit == nil {
		return
	}
	now := time.Now()
	b.operationAudit.add(newFileOperationAuditEntry(fileOperationAuditRecord{
		operationID: fmt.Sprintf("sftp-trust-%d", now.UnixNano()),
		kind:        kind,
		status:      FileOperationStatusCompleted,
		startedAt:   now,
		finishedAt:  now,
		targetPath:  fmt.Sprintf("%s:%d", strings.ToLower(strings.TrimSpace(host)), port),
		message:     strings.TrimSpace(fingerprint),
		sources:     []CopySource{},
		issues:      []OperationIssue{},
	}))
}

func (b *Browser) CloseAllOperations() {
	b.operationMutex.Lock()
	b.operationShutdown = true
	fileOperationSessions := make([]*fileOperationSession, 0, len(b.fileOperations))
	for _, session := range b.fileOperations {
		fileOperationSessions = append(fileOperationSessions, session)
	}
	multiRenameSessions := make([]*multiRenameSession, 0, len(b.multiRenameSessions))
	for _, session := range b.multiRenameSessions {
		multiRenameSessions = append(multiRenameSessions, session)
	}
	b.multiRenameSessions = make(map[string]*multiRenameSession)
	b.operationMutex.Unlock()

	if b.fileQueues != nil {
		b.fileQueues.Reset()
	}
	for _, session := range fileOperationSessions {
		session.shutdownCancel()
	}
	for _, session := range multiRenameSessions {
		session.mutex.Lock()
		if session.cancel != nil {
			session.cancel()
		}
		if session.previewCancel != nil {
			session.previewCancel()
		}
		session.mutex.Unlock()
	}
	b.operationWG.Wait()
}
