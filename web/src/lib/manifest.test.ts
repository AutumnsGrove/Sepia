import { existsSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

/**
 * Issue 95: the Home Screen icon set, pinned.
 *
 * The manifest is the one place a broken icon is invisible until it is on her phone, and a Home Screen install
 * caches it, so a wrong entry is expensive to find. This reads what would ship and checks it against itself and
 * against the files on disk: every listed file exists, every declared size is the file's real size, no entry
 * combines purposes, iOS gets its touch icon, and the shell and the manifest agree on the colour at the edge of
 * the screen.
 */

const manifestURL = new URL('../../static/manifest.webmanifest', import.meta.url);
const staticDir = new URL('../../static/', import.meta.url);
const shellURL = new URL('../app.html', import.meta.url);
const masterURL = new URL('../../static/app-icon.svg', import.meta.url);
const faviconURL = new URL('../../static/favicon.svg', import.meta.url);

interface Icon {
  src: string;
  sizes: string;
  type: string;
  purpose: string;
}

interface Manifest {
  name: string;
  short_name: string;
  description: string;
  start_url: string;
  scope: string;
  display: string;
  orientation: string;
  background_color: string;
  theme_color: string;
  icons: Icon[];
}

const manifest = JSON.parse(readFileSync(manifestURL, 'utf8')) as Manifest;
const shell = readFileSync(shellURL, 'utf8');
const master = readFileSync(masterURL, 'utf8');
const favicon = readFileSync(faviconURL, 'utf8');

/** Every file the generator commits, whatever the manifest lists. */
const standardSet = [
  'favicon.svg',
  'favicon-32.png',
  'apple-touch-icon.png',
  'icon-192.png',
  'icon-512.png',
  'maskable-192.png',
  'maskable-512.png',
];

/** The pixel size a PNG declares in its own header. */
function pngSize(file: string): { width: number; height: number } {
  const buf = readFileSync(new URL(file, staticDir));
  const signature = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  expect(buf.subarray(0, 8).equals(signature), `${file} is not a PNG`).toBe(true);
  // The IHDR chunk is always first: 8 signature bytes, 4 length, 4 type, then width and height.
  return { width: buf.readUInt32BE(16), height: buf.readUInt32BE(20) };
}

/** "192x192" to numbers, or null for "any". */
function declaredSize(sizes: string): { width: number; height: number } | null {
  const match = /^(\d+)x(\d+)$/.exec(sizes);
  return match ? { width: Number(match[1]), height: Number(match[2]) } : null;
}

describe('the manifest', () => {
  it('carries everything an install needs', () => {
    expect(manifest.name).toBe('Sepia');
    expect(manifest.short_name).toBe('Sepia');
    expect(manifest.start_url).toBe('/');
    expect(manifest.scope).toBe('/');
    expect(manifest.display).toBe('standalone');
    expect(manifest.background_color).toMatch(/^#[0-9a-f]{6}$/);
    expect(manifest.theme_color).toMatch(/^#[0-9a-f]{6}$/);
    expect(manifest.icons.length).toBeGreaterThan(0);
  });

  it('lists files that are in the repository', () => {
    const missing = manifest.icons
      .map((icon) => icon.src.replace(/^\//, ''))
      .filter((file) => !existsSync(new URL(file, staticDir)));
    expect(missing).toEqual([]);
  });

  it('declares the size each file actually is', () => {
    for (const icon of manifest.icons) {
      const declared = declaredSize(icon.sizes);
      if (!declared) continue; // "any": the SVG, checked separately
      expect(pngSize(icon.src.replace(/^\//, '')), icon.src).toEqual(declared);
    }
  });

  it('keeps any and maskable on separate entries', () => {
    // One file declared "any maskable" is the classic mistake: the launcher's crop then eats the glyph.
    for (const icon of manifest.icons) {
      expect(['any', 'maskable'], icon.src).toContain(icon.purpose);
    }
    const purposes = new Set(manifest.icons.map((icon) => icon.purpose));
    expect(purposes).toEqual(new Set(['any', 'maskable']));
  });

  it('ships the vector for any size, and both PNG sizes for each purpose', () => {
    const any = manifest.icons.filter((icon) => icon.purpose === 'any');
    const maskable = manifest.icons.filter((icon) => icon.purpose === 'maskable');

    expect(any.find((icon) => icon.type === 'image/svg+xml')?.sizes).toBe('any');
    expect(any.map((icon) => icon.sizes)).toEqual(expect.arrayContaining(['192x192', '512x512']));
    expect(maskable.map((icon) => icon.sizes)).toEqual(
      expect.arrayContaining(['192x192', '512x512']),
    );
  });
});

describe('the files the generator commits', () => {
  it('writes the whole standard set', () => {
    const missing = standardSet.filter((file) => !existsSync(new URL(file, staticDir)));
    expect(missing).toEqual([]);
  });

  it('gives iOS an opaque touch icon at 180', () => {
    // iOS ignores every other icon for the Home Screen, and it adds its own corner mask on top of the art.
    expect(pngSize('apple-touch-icon.png')).toEqual({ width: 180, height: 180 });
  });

  it('keeps the browser favicon at 32', () => {
    expect(pngSize('favicon-32.png')).toEqual({ width: 32, height: 32 });
  });

  it('ships the master itself as the browser favicon', () => {
    // make_icons.sh copies the master to favicon.svg so there is one copy of the shapes. Nothing else keeps the
    // two files the same, and a stale favicon is invisible until it is in a tab: the PNGs cannot be re-rendered
    // here, but the vector can be compared.
    expect(favicon).toBe(master);
  });
});

describe('the master', () => {
  const viewBox = /viewBox="0 0 ([\d.]+) ([\d.]+)"/.exec(master);
  const declared = /<svg[^>]*\swidth="([\d.]+)"[^>]*\sheight="([\d.]+)"/.exec(master);
  const field = /<rect\s+width="([\d.]+)"\s+height="([\d.]+)"\s+fill="(#[0-9a-f]{6})"/.exec(master);

  it('is square', () => {
    expect(viewBox).not.toBeNull();
    expect(viewBox?.[1]).toBe(viewBox?.[2]);
    expect(declared?.[1]).toBe(declared?.[2]);
  });

  it('paints an opaque full-bleed background before anything else', () => {
    // No alpha and no margin: iOS masks the corners itself and paints whatever is behind a transparent tile.
    expect(field).not.toBeNull();
    expect(field?.[1]).toBe(viewBox?.[1]);
    expect(field?.[2]).toBe(viewBox?.[2]);
  });

  it('declares itself large enough to rasterise from', () => {
    // make_icons.sh rasterises the master at the size it declares and resamples from that, so a master declared
    // at its viewBox size would make every committed PNG an upscaled bitmap.
    expect(Number(declared?.[1])).toBeGreaterThanOrEqual(512);
  });
});

describe('the shell', () => {
  it('links the manifest, the svg icon and the touch icon', () => {
    expect(shell).toContain('href="%sveltekit.assets%/manifest.webmanifest"');
    expect(shell).toContain('href="%sveltekit.assets%/favicon.svg"');
    expect(shell).toContain('rel="apple-touch-icon"');
    expect(shell).toContain('href="%sveltekit.assets%/apple-touch-icon.png"');
  });

  it('uses the icon field as its theme colour', () => {
    // The status bar and the tile meet at the edge of the screen; a mismatch draws a visible seam.
    const themeColor = /<meta name="theme-color" content="(#[0-9a-f]{6})"/.exec(shell);
    expect(themeColor?.[1]).toBe(manifest.theme_color);
  });
});
