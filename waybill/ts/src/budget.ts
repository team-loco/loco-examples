/** Allows a number of calls a minute and refuses the rest. Unused calls do not add up past a minute. */
export class Budget {
  readonly #perMinute: number;
  #left: number;
  #updatedAt: number;

  constructor(perMinute: number, now = Date.now()) {
    this.#perMinute = perMinute;
    this.#left = perMinute;
    this.#updatedAt = now;
  }

  take(now = Date.now()): boolean {
    const earned = ((now - this.#updatedAt) / 60_000) * this.#perMinute;
    this.#left = Math.min(this.#perMinute, this.#left + earned);
    this.#updatedAt = now;
    if (this.#left < 1) return false;
    this.#left -= 1;
    return true;
  }
}
