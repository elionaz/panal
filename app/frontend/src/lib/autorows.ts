// Sessions panal starts by itself for another one's pull request (its
// reviewer, the agent that makes the changes asked for) show under the
// session whose pull request it is, not as sessions of their own.
import type { ForgeProjectItem, Session } from './api'
import { arrange, type Row } from './handoff'
import { REVIEWER_ORIGIN } from './launch'

type Info = Pick<Session, 'id' | 'origin'>

/** What panal started a session for: to review a pull request, or to
 * make the changes its review asked for; null for the user's own. */
export type AutoKind = 'review' | 'fix'

export interface AutoOf {
  kind: AutoKind
  /** The session whose pull request it is, when it is in forge.needs. */
  parent?: string
  /** That pull request's number. */
  number?: number
}

/** Whether panal started s, for what and for whom (forge.needs' open
 * items name each pull request's reviewer and fixer). */
export function autoOf(s: Info, items: readonly ForgeProjectItem[]): AutoOf | null {
  // Never itself: a fixer works on the pull request's branch, so it is the
  // item's session (its owner) while it runs.
  const other = (...ids: (string | undefined)[]) => ids.find((id) => !!id && id !== s.id)
  const asReviewer = items.find((it) => it.review?.reviewer === s.id)
  if (asReviewer || s.origin === REVIEWER_ORIGIN) {
    return { kind: 'review', parent: other(asReviewer?.sessionId, asReviewer?.review?.author), number: asReviewer?.pr.number }
  }
  // The fixer hangs under the session that worked on the pull request.
  const asFixer = items.find((it) => it.review?.fixer === s.id)
  if (asFixer) return { kind: 'fix', parent: other(asFixer.review?.author, asFixer.sessionId), number: asFixer.pr.number }
  return null
}

export interface NestedRow<S> extends Row<S> {
  /** Started by panal for a pull request (its look in the list). */
  auto?: AutoOf
  /** Shown under that session (its parent, in the list). */
  under?: string
}

/**
 * rows (arrange's) with each session panal started moved right after the
 * session it serves (and that one's folded earlier sessions). Those are
 * not top-level: they take no ⌘1–9 place (n -1) and follow their parent.
 * Only under a top-level row that is the user's own (not a folded earlier
 * session, not one panal started: no chains, no loops); any other stays
 * where it is, with its look. Every row of rows is in the result.
 */
export function nest<S extends Info>(rows: Row<S>[], items: readonly ForgeProjectItem[]): NestedRow<S>[] {
  const autos = new Map<string, AutoOf>()
  const under = new Map<string, NestedRow<S>[]>()
  for (const r of rows) {
    const a = autoOf(r.s, items)
    if (a) autos.set(r.s.id, a)
  }
  const tops = new Set(rows.filter((r) => !r.child && !autos.has(r.s.id)).map((r) => r.s.id))
  for (const r of rows) {
    const a = autos.get(r.s.id)
    if (a?.parent && tops.has(a.parent) && !r.child) {
      const list = under.get(a.parent) ?? []
      list.push({ ...r, auto: a, under: a.parent, n: -1, earlier: 0 })
      under.set(a.parent, list)
    }
  }
  const moved = new Set([...under.values()].flat().map((r) => r.s.id))
  const out: NestedRow<S>[] = []
  let n = 0
  const flush = (parent: string | undefined) => {
    if (parent === undefined) return
    for (const r of under.get(parent) ?? []) out.push(r)
  }
  let open: string | undefined // the top-level row whose block is being written
  for (const r of rows) {
    if (moved.has(r.s.id)) continue
    if (!r.child) {
      flush(open)
      open = r.s.id
    }
    const a = autos.get(r.s.id)
    out.push({ ...r, ...(a ? { auto: a } : {}), n: r.child ? -1 : n++ })
  }
  flush(open)
  return out
}

/** The sessions ⌘1–9 pick (and the project's count): the top-level rows. */
export function topLevelOf<S extends Info & Pick<Session, 'state' | 'continuedFrom'>>(list: S[], items: readonly ForgeProjectItem[]): S[] {
  return nest(arrange(list, {}), items)
    .filter((r) => r.n >= 0)
    .map((r) => r.s)
}
