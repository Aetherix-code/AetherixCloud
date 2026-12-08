import { Cpu } from 'lucide-react'
import { Card } from '@/components/ui/card'
import { MachineState, type Machine } from '@/gen/aetherix/v1/types_pb'
import { MachineBadge } from '@/lib/status'
import { cn, formatBytes, formatCpu, pct, timeAgo } from '@/lib/utils'

function hasUsage(m: Machine): boolean {
  const d = m.daemon
  return !!d && (d.cpuMillis > 0n || d.memoryBytes > 0n)
}

function DaemonRow({ m }: { m: Machine }) {
  const down = m.state === MachineState.DOWN
  const d = m.daemon
  const show = !down && hasUsage(m)
  const cpuPct = show ? pct(Number(d?.cpuMillis ?? 0), Number(m.capacity?.cpuMillis ?? 0)) : 0
  const memoryPct = show ? pct(Number(d?.memoryBytes ?? 0), Number(m.capacity?.memoryBytes ?? 0)) : 0
  const version = m.agentVersion ? `v${m.agentVersion.replace(/^v/, '')}` : 'unknown version'

  return (
    <tr className={cn(down && 'text-muted-foreground')} title={down ? `Node is down; last seen ${timeAgo(m.lastSeen)}` : undefined}>
      <td className="px-4 py-2.5">
        <div className="flex items-center gap-2">
          <span className="font-medium">{m.name}</span>
          <MachineBadge state={m.state} />
        </div>
        <div className="mt-0.5 text-[11px] text-muted-foreground">{version} · seen {timeAgo(m.lastSeen)}</div>
      </td>
      <td className="px-4 py-2.5 text-right">
        <div className="font-medium tabular-nums">{show ? formatCpu(Number(d?.cpuMillis ?? 0)) : '—'}</div>
        {show && <div className="text-[10px] tabular-nums text-muted-foreground">{cpuPct}% of node</div>}
      </td>
      <td className="px-4 py-2.5 text-right">
        <div className="font-medium tabular-nums">{show ? formatBytes(Number(d?.memoryBytes ?? 0)) : '—'}</div>
        {show && <div className="text-[10px] tabular-nums text-muted-foreground">{memoryPct}% of node</div>}
      </td>
    </tr>
  )
}

/**
 * Per-node footprint of the aetherixd daemon itself. Values arrive with the
 * 15s machine heartbeat, so app container usage stays in the app table above.
 */
export function DaemonUsageCard({ machines }: { machines: readonly Machine[] }) {
  if (!machines.length) return null
  const sorted = [...machines].sort((a, b) => a.name.localeCompare(b.name))
  const reporting = sorted.filter((m) => m.state !== MachineState.DOWN && hasUsage(m))
  const cpuMillis = reporting.reduce((n, m) => n + Number(m.daemon?.cpuMillis ?? 0), 0)
  const memoryBytes = reporting.reduce((n, m) => n + Number(m.daemon?.memoryBytes ?? 0), 0)

  return (
    <Card className="mt-3 overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/60 px-4 py-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2 text-[15px] font-semibold tracking-tight">
            <Cpu className="size-4 text-primary" />
            aetherixd
          </div>
          <p className="mt-0.5 text-xs text-muted-foreground">Daemon process usage per node — app containers are measured separately.</p>
        </div>
        <div className="text-right">
          <div className="text-sm font-semibold tabular-nums">
            {reporting.length ? `${formatCpu(cpuMillis)} · ${formatBytes(memoryBytes)}` : '—'}
          </div>
          <div className="text-[11px] text-muted-foreground">{reporting.length} of {sorted.length} nodes reporting</div>
        </div>
      </div>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[520px] border-collapse text-sm" aria-label="aetherixd process usage">
          <thead>
            <tr className="border-b border-border/60 bg-muted/25 text-[11px] uppercase tracking-[0.04em] text-muted-foreground">
              <th scope="col" className="px-4 py-2 text-left font-semibold">Node</th>
              <th scope="col" className="px-4 py-2 text-right font-semibold">CPU</th>
              <th scope="col" className="px-4 py-2 text-right font-semibold">Memory</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border/50">
            {sorted.map((m) => <DaemonRow key={m.id} m={m} />)}
          </tbody>
        </table>
      </div>
    </Card>
  )
}
