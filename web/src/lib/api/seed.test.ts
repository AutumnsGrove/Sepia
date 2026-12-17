import { describe, expect, it } from 'vitest';
import { seedFromQuery } from './seed';

describe('the /new seed query', () => {
  it('reads the seven seed keys and nothing else', () => {
    const got = seedFromQuery(
      '?medium=website&title=The+Lantern+Keeper&creator=A.+Person&year=2026&url=https%3A%2F%2Fexample.com%2Fa&cover_url=https%3A%2F%2Fexample.com%2Fa.png&ref=harbor%3A1&reopen=e1&mode=new&body=loved+it',
    );
    expect(got.problem).toBeUndefined();
    expect(got.seed).toEqual({
      medium: 'website',
      title: 'The Lantern Keeper',
      creator: 'A. Person',
      year: 2026,
      url: 'https://example.com/a',
      cover_url: 'https://example.com/a.png',
      ref: 'harbor:1',
    });
  });

  it('sends no seed for a plain /new and keeps the reopen query out of it', () => {
    expect(seedFromQuery('')).toEqual({});
    expect(seedFromQuery('?reopen=e1&mode=new&revision=2')).toEqual({});
  });

  it('refuses a year that cannot be a number, and lets the server refuse the rest', () => {
    const bad = seedFromQuery('?medium=book&title=Dune&year=soon');
    expect(bad.seed).toBeUndefined();
    expect(bad.problem).toBeTruthy();
    const missing = seedFromQuery('?title=Dune');
    expect(missing.seed).toEqual({ title: 'Dune' });
  });
});
