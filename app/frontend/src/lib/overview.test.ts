import { describe, expect, it } from 'vitest'
import type { Session } from './api'
import { overviewSessions } from './overview'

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
