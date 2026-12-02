import { describe, expect, it } from 'vitest'
import { CANVAS_DX, CANVAS_DY, layoutServices, resolveCanvasPositions } from './layout'

describe('layoutServices', () => {
  it('places referenced services to the right', () => {
    const pos = layoutServices(['web', 'api', 'pg', 'solo'], [
      { from: 'web', to: 'api', key: 'URL' },
      { from: 'api', to: 'pg', key: 'DB' },
    ])
    expect(pos.web.x).toBeLessThan(pos.api.x)
    expect(pos.api.x).toBeLessThan(pos.pg.x)
    expect(pos.solo.x).toBe(pos.web.x)
    expect(pos.solo.y).toBeGreaterThan(pos.web.y)
  })
  it('terminates on cycles', () => {
    const pos = layoutServices(['a', 'b'], [{ from: 'a', to: 'b', key: 'k' }, { from: 'b', to: 'a', key: 'k' }])
    expect(Object.keys(pos)).toHaveLength(2)
  })
})

describe('resolveCanvasPositions', () => {
  const auto = layoutServices(['web', 'api', 'new'], [])

  it('uses auto layout when nothing is saved', () => {
    const { positions, added } = resolveCanvasPositions(
      [{ id: '1', name: 'web' }, { id: '2', name: 'api' }],
      auto,
      {},
    )
    expect(added).toEqual({})
    expect(positions['1']).toEqual(auto.web)
    expect(positions['2']).toEqual(auto.api)
  })

  it('places new services near the saved cluster, not at the layout origin', () => {
    const saved = { '1': { x: 800, y: 400 }, '2': { x: 1120, y: 400 } }
    const { positions, added } = resolveCanvasPositions(
      [{ id: '1', name: 'web' }, { id: '2', name: 'api' }, { id: '3', name: 'new' }],
      auto,
      saved,
    )
    expect(positions['1']).toEqual(saved['1'])
    expect(positions['3']).toEqual({ x: 1120 + CANVAS_DX, y: 400 })
    expect(added['3']).toEqual(positions['3'])
    expect(positions['3'].x).toBeGreaterThan(800)
  })

  it('stacks multiple new services vertically beside the cluster', () => {
    const saved = { '1': { x: 100, y: 50 } }
    const { positions } = resolveCanvasPositions(
      [{ id: '1', name: 'web' }, { id: '2', name: 'api' }, { id: '3', name: 'new' }],
      auto,
      saved,
    )
    expect(positions['2'].y + CANVAS_DY).toBe(positions['3'].y)
    expect(positions['2'].x).toBe(positions['3'].x)
  })
})
