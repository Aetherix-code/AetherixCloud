import * as React from 'react'
import * as D from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'

export const Dialog = D.Root
export const DialogTrigger = D.Trigger
export const DialogClose = D.Close

/** Bottom sheet on small screens, centered glass card on larger ones. */
export function DialogContent({ className, children, ...p }: React.ComponentProps<typeof D.Content>) {
  return (
    <D.Portal>
      <D.Overlay className="fixed inset-0 z-50 bg-black/45 backdrop-blur-[3px]" />
      <D.Content className={cn('ax-sheet focus:outline-none', className)} {...p}>
        {/* Sheet grabber (mobile only) */}
        <div className="mx-auto mb-3 h-1.5 w-10 shrink-0 rounded-full bg-muted-foreground/30 sm:hidden" aria-hidden />
        {children}
        <D.Close className="absolute right-3 top-3 cursor-pointer rounded-full p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground" aria-label="Close">
          <X className="size-4" />
        </D.Close>
      </D.Content>
    </D.Portal>
  )
}
export function DialogHeader({ title, description }: { title: string; description?: string }) {
  return (
    <div className="mb-4 space-y-1.5 pr-8">
      <D.Title className="text-[17px] font-bold tracking-tight">{title}</D.Title>
      <D.Description className="text-sm leading-relaxed text-muted-foreground">{description ?? ' '}</D.Description>
    </div>
  )
}