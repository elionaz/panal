import { describe, expect, it } from 'vitest'
import { portLines, portsLabel, portsOf } from './ports'

describe('ports', () => {
  it('reads ports, or the single port of an older daemon', () => {
    expect(portsOf({})).toEqual([])
    expect(portsOf({ port: 3001 })).toEqual([{ port: 3001, env: ['PORT'] }])
    const named = [
      { name: 'web', port: 3001, env: ['WEB_PORT'] },
      { name: 'api', port: 4002, env: ['API_PORT', 'VITE_API_PORT'] },
    ]
    expect(portsOf({ port: 3001, ports: named })).toBe(named)
  })

  it('labels and explains them', () => {
    expect(portsLabel([{ port: 3001, env: ['PORT', 'VITE_PORT'] }])).toBe(':3001')
    expect(portLines([{ port: 3001, env: ['PORT', 'VITE_PORT'] }])).toBe('PORT=3001, VITE_PORT=3001')
    const named = [
      { name: 'web', port: 3001, env: ['WEB_PORT'] },
      { name: 'api', port: 4002, env: ['API_PORT', 'VITE_API_PORT'] },
    ]
    expect(portsLabel(named)).toBe('web :3001 · api :4002')
    expect(portLines(named)).toBe('web: WEB_PORT=3001\napi: API_PORT=4002, VITE_API_PORT=4002')
  })

})
