import { CanDeactivateFn } from '@angular/router';

/** Asks before a bill with unsaved lines is left. Kept apart so the screen itself stays lazy. */
export const billingLeaveGuard: CanDeactivateFn<{ canLeave(): boolean }> = (c) => c.canLeave();
