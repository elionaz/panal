import { describe, expect, it } from 'vitest'
import { GENERAL, hasOwnReview, ownValue, resolveReview, reviewDefaults, reviewPatch } from './reviewcfg'

describe('reviewer settings', () => {
  const def = reviewDefaults({ auto: true, agent: 'claude', rounds: 4, merge: false, learnings: 'auto' })
  it('fills the general defaults', () => {
    expect(reviewDefaults(null)).toEqual({ auto: false, agent: '', rounds: 3, merge: false, learnings: 'approve' })
    expect(reviewDefaults({ rounds: 99 }).rounds).toBe(3)
  })
  it('resolves field by field', () => {
    expect(resolveReview(undefined, def)).toEqual(def)
    expect(resolveReview({ auto: false, profileId: '' }, def)).toEqual({ ...def, auto: false, agent: '' })
    expect(resolveReview({ rounds: 0, learnings: '' }, def)).toEqual(def)
  })
  it('shows what the project sets of its own', () => {
    expect(ownValue({}, 'auto')).toBe(GENERAL)
    expect(ownValue({ auto: false }, 'auto')).toBe('off')
    expect(ownValue({ profileId: '' }, 'agent')).toBe('')
    expect(ownValue({ rounds: 2 }, 'rounds')).toBe('2')
    expect(hasOwnReview({})).toBe(false)
    expect(hasOwnReview({ autoMerge: true })).toBe(true)
  })
  it('patches a field or resets it', () => {
    expect(reviewPatch('auto', GENERAL)).toEqual({ reviewReset: ['auto'] })
    expect(reviewPatch('merge', 'on')).toEqual({ reviewAutoMerge: true })
    expect(reviewPatch('agent', '')).toEqual({ reviewProfile: '' })
    expect(reviewPatch('rounds', '12')).toEqual({ reviewRounds: 10 })
    expect(reviewPatch('learnings', 'off')).toEqual({ reviewLearnings: 'off' })
  })
})
