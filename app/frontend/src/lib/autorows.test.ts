import { describe, expect, it } from 'vitest'
import type { ForgeProjectItem, Session } from './api'
import { autoOf, nest, topLevelOf } from './autorows'
import { arrange } from './handoff'

const sess = (id: string, extra: Partial<Session> = {}) => ({ id, state: 'idle', ...extra }) as unknown as Session
const item = (sessionId: string, review: Record<string, unknown>, number = 12) =>
  ({ sessionId, pr: { number }, review }) as unknown as ForgeProjectItem
const shown = (rows: { s: Session; n: number; under?: string }[]) => rows.map((r) => `${r.under ? '↳' : ''}${r.s.id}:${r.n}`)

describe('autoOf', () => {
  it('knows panal\'s reviewer and fixer, and whose pull request it is', () => {
    const items = [item('main', { reviewer: 'rv', fixer: 'fx' }, 168)]
    expect(autoOf(sess('rv', { origin: 'reviewer' }), items)).toEqual({ kind: 'review', parent: 'main', number: 168 })
    expect(autoOf(sess('fx'), items)).toEqual({ kind: 'fix', parent: 'main', number: 168 })
    expect(autoOf(sess('main'), items)).toBeNull()
    // A reviewer whose pull request is not listed any more: still panal's.
    expect(autoOf(sess('old', { origin: 'reviewer' }), [])).toEqual({ kind: 'review', parent: undefined, number: undefined })
  })
})

describe('nest', () => {
  const list = [sess('main'), sess('shell'), sess('fixes'), sess('rv', { origin: 'reviewer' })]
  const items = [item('main', { reviewer: 'rv' })]

  it('moves a reviewer under the session whose pull request it reviews, with no ⌘ place', () => {
    expect(shown(nest(arrange(list, {}), items))).toEqual(['main:0', '↳rv:-1', 'shell:1', 'fixes:2'])
  })

  it('keeps one whose session is not in the list where it is', () => {
    expect(shown(nest(arrange(list, {}), []))).toEqual(['main:0', 'shell:1', 'fixes:2', 'rv:3'])
    expect(nest(arrange(list, {}), [])[3].auto?.kind).toBe('review')
  })

  it('goes after the parent\'s folded earlier sessions, and keeps several in order', () => {
    const l = [
      sess('old', { state: 'exited' }),
      sess('main', { continuedFrom: ['old'] }),
      sess('fx'),
      sess('rv', { origin: 'reviewer' }),
      sess('other'),
    ]
    const its = [item('main', { reviewer: 'rv', fixer: 'fx' })]
    expect(shown(nest(arrange(l, { main: true }), its))).toEqual(['main:0', 'old:-1', '↳fx:-1', '↳rv:-1', 'other:1'])
  })

  it('leaves ⌘1–9 to the user\'s sessions', () => {
    expect(topLevelOf(list, items).map((s) => s.id)).toEqual(['main', 'shell', 'fixes'])
  })
})
