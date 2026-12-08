import { timestampDate } from '@bufbuild/protobuf/wkt'
import type { Repository } from '@/gen/aetherix/v1/github_pb'

/** Case-insensitive match of whitespace-separated terms against owner/name. */
export function repoMatches(repo: Repository, query: string): boolean {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (!terms.length) return true
  const name = repo.fullName.toLowerCase()
  return terms.every((term) => name.includes(term))
}

export function filterRepositories(repos: readonly Repository[], query: string): Repository[] {
  const q = query.trim()
  return q ? repos.filter((r) => repoMatches(r, q)) : [...repos]
}

function activityMs(repo: Repository): number {
  return repo.lastActivity ? timestampDate(repo.lastActivity).getTime() : 0
}

/** Newest push first; repositories without activity last, ties by name. */
export function sortRepositoriesByActivity(repos: readonly Repository[]): Repository[] {
  return [...repos].sort((a, b) => {
    const delta = activityMs(b) - activityMs(a)
    return delta !== 0 ? delta : a.fullName.localeCompare(b.fullName)
  })
}
