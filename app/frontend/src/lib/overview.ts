import { needsAttention, type Session } from './api'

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

/** A session that needs the user (an approval, a question, a finished
 * turn not seen yet) or is working: what "only active" keeps. */
export function isActive(s: Session): boolean {
  if (s.state === 'exited' || s.state === 'suspended') return false
  return needsAttention(s) || s.state === 'running' || s.state === 'waiting_input'
}

const ACTIVE_KEY = 'panal.overview.active'

/** Whether the overview shows only the active sessions (remembered). */
export function loadActiveOnly(): boolean {
  try {
    return localStorage.getItem(ACTIVE_KEY) === '1'
  } catch {
    return false
  }
}

export function saveActiveOnly(on: boolean) {
  try {
    localStorage.setItem(ACTIVE_KEY, on ? '1' : '0')
  } catch {
    /* storage unavailable */
  }
}
