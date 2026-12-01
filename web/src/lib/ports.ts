import type { Service, ServicePort } from '@/gen/aetherix/v1/types_pb'

const DB_PORTS = new Set([5432, 3306, 6379, 27017, 9200, 2379, 5984, 8529])
const WEB_MODES = new Set(['https', 'http', 'ingress'])

function positive(n?: number) {
  return typeof n === 'number' && Number.isFinite(n) && n > 0 ? n : 0
}

/** Best guess for the HTTP port a public domain should target. */
export function guessHttpPort(service: Service): number {
  const ports = service.spec?.ports ?? []
  const byMode = (modes: Set<string>) =>
    ports.find((p) => modes.has((p.mode || '').toLowerCase()) && positive(p.containerPort))

  const web = byMode(WEB_MODES)
  if (web) return web.containerPort

  const hc = positive(service.spec?.healthCheck?.httpPort)
  if (hc) return hc

  const env = service.spec?.env ?? {}
  for (const key of ['PORT', 'port', 'HTTP_PORT', 'APP_PORT']) {
    const n = positive(Number(env[key]))
    if (n) return n
  }

  const nonDb = ports.find((p) => {
    const port = positive(p.containerPort)
    if (!port || DB_PORTS.has(port)) return false
    // Prefer mesh/internal app ports over dedicated TCP proxies (often DBs).
    return (p.mode || 'internal').toLowerCase() !== 'tcp' || !DB_PORTS.has(port)
  })
  if (nonDb) return nonDb.containerPort

  const any = ports.find((p) => positive(p.containerPort))
  if (any) return any.containerPort

  return 8080
}

/** Short label for why guessHttpPort picked a value (for UI hints). */
export function guessHttpPortSource(service: Service): string {
  const ports = service.spec?.ports ?? []
  const web = ports.find((p) => WEB_MODES.has((p.mode || '').toLowerCase()) && positive(p.containerPort))
  if (web) return `from ${web.mode || 'web'} port`
  if (positive(service.spec?.healthCheck?.httpPort)) return 'from health check'
  const env = service.spec?.env ?? {}
  for (const key of ['PORT', 'port', 'HTTP_PORT', 'APP_PORT']) {
    if (positive(Number(env[key]))) return `from env ${key}`
  }
  const nonDb = ports.find((p) => positive(p.containerPort) && !DB_PORTS.has(p.containerPort))
  if (nonDb) return 'from declared ports'
  if (ports.some((p: ServicePort) => positive(p.containerPort))) return 'from declared ports'
  return 'default'
}
