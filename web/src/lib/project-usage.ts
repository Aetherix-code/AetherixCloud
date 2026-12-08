import type { Project, Replica, Service } from '@/gen/aetherix/v1/types_pb'
import type { ProjectUsage } from './extras'
import { buildAppUsage, mockUsage } from './monitor'

export type SparkPaths = { line: string; area: string }

/**
 * Builds the line and area paths for a mini sparkline in a 100×24 viewBox.
 * A flat series is drawn mid-height (or at the baseline when all values are 0).
 */
export function sparkPaths(values: readonly number[], width = 100, height = 24, pad = 2): SparkPaths | null {
  if (!values.length) return null
  const p = Math.min(pad, height / 2)
  if (values.length === 1) {
    const y = height - p
    const line = `M0,${y} L${width},${y}`
    return { line, area: `${line} L${width},${height} L0,${height} Z` }
  }
  const max = Math.max(...values)
  const min = Math.min(...values)
  const span = max - min
  const flat = span === 0
  const pts = values.map((v, i) => {
    const x = (i / (values.length - 1)) * width
    const y = flat ? (max === 0 ? height - p : height / 2) : height - p - ((v - min) / span) * (height - p * 2)
    return [Number(x.toFixed(1)), Number(y.toFixed(1))] as const
  })
  const line = 'M' + pts.map(([x, y]) => `${x},${y}`).join(' L')
  return { line, area: `${line} L${width},${height} L0,${height} Z` }
}

/** Splits "1.6 vCPU" / "300m" into value and unit for tighter typography. */
export function splitValueUnit(text: string): [string, string] {
  const i = text.indexOf(' ')
  return i < 0 ? [text, ''] : [text.slice(0, i), text.slice(i + 1)]
}

function hash32(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

function mockHistory(current: number, seed: string, n: number): number[] {
  if (current <= 0) return new Array<number>(n).fill(0)
  let h = hash32(seed)
  const out = Array.from({ length: n }, (_, i) => {
    h = (Math.imul(h, 1664525) + 1013904223) >>> 0
    const t = i / (n - 1)
    const jitter = ((h % 200) / 100 - 1) * 0.1
    return Math.max(0, current * (0.82 + 0.18 * t + jitter))
  })
  out[n - 1] = current
  return out
}

/**
 * Deterministic project usage for `VITE_MOCK=1`, derived from the same seeded
 * replica stats as the Monitor page so the numbers stay coherent.
 */
export function mockProjectUsage(
  project: Project,
  services: readonly Service[],
  replicas: readonly Replica[],
  now = Date.now(),
): ProjectUsage {
  const projectServices = services.filter((s) => s.projectId === project.id)
  const ids = new Set(projectServices.map((s) => s.id))
  const projectReplicas = replicas.filter((r) => ids.has(r.serviceId))
  const rows = buildAppUsage({
    services: projectServices,
    replicas: projectReplicas,
    projects: [project],
    usage: mockUsage(projectReplicas),
  })
  const cpuPercent = rows.reduce((n, r) => n + r.cpuPercent, 0)
  const memoryBytes = rows.reduce((n, r) => n + r.memoryBytes, 0)
  const running = rows.reduce((n, r) => n + r.running, 0)
  const n = 7
  return {
    project_id: project.id,
    cpu_percent: cpuPercent,
    memory_bytes: memoryBytes,
    cpu_history: mockHistory(cpuPercent, `${project.id}:cpu`, n),
    memory_history: mockHistory(memoryBytes, `${project.id}:mem`, n),
    times: Array.from({ length: n }, (_, i) => now - (n - 1 - i) * 10_000),
    replicas: running,
    sampled_at: now,
  }
}
