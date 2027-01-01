// What waits for the user ("Needs me"): sessions that ask for something
// and panal's pull requests (forge.needs) that need fixing or are ready to
// merge; and each session's stage in the sidebar.
import { needsAttention, type ForgeProjectItem, type Session } from './api'
import { reviewView } from './forge'
import type { t as translate } from './i18n.svelte'
import { canFix } from './reviewcfg'

type Translate = typeof translate

export type PRNeed = 'failing' | 'review' | 'ready'

/** Why a pull request needs fixing, in the order they are shown. */
export type FailReason = 'checks' | 'conflicts' | 'changes' | 'gaveup'

export function failReasons(it: ForgeProjectItem): FailReason[] {
  const pr = it.pr
  const out: FailReason[] = []
  if (pr.checks?.state === 'failing') out.push('checks')
  if (pr.conflicts) out.push('conflicts')
  const rv = reviewView(it.review, pr)
  if (pr.review === 'changes_requested' || (rv && !rv.stale && rv.state === 'changes')) out.push('changes')
  if (gaveUp(it).length) out.push('gaveup')
  return out
}

/** failReasons in words (t: the app's translate). */
export function failText(it: ForgeProjectItem, t: Translate): string {
  return failReasons(it)
    .map((r) =>
      r === 'checks'
        ? t('pr.checks.failing', { n: it.pr.checks.failed || 1 })
        : r === 'gaveup'
          ? t('needs.reason.gaveup', { roles: gaveUp(it).join(', ') })
          : t(`needs.reason.${r}` as 'needs.reason.changes'),
    )
    .join(' · ')
}

/** The project's roles that gave up on it (docs/roles.md): their attempts
 * are used and their moment is still there. */
export function gaveUp(it: ForgeProjectItem): string[] {
  return (it.roles ?? []).filter((r) => r.gaveUp).map((r) => r.name)
}

/**
 * failing: red checks, conflicts or changes asked for (on the host, or by
 * panal's reviewer at the pull request's commit). review: panal's
 * reviewer is at it, or will be (the project reviews automatically and
 * none is at its commit yet: reviewDue), so it is not to merge yet.
 * ready: not a draft, checks green (or none), nothing blocking, the
 * host's review not asking for one, and panal's review (if any) approved
 * at its commit. Anything else (checks running…) is not the user's turn
 * yet.
 */
export function prNeed(it: ForgeProjectItem): PRNeed | null {
  const pr = it.pr
  if (pr.state !== 'open' && pr.state !== 'draft') return null
  if (failReasons(it).length) return 'failing'
  if (pr.state === 'draft' || pr.blocked) return null
  const checks = pr.checks?.state ?? 'none'
  if (checks !== 'passing' && checks !== 'none') return null
  if (pr.review === 'review_required') return null
  const rv = reviewView(it.review, pr)
  if (rv?.state === 'running' || it.reviewDue) return 'review'
  if (rv && (rv.stale || rv.state !== 'approved')) return null
  return 'ready'
}

/** Fix is offered as in the project's pull requests view: changes asked
 * for, no live session gets them, not a fork nor a subfolder's repository,
 * and the project fixes (fixes: each project's setting, forge.needs). */
export function needFix(it: ForgeProjectItem, fixes: Record<string, string> | undefined): boolean {
  return canFix(it, fixes?.[it.projectId ?? ''] ?? 'off')
}

/** Attention first the ones that block an agent (a permission, a question). */
function attnRank(s: Session): number {
  return s.attentionKind === 'permission' || s.attentionKind === 'question' ? 0 : 1
}

export interface NeedsList {
  sessions: Session[]
  failing: ForgeProjectItem[]
  ready: ForgeProjectItem[]
  total: number
}

export function needsList(sessions: readonly Session[], items: readonly ForgeProjectItem[]): NeedsList {
  const waiting = sessions
    .filter(needsAttention)
    .sort((a, b) => attnRank(a) - attnRank(b) || (a.attentionAt ?? '').localeCompare(b.attentionAt ?? ''))
  const failing: ForgeProjectItem[] = []
  const ready: ForgeProjectItem[] = []
  for (const it of items) {
    const n = prNeed(it)
    if (n === 'failing') failing.push(it)
    else if (n === 'ready') ready.push(it)
  }
  return { sessions: waiting, failing, ready, total: waiting.length + failing.length + ready.length }
}

export type Stage = 'pr' | 'failing' | 'review' | 'ready' | 'merged'

export interface SessionStage {
  stage: Stage
  item: ForgeProjectItem
}

/** The pull request a session works on: its own (sessionId), else one
 * of its project whose branch is the session's. */
function ownItem(s: Session, items: readonly ForgeProjectItem[]): ForgeProjectItem | undefined {
  const branch = s.branch ?? ''
  return (
    items.find((it) => it.sessionId === s.id) ??
    (branch ? items.find((it) => it.projectId === s.projectId && it.pr.head === branch && !it.pr.fork && !it.repo) : undefined)
  )
}

/** A session's stage from its pull request; null without one. */
export function sessionStage(s: Session, open: readonly ForgeProjectItem[], merged: readonly ForgeProjectItem[]): SessionStage | null {
  const it = ownItem(s, open)
  if (it) {
    const n = prNeed(it)
    return { stage: n ?? 'pr', item: it }
  }
  const m = ownItem(s, merged)
  return m ? { stage: 'merged', item: m } : null
}
