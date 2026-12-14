import type { Session } from './api'

/**
 * The sessions the overview shows. With a project (its own ▦ button) it
 * shows that project's sessions, exited ones included; with none (the
 * sidebar header's ▦ or ⌘0), or with "all projects" ticked, it shows the
 * sessions still alive in every project.
 */
export function overviewSessions(sessions: Session[], projectId: string | null, allProjects: boolean): Session[] {
  if (allProjects || !projectId) return sessions.filter((s) => s.state !== 'exited')
  return sessions.filter((s) => s.projectId === projectId)
}
