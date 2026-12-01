import { useEffect, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ArrowUpCircle, CheckCircle2, ChevronDown, ExternalLink, Loader2, RefreshCw } from 'lucide-react'
import { Page, PageHeader } from '@/components/layout'
import { Badge, type Tone } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, Input, Select } from '@/components/ui/input'
import { ListSkeleton, QueryError } from '@/components/ui/states'
import { api } from '@/lib/api'
import { keys, useAction, useCheckUpdates, useMachines, useStatus, useUpgrade } from '@/lib/queries'
import { Dot } from '@/lib/status'
import { cn } from '@/lib/utils'

function normVer(v?: string) {
  const s = (v || '').trim().replace(/^V/, '')
  if (!s || s === '—' || s === 'dev') return s
  return s.startsWith('v') ? s : (/^\d+\./.test(s) ? `v${s}` : s)
}

type MachineRow = {
  machineId: string
  machineName: string
  agentVersion: string
  arch: string
  upgradeStatus: string
  upgradeMessage: string
}

type RowState = {
  tone: Tone
  label: string
  /** Short phase under the badge while updating, e.g. Downloading. */
  detail?: string
  spinner?: boolean
  selectable: boolean
}

function phaseLabel(phase: string) {
  switch (phase) {
    case 'downloading': return 'Downloading'
    case 'restarting': return 'Restarting'
    case 'pending_restart': return 'Needs restart'
    case 'failed': return 'Failed'
    default: return phase ? phase.replace(/_/g, ' ') : ''
  }
}

function rowState(m: MachineRow, target: string): RowState {
  const phase = (m.upgradeStatus || '').toLowerCase()
  const current = !!target && normVer(m.agentVersion) === target
  if (phase === 'failed') return { tone: 'danger', label: 'Failed', selectable: true }
  if (phase === 'downloading' || phase === 'restarting' || phase === 'pending_restart') {
    return {
      tone: phase === 'pending_restart' ? 'warning' : 'info',
      label: 'Updating',
      detail: phaseLabel(phase),
      spinner: true,
      selectable: false,
    }
  }
  if (current) return { tone: 'success', label: 'Current', selectable: false }
  if (target) return { tone: 'warning', label: 'Update available', selectable: true }
  return { tone: 'neutral', label: 'Idle', selectable: true }
}

function phaseHint(phase: string, message?: string) {
  if (message) return message
  switch (phase) {
    case 'downloading': return 'Fetching release…'
    case 'restarting': return 'Restarting aetherixd…'
    case 'pending_restart': return 'Binaries installed — restart this node to finish'
    case 'failed': return 'Upgrade failed'
    default: return ''
  }
}

export function UpdatesSettings() {
  const st = useStatus()
  const machines = useMachines()
  const upgrade = useUpgrade()
  const [channel, setChannel] = useState('latest')
  const [version, setVersion] = useState('')
  const [mirror, setMirror] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [optionsOpen, setOptionsOpen] = useState(false)
  const checkQ = useCheckUpdates(channel)
  const qc = useQueryClient()

  useEffect(() => {
    const latest = checkQ.data?.latestVersion
    if (latest) setVersion((v) => v || latest)
  }, [checkQ.data?.latestVersion])

  const status = upgrade.data
  const target = normVer(version || checkQ.data?.latestVersion || status?.desiredVersion)
  const running = normVer(st.data?.version || checkQ.data?.currentVersion)
  const latest = normVer(checkQ.data?.latestVersion)
  const desired = normVer(status?.desiredVersion)
  const updateAvailable = !!checkQ.data?.updateAvailable
  const rolling = !!desired

  const rows: MachineRow[] = useMemo(() => {
    if (status?.machines?.length) {
      return status.machines.map((m) => ({
        machineId: m.machineId,
        machineName: m.machineName,
        agentVersion: m.agentVersion || '—',
        arch: m.arch,
        upgradeStatus: m.upgradeStatus,
        upgradeMessage: m.upgradeMessage,
      }))
    }
    return (machines.data ?? []).map((m) => ({
      machineId: m.id,
      machineName: m.name,
      agentVersion: m.agentVersion || '—',
      arch: m.arch,
      upgradeStatus: m.upgradeStatus,
      upgradeMessage: m.upgradeMessage,
    }))
  }, [status?.machines, machines.data])

  const behind = rows.filter((m) => rowState(m, target).selectable && !!target && normVer(m.agentVersion) !== target)
  const selectedBehind = selected.length
    ? selected.filter((id) => behind.some((m) => m.machineId === id))
    : behind.map((m) => m.machineId)
  const canUpgrade = !!target && selectedBehind.length > 0 && !rows.some((m) => {
    const p = (m.upgradeStatus || '').toLowerCase()
    return p === 'downloading' || p === 'restarting'
  })

  const onTargetCount = target
    ? rows.filter((m) => normVer(m.agentVersion) === target).length
    : (status?.onTarget ?? 0)
  const total = rows.length || status?.total || 0
  const failedCount = rows.filter((m) => (m.upgradeStatus || '').toLowerCase() === 'failed').length
  const activeCount = rows.filter((m) => {
    const p = (m.upgradeStatus || '').toLowerCase()
    return p === 'downloading' || p === 'restarting' || p === 'pending_restart'
  }).length

  const check = useAction(async () => {
    const r = await api.cluster.checkUpdates({ channel })
    await qc.invalidateQueries({ queryKey: keys.checkUpdates(channel) })
    if (r.latestVersion) setVersion(r.latestVersion)
    return r
  }, {
    success: (r) => (r.updateAvailable
      ? `${normVer(r.latestVersion)} is available`
      : `Already on ${normVer(r.latestVersion) || 'latest'}`),
  })

  const start = useAction(
    async () => {
      const r = await api.cluster.startUpgrade({
        version: target,
        channel,
        machineIds: selected.length ? selectedBehind : [],
        downloadBase: mirror.trim(),
      })
      if (r.status) qc.setQueryData(keys.upgrade, r.status)
      return r
    },
    {
      invalidate: [keys.upgrade, keys.machines, keys.status, keys.checkUpdates(channel)],
      success: selected.length
        ? `Upgrading ${selectedBehind.length} machine${selectedBehind.length === 1 ? '' : 's'} to ${target}`
        : `Upgrading cluster to ${target}`,
      onSuccess: () => setSelected([]),
    },
  )

  const cancel = useAction(() => api.cluster.cancelUpgrade({}), {
    invalidate: [keys.upgrade, keys.machines],
    success: 'Upgrade cancelled',
  })

  const toggle = (id: string) => setSelected((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]))
  const selectAllBehind = () => setSelected(behind.map((m) => m.machineId))
  const clearSelection = () => setSelected([])

  const headline = (() => {
    if (rolling && activeCount > 0) {
      return {
        tone: 'info' as Tone,
        pulse: true,
        title: `Upgrading to ${desired}`,
        detail: `${onTargetCount} of ${total} on target${activeCount ? ` · ${activeCount} in progress` : ''}${failedCount ? ` · ${failedCount} failed` : ''}`,
      }
    }
    if (rolling && failedCount > 0) {
      return {
        tone: 'danger' as Tone,
        title: `Upgrade to ${desired} needs attention`,
        detail: `${failedCount} machine${failedCount === 1 ? '' : 's'} failed · ${onTargetCount}/${total} on target`,
      }
    }
    if (rolling) {
      return {
        tone: onTargetCount === total && total > 0 ? 'success' as Tone : 'warning' as Tone,
        title: onTargetCount === total && total > 0 ? `Cluster is on ${desired}` : `Rolling to ${desired}`,
        detail: `${onTargetCount} of ${total} machines on target`,
      }
    }
    if (checkQ.isLoading && !checkQ.data) {
      return { tone: 'neutral' as Tone, title: 'Checking for updates…', detail: running ? `This API is on ${running}` : 'Connecting to the cluster' }
    }
    if (updateAvailable && latest) {
      return {
        tone: 'warning' as Tone,
        title: `${latest} is available`,
        detail: running ? `This API is on ${running}` : 'A newer aetherixd release is ready to roll out',
      }
    }
    if (latest) {
      return {
        tone: 'success' as Tone,
        title: 'Up to date',
        detail: running ? `Running ${running}` : `Latest is ${latest}`,
      }
    }
    return {
      tone: 'neutral' as Tone,
      title: 'Cluster updates',
      detail: running ? `This API is on ${running}` : 'Check GitHub Releases for a newer aetherixd',
    }
  })()

  const loading = (upgrade.isLoading && machines.isLoading) || (checkQ.isLoading && !checkQ.data && !st.data)
  const errored = upgrade.error && machines.error

  return (
    <Page>
      <PageHeader
        title="Updates"
        hideTitle
        description="Roll aetherixd across the cluster. Nodes download the release and restart themselves."
      />

      <div className="space-y-4">
        <Card className="overflow-hidden">
          <CardContent className="space-y-5 p-5">
            <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
              <div className="min-w-0 space-y-1.5">
                <div className="flex items-center gap-2">
                  <Dot tone={headline.tone} pulse={headline.pulse} />
                  <h2 className="text-base font-semibold tracking-tight">{headline.title}</h2>
                </div>
                <p className="text-sm text-muted-foreground">{headline.detail}</p>
                {!!desired && desired !== latest && !!latest && (
                  <p className="text-xs text-muted-foreground">Checked latest is {latest}.</p>
                )}
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={check.isPending}
                  onClick={() => check.mutate(undefined)}
                >
                  <RefreshCw className={cn('size-3.5', check.isPending && 'animate-spin')} />
                  {check.isPending ? 'Checking…' : 'Check again'}
                </Button>
                {rolling ? (
                  <Button size="sm" variant="ghost" disabled={cancel.isPending} onClick={() => cancel.mutate(undefined)}>
                    Cancel target
                  </Button>
                ) : (
                  <Button size="sm" disabled={!canUpgrade || start.isPending} onClick={() => start.mutate(undefined)}>
                    <ArrowUpCircle className="size-3.5" />
                    {start.isPending
                      ? 'Starting…'
                      : selected.length
                        ? `Upgrade ${selectedBehind.length} selected`
                        : behind.length
                          ? `Upgrade ${behind.length} machine${behind.length === 1 ? '' : 's'}`
                          : 'Upgrade'}
                  </Button>
                )}
              </div>
            </div>

            {rolling && total > 0 && (
              <div className="space-y-1.5">
                <div className="flex justify-between text-[11px] text-muted-foreground">
                  <span>Rollout</span>
                  <span className="font-mono">{onTargetCount}/{total}</span>
                </div>
                <div className="h-1.5 overflow-hidden rounded bg-muted" role="progressbar" aria-valuenow={onTargetCount} aria-valuemin={0} aria-valuemax={total}>
                  <div
                    className={cn('h-full rounded transition-all', failedCount ? 'bg-warning' : 'bg-primary')}
                    style={{ width: `${total ? Math.round((onTargetCount / total) * 100) : 0}%` }}
                  />
                </div>
              </div>
            )}

            {(!!checkQ.data?.releaseUrl || !!checkQ.data?.releaseNotes) && (
              <div className="space-y-2 border-t pt-3">
                {!!checkQ.data?.releaseUrl && (
                  <a
                    href={checkQ.data.releaseUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-sm text-primary underline-offset-2 hover:underline"
                  >
                    Release notes <ExternalLink className="size-3.5" />
                  </a>
                )}
                {!!checkQ.data?.releaseNotes && (
                  <pre className="max-h-48 overflow-y-auto whitespace-pre-wrap break-words rounded-md border bg-muted/40 p-3 font-sans text-xs leading-relaxed text-muted-foreground">
                    {checkQ.data.releaseNotes}
                  </pre>
                )}
              </div>
            )}

            <div className="border-t pt-3">
              <button
                type="button"
                className="flex w-full items-center gap-2 text-left text-sm font-medium"
                aria-expanded={optionsOpen}
                onClick={() => setOptionsOpen((o) => !o)}
              >
                <ChevronDown className={cn('size-4 text-muted-foreground transition-transform', optionsOpen && 'rotate-180')} />
                Options
                <span className="text-xs font-normal text-muted-foreground">
                  channel {channel}
                  {target ? ` · target ${target}` : ''}
                  {mirror.trim() ? ' · custom mirror' : ''}
                </span>
              </button>
              {optionsOpen && (
                <div className="mt-3 grid gap-3 sm:grid-cols-3">
                  <Field label="Channel">
                    <Select value={channel} onChange={(e) => setChannel(e.target.value)}>
                      <option value="latest">latest</option>
                      <option value="stable">stable</option>
                    </Select>
                  </Field>
                  <Field label="Target version" hint="Filled from Check again; pin a tag to force it.">
                    <Input value={version} onChange={(e) => setVersion(e.target.value)} placeholder="v0.3.12" className="font-mono text-xs" />
                  </Field>
                  <Field label="Download mirror" hint="Optional. Blank uses GitHub Releases.">
                    <Input value={mirror} onChange={(e) => setMirror(e.target.value)} placeholder="https://…" />
                  </Field>
                </div>
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <div className="flex flex-wrap items-center gap-2 border-b px-4 py-3">
            <div className="min-w-0 flex-1">
              <div className="text-sm font-semibold tracking-tight">Machines</div>
              <p className="text-xs text-muted-foreground">
                {selected.length
                  ? `${selectedBehind.length} selected for upgrade`
                  : behind.length
                    ? `${behind.length} with an update available — leave selection empty to upgrade all of them`
                    : target
                      ? `Every machine is on ${target}`
                      : 'Versions from heartbeat'}
              </p>
            </div>
            {behind.length > 0 && (
              <div className="flex gap-1">
                <Button type="button" size="sm" variant="ghost" onClick={selectAllBehind}>Select available</Button>
                {selected.length > 0 && (
                  <Button type="button" size="sm" variant="ghost" onClick={clearSelection}>Clear</Button>
                )}
              </div>
            )}
          </div>
          <CardContent className="p-0">
            {loading ? <div className="p-4"><ListSkeleton rows={3} /></div>
              : errored ? <div className="p-4"><QueryError error={upgrade.error} what="upgrade status" /></div>
                : rows.length === 0 ? <p className="p-4 text-sm text-muted-foreground">No machines yet.</p>
                  : (
                    <ul className="divide-y">
                      {rows.map((m) => {
                        const state = rowState(m, target)
                        const ver = m.agentVersion && m.agentVersion !== '—' ? normVer(m.agentVersion) : '—'
                        const checked = selected.includes(m.machineId)
                        const phase = (m.upgradeStatus || '').toLowerCase()
                        const hint = phaseHint(phase, m.upgradeMessage)
                        return (
                          <li key={m.machineId}>
                            <label
                              className={cn(
                                'flex items-center gap-3 px-4 py-3 text-sm',
                                state.selectable ? 'cursor-pointer hover:bg-muted/40' : 'opacity-90',
                              )}
                            >
                              <Checkbox
                                checked={checked}
                                disabled={!state.selectable}
                                onCheckedChange={() => state.selectable && toggle(m.machineId)}
                                aria-label={`Select ${m.machineName}`}
                              />
                              <div className="min-w-0 flex-1">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span className="font-medium">{m.machineName}</span>
                                  {m.arch ? <span className="text-[11px] text-muted-foreground">{m.arch}</span> : null}
                                </div>
                                <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                                  <span className="font-mono">aetherixd {ver}</span>
                                  {target && ver !== target && ver !== '—' && (
                                    <span className="font-mono text-muted-foreground/80">→ {target}</span>
                                  )}
                                  {hint && !state.spinner ? <span className="truncate">· {hint}</span> : null}
                                </div>
                              </div>
                              <div className="shrink-0 text-right">
                                <Badge tone={state.tone}>
                                  {state.label === 'Current' ? (
                                    <CheckCircle2 className="size-3" />
                                  ) : state.spinner ? (
                                    <Loader2 className="size-3 animate-spin" aria-hidden />
                                  ) : (
                                    <Dot tone={state.tone} />
                                  )}
                                  {state.label}
                                </Badge>
                                {state.detail ? (
                                  <div className="mt-0.5 text-[11px] text-muted-foreground">{state.detail}</div>
                                ) : null}
                              </div>
                            </label>
                          </li>
                        )
                      })}
                    </ul>
                  )}
          </CardContent>
        </Card>

        <p className="text-xs text-muted-foreground">
          Prefer a cluster snapshot under Backups before a major upgrade. In local DinD (`AX_DEV`), binaries install then wait for a container restart.
        </p>
      </div>
    </Page>
  )
}
