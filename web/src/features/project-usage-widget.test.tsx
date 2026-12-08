import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { ProjectUsage } from '@/lib/extras'
import { ProjectUsageWidget } from './project-usage-widget'

const usage: ProjectUsage = {
  project_id: 'prj_shop',
  cpu_percent: 163.3,
  memory_bytes: 1_299_227_607, // ~1.21 GiB
  cpu_history: [120, 130, 150, 140, 160, 155, 163.3],
  memory_history: [1.0e9, 1.05e9, 1.1e9, 1.15e9, 1.2e9, 1.25e9, 1_299_227_607],
  times: [1, 2, 3, 4, 5, 6, 7],
  replicas: 6,
  sampled_at: 7,
}

describe('ProjectUsageWidget', () => {
  it('shows live values, cluster shares and sparklines', () => {
    const { container } = render(<ProjectUsageWidget usage={usage} serviceCount={5} cpuTotal={8000} memoryTotal={34_359_738_368} />)
    expect(screen.getByRole('group', { name: 'Project resource usage' })).toBeInTheDocument()
    expect(screen.getByText('resources')).toBeInTheDocument()
    expect(screen.getByText('live · 60s')).toBeInTheDocument()
    expect(screen.getByText(/1\.6/)).toBeInTheDocument()
    expect(screen.getByText(/1\.2/)).toBeInTheDocument()
    expect(screen.getByText('20%')).toHaveAttribute('title', '20% of cluster')
    expect(screen.getByText('4%')).toHaveAttribute('title', '4% of cluster')
    expect(container.querySelectorAll('svg')).toHaveLength(2)
  })

  it('shows an idle state when no replica is sampled', () => {
    render(<ProjectUsageWidget usage={{ ...usage, replicas: 0, cpu_percent: 0, memory_bytes: 0 }} serviceCount={5} cpuTotal={8000} memoryTotal={8000} />)
    expect(screen.getByText('idle')).toBeInTheDocument()
    expect(screen.queryByText('live · 60s')).not.toBeInTheDocument()
    expect(screen.getAllByText('0%')).toHaveLength(2)
  })

  it('shows a waiting state before the first sample', () => {
    render(<ProjectUsageWidget serviceCount={2} cpuTotal={8000} memoryTotal={8000} />)
    expect(screen.getByText('waiting for samples')).toBeInTheDocument()
    expect(screen.getAllByText('—')).toHaveLength(4)
  })

  it('renders an empty project as idle', () => {
    render(<ProjectUsageWidget serviceCount={0} cpuTotal={8000} memoryTotal={8000} />)
    expect(screen.getByText('idle')).toBeInTheDocument()
  })
})
