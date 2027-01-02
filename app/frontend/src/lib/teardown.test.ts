import { describe, expect, it } from 'vitest'
import { teardownChoice } from './teardown'

describe('teardown', () => {
  it('answers for a teardown', () => {
    expect(teardownChoice(null, true)).toEqual({})
    expect(teardownChoice({ trusted: true }, true)).toEqual({})
    expect(teardownChoice({ trusted: false }, true)).toEqual({ trustTeardown: true })
    expect(teardownChoice({ trusted: true }, false)).toEqual({ skipTeardown: true })
    expect(teardownChoice({ trusted: false }, false)).toEqual({ skipTeardown: true })
    expect(teardownChoice({ trusted: false, error: 'bad yaml' }, true)).toEqual({ skipTeardown: true })
  })
})
