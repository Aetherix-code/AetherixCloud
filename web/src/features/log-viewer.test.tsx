import { act, render, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import type { LogEntry } from '@/gen/aetherix/v1/log_pb'
import { LogEntrySchema } from '@/gen/aetherix/v1/log_pb'
import { LogViewer } from './log-viewer'

const entry = (line: string, stream = 'stdout', at = new Date()): LogEntry =>
  create(LogEntrySchema, {
    time: timestampFromDate(at),
    replicaId: 'rep_a',
    machineId: 'mch_nyc01',
    stream,
    line,
    deploymentId: 'dep_web_3',
  })

const emitAll = (entries: LogEntry[]) => async (emit: (e: LogEntry) => void) => {
  for (const e of entries) emit(e)
}

describe('LogViewer', () => {
  it('renders timestamped rows with stream badge and replica chip', async () => {
    const now = new Date()
    render(
      <LogViewer
        open={emitAll([entry('POST /api/cart 201', 'stdout', now), entry('WARN slow query', 'stderr', now)])}
        deps={[]}
      />,
    )
    const rows = await screen.findAllByTestId('log-line')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent(/^\d{2}:\d{2}:\d{2}\.\d{3}/)
    expect(rows[0]).toHaveTextContent('POST /api/cart 201')
    expect(within(rows[0]).getByText('stdout')).toBeInTheDocument()
    expect(within(rows[0]).getByText('a')).toBeInTheDocument()
    expect(within(rows[1]).getByText('stderr')).toBeInTheDocument()
    // 2 lines buffered, snapshot reached its end.
    expect(screen.getByTestId('log-count')).toHaveTextContent('2 lines')
    await screen.findByText('Snapshot · end of retained logs')
  })

  it('tints warning and error rows and contains each line', async () => {
    render(<LogViewer open={emitAll([entry('GET /healthz 200'), entry('WARN disk almost full'), entry('ERROR upstream timeout')])} deps={[]} />)
    const rows = await screen.findAllByTestId('log-line')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveAttribute('data-severity', 'normal')
    expect(rows[1]).toHaveAttribute('data-severity', 'warning')
    expect(rows[2]).toHaveAttribute('data-severity', 'error')
    expect(rows[0]).toHaveClass('rounded-md', 'border')
    expect(rows[1].className).toContain('bg-warning/10')
    expect(rows[2].className).toContain('bg-destructive/10')
  })

  it('highlights every match of the active query', async () => {
    render(<LogViewer open={emitAll([entry('POST /api/cart 201 cart')])} deps={[]} highlight="cart" />)
    const row = (await screen.findAllByTestId('log-line'))[0]
    const marks = row.querySelectorAll('mark')
    expect(marks).toHaveLength(2)
    expect(marks[0]).toHaveTextContent('cart')
  })

  it('caps the buffer at the newest lines', async () => {
    const entries = ['one', 'two', 'three', 'four', 'five'].map((line) => entry(line))
    render(<LogViewer open={emitAll(entries)} deps={[]} cap={3} />)
    const rows = await screen.findAllByTestId('log-line')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('three')
    expect(rows[2]).toHaveTextContent('five')
    expect(screen.getByTestId('log-count')).toHaveTextContent('3 lines')
  })

  it('shows an empty state when a snapshot has no output', async () => {
    render(<LogViewer open={emitAll([])} deps={[]} emptyTitle="No retained output" emptyHint="Nothing archived." />)
    expect(await screen.findByText('No retained output')).toBeInTheDocument()
    expect(screen.getByText('Nothing archived.')).toBeInTheDocument()
  })

  it('surfaces stream errors', async () => {
    const open = async () => {
      throw new Error('connection reset')
    }
    render(<LogViewer open={open} deps={[]} />)
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('connection reset')
    await screen.findByText('Stream error')
  })

  it('pauses following and counts new lines, then resumes on Follow', async () => {
    let push: ((e: LogEntry) => void) | undefined
    const open = async (emit: (e: LogEntry) => void) => {
      push = emit
    }
    render(<LogViewer open={open} deps={[]} live />)
    await screen.findByRole('button', { name: 'Pause log follow' })
    await act(async () => {
      push?.(entry('before pause'))
      await new Promise((r) => setTimeout(r, 80))
    })
    expect(await screen.findByText('before pause')).toBeInTheDocument()

    await act(async () => {
      screen.getByRole('button', { name: 'Pause log follow' }).click()
    })
    const follow = await screen.findByRole('button', { name: 'Follow logs' })
    await act(async () => {
      push?.(entry('while paused'))
      await new Promise((r) => setTimeout(r, 80))
    })
    await waitFor(() => expect(follow).toHaveTextContent('1 new'))
    await act(async () => follow.click())
    expect(screen.getByRole('button', { name: 'Pause log follow' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pause log follow' }).textContent).not.toContain('new')
  })

  it('clears buffered lines', async () => {
    render(<LogViewer open={emitAll([entry('to be cleared')])} deps={[]} emptyTitle="No log output yet" />)
    await screen.findByText('to be cleared')
    await act(async () => {
      screen.getByRole('button', { name: 'Clear logs' }).click()
    })
    expect(screen.queryByText('to be cleared')).not.toBeInTheDocument()
    expect(screen.getByText('No log output yet')).toBeInTheDocument()
  })
})
