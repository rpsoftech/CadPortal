/**
 * Remembers the alloy staff last picked on an order, so every next design
 * added to the order starts with it until they pick another. A design that
 * is made in only one alloy takes that alloy and does not change the memory.
 */
export class OrderAlloyMemory {
  private chosen = '';

  constructor(private readonly fallback: () => string) {}

  /** The alloy a new line starts with: the last one picked, else the portal default. */
  current(): string {
    return this.chosen || this.fallback();
  }

  /** Staff picked an alloy on a line; a locked line's alloy is not remembered. */
  pick(alloy: string, lock = ''): void {
    if (alloy && !lock) this.chosen = alloy;
  }

  /** Starts over from an order's saved lines (the last line's alloy). */
  reset(alloy = ''): void {
    this.chosen = alloy;
  }

  /**
   * The alloy a line should show once its design's lock is known.
   * `now` is the line's alloy, `before` the lock it had until now.
   */
  forLine(lock: string, now: string, before = ''): string {
    if (lock) return lock;
    if (!now || (before && now === before)) return this.current();
    return now;
  }
}
