export namespace fsbrowser {

	export class VirtualResultSort {
	    column: string;
	    direction: string;

	    static createFrom(source: any = {}) {
	        return new VirtualResultSort(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.column = source["column"];
	        this.direction = source["direction"];
	    }
	}
	export class ArchiveBrowseDirectoryRequest {
	    path: string;
	    sort: VirtualResultSort;
	    focusPath?: string;
	    refreshSource?: boolean;
	    hideMacOSClutter?: boolean;

	    static createFrom(source: any = {}) {
	        return new ArchiveBrowseDirectoryRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.focusPath = source["focusPath"];
	        this.refreshSource = source["refreshSource"];
	        this.hideMacOSClutter = source["hideMacOSClutter"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VirtualResultSelectionSnapshot {
	    token: string;
	    generation: string;
	    version: number;
	    selectedCount: number;
	    selectedFileBytes: number;

	    static createFrom(source: any = {}) {
	        return new VirtualResultSelectionSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.generation = source["generation"];
	        this.version = source["version"];
	        this.selectedCount = source["selectedCount"];
	        this.selectedFileBytes = source["selectedFileBytes"];
	    }
	}
	export class VirtualResultCleanupWarning {
	    code: string;
	    message: string;

	    static createFrom(source: any = {}) {
	        return new VirtualResultCleanupWarning(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	}
	export class PathSegment {
	    label: string;
	    target: string;
	    root: boolean;

	    static createFrom(source: any = {}) {
	        return new PathSegment(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.target = source["target"];
	        this.root = source["root"];
	    }
	}
	export class VirtualResultDescriptor {
	    sessionId: string;
	    generation: string;
	    path: string;
	    displayPath: string;
	    locationKind: string;
	    parentPath?: string;
	    parentDisplayPath?: string;
	    parentFocusPath?: string;
	    pathSegments: PathSegment[];
	    persistable: boolean;
	    totalCount: number;
	    fileCount: number;
	    directoryCount: number;
	    knownFileBytes: number;
	    partial: boolean;
	    truncated: boolean;
	    orderVersion: number;
	    sort: VirtualResultSort;
	    cleanupWarning?: VirtualResultCleanupWarning;
	    rejectedEntries?: number;

	    static createFrom(source: any = {}) {
	        return new VirtualResultDescriptor(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.generation = source["generation"];
	        this.path = source["path"];
	        this.displayPath = source["displayPath"];
	        this.locationKind = source["locationKind"];
	        this.parentPath = source["parentPath"];
	        this.parentDisplayPath = source["parentDisplayPath"];
	        this.parentFocusPath = source["parentFocusPath"];
	        this.pathSegments = this.convertValues(source["pathSegments"], PathSegment);
	        this.persistable = source["persistable"];
	        this.totalCount = source["totalCount"];
	        this.fileCount = source["fileCount"];
	        this.directoryCount = source["directoryCount"];
	        this.knownFileBytes = source["knownFileBytes"];
	        this.partial = source["partial"];
	        this.truncated = source["truncated"];
	        this.orderVersion = source["orderVersion"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.cleanupWarning = this.convertValues(source["cleanupWarning"], VirtualResultCleanupWarning);
	        this.rejectedEntries = source["rejectedEntries"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveBrowseDirectoryResult {
	    descriptor: VirtualResultDescriptor;
	    selection: VirtualResultSelectionSnapshot;
	    focusOffset?: number;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveBrowseDirectoryResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.descriptor = this.convertValues(source["descriptor"], VirtualResultDescriptor);
	        this.selection = this.convertValues(source["selection"], VirtualResultSelectionSnapshot);
	        this.focusOffset = source["focusOffset"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveBrowseIndexPreflightResult {
	    sourcePath: string;
	    materializationNeeded: boolean;
	    temporaryBytesKnown: boolean;
	    temporaryBytes: number;
	    warningThresholdBytes: number;
	    largePayloadWarning: boolean;
	    availableBytesKnown: boolean;
	    availableBytes: number;
	    requiredBytes: number;
	    minimumFreeBytes: number;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveBrowseIndexPreflightResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.materializationNeeded = source["materializationNeeded"];
	        this.temporaryBytesKnown = source["temporaryBytesKnown"];
	        this.temporaryBytes = source["temporaryBytes"];
	        this.warningThresholdBytes = source["warningThresholdBytes"];
	        this.largePayloadWarning = source["largePayloadWarning"];
	        this.availableBytesKnown = source["availableBytesKnown"];
	        this.availableBytes = source["availableBytes"];
	        this.requiredBytes = source["requiredBytes"];
	        this.minimumFreeBytes = source["minimumFreeBytes"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }
	}
	export class ArchiveBrowseIndexRequest {
	    sourcePath: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveBrowseIndexRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	    }
	}
	export class ArchiveWorkerSnapshot {
	    workerId: number;
	    status: string;
	    fromPath: string;
	    toPath: string;
	    fileSizeBytes: number;
	    processedBytes: number;
	    percent: number;
	    speedBytesPerSecond: number;
	    remainingSeconds: number;

	    static createFrom(source: any = {}) {
	        return new ArchiveWorkerSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workerId = source["workerId"];
	        this.status = source["status"];
	        this.fromPath = source["fromPath"];
	        this.toPath = source["toPath"];
	        this.fileSizeBytes = source["fileSizeBytes"];
	        this.processedBytes = source["processedBytes"];
	        this.percent = source["percent"];
	        this.speedBytesPerSecond = source["speedBytesPerSecond"];
	        this.remainingSeconds = source["remainingSeconds"];
	    }
	}
	export class ArchiveBrowseIndexSnapshot {
	    operationId: string;
	    status: string;
	    sourcePath: string;
	    sessionId?: string;
	    path?: string;
	    displayPath?: string;
	    countedEntries: number;
	    processedEntries: number;
	    countedBytes: number;
	    processedBytes: number;
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    canceled: boolean;
	    worker: ArchiveWorkerSnapshot;
	    phase: string;
	    pauseReason?: string;
	    failureCode?: string;
	    temporaryBytesKnown: boolean;
	    temporaryBytes: number;
	    availableBytesKnown: boolean;
	    availableBytes: number;
	    requiredBytes: number;
	    minimumFreeBytes: number;
	    error?: string;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveBrowseIndexSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.status = source["status"];
	        this.sourcePath = source["sourcePath"];
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.displayPath = source["displayPath"];
	        this.countedEntries = source["countedEntries"];
	        this.processedEntries = source["processedEntries"];
	        this.countedBytes = source["countedBytes"];
	        this.processedBytes = source["processedBytes"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.canceled = source["canceled"];
	        this.worker = this.convertValues(source["worker"], ArchiveWorkerSnapshot);
	        this.phase = source["phase"];
	        this.pauseReason = source["pauseReason"];
	        this.failureCode = source["failureCode"];
	        this.temporaryBytesKnown = source["temporaryBytesKnown"];
	        this.temporaryBytes = source["temporaryBytes"];
	        this.availableBytesKnown = source["availableBytesKnown"];
	        this.availableBytes = source["availableBytes"];
	        this.requiredBytes = source["requiredBytes"];
	        this.minimumFreeBytes = source["minimumFreeBytes"];
	        this.error = source["error"];
	        this.message = source["message"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveCompressionLevelCapability {
	    value: string;
	    label: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveCompressionLevelCapability(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	    }
	}
	export class FileOperationBehavior {
	    unreadableSources: string;
	    strictSourceChecks: boolean;
	    keepPartiallyMovedRoots: boolean;
	    extendedAttributes: string;
	    syncBeforeCommit: boolean;
	    verifyAfterWrite: boolean;

	    static createFrom(source: any = {}) {
	        return new FileOperationBehavior(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.unreadableSources = source["unreadableSources"];
	        this.strictSourceChecks = source["strictSourceChecks"];
	        this.keepPartiallyMovedRoots = source["keepPartiallyMovedRoots"];
	        this.extendedAttributes = source["extendedAttributes"];
	        this.syncBeforeCommit = source["syncBeforeCommit"];
	        this.verifyAfterWrite = source["verifyAfterWrite"];
	    }
	}
	export class OperationSelectionRef {
	    id: string;
	    sessionId: string;
	    generation: string;
	    selectionVersion: number;
	    orderVersion?: number;
	    sort?: VirtualResultSort;

	    static createFrom(source: any = {}) {
	        return new OperationSelectionRef(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.sessionId = source["sessionId"];
	        this.generation = source["generation"];
	        this.selectionVersion = source["selectionVersion"];
	        this.orderVersion = source["orderVersion"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CopySource {
	    path: string;
	    name?: string;
	    kind?: string;

	    static createFrom(source: any = {}) {
	        return new CopySource(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	    }
	}
	export class OperationSourceInput {
	    sources?: CopySource[];
	    selectionRef?: OperationSelectionRef;

	    static createFrom(source: any = {}) {
	        return new OperationSourceInput(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sources = this.convertValues(source["sources"], CopySource);
	        this.selectionRef = this.convertValues(source["selectionRef"], OperationSelectionRef);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveCreationRequest {
	    source: OperationSourceInput;
	    targetPath: string;
	    format: string;
	    compressionLevel: string;
	    conflictPolicy: string;
	    skipMacOSClutter: boolean;
	    separateArchives: boolean;
	    speedLimitBytes: number;
	    queue: string;
	    behavior: FileOperationBehavior;

	    static createFrom(source: any = {}) {
	        return new ArchiveCreationRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], OperationSourceInput);
	        this.targetPath = source["targetPath"];
	        this.format = source["format"];
	        this.compressionLevel = source["compressionLevel"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.skipMacOSClutter = source["skipMacOSClutter"];
	        this.separateArchives = source["separateArchives"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	        this.queue = source["queue"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveExtractionRequest {
	    archivePath: string;
	    createArchiveFolders: boolean;
	    scope: string;
	    source: OperationSourceInput;
	    selectedEntryIDs?: number[];
	    targetPath: string;
	    conflictPolicy: string;
	    speedLimitBytes: number;
	    workers: number;
	    queue: string;
	    behavior: FileOperationBehavior;

	    static createFrom(source: any = {}) {
	        return new ArchiveExtractionRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.archivePath = source["archivePath"];
	        this.createArchiveFolders = source["createArchiveFolders"];
	        this.scope = source["scope"];
	        this.source = this.convertValues(source["source"], OperationSourceInput);
	        this.selectedEntryIDs = source["selectedEntryIDs"];
	        this.targetPath = source["targetPath"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	        this.workers = source["workers"];
	        this.queue = source["queue"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveFormatCapability {
	    id: string;
	    extension: string;
	    aliases: string[];
	    suffixes: string[];
	    container: boolean;
	    stream: boolean;
	    supportsSymlinks: boolean;
	    defaultCompressionLevel: string;
	    compressionLevels: ArchiveCompressionLevelCapability[];

	    static createFrom(source: any = {}) {
	        return new ArchiveFormatCapability(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.extension = source["extension"];
	        this.aliases = source["aliases"];
	        this.suffixes = source["suffixes"];
	        this.container = source["container"];
	        this.stream = source["stream"];
	        this.supportsSymlinks = source["supportsSymlinks"];
	        this.defaultCompressionLevel = source["defaultCompressionLevel"];
	        this.compressionLevels = this.convertValues(source["compressionLevels"], ArchiveCompressionLevelCapability);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ArchiveOpenSnapshot {
	    operationId: string;
	    path: string;
	    displayName: string;
	    status: string;
	    phase: string;
	    processedBytes: number;
	    totalBytes: number;
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    cancelRequested: boolean;
	    launchAttempted: boolean;
	    launcher?: string;
	    warning?: string;
	    error?: string;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new ArchiveOpenSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.path = source["path"];
	        this.displayName = source["displayName"];
	        this.status = source["status"];
	        this.phase = source["phase"];
	        this.processedBytes = source["processedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.cancelRequested = source["cancelRequested"];
	        this.launchAttempted = source["launchAttempted"];
	        this.launcher = source["launcher"];
	        this.warning = source["warning"];
	        this.error = source["error"];
	        this.message = source["message"];
	    }
	}
	export class ArchiveTemporaryStoragePreferences {
	    nestedArchiveWarningBytes: number;
	    minimumFreeReserveBytes: number;
	    nativeOpenMaxEntryBytes: number;
	    viewerMaxEntryBytes: number;
	    staleOpenRetentionHours: number;
	    temporaryBase: string;
	    indexEntryPromptThreshold: number;
	    compressedWorkRatio: number;

	    static createFrom(source: any = {}) {
	        return new ArchiveTemporaryStoragePreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nestedArchiveWarningBytes = source["nestedArchiveWarningBytes"];
	        this.minimumFreeReserveBytes = source["minimumFreeReserveBytes"];
	        this.nativeOpenMaxEntryBytes = source["nativeOpenMaxEntryBytes"];
	        this.viewerMaxEntryBytes = source["viewerMaxEntryBytes"];
	        this.staleOpenRetentionHours = source["staleOpenRetentionHours"];
	        this.temporaryBase = source["temporaryBase"];
	        this.indexEntryPromptThreshold = source["indexEntryPromptThreshold"];
	        this.compressedWorkRatio = source["compressedWorkRatio"];
	    }
	}

	export class CacheClearResult {
	    thumbnailCleared: boolean;
	    backendIconCleared: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new CacheClearResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.thumbnailCleared = source["thumbnailCleared"];
	        this.backendIconCleared = source["backendIconCleared"];
	        this.error = source["error"];
	    }
	}
	export class CopyOperationRequest {
	    source: OperationSourceInput;
	    targetPath: string;
	    targetIsDirectory: boolean;
	    conflictPolicy: string;
	    skipMacOSClutter: boolean;
	    speedLimitBytes: number;
	    workers: number;
	    queue: string;
	    behavior: FileOperationBehavior;

	    static createFrom(source: any = {}) {
	        return new CopyOperationRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], OperationSourceInput);
	        this.targetPath = source["targetPath"];
	        this.targetIsDirectory = source["targetIsDirectory"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.skipMacOSClutter = source["skipMacOSClutter"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	        this.workers = source["workers"];
	        this.queue = source["queue"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class CreateDirectoryResult {
	    operationId: string;
	    path: string;
	    name: string;
	    alreadyExists: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new CreateDirectoryResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.alreadyExists = source["alreadyExists"];
	        this.error = source["error"];
	    }
	}
	export class DeleteOperationRequest {
	    source: OperationSourceInput;
	    queue: string;
	    mode: string;
	    behavior: FileOperationBehavior;

	    static createFrom(source: any = {}) {
	        return new DeleteOperationRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], OperationSourceInput);
	        this.queue = source["queue"];
	        this.mode = source["mode"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OperationIssue {
	    path: string;
	    target?: string;
	    message: string;
	    code?: string;
	    category?: string;
	    stage?: string;
	    severity?: string;
	    technicalDetail?: string;
	    recoverable: boolean;
	    mountPath?: string;

	    static createFrom(source: any = {}) {
	        return new OperationIssue(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.target = source["target"];
	        this.message = source["message"];
	        this.code = source["code"];
	        this.category = source["category"];
	        this.stage = source["stage"];
	        this.severity = source["severity"];
	        this.technicalDetail = source["technicalDetail"];
	        this.recoverable = source["recoverable"];
	        this.mountPath = source["mountPath"];
	    }
	}
	export class FileEntryMetadata {
	    supported?: number;
	    available?: number;
	    loading?: number;
	    failed?: number;
	    createdUnixMillis?: number;
	    changedUnixMillis?: number;
	    accessedUnixMillis?: number;
	    uid?: number;
	    gid?: number;
	    posixMode?: number;
	    compressedSizeBytes?: number;

	    static createFrom(source: any = {}) {
	        return new FileEntryMetadata(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.available = source["available"];
	        this.loading = source["loading"];
	        this.failed = source["failed"];
	        this.createdUnixMillis = source["createdUnixMillis"];
	        this.changedUnixMillis = source["changedUnixMillis"];
	        this.accessedUnixMillis = source["accessedUnixMillis"];
	        this.uid = source["uid"];
	        this.gid = source["gid"];
	        this.posixMode = source["posixMode"];
	        this.compressedSizeBytes = source["compressedSizeBytes"];
	    }
	}
	export class FileEntry {
	    name: string;
	    extension: string;
	    iconKey: string;
	    kind: string;
	    locationKind?: string;
	    sizeBytes: number;
	    modifiedUnixMillis: number;
	    isDir: boolean;
	    isParent: boolean;
	    isHidden: boolean;
	    accessDenied: boolean;
	    isSymlink: boolean;
	    symlinkTarget?: string;
	    isBrokenSymlink: boolean;
	    path: string;
	    parentPath?: string;
	    displayPath?: string;
	    displayParentPath?: string;
	    metadataError?: string;
	    metadata?: FileEntryMetadata;

	    static createFrom(source: any = {}) {
	        return new FileEntry(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.extension = source["extension"];
	        this.iconKey = source["iconKey"];
	        this.kind = source["kind"];
	        this.locationKind = source["locationKind"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedUnixMillis = source["modifiedUnixMillis"];
	        this.isDir = source["isDir"];
	        this.isParent = source["isParent"];
	        this.isHidden = source["isHidden"];
	        this.accessDenied = source["accessDenied"];
	        this.isSymlink = source["isSymlink"];
	        this.symlinkTarget = source["symlinkTarget"];
	        this.isBrokenSymlink = source["isBrokenSymlink"];
	        this.path = source["path"];
	        this.parentPath = source["parentPath"];
	        this.displayPath = source["displayPath"];
	        this.displayParentPath = source["displayParentPath"];
	        this.metadataError = source["metadataError"];
	        this.metadata = this.convertValues(source["metadata"], FileEntryMetadata);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirectoryListing {
	    path: string;
	    parentPath: string;
	    locationKind: string;
	    displayPath: string;
	    pathSegments: PathSegment[];
	    parentFocusPath?: string;
	    persistable: boolean;
	    entries: FileEntry[];
	    fileCount: number;
	    dirCount: number;
	    totalFileBytes: number;
	    error?: string;
	    failure?: OperationIssue;

	    static createFrom(source: any = {}) {
	        return new DirectoryListing(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.parentPath = source["parentPath"];
	        this.locationKind = source["locationKind"];
	        this.displayPath = source["displayPath"];
	        this.pathSegments = this.convertValues(source["pathSegments"], PathSegment);
	        this.parentFocusPath = source["parentFocusPath"];
	        this.persistable = source["persistable"];
	        this.entries = this.convertValues(source["entries"], FileEntry);
	        this.fileCount = source["fileCount"];
	        this.dirCount = source["dirCount"];
	        this.totalFileBytes = source["totalFileBytes"];
	        this.error = source["error"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirectoryOpenRequest {
	    requestId: string;
	    path: string;
	    sort: VirtualResultSort;
	    focusPath?: string;
	    hideMacOSClutter?: boolean;

	    static createFrom(source: any = {}) {
	        return new DirectoryOpenRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.path = source["path"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.focusPath = source["focusPath"];
	        this.hideMacOSClutter = source["hideMacOSClutter"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirectoryOpenResult {
	    requestId: string;
	    listing?: DirectoryListing;
	    descriptor?: VirtualResultDescriptor;
	    selection?: VirtualResultSelectionSnapshot;
	    focusOffset?: number;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new DirectoryOpenResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.listing = this.convertValues(source["listing"], DirectoryListing);
	        this.descriptor = this.convertValues(source["descriptor"], VirtualResultDescriptor);
	        this.selection = this.convertValues(source["selection"], VirtualResultSelectionSnapshot);
	        this.focusOffset = source["focusOffset"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DirectorySizeCountSnapshot {
	    sessionId: string;
	    path: string;
	    status: string;
	    bytes: number;
	    files: number;
	    dirs: number;
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    canceled: boolean;
	    warning?: string;
	    error?: string;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new DirectorySizeCountSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.status = source["status"];
	        this.bytes = source["bytes"];
	        this.files = source["files"];
	        this.dirs = source["dirs"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.canceled = source["canceled"];
	        this.warning = source["warning"];
	        this.error = source["error"];
	        this.message = source["message"];
	    }
	}
	export class EjectVolumeResult {
	    mountPath: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new EjectVolumeResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mountPath = source["mountPath"];
	        this.error = source["error"];
	    }
	}
	export class FileChunk {
	    path: string;
	    offset: number;
	    bytesRead: number;
	    totalBytes: number;
	    mode: string;
	    content: string;
	    truncated: boolean;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileChunk(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.offset = source["offset"];
	        this.bytesRead = source["bytesRead"];
	        this.totalBytes = source["totalBytes"];
	        this.mode = source["mode"];
	        this.content = source["content"];
	        this.truncated = source["truncated"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }
	}
	export class FileDescription {
	    path: string;
	    description: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileDescription(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.description = source["description"];
	        this.error = source["error"];
	    }
	}


	export class FileIcon {
	    key: string;
	    dataUrl: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileIcon(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.dataUrl = source["dataUrl"];
	        this.error = source["error"];
	    }
	}
	export class FileIconRequest {
	    key: string;
	    path: string;
	    isDir: boolean;
	    extension: string;
	    refresh: boolean;

	    static createFrom(source: any = {}) {
	        return new FileIconRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	        this.extension = source["extension"];
	        this.refresh = source["refresh"];
	    }
	}

	export class FileOperationCloseAfterAttention {
	    copy: boolean;
	    move: boolean;
	    delete: boolean;
	    extract: boolean;
	    compress: boolean;

	    static createFrom(source: any = {}) {
	        return new FileOperationCloseAfterAttention(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.copy = source["copy"];
	        this.move = source["move"];
	        this.delete = source["delete"];
	        this.extract = source["extract"];
	        this.compress = source["compress"];
	    }
	}
	export class FileOperationConflictSummary {
	    overwriteable: number;
	    sourceNewer: number;
	    sourceNotNewer: number;
	    overwriteUnavailable: number;
	    incompatible: number;
	    unreadable: number;
	    examples: OperationIssue[];
	    omitted: number;

	    static createFrom(source: any = {}) {
	        return new FileOperationConflictSummary(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.overwriteable = source["overwriteable"];
	        this.sourceNewer = source["sourceNewer"];
	        this.sourceNotNewer = source["sourceNotNewer"];
	        this.overwriteUnavailable = source["overwriteUnavailable"];
	        this.incompatible = source["incompatible"];
	        this.unreadable = source["unreadable"];
	        this.examples = this.convertValues(source["examples"], OperationIssue);
	        this.omitted = source["omitted"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileOperationDefaultsRecommendation {
	    topology: string;
	    selectedWorkers?: number;
	    effectiveWorkers?: number;
	    selectedSpeedLimitBytes?: number;
	    effectiveSpeedLimitBytes?: number;
	    conflictDefault?: string;
	    queueDefault: string;
	    copySkipMacOSClutter: boolean;
	    behavior: FileOperationBehavior;
	    deleteModeDefault?: string;

	    static createFrom(source: any = {}) {
	        return new FileOperationDefaultsRecommendation(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.topology = source["topology"];
	        this.selectedWorkers = source["selectedWorkers"];
	        this.effectiveWorkers = source["effectiveWorkers"];
	        this.selectedSpeedLimitBytes = source["selectedSpeedLimitBytes"];
	        this.effectiveSpeedLimitBytes = source["effectiveSpeedLimitBytes"];
	        this.conflictDefault = source["conflictDefault"];
	        this.queueDefault = source["queueDefault"];
	        this.copySkipMacOSClutter = source["copySkipMacOSClutter"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	        this.deleteModeDefault = source["deleteModeDefault"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileOperationEndpointDescriptor {
	    path: string;

	    static createFrom(source: any = {}) {
	        return new FileOperationEndpointDescriptor(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	    }
	}
	export class FileOperationDefaultsRequest {
	    kind: string;
	    sources: FileOperationEndpointDescriptor[];
	    destination?: FileOperationEndpointDescriptor;

	    static createFrom(source: any = {}) {
	        return new FileOperationDefaultsRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.sources = this.convertValues(source["sources"], FileOperationEndpointDescriptor);
	        this.destination = this.convertValues(source["destination"], FileOperationEndpointDescriptor);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class FileOperationTopologyPreferences {
	    workers: number;
	    speedLimitBytes: number;

	    static createFrom(source: any = {}) {
	        return new FileOperationTopologyPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workers = source["workers"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	    }
	}
	export class FileOperationPreferences {
	    local: FileOperationTopologyPreferences;
	    network: FileOperationTopologyPreferences;
	    sftp: FileOperationTopologyPreferences;
	    copyConflict: string;
	    moveConflict: string;
	    copyQueue: string;
	    moveQueue: string;
	    deleteQueue: string;
	    copySkipMacOSClutter: boolean;
	    closeAfterAttention: FileOperationCloseAfterAttention;
	    unreadableSources: string;
	    compressUnreadableSources: string;
	    moveRemoveTransferred: boolean;
	    strictSourceChecks: boolean;
	    strictDeleteChecks: boolean;
	    extendedAttributes: string;
	    syncBeforeCommit: boolean;
	    verifyAfterWrite: boolean;
	    deleteMode: string;

	    static createFrom(source: any = {}) {
	        return new FileOperationPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.local = this.convertValues(source["local"], FileOperationTopologyPreferences);
	        this.network = this.convertValues(source["network"], FileOperationTopologyPreferences);
	        this.sftp = this.convertValues(source["sftp"], FileOperationTopologyPreferences);
	        this.copyConflict = source["copyConflict"];
	        this.moveConflict = source["moveConflict"];
	        this.copyQueue = source["copyQueue"];
	        this.moveQueue = source["moveQueue"];
	        this.deleteQueue = source["deleteQueue"];
	        this.copySkipMacOSClutter = source["copySkipMacOSClutter"];
	        this.closeAfterAttention = this.convertValues(source["closeAfterAttention"], FileOperationCloseAfterAttention);
	        this.unreadableSources = source["unreadableSources"];
	        this.compressUnreadableSources = source["compressUnreadableSources"];
	        this.moveRemoveTransferred = source["moveRemoveTransferred"];
	        this.strictSourceChecks = source["strictSourceChecks"];
	        this.strictDeleteChecks = source["strictDeleteChecks"];
	        this.extendedAttributes = source["extendedAttributes"];
	        this.syncBeforeCommit = source["syncBeforeCommit"];
	        this.verifyAfterWrite = source["verifyAfterWrite"];
	        this.deleteMode = source["deleteMode"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileOperationPreferencesResult {
	    preferences: FileOperationPreferences;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileOperationPreferencesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], FileOperationPreferences);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileOperationProgress {
	    completedFiles: number;
	    completedDirs: number;
	    completedBytes: number;
	    skippedFiles: number;
	    skippedDirs: number;
	    failedFiles: number;
	    failedDirs: number;
	    verifiedBytes: number;
	    verifiedFiles: number;

	    static createFrom(source: any = {}) {
	        return new FileOperationProgress(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.completedFiles = source["completedFiles"];
	        this.completedDirs = source["completedDirs"];
	        this.completedBytes = source["completedBytes"];
	        this.skippedFiles = source["skippedFiles"];
	        this.skippedDirs = source["skippedDirs"];
	        this.failedFiles = source["failedFiles"];
	        this.failedDirs = source["failedDirs"];
	        this.verifiedBytes = source["verifiedBytes"];
	        this.verifiedFiles = source["verifiedFiles"];
	    }
	}
	export class FileOperationWorkerSnapshot {
	    index: number;
	    sourcePath?: string;
	    targetPath?: string;
	    bytesCompleted: number;
	    bytesTotal: number;
	    verifying?: boolean;

	    static createFrom(source: any = {}) {
	        return new FileOperationWorkerSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.sourcePath = source["sourcePath"];
	        this.targetPath = source["targetPath"];
	        this.bytesCompleted = source["bytesCompleted"];
	        this.bytesTotal = source["bytesTotal"];
	        this.verifying = source["verifying"];
	    }
	}
	export class FileOperationTotals {
	    files: number;
	    dirs: number;
	    bytes: number;

	    static createFrom(source: any = {}) {
	        return new FileOperationTotals(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.dirs = source["dirs"];
	        this.bytes = source["bytes"];
	    }
	}
	export class OperationSourceCapabilities {
	    hasDirectories: boolean;
	    hasLocal: boolean;
	    hasRemote: boolean;
	    hasArchive: boolean;

	    static createFrom(source: any = {}) {
	        return new OperationSourceCapabilities(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasDirectories = source["hasDirectories"];
	        this.hasLocal = source["hasLocal"];
	        this.hasRemote = source["hasRemote"];
	        this.hasArchive = source["hasArchive"];
	    }
	}
	export class OperationSourceSummary {
	    sourceCount: number;
	    preview: CopySource[];
	    sourcesTruncated: boolean;
	    knownFileBytes: number;
	    affectedRoot: string;
	    capabilities: OperationSourceCapabilities;

	    static createFrom(source: any = {}) {
	        return new OperationSourceSummary(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourceCount = source["sourceCount"];
	        this.preview = this.convertValues(source["preview"], CopySource);
	        this.sourcesTruncated = source["sourcesTruncated"];
	        this.knownFileBytes = source["knownFileBytes"];
	        this.affectedRoot = source["affectedRoot"];
	        this.capabilities = this.convertValues(source["capabilities"], OperationSourceCapabilities);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileOperationSnapshot {
	    operationId: string;
	    revision: number;
	    kind: string;
	    status: string;
	    phase: string;
	    message?: string;
	    queue: string;
	    queuePosition?: number;
	    requestedWorkers: number;
	    effectiveWorkers: number;
	    speedLimitBytes: number;
	    deleteMode?: string;
	    archiveFormat?: string;
	    verifyAfterWrite?: boolean;
	    sourceSummary: OperationSourceSummary;
	    targetPath?: string;
	    targetIsDirectory?: boolean;
	    totals: FileOperationTotals;
	    progress: FileOperationProgress;
	    speedBytesPerSecond: number;
	    workers: FileOperationWorkerSnapshot[];
	    conflicts?: FileOperationConflictSummary;
	    issues: OperationIssue[];
	    omittedIssues: number;
	    hadUserPrompt: boolean;
	    hadIssueOrError: boolean;
	    everPaused: boolean;
	    startedUnixMillis?: number;
	    finishedUnixMillis?: number;

	    static createFrom(source: any = {}) {
	        return new FileOperationSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.revision = source["revision"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.phase = source["phase"];
	        this.message = source["message"];
	        this.queue = source["queue"];
	        this.queuePosition = source["queuePosition"];
	        this.requestedWorkers = source["requestedWorkers"];
	        this.effectiveWorkers = source["effectiveWorkers"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	        this.deleteMode = source["deleteMode"];
	        this.archiveFormat = source["archiveFormat"];
	        this.verifyAfterWrite = source["verifyAfterWrite"];
	        this.sourceSummary = this.convertValues(source["sourceSummary"], OperationSourceSummary);
	        this.targetPath = source["targetPath"];
	        this.targetIsDirectory = source["targetIsDirectory"];
	        this.totals = this.convertValues(source["totals"], FileOperationTotals);
	        this.progress = this.convertValues(source["progress"], FileOperationProgress);
	        this.speedBytesPerSecond = source["speedBytesPerSecond"];
	        this.workers = this.convertValues(source["workers"], FileOperationWorkerSnapshot);
	        this.conflicts = this.convertValues(source["conflicts"], FileOperationConflictSummary);
	        this.issues = this.convertValues(source["issues"], OperationIssue);
	        this.omittedIssues = source["omittedIssues"];
	        this.hadUserPrompt = source["hadUserPrompt"];
	        this.hadIssueOrError = source["hadIssueOrError"];
	        this.everPaused = source["everPaused"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}



	export class OperationReconnectContext {
	    kind: string;
	    sessionId: string;
	    profileId: string;
	    profileName: string;
	    host?: string;
	    port?: number;
	    username?: string;
	    authMethod?: string;
	    keyPath?: string;

	    static createFrom(source: any = {}) {
	        return new OperationReconnectContext(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.sessionId = source["sessionId"];
	        this.profileId = source["profileId"];
	        this.profileName = source["profileName"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.authMethod = source["authMethod"];
	        this.keyPath = source["keyPath"];
	    }
	}
	export class OperationPromptAction {
	    id: string;
	    label: string;
	    description: string;
	    danger?: boolean;

	    static createFrom(source: any = {}) {
	        return new OperationPromptAction(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.danger = source["danger"];
	    }
	}
	export class FileSearchErrorPrompt {
	    promptId: string;
	    path: string;
	    message: string;
	    code?: string;
	    category?: string;
	    stage?: string;
	    severity?: string;
	    technicalDetail?: string;
	    recoverable: boolean;
	    actions: OperationPromptAction[];
	    reconnect?: OperationReconnectContext;

	    static createFrom(source: any = {}) {
	        return new FileSearchErrorPrompt(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.promptId = source["promptId"];
	        this.path = source["path"];
	        this.message = source["message"];
	        this.code = source["code"];
	        this.category = source["category"];
	        this.stage = source["stage"];
	        this.severity = source["severity"];
	        this.technicalDetail = source["technicalDetail"];
	        this.recoverable = source["recoverable"];
	        this.actions = this.convertValues(source["actions"], OperationPromptAction);
	        this.reconnect = this.convertValues(source["reconnect"], OperationReconnectContext);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileSearchRequest {
	    path: string;
	    pattern: string;
	    matchMode: string;
	    recursive: boolean;
	    caseSensitive: boolean;
	    includeFiles: boolean;
	    includeDirectories: boolean;
	    minimumSizeBytes?: number;
	    maximumSizeBytes?: number;
	    modifiedFromUnixMillis?: number;
	    modifiedToUnixMillis?: number;
	    expectedMountPath?: string;
	    hideMacOSClutter?: boolean;

	    static createFrom(source: any = {}) {
	        return new FileSearchRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.pattern = source["pattern"];
	        this.matchMode = source["matchMode"];
	        this.recursive = source["recursive"];
	        this.caseSensitive = source["caseSensitive"];
	        this.includeFiles = source["includeFiles"];
	        this.includeDirectories = source["includeDirectories"];
	        this.minimumSizeBytes = source["minimumSizeBytes"];
	        this.maximumSizeBytes = source["maximumSizeBytes"];
	        this.modifiedFromUnixMillis = source["modifiedFromUnixMillis"];
	        this.modifiedToUnixMillis = source["modifiedToUnixMillis"];
	        this.expectedMountPath = source["expectedMountPath"];
	        this.hideMacOSClutter = source["hideMacOSClutter"];
	    }
	}
	export class FileSearchWarning {
	    path: string;
	    message: string;

	    static createFrom(source: any = {}) {
	        return new FileSearchWarning(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.message = source["message"];
	    }
	}
	export class FileSearchSnapshot {
	    searchId: string;
	    status: string;
	    request: FileSearchRequest;
	    path: string;
	    displayPath: string;
	    locationKind: string;
	    sourceState: string;
	    currentPath?: string;
	    scannedFiles: number;
	    scannedDirectories: number;
	    matchCount: number;
	    scanEntriesPerSecond: number;
	    estimatedBytes: number;
	    warningCount: number;
	    warnings: FileSearchWarning[];
	    partial: boolean;
	    truncated: boolean;
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    error?: string;
	    failure?: OperationIssue;
	    prompt?: FileSearchErrorPrompt;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new FileSearchSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.searchId = source["searchId"];
	        this.status = source["status"];
	        this.request = this.convertValues(source["request"], FileSearchRequest);
	        this.path = source["path"];
	        this.displayPath = source["displayPath"];
	        this.locationKind = source["locationKind"];
	        this.sourceState = source["sourceState"];
	        this.currentPath = source["currentPath"];
	        this.scannedFiles = source["scannedFiles"];
	        this.scannedDirectories = source["scannedDirectories"];
	        this.matchCount = source["matchCount"];
	        this.scanEntriesPerSecond = source["scanEntriesPerSecond"];
	        this.estimatedBytes = source["estimatedBytes"];
	        this.warningCount = source["warningCount"];
	        this.warnings = this.convertValues(source["warnings"], FileSearchWarning);
	        this.partial = source["partial"];
	        this.truncated = source["truncated"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.error = source["error"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	        this.prompt = this.convertValues(source["prompt"], FileSearchErrorPrompt);
	        this.message = source["message"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class FileTableColumnLayout {
	    columnIds: string[];
	    weights: number[];

	    static createFrom(source: any = {}) {
	        return new FileTableColumnLayout(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columnIds = source["columnIds"];
	        this.weights = source["weights"];
	    }
	}
	export class FileTableColumnPreferences {
	    columns: string[];
	    layout?: FileTableColumnLayout;

	    static createFrom(source: any = {}) {
	        return new FileTableColumnPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columns = source["columns"];
	        this.layout = this.convertValues(source["layout"], FileTableColumnLayout);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileTableColumnPreferencesResult {
	    preferences: FileTableColumnPreferences;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileTableColumnPreferencesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], FileTableColumnPreferences);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileThumbnail {
	    key: string;
	    assetUrl: string;
	    representation?: string;
	    width?: number;
	    height?: number;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FileThumbnail(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.assetUrl = source["assetUrl"];
	        this.representation = source["representation"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.error = source["error"];
	    }
	}
	export class FileThumbnailRequest {
	    key: string;
	    path: string;
	    refresh: boolean;

	    static createFrom(source: any = {}) {
	        return new FileThumbnailRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.path = source["path"];
	        this.refresh = source["refresh"];
	    }
	}
	export class FlatViewRequest {
	    path: string;
	    hideMacOSClutter?: boolean;

	    static createFrom(source: any = {}) {
	        return new FlatViewRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.hideMacOSClutter = source["hideMacOSClutter"];
	    }
	}
	export class FlatViewWarning {
	    path: string;
	    message: string;

	    static createFrom(source: any = {}) {
	        return new FlatViewWarning(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.message = source["message"];
	    }
	}
	export class FlatViewSnapshot {
	    operationId: string;
	    status: string;
	    path: string;
	    displayPath: string;
	    locationKind: string;
	    scannedDirectories: number;
	    countedEntries: number;
	    estimatedBytes: number;
	    warningCount: number;
	    warnings: FlatViewWarning[];
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    canceled: boolean;
	    partial: boolean;
	    truncated: boolean;
	    error?: string;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new FlatViewSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.status = source["status"];
	        this.path = source["path"];
	        this.displayPath = source["displayPath"];
	        this.locationKind = source["locationKind"];
	        this.scannedDirectories = source["scannedDirectories"];
	        this.countedEntries = source["countedEntries"];
	        this.estimatedBytes = source["estimatedBytes"];
	        this.warningCount = source["warningCount"];
	        this.warnings = this.convertValues(source["warnings"], FlatViewWarning);
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.canceled = source["canceled"];
	        this.partial = source["partial"];
	        this.truncated = source["truncated"];
	        this.error = source["error"];
	        this.message = source["message"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class FreezeOperationSelectionRequest {
	    token: string;
	    expectedGeneration?: string;
	    expectedVersion: number;
	    expectedOrder?: number;
	    sort?: VirtualResultSort;
	    affectedRootPath?: string;
	    operationKind: string;

	    static createFrom(source: any = {}) {
	        return new FreezeOperationSelectionRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.expectedGeneration = source["expectedGeneration"];
	        this.expectedVersion = source["expectedVersion"];
	        this.expectedOrder = source["expectedOrder"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.affectedRootPath = source["affectedRootPath"];
	        this.operationKind = source["operationKind"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FreezeOperationSelectionResult {
	    reference?: OperationSelectionRef;
	    summary: OperationSourceSummary;
	    cleanupWarning?: VirtualResultCleanupWarning;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new FreezeOperationSelectionResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reference = this.convertValues(source["reference"], OperationSelectionRef);
	        this.summary = this.convertValues(source["summary"], OperationSourceSummary);
	        this.cleanupWarning = this.convertValues(source["cleanupWarning"], VirtualResultCleanupWarning);
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ImageViewerSnapshot {
	    sessionId: string;
	    state: string;
	    name: string;
	    width: number;
	    height: number;
	    tileSize: number;
	    maxLevel: number;
	    previewUrl: string;
	    tileBaseUrl: string;
	    previewLevel: number;
	    format: string;
	    animationUrl: string;
	    videoUrl?: string;
	    error: string;

	    static createFrom(source: any = {}) {
	        return new ImageViewerSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.state = source["state"];
	        this.name = source["name"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.tileSize = source["tileSize"];
	        this.maxLevel = source["maxLevel"];
	        this.previewUrl = source["previewUrl"];
	        this.tileBaseUrl = source["tileBaseUrl"];
	        this.previewLevel = source["previewLevel"];
	        this.format = source["format"];
	        this.animationUrl = source["animationUrl"];
	        this.videoUrl = source["videoUrl"];
	        this.error = source["error"];
	    }
	}
	export class LastPanelPaths {
	    leftPath: string;
	    rightPath: string;

	    static createFrom(source: any = {}) {
	        return new LastPanelPaths(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leftPath = source["leftPath"];
	        this.rightPath = source["rightPath"];
	    }
	}
	export class LastPanelPathsResult {
	    paths: LastPanelPaths;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new LastPanelPathsResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.paths = this.convertValues(source["paths"], LastPanelPaths);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MainWindowPreferences {
	    x: number;
	    y: number;
	    width: number;
	    height: number;
	    maximized: boolean;

	    static createFrom(source: any = {}) {
	        return new MainWindowPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximized = source["maximized"];
	    }
	}
	export class MoveOperationRequest {
	    source: OperationSourceInput;
	    targetPath: string;
	    targetIsDirectory: boolean;
	    conflictPolicy: string;
	    speedLimitBytes: number;
	    workers: number;
	    queue: string;
	    behavior: FileOperationBehavior;

	    static createFrom(source: any = {}) {
	        return new MoveOperationRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], OperationSourceInput);
	        this.targetPath = source["targetPath"];
	        this.targetIsDirectory = source["targetIsDirectory"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.speedLimitBytes = source["speedLimitBytes"];
	        this.workers = source["workers"];
	        this.queue = source["queue"];
	        this.behavior = this.convertValues(source["behavior"], FileOperationBehavior);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiRenameCounter {
	    start: number;
	    step: number;
	    padding: number;
	    perParent: boolean;

	    static createFrom(source: any = {}) {
	        return new MultiRenameCounter(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.step = source["step"];
	        this.padding = source["padding"];
	        this.perParent = source["perParent"];
	    }
	}
	export class MultiRenameReplacement {
	    enabled: boolean;
	    find: string;
	    replace: string;
	    regularExpression: boolean;
	    caseSensitive: boolean;
	    replaceAll: boolean;
	    scope: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenameReplacement(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.find = source["find"];
	        this.replace = source["replace"];
	        this.regularExpression = source["regularExpression"];
	        this.caseSensitive = source["caseSensitive"];
	        this.replaceAll = source["replaceAll"];
	        this.scope = source["scope"];
	    }
	}
	export class MultiRenameOptions {
	    nameMask: string;
	    extensionMask: string;
	    replacement: MultiRenameReplacement;
	    nameCase: string;
	    extensionCase: string;
	    counter: MultiRenameCounter;

	    static createFrom(source: any = {}) {
	        return new MultiRenameOptions(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nameMask = source["nameMask"];
	        this.extensionMask = source["extensionMask"];
	        this.replacement = this.convertValues(source["replacement"], MultiRenameReplacement);
	        this.nameCase = source["nameCase"];
	        this.extensionCase = source["extensionCase"];
	        this.counter = this.convertValues(source["counter"], MultiRenameCounter);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiRenameCreateRequest {
	    entries?: FileEntry[];
	    selectionRef?: OperationSelectionRef;
	    options: MultiRenameOptions;

	    static createFrom(source: any = {}) {
	        return new MultiRenameCreateRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entries = this.convertValues(source["entries"], FileEntry);
	        this.selectionRef = this.convertValues(source["selectionRef"], OperationSelectionRef);
	        this.options = this.convertValues(source["options"], MultiRenameOptions);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class MultiRenamePreset {
	    id: string;
	    name: string;
	    options: MultiRenameOptions;
	    builtin?: boolean;

	    static createFrom(source: any = {}) {
	        return new MultiRenamePreset(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.options = this.convertValues(source["options"], MultiRenameOptions);
	        this.builtin = source["builtin"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiRenamePreferences {
	    presets: MultiRenamePreset[];
	    lastUsed: MultiRenameOptions;
	    selectedPresetId?: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenamePreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.presets = this.convertValues(source["presets"], MultiRenamePreset);
	        this.lastUsed = this.convertValues(source["lastUsed"], MultiRenameOptions);
	        this.selectedPresetId = source["selectedPresetId"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiRenamePreferencesResult {
	    preferences: MultiRenamePreferences;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenamePreferencesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], MultiRenamePreferences);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class MultiRenamePreviewRow {
	    index: number;
	    included: boolean;
	    oldPath: string;
	    oldName: string;
	    newPath: string;
	    newName: string;
	    parentPath: string;
	    displayParentPath?: string;
	    isDir: boolean;
	    status: string;
	    message?: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenamePreviewRow(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.included = source["included"];
	        this.oldPath = source["oldPath"];
	        this.oldName = source["oldName"];
	        this.newPath = source["newPath"];
	        this.newName = source["newName"];
	        this.parentPath = source["parentPath"];
	        this.displayParentPath = source["displayParentPath"];
	        this.isDir = source["isDir"];
	        this.status = source["status"];
	        this.message = source["message"];
	    }
	}
	export class MultiRenamePreviewResult {
	    rows: MultiRenamePreviewRow[];
	    includedCount: number;
	    changedCount: number;
	    unchangedCount: number;
	    errorCount: number;
	    canApply: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenamePreviewResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows = this.convertValues(source["rows"], MultiRenamePreviewRow);
	        this.includedCount = source["includedCount"];
	        this.changedCount = source["changedCount"];
	        this.unchangedCount = source["unchangedCount"];
	        this.errorCount = source["errorCount"];
	        this.canApply = source["canApply"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}


	export class MultiRenameSnapshot {
	    sessionId: string;
	    operationId?: string;
	    revision: number;
	    status: string;
	    preview: MultiRenamePreviewResult;
	    processedCount: number;
	    startedUnixMillis?: number;
	    finishedUnixMillis?: number;
	    canceled: boolean;
	    issues: OperationIssue[];
	    omittedIssues: number;
	    message?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new MultiRenameSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.revision = source["revision"];
	        this.status = source["status"];
	        this.preview = this.convertValues(source["preview"], MultiRenamePreviewResult);
	        this.processedCount = source["processedCount"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.canceled = source["canceled"];
	        this.issues = this.convertValues(source["issues"], OperationIssue);
	        this.omittedIssues = source["omittedIssues"];
	        this.message = source["message"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiRenameStartRequest {
	    sessionId: string;
	    expectedRevision: number;

	    static createFrom(source: any = {}) {
	        return new MultiRenameStartRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class MultiRenameUpdatePreviewRequest {
	    sessionId: string;
	    options: MultiRenameOptions;
	    excludedPaths?: string[];

	    static createFrom(source: any = {}) {
	        return new MultiRenameUpdatePreviewRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.options = this.convertValues(source["options"], MultiRenameOptions);
	        this.excludedPaths = source["excludedPaths"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NativeDragOutCapability {
	    available: boolean;
	    platformSupported: boolean;
	    monitorInstalled: boolean;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new NativeDragOutCapability(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.platformSupported = source["platformSupported"];
	        this.monitorInstalled = source["monitorInstalled"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }
	}
	export class NativeDragOutItem {
	    path: string;
	    isDir: boolean;

	    static createFrom(source: any = {}) {
	        return new NativeDragOutItem(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	    }
	}
	export class NativeDragOutResult {
	    items: NativeDragOutItem[];
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new NativeDragOutResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], NativeDragOutItem);
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NetworkOpenResult {
	    path: string;
	    mountPath?: string;
	    mountPaths: string[];
	    canceled: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new NetworkOpenResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.mountPath = source["mountPath"];
	        this.mountPaths = source["mountPaths"];
	        this.canceled = source["canceled"];
	        this.error = source["error"];
	    }
	}
	export class OpenEditorResult {
	    path: string;
	    launcher?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenEditorResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.launcher = source["launcher"];
	        this.error = source["error"];
	    }
	}
	export class OpenFileResult {
	    path: string;
	    launcher?: string;
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenFileResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.launcher = source["launcher"];
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }
	}
	export class OpenWithActionResult {
	    path: string;
	    applicationId?: string;
	    launcher?: string;
	    launched: boolean;
	    canceled: boolean;
	    affinitySaved: boolean;
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithActionResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.applicationId = source["applicationId"];
	        this.launcher = source["launcher"];
	        this.launched = source["launched"];
	        this.canceled = source["canceled"];
	        this.affinitySaved = source["affinitySaved"];
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }
	}
	export class OpenWithApplication {
	    applicationId: string;
	    name: string;
	    iconDataUrl?: string;
	    default: boolean;

	    static createFrom(source: any = {}) {
	        return new OpenWithApplication(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.applicationId = source["applicationId"];
	        this.name = source["name"];
	        this.iconDataUrl = source["iconDataUrl"];
	        this.default = source["default"];
	    }
	}
	export class OpenWithContentTypeInfo {
	    identifier: string;
	    description?: string;
	    preferredFilenameExtension?: string;
	    preferredMimeType?: string;
	    filenameExtensions: string[];
	    mimeTypes: string[];
	    referenceUrl?: string;
	    dynamic: boolean;
	    declared: boolean;
	    public: boolean;

	    static createFrom(source: any = {}) {
	        return new OpenWithContentTypeInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.identifier = source["identifier"];
	        this.description = source["description"];
	        this.preferredFilenameExtension = source["preferredFilenameExtension"];
	        this.preferredMimeType = source["preferredMimeType"];
	        this.filenameExtensions = source["filenameExtensions"];
	        this.mimeTypes = source["mimeTypes"];
	        this.referenceUrl = source["referenceUrl"];
	        this.dynamic = source["dynamic"];
	        this.declared = source["declared"];
	        this.public = source["public"];
	    }
	}
	export class OpenWithAffinityDetail {
	    contentType: OpenWithContentTypeInfo;
	    application: OpenWithApplication;
	    applicationId: string;
	    applicationName?: string;
	    installed: boolean;
	    warning?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithAffinityDetail(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.contentType = this.convertValues(source["contentType"], OpenWithContentTypeInfo);
	        this.application = this.convertValues(source["application"], OpenWithApplication);
	        this.applicationId = source["applicationId"];
	        this.applicationName = source["applicationName"];
	        this.installed = source["installed"];
	        this.warning = source["warning"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OpenWithAffinitiesResult {
	    affinities: OpenWithAffinityDetail[];
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithAffinitiesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.affinities = this.convertValues(source["affinities"], OpenWithAffinityDetail);
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class OpenWithAffinityMutationResult {
	    affinities: OpenWithAffinityDetail[];
	    saved?: boolean;
	    deleted?: boolean;
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithAffinityMutationResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.affinities = this.convertValues(source["affinities"], OpenWithAffinityDetail);
	        this.saved = source["saved"];
	        this.deleted = source["deleted"];
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class OpenWithApplicationsResult {
	    path: string;
	    contentType?: string;
	    applications: OpenWithApplication[];
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithApplicationsResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.contentType = source["contentType"];
	        this.applications = this.convertValues(source["applications"], OpenWithApplication);
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class OpenWithContentTypeResult {
	    contentType: OpenWithContentTypeInfo;
	    applications: OpenWithApplication[];
	    warning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new OpenWithContentTypeResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.contentType = this.convertValues(source["contentType"], OpenWithContentTypeInfo);
	        this.applications = this.convertValues(source["applications"], OpenWithApplication);
	        this.warning = source["warning"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OperationAuditEntry {
	    operationId: string;
	    kind: string;
	    status: string;
	    startedUnixMillis: number;
	    finishedUnixMillis: number;
	    sources: CopySource[];
	    sourceCount: number;
	    sourcesTruncated: boolean;
	    targetPath: string;
	    targetIsDirectory: boolean;
	    plannedFiles: number;
	    copiedFiles: number;
	    movedFiles: number;
	    failedFiles: number;
	    canceled: boolean;
	    totals: FileOperationTotals;
	    progress: FileOperationProgress;
	    message?: string;
	    issues: OperationIssue[];
	    omittedIssues: number;
	    deleteMode?: string;
	    archiveFormat?: string;

	    static createFrom(source: any = {}) {
	        return new OperationAuditEntry(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.startedUnixMillis = source["startedUnixMillis"];
	        this.finishedUnixMillis = source["finishedUnixMillis"];
	        this.sources = this.convertValues(source["sources"], CopySource);
	        this.sourceCount = source["sourceCount"];
	        this.sourcesTruncated = source["sourcesTruncated"];
	        this.targetPath = source["targetPath"];
	        this.targetIsDirectory = source["targetIsDirectory"];
	        this.plannedFiles = source["plannedFiles"];
	        this.copiedFiles = source["copiedFiles"];
	        this.movedFiles = source["movedFiles"];
	        this.failedFiles = source["failedFiles"];
	        this.canceled = source["canceled"];
	        this.totals = this.convertValues(source["totals"], FileOperationTotals);
	        this.progress = this.convertValues(source["progress"], FileOperationProgress);
	        this.message = source["message"];
	        this.issues = this.convertValues(source["issues"], OperationIssue);
	        this.omittedIssues = source["omittedIssues"];
	        this.deleteMode = source["deleteMode"];
	        this.archiveFormat = source["archiveFormat"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}







	export class PanelPathHistoryPreferences {
	    left: string[];
	    right: string[];

	    static createFrom(source: any = {}) {
	        return new PanelPathHistoryPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.left = source["left"];
	        this.right = source["right"];
	    }
	}
	export class PanelSortState {
	    column: string;
	    direction: string;

	    static createFrom(source: any = {}) {
	        return new PanelSortState(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.column = source["column"];
	        this.direction = source["direction"];
	    }
	}
	export class PanelSortPreferences {
	    left: PanelSortState;
	    right: PanelSortState;

	    static createFrom(source: any = {}) {
	        return new PanelSortPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.left = this.convertValues(source["left"], PanelSortState);
	        this.right = this.convertValues(source["right"], PanelSortState);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PanelSortPreferencesResult {
	    preferences: PanelSortPreferences;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new PanelSortPreferencesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], PanelSortPreferences);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class PanelViewModePreferences {
	    left: string;
	    right: string;

	    static createFrom(source: any = {}) {
	        return new PanelViewModePreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.left = source["left"];
	        this.right = source["right"];
	    }
	}
	export class PanelsDisplayPreferences {
	    dateTimeStyle: string;
	    dateTimePrecision: string;
	    fileSizeStyle: string;
	    tooltipDisclosure: string;
	    iconSet: string;
	    dockActivityEnabled: boolean;

	    static createFrom(source: any = {}) {
	        return new PanelsDisplayPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dateTimeStyle = source["dateTimeStyle"];
	        this.dateTimePrecision = source["dateTimePrecision"];
	        this.fileSizeStyle = source["fileSizeStyle"];
	        this.tooltipDisclosure = source["tooltipDisclosure"];
	        this.iconSet = source["iconSet"];
	        this.dockActivityEnabled = source["dockActivityEnabled"];
	    }
	}
	export class PathFavoritesResult {
	    paths: string[];
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new PathFavoritesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.paths = source["paths"];
	        this.error = source["error"];
	    }
	}

	export class ResourceLimitPreferences {
	    resultMemoryThresholdBytes: number;
	    sharedResultMemoryBudgetBytes: number;
	    directoryVirtualizationThreshold: number;
	    genericResultSessionQuotaBytes: number;
	    genericResultPoolBytes: number;
	    archiveIndexQuotaBytes: number;
	    archiveIndexPoolBytes: number;
	    searchEstimatedBudgetBytes: number;
	    flatViewEstimatedBudgetBytes: number;
	    searchRetainedWarnings: number;
	    flatViewRetainedWarnings: number;
	    virtualPageCachePages: number;
	    virtualPageCacheBytes: number;
	    thumbnailCacheBytes: number;
	    imageViewerPreviewBytes: number;
	    imageViewerTextureBytes: number;
	    imageViewerPreloadNext: boolean;
	    imageViewerPreloadCount: number;
	    nativeIconCacheEntries: number;
	    nativeIconCacheBytes: number;

	    static createFrom(source: any = {}) {
	        return new ResourceLimitPreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.resultMemoryThresholdBytes = source["resultMemoryThresholdBytes"];
	        this.sharedResultMemoryBudgetBytes = source["sharedResultMemoryBudgetBytes"];
	        this.directoryVirtualizationThreshold = source["directoryVirtualizationThreshold"];
	        this.genericResultSessionQuotaBytes = source["genericResultSessionQuotaBytes"];
	        this.genericResultPoolBytes = source["genericResultPoolBytes"];
	        this.archiveIndexQuotaBytes = source["archiveIndexQuotaBytes"];
	        this.archiveIndexPoolBytes = source["archiveIndexPoolBytes"];
	        this.searchEstimatedBudgetBytes = source["searchEstimatedBudgetBytes"];
	        this.flatViewEstimatedBudgetBytes = source["flatViewEstimatedBudgetBytes"];
	        this.searchRetainedWarnings = source["searchRetainedWarnings"];
	        this.flatViewRetainedWarnings = source["flatViewRetainedWarnings"];
	        this.virtualPageCachePages = source["virtualPageCachePages"];
	        this.virtualPageCacheBytes = source["virtualPageCacheBytes"];
	        this.thumbnailCacheBytes = source["thumbnailCacheBytes"];
	        this.imageViewerPreviewBytes = source["imageViewerPreviewBytes"];
	        this.imageViewerTextureBytes = source["imageViewerTextureBytes"];
	        this.imageViewerPreloadNext = source["imageViewerPreloadNext"];
	        this.imageViewerPreloadCount = source["imageViewerPreloadCount"];
	        this.nativeIconCacheEntries = source["nativeIconCacheEntries"];
	        this.nativeIconCacheBytes = source["nativeIconCacheBytes"];
	    }
	}
	export class StartupWorkspacePreferences {
	    startupPanels: string;
	    fixedLeftPath: string;
	    fixedRightPath: string;
	    activePanel: string;
	    viewSort: string;
	    fixedLeftView: string;
	    fixedRightView: string;
	    fixedLeftSort: PanelSortState;
	    fixedRightSort: PanelSortState;
	    rememberHistory: boolean;
	    framePolicy: string;
	    fixedFrame: MainWindowPreferences;

	    static createFrom(source: any = {}) {
	        return new StartupWorkspacePreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.startupPanels = source["startupPanels"];
	        this.fixedLeftPath = source["fixedLeftPath"];
	        this.fixedRightPath = source["fixedRightPath"];
	        this.activePanel = source["activePanel"];
	        this.viewSort = source["viewSort"];
	        this.fixedLeftView = source["fixedLeftView"];
	        this.fixedRightView = source["fixedRightView"];
	        this.fixedLeftSort = this.convertValues(source["fixedLeftSort"], PanelSortState);
	        this.fixedRightSort = this.convertValues(source["fixedRightSort"], PanelSortState);
	        this.rememberHistory = source["rememberHistory"];
	        this.framePolicy = source["framePolicy"];
	        this.fixedFrame = this.convertValues(source["fixedFrame"], MainWindowPreferences);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PreferencesSnapshot {
	    fileOperations: FileOperationPreferences;
	    startupWorkspace: StartupWorkspacePreferences;
	    panelsDisplay: PanelsDisplayPreferences;
	    resourceLimits: ResourceLimitPreferences;
	    archiveTemporaryStorage: ArchiveTemporaryStoragePreferences;

	    static createFrom(source: any = {}) {
	        return new PreferencesSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileOperations = this.convertValues(source["fileOperations"], FileOperationPreferences);
	        this.startupWorkspace = this.convertValues(source["startupWorkspace"], StartupWorkspacePreferences);
	        this.panelsDisplay = this.convertValues(source["panelsDisplay"], PanelsDisplayPreferences);
	        this.resourceLimits = this.convertValues(source["resourceLimits"], ResourceLimitPreferences);
	        this.archiveTemporaryStorage = this.convertValues(source["archiveTemporaryStorage"], ArchiveTemporaryStoragePreferences);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ResourceUsageValue {
	    known: boolean;
	    used: number;

	    static createFrom(source: any = {}) {
	        return new ResourceUsageValue(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.known = source["known"];
	        this.used = source["used"];
	    }
	}
	export class ResourceUsageSnapshot {
	    resultMemory: ResourceUsageValue;
	    resultDisk: ResourceUsageValue;
	    archiveIndex: ResourceUsageValue;
	    thumbnails: ResourceUsageValue;
	    nativeIcons: ResourceUsageValue;

	    static createFrom(source: any = {}) {
	        return new ResourceUsageSnapshot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.resultMemory = this.convertValues(source["resultMemory"], ResourceUsageValue);
	        this.resultDisk = this.convertValues(source["resultDisk"], ResourceUsageValue);
	        this.archiveIndex = this.convertValues(source["archiveIndex"], ResourceUsageValue);
	        this.thumbnails = this.convertValues(source["thumbnails"], ResourceUsageValue);
	        this.nativeIcons = this.convertValues(source["nativeIcons"], ResourceUsageValue);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PreferencesSnapshotResult {
	    preferences: PreferencesSnapshot;
	    effectiveResourceLimits: ResourceLimitPreferences;
	    effectiveArchiveTemporaryStorage: ArchiveTemporaryStoragePreferences;
	    usage: ResourceUsageSnapshot;
	    startupWarning?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new PreferencesSnapshotResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], PreferencesSnapshot);
	        this.effectiveResourceLimits = this.convertValues(source["effectiveResourceLimits"], ResourceLimitPreferences);
	        this.effectiveArchiveTemporaryStorage = this.convertValues(source["effectiveArchiveTemporaryStorage"], ArchiveTemporaryStoragePreferences);
	        this.usage = this.convertValues(source["usage"], ResourceUsageSnapshot);
	        this.startupWarning = source["startupWarning"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RenameResult {
	    operationId: string;
	    oldPath: string;
	    path: string;
	    name: string;
	    alreadyExists: boolean;
	    unchanged: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new RenameResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.oldPath = source["oldPath"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.alreadyExists = source["alreadyExists"];
	        this.unchanged = source["unchanged"];
	        this.error = source["error"];
	    }
	}



	export class SFTPConnectRequest {
	    profileId: string;
	    password?: string;
	    keyPassphrase?: string;
	    challengeId?: string;
	    trustDecision?: string;
	    openInPanelIndex?: number;

	    static createFrom(source: any = {}) {
	        return new SFTPConnectRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profileId = source["profileId"];
	        this.password = source["password"];
	        this.keyPassphrase = source["keyPassphrase"];
	        this.challengeId = source["challengeId"];
	        this.trustDecision = source["trustDecision"];
	        this.openInPanelIndex = source["openInPanelIndex"];
	    }
	}
	export class SFTPHostKeyChallenge {
	    challengeId: string;
	    host: string;
	    port: number;
	    algorithm: string;
	    fingerprintSha256: string;
	    authorizedKey?: string;
	    changed: boolean;
	    expectedFingerprint?: string;
	    message: string;

	    static createFrom(source: any = {}) {
	        return new SFTPHostKeyChallenge(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.challengeId = source["challengeId"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.algorithm = source["algorithm"];
	        this.fingerprintSha256 = source["fingerprintSha256"];
	        this.authorizedKey = source["authorizedKey"];
	        this.changed = source["changed"];
	        this.expectedFingerprint = source["expectedFingerprint"];
	        this.message = source["message"];
	    }
	}
	export class SFTPSession {
	    sessionId: string;
	    profileId: string;
	    name: string;
	    host: string;
	    username: string;
	    rootPath: string;
	    displayPath: string;
	    openedUnixMillis: number;

	    static createFrom(source: any = {}) {
	        return new SFTPSession(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.profileId = source["profileId"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.username = source["username"];
	        this.rootPath = source["rootPath"];
	        this.displayPath = source["displayPath"];
	        this.openedUnixMillis = source["openedUnixMillis"];
	    }
	}
	export class SFTPConnectResult {
	    session: SFTPSession;
	    path?: string;
	    challenge?: SFTPHostKeyChallenge;
	    error?: string;
	    failure?: OperationIssue;

	    static createFrom(source: any = {}) {
	        return new SFTPConnectResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.session = this.convertValues(source["session"], SFTPSession);
	        this.path = source["path"];
	        this.challenge = this.convertValues(source["challenge"], SFTPHostKeyChallenge);
	        this.error = source["error"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPDisconnectResult {
	    sessionId: string;
	    error?: string;
	    warning?: string;
	    failure?: OperationIssue;

	    static createFrom(source: any = {}) {
	        return new SFTPDisconnectResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.error = source["error"];
	        this.warning = source["warning"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPForgetKnownHostResult {
	    host: string;
	    port: number;
	    forgotten: boolean;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new SFTPForgetKnownHostResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.forgotten = source["forgotten"];
	        this.error = source["error"];
	    }
	}

	export class SFTPHostKeyReplacement {
	    algorithm?: string;
	    fingerprintSha256: string;
	    firstSeenUnixMillis?: number;
	    lastSeenUnixMillis?: number;
	    replacedUnixMillis: number;

	    static createFrom(source: any = {}) {
	        return new SFTPHostKeyReplacement(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.algorithm = source["algorithm"];
	        this.fingerprintSha256 = source["fingerprintSha256"];
	        this.firstSeenUnixMillis = source["firstSeenUnixMillis"];
	        this.lastSeenUnixMillis = source["lastSeenUnixMillis"];
	        this.replacedUnixMillis = source["replacedUnixMillis"];
	    }
	}
	export class SFTPKnownHost {
	    host: string;
	    port: number;
	    algorithm: string;
	    fingerprintSha256: string;
	    firstSeenUnixMillis: number;
	    lastSeenUnixMillis: number;
	    replacementHistory: SFTPHostKeyReplacement[];

	    static createFrom(source: any = {}) {
	        return new SFTPKnownHost(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.algorithm = source["algorithm"];
	        this.fingerprintSha256 = source["fingerprintSha256"];
	        this.firstSeenUnixMillis = source["firstSeenUnixMillis"];
	        this.lastSeenUnixMillis = source["lastSeenUnixMillis"];
	        this.replacementHistory = this.convertValues(source["replacementHistory"], SFTPHostKeyReplacement);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPKnownHostsResult {
	    hosts: SFTPKnownHost[];
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new SFTPKnownHostsResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hosts = this.convertValues(source["hosts"], SFTPKnownHost);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPProfile {
	    id: string;
	    name: string;
	    host: string;
	    port: number;
	    username: string;
	    authMethod: string;
	    keyPath?: string;
	    defaultRemotePath?: string;
	    notes?: string;
	    hasSavedPassword: boolean;
	    hasSavedKeyPassphrase: boolean;
	    overwriteWithoutAtomicRename?: string;

	    static createFrom(source: any = {}) {
	        return new SFTPProfile(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.authMethod = source["authMethod"];
	        this.keyPath = source["keyPath"];
	        this.defaultRemotePath = source["defaultRemotePath"];
	        this.notes = source["notes"];
	        this.hasSavedPassword = source["hasSavedPassword"];
	        this.hasSavedKeyPassphrase = source["hasSavedKeyPassphrase"];
	        this.overwriteWithoutAtomicRename = source["overwriteWithoutAtomicRename"];
	    }
	}
	export class SFTPProfileResult {
	    profile: SFTPProfile;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new SFTPProfileResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = this.convertValues(source["profile"], SFTPProfile);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPProfileSaveRequest {
	    profile: SFTPProfile;
	    password?: string;
	    keyPassphrase?: string;
	    clearPassword: boolean;
	    clearKeyPassphrase: boolean;
	    retainExistingOrder: boolean;

	    static createFrom(source: any = {}) {
	        return new SFTPProfileSaveRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = this.convertValues(source["profile"], SFTPProfile);
	        this.password = source["password"];
	        this.keyPassphrase = source["keyPassphrase"];
	        this.clearPassword = source["clearPassword"];
	        this.clearKeyPassphrase = source["clearKeyPassphrase"];
	        this.retainExistingOrder = source["retainExistingOrder"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPProfilesResult {
	    profiles: SFTPProfile[];
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new SFTPProfilesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profiles = this.convertValues(source["profiles"], SFTPProfile);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPReconnectOperationRequest {
	    operationKind: string;
	    operationId: string;
	    promptId: string;
	    password?: string;
	    keyPassphrase?: string;
	    challengeId?: string;
	    trustDecision?: string;
	    savePassword: boolean;
	    saveKeyPassphrase: boolean;

	    static createFrom(source: any = {}) {
	        return new SFTPReconnectOperationRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationKind = source["operationKind"];
	        this.operationId = source["operationId"];
	        this.promptId = source["promptId"];
	        this.password = source["password"];
	        this.keyPassphrase = source["keyPassphrase"];
	        this.challengeId = source["challengeId"];
	        this.trustDecision = source["trustDecision"];
	        this.savePassword = source["savePassword"];
	        this.saveKeyPassphrase = source["saveKeyPassphrase"];
	    }
	}
	export class SFTPReconnectOperationResult {
	    challenge?: SFTPHostKeyChallenge;
	    error?: string;
	    failure?: OperationIssue;
	    fileSearchSnapshot?: FileSearchSnapshot;

	    static createFrom(source: any = {}) {
	        return new SFTPReconnectOperationResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.challenge = this.convertValues(source["challenge"], SFTPHostKeyChallenge);
	        this.error = source["error"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	        this.fileSearchSnapshot = this.convertValues(source["fileSearchSnapshot"], FileSearchSnapshot);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SFTPReconnectSessionRequest {
	    sessionId: string;
	    password?: string;
	    keyPassphrase?: string;
	    challengeId?: string;
	    trustDecision?: string;
	    savePassword: boolean;
	    saveKeyPassphrase: boolean;

	    static createFrom(source: any = {}) {
	        return new SFTPReconnectSessionRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.password = source["password"];
	        this.keyPassphrase = source["keyPassphrase"];
	        this.challengeId = source["challengeId"];
	        this.trustDecision = source["trustDecision"];
	        this.savePassword = source["savePassword"];
	        this.saveKeyPassphrase = source["saveKeyPassphrase"];
	    }
	}

	export class SFTPSessionsResult {
	    sessions: SFTPSession[];
	    error?: string;
	    failure?: OperationIssue;

	    static createFrom(source: any = {}) {
	        return new SFTPSessionsResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessions = this.convertValues(source["sessions"], SFTPSession);
	        this.error = source["error"];
	        this.failure = this.convertValues(source["failure"], OperationIssue);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class UIStatePreferences {
	    panelViewMode: PanelViewModePreferences;
	    panelPathHistory: PanelPathHistoryPreferences;
	    activePanel: string;
	    mainWindow: MainWindowPreferences;
	    hideMacOSClutter?: boolean;

	    static createFrom(source: any = {}) {
	        return new UIStatePreferences(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.panelViewMode = this.convertValues(source["panelViewMode"], PanelViewModePreferences);
	        this.panelPathHistory = this.convertValues(source["panelPathHistory"], PanelPathHistoryPreferences);
	        this.activePanel = source["activePanel"];
	        this.mainWindow = this.convertValues(source["mainWindow"], MainWindowPreferences);
	        this.hideMacOSClutter = source["hideMacOSClutter"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UIStatePreferencesResult {
	    preferences: UIStatePreferences;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new UIStatePreferencesResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], UIStatePreferences);
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ViewerOpenResult {
	    sessionId: string;
	    path: string;
	    totalBytes: number;
	    mode: string;
	    language?: string;
	    toolOutputTruncated?: boolean;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new ViewerOpenResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.totalBytes = source["totalBytes"];
	        this.mode = source["mode"];
	        this.language = source["language"];
	        this.toolOutputTruncated = source["toolOutputTruncated"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }
	}
	export class ViewerTextSpan {
	    start: number;
	    end: number;
	    class: string;

	    static createFrom(source: any = {}) {
	        return new ViewerTextSpan(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.end = source["end"];
	        this.class = source["class"];
	    }
	}
	export class ViewerRow {
	    offset: number;
	    bytes: number;
	    text?: string;
	    hex?: string;
	    preview?: string;
	    truncated?: boolean;
	    spans?: ViewerTextSpan[];

	    static createFrom(source: any = {}) {
	        return new ViewerRow(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.offset = source["offset"];
	        this.bytes = source["bytes"];
	        this.text = source["text"];
	        this.hex = source["hex"];
	        this.preview = source["preview"];
	        this.truncated = source["truncated"];
	        this.spans = this.convertValues(source["spans"], ViewerTextSpan);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ViewerRange {
	    sessionId: string;
	    path: string;
	    offset: number;
	    bytesRead: number;
	    totalBytes: number;
	    mode: string;
	    firstRow: number;
	    rowCount: number;
	    totalRows: number;
	    rows: ViewerRow[];
	    replacements: number;
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new ViewerRange(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.offset = source["offset"];
	        this.bytesRead = source["bytesRead"];
	        this.totalBytes = source["totalBytes"];
	        this.mode = source["mode"];
	        this.firstRow = source["firstRow"];
	        this.rowCount = source["rowCount"];
	        this.totalRows = source["totalRows"];
	        this.rows = this.convertValues(source["rows"], ViewerRow);
	        this.replacements = source["replacements"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}




	export class VirtualResultRow {
	    rowId: number;
	    entry: FileEntry;
	    selected: boolean;

	    static createFrom(source: any = {}) {
	        return new VirtualResultRow(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rowId = source["rowId"];
	        this.entry = this.convertValues(source["entry"], FileEntry);
	        this.selected = source["selected"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VirtualResultPage {
	    sessionId: string;
	    generation: string;
	    orderVersion: number;
	    selectionVersion?: number;
	    offset: number;
	    totalCount: number;
	    rows: VirtualResultRow[];

	    static createFrom(source: any = {}) {
	        return new VirtualResultPage(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.generation = source["generation"];
	        this.orderVersion = source["orderVersion"];
	        this.selectionVersion = source["selectionVersion"];
	        this.offset = source["offset"];
	        this.totalCount = source["totalCount"];
	        this.rows = this.convertValues(source["rows"], VirtualResultRow);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VirtualResultPageRequest {
	    sessionId: string;
	    expectedGeneration: string;
	    expectedOrder: number;
	    offset: number;
	    limit: number;
	    sort: VirtualResultSort;
	    selectionToken?: string;

	    static createFrom(source: any = {}) {
	        return new VirtualResultPageRequest(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.expectedGeneration = source["expectedGeneration"];
	        this.expectedOrder = source["expectedOrder"];
	        this.offset = source["offset"];
	        this.limit = source["limit"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.selectionToken = source["selectionToken"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

	export class VirtualResultSelectionMutation {
	    token: string;
	    expectedVersion: number;
	    expectedOrder: number;
	    sort: VirtualResultSort;
	    kind: string;
	    rowId?: number;
	    startOffset?: number;
	    endOffset?: number;
	    pattern?: string;
	    caseSensitive?: boolean;
	    everyNth?: number;
	    startFrom?: number;
	    trackedRowIds?: number[];

	    static createFrom(source: any = {}) {
	        return new VirtualResultSelectionMutation(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.expectedVersion = source["expectedVersion"];
	        this.expectedOrder = source["expectedOrder"];
	        this.sort = this.convertValues(source["sort"], VirtualResultSort);
	        this.kind = source["kind"];
	        this.rowId = source["rowId"];
	        this.startOffset = source["startOffset"];
	        this.endOffset = source["endOffset"];
	        this.pattern = source["pattern"];
	        this.caseSensitive = source["caseSensitive"];
	        this.everyNth = source["everyNth"];
	        this.startFrom = source["startFrom"];
	        this.trackedRowIds = source["trackedRowIds"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VirtualResultSelectionResult {
	    selection: VirtualResultSelectionSnapshot;
	    toggledTrackedRows: number[];
	    errorCode?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new VirtualResultSelectionResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.selection = this.convertValues(source["selection"], VirtualResultSelectionSnapshot);
	        this.toggledTrackedRows = source["toggledTrackedRows"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}


	export class Volume {
	    id: string;
	    name: string;
	    mountPath: string;
	    kind?: string;
	    freeBytes?: number;
	    totalBytes?: number;

	    static createFrom(source: any = {}) {
	        return new Volume(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.mountPath = source["mountPath"];
	        this.kind = source["kind"];
	        this.freeBytes = source["freeBytes"];
	        this.totalBytes = source["totalBytes"];
	    }
	}

}

