// Which projects are collapsed in the sidebar, remembered per machine.

const KEY = 'panal.sidebar.collapsed'

export type Collapsed = Record<string, boolean>

/** The remembered collapsed projects ({} if none, broken or unavailable). */
export function loadCollapsed(store: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): Collapsed {
  try {
    const v = JSON.parse(store?.getItem(KEY) ?? '{}')
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {}
    const out: Collapsed = {}
    for (const [id, c] of Object.entries(v)) if (c === true) out[id] = true
    return out
  } catch {
    return {}
  }
}

/** Remembers the collapsed projects among ids (those of projects that are
 * gone are dropped); nothing collapsed is stored as "no preference". */
export function saveCollapsed(
  collapsed: Collapsed,
  ids: string[],
  store: Pick<Storage, 'setItem' | 'removeItem'> | undefined = globalThis.localStorage,
) {
  const keep = ids.filter((id) => collapsed[id])
  try {
    if (!keep.length) store?.removeItem(KEY)
    else store?.setItem(KEY, JSON.stringify(Object.fromEntries(keep.map((id) => [id, true]))))
  } catch {
    // private window, blocked storage: it just isn't remembered
  }
}

/** The collapse-all button's next step: collapse when any project with
 * sessions is open, otherwise expand them all. */
export function collapseAllNext(collapsed: Collapsed, withSessions: string[]): 'collapse' | 'expand' {
  return withSessions.some((id) => !collapsed[id]) ? 'collapse' : 'expand'
}
