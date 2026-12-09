import type { Timestamp } from '@bufbuild/protobuf/wkt'
import type { Deployment } from '@/gen/aetherix/v1/types_pb'
import { deployLabel } from './status'
import { shortId, timeAgo, tsDate } from './utils'

/** The API retains the on-disk log archive for this long (30 days by default). */
export const LOG_RETENTION_DAYS = 30

/** How many lines a live viewer keeps in memory before dropping the oldest. */
export const LOG_BUFFER_CAP = 5000

export type LogRangeKey = '1h' | '24h' | '7d' | '30d'

export type LogRange = { key: LogRangeKey; label: string; ms: number; short: string }

/** Time windows offered by the log search/time-range selector. */
export const LOG_RANGES: readonly LogRange[] = [
  { key: '1h', label: 'Last hour', short: '1h', ms: 3_600_000 },
  { key: '24h', label: 'Last 24 hours', short: '24h', ms: 86_400_000 },
  { key: '7d', label: 'Last 7 days', short: '7d', ms: 7 * 86_400_000 },
  { key: '30d', label: `Last ${LOG_RETENTION_DAYS} days`, short: '30d', ms: LOG_RETENTION_DAYS * 86_400_000 },
]

export const DEFAULT_LOG_RANGE: LogRangeKey = '24h'

export function logRange(key: string): LogRange {
  return LOG_RANGES.find((r) => r.key === key) ?? LOG_RANGES[1]
}

/** Instant `now - range` for a range key, used as the search `since` bound. */
export function rangeSince(key: string, now = Date.now()): Date {
  return new Date(now - logRange(key).ms)
}

const pad2 = (n: number) => String(n).padStart(2, '0')
const pad3 = (n: number) => String(n).padStart(3, '0')

/**
 * Formatted log timestamp: `HH:mm:ss.SSS`, prefixed with `YYYY-MM-DD` when the
 * entry is not from the current calendar day. `now` is injectable for tests.
 */
export function formatLogTime(t?: Timestamp | Date, now: Date = new Date()): string {
  const d = t instanceof Date ? t : tsDate(t)
  if (!d || Number.isNaN(d.getTime())) return '--:--:--.---'
  const clock = `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}.${pad3(d.getMilliseconds())}`
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
  return sameDay ? clock : `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${clock}`
}

/** Prefix one streamed build-log line with its formatted timestamp (xterm pane). */
export function formatLogLine(e: { time?: Timestamp; line: string }): string {
  return e.time ? `${formatLogTime(e.time)} ${e.line}` : e.line
}

export type LogSeverity = 'normal' | 'warning' | 'error'

const errorPattern = /\b(error|err|fatal|panic|critical)\b/i
const warningPattern = /\b(warn|warning)\b/i

/** Classify a line from its content so warnings/errors can be tinted. */
export function logSeverity(line: string): LogSeverity {
  if (errorPattern.test(line)) return 'error'
  if (warningPattern.test(line)) return 'warning'
  return 'normal'
}

export type LogStreamTone = 'neutral' | 'warning' | 'info'

/** Badge tone per log stream: stderr stands out, system lines read as metadata. */
export function streamTone(stream: string): LogStreamTone {
  if (stream === 'stderr') return 'warning'
  if (stream === 'system') return 'info'
  return 'neutral'
}

/** Compact replica label for the log chip: drop the `rep_` prefix so sibling
 *  replicas of the same service stay distinguishable. */
export function replicaChip(id: string): string {
  const trimmed = id.replace(/^rep_/, '')
  if (!trimmed) return '—'
  return trimmed.length > 8 ? trimmed.slice(0, 8) : trimmed
}

export type LogSegment = { text: string; match: boolean }

/**
 * Split `text` into runs for highlighting every case-insensitive occurrence of
 * `query`. Plain substring matching (same semantics as the server archive), so
 * regex metacharacters in the query are treated literally.
 */
export function highlightSegments(text: string, query: string): LogSegment[] {
  const q = query.trim().toLowerCase()
  if (!q) return [{ text, match: false }]
  const hay = text.toLowerCase()
  const out: LogSegment[] = []
  let i = 0
  while (i < text.length) {
    const at = hay.indexOf(q, i)
    if (at < 0) break
    if (at > i) out.push({ text: text.slice(i, at), match: false })
    out.push({ text: text.slice(at, at + q.length), match: true })
    i = at + q.length
  }
  if (i < text.length) out.push({ text: text.slice(i), match: false })
  return out.length ? out : [{ text, match: false }]
}

/** Append lines to a bounded buffer, dropping the oldest beyond `cap`. */
export function appendCapped<T>(current: T[], added: readonly T[], cap = LOG_BUFFER_CAP): T[] {
  if (!added.length) return current
  const next = current.concat(added)
  return next.length > cap ? next.slice(next.length - cap) : next
}

/** Label for the deployment selector: commit, message, age and status. */
export function deploymentOptionLabel(d: Deployment, now = Date.now()): string {
  const sha = d.commitSha ? d.commitSha.slice(0, 7) : shortId(d.id)
  const msg = (d.commitMessage || '').trim()
  const short = msg.length > 48 ? `${msg.slice(0, 47)}…` : msg
  const parts = [sha]
  if (short) parts.push(short)
  parts.push(timeAgo(d.createdAt, now), deployLabel[d.status] ?? 'unknown')
  return parts.join(' · ')
}
