//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework UniformTypeIdentifiers
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <stdlib.h>
#include <sys/stat.h>

#pragma clang diagnostic ignored "-Wunguarded-availability-new"

static char *rizekOpenWithCopyString(NSString *value) {
	if (value == nil) return NULL;
	return strdup([value UTF8String]);
}

static NSString *rizekOpenWithImageDataURL(NSImage *icon);

static NSString *rizekOpenWithIcon(NSWorkspace *workspace, NSString *path) {
	NSImage *icon = [workspace iconForFile:path];
	return rizekOpenWithImageDataURL(icon);
}

static NSString *rizekOpenWithImageDataURL(NSImage *icon) {
	if (icon == nil) return @"";
	NSSize size = NSMakeSize(32.0, 32.0);
	NSImage *sized = [[NSImage alloc] initWithSize:size];
	[sized lockFocus];
	[icon drawInRect:NSMakeRect(0, 0, 32, 32) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1.0];
	[sized unlockFocus];
	CGImageRef imageRef = [sized CGImageForProposedRect:NULL context:nil hints:nil];
	if (imageRef == NULL) { [sized release]; return @""; }
	NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithCGImage:imageRef];
	NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
	NSString *result = png == nil ? @"" : [@"data:image/png;base64," stringByAppendingString:[png base64EncodedStringWithOptions:0]];
	[bitmap release];
	[sized release];
	return result;
}

static NSArray *rizekOpenWithTagValues(UTType *type, NSString *tagClass) {
	if (type == nil) return @[];
	NSArray *values = type.tags[tagClass];
	return values == nil ? @[] : values;
}

static NSDictionary *rizekOpenWithContentTypeDictionary(UTType *type) {
	if (type == nil) return nil;
	return @{
		@"identifier": type.identifier ?: @"",
		@"description": type.localizedDescription ?: @"",
		@"preferredFilenameExtension": type.preferredFilenameExtension ?: @"",
		@"preferredMimeType": type.preferredMIMEType ?: @"",
		@"filenameExtensions": rizekOpenWithTagValues(type, UTTagClassFilenameExtension),
		@"mimeTypes": rizekOpenWithTagValues(type, UTTagClassMIMEType),
		@"referenceUrl": type.referenceURL.absoluteString ?: @"",
		@"dynamic": @(type.isDynamic),
		@"declared": @(type.isDeclared),
		@"public": @(type.isPublicType)
	};
}

static NSDictionary *rizekOpenWithApplicationDictionary(NSURL *url, NSWorkspace *workspace) {
	if (url == nil) return nil;
	NSBundle *bundle = [NSBundle bundleWithURL:url];
	NSString *identifier = bundle.bundleIdentifier ?: @"";
	NSString *name = url.lastPathComponent;
	NSString *executablePath = bundle.executableURL.path ?: @"";
	return @{ @"applicationId": identifier, @"name": name ?: @"", @"path": url.path ?: @"", @"executablePath": executablePath, @"iconDataUrl": rizekOpenWithIcon(workspace, url.path) };
}

static NSArray *rizekOpenWithApplicationDictionariesForContentType(UTType *type, NSWorkspace *workspace) {
	NSArray<NSURL *> *urls = [workspace URLsForApplicationsToOpenContentType:type] ?: @[];
	NSMutableArray *applications = [NSMutableArray array];
	NSMutableSet *seen = [NSMutableSet set];
	for (NSURL *candidateURL in urls) {
		NSBundle *bundle = [NSBundle bundleWithURL:candidateURL];
		NSString *identifier = bundle.bundleIdentifier;
		if (identifier.length == 0 || [seen containsObject:identifier]) continue;
		NSURL *canonicalURL = [workspace URLForApplicationWithBundleIdentifier:identifier] ?: candidateURL;
		NSDictionary *application = rizekOpenWithApplicationDictionary(canonicalURL, workspace);
		if (application != nil) { [applications addObject:application]; [seen addObject:identifier]; }
	}
	return applications;
}

static NSString *rizekOpenWithJSON(id object) {
	NSData *data = [NSJSONSerialization dataWithJSONObject:object options:0 error:nil];
	return data == nil ? @"{}" : [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
}

static void rizekOpenWithOnMain(void (^block)(void)) {
	if ([NSThread isMainThread]) block();
	else dispatch_sync(dispatch_get_main_queue(), block);
}

char *rizekOpenWithContentType(const char *cpath) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"invalid file path" }));
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSURL *url = [NSURL fileURLWithPath:path];
			id contentType = nil;
			NSError *error = nil;
			if (![url getResourceValue:&contentType forKey:NSURLContentTypeKey error:&error]) {
				result = [@{ @"contentType": @"", @"error": error.localizedDescription ?: @"macOS could not determine the file type" } retain];
				return;
			}
			NSString *identifier = [contentType respondsToSelector:@selector(identifier)] ? [contentType identifier] : @"";
			result = [@{ @"contentType": identifier ?: @"" } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithContentTypeInfo(const char *cidentifier) {
	@autoreleasepool {
		NSString *identifier = [NSString stringWithUTF8String:cidentifier];
		if (identifier == nil || identifier.length == 0) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"content type identifier is required" }));
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			UTType *type = [UTType typeWithIdentifier:identifier];
			result = type == nil
				? [@{ @"error": @"macOS could not resolve the content type identifier" } retain]
				: [@{ @"contentType": rizekOpenWithContentTypeDictionary(type) } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithContentTypeForExtension(const char *cextension) {
	@autoreleasepool {
		NSString *extension = [NSString stringWithUTF8String:cextension];
		if (extension == nil) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"filename extension is required" }));
		extension = [[extension stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]] stringByTrimmingCharactersInSet:[NSCharacterSet characterSetWithCharactersInString:@"."]];
		if (extension.length == 0) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"filename extension is required" }));
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			UTType *type = [UTType typeWithFilenameExtension:extension];
			result = type == nil
				? [@{ @"error": @"macOS could not resolve the filename extension" } retain]
				: [@{ @"contentType": rizekOpenWithContentTypeDictionary(type) } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithApplicationsForContentType(const char *cidentifier) {
	@autoreleasepool {
		NSString *identifier = [NSString stringWithUTF8String:cidentifier];
		if (identifier == nil || identifier.length == 0) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"content type identifier is required" }));
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
			UTType *type = [UTType typeWithIdentifier:identifier];
			if (type == nil) {
				result = [@{ @"error": @"macOS could not resolve the content type identifier" } retain];
				return;
			}
			NSURL *defaultURL = [workspace URLForApplicationToOpenContentType:type];
			NSString *defaultID = defaultURL == nil ? @"" : ([NSBundle bundleWithURL:defaultURL].bundleIdentifier ?: @"");
			result = [@{ @"applications": rizekOpenWithApplicationDictionariesForContentType(type, workspace), @"defaultApplicationId": defaultID } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithApplications(const char *cpath) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"invalid file path" }));
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
			NSURL *documentURL = [NSURL fileURLWithPath:path];
			NSArray<NSURL *> *urls = [workspace URLsForApplicationsToOpenURL:documentURL] ?: @[];
			NSURL *defaultURL = [workspace URLForApplicationToOpenURL:documentURL];
			NSMutableArray *applications = [NSMutableArray array];
			NSMutableSet *seen = [NSMutableSet set];
			for (NSURL *candidateURL in urls) {
				NSBundle *bundle = [NSBundle bundleWithURL:candidateURL];
				NSString *identifier = bundle.bundleIdentifier;
				if (identifier.length == 0 || [seen containsObject:identifier]) continue;
				NSURL *canonicalURL = [workspace URLForApplicationWithBundleIdentifier:identifier] ?: candidateURL;
				NSDictionary *application = rizekOpenWithApplicationDictionary(canonicalURL, workspace);
				if (application != nil) { [applications addObject:application]; [seen addObject:identifier]; }
			}
			NSString *defaultID = defaultURL == nil ? @"" : ([NSBundle bundleWithURL:defaultURL].bundleIdentifier ?: @"");
			result = [@{ @"applications": applications, @"defaultApplicationId": defaultID } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithApplication(const char *cidentifier) {
	@autoreleasepool {
		NSString *identifier = [NSString stringWithUTF8String:cidentifier];
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
			NSURL *url = identifier.length == 0 ? nil : [workspace URLForApplicationWithBundleIdentifier:identifier];
			NSDictionary *application = rizekOpenWithApplicationDictionary(url, workspace);
			NSString *resolvedIdentifier = application[@"applicationId"];
			if (application != nil && ![resolvedIdentifier isEqualToString:identifier]) {
				result = [@{ @"installed": @NO, @"error": @"the resolved application bundle identifier changed" } retain];
			} else {
				result = [application == nil ? @{ @"installed": @NO } : @{ @"installed": @YES, @"application": application } retain];
			}
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

char *rizekOpenWithValidateApplication(const char *cpath) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSURL *url = path == nil ? nil : [NSURL fileURLWithPath:path];
			NSBundle *bundle = url == nil ? nil : [NSBundle bundleWithURL:url];
			NSURL *executableURL = bundle.executableURL;
			BOOL executableIsDirectory = NO;
			BOOL executableExists = executableURL != nil && [[NSFileManager defaultManager] fileExistsAtPath:executableURL.path isDirectory:&executableIsDirectory];
			if (bundle == nil || ![[url.pathExtension lowercaseString] isEqualToString:@"app"] || !executableExists || executableIsDirectory || ![[NSFileManager defaultManager] isExecutableFileAtPath:executableURL.path]) {
				result = [@{ @"error": @"the selected item is not a runnable macOS application" } retain];
				return;
			}
			result = [@{ @"application": rizekOpenWithApplicationDictionary(url, [NSWorkspace sharedWorkspace]) } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}

@interface RizekOpenWithCompletion : NSObject
@property(nonatomic, assign) dispatch_semaphore_t semaphore;
@property(nonatomic, copy) NSString *errorText;
@property(nonatomic, assign) BOOL completed;
@end

@implementation RizekOpenWithCompletion
- (instancetype)init {
	self = [super init];
	if (self != nil) self.semaphore = dispatch_semaphore_create(0);
	return self;
}
- (void)dealloc {
	[_errorText release];
	if (_semaphore != nil) dispatch_release(_semaphore);
	[super dealloc];
}
@end

char *rizekOpenWithOpen(const char *cpath, const char *capplicationPath, const char *cexpectedIdentifier, const char *cexpectedExecutablePath, unsigned long long expectedApplicationDevice, unsigned long long expectedApplicationInode, unsigned long long expectedExecutableDevice, unsigned long long expectedExecutableInode) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		NSString *applicationPath = [NSString stringWithUTF8String:capplicationPath];
		NSString *expectedIdentifier = [NSString stringWithUTF8String:cexpectedIdentifier];
		NSString *expectedExecutablePath = [NSString stringWithUTF8String:cexpectedExecutablePath];
		NSURL *documentURL = path == nil ? nil : [NSURL fileURLWithPath:path];
		NSURL *applicationURL = applicationPath == nil ? nil : [NSURL fileURLWithPath:applicationPath];
		struct stat applicationStat;
		if (applicationPath == nil || stat(applicationPath.fileSystemRepresentation, &applicationStat) != 0 || (unsigned long long)applicationStat.st_dev != expectedApplicationDevice || (unsigned long long)applicationStat.st_ino != expectedApplicationInode) {
			return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"the application changed before the file could be opened" }));
		}
		NSBundle *bundle = applicationURL == nil ? nil : [NSBundle bundleWithURL:applicationURL];
		NSURL *executableURL = bundle.executableURL;
		BOOL executableIsDirectory = NO;
		BOOL executableExists = executableURL != nil && [[NSFileManager defaultManager] fileExistsAtPath:executableURL.path isDirectory:&executableIsDirectory];
		if (documentURL == nil || bundle == nil || ![[applicationURL.pathExtension lowercaseString] isEqualToString:@"app"] || !executableExists || executableIsDirectory || ![[NSFileManager defaultManager] isExecutableFileAtPath:executableURL.path]) {
			return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"the application is no longer available" }));
		}
		if (expectedIdentifier.length > 0 && ![bundle.bundleIdentifier isEqualToString:expectedIdentifier]) {
			return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"the application changed before the file could be opened" }));
		}
		if (expectedExecutablePath.length == 0 || ![executableURL.URLByStandardizingPath.path isEqualToString:[NSURL fileURLWithPath:expectedExecutablePath].URLByStandardizingPath.path]) {
			return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"the application executable changed before the file could be opened" }));
		}
		struct stat executableStat;
		if (stat(executableURL.path.fileSystemRepresentation, &executableStat) != 0 || (unsigned long long)executableStat.st_dev != expectedExecutableDevice || (unsigned long long)executableStat.st_ino != expectedExecutableInode) {
			return rizekOpenWithCopyString(rizekOpenWithJSON(@{ @"error": @"the application executable changed before the file could be opened" }));
		}
		RizekOpenWithCompletion *completion = [[RizekOpenWithCompletion alloc] init];
		void (^openBlock)(void) = ^{
			NSWorkspaceOpenConfiguration *configuration = [NSWorkspaceOpenConfiguration configuration];
			[[NSWorkspace sharedWorkspace] openURLs:@[documentURL] withApplicationAtURL:applicationURL configuration:configuration completionHandler:^(NSRunningApplication *application, NSError *error) {
				if (error != nil) completion.errorText = error.localizedDescription;
				completion.completed = YES;
				dispatch_semaphore_signal(completion.semaphore);
			}];
		};
		long waitResult = 0;
		if ([NSThread isMainThread]) {
			openBlock();
			NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:15.0];
			while (!completion.completed && [deadline timeIntervalSinceNow] > 0) {
				[[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
			}
			waitResult = completion.completed ? 0 : 1;
		} else {
			dispatch_async(dispatch_get_main_queue(), openBlock);
			waitResult = dispatch_semaphore_wait(completion.semaphore, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC));
		}
		NSDictionary *result = waitResult != 0
			? @{ @"error": @"timed out waiting for macOS to open the file", @"indeterminate": @YES }
			: completion.errorText == nil ? @{} : @{ @"error": completion.errorText };
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result));
		[completion release];
		return json;
	}
}

@interface RizekOpenWithPanelDelegate : NSObject <NSOpenSavePanelDelegate>
@property(nonatomic, retain) NSSet *recommendedPaths;
@property(nonatomic, assign) NSPopUpButton *filter;
@end

@implementation RizekOpenWithPanelDelegate
- (BOOL)panel:(id)sender shouldEnableURL:(NSURL *)url {
	if ([[url.pathExtension lowercaseString] isEqualToString:@"app"]) {
		return self.filter.indexOfSelectedItem == 1 || [self.recommendedPaths containsObject:url.URLByStandardizingPath.path];
	}
	NSNumber *directory = nil;
	[url getResourceValue:&directory forKey:NSURLIsDirectoryKey error:nil];
	return directory.boolValue;
}
- (void)dealloc { [_recommendedPaths release]; [super dealloc]; }
@end

char *rizekOpenWithChoose(const char *cpath, const char *crecommendedJSON) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		NSString *recommendedJSON = [NSString stringWithUTF8String:crecommendedJSON];
		__block NSDictionary *result = nil;
		rizekOpenWithOnMain(^{
			NSData *data = [recommendedJSON dataUsingEncoding:NSUTF8StringEncoding];
			NSArray *recommended = data == nil ? @[] : ([NSJSONSerialization JSONObjectWithData:data options:0 error:nil] ?: @[]);
			NSMutableSet *recommendedPaths = [NSMutableSet set];
			for (NSString *candidate in recommended) [recommendedPaths addObject:[NSURL fileURLWithPath:candidate].URLByStandardizingPath.path];

			NSOpenPanel *panel = [NSOpenPanel openPanel];
			panel.message = [NSString stringWithFormat:@"Choose an application to open the document “%@”.", path.lastPathComponent ?: @""];
			panel.directoryURL = [NSURL fileURLWithPath:@"/Applications" isDirectory:YES];
			panel.canChooseFiles = YES;
			panel.canChooseDirectories = NO;
			panel.allowsMultipleSelection = NO;
			panel.treatsFilePackagesAsDirectories = NO;
			panel.allowedContentTypes = @[UTTypeApplicationBundle];
			panel.prompt = @"Open";

			NSPopUpButton *filter = [[[NSPopUpButton alloc] initWithFrame:NSMakeRect(0, 0, 240, 26) pullsDown:NO] autorelease];
			[filter addItemsWithTitles:@[@"Recommended Applications", @"All Applications"]];
			NSButton *remember = [NSButton checkboxWithTitle:@"Always Open With" target:nil action:nil];
			NSTextField *enableLabel = [NSTextField labelWithString:@"Enable:"];
			NSStackView *enableRow = [NSStackView stackViewWithViews:@[enableLabel, filter]];
			enableRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
			enableRow.spacing = 8;
			NSStackView *stack = [NSStackView stackViewWithViews:@[enableRow, remember]];
			stack.orientation = NSUserInterfaceLayoutOrientationVertical;
			stack.spacing = 6;
			panel.accessoryView = stack;
			panel.accessoryViewDisclosed = YES;

			RizekOpenWithPanelDelegate *delegate = [[[RizekOpenWithPanelDelegate alloc] init] autorelease];
			delegate.recommendedPaths = recommendedPaths;
			delegate.filter = filter;
			panel.delegate = delegate;
			[filter setTarget:panel];
			[filter setAction:@selector(validateVisibleColumns)];

			if ([panel runModal] != NSModalResponseOK) {
				result = [@{ @"canceled": @YES } retain];
				return;
			}
			NSURL *selected = panel.URL.URLByStandardizingPath;
			result = [@{ @"canceled": @NO, @"remember": @(remember.state == NSControlStateValueOn), @"applicationPath": selected.path ?: @"" } retain];
		});
		char *json = rizekOpenWithCopyString(rizekOpenWithJSON(result ?: @{}));
		[result release];
		return json;
	}
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"os"
	"syscall"
	"unsafe"
)

type darwinOpenWithProvider struct{}

type darwinOpenWithApplicationJSON struct {
	ApplicationID  string `json:"applicationId"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	ExecutablePath string `json:"executablePath"`
	IconDataURL    string `json:"iconDataUrl"`
}

type darwinOpenWithContentTypeJSON struct {
	Identifier                 string   `json:"identifier"`
	Description                string   `json:"description"`
	PreferredFilenameExtension string   `json:"preferredFilenameExtension"`
	PreferredMIMEType          string   `json:"preferredMimeType"`
	FilenameExtensions         []string `json:"filenameExtensions"`
	MIMETypes                  []string `json:"mimeTypes"`
	ReferenceURL               string   `json:"referenceUrl"`
	Dynamic                    bool     `json:"dynamic"`
	Declared                   bool     `json:"declared"`
	Public                     bool     `json:"public"`
}

func newOpenWithProvider() openWithProvider { return darwinOpenWithProvider{} }

func openWithDarwinJSON(call func() *C.char, target any) error {
	value := call()
	if value == nil {
		return errors.New("macOS Open With returned no result")
	}
	defer C.free(unsafe.Pointer(value))
	return json.Unmarshal([]byte(C.GoString(value)), target)
}

func withOpenWithCString(value string, call func(*C.char) *C.char, target any) error {
	cvalue := C.CString(value)
	defer C.free(unsafe.Pointer(cvalue))
	return openWithDarwinJSON(func() *C.char { return call(cvalue) }, target)
}

func nativeApplicationFromDarwin(value darwinOpenWithApplicationJSON) nativeOpenWithApplication {
	application := nativeOpenWithApplication{ApplicationID: value.ApplicationID, Name: value.Name, Path: value.Path, IconDataURL: value.IconDataURL, ExecutablePath: value.ExecutablePath}
	application.Identity, _ = os.Stat(value.Path)
	application.ExecutableIdentity, _ = os.Stat(value.ExecutablePath)
	return application
}

func contentTypeInfoFromDarwin(value darwinOpenWithContentTypeJSON) OpenWithContentTypeInfo {
	return OpenWithContentTypeInfo{
		Identifier:                 value.Identifier,
		Description:                value.Description,
		PreferredFilenameExtension: value.PreferredFilenameExtension,
		PreferredMIMEType:          value.PreferredMIMEType,
		FilenameExtensions:         append([]string{}, value.FilenameExtensions...),
		MIMETypes:                  append([]string{}, value.MIMETypes...),
		ReferenceURL:               value.ReferenceURL,
		Dynamic:                    value.Dynamic,
		Declared:                   value.Declared,
		Public:                     value.Public,
	}
}

func (darwinOpenWithProvider) ContentType(path string) (string, error) {
	var result struct {
		ContentType string `json:"contentType"`
		Error       string `json:"error"`
	}
	err := withOpenWithCString(path, func(value *C.char) *C.char { return C.rizekOpenWithContentType(value) }, &result)
	if err != nil {
		return "", err
	}
	if result.Error != "" {
		return result.ContentType, errors.New(result.Error)
	}
	return result.ContentType, nil
}

func (darwinOpenWithProvider) ContentTypeInfo(identifier string) (OpenWithContentTypeInfo, error) {
	var result struct {
		ContentType darwinOpenWithContentTypeJSON `json:"contentType"`
		Error       string                        `json:"error"`
	}
	err := withOpenWithCString(identifier, func(value *C.char) *C.char { return C.rizekOpenWithContentTypeInfo(value) }, &result)
	if err != nil {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, err
	}
	if result.Error != "" {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New(result.Error)
	}
	info := contentTypeInfoFromDarwin(result.ContentType)
	if info.FilenameExtensions == nil {
		info.FilenameExtensions = []string{}
	}
	if info.MIMETypes == nil {
		info.MIMETypes = []string{}
	}
	return info, nil
}

func (darwinOpenWithProvider) ContentTypeForExtension(extension string) (OpenWithContentTypeInfo, error) {
	var result struct {
		ContentType darwinOpenWithContentTypeJSON `json:"contentType"`
		Error       string                        `json:"error"`
	}
	err := withOpenWithCString(extension, func(value *C.char) *C.char { return C.rizekOpenWithContentTypeForExtension(value) }, &result)
	if err != nil {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, err
	}
	if result.Error != "" {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New(result.Error)
	}
	info := contentTypeInfoFromDarwin(result.ContentType)
	if info.FilenameExtensions == nil {
		info.FilenameExtensions = []string{}
	}
	if info.MIMETypes == nil {
		info.MIMETypes = []string{}
	}
	return info, nil
}

func (darwinOpenWithProvider) Applications(path string) ([]nativeOpenWithApplication, string, error) {
	var result struct {
		Applications []darwinOpenWithApplicationJSON `json:"applications"`
		DefaultID    string                          `json:"defaultApplicationId"`
		Error        string                          `json:"error"`
	}
	err := withOpenWithCString(path, func(value *C.char) *C.char { return C.rizekOpenWithApplications(value) }, &result)
	if err != nil {
		return nil, "", err
	}
	if result.Error != "" {
		return nil, "", errors.New(result.Error)
	}
	applications := make([]nativeOpenWithApplication, 0, len(result.Applications))
	for _, application := range result.Applications {
		applications = append(applications, nativeApplicationFromDarwin(application))
	}
	return applications, result.DefaultID, nil
}

func (darwinOpenWithProvider) ApplicationsForContentType(contentType string) ([]nativeOpenWithApplication, string, error) {
	var result struct {
		Applications []darwinOpenWithApplicationJSON `json:"applications"`
		DefaultID    string                          `json:"defaultApplicationId"`
		Error        string                          `json:"error"`
	}
	err := withOpenWithCString(contentType, func(value *C.char) *C.char { return C.rizekOpenWithApplicationsForContentType(value) }, &result)
	if err != nil {
		return nil, "", err
	}
	if result.Error != "" {
		return nil, "", errors.New(result.Error)
	}
	applications := make([]nativeOpenWithApplication, 0, len(result.Applications))
	for _, application := range result.Applications {
		applications = append(applications, nativeApplicationFromDarwin(application))
	}
	return applications, result.DefaultID, nil
}

func (darwinOpenWithProvider) Application(applicationID string) (nativeOpenWithApplication, bool, error) {
	var result struct {
		Installed   bool                          `json:"installed"`
		Application darwinOpenWithApplicationJSON `json:"application"`
		Error       string                        `json:"error"`
	}
	err := withOpenWithCString(applicationID, func(value *C.char) *C.char { return C.rizekOpenWithApplication(value) }, &result)
	if err != nil {
		return nativeOpenWithApplication{}, false, err
	}
	if result.Error != "" {
		return nativeOpenWithApplication{}, false, errors.New(result.Error)
	}
	if err := validateDarwinResolvedApplicationID(applicationID, result.Installed, result.Application); err != nil {
		return nativeOpenWithApplication{}, false, err
	}
	return nativeApplicationFromDarwin(result.Application), result.Installed, nil
}

func validateDarwinResolvedApplicationID(requestedID string, installed bool, application darwinOpenWithApplicationJSON) error {
	if installed && application.ApplicationID != requestedID {
		return errors.New("the resolved application bundle identifier changed")
	}
	return nil
}

func (darwinOpenWithProvider) Open(path string, application nativeOpenWithApplication) error {
	if err := revalidateDarwinOpenWithApplication(application); err != nil {
		return err
	}
	applicationDevice, applicationInode, ok := darwinOpenWithFileIdentity(application.Identity)
	if !ok {
		return errors.New("the application identity is unavailable")
	}
	executableDevice, executableInode, ok := darwinOpenWithFileIdentity(application.ExecutableIdentity)
	if !ok {
		return errors.New("the application executable identity is unavailable")
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	capp := C.CString(application.Path)
	defer C.free(unsafe.Pointer(capp))
	cidentifier := C.CString(application.ApplicationID)
	defer C.free(unsafe.Pointer(cidentifier))
	cexecutable := C.CString(application.ExecutablePath)
	defer C.free(unsafe.Pointer(cexecutable))
	var result struct {
		Error         string `json:"error"`
		Indeterminate bool   `json:"indeterminate"`
	}
	err := openWithDarwinJSON(func() *C.char {
		return C.rizekOpenWithOpen(cpath, capp, cidentifier, cexecutable, C.ulonglong(applicationDevice), C.ulonglong(applicationInode), C.ulonglong(executableDevice), C.ulonglong(executableInode))
	}, &result)
	if err != nil {
		return err
	}
	if result.Error != "" {
		if result.Indeterminate {
			return &openWithLaunchIndeterminateError{message: result.Error}
		}
		return errors.New(result.Error)
	}
	return nil
}

func darwinOpenWithFileIdentity(info os.FileInfo) (uint64, uint64, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return 0, 0, false
	}
	return uint64(stat.Dev), uint64(stat.Ino), true
}

func revalidateDarwinOpenWithApplication(application nativeOpenWithApplication) error {
	currentIdentity, err := os.Stat(application.Path)
	if err != nil || application.Identity == nil || !os.SameFile(application.Identity, currentIdentity) {
		return errors.New("the application changed before the file could be opened")
	}
	currentExecutableIdentity, err := os.Stat(application.ExecutablePath)
	if err != nil || application.ExecutableIdentity == nil || !os.SameFile(application.ExecutableIdentity, currentExecutableIdentity) || !currentExecutableIdentity.Mode().IsRegular() || currentExecutableIdentity.Mode().Perm()&0o111 == 0 {
		return errors.New("the application executable changed before the file could be opened")
	}
	return nil
}

func (darwinOpenWithProvider) Choose(path string, recommended []nativeOpenWithApplication) (nativeOpenWithChoice, error) {
	paths := make([]string, 0, len(recommended))
	for _, application := range recommended {
		if application.Path != "" {
			paths = append(paths, application.Path)
		}
	}
	data, _ := json.Marshal(paths)
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	crecommended := C.CString(string(data))
	defer C.free(unsafe.Pointer(crecommended))
	var result struct {
		Canceled        bool   `json:"canceled"`
		Remember        bool   `json:"remember"`
		ApplicationPath string `json:"applicationPath"`
		Error           string `json:"error"`
	}
	err := openWithDarwinJSON(func() *C.char { return C.rizekOpenWithChoose(cpath, crecommended) }, &result)
	if err != nil {
		return nativeOpenWithChoice{}, err
	}
	if result.Error != "" {
		return nativeOpenWithChoice{}, errors.New(result.Error)
	}
	return nativeOpenWithChoice{Canceled: result.Canceled, Remember: result.Remember, Application: nativeOpenWithApplication{Path: result.ApplicationPath}}, nil
}

func (darwinOpenWithProvider) ValidateApplication(path string) (nativeOpenWithApplication, error) {
	var result struct {
		Application darwinOpenWithApplicationJSON `json:"application"`
		Error       string                        `json:"error"`
	}
	err := withOpenWithCString(path, func(value *C.char) *C.char { return C.rizekOpenWithValidateApplication(value) }, &result)
	if err != nil {
		return nativeOpenWithApplication{}, err
	}
	if result.Error != "" {
		return nativeOpenWithApplication{}, errors.New(result.Error)
	}
	return nativeApplicationFromDarwin(result.Application), nil
}
