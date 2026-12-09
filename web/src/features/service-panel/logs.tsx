import { useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { Radio, Search, SearchX } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input, Select } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import type { Replica, Service } from '@/gen/aetherix/v1/types_pb'
import { api, errMessage } from '@/lib/api'
import {
  DEFAULT_LOG_RANGE,
  deploymentOptionLabel,
  LOG_RANGES,
  LOG_RETENTION_DAYS,
  logRange,
  rangeSince,
} from '@/lib/logs'
import { useDeployments } from '@/lib/queries'
import { shortId } from '@/lib/utils'
import { LogRows, LogViewer, logRows, type LogSource } from '@/features/log-viewer'
import { sortDeploymentsNewestFirst } from './deployments'

/** `live` follows the current deployment, `all` scopes search to the archive,
 *  any other value is a specific deployment id (historical replay). */
type LogScope = 'live' | 'all' | string

type SearchRequest = { nonce: number; query: string; deploymentId: string; rangeKey: string }

export function LogsTab({ service, replicas }: { service: Service; replicas: Replica[] }) {
  const deploymentsQ = useDeployments(service.id)
  const deployments = useMemo(() => sortDeploymentsNewestFirst(deploymentsQ.data ?? []), [deploymentsQ.data])
  const activeDeployment = deployments.find((d) => d.id === service.activeDeploymentId)

  const [scope, setScope] = useState<LogScope>('live')
  const [replicaId, setReplicaId] = useState('')
  const [rangeKey, setRangeKey] = useState<string>(DEFAULT_LOG_RANGE)
  const [query, setQuery] = useState('')
  const [searchReq, setSearchReq] = useState<SearchRequest | null>(null)
  const searchSeq = useRef(0)

  const searchQ = useQuery({
    queryKey: ['log-search', service.id, searchReq?.nonce ?? 0],
    enabled: searchReq !== null,
    retry: false,
    queryFn: () => {
      const req = searchReq!
      return api.logs.searchLogs({
        serviceId: service.id,
        deploymentId: req.deploymentId,
        query: req.query,
        since: timestampFromDate(rangeSince(req.rangeKey)),
        limit: 200,
      })
    },
  })

  const historyDeploymentId = scope !== 'live' && scope !== 'all' ? scope : ''
  const scopeText = scope === 'all' ? 'all deployments' : scope === 'live' ? 'the current deployment' : 'the selected deployment'

  const openLive: LogSource = async (emit, signal) => {
    for await (const e of api.logs.streamLogs(
      { serviceId: service.id, deploymentId: service.activeDeploymentId, replicaId, follow: true, tail: 500 },
      { signal },
    )) {
      emit(e)
    }
  }
  const openHistory: LogSource = async (emit, signal) => {
    for await (const e of api.logs.streamLogs(
      { serviceId: service.id, deploymentId: historyDeploymentId, follow: false, tail: 1000, since: timestampFromDate(rangeSince(rangeKey)) },
      { signal },
    )) {
      emit(e)
    }
  }

  const runSearch = () => {
    const q = query.trim()
    if (!q) return
    const deploymentId = scope === 'all' ? '' : scope === 'live' ? (service.activeDeploymentId || '') : scope
    searchSeq.current += 1
    setSearchReq({ nonce: searchSeq.current, query: q, deploymentId, rangeKey })
  }
  const onScope = (v: string) => {
    setScope(v)
    setSearchReq(null)
  }
  const onRange = (v: string) => {
    setRangeKey(v)
    if (searchReq) {
      searchSeq.current += 1
      setSearchReq({ ...searchReq, rangeKey: v, nonce: searchSeq.current })
    }
  }
  const backToLive = () => {
    setSearchReq(null)
    setScope('live')
    setQuery('')
  }
  const scopeLabel = (deploymentId: string): string => {
    if (!deploymentId) return 'all deployments'
    if (deploymentId === service.activeDeploymentId) return 'the current deployment'
    const d = deployments.find((x) => x.id === deploymentId)
    return d ? deploymentOptionLabel(d) : shortId(deploymentId)
  }

  const range = logRange(rangeKey)
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          aria-label="Deployment"
          className="h-8 w-auto max-w-[24rem] text-xs"
          value={scope}
          onChange={(e) => onScope(e.target.value)}
          title="Live streams the current deployment; a past deployment replays its retained archive"
        >
          <option value="live">{`Live · ${activeDeployment ? deploymentOptionLabel(activeDeployment) : 'current deployment'}`}</option>
          <option value="all">All deployments (search)</option>
          {deployments.map((d) => (
            <option key={d.id} value={d.id}>
              {`${d.id === service.activeDeploymentId ? 'Current · ' : ''}${deploymentOptionLabel(d)}`}
            </option>
          ))}
        </Select>
        {scope === 'live' && (
          <Select
            aria-label="Replica"
            className="h-8 w-auto text-xs"
            value={replicaId}
            onChange={(e) => setReplicaId(e.target.value)}
          >
            <option value="">All replicas</option>
            {replicas.map((r) => (
              <option key={r.id} value={r.id}>{`${shortId(r.id)} · ${r.machineId.slice(0, 10)}`}</option>
            ))}
          </Select>
        )}
        <Select
          aria-label="Time range"
          className="h-8 w-auto text-xs"
          value={rangeKey}
          onChange={(e) => onRange(e.target.value)}
          title="Time window used by archive search"
        >
          {LOG_RANGES.map((r) => (
            <option key={r.key} value={r.key}>{r.label}</option>
          ))}
        </Select>
        {(scope !== 'live' || searchReq) && (
          <Button size="sm" variant="secondary" onClick={backToLive} aria-label="Back to live logs">
            <Radio />Back to live
          </Button>
        )}
      </div>

      <form
        role="search"
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          runSearch()
        }}
      >
        <Input
          aria-label="Search logs"
          className="h-8 text-xs"
          placeholder={`Search ${range.label.toLowerCase()} of logs…`}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <Button type="submit" size="sm" disabled={!query.trim() || searchQ.isFetching}>
          <Search />Search
        </Button>
      </form>

      <p className="text-[11px] leading-relaxed text-muted-foreground">
        Archive retained for {LOG_RETENTION_DAYS} days · history and search cover {scopeText} over the {range.label.toLowerCase()} window.
        Search reads the archive, so the last ~15s of live output may not match yet.
      </p>

      {searchReq ? (
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            {searchQ.isLoading ? (
              <span className="text-muted-foreground">Searching “{searchReq.query}”…</span>
            ) : searchQ.error ? null : (
              <>
                <span className="font-semibold" data-testid="log-result-count">
                  {(searchQ.data?.entries.length ?? 0).toLocaleString()} {(searchQ.data?.entries.length ?? 0) === 1 ? 'result' : 'results'}
                </span>
                <span className="text-muted-foreground">
                  for “{searchReq.query}” in {scopeLabel(searchReq.deploymentId)} · {logRange(searchReq.rangeKey).label.toLowerCase()}
                </span>
                {searchQ.data?.truncated && <Badge tone="warning">Newest shown — more matches exist</Badge>}
              </>
            )}
          </div>
          {searchQ.isLoading ? (
            <div className="space-y-1 rounded-md border p-2" aria-busy="true">
              {Array.from({ length: 5 }, (_, i) => (
                <Skeleton key={i} className="h-4 w-full" />
              ))}
            </div>
          ) : searchQ.error ? (
            <p role="alert" className="rounded-md border border-destructive/40 px-3 py-6 text-center text-xs text-destructive">
              Search failed: {errMessage(searchQ.error)}
            </p>
          ) : searchQ.data && searchQ.data.entries.length ? (
            <LogRows
              rows={logRows(searchQ.data.entries, 'search')}
              highlight={searchReq.query}
              label="Search results"
              className="h-[26rem] rounded-md border bg-card/40"
            />
          ) : (
            <div className="rounded-md border border-dashed px-4 py-12 text-center">
              <SearchX className="mx-auto size-6 text-muted-foreground" />
              <p className="mt-2 text-sm font-semibold">No matches for “{searchReq.query}”</p>
              <p className="mt-1 text-xs text-muted-foreground">
                Try a broader time range or another query. The archive keeps {LOG_RETENTION_DAYS} days of logs.
              </p>
            </div>
          )}
        </div>
      ) : scope === 'live' ? (
        <LogViewer
          key={`live:${service.id}:${replicaId}`}
          open={openLive}
          deps={[service.id, service.activeDeploymentId, replicaId]}
          live
          highlight={query.trim()}
          className="h-[28rem]"
          emptyTitle="No live output yet"
          emptyHint="Lines appear here as replicas write to stdout or stderr."
        />
      ) : scope === 'all' ? (
        <div className="rounded-md border border-dashed px-4 py-12 text-center">
          <SearchX className="mx-auto size-6 text-muted-foreground" />
          <p className="mt-2 text-sm font-semibold">Search across every retained deployment</p>
          <p className="mt-1 text-xs text-muted-foreground">Type a query above and press Search to scan the whole archive.</p>
        </div>
      ) : (
        <LogViewer
          key={`history:${historyDeploymentId}`}
          open={openHistory}
          deps={[service.id, historyDeploymentId, rangeKey]}
          highlight={query.trim()}
          className="h-[28rem]"
          emptyTitle="No retained output for this deployment"
          emptyHint={`Older lines are pruned after ${LOG_RETENTION_DAYS} days.`}
        />
      )}
    </div>
  )
}
