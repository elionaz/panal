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
    expect(autoOf(sess('rv', { origin: 'reviewer' }), items)).toMatchObject({ kind: 'review', parent: 'main', number: 168 })
    expect(autoOf(sess('fx'), items)).toMatchObject({ kind: 'fix', parent: 'main', number: 168 })
    expect(autoOf(sess('main'), items)).toBeNull()
    // A fixer owns the pull request's branch while it runs: its parent is
    // the session that worked on it, never itself.
    const own = [item('fx', { fixer: 'fx', author: 'main' }, 7)]
    expect(autoOf(sess('fx'), own)).toMatchObject({ kind: 'fix', parent: 'main', number: 7 })
    expect(autoOf(sess('fx'), [item('fx', { fixer: 'fx' }, 7)])).toEqual({ kind: 'fix', parent: undefined, number: 7 })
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

  const all = (rows: { s: Session }[]) => rows.map((r) => r.s.id).sort()

  it('never drops a session, whatever the parents', () => {
    // The parent is a folded earlier session, shown when expanded.
    const l1 = [sess('old', { state: 'exited' }), sess('main', { continuedFrom: ['old'] }), sess('rv', { origin: 'reviewer' })]
    const i1 = [item('old', { reviewer: 'rv' })]
    for (const exp of [{}, { main: true }] as Record<string, boolean>[]) {
      const r = nest(arrange(l1, exp), i1)
      expect(all(r)).toEqual(all(arrange(l1, exp)))
      expect(r.find((x) => x.s.id === 'rv')?.under).toBeUndefined()
    }
    // A chain: the parent is itself panal's.
    const l2 = [sess('main'), sess('fx'), sess('rv', { origin: 'reviewer' })]
    const i2 = [item('main', { fixer: 'fx' }), item('fx', { reviewer: 'rv' }, 13)]
    expect(shown(nest(arrange(l2, {}), i2))).toEqual(['main:0', '↳fx:-1', 'rv:1'])
    // Each other's parent.
    const l3 = [sess('a', { origin: 'reviewer' }), sess('b', { origin: 'reviewer' })]
    const i3 = [item('b', { reviewer: 'a' }), item('a', { reviewer: 'b' }, 13)]
    expect(shown(nest(arrange(l3, {}), i3))).toEqual(['a:0', 'b:1'])
  })

  it('keeps the fixer and the next round\'s reviewer under the session it works for', () => {
    // Round 2 started after the fixer pushed: the latest review names no
    // fixer, the fixer is the pull request's session and the author; the
    // daemon carries whom it serves.
    const l = [sess('alice', { state: 'exited' }), sess('other'), sess('fx', { origin: 'fixer' }), sess('rv2', { origin: 'reviewer' })]
    const round2 = [item('fx', { author: 'fx', serves: 'alice', reviewer: 'rv2' }, 9)]
    expect(shown(nest(arrange(l, {}), round2))).toEqual(['alice:0', '↳fx:-1', '↳rv2:-1', 'other:1'])
    expect(nest(arrange(l, {}), round2)[1].auto).toMatchObject({ kind: 'fix', parent: 'alice', number: 9 })
    // Nobody worked on it before (or that session is gone): the fixer stays
    // where it is with its look, and so does the reviewer (it never hangs
    // under one of panal's).
    const alone = [item('fx', { author: 'fx', reviewer: 'rv2' }, 9)]
    const r = nest(arrange(l.slice(1), {}), alone)
    expect(shown(r)).toEqual(['other:0', 'fx:1', 'rv2:2'])
    expect(r.map((x) => x.auto?.kind)).toEqual([undefined, 'fix', 'review'])
  })

  it('hangs a role\'s own session under the session it serves', () => {
    const l = [sess('main'), sess('other'), sess('ci', { origin: 'role' })]
    const its = [
      {
        sessionId: 'ci',
        pr: { number: 42 },
        roles: [{ name: 'ci-fixer', state: 'running', sessionId: 'ci', own: true, serves: 'main', attempts: 2, used: 1 }],
      } as unknown as ForgeProjectItem,
    ]
    const r = nest(arrange(l, {}), its)
    expect(shown(r)).toEqual(['main:0', '↳ci:-1', 'other:1'])
    expect(r[1].auto).toMatchObject({ kind: 'role', role: 'ci-fixer', parent: 'main', number: 42 })
    // A role's task sent to the pull request's session is not panal's.
    const sent = [{ sessionId: 'main', pr: { number: 42 }, roles: [{ name: 'ci-fixer', state: 'running', sessionId: 'main', own: false }] }]
    expect(autoOf(sess('main'), sent as unknown as ForgeProjectItem[])).toBeNull()
    // Known only by its origin: still panal's, in place.
    expect(autoOf(sess('ci', { origin: 'role' }), [])).toMatchObject({ kind: 'role' })
  })

  it('leaves ⌘1–9 to the user\'s sessions', () => {
    expect(topLevelOf(list, items).map((s) => s.id)).toEqual(['main', 'shell', 'fixes'])
  })
})
