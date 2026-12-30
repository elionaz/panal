import { describe, expect, it } from 'vitest'
import { collapseAllNext, loadCollapsed, saveCollapsed } from './sidebarcollapse'

function memStore() {
  const m = new Map<string, string>()
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    m,
  }
}

describe('sidebar collapsed projects', () => {
  it('round-trips, drops gone projects and forgets nothing collapsed', () => {
    const s = memStore()
    expect(loadCollapsed(s)).toEqual({})
    saveCollapsed({ a: true, b: false, gone: true }, ['a', 'b'], s)
    expect(loadCollapsed(s)).toEqual({ a: true })
    saveCollapsed({ a: false }, ['a', 'b'], s)
    expect(s.m.size).toBe(0)
  })
  it('survives broken storage and junk', () => {
    const s = memStore()
    s.m.set('panal.sidebar.collapsed', '[1,2]')
    expect(loadCollapsed(s)).toEqual({})
    s.m.set('panal.sidebar.collapsed', '{"a":true,"b":"yes"')
    expect(loadCollapsed(s)).toEqual({})
    s.m.set('panal.sidebar.collapsed', '{"a":true,"b":"yes"}')
    expect(loadCollapsed(s)).toEqual({ a: true })
    const bad = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('blocked')
      },
      removeItem: () => {
        throw new Error('blocked')
      },
    }
    expect(loadCollapsed(bad)).toEqual({})
    expect(() => saveCollapsed({ a: true }, ['a'], bad)).not.toThrow()
  })
  it('collapses while any project with sessions is open', () => {
    expect(collapseAllNext({}, ['a', 'b'])).toBe('collapse')
    expect(collapseAllNext({ a: true }, ['a', 'b'])).toBe('collapse')
    expect(collapseAllNext({ a: true, b: true }, ['a', 'b'])).toBe('expand')
    expect(collapseAllNext({}, [])).toBe('expand')
  })
})
