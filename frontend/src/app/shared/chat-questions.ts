import { ChatField, ChatQuestion } from '../core/exhibitions-api';

/** What each chat question's answer fills, in plain words. */
export const CHAT_FIELD_LABELS: Record<ChatField, string> = {
  name: 'Name',
  shop: 'Shop or firm',
  city: 'City',
};

export const CHAT_FIELDS: ChatField[] = ['name', 'shop', 'city'];

/** Moves the question at i up (-1) or down (+1); out of range leaves the list as it is. */
export function moveQuestion(list: ChatQuestion[], i: number, by: -1 | 1): ChatQuestion[] {
  const j = i + by;
  if (i < 0 || i >= list.length || j < 0 || j >= list.length) return list;
  const out = [...list];
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

/** The details no question asks yet, which a new question can fill. */
export function unusedFields(list: ChatQuestion[]): ChatField[] {
  return CHAT_FIELDS.filter((f) => !list.some((q) => q.field === f));
}

/** The click-to-chat link a chat QR opens: the stall number with the pre-typed first message. */
export function chatLink(number: string, hello: string): string {
  const digits = number.replace(/\D/g, '');
  if (digits.length < 8 || digits.length > 15) return '';
  return `https://wa.me/${digits}?text=${encodeURIComponent(hello)}`;
}
