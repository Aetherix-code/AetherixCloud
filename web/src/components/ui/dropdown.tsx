import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export type DropdownOption = {
  value: string
  label: string
  /** Secondary text shown on the right of the option row. */
  meta?: string
  /** Optional icon shown before the label. */
  icon?: ReactNode
  /** Extra text used by the filter. */
  keywords?: string
}

/**
 * Searchable dropdown styled like the GitHub repository picker. It uses a text
 * input as its trigger so keyboard users can type to filter immediately.
 */
export function SearchSelect({ value, options, onChange, id, ariaLabel, placeholder = 'Select…', icon, disabled, autoFocus, emptyText = 'No matches', className }: {
  value: string
  options: readonly DropdownOption[]
  onChange: (value: string) => void
  id?: string
  ariaLabel: string
  placeholder?: string
  icon?: ReactNode
  disabled?: boolean
  autoFocus?: boolean
  emptyText?: string
  className?: string
}) {
  const listId = useId()
  const rootRef = useRef<HTMLDivElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const [rect, setRect] = useState<DOMRect | null>(null)

  const selected = useMemo(() => options.find((o) => o.value === value), [options, value])
  const matches = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter((o) => `${o.label} ${o.keywords ?? ''}`.toLowerCase().includes(q))
  }, [options, query])
  const activeIndex = matches.length ? Math.min(active, matches.length - 1) : 0

  useEffect(() => {
    if (!open) return
    const onPointerDown = (e: PointerEvent) => {
      if (!rootRef.current?.contains(e.target as Node) && !menuRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown)
    return () => document.removeEventListener('pointerdown', onPointerDown)
  }, [open])

  // The menu is portalled so it is not clipped by a scrollable Card. Track the
  // trigger while open (scrolling, resizing).
  useLayoutEffect(() => {
    if (!open) return
    const measure = () => {
      const el = rootRef.current
      if (el) setRect(el.getBoundingClientRect())
    }
    measure()
    window.addEventListener('resize', measure)
    window.addEventListener('scroll', measure, true)
    return () => {
      window.removeEventListener('resize', measure)
      window.removeEventListener('scroll', measure, true)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    listRef.current?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`)?.scrollIntoView?.({ block: 'nearest' })
  }, [open, activeIndex])

  const openPicker = () => {
    if (disabled || open) return
    setOpen(true)
    setQuery('')
    const idx = options.findIndex((o) => o.value === value)
    setActive(idx < 0 ? 0 : idx)
  }
  const choose = (next: DropdownOption) => {
    onChange(next.value)
    setOpen(false)
    setQuery('')
  }
  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (!open) openPicker()
      else setActive((i) => Math.min(i + 1, matches.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      if (open) setActive((i) => Math.max(i - 1, 0))
    } else if (e.key === 'Enter') {
      if (open && matches[activeIndex]) {
        e.preventDefault()
        choose(matches[activeIndex])
      }
    } else if (e.key === 'Escape' && open) {
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
      setQuery('')
    }
  }

  return (
    <div ref={rootRef} className="relative">
      {icon && (
        <span className="pointer-events-none absolute left-2.5 top-1/2 flex size-3.5 -translate-y-1/2 items-center justify-center text-muted-foreground">
          {icon}
        </span>
      )}
      <Input
        id={id}
        role="combobox"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-controls={open && matches.length ? listId : undefined}
        aria-autocomplete="list"
        aria-activedescendant={open && matches.length ? `${listId}-${activeIndex}` : undefined}
        autoComplete="off"
        autoFocus={autoFocus}
        spellCheck={false}
        disabled={disabled}
        value={open ? query : selected?.label ?? value}
        placeholder={open ? `Search ${ariaLabel.toLowerCase()}…` : placeholder}
        className={cn(icon && 'pl-8', 'pr-8', className)}
        onChange={(e) => {
          setQuery(e.target.value)
          setActive(0)
          if (!open) setOpen(true)
        }}
        onFocus={openPicker}
        onClick={openPicker}
        onBlur={(e) => {
          if (!rootRef.current?.contains(e.relatedTarget as Node)) setOpen(false)
        }}
        onKeyDown={onKeyDown}
      />
      <ChevronDown className={cn('pointer-events-none absolute right-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground transition-transform', open && 'rotate-180')} />

      {open && rect && createPortal(
        <div
          ref={menuRef}
          className="pointer-events-auto fixed z-[70] overflow-hidden rounded-lg border bg-card shadow-[var(--shadow-soft)]"
          style={{ left: rect.left, top: rect.bottom + 4, width: rect.width }}
        >
          <div className="flex items-center justify-between gap-3 border-b px-3 py-1.5 text-[11px] text-muted-foreground">
            <span>{query.trim() ? `${matches.length} of ${options.length}` : options.length} {options.length === 1 ? 'option' : 'options'}</span>
            <span className="truncate">{ariaLabel}</span>
          </div>
          {matches.length ? (
            <ul ref={listRef} id={listId} role="listbox" aria-label={ariaLabel} className="max-h-64 overflow-y-auto py-1">
              {matches.map((o, i) => {
                const isSelected = o.value === value
                const isActive = i === activeIndex
                return (
                  <li
                    key={o.value}
                    id={`${listId}-${i}`}
                    data-index={i}
                    role="option"
                    aria-selected={isSelected}
                    title={o.label}
                    className={cn('flex cursor-pointer items-center gap-2 px-3 py-2', isActive ? 'bg-accent' : 'hover:bg-muted/60')}
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => choose(o)}
                    onMouseEnter={() => setActive(i)}
                  >
                    {o.icon && <span className="shrink-0 text-muted-foreground">{o.icon}</span>}
                    <span className="min-w-0 flex-1 truncate font-mono text-xs">{o.label}</span>
                    {o.meta && <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">{o.meta}</span>}
                    <Check className={cn('size-3.5 shrink-0', isSelected ? 'text-primary' : 'opacity-0')} aria-hidden />
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="px-3 py-6 text-center text-sm text-muted-foreground">{emptyText}</p>
          )}
        </div>,
        rootRef.current?.closest('[role="dialog"]') ?? document.body,
      )}
    </div>
  )
}
