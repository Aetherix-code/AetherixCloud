import { describe, expect, it } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { DeploymentSchema } from '@/gen/aetherix/v1/types_pb'
import { pinnedServiceBuilds, sortDeploymentsNewestFirst } from './deployments'
import type { ServiceBuild } from '@/lib/extras'

describe('sortDeploymentsNewestFirst', () => {
  it('orders by created_at descending even when ids are reverse', () => {
    const older = create(DeploymentSchema, {
      id: 'z-older',
      serviceId: 'svc',
      createdAt: timestampFromDate(new Date(Date.now() - 86400_000)),
    })
    const newer = create(DeploymentSchema, {
      id: 'a-newer',
      serviceId: 'svc',
      createdAt: timestampFromDate(new Date(Date.now() - 180_000)),
    })
    expect(sortDeploymentsNewestFirst([older, newer]).map((d) => d.id)).toEqual(['a-newer', 'z-older'])
  })
})

describe('pinnedServiceBuilds', () => {
  const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
  const build = (partial: Partial<ServiceBuild> & Pick<ServiceBuild, 'id' | 'status'>): ServiceBuild => ({
    ...partial,
  })

  it('keeps in-flight builds and drops failed builds older than the newest deploy', () => {
    const deploy = create(DeploymentSchema, {
      id: 'dep-new',
      serviceId: 'svc',
      createdAt: timestampFromDate(new Date(Date.now() - 3_600_000)),
    })
    const pinned = pinnedServiceBuilds(
      [
        build({ id: 'b-old-fail', status: 'failed', created_at: ago(4 * 86400_000) }),
        build({ id: 'b-run', status: 'running', created_at: ago(60_000) }),
        build({ id: 'b-ok', status: 'succeeded', created_at: ago(120_000) }),
      ],
      [deploy],
    )
    expect(pinned.map((b) => b.id)).toEqual(['b-run'])
  })

  it('pins failed builds that are newer than every deployment', () => {
    const deploy = create(DeploymentSchema, {
      id: 'dep-old',
      serviceId: 'svc',
      createdAt: timestampFromDate(new Date(Date.now() - 2 * 86400_000)),
    })
    const pinned = pinnedServiceBuilds(
      [
        build({ id: 'b-fail-new', status: 'failed', created_at: ago(30_000) }),
        build({ id: 'b-fail-old', status: 'failed', created_at: ago(3 * 86400_000) }),
      ],
      [deploy],
    )
    expect(pinned.map((b) => b.id)).toEqual(['b-fail-new'])
  })
})
