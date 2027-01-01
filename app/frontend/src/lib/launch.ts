// Outside bots that drive panal's CLI (internal/daemon/launch.go).

/** How the user knows an origin's bot (protocol.OriginName). */
export function originName(origin: string | undefined): string {
  return origin === 'grokbot' ? 'Grok Bot' : (origin ?? '')
}

/** A session panal started to review a pull request (review.start). */
export const REVIEWER_ORIGIN = 'reviewer'
/** A session panal started to make the changes a review asked for. */
export const FIXER_ORIGIN = 'fixer'
/** A session panal started for one of the project's roles (docs/roles.md). */
export const ROLE_ORIGIN = 'role'
