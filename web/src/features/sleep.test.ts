import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import { ServiceSchema } from '@/gen/aetherix/v1/types_pb'
import { serviceHealth } from './canvas'
import { DEFAULT_IDLE_MINUTES, MAX_IDLE_MINUTES, MIN_IDLE_MINUTES, normalizeIdleMinutes } from './service-panel/settings'

describe('normalizeIdleMinutes', () => {
  it('defaults 0/NaN to 15 minutes', () => {
    expect(normalizeIdleMinutes(0)).toBe(DEFAULT_IDLE_MINUTES)
    expect(normalizeIdleMinutes(Number.NaN)).toBe(DEFAULT_IDLE_MINUTES)
  })

  it('clamps to the API range 1–1440', () => {
    // Non-positive values mean "use the default", matching the backend.
    expect(normalizeIdleMinutes(-5)).toBe(DEFAULT_IDLE_MINUTES)
    expect(normalizeIdleMinutes(0.4)).toBe(DEFAULT_IDLE_MINUTES)
    expect(normalizeIdleMinutes(1)).toBe(MIN_IDLE_MINUTES)
    expect(normalizeIdleMinutes(5000)).toBe(MAX_IDLE_MINUTES)
    expect(normalizeIdleMinutes(30.6)).toBe(31)
  })
})

describe('serviceHealth with sleeping services', () => {
  it('reports sleeping instead of the ambiguous 0/0 count', () => {
    const svc = create(ServiceSchema, {
      id: 'svc_web',
      activeDeploymentId: 'dep_web_3',
      spec: { replicas: 2 },
      sleep: { sleeping: true, message: 'Scaled to zero after idle' },
    })
    expect(serviceHealth(svc, [])).toEqual({ tone: 'info', label: 'sleeping' })
  })

  it('keeps the stopped 0/0 status when sleep is not active', () => {
    const svc = create(ServiceSchema, {
      id: 'svc_stopped',
      activeDeploymentId: 'dep_1',
      spec: { replicas: 0 },
      sleep: { sleeping: false },
    })
    expect(serviceHealth(svc, [])).toEqual({ tone: 'warning', label: '0/0 running' })
  })
})
