import { describe, expect, it } from 'vitest'
import { GENERAL, canFix, hasOwnReview, ownValue, resolveReview, reviewDefaults, reviewPatch } from './reviewcfg'

describe('reviewer settings', () => {
  const def = reviewDefaults({ auto: true, agent: 'claude', rounds: 4, merge: false, learnings: 'auto' })
  it('fills the general defaults', () => {
    expect(reviewDefaults(null)).toEqual({ auto: false, agent: '', rounds: 3, merge: false, learnings: 'approve', fix: 'off', fixAgent: '' })
    expect(reviewDefaults({ fix: 'maybe' }).fix).toBe('off')
    expect(reviewDefaults({ rounds: 99 }).rounds).toBe(3)
  })
  it('resolves field by field', () => {
    expect(resolveReview(undefined, def)).toEqual(def)
    expect(resolveReview({ auto: false, profileId: '' }, def)).toEqual({ ...def, auto: false, agent: '' })
    expect(resolveReview({ rounds: 0, learnings: '' }, def)).toEqual(def)
    expect(resolveReview({ fix: 'auto', fixProfileId: 'codex' }, def)).toEqual({ ...def, fix: 'auto', fixAgent: 'codex' })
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
    expect(reviewPatch('fix', 'ask')).toEqual({ reviewFix: 'ask' })
    expect(reviewPatch('fixAgent', '')).toEqual({ reviewFixProfile: '' })
    expect(reviewPatch('fixAgent', GENERAL)).toEqual({ reviewReset: ['fixAgent'] })
    expect(ownValue({ fixProfileId: '' }, 'fixAgent')).toBe('')
    expect(hasOwnReview({ fix: 'auto' })).toBe(true)
  })
  it('offers a fix only when nobody got the changes', () => {
    const changes = { pr: {}, review: { state: 'changes' } }
    expect(canFix(changes, 'ask')).toBe(true)
    expect(canFix(changes, 'off')).toBe(false)
    expect(canFix({ ...changes, sessionLive: true }, 'ask')).toBe(false)
    expect(canFix({ ...changes, fixing: true }, 'auto')).toBe(false)
    expect(canFix({ pr: { fork: true }, review: { state: 'changes' } }, 'ask')).toBe(false)
    expect(canFix({ pr: {}, review: { state: 'approved' } }, 'auto')).toBe(false)
    expect(canFix({ ...changes, repo: 'ios' }, 'ask')).toBe(false)
  })
})
