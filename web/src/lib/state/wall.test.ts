import { describe, expect, it } from 'vitest';
import { wallName } from './wall';

describe('the name of a cover on the wall', () => {
  it('is the title and the rating, because the cover itself says nothing to a screen reader', () => {
    expect(wallName('Dune', 18)).toBe('Dune, 4.5 out of 5 stars');
    expect(wallName('Piranesi', 20)).toBe('Piranesi, 5 out of 5 stars');
    expect(wallName('Arrival', 1)).toBe('Arrival, 0.25 out of 5 stars');
  });

  it('is the title alone when there is no rating, and says so for neither null nor zero', () => {
    expect(wallName('Solaris', null)).toBe('Solaris');
    expect(wallName('Solaris', undefined)).toBe('Solaris');
    expect(wallName('Solaris', 0)).toBe('Solaris');
  });

  it('keeps a title that is awkward as it is', () => {
    expect(wallName('', 8)).toBe('Untitled, 2 out of 5 stars');
    expect(wallName('  Dune  ', null)).toBe('Dune');
  });
});
