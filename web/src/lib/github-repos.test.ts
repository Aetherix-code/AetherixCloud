import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import { RepositorySchema, type Repository } from '@/gen/aetherix/v1/github_pb'
import { filterRepositories, repoMatches, sortRepositoriesByActivity } from './github-repos'

const repo = (fullName: string, iso?: string): Repository =>
  create(RepositorySchema, {
    fullName,
    defaultBranch: 'main',
    private: false,
    installationId: 1n,
    lastActivity: iso ? timestampFromDate(new Date(iso)) : undefined,
  })

describe('github repo search', () => {
  it('matches owner and name case-insensitively', () => {
    const r = repo('acme/Shop-Web')
    expect(repoMatches(r, 'shop')).toBe(true)
    expect(repoMatches(r, 'ACME/SHOP-WEB')).toBe(true)
    expect(repoMatches(r, 'nope')).toBe(false)
  })

  it('matches every whitespace-separated term in any order', () => {
    const r = repo('acme/shop-web')
    expect(repoMatches(r, 'web shop')).toBe(true)
    expect(repoMatches(r, 'shop api')).toBe(false)
  })

  it('returns a copy for blank queries and filters otherwise', () => {
    const all = [repo('acme/web'), repo('acme/api'), repo('other/web')]
    const blank = filterRepositories(all, '   ')
    expect(blank).not.toBe(all)
    expect(blank).toHaveLength(3)
    expect(filterRepositories(all, 'acme').map((r) => r.fullName)).toEqual(['acme/web', 'acme/api'])
  })
})

describe('github repo sorting', () => {
  it('orders by last activity, newest first', () => {
    const sorted = sortRepositoriesByActivity([
      repo('acme/stale', '2024-01-01T00:00:00Z'),
      repo('acme/fresh', '2026-01-01T00:00:00Z'),
      repo('acme/mid', '2025-06-01T00:00:00Z'),
    ])
    expect(sorted.map((r) => r.fullName)).toEqual(['acme/fresh', 'acme/mid', 'acme/stale'])
  })

  it('puts repositories without activity last and breaks ties by name', () => {
    const sorted = sortRepositoriesByActivity([
      repo('acme/zeta'),
      repo('acme/beta', '2025-01-01T00:00:00Z'),
      repo('acme/alpha', '2025-01-01T00:00:00Z'),
      repo('acme/gamma'),
    ])
    expect(sorted.map((r) => r.fullName)).toEqual(['acme/alpha', 'acme/beta', 'acme/gamma', 'acme/zeta'])
  })

  it('does not mutate the input', () => {
    const all = [repo('acme/old', '2024-01-01T00:00:00Z'), repo('acme/new', '2026-01-01T00:00:00Z')]
    const sorted = sortRepositoriesByActivity(all)
    expect(sorted).not.toBe(all)
    expect(all.map((r) => r.fullName)).toEqual(['acme/old', 'acme/new'])
  })
})
