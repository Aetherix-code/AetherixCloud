import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { MachineSchema, MachineState, type Machine } from '@/gen/aetherix/v1/types_pb'
import { DaemonUsageCard } from './daemon-usage'

const machine = (id: string, name: string, state: MachineState, daemon?: { cpuMillis: bigint; memoryBytes: bigint }): Machine =>
  create(MachineSchema, {
    id,
    name,
    state,
    capacity: { cpuMillis: 4000n, memoryBytes: 16n * 1024n ** 3n },
    daemon,
    agentVersion: 'v0.4.1',
    lastSeen: timestampFromDate(new Date()),
  })

describe('DaemonUsageCard', () => {
  const machines = [
    machine('m1', 'node-1', MachineState.UP, { cpuMillis: 42n, memoryBytes: 128n * 1024n * 1024n }),
    machine('m2', 'node-2', MachineState.DOWN, { cpuMillis: 10n, memoryBytes: 50n * 1024n * 1024n }),
    machine('m3', 'node-3', MachineState.UP),
  ]

  it('shows per-node daemon usage and totals, hiding down/stale nodes', () => {
    render(<DaemonUsageCard machines={machines} />)
    const table = screen.getByRole('table', { name: 'aetherixd process usage' })
    const rows = within(table).getAllByRole('row')
    expect(rows).toHaveLength(4) // header + 3 nodes
    expect(within(rows[1]).getByText('node-1')).toBeInTheDocument()
    expect(within(rows[1]).getByText('42m')).toBeInTheDocument()
    expect(within(rows[1]).getByText('128 MiB')).toBeInTheDocument()
    expect(within(rows[1]).getAllByText('1% of node')).toHaveLength(2)
    expect(screen.getByText('42m · 128 MiB')).toBeInTheDocument()
    expect(screen.getByText('1 of 3 nodes reporting')).toBeInTheDocument()
    expect(screen.getAllByText('—')).toHaveLength(4)
  })

  it('renders nothing without machines', () => {
    const { container } = render(<DaemonUsageCard machines={[]} />)
    expect(container).toBeEmptyDOMElement()
  })
})
