import { describe, expect, it } from 'vitest'
import type { ForgeProjectItem, ProjectReviewer } from './api'
import { itemKey, reviewable, reviewerState, sortOpen } from './projectprs'

const item = (n: number, extra: Partial<ForgeProjectItem> = {}, pr: Record<string, unknown> = {}) =>
  ({ pr: { number: n, state: 'open', updatedAt: `2026-12-1${n % 10}T00:00:00Z`, ...pr }, ...extra }) as unknown as ForgeProjectItem

describe('project pull requests', () => {
  it('says what the reviewer does', () => {
    const r = (x: Partial<ProjectReviewer>) => ({ auto: false, running: [], ...x }) as unknown as ProjectReviewer
    expect(reviewerState(null)).toBe('off')
    expect(reviewerState(r({ auto: true }))).toBe('watching')
    expect(reviewerState(r({ running: [{} as never] }))).toBe('reviewing')
  })
  it('puts the sessions first, newest first', () => {
    const got = sortOpen([item(1), item(2, { sessionId: 's' }), item(3), item(4, { worktreeId: 'w' })])
    expect(got.map((i) => i.pr.number)).toEqual([4, 2, 3, 1])
  })
  it('reviews open pull requests of the repository', () => {
    expect(reviewable(item(1))).toBe(true)
    expect(reviewable(item(1, {}, { state: 'draft' }))).toBe(true)
    expect(reviewable(item(1, {}, { state: 'merged' }))).toBe(false)
    expect(reviewable(item(1, {}, { fork: true }))).toBe(false)
    expect(reviewable(item(1, { repo: 'ios' }))).toBe(false)
  })
  it('keys pull requests by repository and number', () => {
    expect(itemKey(item(7))).toBe('#7')
    expect(itemKey(item(7, { repo: 'ios' }))).not.toBe(itemKey(item(7, { repo: 'api' })))
  })
})
