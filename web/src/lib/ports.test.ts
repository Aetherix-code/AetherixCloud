import { describe, expect, it } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { PortProtocol, ServiceSchema } from '@/gen/aetherix/v1/types_pb'
import { guessHttpPort, guessHttpPortSource } from './ports'

describe('guessHttpPort', () => {
  it('prefers https/http mode ports over others', () => {
    const s = create(ServiceSchema, {
      name: 'web',
      spec: {
        ports: [
          { containerPort: 5432, protocol: PortProtocol.TCP, mode: 'tcp' },
          { containerPort: 3000, protocol: PortProtocol.TCP, mode: 'https' },
        ],
      },
    })
    expect(guessHttpPort(s)).toBe(3000)
    expect(guessHttpPortSource(s)).toContain('https')
  })

  it('uses health check port when no web mode port', () => {
    const s = create(ServiceSchema, {
      name: 'api',
      spec: {
        ports: [{ containerPort: 5432, protocol: PortProtocol.TCP, mode: 'tcp' }],
        healthCheck: { httpPath: '/healthz', httpPort: 8080 },
      },
    })
    expect(guessHttpPort(s)).toBe(8080)
  })

  it('reads PORT env and skips DB-looking ports', () => {
    const s = create(ServiceSchema, {
      name: 'app',
      spec: {
        env: { PORT: '4000' },
        ports: [{ containerPort: 5432, protocol: PortProtocol.TCP, mode: 'internal' }],
      },
    })
    expect(guessHttpPort(s)).toBe(4000)
  })

  it('falls back to 8080', () => {
    const s = create(ServiceSchema, { name: 'empty', spec: {} })
    expect(guessHttpPort(s)).toBe(8080)
  })
})
