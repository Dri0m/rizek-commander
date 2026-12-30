//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework Foundation -framework NetFS
#import <Foundation/Foundation.h>
#import <NetFS/NetFS.h>
#import <dispatch/dispatch.h>
#include <dns_sd.h>
#include <errno.h>
#include <stdlib.h>
#include <string.h>
#include <sys/select.h>
#include <sys/time.h>

typedef struct {
	char *name;
	char *regtype;
	char *domain;
} rizekDNSSDService;

typedef struct {
	rizekDNSSDService *services;
	int count;
	int capacity;
	int error;
} rizekDNSSDBrowseContext;

typedef struct {
	char *host;
	int done;
	int error;
} rizekDNSSDResolveContext;

static int64_t rizekNowMillis(void) {
	struct timeval tv;
	gettimeofday(&tv, NULL);
	return ((int64_t)tv.tv_sec * 1000) + (tv.tv_usec / 1000);
}

static int rizekAppendDNSSDService(rizekDNSSDBrowseContext *ctx, const char *name, const char *regtype, const char *domain) {
	if (ctx == NULL || name == NULL || regtype == NULL || domain == NULL) {
		return EINVAL;
	}
	if (ctx->count >= ctx->capacity) {
		int nextCapacity = ctx->capacity == 0 ? 8 : ctx->capacity * 2;
		rizekDNSSDService *next = realloc(ctx->services, (size_t)nextCapacity * sizeof(rizekDNSSDService));
		if (next == NULL) {
			return ENOMEM;
		}
		for (int index = ctx->capacity; index < nextCapacity; index++) {
			next[index].name = NULL;
			next[index].regtype = NULL;
			next[index].domain = NULL;
		}
		ctx->services = next;
		ctx->capacity = nextCapacity;
	}
	char *copiedName = strdup(name);
	char *copiedRegtype = strdup(regtype);
	char *copiedDomain = strdup(domain);
	if (copiedName == NULL || copiedRegtype == NULL || copiedDomain == NULL) {
		free(copiedName);
		free(copiedRegtype);
		free(copiedDomain);
		return ENOMEM;
	}
	ctx->services[ctx->count].name = copiedName;
	ctx->services[ctx->count].regtype = copiedRegtype;
	ctx->services[ctx->count].domain = copiedDomain;
	ctx->count++;
	return 0;
}

static void rizekDNSSDBrowseCallback(
	DNSServiceRef sdRef,
	DNSServiceFlags flags,
	uint32_t interfaceIndex,
	DNSServiceErrorType errorCode,
	const char *serviceName,
	const char *regtype,
	const char *replyDomain,
	void *context
) {
	rizekDNSSDBrowseContext *ctx = (rizekDNSSDBrowseContext *)context;
	if (ctx == NULL) {
		return;
	}
	if (errorCode != kDNSServiceErr_NoError) {
		ctx->error = errorCode;
		return;
	}
	if ((flags & kDNSServiceFlagsAdd) == 0) {
		return;
	}
	ctx->error = rizekAppendDNSSDService(ctx, serviceName, regtype, replyDomain);
}

static void rizekDNSSDResolveCallback(
	DNSServiceRef sdRef,
	DNSServiceFlags flags,
	uint32_t interfaceIndex,
	DNSServiceErrorType errorCode,
	const char *fullname,
	const char *hosttarget,
	uint16_t port,
	uint16_t txtLen,
	const unsigned char *txtRecord,
	void *context
) {
	rizekDNSSDResolveContext *ctx = (rizekDNSSDResolveContext *)context;
	if (ctx == NULL) {
		return;
	}
	if (errorCode != kDNSServiceErr_NoError) {
		ctx->error = errorCode;
		ctx->done = 1;
		return;
	}
	if (hosttarget != NULL) {
		ctx->host = strdup(hosttarget);
		if (ctx->host == NULL) {
			ctx->error = ENOMEM;
		}
	}
	ctx->done = 1;
}

static int rizekProcessDNSSDResults(DNSServiceRef serviceRef, int timeoutMillis, int *done) {
	int fd = DNSServiceRefSockFD(serviceRef);
	if (fd < 0) {
		return EIO;
	}
	int64_t deadline = rizekNowMillis() + timeoutMillis;
	while (rizekNowMillis() < deadline && (done == NULL || *done == 0)) {
		int remainingMillis = (int)(deadline - rizekNowMillis());
		if (remainingMillis <= 0) {
			break;
		}
		fd_set readfds;
		FD_ZERO(&readfds);
		FD_SET(fd, &readfds);
		struct timeval tv;
		tv.tv_sec = remainingMillis / 1000;
		tv.tv_usec = (remainingMillis % 1000) * 1000;
		int selected = select(fd + 1, &readfds, NULL, NULL, &tv);
		if (selected > 0 && FD_ISSET(fd, &readfds)) {
			DNSServiceErrorType err = DNSServiceProcessResult(serviceRef);
			if (err != kDNSServiceErr_NoError) {
				return err;
			}
			continue;
		}
		if (selected < 0 && errno == EINTR) {
			continue;
		}
		if (selected < 0) {
			return errno;
		}
		break;
	}
	return 0;
}

static int rizekDNSServiceBrowseSMB(int timeoutMillis, rizekDNSSDService **services, int *count) {
	*services = NULL;
	*count = 0;
	rizekDNSSDBrowseContext ctx = {0};
	DNSServiceRef serviceRef = NULL;
	DNSServiceErrorType err = DNSServiceBrowse(
		&serviceRef,
		0,
		kDNSServiceInterfaceIndexAny,
		"_smb._tcp",
		"local.",
		rizekDNSSDBrowseCallback,
		&ctx
	);
	if (err != kDNSServiceErr_NoError) {
		return err;
	}
	int processErr = rizekProcessDNSSDResults(serviceRef, timeoutMillis, NULL);
	DNSServiceRefDeallocate(serviceRef);
	if (processErr != 0 && ctx.error == 0) {
		ctx.error = processErr;
	}
	if (ctx.error != 0) {
		for (int index = 0; index < ctx.count; index++) {
			free(ctx.services[index].name);
			free(ctx.services[index].regtype);
			free(ctx.services[index].domain);
		}
		free(ctx.services);
		return ctx.error;
	}
	*services = ctx.services;
	*count = ctx.count;
	return 0;
}

static int rizekDNSServiceResolveSMB(const char *name, const char *regtype, const char *domain, int timeoutMillis, char **host) {
	*host = NULL;
	rizekDNSSDResolveContext ctx = {0};
	DNSServiceRef serviceRef = NULL;
	DNSServiceErrorType err = DNSServiceResolve(
		&serviceRef,
		0,
		kDNSServiceInterfaceIndexAny,
		name,
		regtype,
		domain,
		rizekDNSSDResolveCallback,
		&ctx
	);
	if (err != kDNSServiceErr_NoError) {
		return err;
	}
	int processErr = rizekProcessDNSSDResults(serviceRef, timeoutMillis, &ctx.done);
	DNSServiceRefDeallocate(serviceRef);
	if (processErr != 0 && ctx.error == 0) {
		ctx.error = processErr;
	}
	if (ctx.error != 0) {
		free(ctx.host);
		return ctx.error;
	}
	*host = ctx.host;
	return 0;
}

static void rizekFreeDNSSDServices(rizekDNSSDService *services, int count) {
	if (services == NULL) {
		return;
	}
	for (int index = 0; index < count; index++) {
		free(services[index].name);
		free(services[index].regtype);
		free(services[index].domain);
	}
	free(services);
}

static char* rizekNetFSRemountURLForPath(const char *path) {
	@autoreleasepool {
		NSString *itemPath = [NSString stringWithUTF8String:path];
		if (itemPath == nil) {
			return NULL;
		}
		NSURL *itemURL = [NSURL fileURLWithPath:itemPath];
		CFURLRef remountURL = NetFSCopyURLForRemountingVolume((CFURLRef)itemURL);
		if (remountURL == NULL) {
			return NULL;
		}
		NSString *urlString = [(__bridge NSURL *)remountURL absoluteString];
		char *result = urlString != nil ? strdup([urlString UTF8String]) : NULL;
		CFRelease(remountURL);
		return result;
	}
}

static void rizekSetCancelFlag(int *cancelled) {
	if (cancelled != NULL) {
		*cancelled = 1;
	}
}

static int rizekNetFSMountURL(const char *url, int timeoutSeconds, int *cancelled, char ***paths, int *pathCount) {
	@autoreleasepool {
		*paths = NULL;
		*pathCount = 0;
		NSString *urlString = [NSString stringWithUTF8String:url];
		if (urlString == nil) {
			return EINVAL;
		}
		NSURL *nsurl = [NSURL URLWithString:urlString];
		if (nsurl == nil) {
			return EINVAL;
		}

		CFMutableDictionaryRef openOptions = CFDictionaryCreateMutable(
			kCFAllocatorDefault, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFDictionarySetValue(openOptions, kNAUIOptionKey, kNAUIOptionAllowUI);

		CFMutableDictionaryRef mountOptions = CFDictionaryCreateMutable(
			kCFAllocatorDefault, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFDictionarySetValue(mountOptions, kNetFSSoftMountKey, kCFBooleanTrue);
		CFDictionarySetValue(mountOptions, kNetFSAllowSubMountsKey, kCFBooleanTrue);

		dispatch_semaphore_t semaphore = dispatch_semaphore_create(0);
		__block int status = 0;
		__block CFArrayRef mountedPaths = NULL;
		AsyncRequestID requestID = NULL;
		int startStatus = NetFSMountURLAsync(
			(CFURLRef)nsurl,
			NULL,
			NULL,
			NULL,
			openOptions,
			mountOptions,
			&requestID,
			dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0),
			^(int mountStatus, AsyncRequestID completedRequestID, CFArrayRef mountpoints) {
				status = mountStatus;
				if (mountpoints != NULL) {
					mountedPaths = CFRetain(mountpoints);
				}
				dispatch_semaphore_signal(semaphore);
			});

		CFRelease(openOptions);
		CFRelease(mountOptions);

		if (startStatus != 0) {
			return startStatus;
		}

		int attempts = timeoutSeconds * 10;
		if (attempts <= 0) {
			attempts = 1;
		}
		int completed = 0;
		for (int attempt = 0; attempt < attempts; attempt++) {
			if (cancelled != NULL && *cancelled != 0) {
				break;
			}
			dispatch_time_t sliceDeadline = dispatch_time(DISPATCH_TIME_NOW, (int64_t)100 * NSEC_PER_MSEC);
			if (dispatch_semaphore_wait(semaphore, sliceDeadline) == 0) {
				completed = 1;
				break;
			}
		}
		if (!completed) {
			if (requestID != NULL) {
				NetFSMountURLCancel(requestID);
			}
			return -128;
		}

		if (status != 0) {
			if (mountedPaths != NULL) {
				CFRelease(mountedPaths);
			}
			return status;
		}
		if (mountedPaths == NULL) {
			return 0;
		}

		CFIndex count = CFArrayGetCount(mountedPaths);
		if (count <= 0) {
			CFRelease(mountedPaths);
			return 0;
		}

		char **items = calloc((size_t)count, sizeof(char*));
		if (items == NULL) {
			CFRelease(mountedPaths);
			return ENOMEM;
		}

		for (CFIndex index = 0; index < count; index++) {
			CFStringRef pathValue = (CFStringRef)CFArrayGetValueAtIndex(mountedPaths, index);
			if (pathValue == NULL || CFGetTypeID(pathValue) != CFStringGetTypeID()) {
				continue;
			}
			const char *utf8 = CFStringGetCStringPtr(pathValue, kCFStringEncodingUTF8);
			if (utf8 != NULL) {
				items[index] = strdup(utf8);
			} else {
				CFIndex length = CFStringGetMaximumSizeForEncoding(CFStringGetLength(pathValue), kCFStringEncodingUTF8) + 1;
				char *buffer = malloc((size_t)length);
				if (buffer != NULL && CFStringGetCString(pathValue, buffer, length, kCFStringEncodingUTF8)) {
					items[index] = buffer;
				} else if (buffer != NULL) {
					free(buffer);
				}
			}
		}

		CFRelease(mountedPaths);
		*paths = items;
		*pathCount = (int)count;
		return 0;
	}
}

static void rizekFreeStringArray(char **paths, int pathCount) {
	if (paths == NULL) {
		return;
	}
	for (int index = 0; index < pathCount; index++) {
		if (paths[index] != NULL) {
			free(paths[index]);
		}
	}
	free(paths);
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unsafe"
)

type darwinNetworkLocationProvider struct {
	volumes VolumeProvider
}

func newNetworkLocationProvider(volumeProvider VolumeProvider) NetworkLocationProvider {
	return darwinNetworkLocationProvider{volumes: volumeProvider}
}

func (p darwinNetworkLocationProvider) AllowSandboxNetwork() bool {
	return false
}

func (p darwinNetworkLocationProvider) ListNetworkLocations(ctx context.Context) ([]NetworkLocation, error) {
	locations := make([]NetworkLocation, 0)
	locations = append(locations, p.mountedSMBLocations()...)
	locations = append(locations, discoverBonjourSMBLocations(ctx)...)
	return normalizeNetworkLocations(locations), nil
}

func (p darwinNetworkLocationProvider) OpenNetworkLocation(ctx context.Context, location NetworkLocation) (NetworkOpenResult, error) {
	result := NetworkOpenResult{Path: location.URL, MountPaths: []string{}}
	if location.Mounted && location.MountPath != "" {
		result.MountPath = location.MountPath
		result.MountPaths = []string{location.MountPath}
		return result, nil
	}
	smbURL, err := sanitizeSMBURL(location.URL)
	if err != nil {
		return result, err
	}

	cancelFlag := (*C.int)(C.calloc(1, C.size_t(C.sizeof_int)))
	if cancelFlag == nil {
		return result, errors.New("mount smb location failed to allocate cancellation state")
	}
	type mountResponse struct {
		paths []string
		err   error
	}
	done := make(chan mountResponse, 1)
	releaseCancelFlag := make(chan struct{})
	go func() {
		paths, err := darwinMountSMBURL(smbURL, int(networkOpenTimeout/time.Second), cancelFlag)
		done <- mountResponse{paths: paths, err: err}
		<-releaseCancelFlag
		C.free(unsafe.Pointer(cancelFlag))
	}()

	select {
	case <-ctx.Done():
		C.rizekSetCancelFlag(cancelFlag)
		<-done
		close(releaseCancelFlag)
		return NetworkOpenResult{Path: smbURL, MountPaths: []string{}, Canceled: true}, errNetworkLocationCanceled
	case response := <-done:
		close(releaseCancelFlag)
		if response.err != nil {
			return result, response.err
		}
		result.MountPaths = response.paths
		if len(response.paths) > 0 {
			result.MountPath = response.paths[0]
		}
		return result, nil
	}
}

func (p darwinNetworkLocationProvider) mountedSMBLocations() []NetworkLocation {
	if p.volumes == nil {
		return nil
	}
	volumes, err := p.volumes.ListVolumes()
	if err != nil {
		return nil
	}
	locations := make([]NetworkLocation, 0, len(volumes))
	for _, volume := range volumes {
		if volume.MountPath == "" || volume.MountPath == "/" {
			continue
		}
		remountURL := darwinRemountURLForPath(volume.MountPath)
		if remountURL == "" || !strings.HasPrefix(strings.ToLower(remountURL), "smb://") {
			continue
		}
		locations = append(locations, NetworkLocation{
			Name:      volume.Name,
			URL:       remountURL,
			MountPath: volume.MountPath,
			Mounted:   true,
		})
	}
	return locations
}

func darwinRemountURLForPath(path string) string {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	value := C.rizekNetFSRemountURLForPath(cpath)
	if value == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(value))
	return C.GoString(value)
}

func darwinMountSMBURL(value string, timeoutSeconds int, cancelFlag *C.int) ([]string, error) {
	curl := C.CString(value)
	defer C.free(unsafe.Pointer(curl))
	var paths **C.char
	var pathCount C.int
	status := C.rizekNetFSMountURL(curl, C.int(timeoutSeconds), cancelFlag, &paths, &pathCount)
	if paths != nil {
		defer C.rizekFreeStringArray(paths, pathCount)
	}
	if status == -128 {
		return nil, errNetworkLocationCanceled
	}
	if status != 0 {
		return nil, fmt.Errorf("mount smb location failed with status %d", int(status))
	}
	results := make([]string, 0, int(pathCount))
	pathSlice := unsafe.Slice(paths, int(pathCount))
	for _, item := range pathSlice {
		if item == nil {
			continue
		}
		results = append(results, C.GoString(item))
	}
	return results, nil
}

func discoverBonjourSMBLocations(ctx context.Context) []NetworkLocation {
	services := darwinBrowseSMBServices(ctx, 900*time.Millisecond)
	locations := make([]NetworkLocation, 0, len(services))
	for _, service := range services {
		if ctx.Err() != nil {
			break
		}
		resolvedURL := darwinResolveSMBService(ctx, service, 500*time.Millisecond)
		if resolvedURL == "" {
			resolvedURL = fallbackSMBURLForServiceInstance(service.name)
		}
		locations = append(locations, NetworkLocation{
			Name: service.name,
			URL:  resolvedURL,
		})
	}
	return locations
}

type darwinDNSSDService struct {
	name    string
	regtype string
	domain  string
}

func darwinBrowseSMBServices(ctx context.Context, timeout time.Duration) []darwinDNSSDService {
	if ctx.Err() != nil {
		return nil
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil
		}
		if remaining < timeout {
			timeout = remaining
		}
	}
	var cservices *C.rizekDNSSDService
	var count C.int
	status := C.rizekDNSServiceBrowseSMB(C.int(timeout.Milliseconds()), &cservices, &count)
	if cservices != nil {
		defer C.rizekFreeDNSSDServices(cservices, count)
	}
	if status != 0 || count <= 0 {
		return nil
	}
	items := unsafe.Slice(cservices, int(count))
	seen := make(map[string]struct{}, len(items))
	services := make([]darwinDNSSDService, 0, len(items))
	for _, item := range items {
		service := darwinDNSSDService{
			name:    C.GoString(item.name),
			regtype: C.GoString(item.regtype),
			domain:  C.GoString(item.domain),
		}
		if service.name == "" || service.regtype == "" || service.domain == "" {
			continue
		}
		key := strings.ToLower(service.name + "\x00" + service.regtype + "\x00" + service.domain)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		services = append(services, service)
	}
	return services
}

func darwinResolveSMBService(ctx context.Context, service darwinDNSSDService, timeout time.Duration) string {
	if ctx.Err() != nil {
		return ""
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return ""
		}
		if remaining < timeout {
			timeout = remaining
		}
	}
	cname := C.CString(service.name)
	defer C.free(unsafe.Pointer(cname))
	cregtype := C.CString(service.regtype)
	defer C.free(unsafe.Pointer(cregtype))
	cdomain := C.CString(service.domain)
	defer C.free(unsafe.Pointer(cdomain))
	var chost *C.char
	status := C.rizekDNSServiceResolveSMB(cname, cregtype, cdomain, C.int(timeout.Milliseconds()), &chost)
	if chost != nil {
		defer C.free(unsafe.Pointer(chost))
	}
	if status != 0 || chost == nil {
		return ""
	}
	host := strings.TrimSuffix(C.GoString(chost), ".")
	if host == "" {
		return ""
	}
	parsed := url.URL{Scheme: "smb", Host: host}
	return parsed.String()
}

func fallbackSMBURLForServiceInstance(instance string) string {
	host := strings.TrimSpace(instance)
	if host == "" {
		return ""
	}
	host = strings.TrimSuffix(host, ".")
	if !strings.Contains(host, ".") {
		host += ".local"
	}
	parsed := url.URL{Scheme: "smb", Host: host}
	sanitized, err := sanitizeSMBURL(parsed.String())
	if err != nil {
		return ""
	}
	return sanitized
}
