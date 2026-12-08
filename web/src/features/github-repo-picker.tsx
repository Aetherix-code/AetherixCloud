import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { Check, ChevronDown, Lock, Search } from 'lucide-react'
import type { Repository } from '@/gen/aetherix/v1/github_pb'
import { filterRepositories, sortRepositoriesByActivity } from '@/lib/github-repos'
import { cn, timeAgo } from '@/lib/utils'
import { Input } from '@/components/ui/input'

export function GitHubRepoPicker({ repositories, value, onChange, id, autoFocus }: {
  repositories: readonly Repository[]
  value: string
  onChange: (repo: Repository) => void
  id?: string
  autoFocus?: boolean
}) {
  const listId = useId()
  const rootRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)

  const sorted = useMemo(() => sortRepositoriesByActivity(repositories), [repositories])
  const matches = useMemo(() => filterRepositories(sorted, query), [sorted, query])
  const selected = useMemo(() => sorted.find((r) => r.fullName === value), [sorted, value])
  const activeIndex = matches.length ? Math.min(active, matches.length - 1) : 0

  useEffect(() => {
    if (!open) return
    const onPointerDown = (e: PointerEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown)
    return () => document.removeEventListener('pointerdown', onPointerDown)
  }, [open])

  useEffect(() => {
    if (!open) return
    listRef.current?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`)?.scrollIntoView?.({ block: 'nearest' })
  }, [open, activeIndex])

  const openPicker = () => {
    if (open) return
    setOpen(true)
    setQuery('')
    const idx = sorted.findIndex((r) => r.fullName === value)
    setActive(idx < 0 ? 0 : idx)
  }

  const choose = (repo: Repository) => {
    onChange(repo)
    setOpen(false)
    setQuery('')
  }

  const setSearch = (next: string) => {
    setQuery(next)
    setActive(0)
  }

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (!open) openPicker()
      else setActive((i) => Math.min(i + 1, matches.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActive((i) => Math.max(i - 1, 0))
    } else if (e.key === 'Enter') {
      if (open && matches[activeIndex]) {
        e.preventDefault()
        choose(matches[activeIndex])
      }
    } else if (e.key === 'Escape' && open) {
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
      setSearch('')
    }
  }

  return (
    <div ref={rootRef} className="relative">
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input
        id={id}
        role="combobox"
        aria-label="Repository"
        aria-expanded={open}
        aria-controls={open && matches.length ? listId : undefined}
        aria-autocomplete="list"
        aria-activedescendant={open && matches.length ? `${listId}-${activeIndex}` : undefined}
        autoComplete="off"
        autoFocus={autoFocus}
        spellCheck={false}
        value={open ? query : selected?.fullName ?? ''}
        placeholder="Search repositories…"
        className="pr-8 pl-8 font-mono text-xs"
        onChange={(e) => setSearch(e.target.value)}
        onFocus={openPicker}
        onClick={openPicker}
        onBlur={(e) => {
          if (!rootRef.current?.contains(e.relatedTarget as Node)) setOpen(false)
        }}
        onKeyDown={onKeyDown}
      />
      <ChevronDown className={cn('pointer-events-none absolute right-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground transition-transform', open && 'rotate-180')} />

      {open && (
        <div className="absolute inset-x-0 top-[calc(100%+4px)] z-30 overflow-hidden rounded-lg border bg-card shadow-[var(--shadow-soft)]">
          <div className="flex items-center justify-between gap-3 border-b px-3 py-1.5 text-[11px] text-muted-foreground">
            <span>{query.trim() ? `${matches.length} of ${sorted.length}` : sorted.length} {sorted.length === 1 ? 'repository' : 'repositories'}</span>
            <span>Last activity</span>
          </div>
          {matches.length ? (
            <ul ref={listRef} id={listId} role="listbox" aria-label="Repositories" className="max-h-64 overflow-y-auto py-1">
              {matches.map((r, i) => {
                const slash = r.fullName.indexOf('/')
                const isSelected = r.fullName === selected?.fullName
                const isActive = i === activeIndex
                return (
                  <li
                    key={r.fullName}
                    id={`${listId}-${i}`}
                    data-index={i}
                    role="option"
                    aria-selected={isSelected}
                    title={r.fullName}
                    className={cn('flex cursor-pointer items-center gap-2 px-3 py-2', isActive ? 'bg-accent' : 'hover:bg-muted/60')}
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => choose(r)}
                    onMouseEnter={() => setActive(i)}
                  >
                    <span className="min-w-0 flex-1 truncate font-mono text-xs">
                      {slash > 0 ? (
                        <>
                          <span className="text-muted-foreground">{r.fullName.slice(0, slash + 1)}</span>
                          {r.fullName.slice(slash + 1)}
                        </>
                      ) : r.fullName}
                    </span>
                    {r.private && (
                      <>
                        <Lock className="size-3 shrink-0 text-muted-foreground" aria-hidden />
                        <span className="sr-only">private</span>
                      </>
                    )}
                    <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">{r.lastActivity ? timeAgo(r.lastActivity) : 'no pushes'}</span>
                    <Check className={cn('size-3.5 shrink-0', isSelected ? 'text-primary' : 'opacity-0')} aria-hidden />
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="px-3 py-6 text-center text-sm text-muted-foreground">No repositories match “{query.trim()}”.</p>
          )}
        </div>
      )}
    </div>
  )
}
