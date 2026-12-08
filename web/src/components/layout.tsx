import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import {
  Activity,
  ArrowUpCircle,
  Bot,
  Cloud,
  Database,
  FolderKanban,
  Gauge,
  GitBranch,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Plus,
  ScrollText,
  Search,
  Server,
  Settings,
  Sun,
  Users,
  X,
} from 'lucide-react'
import { useEffect, useRef, useState, type ComponentType, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Badge, type Tone } from '@/components/ui/badge'
import { BrandMark } from '@/components/brand-mark'
import { CommandPalette, openPaletteEvent } from '@/components/command-palette'
import { useAuth } from '@/lib/auth'
import { useLiveEvents } from '@/lib/live'
import { isMock } from '@/lib/api'
import { useCheckUpdates, useMachines, useStatus } from '@/lib/queries'
import { useSidebarCollapsed } from '@/lib/sidebar'
import { useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'
import { Dot } from '@/lib/status'
import type { GetStatusResponse } from '@/gen/aetherix/v1/cluster_pb'
import type { Machine } from '@/gen/aetherix/v1/types_pb'

type NavLink = {
  to: string
  label: string
  short?: string
  icon: ComponentType<{ className?: string }>
  exact?: boolean
}

const MAIN_NAV: NavLink[] = [
  { to: '/', label: 'Dashboard', short: 'Home', icon: LayoutDashboard, exact: true },
  { to: '/monitor', label: 'Monitor', icon: Gauge },
  { to: '/projects', label: 'Projects', icon: FolderKanban },
  { to: '/cluster', label: 'Cluster', icon: Server },
  { to: '/activity', label: 'Activity', icon: Activity },
]

const SETTINGS_NAV: NavLink[] = [
  { to: '/settings/users', label: 'Users & roles', short: 'Users', icon: Users },
  { to: '/settings/github', label: 'GitHub App', short: 'GitHub', icon: GitBranch },
  { to: '/settings/agents', label: 'AI agents', short: 'Agents', icon: Bot },
  { to: '/settings/audit', label: 'Audit log', short: 'Audit', icon: ScrollText },
  { to: '/settings/s3-targets', label: 'S3 Targets', short: 'S3', icon: Database },
  { to: '/settings/backups', label: 'Backups', icon: Cloud },
  { to: '/settings/updates', label: 'Updates', icon: ArrowUpCircle },
  { to: '/settings/general', label: 'General', icon: Settings },
]

/** Compact title shown in the top bar once the page's large title has collapsed. */
function chromeTitle(pathname: string): string {
  if (pathname === '/') return 'Dashboard'
  if (pathname.startsWith('/monitor')) return 'Monitor'
  if (pathname.startsWith('/projects')) return 'Projects'
  if (pathname.startsWith('/cluster')) return 'Cluster'
  if (pathname.startsWith('/activity')) return 'Activity'
  if (pathname.startsWith('/settings/users')) return 'Users & roles'
  if (pathname.startsWith('/settings/github')) return 'GitHub App'
  if (pathname.startsWith('/settings/agents')) return 'AI agents'
  if (pathname.startsWith('/settings/audit')) return 'Audit log'
  if (pathname.startsWith('/settings/s3-targets')) return 'S3 Targets'
  if (pathname.startsWith('/settings/backups')) return 'Backups'
  if (pathname.startsWith('/settings/updates')) return 'Updates'
  if (pathname.startsWith('/settings/general')) return 'General'
  if (pathname.startsWith('/settings')) return 'Settings'
  return 'AetherixCloud'
}

const healthToneClass: Record<Tone, string> = {
  neutral: 'border-border bg-muted text-muted-foreground',
  success: 'border-success/25 bg-success/10 text-success',
  warning: 'border-warning/25 bg-warning/10 text-warning',
  danger: 'border-destructive/25 bg-destructive/10 text-destructive',
  info: 'border-primary/25 bg-primary/10 text-primary',
}

/** Persistent cluster-health indicator in the top bar. */
function HealthPill({ status, machines }: { status?: GetStatusResponse; machines?: Machine[] }) {
  if (!status) return null
  const versions = new Set(
    (machines ?? []).map((m) => m.agentVersion?.replace(/^v/, '') || 'unknown').filter(Boolean),
  )
  const skew = versions.size > 1
  const down = status.machinesDown ?? 0
  const suspect = status.machinesSuspect ?? 0
  const pending = (status.replicasDesired ?? 0) - (status.replicasRunning ?? 0)

  let tone: Tone = 'success'
  let label = 'All healthy'
  if (down > 0) {
    tone = 'danger'
    label = `${down} machine${down > 1 ? 's' : ''} down`
  } else if (suspect > 0) {
    tone = 'warning'
    label = `${suspect} suspect`
  } else if (pending > 0) {
    tone = 'warning'
    label = `${pending} replica${pending > 1 ? 's' : ''} pending`
  } else if (skew) {
    tone = 'warning'
    label = 'version skew'
  }

  return (
    <span
      className={cn('hidden items-center gap-1.5 rounded-full border px-3 py-1.5 text-[12px] font-semibold sm:inline-flex', healthToneClass[tone])}
      role="status"
    >
      <Dot tone={tone} />
      {label}
    </span>
  )
}

function navItemClass(collapsed: boolean) {
  return cn(
    'group flex items-center rounded-xl text-[14px] text-muted-foreground transition-[background-color,color] duration-150 hover:bg-muted/70 hover:text-foreground',
    '[&.active]:bg-primary/12 [&.active]:font-semibold [&.active]:text-primary',
    collapsed ? 'justify-center px-0 py-2.5' : 'gap-2.5 px-3 py-2.5',
  )
}

function BurgerButton({ collapsed, onClick }: { collapsed: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
      title={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
      className="flex size-9 shrink-0 flex-col items-center justify-center gap-1 rounded-[10px] border border-border/70 bg-background/50 text-foreground transition-colors hover:bg-muted"
    >
      <span className="block h-[1.5px] w-3.5 rounded-full bg-foreground" />
      <span className="block h-[1.5px] w-3.5 rounded-full bg-foreground" />
      <span className="block h-[1.5px] w-3.5 rounded-full bg-foreground" />
    </button>
  )
}

function UpdateDot({ label = 'Update available' }: { label?: string }) {
  return (
    <span
      className="size-1.5 shrink-0 rounded-full bg-warning"
      title={label}
      aria-label={label}
    />
  )
}

function SidebarNavLink({ item, collapsed, notice }: { item: NavLink; collapsed: boolean; notice?: boolean }) {
  const Icon = item.icon
  return (
    <Link
      to={item.to}
      className={navItemClass(collapsed)}
      activeOptions={item.exact ? { exact: true } : undefined}
      title={collapsed ? (notice ? `${item.label} (update available)` : item.label) : undefined}
      aria-label={notice ? `${item.label}, update available` : item.label}
    >
      <span className="relative shrink-0">
        <Icon className="size-4 opacity-80" />
        {notice && collapsed && (
          <span className="absolute -right-0.5 -top-0.5">
            <UpdateDot />
          </span>
        )}
      </span>
      {!collapsed && <span className="min-w-0 flex-1 truncate">{item.label}</span>}
      {notice && !collapsed && <UpdateDot />}
    </Link>
  )
}

function Sidebar({
  clusterName,
  servedBy,
  version,
  live,
  collapsed,
  onToggle,
  updateAvailable,
}: {
  clusterName: string
  servedBy?: string
  version?: string
  live: boolean
  collapsed: boolean
  onToggle: () => void
  updateAvailable?: boolean
}) {
  return (
    <aside
      className={cn(
        'ax-glass hidden shrink-0 flex-col overflow-hidden md:flex',
        'md:my-2.5 md:ml-2.5',
        collapsed ? 'w-[4.5rem]' : 'w-[13.75rem]',
      )}
    >
      <div
        className={cn(
          'flex shrink-0 items-center',
          collapsed ? 'justify-center px-2 pb-3 pt-3.5' : 'justify-between gap-2 px-3 pb-4 pt-4',
        )}
      >
        {!collapsed && (
          <div className="flex min-w-0 flex-1 items-center gap-2.5">
            <div className="grid size-7 shrink-0 place-items-center rounded-lg bg-primary text-primary-foreground">
              <BrandMark className="size-full" />
            </div>
            <div className="min-w-0">
              <div className="truncate text-sm font-semibold leading-tight tracking-tight">AetherixCloud</div>
              <div className="truncate text-[11px] text-muted-foreground">{clusterName}</div>
            </div>
          </div>
        )}
        <BurgerButton collapsed={collapsed} onClick={onToggle} />
      </div>

      <nav className={cn('flex-1 space-y-0.5 overflow-y-auto', collapsed ? 'px-1.5' : 'px-2')} aria-label="Main">
        {MAIN_NAV.map((item) => (
          <SidebarNavLink key={item.to} item={item} collapsed={collapsed} />
        ))}
        {collapsed ? (
          <div className="my-2 border-t border-border/60" />
        ) : (
          <div className="px-3 pb-1 pt-4 text-[11px] font-semibold uppercase tracking-[0.04em] text-muted-foreground/70">
            Settings
          </div>
        )}
        {SETTINGS_NAV.map((item) => (
          <SidebarNavLink
            key={item.to}
            item={item}
            collapsed={collapsed}
            notice={updateAvailable && item.to === '/settings/updates'}
          />
        ))}
      </nav>

      {!collapsed && (
        <div className="mx-2 mb-3 mt-2 rounded-2xl border border-border/60 bg-background/45 px-3 py-2.5">
          <div className="text-[11px] text-muted-foreground">Served by</div>
          <div className="truncate text-[13px] font-medium">{servedBy || 'connecting…'}</div>
          <div className="mt-0.5 flex items-center justify-between gap-2">
            {version && <span className="font-mono text-[11px] text-muted-foreground">v{version.replace(/^v/, '')}</span>}
            <span className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground">
              <span className={cn('size-1.5 rounded-full', live ? 'bg-success' : 'bg-muted-foreground/60')} />
              {live ? 'Live' : 'Polling'}
            </span>
          </div>
        </div>
      )}
    </aside>
  )
}

function MoreSheet({ open, onClose, updateAvailable }: { open: boolean; onClose: () => void; updateAvailable?: boolean }) {
  if (!open) return null
  return (
    <div className="fixed inset-0 z-40 md:hidden" role="presentation">
      <button type="button" className="absolute inset-0 bg-black/28 backdrop-blur-[2px]" aria-label="Dismiss" onClick={onClose} />
      <div
        role="dialog"
        aria-label="More settings"
        className="absolute inset-x-0 bottom-0 max-h-[78%] overflow-auto rounded-t-3xl border border-border/70 bg-card px-4 pb-8 pt-3 shadow-[0_-12px_40px_rgb(15_23_32/0.16)]"
      >
        <div className="mb-3 flex items-center justify-between gap-3">
          <div className="text-[17px] font-semibold tracking-tight">More</div>
          <Button variant="secondary" size="sm" onClick={onClose} aria-label="Close">
            <X className="size-3.5" />
            Done
          </Button>
        </div>
        <div className="mb-2 text-[11px] font-semibold uppercase tracking-[0.04em] text-muted-foreground/70">Settings</div>
        <nav className="space-y-0.5" aria-label="Settings">
          {SETTINGS_NAV.map((item) => {
            const Icon = item.icon
            const notice = updateAvailable && item.to === '/settings/updates'
            return (
              <Link
                key={item.to}
                to={item.to}
                onClick={onClose}
                className={navItemClass(false)}
                aria-label={notice ? `${item.label}, update available` : item.label}
              >
                <Icon className="size-4 shrink-0 opacity-80" />
                <span>{item.short ?? item.label}</span>
                {notice && <UpdateDot />}
              </Link>
            )
          })}
        </nav>
      </div>
    </div>
  )
}

function MobileBottomTabs({ onMore, updateAvailable }: { onMore: () => void; updateAvailable?: boolean }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const settingsOpen = pathname.startsWith('/settings')

  return (
    <nav
      className="ax-dock fixed inset-x-0 bottom-0 z-30 flex pb-[env(safe-area-inset-bottom)] md:hidden"
      aria-label="Primary"
    >
      {MAIN_NAV.map((item) => {
        const Icon = item.icon
        const active = item.exact ? pathname === item.to : pathname === item.to || pathname.startsWith(`${item.to}/`)
        return (
          <Link
            key={item.to}
            to={item.to}
            className={cn(
              'flex flex-1 flex-col items-center gap-0.5 px-1 py-2 text-[10px] transition-colors',
              active ? 'font-semibold text-primary' : 'text-muted-foreground',
            )}
          >
            <Icon className="size-4" />
            <span>{item.short ?? item.label}</span>
          </Link>
        )
      })}
      <button
        type="button"
        onClick={onMore}
        className={cn(
          'flex flex-1 flex-col items-center gap-0.5 px-1 py-2 text-[10px] transition-colors',
          settingsOpen ? 'font-semibold text-primary' : 'text-muted-foreground',
        )}
        aria-label={updateAvailable ? 'More settings, update available' : 'More settings'}
      >
        <span className="relative">
          <Menu className="size-4" />
          {updateAvailable && (
            <span className="absolute -right-1 -top-0.5">
              <UpdateDot />
            </span>
          )}
        </span>
        <span>More</span>
      </button>
    </nav>
  )
}

export function AppLayout() {
  const { user, logout, authDisabled, status: authStatus } = useAuth()
  const { live } = useLiveEvents(authStatus === 'authed')
  const status = useStatus()
  const machines = useMachines()
  const checkUpdates = useCheckUpdates('latest', authStatus === 'authed')
  const updateAvailable = !!checkUpdates.data?.updateAvailable
  const [theme, toggleTheme] = useTheme()
  const [collapsed, toggleCollapsed] = useSidebarCollapsed()
  const [moreOpen, setMoreOpen] = useState(false)
  const nav = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const s = status.data
  const title = chromeTitle(pathname)
  const mainRef = useRef<HTMLElement | null>(null)

  // Status.servedBy is the machine id; prefer the human-readable name in the shell.
  const servedByLabel = (() => {
    const id = s?.servedBy
    if (!id) return undefined
    const match = machines.data?.find((m) => m.id === id)
    return match?.name || id
  })()

  // Collapse the page's large title once content is scrolled, surfacing a
  // compact title in the top bar instead.
  useEffect(() => {
    const el = mainRef.current
    if (!el) return
    const onScroll = () => document.body.classList.toggle('ax-scrolled', el.scrollTop > 40)
    el.addEventListener('scroll', onScroll, { passive: true })
    onScroll()
    return () => {
      el.removeEventListener('scroll', onScroll)
      document.body.classList.remove('ax-scrolled')
    }
  }, [])
  useEffect(() => {
    document.body.classList.remove('ax-scrolled')
  }, [pathname])

  return (
    <div className="flex h-full bg-background">
      <Sidebar
        clusterName={s?.cluster?.name ?? 'cluster'}
        servedBy={servedByLabel}
        version={s?.version}
        live={live}
        collapsed={collapsed}
        onToggle={toggleCollapsed}
        updateAvailable={updateAvailable}
      />
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="ax-glass mx-2.5 mt-2.5 flex shrink-0 items-center gap-2.5 px-3 py-2 md:mx-3.5">
          {/* Compact title surfaces only after the page's large title collapses */}
          <b className="ax-top-title">{title}</b>

          <button
            type="button"
            className="ax-search"
            onClick={() => window.dispatchEvent(new Event(openPaletteEvent))}
            aria-label="Open command palette"
          >
            <Search className="size-4 opacity-70" />
            <span className="hidden sm:inline">Search</span>
            <kbd className="ml-auto hidden rounded border bg-muted/80 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground lg:inline">⌘K</kbd>
          </button>

          <div className="flex-1" />

          <div className="flex shrink-0 items-center gap-2">
            <HealthPill status={s} machines={machines.data} />
            {pathname === '/' && (
              <>
                <Button variant="secondary" size="sm" className="hidden sm:inline-flex" asChild>
                  <Link to="/cluster/add"><Server className="size-3.5" />Add machine</Link>
                </Button>
                <Button size="sm" className="hidden sm:inline-flex" asChild>
                  <Link to="/projects"><Plus className="size-3.5" />New project</Link>
                </Button>
              </>
            )}
            {isMock && <Badge tone="warning">mock</Badge>}
            <Button variant="ghost" size="icon" onClick={toggleTheme} aria-label="Toggle theme">
              {theme === 'dark' ? <Sun /> : <Moon />}
            </Button>
            {user ? (
              <div className="flex items-center gap-2">
                <div className="hidden text-right text-xs leading-tight lg:block">
                  <div className="font-semibold tracking-tight">{user.name || user.email}</div>
                  <div className="text-muted-foreground">{user.email}</div>
                </div>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label="Sign out"
                  onClick={async () => {
                    await logout()
                    void nav({ to: '/login' })
                  }}
                >
                  <LogOut />
                </Button>
              </div>
            ) : (
              authDisabled && <Badge title="AuthService is not available on this node; access is network-trusted">no auth</Badge>
            )}
          </div>
        </header>
        <main ref={mainRef} className="min-h-0 flex-1 overflow-auto pb-[4.25rem] md:pb-0">
          <Outlet />
        </main>
      </div>
      <MobileBottomTabs onMore={() => setMoreOpen(true)} updateAvailable={updateAvailable} />
      <MoreSheet open={moreOpen} onClose={() => setMoreOpen(false)} updateAvailable={updateAvailable} />
      <CommandPalette />
    </div>
  )
}

/**
 * Page heading. Renders as a large title that collapses into the top bar
 * once the page content is scrolled (see `.ax-large-title`).
 */
export function PageHeader({
  title,
  description,
  actions,
}: {
  title: string
  description?: string
  actions?: ReactNode
}) {
  return (
    <div className="ax-large-title mb-2">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-[1.75rem] font-bold leading-tight tracking-[-0.03em]">{title}</h1>
          {description && (
            <p className="mt-1 max-w-2xl text-sm leading-relaxed text-muted-foreground">{description}</p>
          )}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
    </div>
  )
}

export function SectionLabel({ children }: { children: ReactNode }) {
  return <h2 className="mb-2 text-[11px] font-semibold uppercase tracking-[0.07em] text-muted-foreground">{children}</h2>
}

export function Page({ children, wide }: { children: ReactNode; wide?: boolean }) {
  return <div className={cn('ax-enter mx-auto p-4 md:p-5', wide ? 'max-w-6xl' : 'max-w-4xl')}>{children}</div>
}
