import { createClient, ConnectError, Code } from '@connectrpc/connect'
import { describe, expect, it } from 'vitest'
import { DeployService } from '@/gen/aetherix/v1/deploy_pb'
import { ProjectService } from '@/gen/aetherix/v1/project_pb'
import { ServiceService } from '@/gen/aetherix/v1/service_pb'
import { ServiceMode } from '@/gen/aetherix/v1/types_pb'
import { createMockTransport } from './transport'

const codeOf = (e: unknown) => ConnectError.from(e).code

/** Every test gets its own in-memory cluster so sleep state never leaks. */
function setup() {
  const t = createMockTransport()
  return {
    services: createClient(ServiceService, t),
    deploy: createClient(DeployService, t),
    projects: createClient(ProjectService, t),
  }
}

async function enableSleep(services: ReturnType<typeof setup>['services'], serviceId: string, idleMinutes = 30) {
  await services.updateService({
    serviceId,
    updateMask: ['sleep'],
    spec: { sleep: { enabled: true, idleMinutes } } as never,
  })
}

describe('mock sleep policy/state', () => {
  it('seeds a disabled sleep policy on every service', async () => {
    const { services } = setup()
    const { services: list } = await services.listServices({})
    expect(list.length).toBeGreaterThan(0)
    for (const s of list) {
      expect(s.spec?.sleep).toBeDefined()
      expect(s.spec?.sleep?.enabled).toBe(false)
    }
  })

  it('persists the policy through updateService (mask: sleep)', async () => {
    const { services } = setup()
    await enableSleep(services, 'svc_web', 45)
    const { service } = await services.getService({ service: 'svc_web' })
    expect(service?.spec?.sleep?.enabled).toBe(true)
    expect(service?.spec?.sleep?.idleMinutes).toBe(45)
    // A masked update must not disturb unrelated spec fields.
    expect(service?.spec?.replicas).toBe(2)
  })

  it('sleeps and wakes, recording state timestamps and messages', async () => {
    const { services } = setup()
    await enableSleep(services, 'svc_web')

    const slept = (await services.sleepService({ serviceId: 'svc_web' })).service
    expect(slept?.sleep?.sleeping).toBe(true)
    expect(slept?.sleep?.lastActivity).toBeDefined()
    expect(slept?.sleep?.sleptAt).toBeDefined()
    expect(slept?.sleep?.message).toMatch(/sleeping/i)

    const woken = (await services.wakeService({ serviceId: 'svc_web' })).service
    expect(woken?.sleep?.sleeping).toBe(false)
    expect(woken?.sleep?.sleptAt).toBeUndefined()
    expect(woken?.sleep?.lastActivity).toBeDefined()
    expect(woken?.sleep?.message).toMatch(/woken/i)
  })

  it('requires the policy to be enabled before sleeping', async () => {
    const { services } = setup()
    await expect(services.sleepService({ serviceId: 'svc_web' })).rejects.toSatisfy(
      (e) => codeOf(e) === Code.FailedPrecondition,
    )
  })

  it('deploy, scale and restart all clear the sleeping state', async () => {
    const actions = ['deploy', 'scale', 'restart'] as const
    for (const action of actions) {
      const { services, deploy } = setup()
      await enableSleep(services, 'svc_web')
      await services.sleepService({ serviceId: 'svc_web' })
      if (action === 'deploy') await deploy.deploy({ serviceId: 'svc_web' })
      else if (action === 'scale') await services.scaleService({ serviceId: 'svc_web', replicas: 2 })
      else await services.restartService({ serviceId: 'svc_web' })
      const { service } = await services.getService({ service: 'svc_web' })
      expect(service?.sleep?.sleeping).toBe(false)
      expect(service?.sleep?.message).toMatch(new RegExp(`woken by ${action}`, 'i'))
    }
  })

  it('disabling sleep wakes a sleeping service', async () => {
    const { services } = setup()
    await enableSleep(services, 'svc_web')
    await services.sleepService({ serviceId: 'svc_web' })
    await services.updateService({
      serviceId: 'svc_web',
      updateMask: ['sleep'],
      spec: { sleep: { enabled: false, idleMinutes: 15 } } as never,
    })
    const { service } = await services.getService({ service: 'svc_web' })
    expect(service?.spec?.sleep?.enabled).toBe(false)
    expect(service?.sleep?.sleeping).toBe(false)
    expect(service?.sleep?.message).toBe('Sleep disabled')
  })

  it('rejects opting a global service into sleep', async () => {
    const { services } = setup()
    const { service } = await services.createService({
      project: 'shop',
      name: 'edge-router',
      spec: { mode: ServiceMode.GLOBAL, replicas: 1 } as never,
      deploy: false,
    })
    await expect(
      services.updateService({
        serviceId: service!.id,
        updateMask: ['sleep'],
        spec: { sleep: { enabled: true, idleMinutes: 15 } } as never,
      }),
    ).rejects.toSatisfy((e) => codeOf(e) === Code.InvalidArgument)
  })
})
