import { useState, useEffect, useMemo } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Settings as SettingsIcon, Palette, ChevronDown, ChevronUp, Save, Check, Database, Download, ShieldCheck, Trash2, Plus, Loader2, AlertCircle, BookOpen, RefreshCw, History, FolderOpen, Power } from 'lucide-react'
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Table, TableHeader, TableBody, TableRow, TableHead, TableCell } from '@/components/ui/table'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog'
import { PathInputWithBrowser } from '@/components/filesystem'
import { getConfig, setConfig, deleteConfig, getBackups, createBackup, deleteBackup, verifyBackup, downloadBackupUrl, getCalibreLibraries, createCalibreLibrary, deleteCalibreLibrary, triggerCalibreSync, getCalibreSyncHistory } from '@/lib/api'
import { builtInThemes, applyTheme, getDefaultTheme, parseTheme } from '@/lib/themes'
import { formatDate } from '@/lib/format'
import type { ThemeDefinition, ThemeColors, BackupRecord, CalibreLibrary, CalibreSyncLog } from '@/lib/types'

const THEME_KEY = 'theme'

// Labels for each color key, in display order
const colorLabels: { key: keyof ThemeColors; label: string }[] = [
  { key: 'primary', label: 'Primary' },
  { key: 'primaryForeground', label: 'Primary Foreground' },
  { key: 'secondary', label: 'Secondary' },
  { key: 'secondaryForeground', label: 'Secondary Foreground' },
  { key: 'accent', label: 'Accent' },
  { key: 'accentForeground', label: 'Accent Foreground' },
  { key: 'background', label: 'Background' },
  { key: 'foreground', label: 'Foreground' },
  { key: 'muted', label: 'Muted' },
  { key: 'mutedForeground', label: 'Muted Foreground' },
  { key: 'card', label: 'Card' },
  { key: 'cardForeground', label: 'Card Foreground' },
  { key: 'border', label: 'Border' },
  { key: 'input', label: 'Input' },
  { key: 'ring', label: 'Ring' },
  { key: 'destructive', label: 'Destructive' },
  { key: 'destructiveForeground', label: 'Destructive Foreground' },
  { key: 'sidebar', label: 'Sidebar' },
  { key: 'sidebarForeground', label: 'Sidebar Foreground' },
  { key: 'popover', label: 'Popover' },
  { key: 'popoverForeground', label: 'Popover Text' },
  { key: 'success', label: 'Success' },
  { key: 'successForeground', label: 'Success Text' },
  { key: 'warning', label: 'Warning' },
  { key: 'warningForeground', label: 'Warning Text' },
  { key: 'sidebarBorder', label: 'Sidebar Border' },
  { key: 'sidebarAccent', label: 'Sidebar Accent' },
  { key: 'sidebarAccentForeground', label: 'Sidebar Accent Text' },
]

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

function statusBadgeVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
  switch (status) {
    case 'completed': return 'default'
    case 'running': return 'secondary'
    case 'failed': return 'destructive'
    default: return 'outline'
  }
}

const BACKUPS_PER_PAGE = 10

const HEX_COLOR_RE = /^#[0-9a-fA-F]{3}$|^#[0-9a-fA-F]{6}$/

function isValidHex(value: string): boolean {
  return HEX_COLOR_RE.test(value)
}

function Settings() {
  const queryClient = useQueryClient()
  const [themeDraft, setThemeDraft] = useState<ThemeDefinition | null>(null)
  const [customColorsDraft, setCustomColorsDraft] = useState<ThemeColors | null>(null)
  const [showCustomize, setShowCustomize] = useState(false)
  const [customDirty, setCustomDirty] = useState(false)

  // Load saved theme from backend
  const { data: savedConfig } = useQuery({
    queryKey: ['config', THEME_KEY],
    queryFn: () => getConfig(THEME_KEY),
    retry: false,
  })

  const [defaultTheme] = useState<ThemeDefinition>(() => getDefaultTheme())
  const persistedTheme = (() => {
    if (savedConfig?.data?.value) {
      const parsed = parseTheme(savedConfig.data.value)
      if (parsed) {
        return parsed
      }
    }
    return defaultTheme
  })()

  const activeTheme = themeDraft ?? persistedTheme
  const customColors = customColorsDraft ?? activeTheme.colors

  useEffect(() => {
    applyTheme(activeTheme.colors)
  }, [activeTheme])

  // Mutation for saving theme
  const saveMutation = useMutation({
    mutationFn: (theme: ThemeDefinition) =>
      setConfig(THEME_KEY, JSON.stringify(theme)),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['config', THEME_KEY] })
    },
  })

  // Select a built-in theme
  const selectTheme = (theme: ThemeDefinition) => {
    setThemeDraft(theme)
    setCustomColorsDraft(theme.colors)
    setCustomDirty(false)
    saveMutation.mutate(theme)
  }

  // Handle custom color change — always update state for typing, only apply valid hex
  const handleColorChange = (key: keyof ThemeColors, value: string) => {
    const updated = { ...customColors, [key]: value }
    setCustomColorsDraft(updated)
    setCustomDirty(true)
    if (isValidHex(value)) {
      applyTheme(updated)
    }
  }

  // Check if all custom colors are valid hex
  const allColorsValid = Object.values(customColors).every(isValidHex)

  // Save custom colors
  const saveCustomColors = () => {
    if (!allColorsValid) return
    const theme: ThemeDefinition = {
      name: 'Custom',
      colors: customColors,
    }
    setThemeDraft(theme)
    setCustomColorsDraft(theme.colors)
    setCustomDirty(false)
    saveMutation.mutate(theme)
  }

  // Check if a built-in theme matches the active one
  const isActiveBuiltIn = (theme: ThemeDefinition) =>
    theme.name === activeTheme.name &&
    JSON.stringify(theme.colors) === JSON.stringify(activeTheme.colors)

  // Backup state
  const [backupPage, setBackupPage] = useState(0)
  const [deleteTarget, setDeleteTarget] = useState<BackupRecord | null>(null)
  const [verifyingId, setVerifyingId] = useState<number | null>(null)

  // Check if any backup is currently running to enable polling
  const backupsQuery = useQuery({
    queryKey: ['backups', backupPage],
    queryFn: () => getBackups({ limit: BACKUPS_PER_PAGE, offset: backupPage * BACKUPS_PER_PAGE }),
  })

  const hasRunningBackup = backupsQuery.data?.data?.some((b) => b.status === 'running') ?? false

  // Poll while a backup is running
  useEffect(() => {
    if (!hasRunningBackup) return
    const interval = setInterval(() => {
      queryClient.invalidateQueries({ queryKey: ['backups'] })
    }, 2000)
    return () => clearInterval(interval)
  }, [hasRunningBackup, queryClient])

  const createBackupMutation = useMutation({
    mutationFn: createBackup,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['backups'] })
    },
  })

  const deleteBackupMutation = useMutation({
    mutationFn: (id: number) => deleteBackup(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['backups'] })
      setDeleteTarget(null)
    },
  })

  const verifyBackupMutation = useMutation({
    mutationFn: (id: number) => verifyBackup(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['backups'] })
      setVerifyingId(null)
    },
    onError: () => {
      setVerifyingId(null)
    },
  })

  const backups = backupsQuery.data?.data ?? []
  const backupsMeta = backupsQuery.data?.meta
  const totalBackupPages = backupsMeta ? Math.ceil(backupsMeta.total / BACKUPS_PER_PAGE) : 0

  // Calibre state
  const [showAddLibrary, setShowAddLibrary] = useState(false)
  const [newLibraryName, setNewLibraryName] = useState('')
  const [newLibraryPath, setNewLibraryPath] = useState('')
  const [deleteLibraryTarget, setDeleteLibraryTarget] = useState<CalibreLibrary | null>(null)
  const [expandedSyncHistory, setExpandedSyncHistory] = useState<number | null>(null)
  const [syncingLibraryId, setSyncingLibraryId] = useState<number | null>(null)
  const [syncRunToken, setSyncRunToken] = useState(0)

  // Calibre enable toggle
  const calibreEnabledQuery = useQuery({
    queryKey: ['config', 'calibre_enabled'],
    queryFn: () => getConfig('calibre_enabled'),
    retry: false,
  })
  const calibreEnabled = calibreEnabledQuery.data?.data?.value === 'true'

  const calibreEnabledMutation = useMutation({
    mutationFn: (next: boolean) =>
      setConfig('calibre_enabled', next ? 'true' : 'false'),
    onSuccess: () => {
      setCalibreToggleError(null)
      queryClient.invalidateQueries({ queryKey: ['config', 'calibre_enabled'] })
    },
    onError: (err: Error) => {
      setCalibreToggleError(err.message)
    },
  })

  // Data directory state
  const dataDirActiveQuery = useQuery({
    queryKey: ['config', 'data_directory'],
    queryFn: () => getConfig('data_directory'),
    retry: false,
  })
  const dataDirOverrideQuery = useQuery({
    queryKey: ['config', 'data_directory_override'],
    queryFn: () => getConfig('data_directory_override'),
    retry: false,
  })

  const activeDataDir = dataDirActiveQuery.data?.data?.value ?? ''
  const persistedOverride = dataDirOverrideQuery.data?.data?.value ?? ''

  const [dataDirDraft, setDataDirDraft] = useState<string | null>(null)
  const dataDirValue = dataDirDraft ?? persistedOverride
  const [dataDirSavedAt, setDataDirSavedAt] = useState<number | null>(null)
  const [dataDirClearedAt, setDataDirClearedAt] = useState<number | null>(null)
  const [dataDirError, setDataDirError] = useState<string | null>(null)

  const dataDirSaveMutation = useMutation({
    mutationFn: (next: string) => setConfig('data_directory_override', next),
    onSuccess: () => {
      setDataDirSavedAt(Date.now())
      setDataDirClearedAt(null)
      setDataDirError(null)
      queryClient.invalidateQueries({
        queryKey: ['config', 'data_directory_override'],
      })
    },
    onError: (err: Error) => {
      setDataDirError(err.message)
      setDataDirSavedAt(null)
    },
  })

  const dataDirClearMutation = useMutation({
    mutationFn: () => deleteConfig('data_directory_override'),
    onSuccess: () => {
      setDataDirDraft('')
      setDataDirSavedAt(Date.now())
      setDataDirClearedAt(Date.now())
      setDataDirError(null)
      queryClient.invalidateQueries({
        queryKey: ['config', 'data_directory_override'],
      })
    },
    onError: (err: Error) => {
      setDataDirError(err.message)
    },
  })

  // Calibre enable error state
  const [calibreToggleError, setCalibreToggleError] = useState<string | null>(null)

  // Calibre queries
  const calibreLibrariesQuery = useQuery({
    queryKey: ['calibre-libraries'],
    queryFn: () => getCalibreLibraries(),
  })

  const calibreLibraries = useMemo(
    () => calibreLibrariesQuery.data?.data ?? [],
    [calibreLibrariesQuery.data?.data],
  )

  // Sync history query (only fetched when a library is expanded)
  const syncHistoryQuery = useQuery({
    queryKey: ['calibre-sync-history', expandedSyncHistory],
    queryFn: () => getCalibreSyncHistory(expandedSyncHistory!, { limit: 10 }),
    enabled: expandedSyncHistory !== null,
  })

  const activeSyncHistoryQuery = useQuery({
    queryKey: ['calibre-sync-history-active', syncingLibraryId, syncRunToken],
    queryFn: () => getCalibreSyncHistory(syncingLibraryId!, { limit: 1 }),
    enabled: syncingLibraryId !== null,
  })

  const syncHistory: CalibreSyncLog[] = useMemo(
    () => syncHistoryQuery.data?.data ?? [],
    [syncHistoryQuery.data?.data],
  )
  const latestTrackedSync = activeSyncHistoryQuery.data?.data?.[0] ?? null
  const isTrackedSyncComplete =
    latestTrackedSync?.status === 'completed' || latestTrackedSync?.status === 'failed'
  const effectiveSyncingLibraryId = isTrackedSyncComplete ? null : syncingLibraryId

  // Poll while a sync is running
  useEffect(() => {
    if (!effectiveSyncingLibraryId) return
    const interval = setInterval(() => {
      queryClient.invalidateQueries({ queryKey: ['calibre-libraries'] })
      queryClient.invalidateQueries({ queryKey: ['calibre-sync-history', effectiveSyncingLibraryId] })
      queryClient.invalidateQueries({ queryKey: ['calibre-sync-history-active', effectiveSyncingLibraryId] })
    }, 2000)
    return () => clearInterval(interval)
  }, [effectiveSyncingLibraryId, queryClient])

  const createLibraryMutation = useMutation({
    mutationFn: () => createCalibreLibrary({ name: newLibraryName, libraryPath: newLibraryPath }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['calibre-libraries'] })
      setShowAddLibrary(false)
      setNewLibraryName('')
      setNewLibraryPath('')
    },
  })

  const deleteLibraryMutation = useMutation({
    mutationFn: (id: number) => deleteCalibreLibrary(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['calibre-libraries'] })
      setDeleteLibraryTarget(null)
    },
  })

  const triggerSyncMutation = useMutation({
    mutationFn: (id: number) => triggerCalibreSync(id),
    onSuccess: (_data, id) => {
      setSyncRunToken((prev) => prev + 1)
      setSyncingLibraryId(id)
      setExpandedSyncHistory(id)
      queryClient.invalidateQueries({ queryKey: ['calibre-libraries'] })
      queryClient.invalidateQueries({ queryKey: ['calibre-sync-history', id] })
      queryClient.invalidateQueries({ queryKey: ['calibre-sync-history-active', id] })
    },
  })

  return (
    <div className="space-y-6">
      <h1 className="text-3xl font-bold text-foreground">Settings</h1>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <SettingsIcon className="h-5 w-5" />
            Application Settings
          </CardTitle>
          <CardDescription>
            Configure your Lit Ledger experience.
          </CardDescription>
        </CardHeader>
      </Card>

      {/* Theme Picker */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Palette className="h-5 w-5" />
            Theme
          </CardTitle>
          <CardDescription>
            Choose a built-in theme or customize individual colors.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            {builtInThemes.map((theme) => {
              const active = isActiveBuiltIn(theme)
              return (
                <button
                  key={theme.name}
                  onClick={() => selectTheme(theme)}
                  className={`relative rounded-lg border-2 p-4 text-left transition-all hover:shadow-md ${active
                      ? 'border-primary ring-2 ring-primary ring-offset-2'
                      : 'border-border hover:border-primary/50'
                    }`}
                  style={{ backgroundColor: theme.colors.card }}
                >
                  {active && (
                    <div className="absolute top-2 right-2">
                      <Check className="h-4 w-4" style={{ color: theme.colors.primary }} />
                    </div>
                  )}
                  <span
                    className="block text-sm font-semibold mb-3"
                    style={{ color: theme.colors.cardForeground }}
                  >
                    {theme.name}
                  </span>
                  <div className="flex gap-1.5">
                    {(['primary', 'secondary', 'accent', 'background'] as const).map(
                      (colorKey) => (
                        <div
                          key={colorKey}
                          className="h-6 w-6 rounded-full border border-black/10"
                          style={{ backgroundColor: theme.colors[colorKey] }}
                          title={colorKey}
                        />
                      )
                    )}
                  </div>
                </button>
              )
            })}
          </div>

          {saveMutation.isError && (
            <p className="mt-3 text-sm text-destructive">
              Failed to save theme. Please try again.
            </p>
          )}
        </CardContent>
      </Card>

      {/* Custom Colors (Advanced) */}
      <Card>
        <CardHeader>
          <button
            onClick={() => setShowCustomize(!showCustomize)}
            className="flex w-full items-center justify-between text-left"
            aria-expanded={showCustomize}
          >
            <div>
              <CardTitle className="flex items-center gap-2">
                <Palette className="h-5 w-5" />
                Customize Colors
              </CardTitle>
              <CardDescription className="mt-1.5">
                Fine-tune individual colors for a custom look.
              </CardDescription>
            </div>
            {showCustomize ? (
              <ChevronUp className="h-5 w-5 text-muted-foreground" />
            ) : (
              <ChevronDown className="h-5 w-5 text-muted-foreground" />
            )}
          </button>
        </CardHeader>
        {showCustomize && (
          <CardContent>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
              {colorLabels.map(({ key, label }) => (
                <div key={key} className="flex items-center gap-3">
                  <label
                    htmlFor={`color-${key}`}
                    className="relative flex-shrink-0"
                  >
                    <input
                      id={`color-${key}`}
                      type="color"
                      value={customColors[key]}
                      onChange={(e) => handleColorChange(key, e.target.value)}
                      className="absolute inset-0 w-full h-full opacity-0 cursor-pointer"
                    />
                    {/* Visual swatch proxy for the hidden <input type="color">; not a button. */}
                    {/* eslint-disable-next-line lit-ledger/no-ad-hoc-button */}
                    <div
                      className="h-9 w-9 rounded-md border border-border cursor-pointer"
                      style={{ backgroundColor: customColors[key] }}
                    />
                  </label>
                  <div className="flex-1 min-w-0">
                    <div className="text-sm font-medium text-foreground truncate">
                      {label}
                    </div>
                    <Input
                      type="text"
                      value={customColors[key]}
                      onChange={(e) => handleColorChange(key, e.target.value)}
                      className={`mt-1 h-8 text-xs font-mono ${!isValidHex(customColors[key]) ? 'border-red-500 ring-red-500' : ''
                        }`}
                    />
                  </div>
                </div>
              ))}
            </div>

            <div className="mt-6 flex items-center gap-3">
              <Button
                onClick={saveCustomColors}
                disabled={!customDirty || !allColorsValid || saveMutation.isPending}
              >
                <Save className="h-4 w-4" />
                {saveMutation.isPending ? 'Saving...' : 'Save Custom Theme'}
              </Button>
              {!customDirty && activeTheme.name === 'Custom' && (
                <span className="text-sm text-muted-foreground">
                  Custom theme saved.
                </span>
              )}
            </div>
          </CardContent>
        )}
      </Card>

      {/* Backup & Restore */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <Database className="h-5 w-5" />
                Backup & Restore
              </CardTitle>
              <CardDescription className="mt-1.5">
                Create and manage database backups.
              </CardDescription>
            </div>
            <Button
              onClick={() => createBackupMutation.mutate()}
              disabled={createBackupMutation.isPending || hasRunningBackup}
            >
              {createBackupMutation.isPending || hasRunningBackup ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Plus className="h-4 w-4" />
              )}
              {createBackupMutation.isPending ? 'Creating...' : hasRunningBackup ? 'Backup Running...' : 'Create Backup'}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {createBackupMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Failed to create backup: {createBackupMutation.error?.message ?? 'Unknown error'}
            </div>
          )}

          {verifyBackupMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Backup verification failed: {verifyBackupMutation.error?.message ?? 'Unknown error'}
            </div>
          )}

          {backupsQuery.isLoading ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin mr-2" />
              Loading backups...
            </div>
          ) : backups.length === 0 ? (
            <p className="py-8 text-center text-muted-foreground">
              No backups yet. Create your first backup to get started.
            </p>
          ) : (
            <>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Filename</TableHead>
                    <TableHead>Size</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Type</TableHead>
                    <TableHead>Created</TableHead>
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {backups.map((backup) => (
                    <TableRow key={backup.id}>
                      <TableCell className="font-medium">
                        <div>{backup.filename}</div>
                        {backup.errorMessage && (
                          <div className="mt-1 text-xs text-destructive flex items-center gap-1">
                            <AlertCircle className="h-3 w-3" />
                            {backup.errorMessage}
                          </div>
                        )}
                      </TableCell>
                      <TableCell>{formatFileSize(backup.sizeBytes)}</TableCell>
                      <TableCell>
                        <Badge variant={statusBadgeVariant(backup.status)}>
                          {backup.status === 'running' && (
                            <Loader2 className="h-3 w-3 animate-spin mr-1" />
                          )}
                          {backup.status}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-muted-foreground">{backup.type}</TableCell>
                      <TableCell className="text-muted-foreground">
                        {formatDate(backup.startedAt)}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center justify-end gap-1">
                          {backup.status === 'completed' && (
                            <>
                              <a
                                href={downloadBackupUrl(backup.id)}
                                download
                                title="Download backup"
                                className="inline-flex items-center justify-center h-9 rounded-md px-3 text-sm font-medium transition-colors hover:bg-accent hover:text-accent-foreground"
                              >
                                <Download className="h-4 w-4" />
                              </a>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={verifyingId === backup.id}
                                onClick={() => {
                                  setVerifyingId(backup.id)
                                  verifyBackupMutation.mutate(backup.id)
                                }}
                                title="Verify integrity"
                              >
                                {verifyingId === backup.id ? (
                                  <Loader2 className="h-4 w-4 animate-spin" />
                                ) : (
                                  <ShieldCheck className="h-4 w-4" />
                                )}
                              </Button>
                            </>
                          )}
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setDeleteTarget(backup)}
                            title="Delete backup"
                          >
                            <Trash2 className="h-4 w-4 text-destructive" />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>

              {totalBackupPages > 1 && (
                <div className="mt-4 flex items-center justify-between">
                  <p className="text-sm text-muted-foreground">
                    Showing {backupPage * BACKUPS_PER_PAGE + 1}–{Math.min((backupPage + 1) * BACKUPS_PER_PAGE, backupsMeta?.total ?? 0)} of {backupsMeta?.total ?? 0} backups
                  </p>
                  <div className="flex items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={backupPage === 0}
                      onClick={() => setBackupPage((p) => p - 1)}
                    >
                      Previous
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={backupPage >= totalBackupPages - 1}
                      onClick={() => setBackupPage((p) => p + 1)}
                    >
                      Next
                    </Button>
                  </div>
                </div>
              )}
            </>
          )}
        </CardContent>
      </Card>

      {/* Data Directory */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FolderOpen className="h-5 w-5" />
            Data Directory
          </CardTitle>
          <CardDescription className="mt-1.5">
            Override the directory where Lit Ledger stores its data. Changes
            take effect on next restart.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-1">
            <span className="text-sm font-medium text-foreground">
              Current (active)
            </span>
            {dataDirActiveQuery.isLoading ? (
              <p className="text-sm text-muted-foreground">Loading...</p>
            ) : (
              <code
                data-testid="data-dir-current"
                className="block break-all rounded bg-muted px-2 py-1 text-xs font-mono text-foreground"
              >
                {activeDataDir || '(not set)'}
              </code>
            )}
          </div>
          <div className="space-y-2">
            <label
              htmlFor="data-directory-override"
              className="text-sm font-medium text-foreground"
            >
              Override
            </label>
            <PathInputWithBrowser
              id="data-directory-override"
              value={dataDirValue}
              onChange={setDataDirDraft}
              purposeHint="writable_dir"
              placeholder="/data"
              browseTitle="Choose data directory"
              aria-describedby={
                dataDirError ? 'data-directory-override-error' : undefined
              }
            />
          </div>

          {dataDirError && (
            <div
              id="data-directory-override-error"
              role="alert"
              className="flex items-start gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{dataDirError}</span>
            </div>
          )}

          {dataDirSavedAt !== null && (
            <div
              data-testid="data-dir-restart-banner"
              role="status"
              className="flex items-start gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 p-3 text-sm text-amber-700 dark:text-amber-400"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>
                {dataDirClearedAt !== null
                  ? 'Override cleared. On next restart, the env-var DATA_DIR will apply.'
                  : 'Saved. The change takes effect on next restart. Your data will not be moved automatically — ensure the new directory is ready.'}
              </span>
            </div>
          )}

          <div className="flex items-center gap-2">
            <Button
              onClick={() => dataDirSaveMutation.mutate(dataDirValue)}
              disabled={
                dataDirSaveMutation.isPending ||
                dataDirValue === persistedOverride
              }
            >
              {dataDirSaveMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Save className="h-4 w-4" />
              )}
              {dataDirSaveMutation.isPending ? 'Saving...' : 'Save'}
            </Button>
            <Button
              variant="outline"
              onClick={() => dataDirClearMutation.mutate()}
              disabled={
                dataDirClearMutation.isPending ||
                (!persistedOverride && !dataDirDraft)
              }
            >
              {dataDirClearMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Trash2 className="h-4 w-4" />
              )}
              Clear
            </Button>
          </div>
        </CardContent>
      </Card>

      {/* Calibre Integration */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <BookOpen className="h-5 w-5" />
                Calibre Integration
              </CardTitle>
              <CardDescription className="mt-1.5">
                Connect and sync your Calibre libraries.
              </CardDescription>
            </div>
            {calibreEnabled && (
              <Button onClick={() => setShowAddLibrary(true)}>
                <Plus className="h-4 w-4" />
                Add Library
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent>
          <div className="mb-4 flex items-center gap-3">
            <input
              id="calibre-enabled-toggle"
              type="checkbox"
              checked={calibreEnabled}
              onChange={(e) => calibreEnabledMutation.mutate(e.target.checked)}
              disabled={
                calibreEnabledQuery.isLoading || calibreEnabledMutation.isPending
              }
              aria-describedby={
                calibreToggleError ? 'calibre-enabled-error' : undefined
              }
              className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
            />
            <label
              htmlFor="calibre-enabled-toggle"
              className="text-sm font-medium text-foreground"
            >
              Enable Calibre integration
            </label>
          </div>
          {calibreToggleError && (
            <div
              id="calibre-enabled-error"
              role="alert"
              className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive"
            >
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              {calibreToggleError}
            </div>
          )}
          {!calibreEnabled ? (
            <div className="flex flex-col items-start gap-3 rounded-md border border-border bg-muted/40 p-4">
              <p className="text-sm text-muted-foreground">
                Calibre integration is currently disabled. Enable it to connect
                and sync Calibre libraries.
              </p>
              {calibreLibrariesQuery.isLoading ? (
                <p
                  data-testid="calibre-hidden-libraries-loading"
                  className="text-xs text-muted-foreground"
                >
                  Checking existing libraries...
                </p>
              ) : calibreLibraries.length > 0 ? (
                <p
                  data-testid="calibre-hidden-libraries-message"
                  className="text-xs text-muted-foreground"
                >
                  {calibreLibraries.length}{' '}
                  {calibreLibraries.length === 1 ? 'library' : 'libraries'}{' '}
                  {calibreLibraries.length === 1 ? 'is' : 'are'} configured but
                  hidden while integration is disabled.
                </p>
              ) : (
                <p
                  data-testid="calibre-hidden-libraries-empty"
                  className="text-xs text-muted-foreground"
                >
                  No Calibre libraries configured yet.
                </p>
              )}
              <Button
                variant="secondary"
                onClick={() => calibreEnabledMutation.mutate(true)}
                disabled={calibreEnabledMutation.isPending}
              >
                <Power className="h-4 w-4" />
                Enable
              </Button>
            </div>
          ) : (
            <>
          {createLibraryMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Failed to add library: {createLibraryMutation.error?.message ?? 'Unknown error'}
            </div>
          )}

          {triggerSyncMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Failed to trigger sync: {triggerSyncMutation.error?.message ?? 'Unknown error'}
            </div>
          )}

          {calibreLibrariesQuery.isLoading ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin mr-2" />
              Loading Calibre libraries...
            </div>
          ) : calibreLibraries.length === 0 ? (
            <p className="py-8 text-center text-muted-foreground">
              No Calibre libraries configured. Add one to get started.
            </p>
          ) : (
            <div className="space-y-4">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Name</TableHead>
                    <TableHead>Path</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Last Sync</TableHead>
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {calibreLibraries.map((lib) => (
                    <TableRow key={lib.id}>
                      <TableCell className="font-medium">{lib.name}</TableCell>
                      <TableCell className="text-muted-foreground font-mono text-sm">{lib.libraryPath}</TableCell>
                      <TableCell>
                        <Badge variant={lib.isActive ? 'default' : 'secondary'}>
                          {lib.isActive ? 'Active' : 'Inactive'}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {lib.lastSyncAt ? formatDate(lib.lastSyncAt) : 'Never'}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setExpandedSyncHistory(
                              expandedSyncHistory === lib.id ? null : lib.id
                            )}
                            title="Sync history"
                          >
                            <History className="h-4 w-4" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={effectiveSyncingLibraryId === lib.id || triggerSyncMutation.isPending}
                            onClick={() => triggerSyncMutation.mutate(lib.id)}
                            title="Trigger sync"
                          >
                            {effectiveSyncingLibraryId === lib.id ? (
                              <Loader2 className="h-4 w-4 animate-spin" />
                            ) : (
                              <RefreshCw className="h-4 w-4" />
                            )}
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setDeleteLibraryTarget(lib)}
                            title="Delete library"
                          >
                            <Trash2 className="h-4 w-4 text-destructive" />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>

              {/* Sync History (expandable per library) */}
              {expandedSyncHistory !== null && (
                <Card>
                  <CardHeader>
                    <CardTitle className="text-sm flex items-center gap-2">
                      <History className="h-4 w-4" />
                      Sync History — {calibreLibraries.find((l) => l.id === expandedSyncHistory)?.name ?? 'Unknown'}
                    </CardTitle>
                  </CardHeader>
                  <CardContent>
                    {syncHistoryQuery.isLoading ? (
                      <div className="flex items-center justify-center py-4 text-muted-foreground">
                        <Loader2 className="h-4 w-4 animate-spin mr-2" />
                        Loading sync history...
                      </div>
                    ) : syncHistory.length === 0 ? (
                      <p className="py-4 text-center text-sm text-muted-foreground">
                        No sync history yet.
                      </p>
                    ) : (
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Status</TableHead>
                            <TableHead>Added</TableHead>
                            <TableHead>Updated</TableHead>
                            <TableHead>Skipped</TableHead>
                            <TableHead>Started</TableHead>
                            <TableHead>Completed</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {syncHistory.map((log) => (
                            <TableRow key={log.id}>
                              <TableCell>
                                <Badge variant={statusBadgeVariant(log.status)}>
                                  {log.status === 'running' && (
                                    <Loader2 className="h-3 w-3 animate-spin mr-1" />
                                  )}
                                  {log.status}
                                </Badge>
                                {log.errorMessage && (
                                  <div className="mt-1 text-xs text-destructive flex items-center gap-1">
                                    <AlertCircle className="h-3 w-3" />
                                    {log.errorMessage}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell>{log.booksAdded}</TableCell>
                              <TableCell>{log.booksUpdated}</TableCell>
                              <TableCell>{log.booksSkipped}</TableCell>
                              <TableCell className="text-muted-foreground">
                                {formatDate(log.startedAt)}
                              </TableCell>
                              <TableCell className="text-muted-foreground">
                                {log.completedAt ? formatDate(log.completedAt) : '—'}
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    )}
                  </CardContent>
                </Card>
              )}
            </div>
          )}
            </>
          )}
        </CardContent>
      </Card>

      {/* Add Calibre Library Dialog */}
      <Dialog open={showAddLibrary} onOpenChange={(open) => { if (!open) setShowAddLibrary(false) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add Calibre Library</DialogTitle>
            <DialogDescription>
              Enter the name and file path for your Calibre library.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div className="space-y-2">
              <label htmlFor="calibre-lib-name" className="text-sm font-medium text-foreground">
                Library Name
              </label>
              <Input
                id="calibre-lib-name"
                placeholder="My Calibre Library"
                value={newLibraryName}
                onChange={(e) => setNewLibraryName(e.target.value)}
              />
            </div>
            <div className="space-y-2">
              <label htmlFor="calibre-lib-path" className="text-sm font-medium text-foreground">
                Library Path
              </label>
              <PathInputWithBrowser
                id="calibre-lib-path"
                value={newLibraryPath}
                onChange={setNewLibraryPath}
                purposeHint="calibre_library"
                browseTitle="Choose Calibre library"
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => {
                setShowAddLibrary(false)
                setNewLibraryName('')
                setNewLibraryPath('')
              }}
              disabled={createLibraryMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              onClick={() => createLibraryMutation.mutate()}
              disabled={createLibraryMutation.isPending || !newLibraryName.trim() || !newLibraryPath.trim()}
            >
              {createLibraryMutation.isPending ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Adding...
                </>
              ) : (
                'Add Library'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Calibre Library Confirmation Dialog */}
      <Dialog open={deleteLibraryTarget !== null} onOpenChange={(open) => { if (!open) setDeleteLibraryTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Calibre Library</DialogTitle>
            <DialogDescription>
              Are you sure you want to remove the Calibre library "{deleteLibraryTarget?.name}"? This will not delete the actual Calibre library files.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteLibraryTarget(null)}
              disabled={deleteLibraryMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (deleteLibraryTarget) deleteLibraryMutation.mutate(deleteLibraryTarget.id)
              }}
              disabled={deleteLibraryMutation.isPending}
            >
              {deleteLibraryMutation.isPending ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Deleting...
                </>
              ) : (
                'Delete'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Backup Confirmation Dialog */}
      <Dialog open={deleteTarget !== null} onOpenChange={(open) => { if (!open) setDeleteTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Backup</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete the backup "{deleteTarget?.filename}"? This action cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteTarget(null)}
              disabled={deleteBackupMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (deleteTarget) deleteBackupMutation.mutate(deleteTarget.id)
              }}
              disabled={deleteBackupMutation.isPending}
            >
              {deleteBackupMutation.isPending ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Deleting...
                </>
              ) : (
                'Delete'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

export default Settings
