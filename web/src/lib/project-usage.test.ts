import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import { ProjectSchema, ReplicaSchema, ReplicaState, ServiceSchema, type Project, type Service } from '@/gen/aetherix/v1/types_pb'
import { mockProjectUsage, sparkPaths, splitValueUnit } from './project-usage'

const project = create(ProjectSchema, { id: 'prj_shop', name: 'shop' })
const service = (id: string, name: string, projectId: string): Service =>
  create(ServiceSchema, { id, name, projectId, spec: { replicas: 1 } })

describe('sparkPaths', () => {
  it('returns null without data', () => {
    expect(sparkPaths([])).toBeNull()
  })

  it('draws a flat line for constant data', () => {
    const zero = sparkPaths([0, 0, 0])!
    expect(zero.line).toBe('M0,22 L50,22 L100,22')
    expect(zero.area.endsWith('L100,24 L0,24 Z')).toBe(true)

    const flat = sparkPaths([5, 5, 5])!
    expect(flat.line).toBe('M0,12 L50,12 L100,12')
  })

  it('maps rising values from low to high', () => {
    const paths = sparkPaths([1, 2, 3])!
    const ys = [...paths.line.matchAll(/[ML]([\d.]+),([\d.]+)/g)].map((m) => Number(m[2]))
    expect(ys[0]).toBeGreaterThan(ys[2])
    expect(ys[2]).toBeCloseTo(2)
  })

  it('handles a single sample', () => {
    const paths = sparkPaths([7])!
    expect(paths.line).toBe('M0,22 L100,22')
  })
})

describe('splitValueUnit', () => {
  it('splits formatted values', () => {
    expect(splitValueUnit('1.6 vCPU')).toEqual(['1.6', 'vCPU'])
    expect(splitValueUnit('1.2 GiB')).toEqual(['1.2', 'GiB'])
    expect(splitValueUnit('300m')).toEqual(['300m', ''])
  })
})

describe('mockProjectUsage', () => {
  const services = [service('svc_web', 'web', 'prj_shop'), service('svc_api', 'api', 'prj_shop')]
  const replicas = [
    create(ReplicaSchema, { id: 'r_web', serviceId: 'svc_web', machineId: 'm1', state: ReplicaState.RUNNING }),
    create(ReplicaSchema, { id: 'r_api', serviceId: 'svc_api', machineId: 'm1', state: ReplicaState.RUNNING }),
  ]

  it('derives deterministic usage and a seven-point history', () => {
    const a = mockProjectUsage(project, services, replicas, 1_700_000_000_000)
    const b = mockProjectUsage(project, services, replicas, 1_700_000_000_000)
    expect(a).toEqual(b)
    expect(a.cpu_percent).toBeGreaterThan(0)
    expect(a.memory_bytes).toBeGreaterThan(0)
    expect(a.replicas).toBe(2)
    expect(a.cpu_history).toHaveLength(7)
    expect(a.memory_history).toHaveLength(7)
    expect(a.cpu_history.at(-1)).toBe(a.cpu_percent)
    expect(a.memory_history.at(-1)).toBe(a.memory_bytes)
    expect(a.times.at(-1)).toBe(1_700_000_000_000)
    expect(a.times[1] - a.times[0]).toBe(10_000)
  })

  it('returns a zeroed idle history for a project without services', () => {
    const empty: Project = create(ProjectSchema, { id: 'prj_empty', name: 'empty' })
    const usage = mockProjectUsage(empty, services, replicas)
    expect(usage.cpu_percent).toBe(0)
    expect(usage.memory_bytes).toBe(0)
    expect(usage.replicas).toBe(0)
    expect(usage.cpu_history.every((v) => v === 0)).toBe(true)
  })
})
