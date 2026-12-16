import type { components } from '$lib/contract/api';
import { copyFor } from '$lib/contract/codes';

export type Seed = components['schemas']['Seed'];

const SEED_KEYS = ['medium', 'title', 'creator', 'url', 'cover_url', 'ref'] as const;

/**
 * Reads a doorway's work-metadata seed from the browser URL on /new (docs/slices/S24-the-harbor-link.md S24.4).
 * Only the seed's own keys ever travel: reopen, mode, revision and every other parameter are dropped here, and a
 * review-text field cannot even be represented. A missing or malformed seed is the server's to refuse with its
 * stable code; a year that is not an integer cannot be sent as a number, so it is refused with the same copy.
 */
export function seedFromQuery(search: string): { seed?: Seed; problem?: string } {
  const params = new URLSearchParams(search);
  const hasAny = SEED_KEYS.some((key) => params.has(key)) || params.has('year');
  if (!hasAny) return {};
  const seed: Record<string, unknown> = {};
  for (const key of SEED_KEYS) {
    const value = params.get(key);
    if (value !== null && value !== '') seed[key] = value;
  }
  const rawYear = params.get('year');
  if (rawYear !== null && rawYear !== '') {
    if (!/^-?\d+$/.test(rawYear)) return { problem: copyFor('invalid_value') };
    seed.year = Number(rawYear);
  }
  return { seed: seed as unknown as Seed };
}
