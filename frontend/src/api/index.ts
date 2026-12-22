/**
 * @file index.ts
 * @description The API layer's public surface. Components and stores import from here, never from `pocketbase` or the files of this folder.
 * Used by: stores and screens.
 */
export { isAuthenticated, onAuthChange, pb, setKeepSignedIn } from './client';
export { fieldMessages, requestErrorMessage, statusOf } from './errors';
export { finishSetup, getMe, needsCode, getSetupStatus, listSessions, login, logout, startSetup } from './authApi';
export type { Credentials, Me, Session, SetupFinish, SetupStart } from './authApi';
export { getHealth } from './healthApi';
export type { Health } from './healthApi';
export { subscribeTopic } from './realtime';
export { getContainerHistory, getHostCurrent, getHostHistory, getHostSummary, getProjectHistory, getStorageSummary } from './metricsApi';
export type { ContainerSample, Filesystem, History, HostSample, HostSummary, MetricsRange, Point, StorageSummary } from './metricsApi';
export { getApp, getAppLogs, getDockerDF, getDockerPage, ignoreApp, listApps, setAppIcon, unignoreApp } from './appsApi';
export type {
  App, AppList, AppMessage, AppState, Container, DFRow, DockerContainerRow, DockerDF, DockerImageRow, DockerKind, DockerNetworkRow, DockerPages, DockerVolumeRow, LogLine, Mount, Port,
} from './appsApi';
export { followLogs } from './logStream';
export { ackAlert, getAttention, getNotificationSettings, listAlertRules, listAlerts, saveAlertRules, saveNotificationSettings, testNotifications } from './alertsApi';
export type { Alert, AlertEvent, AlertRule, AlertRuleEdit, AlertLevel, NotificationSettings, QuietTime, TestResults } from './alertsApi';
export { listActivity } from './activityApi';
export type { ActivityEntry, ActivityLevel } from './activityApi';
export { applySettings } from './settingsApi';
export type { EnvChange, EnvSetting, FolderSetting, LabelSetting, PortSetting, ServiceSettings, SettingsChange, SettingsResult } from './settingsApi';
export { listPrebuilt } from './prebuiltApi';
export type { PrebuiltEntry, PrebuiltState } from './prebuiltApi';
export { getMediaApp, matchMediaFolders, resetMediaPassword, revealMediaKey, rotateMediaKey, setupMedia } from './mediaApi';
export type { MediaApp, MediaFolders, MediaSetupRequest, MediaSetupStarted } from './mediaApi';
export {
  isSuiteId, getClaimLink, getSuiteSwitcher, installSuiteApp, listSuite, refreshSuiteClaim, getSuiteLinked, resetSuitePassword, makeDbAdminLogin, setSuiteDbAdmin, setSuiteLinked,
} from './suiteApi';
export type { ClaimLink, DbAdminLogin, FilesChoice, LinkedFolder, LinkedFolders, Placement, SuiteApp, SuiteId } from './suiteApi';
export { adoptApp, analysisOf, analyzeCompose, createApp, getCompose, removeApp, runAppAction, saveCompose } from './deployApi';
export type { AdoptMode, Analysis, AnalysisIssue, AnalysisService, AnalysisVariable, AppAction, ContainerForm, EnvEntry } from './deployApi';
export { cancelJob, followJobLog, getJob, isFinished } from './jobsApi';
export type { Job } from './jobsApi';
export { openHostShellTicket, openShellTicket, ShellSession, shellSocketUrl } from './terminalApi';
export type { ShellEnd, ShellTicket } from './terminalApi';
export { applyHomeApps, checkHomeDomain, detectHomeProvider, getHomeDomain, listHomeDomains, listHomeProviders, removeHomeDomain, saveHomeDomain, testHomeDomain } from './homeDomainApi';
export type { HomeAppPending, HomeCredentials, HomeDomainStatus, HomeField, HomeInput, HomeProvider } from './homeDomainApi';
export {
  applyNetwork, caCertificateUrl, checkPublic, createRoute, deleteRoute, downloadCaCertificate, getCaInfo, getCertificates, getNetworkStatus, getPublicIp, getPublicSteps, grantForwardAuth, listRoutes, saveAcme, saveGate, saveIPv6Home, saveLocalNames, savePublicIp, updateRoute,
} from './networkApi';
export type { GateSettings, CaInfo, ChecklistItem, ChecklistState, NetworkStatus, PublicCheckResult, PublicIp, PublicStatus, PublicSteps, Route, RouteCertificate, RouteInput } from './networkApi';
export { getTailscale, getTailscaleCert, installTailscale, loginTailscale, logoutTailscale } from './remoteApi';
export type { TailscaleDevice, TailscaleStatus } from './remoteApi';
export { checkUpdates, getHistory, getUpdateState, listAppRoutes, listUpdates, setUpdatePolicy, skipUpdate, startRollback, startUpdate } from './updatesApi';
export type { AppRoute, HistoryRun, ImageUpdate, RunImage, RunResult, UpdatePolicy, UpdateState } from './updatesApi';
export { listRegistries, removeRegistry, saveRegistry, testRegistry } from './registriesApi';
export type { RegistryLogin, RegistryTest } from './registriesApi';
export {
  acceptChange, adoptPerson, changeOwnPassword, createPerson, listAudit, listPeople, removePerson, resetAuthenticator, revokeOtherSessions, revokeSession, scanPeople, setPersonPassword, updatePerson,
} from './peopleApi';
export type {
  Authenticator, AuditEntry, LoginChoice, PersonUpdated, ShareChoice, AuditFilter, FoundUser, NewPerson, PeopleList, Person, PersonCreated, PersonPatch, Removed, Role, SambaState,
} from './peopleApi';
export {
  createFolder, deleteFolder, ejectDisk, forgetDisk, getDisk, getFolderHistory, getStorageMap, getUsage, ignoreDisk, installSmartmontools, listDisks, listFolders, measureUsage, mountDisk, refreshDisks, renameFolder, requestEraseToken, saveSchedule, setDiskUse, setupDisk, startSelfTest,
} from './storageApi';
export type {
  AppUsage, BackupState, Disk, DiskDetail, DiskList, DiskPurpose, Folder, FolderInput, MapDisk, MapPart, Schedule, SetupMode, SetupRequest, SizeState, StorageMap, UsagePlace, UsageView,
} from './storageApi';
export { applyShares, createShare, deleteShare, getShareOptions, listShares, makeShareWritable, updateShare } from './sharesApi';
export type { Share, ShareFlag, ShareFolder, ShareInput, ShareLevel, SharePerson, SharesStatus } from './sharesApi';
export { browseDisk, cancelMove, confirmRemoveSource, installRsync, listMoves, pauseMove, planMove, removeSource, resumeMove, startMove } from './movesApi';
export type { BrowseFolder, Move, MoveKind, MovePhase, MovePlan, MoveRepoint, MoveRequest, MoveUseFolder } from './movesApi';
export { getIdentity, getWizard, patchWizard, saveIdentity } from './firstrunApi';
export type { Identity, StepId, StepStatus } from './firstrunApi';
export { createDisksClient, disksClient, setDisksClient } from './disksApi';
export type { ApplyOptions, DiskCalls, DiskChoice, DisksClient, SetupDisk } from './disksApi';
export {
  backupsClient, setBackupsClient, recoverList, recoverRestart, recoverStage, browseRestorePoint, confirmRecoveryKey, getBackups, getCoverage, getDestinationHistory, getRecoveryKey, ignoreCoverage, listBackupDisks, listRestorePoints, listRuns, removeDestination, removeJob, restoreApp, restoreEverything, openDownload, prepareDownload, restoreFiles, restoreSettings, runJob, saveDestination, saveJob, startAgainDestination, startCheck, testDestination,
} from './backupsApi';
export { getNames, listNames, restoreIntoApp, restoreNames } from './namesApi';
export type { IntoAppAnswer, NameEntry, NamesAnswer } from './namesApi';
export type {
  RecoverInput, BackupDisk, BackupJob, BackupsOverview, Consistency, Coverage, CoverageItem, FolderRef, Destination, DestinationConfig, DestinationCredentials, DestinationInput, DestinationKind, JobDestinationStatus, JobHealth, JobInput, JobSources, RecoveryKey, RecoveryKeyInfo, DownloadRequest, RestoreFile, RestorePoint, Retention, RunView, BackupSchedule,
} from './backupsApi';
export { checkHostUpdates, getDockerUpdate, getHostUpdates, installHostUpdates, restartHost, saveHostUpdateSettings, scheduleHostInstall, startDockerUpdate } from './hostUpdatesApi';
export type { DockerRun, DockerStep, DockerUpdateState, HostJobStarted, HostPackage, HostSettingsPatch, HostUpdateSettings, HostUpdates } from './hostUpdatesApi';
export {
  followJournal, getHostHardware, getHostNetwork, getHostPower, getHostSystem, getJournal, listHostServices, listPorts, powerAction, restartHostService, saveHostSystem, savePowerSchedule,
} from './hostSystemApi';
export type {
  HostHardware, HostNetwork, HostPower, HostService, HostSystem, HostSystemPatch, JournalEntry, JournalQuery, JournalRange, ListeningPort, LogLevel, NetInterface, PowerSchedule,
} from './hostSystemApi';
export { checkYardUpdate, clearYardToken, getYardStatus, saveYardToken, startYardUpdate } from './selfUpdateApi';
export type { YardOutcome, YardStatus } from './selfUpdateApi';
export {
  confirmVolumePrune, confirmVolumeRemoval, getContainerInspect, getImageDetail, getNetworkDetail, getPrunable, getVolumeDetail, pruneBuildCache, pruneContainers, pruneImages, pruneNetworks, pruneVolumes, removeContainer, removeImage, removeNetwork, removeVolume, runContainerAction,
} from './dockerApi';
export type { ContainerAction, Prunable, PruneKind, PruneResult } from './dockerApi';
export { getYear } from './yearApi';
export type { BoxYear } from './yearApi';
export { authorizeApp, getAccess, putAccess } from './accessApi';
export type { Access, AccessApp, AccessCell, AccessPerson, AppChoice, AppRole, AuthorizeQuery } from './accessApi';
export { getAccount, getMyShares, patchAccount, startTwoStep, confirmTwoStep, stopTwoStep } from './accountApi';
export type { Account, MyShares } from './accountApi';
export { getGraphics, getGraphicsPlan, setUpGraphics } from './graphicsApi';
export type { GraphicsPlan, GraphicsStatus } from './graphicsApi';
export { checkCompass, getCompass, removeCompass, setCompassApp, setCompassOn, updateCompass } from './compassApi';
export type { CompassApp, CompassDownload, CompassLoading, CompassStatus } from './compassApi';
export { getCompassHistory, getCompassInsight } from './compassInsightApi';
export type { CompassInsight, CompassModelInfo, CompassRow, CompassWindow } from './compassInsightApi';
