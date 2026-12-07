import { Link, useNavigate } from '@tanstack/react-router'
import { LayoutDashboard, Plus, Server } from 'lucide-react'
import { Page, PageHeader } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Empty, ListSkeleton, QueryError } from '@/components/ui/states'
import { MachineState } from '@/gen/aetherix/v1/types_pb'
import { MachineBadge } from '@/lib/status'
import { keys, useAction, useEvents, useMachines, useProjects, useServices, useStatus } from '@/lib/queries'
import { api } from '@/lib/api'
import { cn, timeAgo } from '@/lib/utils'
import { useMemo, useState } from 'react'
import { Dialog, DialogContent, DialogHeader } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'

function Ring({ pct, className }: { pct: number; className?: string }) {
  const r = 17
  const c = 2 * Math.PI * r
  const clamped = Math.max(0, Math.min(100, pct))
  return (
    <svg width="44" height="44" viewBox="0 0 44 44" className={cn('shrink-0 -rotate-90', className)} aria-hidden>
      <circle cx="22" cy="22" r={r} fill="none" strokeWidth="4" className="stroke-muted-foreground/20" />
      <circle
        cx="22"
        cy="22"
        r={r}
        fill="none"
        strokeWidth="4"
        strokeLinecap="round"
        className="stroke-current transition-[stroke-dashoffset] duration-700 ease-out"
        style={{ strokeDasharray: c, strokeDashoffset: c * (1 - clamped / 100) }}
      />
    </svg>
  )
}

type MetricTone = 'ok' | 'warn' | 'bad' | 'neutral'

const toneText: Record<MetricTone, string> = {
  ok: 'text-success',
  warn: 'text-warning',
  bad: 'text-destructive',
  neutral: 'text-foreground',
}

function Metric({ label, value, hint, pct, tone }: { label: string; value: string; hint?: string; pct: number; tone: MetricTone }) {
  return (
    <div className="ax-glass ax-row flex items-center gap-3.5 px-4 py-3.5">
      <Ring pct={pct} className={toneText[tone]} />
      <div className="min-w-0">
        <div className="text-[11px] font-semibold uppercase tracking-[0.06em] text-muted-foreground">{label}</div>
        <div className={cn('mt-0.5 text-[22px] font-bold tracking-tight tabular-nums', toneText[tone])}>{value}</div>
        {hint && <div className="truncate text-xs text-muted-foreground">{hint}</div>}
      </div>
    </div>
  )
}

/** Glyph + tint per event class, so the feed reads at a glance. */
function eventGlyph(type: string) {
  switch (type) {
    case 'deployment':
      return { glyph: '▲', cls: 'bg-primary/12 text-primary' }
    case 'build':
      return { glyph: '◆', cls: 'bg-success/12 text-success' }
    case 'machine':
      return { glyph: '▦', cls: 'bg-destructive/12 text-destructive' }
    case 'replica':
      return { glyph: '⇅', cls: 'bg-warning/12 text-warning' }
    default:
      return { glyph: '●', cls: 'bg-muted text-muted-foreground' }
  }
}

export function DashboardPage() {
  const status = useStatus()
  const machines = useMachines()
  const projects = useProjects()
  const services = useServices()
  const events = useEvents()
  const nav = useNavigate()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [desc, setDesc] = useState('')
  const create = useAction((a: { name: string; description: string }) => api.projects.createProject(a), {
    invalidate: [keys.projects],
    success: 'Project created',
    onSuccess: (r) => {
      setOpen(false)
      setName('')
      setDesc('')
      if (r.project) void nav({ to: '/projects/$projectId', params: { projectId: r.project.id }, search: {} })
    },
  })

  const s = status.data
  const serviceByProject = useMemo(() => {
    const m = new Map<string, number>()
    for (const svc of services.data ?? []) m.set(svc.projectId, (m.get(svc.projectId) ?? 0) + 1)
    return m
  }, [services.data])

  // Aggregate cluster load from per-machine capacity/usage reports.
  const load = useMemo(() => {
    let capCpu = 0, usedCpu = 0, capMem = 0, usedMem = 0
    for (const m of machines.data ?? []) {
      capCpu += Number(m.capacity?.cpuMillis ?? 0n)
      usedCpu += Number(m.used?.cpuMillis ?? 0n)
      capMem += Number(m.capacity?.memoryBytes ?? 0n)
      usedMem += Number(m.used?.memoryBytes ?? 0n)
    }
    return {
      cpuPct: capCpu > 0 ? (usedCpu / capCpu) * 100 : 0,
      memPct: capMem > 0 ? (usedMem / capMem) * 100 : 0,
      hasLoad: capCpu > 0 && capMem > 0,
    }
  }, [machines.data])

  const recent = (events.data ?? []).slice(0, 8)

  return (
    <Page wide>
      <PageHeader
        title="Dashboard"
        actions={
          <div className="flex flex-wrap gap-2 sm:hidden">
            <Button size="sm" variant="secondary" onClick={() => setOpen(true)}><Plus />New project</Button>
            <Button size="sm" variant="outline" asChild><Link to="/cluster/add"><Server className="size-3.5" />Add machine</Link></Button>
          </div>
        }
      />

      {status.isLoading ? (
        <ListSkeleton rows={2} />
      ) : status.error ? (
        <QueryError error={status.error} what="cluster status" />
      ) : (
        <div className="mb-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Metric
            label="Machines"
            value={`${s?.machinesUp ?? 0}/${s?.machinesTotal ?? 0}`}
            hint={s?.machinesDown ? `${s.machinesDown} down` : (s?.machinesSuspect ? `${s.machinesSuspect} suspect` : 'all reporting')}
            pct={s && s.machinesTotal > 0 ? (s.machinesUp / s.machinesTotal) * 100 : 0}
            tone={(s?.machinesDown ?? 0) > 0 ? 'bad' : (s?.machinesSuspect ?? 0) > 0 ? 'warn' : 'ok'}
          />
          <Metric
            label="Replicas"
            value={`${s?.replicasRunning ?? 0}/${s?.replicasDesired ?? 0}`}
            hint="running / desired"
            pct={s ? (s.replicasDesired > 0 ? (s.replicasRunning / s.replicasDesired) * 100 : 100) : 0}
            tone={(s?.replicasRunning ?? 0) < (s?.replicasDesired ?? 0) ? 'warn' : 'ok'}
          />
          <Metric
            label="CPU"
            value={load.hasLoad ? `${Math.round(load.cpuPct)}%` : '—'}
            hint={load.hasLoad ? 'cluster average' : 'no capacity reports'}
            pct={load.cpuPct}
            tone={!load.hasLoad ? 'neutral' : load.cpuPct >= 90 ? 'bad' : load.cpuPct >= 75 ? 'warn' : 'ok'}
          />
          <Metric
            label="RAM"
            value={load.hasLoad ? `${Math.round(load.memPct)}%` : '—'}
            hint={load.hasLoad ? 'cluster memory' : 'no capacity reports'}
            pct={load.memPct}
            tone={!load.hasLoad ? 'neutral' : load.memPct >= 90 ? 'bad' : load.memPct >= 75 ? 'warn' : 'ok'}
          />
        </div>
      )}

      <div className="grid gap-3.5 lg:grid-cols-[1.4fr_1fr]">
        <section className="space-y-3.5">
          <Card>
            <CardHeader className="flex-row items-center justify-between gap-2 space-y-0">
              <CardTitle>Projects</CardTitle>
              <Link to="/projects" className="text-sm text-muted-foreground hover:text-foreground">View all</Link>
            </CardHeader>
            <CardContent className="p-0">
              {projects.isLoading || services.isLoading ? (
                <div className="p-4"><ListSkeleton rows={3} /></div>
              ) : projects.error ? (
                <div className="p-4"><QueryError error={projects.error} what="projects" /></div>
              ) : !projects.data?.length ? (
                <Empty title="No projects yet" icon={<LayoutDashboard className="size-7" />}>
                  <div className="mt-3"><Button size="sm" onClick={() => setOpen(true)}><Plus />Create a project</Button></div>
                </Empty>
              ) : (
                <ul className="divide-y divide-border/60">
                  {projects.data.slice(0, 6).map((p) => (
                    <li key={p.id}>
                      <Link
                        to="/projects/$projectId"
                        params={{ projectId: p.id }}
                        search={{}}
                        className="ax-row flex items-center gap-3 px-4 py-3 text-sm hover:bg-muted/40"
                      >
                        <div className="grid size-9 place-items-center rounded-[10px] bg-muted text-sm font-semibold text-primary">
                          {p.name.slice(0, 1).toUpperCase()}
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="truncate font-semibold tracking-tight">{p.name}</div>
                          {p.description ? <div className="truncate text-xs text-muted-foreground">{p.description}</div> : null}
                        </div>
                        <div className="text-right text-xs">
                          <div className="font-medium tabular-nums">{serviceByProject.get(p.id) ?? 0} svc</div>
                          <div className="text-muted-foreground">created {timeAgo(p.createdAt)}</div>
                        </div>
                      </Link>
                    </li>
                  ))}
                </ul>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex-row items-center justify-between gap-2 space-y-0">
              <CardTitle>Machines</CardTitle>
              <Link to="/cluster" className="text-sm text-muted-foreground hover:text-foreground">Cluster</Link>
            </CardHeader>
            <CardContent className="p-3">
              {machines.isLoading ? (
                <ListSkeleton rows={2} />
              ) : machines.error ? (
                <QueryError error={machines.error} what="machines" />
              ) : !machines.data?.length ? (
                <Empty title="No machines">
                  <div className="mt-3"><Button size="sm" asChild><Link to="/cluster/add"><Plus />Add machine</Link></Button></div>
                </Empty>
              ) : (
                <div className="flex gap-2.5 overflow-x-auto">
                  {machines.data.map((m) => (
                    <Link
                      key={m.id}
                      to="/cluster/machines/$machineId"
                      params={{ machineId: m.id }}
                      className={cn(
                        'ax-soft ax-row min-w-[10.5rem] shrink-0 px-3.5 py-3 transition-colors hover:border-primary/35',
                        m.state === MachineState.DOWN && 'border-destructive/35',
                      )}
                    >
                      <div className="flex items-center gap-2">
                        <span className="truncate text-[13px] font-semibold">{m.name}</span>
                        <MachineBadge state={m.state} />
                      </div>
                      <div className="mt-1.5 font-mono text-[11px] text-muted-foreground">
                        {m.agentVersion ? `v${m.agentVersion.replace(/^v/, '')}` : '—'}
                        {m.cordoned ? ' · cordoned' : ''}
                      </div>
                      <div className="mt-0.5 text-[11px] text-muted-foreground">seen {timeAgo(m.lastSeen)}</div>
                    </Link>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </section>

        <section>
          <Card className="h-full">
            <CardHeader className="flex-row items-center justify-between gap-2 space-y-0">
              <CardTitle>Recent activity</CardTitle>
              <Link to="/activity" className="text-sm text-muted-foreground hover:text-foreground">Open feed</Link>
            </CardHeader>
            <CardContent className="p-0">
              {events.isLoading ? (
                <div className="p-4"><ListSkeleton rows={5} /></div>
              ) : events.error ? (
                <div className="p-4"><QueryError error={events.error} what="events" /></div>
              ) : !recent.length ? (
                <Empty title="Quiet so far">Deployments, machine state and replica changes will show up here.</Empty>
              ) : (
                <ul className="divide-y divide-border/60">
                  {recent.map((e) => {
                    const ic = eventGlyph(e.type)
                    return (
                      <li key={e.id} className="ax-row flex gap-3 px-4 py-3 text-sm" title={e.type}>
                        <span className={cn('grid size-7 shrink-0 place-items-center rounded-[9px] text-[12px]', ic.cls)} aria-hidden>
                          {ic.glyph}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="leading-snug">{e.message}</div>
                        </div>
                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{timeAgo(e.time)}</span>
                      </li>
                    )
                  })}
                </ul>
              )}
            </CardContent>
          </Card>
        </section>
      </div>

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader title="New project" description="A production environment is created automatically." />
          <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); create.mutate({ name, description: desc }) }}>
            <Field label="Name"><Input value={name} onChange={(e) => setName(e.target.value)} required autoFocus pattern="[a-z0-9][a-z0-9-]*" title="lowercase letters, digits and dashes" /></Field>
            <Field label="Description"><Input value={desc} onChange={(e) => setDesc(e.target.value)} /></Field>
            <div className="flex justify-end"><Button type="submit" disabled={create.isPending || !name}>Create</Button></div>
          </form>
        </DialogContent>
      </Dialog>
    </Page>
  )
}