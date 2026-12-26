import { CustomerDialogResult } from './customer-dialog.component';

/** Where reception goes after the add dialog, and the line to show. */
export interface ReceptionNext {
  commands: (string | number)[];
  queryParams?: Record<string, string | number>;
  message: string;
}

/**
 * After reception saves a visitor or marks a visit (Keyur, Dec 26): a visitor without a visiting card
 * photo goes to their page for the card, which then returns to the visitor list; one with a card goes
 * straight to today's visitor list. A customer saved with no exhibition opens their page as before.
 */
export function receptionNext(r: CustomerDialogResult): ReceptionNext {
  const eid = r.visit_exhibition_id;
  if (!eid) {
    return {
      commands: ['/customers', r.id],
      message: r.existing ? `${r.name} is already in the list` : `${r.name} added`,
    };
  }
  const marked = r.visit_already
    ? `${r.name} was already marked as a visitor`
    : `${r.name} marked as a visitor`;
  if (!r.card_photo_key) {
    return {
      commands: ['/customers', r.id],
      queryParams: { visitorsOf: eid },
      message: `${marked}. Take the visiting card photo next.`,
    };
  }
  return { commands: ['/exhibitions', eid], queryParams: { tab: 'visitors' }, message: marked };
}
