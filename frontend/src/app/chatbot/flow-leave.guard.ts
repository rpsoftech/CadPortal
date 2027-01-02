import { CanDeactivateFn } from '@angular/router';

/** Asks before a flow with unsaved steps is left. Kept apart so the editor itself stays lazy. */
export const flowLeaveGuard: CanDeactivateFn<{ canLeave(): boolean }> = (c) => c.canLeave();
