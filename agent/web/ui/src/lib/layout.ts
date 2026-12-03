// SPDX-License-Identifier: GPL-3.0-or-later
// Home grid layout: a small masonry. Each host is placed in the shortest column with its accessories stacked right
// under it, so accessories always sit with their host. Tiles have fixed heights, so the layout is a pure function of
// the list and the width: positions are CSS transforms and reorders glide (no measuring, no layout thrash).

export interface Placed { id: string; x: number; y: number; w: number; h: number }

export function masonry(clusters: { id: string; h: number }[][], width: number, minW = 150, gap = 10) {
  const cols = Math.max(1, Math.floor((Math.max(0, width) + gap) / (minW + gap)));
  const w = Math.max(0, (width - gap * (cols - 1)) / cols);
  const heights = new Array<number>(cols).fill(0), items: Placed[] = [];
  for (const cl of clusters) {
    if (!cl.length) continue;
    let c = 0;
    for (let i = 1; i < cols; i++) if (heights[i] < heights[c] - 0.5) c = i;
    for (const it of cl) {
      items.push({ id: it.id, x: Math.round(c * (w + gap)), y: heights[c], w: Math.floor(w), h: it.h });
      heights[c] += it.h + gap;
    }
  }
  return { items, cols, height: Math.max(0, ...heights.map((h) => h - gap)) };
}
