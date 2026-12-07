import type { Space } from '../lib/api'
import { useSpaceType } from '../lib/spaces'

/** The display name of a space type. */
export function SpaceTypeName({ type }: { type: Space['type'] }) {
  return useSpaceType(type)?.name ?? null
}
