import { describe, expect, it } from 'vitest';
import { activePlace, places, showsNav, waitingHint } from './places';

describe('the four places', () => {
  it('are Home, Library, Drafts and Settings, in that order, each with a label and a path', () => {
    expect(places.map((place) => place.label)).toEqual(['Home', 'Library', 'Drafts', 'Settings']);
    expect(places.map((place) => place.path)).toEqual(['/', '/library', '/drafts', '/settings']);
  });
});

describe('which place a path belongs to', () => {
  it.each([
    ['/', 'home'],
    ['/library', 'library'],
    ['/entry/abc', 'library'],
    ['/entry/abc/versions', 'library'],
    ['/deleted', 'library'],
    ['/chat', 'library'],
    ['/chat/xyz', 'library'],
    ['/drafts', 'drafts'],
    ['/settings', 'settings'],
    ['/settings/backups', 'settings'],
    ['/settings/updates', 'settings'],
  ])('%s is %s', (path, id) => {
    expect(activePlace(path)).toBe(id);
  });

  it('says none for a review in progress, because it is not one of the four', () => {
    expect(activePlace('/s/abc')).toBeNull();
    expect(activePlace('/new')).toBeNull();
  });

  it('ignores a trailing slash', () => {
    expect(activePlace('/library/')).toBe('library');
  });

  it('does not match a path that only starts with a place name', () => {
    expect(activePlace('/librarian')).toBeNull();
    expect(activePlace('/settingsx')).toBeNull();
  });

  it('says none for a path nobody knows, so a 404 highlights nothing', () => {
    expect(activePlace('/no-such-screen')).toBeNull();
    expect(activePlace('')).toBeNull();
  });
});

describe('where the bar shows', () => {
  it('shows on every screen she uses, including a review and the not-found page', () => {
    for (const path of ['/', '/library', '/s/abc', '/new', '/no-such-screen', '/chat/xyz']) {
      expect(showsNav(path)).toBe(true);
    }
  });

  it('stays off the gallery, whose baselines draw one screen at a time', () => {
    expect(showsNav('/gallery')).toBe(false);
    expect(showsNav('/gallery/')).toBe(false);
  });
});

describe('what a screen reader hears after "Drafts"', () => {
  it.each([
    [0, ', 0 waiting'],
    [1, ', 1 waiting'],
    [2, ', 2 waiting'],
  ])('%i drafts adds "%s"', (count, hint) => {
    expect(waitingHint(count)).toBe(hint);
  });

  it('adds nothing while the count is not known yet', () => {
    expect(waitingHint(null)).toBe('');
  });
});
