// .panal.yaml's worktree.teardown, run before panal removes a worktree.

/** What a removal answers for the repository's teardown: nothing when it
 * is trusted and runs (the daemon checks it is still the same command),
 * trust it when the user ticked an untrusted one, else (or when the
 * repository's .panal.yaml can't be read) skip it. */
export function teardownChoice(td: { trusted: boolean; error?: string } | null, run: boolean): { trustTeardown?: boolean; skipTeardown?: boolean } {
  if (!td) return {}
  if (!run || td.error) return { skipTeardown: true } // unreadable .panal.yaml: nothing can run
  return td.trusted ? {} : { trustTeardown: true }
}
