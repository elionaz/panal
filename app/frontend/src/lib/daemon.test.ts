import { describe, expect, it } from 'vitest'
import { restartIds, restartProgress, restoredSplit, sharedReason, shouldAutoRestart } from './daemon'

describe('shouldAutoRestart', () => {
  const old = { mismatch: true, newer: false }

  it('restarts an older daemon when no agent is working', () => {
    expect(shouldAutoRestart(old, 0, false)).toBe(true)
  })

  it('asks instead while an agent is in a turn', () => {
    expect(shouldAutoRestart(old, 1, false)).toBe(false)
  })

  it('tries only once per run', () => {
    expect(shouldAutoRestart(old, 0, true)).toBe(false)
  })

  it('leaves a current or newer daemon alone', () => {
    expect(shouldAutoRestart({ mismatch: false, newer: false }, 0, false)).toBe(false)
    expect(shouldAutoRestart({ mismatch: false, newer: true }, 0, false)).toBe(false)
  })
})

describe('restart progress', () => {
  const s = (id: string, state: string, resumeErrorCode?: string) => ({ id, name: id, state, resumeError: resumeErrorCode && `${id}: ${resumeErrorCode}`, resumeErrorCode })
  it('resumes the live sessions, not the suspended or exited ones', () => {
    expect(restartIds([s('a', 'running'), s('b', 'idle'), s('c', 'suspended'), s('d', 'exited'), s('e', 'waiting_input')])).toEqual(['a', 'b', 'e'])
  })
  it('counts only sessions back from suspended', () => {
    const ids = ['a', 'b', 'c']
    // Before the new daemon: all still look live, nothing done yet.
    expect(restartProgress([s('a', 'running'), s('b', 'idle'), s('c', 'idle')], ids, new Set())).toEqual({ done: 0, n: 3, started: false })
    const seen = new Set(['a', 'b', 'c'])
    expect(restartProgress([s('a', 'running'), s('b', 'suspended'), s('c', 'suspended')], ids, seen)).toEqual({ done: 1, n: 3, started: true })
  })
  it('leaves out of the banner what the restart is resuming, and splits the failed ones', () => {
    const list = [s('a', 'suspended'), s('b', 'suspended'), s('g1', 'suspended', 'dir_missing'), s('g2', 'suspended', 'dir_missing'), s('x', 'running')]
    const r = restoredSplit(list, ['a'])
    expect(r.resumable.map((x) => x.id)).toEqual(['b'])
    expect(r.failed.map((x) => x.id)).toEqual(['g1', 'g2'])
    expect(sharedReason(r.failed)).toBe('dir_missing')
    expect(sharedReason([s('g1', 'suspended', 'dir_missing'), s('g2', 'suspended', 'still_running')])).toBeNull()
    expect(sharedReason([s('g1', 'suspended', 'internal')])).toBeNull()
  })
})
