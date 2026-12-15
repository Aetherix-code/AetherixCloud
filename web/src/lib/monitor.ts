import {
  MachineState,
  ReplicaState,
  type Machine,
  type Project,
  type Replica,
  type Service,
} from '@/gen/aetherix/v1/types_pb'
import type { ReplicaUsage, UsageOverview } from './extras'

export type MonitorSortKey = 'name' | 'project' | 'replicas' | 'cpu' | 'memory' | 'network' | 'disk'
export type SortDir = 'asc' | 'desc'

/** One row of the monitor table: a service with usage summed over its visible replicas. */
export type AppUsage = {
  service: Service
  project?: Project
  replicas: Replica[]
  running: number
  /** Effective replicas: 0 while the service is sleeping. */
  desired: number
  sleeping: boolean
  cpuPercent: number
  memoryBytes: number
  netRxBytesPerSec: number
  netTxBytesPerSec: number
  blockReadBytesPerSec: number
  blockWriteBytesPerSec: number
  machineIds: string[]
  sampledAt?: number
}

export function buildAppUsage(input: {
  services: readonly Service[]
  replicas: readonly Replica[]
  projects: readonly Project[]
  usage?: UsageOverview | null
  projectId?: string
  machineId?: string
  query?: string
}): AppUsage[] {
  const projectById = new Map(input.projects.map((p) => [p.id, p]))
  const replicasByService = new Map<string, Replica[]>()
  for (const r of input.replicas) {
    const list = replicasByService.get(r.serviceId)
    if (list) list.push(r)
    else replicasByService.set(r.serviceId, [r])
  }
  const usageByReplica = new Map<string, ReplicaUsage>((input.usage?.replicas ?? []).map((u) => [u.replica_id, u]))
  const q = (input.query ?? '').trim().toLowerCase()

  const rows: AppUsage[] = []
  for (const service of input.services) {
    if (input.projectId && service.projectId !== input.projectId) continue
    const project = projectById.get(service.projectId)
    if (q && !`${service.name} ${project?.name ?? ''}`.toLowerCase().includes(q)) continue

    const all = replicasByService.get(service.id) ?? []
    const visible = input.machineId ? all.filter((r) => r.machineId === input.machineId) : all
    if (input.machineId && !visible.length) continue

    const sleeping = !!service.sleep?.sleeping
    let running = 0
    let cpuPercent = 0
    let memoryBytes = 0
    let netRxBytesPerSec = 0
    let netTxBytesPerSec = 0
    let blockReadBytesPerSec = 0
    let blockWriteBytesPerSec = 0
    let sampledAt = 0
    const machineIds: string[] = []
    for (const replica of visible) {
      if (!sleeping && replica.machineId && !machineIds.includes(replica.machineId)) machineIds.push(replica.machineId)
      if (sleeping || replica.state !== ReplicaState.RUNNING) continue
      running++
      const u = usageByReplica.get(replica.id)
      if (!u) continue
      cpuPercent += u.cpu_percent
      memoryBytes += u.memory_bytes
      netRxBytesPerSec += u.net_rx_bytes_per_sec
      netTxBytesPerSec += u.net_tx_bytes_per_sec
      blockReadBytesPerSec += u.block_read_bytes_per_sec
      blockWriteBytesPerSec += u.block_write_bytes_per_sec
      if (u.sampled_at > sampledAt) sampledAt = u.sampled_at
    }

    // With a node filter, "desired" means the replicas placed on that node;
    // otherwise it is the service's cluster-wide replica count.
    const desired = sleeping ? 0 : (input.machineId ? visible.length : Number(service.spec?.replicas ?? all.length))
    rows.push({
      service,
      project,
      replicas: visible,
      running,
      desired,
      sleeping,
      cpuPercent,
      memoryBytes,
      netRxBytesPerSec,
      netTxBytesPerSec,
      blockReadBytesPerSec,
      blockWriteBytesPerSec,
      machineIds,
      sampledAt: sampledAt || undefined,
    })
  }
  return rows
}

export function defaultSortDir(key: MonitorSortKey): SortDir {
  return key === 'name' || key === 'project' ? 'asc' : 'desc'
}

export function sortAppUsage(rows: readonly AppUsage[], key: MonitorSortKey, dir: SortDir): AppUsage[] {
  const cmp = (a: AppUsage, b: AppUsage): number => {
    switch (key) {
      case 'name':
        return a.service.name.localeCompare(b.service.name)
      case 'project':
        return (a.project?.name ?? '').localeCompare(b.project?.name ?? '')
      case 'replicas':
        return a.running - b.running
      case 'cpu':
        return a.cpuPercent - b.cpuPercent
      case 'memory':
        return a.memoryBytes - b.memoryBytes
      case 'network':
        return a.netRxBytesPerSec + a.netTxBytesPerSec - (b.netRxBytesPerSec + b.netTxBytesPerSec)
      case 'disk':
        return a.blockReadBytesPerSec + a.blockWriteBytesPerSec - (b.blockReadBytesPerSec + b.blockWriteBytesPerSec)
    }
  }
  return [...rows].sort((a, b) => {
    const d = cmp(a, b)
    if (d !== 0) return dir === 'asc' ? d : -d
    return a.service.name.localeCompare(b.service.name)
  })
}

export type ClusterTotals = {
  online: number
  total: number
  cpuUsed: number
  cpuTotal: number
  memoryUsed: number
  memoryTotal: number
  diskUsed: number
  diskTotal: number
  cpuPct: number
  memoryPct: number
  diskPct: number
}

/** Capacity/usage across online (non-down) machines. */
export function clusterTotals(machines: readonly Machine[]): ClusterTotals {
  const out: ClusterTotals = {
    online: 0,
    total: machines.length,
    cpuUsed: 0,
    cpuTotal: 0,
    memoryUsed: 0,
    memoryTotal: 0,
    diskUsed: 0,
    diskTotal: 0,
    cpuPct: 0,
    memoryPct: 0,
    diskPct: 0,
  }
  for (const m of machines) {
    if (m.state === MachineState.DOWN) continue
    out.online++
    out.cpuUsed += Number(m.used?.cpuMillis ?? 0)
    out.cpuTotal += Number(m.capacity?.cpuMillis ?? 0)
    out.memoryUsed += Number(m.used?.memoryBytes ?? 0)
    out.memoryTotal += Number(m.capacity?.memoryBytes ?? 0)
    out.diskUsed += Number(m.used?.diskBytes ?? 0)
    out.diskTotal += Number(m.capacity?.diskBytes ?? 0)
  }
  out.cpuPct = ratio(out.cpuUsed, out.cpuTotal)
  out.memoryPct = ratio(out.memoryUsed, out.memoryTotal)
  out.diskPct = ratio(out.diskUsed, out.diskTotal)
  return out
}

export function ratio(used: number, total: number): number {
  return total > 0 ? Math.min(100, (used / total) * 100) : 0
}

export function usageTotals(rows: readonly AppUsage[]): {
  cpuMillis: number
  memoryBytes: number
  networkBytesPerSec: number
  diskBytesPerSec: number
  replicas: number
} {
  let cpuMillis = 0
  let memoryBytes = 0
  let networkBytesPerSec = 0
  let diskBytesPerSec = 0
  let replicas = 0
  for (const row of rows) {
    cpuMillis += row.cpuPercent * 10
    memoryBytes += row.memoryBytes
    networkBytesPerSec += row.netRxBytesPerSec + row.netTxBytesPerSec
    diskBytesPerSec += row.blockReadBytesPerSec + row.blockWriteBytesPerSec
    replicas += row.running
  }
  return { cpuMillis, memoryBytes, networkBytesPerSec, diskBytesPerSec, replicas }
}

function hash32(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

/**
 * Deterministic stand-in usage for `VITE_MOCK=1`, where no metrics collector
 * runs. Values are stable per replica so sorting demos behave consistently.
 */
export function mockUsage(replicas: readonly Replica[]): UsageOverview {
  const sampledAt = Date.now()
  return {
    sampled_at: sampledAt,
    replicas: replicas.map((r) => {
      const h = hash32(r.id)
      return {
        replica_id: r.id,
        service_id: r.serviceId,
        machine_id: r.machineId,
        cpu_percent: Math.round((4 + (h % 460) / 10) * 10) / 10,
        memory_bytes: (48 + ((h >>> 6) % 420)) * 1024 * 1024,
        net_rx_bytes_per_sec: (16 + ((h >>> 11) % 900)) * 1024,
        net_tx_bytes_per_sec: (8 + ((h >>> 16) % 420)) * 1024,
        block_read_bytes_per_sec: ((h >>> 19) % 180) * 1024,
        block_write_bytes_per_sec: ((h >>> 23) % 260) * 1024,
        sampled_at: sampledAt,
      } satisfies ReplicaUsage
    }),
  }
}
