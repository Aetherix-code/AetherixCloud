import { useId } from 'react'
import { useQuery } from '@tanstack/react-query'
import { GitBranch } from 'lucide-react'
import { api, orUnimplemented } from '@/lib/api'
import { SearchSelect } from '@/components/ui/dropdown'
import { Input } from '@/components/ui/input'

/**
 * Branch picker for a GitHub-backed service.
 *
 * Lists branches for `repo` through `GitHubService.ListBranches` and renders a
 * native Select. It degrades to the manual text Input when the repository or
 * installation is unknown, the RPC fails (including Unimplemented on older
 * clusters), or the repository has no branches yet. The current value is always
 * kept as an option, so a saved branch that the server no longer returns (e.g.
 * a deleted branch, or a paginated list) cannot be silently changed.
 */
export function GitHubBranchPicker({ repo, installationId, value, onChange, id, disabled }: {
  /** "owner/name"; empty while no repository is selected. */
  repo: string
  installationId?: bigint | undefined
  value: string
  onChange: (branch: string) => void
  id?: string
  disabled?: boolean
}) {
  const autoId = useId()
  const canFetch = !!repo.trim() && !!installationId && installationId > 0n
  const branches = useQuery({
    // bigint is not JSON-serializable, so hash the query key on its decimal form.
    queryKey: ['github', 'branches', repo, installationId?.toString() ?? ''],
    queryFn: () => orUnimplemented(
      api.github.listBranches({ installationId: installationId!, repo }).then((r) => r.branches),
      null,
    ),
    enabled: canFetch,
    retry: false,
    staleTime: 60_000,
  })

  const options = (() => {
    const list = branches.data ?? []
    return value && !list.includes(value) ? [...list, value] : list
  })()

  if (canFetch && branches.isPending) {
    return <Input id={id ?? autoId} value={value} disabled placeholder="Loading branches…" aria-label="Branch" className="font-mono text-xs" />
  }

  // Missing repo/installation, fetch error, Unimplemented (null), or no branches:
  // keep the field usable by hand.
  if (!canFetch || branches.isError || !branches.data?.length) {
    return (
      <Input
        id={id ?? autoId}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="main"
        aria-label="Branch"
        disabled={disabled}
        className="font-mono text-xs"
      />
    )
  }

  return (
    <SearchSelect
      id={id ?? autoId}
      value={value}
      options={options.map((b) => ({ value: b, label: b }))}
      onChange={onChange}
      ariaLabel="Branch"
      placeholder="main"
      icon={<GitBranch className="size-3.5" />}
      disabled={disabled}
      emptyText="No branches match"
      className="font-mono text-xs"
    />
  )
}
