import { describe, expect, it } from 'vitest'
import type { ConfigImportResult } from './api'
import { changeCount, importChanges, missingProjects } from './configimport'

const none = { added: [], changed: [], removed: [] }
function result(over: Partial<ConfigImportResult> = {}): ConfigImportResult {
  return { mode: 'merge', settings: [], profiles: none, instructions: none, learnings: none, projects: [], ...over } as ConfigImportResult
}

describe('config import', () => {
  it('counts changes', () => {
    expect(changeCount({ added: ['a'], changed: ['b', 'c'], removed: [] })).toBe(3)
    expect(changeCount(undefined)).toBe(0)
  })
  it('knows when nothing changes', () => {
    expect(importChanges(result())).toBe(false)
    expect(importChanges(result({ projects: [{ id: 'x', name: 'app', status: 'matched' }] }))).toBe(false)
    expect(importChanges(result({ projects: [{ id: 'x', name: 'app', status: 'matched', changed: true }] }))).toBe(true)
    expect(importChanges(result({ projects: [{ id: 'x', name: 'app', status: 'added' }] }))).toBe(true)
    expect(importChanges(result({ settings: ['ui.language'] }))).toBe(true)
    expect(importChanges(result({ learnings: { added: [], changed: [], removed: ['x'] } }))).toBe(true)
  })
  it('lists projects not found', () => {
    const r = result({ projects: [{ id: 'a', name: 'a', status: 'missing' }, { id: 'b', name: 'b', status: 'matched' }] })
    expect(missingProjects(r).map((p) => p.id)).toEqual(['a'])
  })
})
