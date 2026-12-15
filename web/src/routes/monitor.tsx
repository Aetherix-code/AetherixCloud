import { useMemo, useState, type ComponentType, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Boxes,
  Cpu,
  Gauge,
  HardDrive,
  MemoryStick,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'
import { Page, PageHeader } from '@/components/layout'
import { Badge, type Tone } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input, Label, Select } from '@/components/ui/input'
import { Empty, ListSkeleton, QueryError } from '@/components/ui/states'
import { DaemonUsageCard } from '@/features/daemon-usage'
import { MachineState, ReplicaState, type Machine, type Project, type Replica, type Service } from '@/gen/aetherix/v1/types_pb'
import { api, isMock } from '@/lib/api'
import { fetchUsageOverview } from '@/lib/extras'
import { useMachines, useProjects, useServices } from '@/lib/queries'
import {
  buildAppUsage,
  clusterTotals,
  defaultSortDir,
  mockUsage,
  ratio,
  sortAppUsage,
  usageTotals,
  type AppUsage,
  type MonitorSortKey,
  type SortDir,
} from '@/lib/monitor'
import { Dot } from '@/lib/status'
import { cn, formatBytes, formatCpu, shortId, timeAgo } from '@/lib/utils'

type GaugeTone = 'ok' | 'warn' | 'bad' | 'muted'

/** Stable empty fallbacks: `?? []` in a render body defeats useMemo deps. */
const NO_MACHINES: readonly Machine[] = []
const NO_REPLICAS: readonly Replica[] = []
const NO_SERVICES: readonly Service[] = []
const NO_PROJECTS: readonly Project[] = []

const gaugeStroke: Record<GaugeTone, string> = {
  ok: 'stroke-success',
  warn: 'stroke-warning',
  bad: 'stroke-destructive',
  muted: 'stroke-muted-foreground/50',
}

const barFill: Record<GaugeTone, string> = {
  ok: 'bg-success',
  warn: 'bg-warning',
  bad: 'bg-destructive',
  muted: 'bg-muted-foreground/50',
}

const loadTone = (pct: number): GaugeTone => (pct >= 90 ? 'bad' : pct >= 75 ? 'warn' : 'ok')

function GaugeRing({ value, tone, size = 54, children }: { value: number; tone: GaugeTone; size?: number; children?: ReactNode }) {
  const stroke = 4
  const r = (size - stroke * 2) / 2
  const c = 2 * Math.PI * r
  const clamped = Math.max(0, Math.min(100, value))
  return (
    <div className="relative shrink-0" style={{ width: size, height: size }} aria-hidden>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="-rotate-90">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={stroke} className="stroke-muted" />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          strokeWidth={stroke}
          strokeLinecap="round"
          className={cn(gaugeStroke[tone], 'transition-[stroke-dashoffset] duration-700 ease-out')}
          style={{ strokeDasharray: c, strokeDashoffset: c * (1 - clamped / 100) }}
        />
      </svg>
      <span className="absolute inset-0 grid place-items-center text-[11px] font-bold tabular-nums">
        {children ?? `${Math.round(clamped)}%`}
      </span>
    </div>
  )
}

function HeroTile({ icon: Icon, label, value, hint, pct, tone, children }: {
  icon: ComponentType<{ className?: string }>
  label: string
  value: string
  hint: string
  pct: number
  tone: GaugeTone
  children?: ReactNode
}) {
  return (
    <div className="ax-glass ax-row flex items-center gap-3.5 p-4" title={hint}>
      <GaugeRing value={pct} tone={tone}>{children}</GaugeRing>
      <div className="min-w-0">
        <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-[0.05em] text-muted-foreground">
          <Icon className="size-3.5" />
          {label}
        </div>
        <div className="mt-0.5 text-[24px] font-bold leading-none tracking-tight tabular-nums">{value}</div>
        <div className="mt-1 truncate text-xs text-muted-foreground">{hint}</div>
      </div>
    </div>
  )
}

function UsageCell({ value, hint, pct, tone = 'ok' }: { value: string; hint?: string; pct?: number; tone?: GaugeTone }) {
  return (
    <div className="flex flex-col items-end gap-1">
      <div className="text-[13px] font-medium leading-none tabular-nums">{value}</div>
      {hint && <div className="text-[10px] leading-none tabular-nums text-muted-foreground">{hint}</div>}
      {pct !== undefined && (
        <div className="h-1 w-14 overflow-hidden rounded-full bg-muted" aria-hidden>
          <div className={cn('h-full rounded-full transition-[width] duration-500', barFill[tone])} style={{ width: `${Math.max(0, Math.min(100, pct))}%` }} />
        </div>
      )}
    </div>
  )
}

function SortHeader({ column, label, sortKey, dir, onSort, align = 'left' }: {
  column: MonitorSortKey
  label: string
  sortKey: MonitorSortKey
  dir: SortDir
  onSort: (key: MonitorSortKey) => void
  align?: 'left' | 'right'
}) {
  const active = sortKey === column
  return (
    <th
      scope="col"
      aria-sort={active ? (dir === 'asc' ? 'ascending' : 'descending') : 'none'}
      className={cn('whitespace-nowrap px-3 py-2 font-semibold', align === 'right' && 'text-right')}
    >
      <button
        type="button"
        onClick={() => onSort(column)}
        className={cn(
          'group -mx-1 inline-flex items-center gap-1 rounded px-1 py-0.5 transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
          active ? 'text-foreground' : 'text-muted-foreground',
          align === 'right' && 'flex-row-reverse',
        )}
      >
        {label}
        {active ? (
          dir === 'asc' ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />
        ) : (
          <ArrowUpDown className="size-3 opacity-0 transition-opacity group-hover:opacity-50" />
        )}
      </button>
    </th>
  )
}

const nodeTone = (m?: Machine): Tone => (m?.state === MachineState.DOWN ? 'danger' : m?.state === MachineState.SUSPECT ? 'warning' : 'neutral')

function AppRow({ row, machineById }: { row: AppUsage; machineById: Map<string, Machine> }) {
  const name = row.service.name
  const sleeping = row.sleeping
  const down = !sleeping && row.desired > 0 && row.running === 0
  const degraded = !sleeping && !down && row.desired > 0 && row.running < row.desired
  const cpuMillis = Math.round(row.cpuPercent * 10)
  // Limits are per replica; compare the summed usage with the summed limit of
  // the replicas that are actually running.
  const limitReplicas = Math.max(row.running, 1)
  const cpuLimit = Number(row.service.spec?.resources?.cpuMillis ?? 0) * limitReplicas
  const memLimit = Number(row.service.spec?.resources?.memoryBytes ?? 0) * limitReplicas
  const nodes = row.machineIds.map((id) => ({ id, name: machineById.get(id)?.name ?? shortId(id), machine: machineById.get(id) }))
  const shown = nodes.slice(0, 2)
  const overflow = nodes.length - shown.length
  const hasCpu = row.cpuPercent > 0
  const hasMemory = row.memoryBytes > 0
  const cpuPctOfLimit = hasCpu && cpuLimit > 0 ? ratio(cpuMillis, cpuLimit) : undefined
  const memPctOfLimit = hasMemory && memLimit > 0 ? ratio(row.memoryBytes, memLimit) : undefined
  const net = row.netRxBytesPerSec + row.netTxBytesPerSec
  const disk = row.blockReadBytesPerSec + row.blockWriteBytesPerSec

  return (
    <tr className="transition-colors hover:bg-muted/30">
      <td className="px-3 py-2.5">
        <div className="flex items-center gap-2">
          <Link
            to="/projects/$projectId"
            params={{ projectId: row.service.projectId }}
            search={{ service: row.service.id }}
            className="truncate font-semibold tracking-tight underline-offset-2 hover:text-primary hover:underline"
          >
            {name}
          </Link>
          {sleeping ? <Badge tone="info">sleeping</Badge> : down ? <Badge tone="danger">down</Badge> : degraded ? <Badge tone="warning">degraded</Badge> : null}
        </div>
        <div className="mt-0.5 text-[11px] text-muted-foreground">{row.sampledAt ? `sampled ${timeAgo(new Date(row.sampledAt))}` : 'no live sample'}</div>
      </td>
      <td className="px-3 py-2.5">
        {row.project ? (
          <Link
            to="/projects/$projectId"
            params={{ projectId: row.project.id }}
            search={{}}
            className="text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
          >
            {row.project.name}
          </Link>
        ) : (
          <span className="text-muted-foreground">—</span>
        )}
      </td>
      <td className="px-3 py-2.5">
        {shown.length ? (
          <span className="flex flex-wrap items-center gap-1" title={nodes.map((n) => n.name).join(', ')}>
            {shown.map((n) => <Badge key={n.id} tone={nodeTone(n.machine)}>{n.name}</Badge>)}
            {overflow > 0 && <span className="text-[11px] text-muted-foreground">+{overflow}</span>}
          </span>
        ) : (
          <span className="text-muted-foreground">—</span>
        )}
      </td>
      <td className="px-3 py-2.5 text-right text-[13px] tabular-nums">
        <span className={cn(down && 'text-destructive', degraded && 'text-warning')}>{row.running}</span>
        <span className="text-muted-foreground">/{row.desired}</span>
      </td>
      <td className="px-3 py-2.5">
        <UsageCell
          value={hasCpu ? formatCpu(cpuMillis) : '—'}
          hint={hasCpu ? (cpuLimit > 0 ? `of ${formatCpu(cpuLimit)}` : `${Math.round(row.cpuPercent)}% of a core`) : undefined}
          pct={cpuPctOfLimit}
          tone={cpuPctOfLimit !== undefined ? loadTone(cpuPctOfLimit) : 'ok'}
        />
      </td>
      <td className="px-3 py-2.5">
        <UsageCell
          value={hasMemory ? formatBytes(row.memoryBytes) : '—'}
          hint={hasMemory && memLimit > 0 ? `of ${formatBytes(memLimit)}` : undefined}
          pct={memPctOfLimit}
          tone={memPctOfLimit !== undefined ? loadTone(memPctOfLimit) : 'ok'}
        />
      </td>
      <td className="px-3 py-2.5">
        <UsageCell
          value={net > 0 ? `↓ ${formatBytes(row.netRxBytesPerSec)}/s` : '—'}
          hint={net > 0 ? `↑ ${formatBytes(row.netTxBytesPerSec)}/s` : undefined}
        />
      </td>
      <td className="px-3 py-2.5">
        <UsageCell
          value={disk > 0 ? `R ${formatBytes(row.blockReadBytesPerSec)}/s` : '—'}
          hint={disk > 0 ? `W ${formatBytes(row.blockWriteBytesPerSec)}/s` : undefined}
        />
      </td>
    </tr>
  )
}

export function MonitorPage() {
  const services = useServices()
  const projects = useProjects()
  const machines = useMachines()
  const replicas = useQuery({
    queryKey: ['replicas', 'all'],
    queryFn: async () => (await api.services.listReplicas({})).replicas,
    refetchInterval: 10_000,
  })
  const usage = useQuery({
    queryKey: ['metrics', 'overview'],
    queryFn: fetchUsageOverview,
    refetchInterval: 10_000,
    enabled: !isMock,
  })

  const [projectFilter, setProjectFilter] = useState('')
  const [nodeFilter, setNodeFilter] = useState('')
  const [search, setSearch] = useState('')
  const [sort, setSort] = useState<{ key: MonitorSortKey; dir: SortDir }>({ key: 'cpu', dir: 'desc' })

  const machinesList = machines.data ?? NO_MACHINES
  const replicasList = replicas.data ?? NO_REPLICAS
  const servicesList = services.data ?? NO_SERVICES
  const projectsList = projects.data ?? NO_PROJECTS
  const machineById = useMemo(() => new Map(machinesList.map((m) => [m.id, m])), [machinesList])
  const totals = useMemo(() => clusterTotals(machinesList), [machinesList])
  const effectiveUsage = useMemo(() => (isMock ? mockUsage(replicasList) : usage.data), [usage.data, replicasList])

  const rows = useMemo(() => {
    const built = buildAppUsage({
      services: servicesList,
      replicas: replicasList,
      projects: projectsList,
      usage: effectiveUsage,
      projectId: projectFilter || undefined,
      machineId: nodeFilter || undefined,
      query: search,
    })
    return sortAppUsage(built, sort.key, sort.dir)
  }, [servicesList, replicasList, projectsList, effectiveUsage, projectFilter, nodeFilter, search, sort])
  const sums = useMemo(() => usageTotals(rows), [rows])
  const visibleNodes = useMemo(() => new Set(rows.flatMap((r) => r.machineIds)).size, [rows])
  const daemonMachines = useMemo(() => machinesList.filter((m) => !nodeFilter || m.id === nodeFilter), [machinesList, nodeFilter])

  const sleepingIds = new Set(servicesList.filter((s) => s.sleep?.sleeping).map((s) => s.id))
  const runningCount = replicasList.filter((r) => r.state === ReplicaState.RUNNING && !sleepingIds.has(r.serviceId)).length
  const desiredCount = servicesList.reduce((n, s) => n + (s.sleep?.sleeping ? 0 : Number(s.spec?.replicas ?? 0)), 0)
  const workloadPct = desiredCount > 0 ? Math.min(100, (runningCount / desiredCount) * 100) : 100
  const workloadTone: GaugeTone = desiredCount > 0 && runningCount === 0 ? 'bad' : runningCount < desiredCount ? 'warn' : 'ok'
  const live = isMock || !!usage.data?.replicas.length
  const filtersActive = !!projectFilter || !!nodeFilter || !!search.trim()
  const updatedAt = Math.max(usage.dataUpdatedAt, replicas.dataUpdatedAt)

  const onSort = (key: MonitorSortKey) =>
    setSort((s) => (s.key === key ? { key, dir: s.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: defaultSortDir(key) }))
  const clearFilters = () => {
    setProjectFilter('')
    setNodeFilter('')
    setSearch('')
  }
  const refresh = () => {
    void usage.refetch()
    void replicas.refetch()
    void machines.refetch()
  }

  const loading = services.isLoading || projects.isLoading || replicas.isLoading || machines.isLoading
  const error = services.error ?? projects.error ?? replicas.error ?? machines.error

  if (loading) {
    return (
      <Page wide>
        <PageHeader title="Monitor" description="Live CPU, memory and I/O for every app, across all nodes." />
        <ListSkeleton rows={8} />
      </Page>
    )
  }
  if (error) {
    return (
      <Page wide>
        <PageHeader title="Monitor" />
        <QueryError error={error} what="monitor data" />
      </Page>
    )
  }

  return (
    <Page wide>
      <PageHeader
        title="Monitor"
        description="Live CPU, memory, network and disk I/O for every app, sampled every 10 seconds."
        actions={
          <>
            <Badge tone={live ? 'success' : 'neutral'}>
              <Dot tone={live ? 'success' : 'neutral'} pulse={live} />
              {live ? 'live' : 'waiting for samples'}
            </Badge>
            <Button variant="outline" size="sm" onClick={refresh} disabled={usage.isFetching || replicas.isFetching}>
              <RefreshCw className={cn('size-4', (usage.isFetching || replicas.isFetching) && 'animate-spin')} />
              Refresh
            </Button>
          </>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4" aria-label="Cluster resources">
        <HeroTile
          icon={Cpu}
          label="Cluster CPU"
          value={totals.cpuTotal > 0 ? `${Math.round(totals.cpuPct)}%` : '—'}
          hint={totals.cpuTotal > 0 ? `${formatCpu(totals.cpuUsed)} of ${formatCpu(totals.cpuTotal)}` : 'no capacity reports'}
          pct={totals.cpuPct}
          tone={totals.cpuTotal > 0 ? loadTone(totals.cpuPct) : 'muted'}
        />
        <HeroTile
          icon={MemoryStick}
          label="Memory"
          value={totals.memoryTotal > 0 ? `${Math.round(totals.memoryPct)}%` : '—'}
          hint={totals.memoryTotal > 0 ? `${formatBytes(totals.memoryUsed)} of ${formatBytes(totals.memoryTotal)}` : 'no capacity reports'}
          pct={totals.memoryPct}
          tone={totals.memoryTotal > 0 ? loadTone(totals.memoryPct) : 'muted'}
        />
        <HeroTile
          icon={HardDrive}
          label="Disk"
          value={totals.diskTotal > 0 ? `${Math.round(totals.diskPct)}%` : '—'}
          hint={totals.diskTotal > 0 ? `${formatBytes(totals.diskUsed)} of ${formatBytes(totals.diskTotal)}` : 'no capacity reports'}
          pct={totals.diskPct}
          tone={totals.diskTotal > 0 ? loadTone(totals.diskPct) : 'muted'}
        />
        <HeroTile
          icon={Boxes}
          label="Workloads"
          value={`${runningCount}/${desiredCount}`}
          hint={`${servicesList.length} apps · ${totals.online}/${totals.total} nodes online`}
          pct={workloadPct}
          tone={workloadTone}
        />
      </div>

      <Card className="mt-3">
        <div className="flex flex-wrap items-end gap-3 p-3">
          <div className="min-w-40 flex-1 space-y-1 sm:max-w-52">
            <Label htmlFor="monitor-project">Project</Label>
            <Select id="monitor-project" aria-label="Filter by project" value={projectFilter} onChange={(e) => setProjectFilter(e.target.value)}>
              <option value="">All projects</option>
              {projectsList.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </div>
          <div className="min-w-40 flex-1 space-y-1 sm:max-w-52">
            <Label htmlFor="monitor-node">Node</Label>
            <Select id="monitor-node" aria-label="Filter by node" value={nodeFilter} onChange={(e) => setNodeFilter(e.target.value)}>
              <option value="">All nodes</option>
              {machinesList.map((m) => (
                <option key={m.id} value={m.id}>{m.name}{m.state === MachineState.DOWN ? ' (down)' : ''}</option>
              ))}
            </Select>
          </div>
          <div className="min-w-48 flex-[2] space-y-1">
            <Label htmlFor="monitor-search">Search</Label>
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                id="monitor-search"
                aria-label="Search apps"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter apps…"
                className="pl-8"
              />
            </div>
          </div>
          {filtersActive && (
            <Button type="button" variant="ghost" size="sm" onClick={clearFilters}>
              <X className="size-4" />
              Clear
            </Button>
          )}
          <div className="ml-auto hidden items-center gap-1.5 text-xs text-muted-foreground sm:flex">
            <Gauge className="size-3.5" />
            {rows.length} of {servicesList.length} apps
          </div>
        </div>
      </Card>

      <Card className="mt-3 overflow-hidden">
        {rows.length ? (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[880px] border-collapse text-sm">
              <caption className="sr-only">App resource usage</caption>
              <thead>
                <tr className="border-b border-border/60 bg-muted/25 text-[11px] uppercase tracking-[0.04em] text-muted-foreground">
                  <SortHeader column="name" label="Application" sortKey={sort.key} dir={sort.dir} onSort={onSort} />
                  <SortHeader column="project" label="Project" sortKey={sort.key} dir={sort.dir} onSort={onSort} />
                  <th scope="col" className="whitespace-nowrap px-3 py-2 text-left font-semibold">Nodes</th>
                  <SortHeader column="replicas" label="Replicas" sortKey={sort.key} dir={sort.dir} onSort={onSort} align="right" />
                  <SortHeader column="cpu" label="CPU" sortKey={sort.key} dir={sort.dir} onSort={onSort} align="right" />
                  <SortHeader column="memory" label="Memory" sortKey={sort.key} dir={sort.dir} onSort={onSort} align="right" />
                  <SortHeader column="network" label="Network" sortKey={sort.key} dir={sort.dir} onSort={onSort} align="right" />
                  <SortHeader column="disk" label="Disk I/O" sortKey={sort.key} dir={sort.dir} onSort={onSort} align="right" />
                </tr>
              </thead>
              <tbody className="divide-y divide-border/50">
                {rows.map((row) => <AppRow key={row.service.id} row={row} machineById={machineById} />)}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty title={servicesList.length ? 'No apps match these filters' : 'No apps yet'} icon={<Gauge className="size-8" />}>
            {servicesList.length
              ? <div className="mt-2"><Button size="sm" variant="outline" onClick={clearFilters}>Clear filters</Button></div>
              : 'Create a project and deploy a service to see its resource usage here.'}
          </Empty>
        )}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 px-4 py-2.5 text-xs text-muted-foreground">
          <span>
            {rows.length} apps · {sums.replicas} running replicas · {visibleNodes} nodes
            {updatedAt > 0 && <> · updated {timeAgo(new Date(updatedAt))}</>}
          </span>
          <span className="tabular-nums">
            {formatCpu(sums.cpuMillis)} CPU · {formatBytes(sums.memoryBytes)} memory · {formatBytes(sums.networkBytesPerSec)}/s network
          </span>
        </div>
      </Card>

      <DaemonUsageCard machines={daemonMachines} />

      {!isMock && !usage.isLoading && !usage.data?.replicas.length && (
        <div className="mt-3 rounded-xl border border-dashed px-4 py-3 text-sm text-muted-foreground">
          Live samples are not available from this node yet. Placement and replica counts are shown; usage fills in once replicas report.
        </div>
      )}
    </Page>
  )
}
