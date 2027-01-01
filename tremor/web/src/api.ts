// What the api service answers. The types mirror api/catalog.go; change both together.

export interface Quake {
  id: string;
  time: string;
  magnitude: number;
  place: string;
  longitude: number;
  latitude: number;
  depthKm: number;
  url: string;
}

export interface Search {
  total: number;
  updatedAt: string | null;
  strongest: Quake | null;
  perDay: { day: string; count: number }[];
  quakes: Quake[];
}

export type Details = Quake & { nearby: Quake[] };

export class NotFound extends Error {}

const base = process.env.API_URL;
if (!base) throw new Error("API_URL is not set");

async function get<T>(path: string): Promise<T> {
  const response = await fetch(base + path, { signal: AbortSignal.timeout(5_000) });
  if (response.status === 404) throw new NotFound(path);
  if (!response.ok) throw new Error(`api answered ${response.status} for ${path}`);
  return (await response.json()) as T;
}

export const search = (days: number, minMagnitude: number) =>
  get<Search>(`/quakes?days=${days}&minMagnitude=${minMagnitude}`);

export const details = (id: string) => get<Details>(`/quakes/${encodeURIComponent(id)}`);
