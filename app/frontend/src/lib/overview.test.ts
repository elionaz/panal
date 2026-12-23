import { describe, expect, it } from 'vitest'
import type { Session } from './api'
import { isActive, overviewSessions } from './overview'

const s = (id: string, projectId: string, state: string) => ({ id, projectId, state }) as unknown as Session

describe('overviewSessions', () => {
  const all = [s('a', 'p1', 'running'), s('b', 'p1', 'exited'), s('c', 'p2', 'running'), s('d', 'p2', 'suspended')]
  const ids = (l: Session[]) => l.map((x) => x.id)

  it('shows the live sessions of every project without a project', () => {
    expect(ids(overviewSessions(all, null, false))).toEqual(['a', 'c', 'd'])
  })

  it("shows a project's sessions, exited included", () => {
    expect(ids(overviewSessions(all, 'p1', false))).toEqual(['a', 'b'])
  })

  it('shows the live sessions of every project with "all projects"', () => {
    expect(ids(overviewSessions(all, 'p1', true))).toEqual(['a', 'c', 'd'])
  })
})

describe('isActive', () => {
  const x = (state: string, extra: Partial<Session> = {}) => ({ id: 'x', projectId: 'p', state, ...extra }) as unknown as Session
  it('keeps the sessions that work or need the user', () => {
    expect(isActive(x('running'))).toBe(true)
    expect(isActive(x('waiting_input'))).toBe(true)
    expect(isActive(x('idle', { unread: true, attentionKind: 'done' }))).toBe(true)
    expect(isActive(x('idle', { unread: true, attentionKind: 'permission' }))).toBe(true)
  })
  it('drops the idle, seen, suspended and exited ones', () => {
    expect(isActive(x('idle'))).toBe(false)
    expect(isActive(x('idle', { unread: false, attentionKind: 'done' }))).toBe(false)
    expect(isActive(x('suspended'))).toBe(false)
    expect(isActive(x('exited', { unread: true, attentionKind: 'error' }))).toBe(false)
  })
})
