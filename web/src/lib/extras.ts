import { apiBase, isMock, tokenStore } from './api'

function headers(): HeadersInit {
  const t = tokenStore.get()
  return t ? { Authorization: `Bearer ${t}` } : {}
}

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(`${apiBase || window.location.origin}${path}`, { headers: headers() })
  if (!res.ok) throw new Error(await res.text() || res.statusText)
  return res.json() as Promise<T>
}

async function sendJSON<T>(path: string, method: string, body?: unknown): Promise<T> {
  const res = await fetch(`${apiBase || window.location.origin}${path}`, {
    method,
    headers: { ...headers(), 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) throw new Error(await res.text() || res.statusText)
  return res.json() as Promise<T>
}

export type MetricsAggregate = {
  cpu_percent: number[]
  memory_usage: number[]
  net_rx_bytes: number[]
  net_tx_bytes: number[]
  times: number[]
}

export type MetricsResponse = {
  service_id?: string
  series: unknown[]
  aggregate: MetricsAggregate
}

export async function fetchMetrics(serviceId: string): Promise<MetricsResponse | null> {
  if (isMock) return null
  try {
    return await getJSON<MetricsResponse>(`/api/metrics?service_id=${encodeURIComponent(serviceId)}`)
  } catch {
    return null
  }
}

/** Latest sample for one replica, with counters expressed as per-second rates. */
export type ReplicaUsage = {
  replica_id: string
  service_id: string
  machine_id: string
  /** Docker CPU stat: 100 = one fully used core. */
  cpu_percent: number
  memory_bytes: number
  net_rx_bytes_per_sec: number
  net_tx_bytes_per_sec: number
  block_read_bytes_per_sec: number
  block_write_bytes_per_sec: number
  sampled_at: number
}

export type UsageOverview = {
  replicas: ReplicaUsage[]
  sampled_at?: number
}

/** Cluster-wide current usage (GET /api/metrics?overview=1). */
export async function fetchUsageOverview(): Promise<UsageOverview | null> {
  if (isMock) return null
  try {
    return await getJSON<UsageOverview>('/api/metrics?overview=1')
  } catch {
    return null
  }
}

/** Current usage plus a short history for one project. */
export type ProjectUsage = {
  project_id: string
  cpu_percent: number
  memory_bytes: number
  cpu_history: number[]
  memory_history: number[]
  times: number[]
  replicas: number
  sampled_at?: number
}

export type ProjectsUsage = {
  projects: ProjectUsage[]
  sampled_at?: number
}

/** Per-project usage and sparkline history (GET /api/metrics?projects=1). */
export async function fetchProjectsUsage(windowSeconds = 60): Promise<ProjectsUsage | null> {
  if (isMock) return null
  try {
    return await getJSON<ProjectsUsage>(`/api/metrics?projects=1&window=${windowSeconds}`)
  } catch {
    return null
  }
}

/** Response from GET /api/builds/plan?service=… (Railpack / Dockerfile preview). */
export type BuildPlanResponse = {
  commit?: string
  plan?: {
    provider?: string
    reason?: string
    dockerfile?: string
    root_dir?: string
  }
  detected?: {
    providers?: string[]
    language?: string
    packages?: Record<string, string>
    install_commands?: string[]
    build_commands?: string[]
    start_command?: string
  }
}

export async function fetchBuildPlan(serviceId: string): Promise<BuildPlanResponse> {
  return getJSON(`/api/builds/plan?service=${encodeURIComponent(serviceId)}`)
}

export type ServiceBuild = {
  id: string
  status: string
  commit_sha?: string
  ref?: string
  provider?: string
  image?: string
  builder_machine_id?: string
  created_at?: string
  finished_at?: string
}

export async function fetchServiceBuilds(serviceId: string): Promise<ServiceBuild[]> {
  if (isMock) return []
  try {
    const r = await getJSON<{ builds: ServiceBuild[] }>(`/api/builds?service=${encodeURIComponent(serviceId)}`)
    return r.builds ?? []
  } catch {
    return []
  }
}

export type S3Target = {
  id: string
  name: string
  endpoint: string
  region: string
  bucket: string
  access_key_id: string
  secret_access_key: string
  prefix: string
  path_style: boolean
  created_at?: string
}

export type ClusterBackupSchedule = {
  enabled: boolean
  target_id: string
  cron: string
  retain: number
}

export type BackupRun = {
  id: string
  kind?: string
  service_id: string
  volume: string
  key: string
  bytes: number
  status: string
  error?: string
  at: string
}

export type BuildImageRetainConfig = {
  retain: number
}

export type BuildConcurrencyConfig = {
  max_parallel: number
}

export async function fetchBuildImageRetain(): Promise<BuildImageRetainConfig> {
  return getJSON('/api/build-images')
}

export async function saveBuildImageRetain(cfg: Partial<BuildImageRetainConfig>): Promise<void> {
  await sendJSON('/api/build-images', 'PUT', cfg)
}

export type ImagePruneMachineResult = {
  machine_id: string
  removed?: string[]
  kept: number
  error?: string
}

export type ImagePruneResult = {
  machines: ImagePruneMachineResult[]
}

/** Apply retain policy + remove orphan/dangling images on every live machine. */
export async function pruneUnusedImages(): Promise<ImagePruneResult> {
  return sendJSON('/api/build-images/prune', 'POST')
}

export async function fetchBuildConcurrency(): Promise<BuildConcurrencyConfig> {
  return getJSON('/api/build-concurrency')
}

export async function saveBuildConcurrency(cfg: Partial<BuildConcurrencyConfig>): Promise<void> {
  await sendJSON('/api/build-concurrency', 'PUT', cfg)
}

export async function fetchS3Targets(): Promise<{ targets: S3Target[] }> {
  return getJSON('/api/s3-targets')
}

export async function createS3Target(body: Partial<S3Target>): Promise<S3Target> {
  return sendJSON('/api/s3-targets', 'POST', body)
}

export async function updateS3Target(id: string, body: Partial<S3Target>): Promise<S3Target> {
  return sendJSON(`/api/s3-targets/${encodeURIComponent(id)}`, 'PUT', body)
}

export async function deleteS3Target(id: string): Promise<void> {
  await sendJSON(`/api/s3-targets/${encodeURIComponent(id)}`, 'DELETE')
}

export async function fetchBackups(): Promise<{
  cluster: ClusterBackupSchedule
  runs: BackupRun[]
  targets: S3Target[]
}> {
  return getJSON('/api/backups')
}

export async function saveClusterBackupSchedule(cluster: Partial<ClusterBackupSchedule>): Promise<void> {
  await sendJSON('/api/backups', 'PUT', { cluster })
}

export async function runBackupNow(body?: { service_id?: string; volume?: string }): Promise<void> {
  await sendJSON('/api/backups/run', 'POST', body ?? {})
}

export async function runClusterBackupNow(): Promise<void> {
  await sendJSON('/api/backups/cluster/run', 'POST', {})
}

export async function restoreBackup(body: { run_id?: string; service_id?: string; volume?: string; key?: string }): Promise<{ ok: boolean; restored?: boolean; queued?: boolean }> {
  return sendJSON('/api/backups/restore', 'POST', body)
}

export type ClusterRestoreResult = {
  tables: number
  rows: number
  machines_removed: number
  replicas_cleared: number
}

/** Upload a .snapshot via plain POST (Connect client-streaming fails in browsers). */
export async function restoreClusterSnapshot(file: Blob, force: boolean): Promise<ClusterRestoreResult> {
  const url = `${apiBase || window.location.origin}/api/cluster/restore${force ? '?force=1' : ''}`
  const res = await fetch(url, {
    method: 'POST',
    headers: headers(),
    body: file,
  })
  if (!res.ok) throw new Error((await res.text()) || res.statusText)
  return res.json() as Promise<ClusterRestoreResult>
}
