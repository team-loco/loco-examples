export const dayChoices = [1, 7, 30];
export const magnitudeChoices = [0, 2.5, 4.5, 6];

export interface Filters {
  days: number;
  magnitude: number;
}

/** Reads the filters from a page's address. A value that is not a choice falls back to the default. */
export function filters(days: string | undefined, magnitude: string | undefined): Filters {
  const among = (choices: number[], text: string | undefined, fallback: number) =>
    choices.find((choice) => String(choice) === text) ?? fallback;
  return { days: among(dayChoices, days, 7), magnitude: among(magnitudeChoices, magnitude, 2.5) };
}
