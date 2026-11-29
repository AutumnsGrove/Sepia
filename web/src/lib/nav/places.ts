/**
 * The four places the bar leads to, and the rules for which one a path belongs to.
 *
 * This is pure on purpose: the bar component only draws what these functions say, so the rules (which screens are
 * "Library", where the bar stays away) are testable without a browser, and a new route has one file to be added to.
 */

export type PlaceID = 'home' | 'library' | 'drafts' | 'settings';

export interface Place {
  id: PlaceID;
  label: string;
  /** The route, in the form `resolve()` takes. */
  path: '/' | '/library' | '/drafts' | '/settings';
}

export const places: readonly Place[] = [
  { id: 'home', label: 'Home', path: '/' },
  { id: 'library', label: 'Library', path: '/library' },
  { id: 'drafts', label: 'Drafts', path: '/drafts' },
  { id: 'settings', label: 'Settings', path: '/settings' },
];

/** Routes that belong to a place without being its page: an entry is in the Library, its versions too. */
const owners: readonly (readonly [string, PlaceID])[] = [
  ['/library', 'library'],
  ['/entry', 'library'],
  ['/deleted', 'library'],
  ['/chat', 'library'],
  ['/drafts', 'drafts'],
  ['/settings', 'settings'],
];

function trimmed(pathname: string): string {
  return pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname;
}

/**
 * The place a path belongs to, or null. A review in progress is null: it is not Home, the Library or Drafts, and a
 * bar that lit one of them there would say she was somewhere she is not. Null also covers a path nobody knows.
 */
export function activePlace(pathname: string): PlaceID | null {
  const path = trimmed(pathname);
  if (path === '/') return 'home';
  for (const [prefix, id] of owners) {
    if (path === prefix || path.startsWith(`${prefix}/`)) return id;
  }
  return null;
}

/** The bar shows everywhere she goes. The gallery is the one exception: its baselines draw one screen at a time. */
export function showsNav(pathname: string): boolean {
  const path = trimmed(pathname);
  return path !== '/gallery' && !path.startsWith('/gallery/');
}

/**
 * What is read after "Drafts", so the link's name carries the count as well as the badge: a badge is only a number.
 * It is part of the link's content rather than an `aria-label`, because a label that differs from the visible words is
 * a WCAG 2.5.3 failure, and axe says so.
 */
export function waitingHint(count: number | null): string {
  return count === null ? '' : `, ${count} waiting`;
}
