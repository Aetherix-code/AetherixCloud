import { describe, expect, it } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { DeploymentSchema, DeploymentStatus } from '@/gen/aetherix/v1/types_pb'
import {
  appendCapped,
  deploymentOptionLabel,
  formatLogLine,
  formatLogTime,
  highlightSegments,
  LOG_RANGES,
  LOG_RETENTION_DAYS,
  logRange,
  logSeverity,
  rangeSince,
  replicaChip,
  streamTone,
} from './logs'

describe('formatLogTime', () => {
  const now = new Date(2026, 11, 9, 12, 0, 0, 0)

  it('shows clock time with milliseconds for entries from today', () => {
    expect(formatLogTime(new Date(2026, 11, 9, 10, 20, 30, 456), now)).toBe('10:20:30.456')
    expect(formatLogTime(new Date(2026, 11, 9, 9, 5, 2, 7), now)).toBe('09:05:02.007')
  })

  it('includes the date when the entry is older than today', () => {
    expect(formatLogTime(new Date(2026, 11, 7, 9, 5, 2, 7), now)).toBe('2026-12-07 09:05:02.007')
    expect(formatLogTime(new Date(2025, 0, 2, 0, 0, 0, 0), now)).toBe('2025-01-02 00:00:00.000')
  })

  it('accepts proto timestamps and tolerates missing ones', () => {
    expect(formatLogTime(timestampFromDate(new Date(2026, 11, 9, 10, 20, 30, 456)), now)).toBe('10:20:30.456')
    expect(formatLogTime(undefined, now)).toBe('--:--:--.---')
  })
})

describe('formatLogLine', () => {
  it('prefixes the line with its timestamp for build log panes', () => {
    const at = new Date()
    at.setHours(10, 20, 30, 456)
    expect(formatLogLine({ time: timestampFromDate(at), line: '#1 load build definition' })).toMatch(
      /^\d{2}:\d{2}:\d{2}\.\d{3} #1 load build definition$/,
    )
    expect(formatLogLine({ line: 'no timestamp' })).toBe('no timestamp')
  })
})

describe('highlightSegments', () => {
  it('splits matches case-insensitively and preserves the original text', () => {
    const parts = highlightSegments('POST /api/Cart 201 cart', 'cart')
    expect(parts.filter((p) => p.match).map((p) => p.text)).toEqual(['Cart', 'cart'])
    expect(parts.map((p) => p.text).join('')).toBe('POST /api/Cart 201 cart')
  })

  it('treats the query literally and returns one segment when unset', () => {
    expect(highlightSegments('a.b axb', 'a.b').filter((p) => p.match)).toHaveLength(1)
    expect(highlightSegments('anything', '   ')).toEqual([{ text: 'anything', match: false }])
  })

  it('handles no matches and adjacent matches', () => {
    expect(highlightSegments('nothing here', 'zzz')).toEqual([{ text: 'nothing here', match: false }])
    expect(highlightSegments('cartcart', 'cart').map((p) => p.match)).toEqual([true, true])
  })
})

describe('appendCapped', () => {
  it('keeps only the newest lines and does not mutate the input', () => {
    const first = [1, 2]
    expect(appendCapped(first, [3], 3)).toEqual([1, 2, 3])
    expect(appendCapped([1, 2, 3], [4], 3)).toEqual([2, 3, 4])
    expect(appendCapped([1, 2, 3], [4, 5], 3)).toEqual([3, 4, 5])
    expect(first).toEqual([1, 2])
    expect(appendCapped([1], [], 3)).toEqual([1])
  })
})

describe('log ranges', () => {
  it('exposes 1h/24h/7d/30d and derives the since bound', () => {
    expect(LOG_RANGES.map((r) => r.key)).toEqual(['1h', '24h', '7d', '30d'])
    expect(logRange('bogus').key).toBe('24h')
    expect(logRange('7d').ms).toBe(7 * 86_400_000)
    const now = 1_800_000_000_000
    expect(rangeSince('1h', now).getTime()).toBe(now - 3_600_000)
    expect(LOG_RETENTION_DAYS).toBe(30)
    expect(logRange('30d').ms).toBe(LOG_RETENTION_DAYS * 86_400_000)
  })
})

describe('streamTone', () => {
  it('marks stderr and system lines distinctly', () => {
    expect(streamTone('stdout')).toBe('neutral')
    expect(streamTone('stderr')).toBe('warning')
    expect(streamTone('system')).toBe('info')
  })
})

describe('logSeverity', () => {
  it('detects warning and error lines case-insensitively', () => {
    expect(logSeverity('WARN slow query (312ms)')).toBe('warning')
    expect(logSeverity('warning: cache miss')).toBe('warning')
    expect(logSeverity('ERROR upstream timeout')).toBe('error')
    expect(logSeverity('fatal: cannot connect')).toBe('error')
    expect(logSeverity('GET /api/errors 200')).toBe('normal')
    expect(logSeverity('GET /healthz 200')).toBe('normal')
  })
})

describe('replicaChip', () => {
  it('drops the rep_ prefix and keeps sibling replicas distinct', () => {
    expect(replicaChip('rep_web_a')).toBe('web_a')
    expect(replicaChip('rep_web_b')).toBe('web_b')
    expect(replicaChip('rep_0123456789abcdef')).toBe('01234567')
    expect(replicaChip('')).toBe('—')
  })
})

describe('deploymentOptionLabel', () => {
  const dep = create(DeploymentSchema, {
    id: 'dep_web_2',
    serviceId: 'svc_web',
    commitSha: 'c04f7e2deadbeef',
    commitMessage: 'Fix cart total rounding',
    status: DeploymentStatus.SUPERSEDED,
    createdAt: timestampFromDate(new Date(Date.now() - 2 * 86_400_000)),
  })

  it('combines commit, message, age and status', () => {
    const label = deploymentOptionLabel(dep, Date.now())
    expect(label).toContain('c04f7e2')
    expect(label).toContain('Fix cart total rounding')
    expect(label).toContain('2d ago')
    expect(label).toContain('superseded')
  })

  it('falls back to the id and shortens very long messages', () => {
    const bare = create(DeploymentSchema, { id: 'dep_123456789', serviceId: 'svc', commitMessage: 'x'.repeat(60), status: DeploymentStatus.ACTIVE })
    const label = deploymentOptionLabel(bare, Date.now())
    expect(label).toContain('dep_1234')
    expect(label).toContain('…')
  })
})
