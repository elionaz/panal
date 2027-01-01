import { describe, expect, it } from 'vitest'
import type { ForgeProjectItem, Session } from './api'
import { failReasons, failText, gaveUp, needFix, needsList, prNeed, sessionStage } from './needs'

const item = (pr: Record<string, unknown> = {}, extra: Partial<ForgeProjectItem> = {}) =>
  ({
    projectId: 'p',
    pr: { number: 12, title: 'x', state: 'open', url: '', base: 'main', head: 'feat/x', headSha: 'abc', checks: { state: 'passing' }, ...pr },
    ...extra,
  }) as unknown as ForgeProjectItem
const review = (state: string, headSha = 'abc', number = 12) => ({ state, headSha, number }) as unknown as ForgeProjectItem['review']
const sess = (id: string, extra: Partial<Session> = {}) => ({ id, projectId: 'p', state: 'idle', ...extra }) as unknown as Session

describe('prNeed', () => {
  it('is ready with green checks (or none) and nothing in the way', () => {
    expect(prNeed(item())).toBe('ready')
    expect(prNeed(item({ checks: { state: 'none' } }))).toBe('ready')
    expect(prNeed(item({ review: 'approved' }))).toBe('ready')
    expect(prNeed(item({}, { review: review('approved') }))).toBe('ready')
  })

  it('needs fixing on red checks, conflicts or changes asked for', () => {
    expect(prNeed(item({ checks: { state: 'failing' } }))).toBe('failing')
    expect(prNeed(item({ conflicts: true }))).toBe('failing')
    expect(prNeed(item({ review: 'changes_requested' }))).toBe('failing')
    expect(prNeed(item({}, { review: review('changes') }))).toBe('failing')
    // A draft with red checks still needs fixing.
    expect(prNeed(item({ state: 'draft', checks: { state: 'failing' } }))).toBe('failing')
    expect(failReasons(item({ checks: { state: 'failing' }, conflicts: true }))).toEqual(['checks', 'conflicts'])
  })

  it('waits for panal\'s reviewer when it is at it or will be', () => {
    expect(prNeed(item({}, { review: review('running') }))).toBe('review')
    expect(prNeed(item({}, { reviewDue: true }))).toBe('review')
    // A newer commit than the approved one, and the reviewer will look at it.
    expect(prNeed(item({ headSha: 'new' }, { review: review('approved'), reviewDue: true }))).toBe('review')
    // Not while checks run or something fails: that comes first.
    expect(prNeed(item({ checks: { state: 'pending' } }, { reviewDue: true }))).toBeNull()
    expect(prNeed(item({ checks: { state: 'failing' } }, { reviewDue: true }))).toBe('failing')
    expect(needsList([], [item({}, { reviewDue: true })]).total).toBe(0)
  })

  it('is not the user\'s turn yet otherwise', () => {
    expect(prNeed(item({ checks: { state: 'pending' } }))).toBeNull()
    expect(prNeed(item({ state: 'draft' }))).toBeNull()
    expect(prNeed(item({ blocked: true }))).toBeNull()
    expect(prNeed(item({ review: 'review_required' }))).toBeNull()
    expect(prNeed(item({ state: 'merged' }))).toBeNull()
  })

  it('does not trust a review of an older commit', () => {
    // Approved before a push: wait for the next review.
    expect(prNeed(item({}, { review: review('approved', 'old') }))).toBeNull()
    // Changes asked before a push: maybe fixed, not listed as failing.
    expect(prNeed(item({}, { review: review('changes', 'old') }))).toBeNull()
    // A review of another pull request number does not count.
    expect(prNeed(item({}, { review: review('changes', 'abc', 99) }))).toBe('ready')
  })
})

describe('needFix', () => {
  const changes = (extra: Partial<ForgeProjectItem> = {}, pr: Record<string, unknown> = {}) =>
    item({ checks: { state: 'passing' }, ...pr }, { review: review('changes'), ...extra })
  it('offers Fix only where the daemon fixes', () => {
    expect(needFix(changes(), { p: 'ask' })).toBe(true)
    // A live session gets the reviewer's changes itself.
    expect(needFix(changes({ sessionLive: true }), { p: 'ask' })).toBe(false)
    expect(needFix(changes({}, { fork: true }), { p: 'ask' })).toBe(false)
    expect(needFix(changes({ repo: 'web' }), { p: 'ask' })).toBe(false)
    expect(needFix(changes({ fixing: true }), { p: 'ask' })).toBe(false)
    expect(needFix(changes(), { p: 'off' })).toBe(false)
    // A project the daemon said nothing about.
    expect(needFix(changes(), {})).toBe(false)
    expect(needFix(item(), { p: 'ask' })).toBe(false)
  })
})

describe('needsList', () => {
  it('lists blocked agents first, then the pull requests to fix, then the ready ones', () => {
    const ss = [
      sess('done', { unread: true, attentionKind: 'done', attentionAt: '2026-12-01T10:00:00Z' }),
      sess('ask', { unread: true, attentionKind: 'question', attentionAt: '2026-12-01T11:00:00Z' }),
      sess('seen', { unread: false, attentionKind: 'done' }),
      sess('gone', { unread: true, attentionKind: 'done', state: 'exited' }),
    ]
    const l = needsList(ss, [item({ number: 1 }), item({ number: 2, checks: { state: 'failing' } }), item({ number: 3, checks: { state: 'pending' } })])
    expect(l.sessions.map((s) => s.id)).toEqual(['ask', 'done'])
    expect(l.failing.map((i) => i.pr.number)).toEqual([2])
    expect(l.ready.map((i) => i.pr.number)).toEqual([1])
    expect(l.total).toBe(4)
  })
})

describe('sessionStage', () => {
  it("finds the session's pull request by session or by branch", () => {
    expect(sessionStage(sess('a'), [item({}, { sessionId: 'a' })], [])?.stage).toBe('ready')
    expect(sessionStage(sess('b', { branch: 'feat/x' }), [item({ checks: { state: 'failing' } })], [])?.stage).toBe('failing')
    expect(sessionStage(sess('c', { branch: 'feat/x' }), [item({ checks: { state: 'pending' } })], [])?.stage).toBe('pr')
    // Another project's branch of the same name is not the session's.
    expect(sessionStage(sess('d', { branch: 'feat/x', projectId: 'q' }), [item()], [])).toBeNull()
    // A fork's or a subfolder repository's branch of the same name is not either.
    expect(sessionStage(sess('e', { branch: 'feat/x' }), [item({ fork: true })], [])).toBeNull()
    expect(sessionStage(sess('f', { branch: 'feat/x' }), [item({}, { repo: 'web' })], [])).toBeNull()
  })

  it('is merged when only a merged one is there, and null without any', () => {
    expect(sessionStage(sess('a'), [], [item({ state: 'merged' }, { sessionId: 'a' })])?.stage).toBe('merged')
    expect(sessionStage(sess('a'), [], [])).toBeNull()
  })
})

describe('roles that gave up', () => {
  const role = (name: string, gaveUp: boolean) => ({ name, state: 'done', gaveUp, attempts: 2, used: 2 })
  it('makes the pull request the user\'s to fix, naming them', () => {
    const it = item({}, { roles: [role('ci-fixer', true), role('changelog', false), role('docs', true)] })
    expect(gaveUp(it)).toEqual(['ci-fixer', 'docs'])
    expect(failReasons(it)).toContain('gaveup')
    expect(prNeed(it)).toBe('failing')
    const t = (k: string, a?: Record<string, string | number>) => `${k}${a ? JSON.stringify(a) : ''}`
    expect(failText(it, t as never)).toBe('needs.reason.gaveup{"roles":"ci-fixer, docs"}')
  })
  it('not while none gave up', () => {
    const it = item({}, { roles: [role('ci-fixer', false)] })
    expect(gaveUp(it)).toEqual([])
    expect(failReasons(it)).not.toContain('gaveup')
  })
})
