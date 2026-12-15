// The project's pull requests view: what its reviewer is doing, and the
// order and labels of the list.

import type { ForgeProjectItem, ProjectReviewer } from './api'

export type ReviewerState = 'off' | 'watching' | 'reviewing'

/** What the reviewer is doing: reviewing some pull request, watching
 * (automatic reviews on) or off (only when asked). */
export function reviewerState(r: ProjectReviewer | null | undefined): ReviewerState {
  if (r?.running?.length) return 'reviewing'
  return r?.auto ? 'watching' : 'off'
}

/** Open pull requests first those of panal sessions, then the rest; each
 * group newest first (the host's order otherwise). */
export function sortOpen(items: ForgeProjectItem[]): ForgeProjectItem[] {
  const time = (it: ForgeProjectItem) => (it.pr.updatedAt ? Date.parse(String(it.pr.updatedAt)) : 0)
  return [...items].sort((a, b) => {
    const sa = a.sessionId || a.worktreeId ? 0 : 1
    const sb = b.sessionId || b.worktreeId ? 0 : 1
    return sa - sb || time(b) - time(a)
  })
}

/** A pull request panal can review: open (drafts too), not a fork's, and
 * of the project's own repository (the reviewer's worktree is of that one,
 * not of a subfolder's). */
export function reviewable(it: ForgeProjectItem): boolean {
  return (it.pr.state === 'open' || it.pr.state === 'draft') && !it.pr.fork && !it.repo
}

/** A pull request's key in the project: numbers repeat across the
 * repositories of its subfolders. */
export function itemKey(it: ForgeProjectItem): string {
  return `${it.repo ?? ''}#${it.pr.number}`
}
