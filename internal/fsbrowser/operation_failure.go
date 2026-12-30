package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/pkg/sftp"
)

type operationFailureOptions struct {
	stage          OperationFailureStage
	category       OperationFailureCategory
	code           OperationFailureCode
	displayMessage string
	actions        []OperationPromptActionID
	mountPath      string
	mountNetwork   bool
	reconnect      *OperationReconnectContext
}

func operationPreflightFailureOptions(err error) operationFailureOptions {
	options := operationFailureOptions{
		stage: OperationFailureStagePrepare,
	}
	if err == nil {
		options.category = OperationFailureCategoryValidation
		options.code = OperationFailureCodeValidationFailed
		return options
	}
	if operationFailureLooksPolicyDenied(err) {
		options.category = OperationFailureCategoryPolicy
		options.code = OperationFailureCodePolicyDenied
		return options
	}
	if !isNetworkishError(err) && !isSFTPishError(err) && classifyOperationFailureCode(err) == OperationFailureCodeUnknown {
		options.category = OperationFailureCategoryValidation
		options.code = OperationFailureCodeValidationFailed
	}
	return options
}

func operationFailureLooksPolicyDenied(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, " denied:") ||
		strings.Contains(message, "filesystem sandbox") ||
		strings.Contains(message, "path escapes") ||
		strings.Contains(message, "readonly") ||
		strings.Contains(message, "read-only")
}

func newOperationIssue(path string, target string, err error, options operationFailureOptions) OperationIssue {
	failure := classifyOperationFailure(err, options)
	message := operationFailureDisplayMessage(err, options)
	return OperationIssue{
		Path:            path,
		Target:          target,
		Message:         message,
		Code:            failure.Code,
		Category:        failure.Category,
		Stage:           failure.Stage,
		Severity:        failure.Severity,
		TechnicalDetail: failure.TechnicalDetail,
		Recoverable:     failure.Recoverable,
		MountPath:       failure.MountPath,
	}
}

func NewSFTPFailureIssue(err error, message string, stage OperationFailureStage) OperationIssue {
	return newOperationIssue("", "", err, operationFailureOptions{
		category:       OperationFailureCategorySFTP,
		stage:          stage,
		displayMessage: message,
	})
}

func NewValidationFailureIssue(err error, message string, stage OperationFailureStage) OperationIssue {
	return newOperationIssue("", "", err, operationFailureOptions{
		category:       OperationFailureCategoryValidation,
		code:           OperationFailureCodeValidationFailed,
		stage:          stage,
		displayMessage: message,
	})
}

type operationFailureClassification struct {
	Code            OperationFailureCode
	Category        OperationFailureCategory
	Stage           OperationFailureStage
	Severity        OperationFailureSeverity
	TechnicalDetail string
	Recoverable     bool
	MountPath       string
}

func classifyOperationFailure(err error, options operationFailureOptions) operationFailureClassification {
	category := options.category
	code := options.code
	if errors.Is(err, context.Canceled) {
		if category == "" {
			category = OperationFailureCategoryFilesystem
		}
		stage := options.stage
		if stage == "" {
			stage = OperationFailureStagePrepare
		}
		return operationFailureClassification{
			Code:            OperationFailureCodeUnknown,
			Category:        category,
			Stage:           stage,
			Severity:        OperationFailureSeverityError,
			TechnicalDetail: operationFailureDisplayMessage(err, options),
			MountPath:       options.mountPath,
		}
	}
	typedCode := classifyTypedOperationFailureCode(err)
	explicitCategory := category != ""
	if category == "" {
		category = OperationFailureCategoryFilesystem
	}
	if category == OperationFailureCategorySFTP {
		if code == "" {
			code = classifySFTPFailureCode(err)
		}
	} else if !explicitCategory && isTypedSFTPStatusError(err) {
		category = OperationFailureCategorySFTP
		if code == "" {
			code = classifySFTPFailureCode(err)
		}
	} else if !explicitCategory && typedCode != OperationFailureCodeUnknown {
		if options.mountNetwork && isDeviceUnavailableError(err) {
			category = OperationFailureCategoryNetworkMount
		}
		if code == "" {
			code = typedCode
		}
	} else if !explicitCategory && isTypedNetworkishError(err) {
		if options.mountNetwork {
			category = OperationFailureCategoryNetworkMount
		}
		if code == "" || code == OperationFailureCodeIOError || code == OperationFailureCodeUnknown {
			code = OperationFailureCodeNetworkUnavailable
		}
	} else if !explicitCategory && isSFTPishError(err) {
		category = OperationFailureCategorySFTP
		if code == "" {
			code = classifySFTPFailureCode(err)
		}
	} else if !explicitCategory && isNetworkishError(err) {
		if options.mountNetwork {
			category = OperationFailureCategoryNetworkMount
		}
		if code == "" || code == OperationFailureCodeIOError || code == OperationFailureCodeUnknown {
			code = OperationFailureCodeNetworkUnavailable
		}
	}
	if code == "" {
		code = classifyOperationFailureCode(err)
	}
	stage := options.stage
	if stage == "" {
		stage = OperationFailureStagePrepare
	}
	return operationFailureClassification{
		Code:            code,
		Category:        category,
		Stage:           stage,
		Severity:        OperationFailureSeverityError,
		TechnicalDetail: operationFailureDisplayMessage(err, options),
		Recoverable:     len(options.actions) > 0,
		MountPath:       options.mountPath,
	}
}

func operationFailureDisplayMessage(err error, options operationFailureOptions) string {
	if options.displayMessage != "" {
		return options.displayMessage
	}
	return errString(err)
}

func classifyOperationFailureCode(err error) OperationFailureCode {
	if err == nil {
		return OperationFailureCodeUnknown
	}
	if code := classifyTypedOperationFailureCode(err); code != OperationFailureCodeUnknown {
		return code
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "permission denied"):
		return OperationFailureCodePermissionDenied
	case strings.Contains(message, "no such file") || strings.Contains(message, "not found"):
		return OperationFailureCodeNotFound
	case strings.Contains(message, "file exists") || strings.Contains(message, "already exists"):
		return OperationFailureCodeAlreadyExists
	case strings.Contains(message, "no space") || strings.Contains(message, "disk full") || strings.Contains(message, "quota"):
		return OperationFailureCodeNoSpace
	case strings.Contains(message, "read-only") || strings.Contains(message, "read only"):
		return OperationFailureCodeReadOnly
	case strings.Contains(message, "device not configured") || strings.Contains(message, "stale file") || strings.Contains(message, "resource deadlock"):
		return OperationFailureCodeDeviceUnavailable
	}
	return OperationFailureCodeUnknown
}

func classifyTypedOperationFailureCode(err error) OperationFailureCode {
	if err == nil {
		return OperationFailureCodeUnknown
	}
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return OperationFailureCodePermissionDenied
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, os.ErrNotExist):
		return OperationFailureCodeNotFound
	case errors.Is(err, fs.ErrExist), errors.Is(err, os.ErrExist):
		return OperationFailureCodeAlreadyExists
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return OperationFailureCodeNoSpace
	case errors.Is(err, syscall.EROFS):
		return OperationFailureCodeReadOnly
	case errors.Is(err, syscall.ENODEV), errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.ESTALE):
		return OperationFailureCodeDeviceUnavailable
	case errors.Is(err, syscall.EIO):
		return OperationFailureCodeIOError
	case errors.Is(err, context.Canceled):
		return OperationFailureCodeUnknown
	}
	return OperationFailureCodeUnknown
}

func isTypedSFTPStatusError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sftp.ErrSSHFxPermissionDenied) ||
		errors.Is(err, sftp.ErrSSHFxNoSuchFile) ||
		errors.Is(err, sftp.ErrSSHFxNoConnection) ||
		errors.Is(err, sftp.ErrSSHFxConnectionLost) {
		return true
	}
	var statusErr *sftp.StatusError
	return errors.As(err, &statusErr)
}

func isNetworkishError(err error) bool {
	if err == nil {
		return false
	}
	if isTypedNetworkishError(err) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "network") ||
		strings.Contains(message, "connection reset") ||
		strings.Contains(message, "connection refused") ||
		strings.Contains(message, "connection lost") ||
		strings.Contains(message, "broken pipe") ||
		strings.Contains(message, "host is down") ||
		strings.Contains(message, "timed out") ||
		strings.Contains(message, "operation timed out")
}

func isTypedNetworkishError(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ENETDOWN) || errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTDOWN) || errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ETIMEDOUT) || errors.Is(err, syscall.EPIPE)
}

func isDeviceUnavailableError(err error) bool {
	return errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ESTALE)
}

func isSFTPishError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "sftp") ||
		strings.Contains(message, "ssh") ||
		strings.Contains(message, "host key") ||
		strings.Contains(message, "remote session")
}

func classifySFTPFailureCode(err error) OperationFailureCode {
	if err == nil {
		return OperationFailureCodeUnknown
	}
	switch {
	case errors.Is(err, sftp.ErrSSHFxPermissionDenied):
		return OperationFailureCodeSFTPPermissionDenied
	case errors.Is(err, sftp.ErrSSHFxNoSuchFile), errors.Is(err, fs.ErrNotExist), errors.Is(err, os.ErrNotExist):
		return OperationFailureCodeSFTPNotFound
	case errors.Is(err, sftp.ErrSSHFxNoConnection):
		return OperationFailureCodeSFTPSessionClosed
	case errors.Is(err, sftp.ErrSSHFxConnectionLost):
		return OperationFailureCodeSFTPConnectionLost
	case errors.Is(err, fs.ErrPermission), errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return OperationFailureCodeSFTPPermissionDenied
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return OperationFailureCodeSFTPQuota
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return OperationFailureCodeSFTPTimeout
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.EHOSTDOWN), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.ENETDOWN), errors.Is(err, syscall.ECONNREFUSED):
		return OperationFailureCodeSFTPHostUnreachable
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return OperationFailureCodeSFTPConnectionLost
	}
	var statusErr *sftp.StatusError
	if errors.As(err, &statusErr) {
		switch statusErr.FxCode() {
		case sftp.ErrSSHFxPermissionDenied:
			return OperationFailureCodeSFTPPermissionDenied
		case sftp.ErrSSHFxNoSuchFile:
			return OperationFailureCodeSFTPNotFound
		case sftp.ErrSSHFxNoConnection:
			return OperationFailureCodeSFTPSessionClosed
		case sftp.ErrSSHFxConnectionLost:
			return OperationFailureCodeSFTPConnectionLost
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return OperationFailureCodeSFTPTimeout
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "host key") && strings.Contains(message, "changed"):
		return OperationFailureCodeSFTPHostKeyChanged
	case strings.Contains(message, "host key"):
		return OperationFailureCodeSFTPHostKeyUnknown
	case strings.Contains(message, "auth") || strings.Contains(message, "password") || strings.Contains(message, "credential"):
		return OperationFailureCodeSFTPAuthFailed
	case strings.Contains(message, "permission denied"):
		return OperationFailureCodeSFTPPermissionDenied
	case strings.Contains(message, "not found") || strings.Contains(message, "no such file"):
		return OperationFailureCodeSFTPNotFound
	case strings.Contains(message, "quota") || strings.Contains(message, "no space"):
		return OperationFailureCodeSFTPQuota
	case strings.Contains(message, "timeout") || strings.Contains(message, "timed out"):
		return OperationFailureCodeSFTPTimeout
	case strings.Contains(message, "closed"):
		return OperationFailureCodeSFTPSessionClosed
	case strings.Contains(message, "connection") || strings.Contains(message, "broken pipe"):
		return OperationFailureCodeSFTPConnectionLost
	case strings.Contains(message, "host") || strings.Contains(message, "network"):
		return OperationFailureCodeSFTPHostUnreachable
	}
	return OperationFailureCodeUnknown
}

func operationFailureIsSFTPReconnectable(err error) bool {
	classification := classifyOperationFailure(err, operationFailureOptions{category: OperationFailureCategorySFTP})
	return operationFailureClassificationIsReconnectable(classification)
}

func operationFailureClassificationIsReconnectable(classification operationFailureClassification) bool {
	switch classification.Code {
	case OperationFailureCodeSFTPSessionClosed,
		OperationFailureCodeSFTPConnectionLost,
		OperationFailureCodeSFTPHostUnreachable,
		OperationFailureCodeSFTPTimeout:
		return true
	case OperationFailureCodeNetworkUnavailable, OperationFailureCodeDeviceUnavailable:
		return classification.Category == OperationFailureCategoryNetworkMount
	default:
		return false
	}
}

func operationPromptActions(ids []OperationPromptActionID) []OperationPromptAction {
	if len(ids) == 0 {
		return nil
	}
	actions := make([]OperationPromptAction, 0, len(ids))
	seen := make(map[OperationPromptActionID]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		actions = append(actions, operationPromptAction(id))
	}
	return actions
}

func operationPromptAction(id OperationPromptActionID) OperationPromptAction {
	switch id {
	case OperationPromptActionRetry:
		return OperationPromptAction{ID: id, Label: "Retry", Description: "Try this failed operation step again."}
	case OperationPromptActionReconnectRetry:
		return OperationPromptAction{ID: id, Label: "Reconnect and retry", Description: "Reconnect the remote session, then try this failed operation step again."}
	case OperationPromptActionSkip:
		return OperationPromptAction{ID: id, Label: "Skip", Description: "Leave this item unchanged and continue with the next item."}
	case OperationPromptActionCancel:
		return OperationPromptAction{ID: id, Label: "Cancel", Description: "Request cancellation. A blocked system or network call may need to return before the operation stops. Files already completed are left as they are."}
	default:
		return OperationPromptAction{ID: id, Label: string(id), Description: "Run this recovery action."}
	}
}
