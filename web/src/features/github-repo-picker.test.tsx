import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { RepositorySchema, type Repository } from '@/gen/aetherix/v1/github_pb'
import { GitHubRepoPicker } from './github-repo-picker'

const repo = (fullName: string, iso?: string): Repository =>
  create(RepositorySchema, {
    fullName,
    defaultBranch: 'main',
    private: fullName === 'acme/private-api',
    installationId: 1n,
    lastActivity: iso ? timestampFromDate(new Date(iso)) : undefined,
  })

const repos = [
  repo('acme/shop-web', '2024-01-01T00:00:00Z'),
  repo('acme/shop-api', '2026-01-01T00:00:00Z'),
  repo('acme/private-api', '2025-01-01T00:00:00Z'),
]

describe('GitHubRepoPicker', () => {
  it('lists repositories newest activity first', () => {
    render(<GitHubRepoPicker repositories={repos} value="" onChange={() => {}} />)
    fireEvent.focus(screen.getByRole('combobox'))
    const options = screen.getAllByRole('option')
    expect(options.map((o) => o.getAttribute('title'))).toEqual(['acme/shop-api', 'acme/private-api', 'acme/shop-web'])
  })

  it('filters inline as the user types', () => {
    render(<GitHubRepoPicker repositories={repos} value="" onChange={() => {}} />)
    const input = screen.getByRole('combobox')
    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: 'shop' } })
    expect(screen.getAllByRole('option').map((o) => o.getAttribute('title'))).toEqual(['acme/shop-api', 'acme/shop-web'])

    fireEvent.change(input, { target: { value: 'private' } })
    expect(screen.getAllByRole('option').map((o) => o.getAttribute('title'))).toEqual(['acme/private-api'])

    fireEvent.change(input, { target: { value: 'nope' } })
    expect(screen.queryAllByRole('option')).toHaveLength(0)
    expect(screen.getByText(/No repositories match/)).toBeInTheDocument()
  })

  it('selects with the keyboard and closes', () => {
    const onChange = vi.fn()
    render(<GitHubRepoPicker repositories={repos} value="" onChange={onChange} />)
    const input = screen.getByRole('combobox')
    fireEvent.focus(input)
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ fullName: 'acme/private-api' }))
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('reopens on click after a selection', () => {
    const onChange = vi.fn()
    render(<GitHubRepoPicker repositories={repos} value="acme/shop-web" onChange={onChange} />)
    const input = screen.getByRole('combobox')
    fireEvent.click(input)
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: /acme\/shop-web/ })).toHaveAttribute('aria-selected', 'true')
  })
})
