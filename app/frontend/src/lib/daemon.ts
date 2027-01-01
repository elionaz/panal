// The daemon after an update (app/daemonversion.go).

/** Whether the app restarts an older daemon on its own: only once per run
 * (a restart that leaves it old must not loop), never a newer daemon (that
 * would downgrade it) and never while an agent is in the middle of a turn
 * (the restart would cut it off; the banner asks instead). Agents waiting
 * for input or idle continue their conversation after the restart. */
export function shouldAutoRestart(s: { mismatch: boolean; newer: boolean }, busy: number, tried: boolean): boolean {
  return s.mismatch && !s.newer && busy === 0 && !tried
}

interface RestartSession {
  id: string
  name?: string
  state: string
  resumeError?: string
  resumeErrorCode?: string
}

/** The sessions a daemon restart resumes: the live ones (the same filter
 * as App.RestartDaemon). */
export function restartIds(sessions: RestartSession[]): string[] {
  return sessions.filter((s) => s.state !== 'exited' && s.state !== 'suspended').map((s) => s.id)
}

/** How far a restart got: of its n sessions, how many came back live
 * after the new daemon had them suspended (seen: ids seen suspended since
 * the restart began). started: the new daemon is up (some were seen). */
export function restartProgress(sessions: RestartSession[], ids: string[], seen: ReadonlySet<string>): { done: number; n: number; started: boolean } {
  const byId = new Map(sessions.map((s) => [s.id, s]))
  let done = 0
  for (const id of ids) {
    const s = byId.get(id)
    if (seen.has(id) && s && s.state !== 'suspended' && s.state !== 'exited') done++
  }
  return { done, n: ids.length, started: seen.size > 0 }
}

/** The suspended sessions that need the user, left out the ones a restart
 * in progress is resuming: those that can be resumed, and those whose
 * last resume failed (resuming them again fails the same way). */
export function restoredSplit<S extends RestartSession>(sessions: S[], resuming: readonly string[]): { resumable: S[]; failed: S[] } {
  const skip = new Set(resuming)
  const resumable: S[] = []
  const failed: S[] = []
  for (const s of sessions) {
    if (s.state !== 'suspended' || skip.has(s.id)) continue
    ;(s.resumeError ? failed : resumable).push(s)
  }
  return { resumable, failed }
}

/** Resume failures the banner can name in a few words. */
export const REASON_CODES = ['dir_missing', 'project_missing', 'still_running'] as const
export type ReasonCode = (typeof REASON_CODES)[number]

/** The reason to show for sessions that could not be resumed, when they
 * share one the banner can name (their messages differ: each names its
 * session and folder); else null, and each row's tooltip has its own. */
export function sharedReason(failed: RestartSession[]): ReasonCode | null {
  const codes = new Set(failed.map((s) => s.resumeErrorCode ?? ''))
  const [c] = codes
  return codes.size === 1 && (REASON_CODES as readonly string[]).includes(c) ? (c as ReasonCode) : null
}
