import * as React from 'react'
import * as T from '@radix-ui/react-tabs'
import { cn } from '@/lib/utils'

export const Tabs = T.Root
export const TabsContent = T.Content

/** Pill-style segmented control with a sliding selection thumb.
 *  `self-start` keeps it content-sized instead of stretching as a flex-column item. */
export function TabsList({ className, children, ...p }: React.ComponentProps<typeof T.List>) {
  const ref = React.useRef<HTMLDivElement>(null)
  const [thumb, setThumb] = React.useState({ x: 0, w: 0, ready: false })

  React.useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const active = el.querySelector<HTMLElement>('[data-state="active"]')
      if (active) setThumb({ x: active.offsetLeft, w: active.offsetWidth, ready: true })
    }
    measure()
    const mo = new MutationObserver(measure)
    mo.observe(el, { attributes: true, subtree: true, attributeFilter: ['data-state'] })
    window.addEventListener('resize', measure)
    return () => {
      mo.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [])

  return (
    <T.List ref={ref} className={cn('ax-seg self-start', className)} {...p}>
      <span
        aria-hidden
        className="ax-seg-thumb"
        style={{ transform: `translateX(${thumb.x}px)`, width: thumb.w, opacity: thumb.ready ? 1 : 0 }}
      />
      {children}
    </T.List>
  )
}

export function TabsTrigger({ className, ...p }: React.ComponentProps<typeof T.Trigger>) {
  return (
    <T.Trigger
      className={cn(
        'relative z-[1] shrink-0 cursor-pointer rounded-full px-3.5 py-1.5 text-[13px] font-semibold',
        'text-muted-foreground transition-colors duration-150 hover:text-foreground data-[state=active]:text-foreground',
        className,
      )}
      {...p}
    />
  )
}