import type { RefEdge } from './refs'

export interface Pos {
  x: number
  y: number
}

export const CANVAS_DX = 320
export const CANVAS_DY = 170

/**
 * Layered layout for the project canvas: a service sits to the left of the
 * services it references (web -> api -> postgres). Cycles are tolerated.
 */
export function layoutServices(names: string[], edges: RefEdge[], dx = CANVAS_DX, dy = CANVAS_DY): Record<string, Pos> {
  const depth: Record<string, number> = Object.fromEntries(names.map((n) => [n, 0]))
  for (let i = 0; i < names.length; i++) {
    let changed = false
    for (const e of edges) {
      const d = depth[e.from] + 1
      if (d > depth[e.to] && d < names.length) {
        depth[e.to] = d
        changed = true
      }
    }
    if (!changed) break
  }
  const rows: Record<number, number> = {}
  const out: Record<string, Pos> = {}
  for (const n of names) {
    const d = depth[n]
    const r = rows[d] ?? 0
    rows[d] = r + 1
    out[n] = { x: d * dx, y: r * dy }
  }
  return out
}

/**
 * Resolve canvas positions for services. Prefer saved (dragged) positions;
 * when nothing is saved yet, use auto layout. New services without a saved
 * position are placed just to the right of the existing cluster so they do
 * not appear at the layout origin far from dragged nodes.
 *
 * Returns positions keyed by service id, plus any newly assigned positions
 * that the caller should persist.
 */
export function resolveCanvasPositions(
  services: { id: string; name: string }[],
  auto: Record<string, Pos>,
  saved: Record<string, Pos>,
  dx = CANVAS_DX,
  dy = CANVAS_DY,
): { positions: Record<string, Pos>; added: Record<string, Pos> } {
  const positions: Record<string, Pos> = {}
  const placed: Pos[] = []
  for (const s of services) {
    const p = saved[s.id]
    if (p) {
      positions[s.id] = p
      placed.push(p)
    }
  }
  const unplaced = services.filter((s) => !positions[s.id])
  const added: Record<string, Pos> = {}
  if (unplaced.length === 0) return { positions, added }

  if (placed.length === 0) {
    for (const s of unplaced) {
      positions[s.id] = auto[s.name] ?? { x: 0, y: 0 }
    }
    return { positions, added }
  }

  const maxX = Math.max(...placed.map((p) => p.x))
  const avgY = placed.reduce((a, p) => a + p.y, 0) / placed.length
  unplaced.forEach((s, i) => {
    const p = { x: maxX + dx, y: avgY + i * dy }
    positions[s.id] = p
    added[s.id] = p
  })
  return { positions, added }
}
