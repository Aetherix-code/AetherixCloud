import { memo, useEffect, useRef, useState } from 'react'
import type { Timestamp } from '@bufbuild/protobuf/wkt'
import { Pause, Play, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import type { LogEntry } from '@/gen/aetherix/v1/log_pb'
import { appendCapped, formatLogTime, highlightSegments, LOG_BUFFER_CAP, logSeverity, replicaChip, streamTone } from '@/lib/logs'
import { cn, tsDate } from '@/lib/utils'

/** One rendered log line. Kept separate from the proto type so the viewer can
 *  own stable React keys and the search view can reuse the same rows. */
export type LogRow = {
  id: string
  time?: Timestamp
  stream: string
  replicaId: string
  machineId: string
  deploymentId: string
  line: string
}

export type LogSource = (emit: (entry: LogEntry) => void, signal: AbortSignal) => Promise<void>

export type LogViewerProps = {
  /** Opens the stream; called again whenever `deps` change or the tab remounts. */
  open: LogSource
  deps: unknown[]
  /** True for a live/follow stream: shows follow/pause controls. */
  live?: boolean
  /** Case-insensitive substring to highlight in every line. */
  highlight?: string
  cap?: number
  className?: string
  emptyTitle?: string
  emptyHint?: string
}

const FLUSH_MS = 40

type Phase = 'connecting' | 'streaming' | 'done' | 'error'

/**
 * Timestamped application-log viewer. Streams entries through `open`, buffers a
 * capped number of lines, batches flushes so bursts stay cheap, and follows the
 * tail unless the user pauses. Deliberately not xterm: these are plain app logs.
 */
export function LogViewer({
  open,
  deps,
  live = false,
  highlight = '',
  cap = LOG_BUFFER_CAP,
  className,
  emptyTitle = 'No log output yet',
  emptyHint,
}: LogViewerProps) {
  const [rows, setRows] = useState<LogRow[]>([])
  const [phase, setPhase] = useState<Phase>('connecting')
  const [error, setError] = useState('')
  const [following, setFollowing] = useState(true)
  const [unread, setUnread] = useState(0)
  const box = useRef<HTMLDivElement>(null)
  const openRef = useRef(open)
  openRef.current = open
  const followingRef = useRef(following)
  followingRef.current = following
  const capRef = useRef(cap)
  capRef.current = cap

  useEffect(() => {
    let alive = true
    let seq = 0
    let pending: LogRow[] = []
    let timer: number | undefined
    const ctrl = new AbortController()

    setRows([])
    setPhase('connecting')
    setError('')
    setFollowing(true)
    setUnread(0)

    const flush = () => {
      timer = undefined
      if (!alive || !pending.length) return
      const batch = pending
      pending = []
      setRows((prev) => appendCapped(prev, batch, capRef.current))
      setPhase((p) => (p === 'connecting' ? 'streaming' : p))
      if (!followingRef.current) setUnread((n) => n + batch.length)
    }
    const emit = (entry: LogEntry) => {
      if (!alive) return
      pending.push({
        id: `${seq++}`,
        time: entry.time,
        stream: entry.stream || 'stdout',
        replicaId: entry.replicaId,
        machineId: entry.machineId,
        deploymentId: entry.deploymentId,
        line: entry.line,
      })
      if (timer === undefined) timer = window.setTimeout(flush, FLUSH_MS)
    }

    openRef.current(emit, ctrl.signal)
      .then(() => {
        if (!alive) return
        flush()
        setPhase('done')
      })
      .catch((e: unknown) => {
        if (!alive || ctrl.signal.aborted) return
        flush()
        setError(e instanceof Error ? e.message : String(e))
        setPhase('error')
      })

    return () => {
      alive = false
      ctrl.abort()
      if (timer !== undefined) window.clearTimeout(timer)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)

  useEffect(() => {
    if (!following) return
    const el = box.current
    if (el) el.scrollTop = el.scrollHeight
  }, [rows, following])

  const resume = () => {
    setFollowing(true)
    setUnread(0)
  }
  const pause = () => setFollowing(false)
  const clear = () => {
    setRows([])
    setUnread(0)
  }

  const busy = phase === 'connecting'
  return (
    <div className={cn('flex min-h-0 flex-col overflow-hidden rounded-md border bg-card/40', className)}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-border/60 px-2.5 py-1.5 text-[11px] text-muted-foreground">
        <span className="inline-flex items-center gap-1.5" data-testid="log-phase">
          <span
            aria-hidden
            className={cn(
              'inline-block size-1.5 rounded-full',
              phase === 'error'
                ? 'bg-destructive'
                : live && phase === 'streaming' && following
                  ? 'bg-success ax-pulse'
                  : phase === 'done'
                    ? 'bg-muted-foreground'
                    : 'bg-primary ax-pulse',
            )}
          />
          {phase === 'connecting'
            ? 'Connecting…'
            : phase === 'error'
              ? 'Stream error'
              : live
                ? following
                  ? 'Live · following'
                  : 'Live · paused'
                : phase === 'done'
                  ? 'Snapshot · end of retained logs'
                  : 'Snapshot'}
        </span>
        <span aria-live="off" data-testid="log-count">
          {rows.length.toLocaleString()} {rows.length === 1 ? 'line' : 'lines'}
        </span>
        {rows.length >= cap && (
          <span className="text-warning">buffer capped at {cap.toLocaleString()}</span>
        )}
        <div className="ml-auto flex items-center gap-1">
          {live ? (
            following ? (
              <Button size="sm" variant="ghost" onClick={pause} title="Stop auto-scrolling" aria-label="Pause log follow">
                <Pause />Pause
              </Button>
            ) : (
              <Button size="sm" variant="ghost" onClick={resume} title="Resume auto-scrolling" aria-label="Follow logs">
                <Play />Follow{unread ? ` · ${unread.toLocaleString()} new` : ''}
              </Button>
            )
          ) : null}
          <Button size="sm" variant="ghost" onClick={clear} disabled={!rows.length} aria-label="Clear logs">
            <Trash2 />Clear
          </Button>
        </div>
      </div>
      <div
        ref={box}
        role="log"
        aria-label="Application logs"
        aria-live={following ? 'polite' : 'off'}
        className="min-h-0 flex-1 overflow-auto px-1 py-1 font-mono text-[11.5px] leading-relaxed"
      >
        {busy && !rows.length ? <ConnectingRows /> : null}
        {rows.map((row) => (
          <LogLine key={row.id} row={row} highlight={highlight} />
        ))}
        {!rows.length && !busy && phase !== 'error' ? (
          <div className="px-4 py-10 text-center font-sans">
            <p className="text-sm font-semibold tracking-tight">{emptyTitle}</p>
            {emptyHint && <p className="mx-auto mt-1 max-w-sm text-xs text-muted-foreground">{emptyHint}</p>}
          </div>
        ) : null}
        {phase === 'error' ? (
          <p role="alert" className="px-2 py-6 text-center font-sans text-xs text-destructive">
            Couldn’t stream logs: {error}
          </p>
        ) : null}
      </div>
    </div>
  )
}

function ConnectingRows() {
  return (
    <div className="space-y-1 p-1" aria-hidden data-testid="log-loading">
      {Array.from({ length: 6 }, (_, i) => (
        <Skeleton key={i} className="h-4 w-full" />
      ))}
    </div>
  )
}

const LogLine = memo(function LogLine({ row, highlight }: { row: LogRow; highlight: string }) {
  const parts = highlightSegments(row.line, highlight)
  const time = formatLogTime(row.time)
  const date = tsDate(row.time)
  const severity = logSeverity(row.line)
  return (
    <div
      data-testid="log-line"
      data-severity={severity}
      className={cn(
        'mb-0.5 flex items-start gap-2 rounded-md border px-2 py-1 transition-colors',
        severity === 'error'
          ? 'border-destructive/30 bg-destructive/10 hover:bg-destructive/15'
          : severity === 'warning'
            ? 'border-warning/30 bg-warning/10 hover:bg-warning/15'
            : 'border-border/40 bg-card/30 hover:bg-muted/45',
      )}
    >
      <time
        className="shrink-0 tabular-nums text-muted-foreground/90"
        dateTime={date?.toISOString()}
        title={date ? date.toLocaleString() : 'No timestamp'}
      >
        {time}
      </time>
      <Badge tone={streamTone(row.stream)} className="mt-px shrink-0 px-1 py-0 text-[9.5px] uppercase">
        {row.stream}
      </Badge>
      <span
        className="mt-px shrink-0 rounded bg-muted px-1 text-[9.5px] text-muted-foreground"
        title={`replica ${row.replicaId || 'unknown'}${row.machineId ? ` on ${row.machineId}` : ''}`}
      >
        {replicaChip(row.replicaId)}
      </span>
      <span className="min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]">
        {parts.map((p, i) =>
          p.match ? (
            <mark key={i} className="rounded bg-warning/30 px-0.5 text-foreground">
              {p.text}
            </mark>
          ) : (
            <span key={i}>{p.text}</span>
          ),
        )}
      </span>
    </div>
  )
})

/** Reusable row list for read-only result sets (e.g. archive search results). */
export function LogRows({ rows, highlight = '', className, label = 'Application logs' }: {
  rows: LogRow[]
  highlight?: string
  className?: string
  label?: string
}) {
  return (
    <div
      role="log"
      aria-label={label}
      className={cn('overflow-auto px-1 py-1 font-mono text-[11.5px] leading-relaxed', className)}
    >
      {rows.map((row) => (
        <LogLine key={row.id} row={row} highlight={highlight} />
      ))}
    </div>
  )
}

/** Convert API entries to rows with stable keys (search results). */
export function logRows(entries: LogEntry[], prefix = 'r'): LogRow[] {
  return entries.map((e, i) => ({
    id: `${prefix}${i}`,
    time: e.time,
    stream: e.stream || 'stdout',
    replicaId: e.replicaId,
    machineId: e.machineId,
    deploymentId: e.deploymentId,
    line: e.line,
  }))
}
