//go:build darwin

package fsbrowser

/*
#cgo LDFLAGS: -framework DiskArbitration -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <DiskArbitration/DiskArbitration.h>
#include <stdint.h>
#include <stdlib.h>

extern void rizekVolumeDiskAppeared(DADiskRef disk, void *context);
extern void rizekVolumeDiskDescriptionChanged(DADiskRef disk, CFArrayRef keys, void *context);
extern void rizekVolumeDiskDisappeared(DADiskRef disk, void *context);

static void rizekDiskAppearedCallback(DADiskRef disk, void *context) {
	rizekVolumeDiskAppeared(disk, context);
}

static void rizekDiskDescriptionChangedCallback(DADiskRef disk, CFArrayRef keys, void *context) {
	rizekVolumeDiskDescriptionChanged(disk, keys, context);
}

static void rizekDiskDisappearedCallback(DADiskRef disk, void *context) {
	rizekVolumeDiskDisappeared(disk, context);
}

static inline DASessionRef rizekCreateDASession(void) {
	return DASessionCreate(kCFAllocatorDefault);
}

static inline void rizekRegisterDASession(DASessionRef session, void *context) {
	DARegisterDiskAppearedCallback(session, NULL, rizekDiskAppearedCallback, context);
	const void *watchKeys[] = { kDADiskDescriptionVolumePathKey };
	CFArrayRef watch = CFArrayCreate(kCFAllocatorDefault, watchKeys, 1, &kCFTypeArrayCallBacks);
	DARegisterDiskDescriptionChangedCallback(session, NULL, watch, rizekDiskDescriptionChangedCallback, context);
	if (watch != NULL) {
		CFRelease(watch);
	}
	DARegisterDiskDisappearedCallback(session, NULL, rizekDiskDisappearedCallback, context);
}

static inline CFRunLoopRef rizekCurrentRunLoop(void) {
	CFRunLoopRef runLoop = CFRunLoopGetCurrent();
	if (runLoop != NULL) {
		CFRetain(runLoop);
	}
	return runLoop;
}

static inline void rizekScheduleDASession(DASessionRef session, CFRunLoopRef runLoop) {
	DASessionScheduleWithRunLoop(session, runLoop, kCFRunLoopDefaultMode);
}

static inline void rizekUnscheduleDASession(DASessionRef session, CFRunLoopRef runLoop) {
	DASessionUnscheduleFromRunLoop(session, runLoop, kCFRunLoopDefaultMode);
}

static inline void rizekRunLoopRun(void) {
	CFRunLoopRun();
}

static inline void rizekRunLoopStop(CFRunLoopRef runLoop) {
	if (runLoop != NULL) {
		CFRunLoopStop(runLoop);
	}
}

static inline void rizekReleaseDASession(DASessionRef session) {
	if (session != NULL) {
		CFRelease(session);
	}
}

static inline void rizekReleaseRunLoop(CFRunLoopRef runLoop) {
	if (runLoop != NULL) {
		CFRelease(runLoop);
	}
}

static inline char* rizekVolumePathForDisk(DADiskRef disk) {
	CFDictionaryRef description = DADiskCopyDescription(disk);
	if (description == NULL) {
		return NULL;
	}

	CFURLRef url = (CFURLRef)CFDictionaryGetValue(description, kDADiskDescriptionVolumePathKey);
	if (url == NULL) {
		CFRelease(description);
		return NULL;
	}

	CFStringRef path = CFURLCopyFileSystemPath(url, kCFURLPOSIXPathStyle);
	if (path == NULL) {
		CFRelease(description);
		return NULL;
	}

	CFIndex length = CFStringGetMaximumSizeForEncoding(CFStringGetLength(path), kCFStringEncodingUTF8) + 1;
	char *buffer = (char*)malloc((size_t)length);
	if (buffer == NULL) {
		CFRelease(path);
		CFRelease(description);
		return NULL;
	}

	if (!CFStringGetCString(path, buffer, length, kCFStringEncodingUTF8)) {
		free(buffer);
		buffer = NULL;
	}

	CFRelease(path);
	CFRelease(description);
	return buffer;
}
*/
import "C"

import (
	"context"
	"errors"
	"runtime"
	"runtime/cgo"
	"sync"
	"unsafe"
)

type darwinVolumeMonitor struct {
	mutex     sync.Mutex
	callback  func(VolumeChange)
	handle    cgo.Handle
	handlePtr unsafe.Pointer
	session   C.DASessionRef
	runLoop   C.CFRunLoopRef
	started   bool
	closed    bool
	done      chan struct{}
}

func newVolumeMonitor() VolumeMonitor {
	return &darwinVolumeMonitor{}
}

func (m *darwinVolumeMonitor) Start(ctx context.Context, callback func(VolumeChange)) error {
	if callback == nil {
		return nil
	}

	ready := make(chan error, 1)
	done := make(chan struct{})
	handle := cgo.NewHandle(m)
	handlePtr := C.malloc(C.size_t(unsafe.Sizeof(C.uintptr_t(0))))
	if handlePtr == nil {
		handle.Delete()
		return errors.New("allocate disk arbitration callback context")
	}
	*(*C.uintptr_t)(handlePtr) = C.uintptr_t(handle)

	m.mutex.Lock()
	if m.started {
		m.mutex.Unlock()
		handle.Delete()
		C.free(handlePtr)
		return nil
	}
	m.callback = callback
	m.handle = handle
	m.handlePtr = handlePtr
	m.done = done
	m.started = true
	m.closed = false
	m.mutex.Unlock()

	go m.run(ctx, ready, done)
	if err := <-ready; err != nil {
		return err
	}

	go func() {
		<-ctx.Done()
		_ = m.Close()
	}()
	return nil
}

func (m *darwinVolumeMonitor) Close() error {
	m.mutex.Lock()
	if !m.started || m.closed {
		done := m.done
		stopping := m.closed
		m.mutex.Unlock()
		if stopping && done != nil {
			// Another caller stopped the run loop; wait for its thread too.
			<-done
		}
		return nil
	}
	m.closed = true
	runLoop := m.runLoop
	done := m.done
	m.mutex.Unlock()

	C.rizekRunLoopStop(runLoop)
	if done != nil {
		<-done
	}
	return nil
}

func (m *darwinVolumeMonitor) run(ctx context.Context, ready chan<- error, done chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(done)

	session := C.rizekCreateDASession()
	if session == 0 {
		m.clear()
		ready <- errors.New("create disk arbitration session")
		return
	}
	runLoop := C.rizekCurrentRunLoop()
	if runLoop == 0 {
		C.rizekReleaseDASession(session)
		m.clear()
		ready <- errors.New("create disk arbitration run loop")
		return
	}

	C.rizekRegisterDASession(session, m.handlePtr)
	C.rizekScheduleDASession(session, runLoop)

	m.mutex.Lock()
	m.session = session
	m.runLoop = runLoop
	m.mutex.Unlock()

	ready <- nil

	select {
	case <-ctx.Done():
		C.rizekRunLoopStop(runLoop)
	default:
		C.rizekRunLoopRun()
	}

	C.rizekUnscheduleDASession(session, runLoop)
	C.rizekReleaseDASession(session)
	C.rizekReleaseRunLoop(runLoop)
	m.clear()
}

func (m *darwinVolumeMonitor) clear() {
	m.mutex.Lock()
	handle := m.handle
	handlePtr := m.handlePtr
	m.callback = nil
	m.handle = 0
	m.handlePtr = nil
	m.session = 0
	m.runLoop = 0
	m.started = false
	m.mutex.Unlock()

	if handle != 0 {
		handle.Delete()
	}
	if handlePtr != nil {
		C.free(handlePtr)
	}
}

func (m *darwinVolumeMonitor) emit(reason string, disk C.DADiskRef) {
	path := darwinVolumePath(disk)
	m.mutex.Lock()
	callback := m.callback
	closed := m.closed
	m.mutex.Unlock()
	if callback != nil && !closed {
		callback(VolumeChange{Reason: reason, MountPath: path})
	}
}

func darwinVolumePath(disk C.DADiskRef) string {
	cpath := C.rizekVolumePathForDisk(disk)
	if cpath == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(cpath))
	return C.GoString(cpath)
}

func darwinVolumeMonitorFromContext(context unsafe.Pointer) *darwinVolumeMonitor {
	if context == nil {
		return nil
	}
	handle := cgo.Handle(*(*C.uintptr_t)(context))
	monitor, _ := handle.Value().(*darwinVolumeMonitor)
	return monitor
}

//export rizekVolumeDiskAppeared
func rizekVolumeDiskAppeared(disk C.DADiskRef, context unsafe.Pointer) {
	if monitor := darwinVolumeMonitorFromContext(context); monitor != nil {
		monitor.emit(VolumeChangeReasonAppeared, disk)
	}
}

//export rizekVolumeDiskDescriptionChanged
func rizekVolumeDiskDescriptionChanged(disk C.DADiskRef, _ C.CFArrayRef, context unsafe.Pointer) {
	if monitor := darwinVolumeMonitorFromContext(context); monitor != nil {
		monitor.emit(VolumeChangeReasonChanged, disk)
	}
}

//export rizekVolumeDiskDisappeared
func rizekVolumeDiskDisappeared(disk C.DADiskRef, context unsafe.Pointer) {
	if monitor := darwinVolumeMonitorFromContext(context); monitor != nil {
		monitor.emit(VolumeChangeReasonDisappeared, disk)
	}
}
