import { useId } from 'react'
import type { ProjectUsage } from '@/lib/extras'
import { ratio } from '@/lib/monitor'
import { sparkPaths, splitValueUnit } from '@/lib/project-usage'
import { cn, formatBytes, formatCpu } from '@/lib/utils'

export function ProjectUsageWidget({ usage, serviceCount, cpuTotal, memoryTotal }: {
  usage?: ProjectUsage
  serviceCount: number
  cpuTotal: number
  memoryTotal: number
}) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  const idle = serviceCount === 0 || (!!usage && usage.replicas === 0)
  const live = !!usage && !idle
  const waiting = !idle && !usage
  const dim = idle || waiting

  const cpuMillis = live ? Math.round(usage.cpu_percent * 10) : 0
  const memoryBytes = live ? usage.memory_bytes : 0
  const cpuText = live ? formatCpu(cpuMillis) : idle ? '0 vCPU' : '—'
  const memoryText = live ? formatBytes(memoryBytes) : idle ? '0 B' : '—'
  const [cpuValue, cpuUnit] = splitValueUnit(cpuText)
  const [memoryValue, memoryUnit] = splitValueUnit(memoryText)
  const cpuPct = live ? (cpuTotal > 0 ? ratio(cpuMillis, cpuTotal) : undefined) : idle ? 0 : undefined
  const memoryPct = live ? (memoryTotal > 0 ? ratio(memoryBytes, memoryTotal) : undefined) : idle ? 0 : undefined

  const placeholder = new Array<number>(7).fill(0)
  const cpuPaths = sparkPaths(live ? usage.cpu_history : placeholder)
  const memoryPaths = sparkPaths(live ? usage.memory_history : placeholder)
  const cpuColor = live ? 'var(--primary)' : 'var(--muted-foreground)'
  const memoryColor = live ? 'var(--success)' : 'var(--muted-foreground)'

  const spark = (paths: ReturnType<typeof sparkPaths>, color: string, gid: string) => {
    if (!paths) return <div className="h-3" />
    return (
      <svg data-sparkline className="mt-px block h-3 w-full overflow-visible" viewBox="0 0 100 24" preserveAspectRatio="none" aria-hidden>
        <defs>
          <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity={live ? 0.18 : 0.08} />
            <stop offset="100%" stopColor={color} stopOpacity={0} />
          </linearGradient>
        </defs>
        <path d={paths.area} fill={`url(#${gid})`} />
        <path d={paths.line} fill="none" stroke={color} strokeWidth={1.3} strokeLinejoin="round" strokeLinecap="round" />
      </svg>
    )
  }

  const metric = (last: boolean, label: string, value: string, unit: string, pct: number | undefined, paths: ReturnType<typeof sparkPaths>, color: string, gid: string) => (
    <div className={cn('min-w-0', last ? 'border-l border-border/40 pl-2' : 'pr-2')}>
      <div className="flex items-baseline gap-1">
        <span className="text-[8px] font-extrabold tracking-[0.07em] text-muted-foreground">{label}</span>
        <span className="text-[10px] font-bold tracking-tight tabular-nums">
          {value}
          {unit && <small className="ml-px text-[7px] font-semibold text-muted-foreground">{unit}</small>}
        </span>
        <span className="ml-auto text-[8px] tabular-nums text-muted-foreground/85" title={pct !== undefined ? `${Math.round(pct)}% of cluster` : undefined}>
          {pct !== undefined ? `${Math.round(pct)}%` : '—'}
        </span>
      </div>
      {spark(paths, color, gid)}
    </div>
  )

  return (
    <div
      className={cn('relative mt-2.5 border-t border-border/40 pt-1.5', dim && 'opacity-60')}
      role="group"
      aria-label="Project resource usage"
    >
      <div className="mb-0.5 flex items-center justify-between">
        <span className="inline-flex items-center gap-1 text-[8px] font-extrabold uppercase tracking-[0.1em] text-muted-foreground/85">
          <span className={cn('size-[5px] rounded-full', live ? 'bg-success ring-4 ring-success/10 ax-pulse' : 'bg-muted-foreground/60')} />
          resources
        </span>
        <span className="text-[8px] text-muted-foreground/80">{idle ? 'idle' : waiting ? 'waiting for samples' : 'live · 60s'}</span>
      </div>
      <div className="grid grid-cols-2">
        {metric(false, 'CPU', cpuValue, cpuUnit, cpuPct, cpuPaths, cpuColor, `${uid}-cpu`)}
        {metric(true, 'MEM', memoryValue, memoryUnit, memoryPct, memoryPaths, memoryColor, `${uid}-mem`)}
      </div>
    </div>
  )
}
