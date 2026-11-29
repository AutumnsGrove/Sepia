/**
 * The cover wall's one piece of logic: what a cover is called. The picture is decorative, so the name has to carry
 * the title and the rating, the two facts a sighted person reads off the cover and the stars under it.
 */
export function wallName(title: string, quarters: number | null | undefined): string {
  const name = title.trim() === '' ? 'Untitled' : title.trim();
  if (quarters === null || quarters === undefined || quarters <= 0) return name;
  return `${name}, ${quarters / 4} out of 5 stars`;
}
