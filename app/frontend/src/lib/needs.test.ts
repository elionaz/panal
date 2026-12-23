import { describe, expect, it } from 'vitest'
import type { ForgeProjectItem, Session } from './api'
import { failReasons, needsList, prNeed, sessionStage } from './needs'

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

  it('is not the user\'s turn yet otherwise', () => {
    expect(prNeed(item({ checks: { state: 'pending' } }))).toBeNull()
    expect(prNeed(item({ state: 'draft' }))).toBeNull()
    expect(prNeed(item({ blocked: true }))).toBeNull()
    expect(prNeed(item({ review: 'review_required' }))).toBeNull()
    expect(prNeed(item({}, { review: review('running') }))).toBeNull()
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
  })

  it('is merged when only a merged one is there, and null without any', () => {
    expect(sessionStage(sess('a'), [], [item({ state: 'merged' }, { sessionId: 'a' })])?.stage).toBe('merged')
    expect(sessionStage(sess('a'), [], [])).toBeNull()
  })
})
