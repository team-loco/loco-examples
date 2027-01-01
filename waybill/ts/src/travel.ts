export interface Point {
  x: number;
  y: number;
}

/** The point reached by going a distance straight towards a target, and whether that is the target. */
export function travel(from: Point, to: Point, km: number): Point & { arrived: boolean } {
  const left = Math.hypot(to.x - from.x, to.y - from.y);
  if (left <= km) return { x: to.x, y: to.y, arrived: true };
  const share = km / left;
  return { x: from.x + (to.x - from.x) * share, y: from.y + (to.y - from.y) * share, arrived: false };
}
