import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { Code, ConnectError } from '@connectrpc/connect'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { setApiForTests, type Clients } from '@/lib/api'
import { GitHubBranchPicker } from './github-branch-picker'

const listBranches = vi.fn()

function renderPicker(ui: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>)
}

beforeEach(() => {
  listBranches.mockReset()
  setApiForTests({ github: { listBranches } as unknown as Clients['github'] })
})

describe('GitHubBranchPicker', () => {
  it('lists branches from GitHub in a searchable dropdown', async () => {
    listBranches.mockResolvedValue({ branches: ['main', 'develop', 'feature/search'] })
    renderPicker(<GitHubBranchPicker repo="acme/shop-api" installationId={1n} value="develop" onChange={() => {}} />)

    const trigger = await screen.findByRole('combobox', { name: 'Branch' })
    expect(trigger).toHaveValue('develop')
    fireEvent.click(trigger)
    const list = await screen.findByRole('listbox', { name: 'Branch' })
    expect(within(list).getAllByRole('option').map((o) => o.textContent?.trim())).toEqual(['main', 'develop', 'feature/search'])
    expect(listBranches).toHaveBeenCalledWith({ installationId: 1n, repo: 'acme/shop-api' })
  })

  it('keeps the current value when the server list omits it', async () => {
    listBranches.mockResolvedValue({ branches: ['main', 'develop'] })
    renderPicker(<GitHubBranchPicker repo="acme/shop-api" installationId={1n} value="release/1.2" onChange={() => {}} />)

    const trigger = await screen.findByRole('combobox', { name: 'Branch' })
    expect(trigger).toHaveValue('release/1.2')
    fireEvent.click(trigger)
    const list = await screen.findByRole('listbox', { name: 'Branch' })
    expect(within(list).getAllByRole('option').map((o) => o.textContent?.trim())).toEqual(['main', 'develop', 'release/1.2'])
  })

  it('reports the selected branch', async () => {
    listBranches.mockResolvedValue({ branches: ['main', 'develop'] })
    const onChange = vi.fn()
    renderPicker(<GitHubBranchPicker repo="acme/shop-api" installationId={1n} value="main" onChange={onChange} />)

    fireEvent.click(await screen.findByRole('combobox', { name: 'Branch' }))
    fireEvent.click(await screen.findByRole('option', { name: 'develop' }))
    expect(onChange).toHaveBeenCalledWith('develop')
  })

  it('falls back to a text input without a repository or installation', () => {
    const onChange = vi.fn()
    renderPicker(<GitHubBranchPicker repo="" installationId={undefined} value="main" onChange={onChange} />)

    const input = screen.getByRole('textbox', { name: 'Branch' })
    expect(input).toBeEnabled()
    expect(input).toHaveValue('main')
    expect(listBranches).not.toHaveBeenCalled()

    fireEvent.change(input, { target: { value: 'release' } })
    expect(onChange).toHaveBeenCalledWith('release')
  })

  it('falls back when the RPC is unimplemented', async () => {
    listBranches.mockRejectedValue(new ConnectError('unknown method ListBranches', Code.Unimplemented))
    renderPicker(<GitHubBranchPicker repo="acme/shop-api" installationId={1n} value="main" onChange={() => {}} />)

    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Branch' })).toBeEnabled())
    expect(listBranches).toHaveBeenCalled()
  })

  it('falls back when the RPC fails', async () => {
    listBranches.mockRejectedValue(new Error('github is down'))
    renderPicker(<GitHubBranchPicker repo="acme/shop-api" installationId={1n} value="main" onChange={() => {}} />)

    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Branch' })).toBeEnabled())
  })

  it('falls back when the repository has no branches', async () => {
    listBranches.mockResolvedValue({ branches: [] })
    renderPicker(<GitHubBranchPicker repo="acme/empty" installationId={1n} value="main" onChange={() => {}} />)

    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Branch' })).toBeEnabled())
  })
})
