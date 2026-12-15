import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  MachineSchema,
  MachineState,
  ProjectSchema,
  ReplicaSchema,
  ReplicaState,
  ServiceSchema,
  type Machine,
  type Project,
  type Replica,
  type Service,
} from '@/gen/aetherix/v1/types_pb'
import type { UsageOverview } from './extras'
import {
  buildAppUsage,
  clusterTotals,
  defaultSortDir,
  mockUsage,
  ratio,
  sortAppUsage,
  usageTotals,
  type AppUsage,
} from './monitor'

const project = (id: string, name: string): Project => create(ProjectSchema, { id, name })
const service = (id: string, name: string, projectId: string, replicas: number): Service =>
  create(ServiceSchema, { id, name, projectId, spec: { replicas } })
const replica = (id: string, serviceId: string, machineId: string, state: ReplicaState): Replica =>
  create(ReplicaSchema, { id, serviceId, machineId, state })

const projects = [project('prj_a', 'shop'), project('prj_b', 'blog')]
const services = [
  service('svc_web', 'web', 'prj_a', 2),
  service('svc_api', 'api', 'prj_b', 1),
  service('svc_idle', 'worker', 'prj_a', 0),
]
const replicas = [
  replica('r_web1', 'svc_web', 'm1', ReplicaState.RUNNING),
  replica('r_web2', 'svc_web', 'm2', ReplicaState.RUNNING),
  replica('r_api1', 'svc_api', 'm2', ReplicaState.RUNNING),
  replica('r_api2', 'svc_api', 'm1', ReplicaState.STOPPED),
]

const usage: UsageOverview = {
  replicas: [
    { replica_id: 'r_web1', service_id: 'svc_web', machine_id: 'm1', cpu_percent: 20, memory_bytes: 100, net_rx_bytes_per_sec: 10, net_tx_bytes_per_sec: 5, block_read_bytes_per_sec: 2, block_write_bytes_per_sec: 1, sampled_at: 1000 },
    { replica_id: 'r_web2', service_id: 'svc_web', machine_id: 'm2', cpu_percent: 30, memory_bytes: 200, net_rx_bytes_per_sec: 20, net_tx_bytes_per_sec: 10, block_read_bytes_per_sec: 4, block_write_bytes_per_sec: 2, sampled_at: 2000 },
    { replica_id: 'r_api1', service_id: 'svc_api', machine_id: 'm2', cpu_percent: 70, memory_bytes: 400, net_rx_bytes_per_sec: 30, net_tx_bytes_per_sec: 15, block_read_bytes_per_sec: 6, block_write_bytes_per_sec: 3, sampled_at: 3000 },
    // A stopped replica can still have an old sample; it must not be counted.
    { replica_id: 'r_api2', service_id: 'svc_api', machine_id: 'm1', cpu_percent: 999, memory_bytes: 999, net_rx_bytes_per_sec: 0, net_tx_bytes_per_sec: 0, block_read_bytes_per_sec: 0, block_write_bytes_per_sec: 0, sampled_at: 4000 },
  ],
}

const build = (opts: { projectId?: string; machineId?: string; query?: string } = {}) =>
  buildAppUsage({ services, replicas, projects, usage, ...opts })

const row = (rows: AppUsage[], name: string) => {
  const found = rows.find((r) => r.service.name === name)
  if (!found) throw new Error(`missing row ${name}`)
  return found
}

describe('buildAppUsage', () => {
  it('sums running replica usage and keeps zero-usage apps', () => {
    const rows = build()
    expect(rows).toHaveLength(3)

    const web = row(rows, 'web')
    expect(web.running).toBe(2)
    expect(web.desired).toBe(2)
    expect(web.cpuPercent).toBe(50)
    expect(web.memoryBytes).toBe(300)
    expect(web.netRxBytesPerSec).toBe(30)
    expect(web.netTxBytesPerSec).toBe(15)
    expect(web.machineIds).toEqual(['m1', 'm2'])
    expect(web.sampledAt).toBe(2000)

    const api = row(rows, 'api')
    expect(api.running).toBe(1)
    expect(api.desired).toBe(1)
    expect(api.cpuPercent).toBe(70)
    expect(api.memoryBytes).toBe(400)
    expect(api.machineIds).toEqual(['m2', 'm1'])

    const idle = row(rows, 'worker')
    expect(idle.running).toBe(0)
    expect(idle.desired).toBe(0)
    expect(idle.cpuPercent).toBe(0)
    expect(idle.sampledAt).toBeUndefined()
  })

  it('scopes usage, placement and desired count to a node', () => {
    const rows = build({ machineId: 'm1' })
    expect(rows.map((r) => r.service.name)).toEqual(['web', 'api'])
    const web = row(rows, 'web')
    expect(web.running).toBe(1)
    expect(web.desired).toBe(1)
    expect(web.cpuPercent).toBe(20)
    expect(web.machineIds).toEqual(['m1'])
    const api = row(rows, 'api')
    expect(api.running).toBe(0)
    expect(api.desired).toBe(1)
    expect(api.cpuPercent).toBe(0)
  })

  it('filters by project and free-text query', () => {
    expect(build({ projectId: 'prj_b' }).map((r) => r.service.name)).toEqual(['api'])
    expect(build({ query: 'WEB' }).map((r) => r.service.name)).toEqual(['web'])
    expect(build({ query: 'shop' }).map((r) => r.service.name)).toEqual(['web', 'worker'])
    expect(build({ query: 'nothing' })).toEqual([])
  })
})

describe('sortAppUsage', () => {
  it('sorts metrics both ways with name tiebreak', () => {
    const rows = build()
    expect(sortAppUsage(rows, 'cpu', 'desc').map((r) => r.service.name)).toEqual(['api', 'web', 'worker'])
    expect(sortAppUsage(rows, 'cpu', 'asc').map((r) => r.service.name)).toEqual(['worker', 'web', 'api'])
    expect(sortAppUsage(rows, 'memory', 'desc').map((r) => r.service.name)).toEqual(['api', 'web', 'worker'])
    expect(sortAppUsage(rows, 'network', 'desc').map((r) => r.service.name)).toEqual(['api', 'web', 'worker'])
  })

  it('sorts names and projects alphabetically', () => {
    const rows = build()
    expect(sortAppUsage(rows, 'name', 'asc').map((r) => r.service.name)).toEqual(['api', 'web', 'worker'])
    expect(sortAppUsage(rows, 'name', 'desc').map((r) => r.service.name)).toEqual(['worker', 'web', 'api'])
    expect(defaultSortDir('name')).toBe('asc')
    expect(defaultSortDir('project')).toBe('asc')
    expect(defaultSortDir('cpu')).toBe('desc')
  })

  it('does not mutate the input', () => {
    const rows = build()
    const before = rows.map((r) => r.service.name)
    sortAppUsage(rows, 'name', 'asc')
    expect(rows.map((r) => r.service.name)).toEqual(before)
  })
})

describe('clusterTotals', () => {
  const machine = (id: string, state: MachineState, cpuUsed: number, memUsed: bigint): Machine =>
    create(MachineSchema, {
      id,
      name: id,
      state,
      capacity: { cpuMillis: 4000n, memoryBytes: 16n * 1024n ** 3n, diskBytes: 100n * 1024n ** 3n },
      used: { cpuMillis: BigInt(cpuUsed), memoryBytes: memUsed, diskBytes: 0n },
    })

  it('sums online machines only and computes percentages', () => {
    const totals = clusterTotals([
      machine('a', MachineState.UP, 1000, 4n * 1024n ** 3n),
      machine('b', MachineState.SUSPECT, 500, 2n * 1024n ** 3n),
      machine('c', MachineState.DOWN, 9999, 99n * 1024n ** 3n),
    ])
    expect(totals.online).toBe(2)
    expect(totals.total).toBe(3)
    expect(totals.cpuTotal).toBe(8000)
    expect(totals.cpuUsed).toBe(1500)
    expect(totals.cpuPct).toBeCloseTo(18.75)
    expect(totals.memoryPct).toBeCloseTo(18.75)
    expect(ratio(1, 0)).toBe(0)
    expect(ratio(200, 100)).toBe(100)
  })
})

describe('usageTotals and mockUsage', () => {
  it('totals the visible rows', () => {
    const totals = usageTotals(build())
    expect(totals.cpuMillis).toBe(1200)
    expect(totals.memoryBytes).toBe(700)
    expect(totals.replicas).toBe(3)
  })

  it('generates stable mock usage per replica', () => {
    const a = mockUsage(replicas)
    const b = mockUsage(replicas)
    expect(a.replicas).toHaveLength(replicas.length)
    expect(a.replicas.map((r) => [r.replica_id, r.cpu_percent, r.memory_bytes])).toEqual(
      b.replicas.map((r) => [r.replica_id, r.cpu_percent, r.memory_bytes]),
    )
    for (const r of a.replicas) {
      expect(r.cpu_percent).toBeGreaterThan(0)
      expect(r.memory_bytes).toBeGreaterThan(0)
    }
  })
})

describe('sleeping apps', () => {
  it('are not counted as down or running', () => {
    const sleepingSvc = create(ServiceSchema, {
      id: 'svc_sleep', name: 'sleeper', projectId: 'prj_a',
      spec: { replicas: 2, sleep: { enabled: true } },
      sleep: { sleeping: true },
    })
    const rows = buildAppUsage({
      services: [sleepingSvc],
      replicas: [replica('r_sleep', 'svc_sleep', 'm1', ReplicaState.RUNNING)],
      projects,
      usage: { replicas: [{ replica_id: 'r_sleep', service_id: 'svc_sleep', machine_id: 'm1', cpu_percent: 50, memory_bytes: 999, net_rx_bytes_per_sec: 0, net_tx_bytes_per_sec: 0, block_read_bytes_per_sec: 0, block_write_bytes_per_sec: 0, sampled_at: 5000 }] },
    })
    expect(rows).toHaveLength(1)
    expect(rows[0].sleeping).toBe(true)
    expect(rows[0].desired).toBe(0)
    expect(rows[0].running).toBe(0)
    expect(rows[0].cpuPercent).toBe(0)
    expect(rows[0].memoryBytes).toBe(0)
    expect(rows[0].machineIds).toEqual([])
  })
})
