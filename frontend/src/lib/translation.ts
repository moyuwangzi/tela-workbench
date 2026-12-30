// 提示词互译: what each side of the prompt editor knows about the other. Nothing is translated by itself
// (each translation spends the user's tokens), so the page shows which side has changes the other lacks.

/** the translation into one language */
export interface Draft {
  text: string;
  synced: string; // the text as it was when the two sides last matched
  source: string | null; // the English it matched then (null: never translated)
}
export const emptyDraft = (): Draft => ({ text: "", synced: "", source: null });

/** the English has something the translation lacks: → is due */
export const englishPending = (en: string, d: Draft) => !!en.trim() && (en !== d.source || !d.text.trim());
/** the translation was edited and the English does not have it: ← is due */
export const draftPending = (d: Draft) => !!d.text.trim() && d.text !== d.synced;
/** ← would replace English that was written or changed by hand since the two sides matched */
export const losesEnglish = (en: string, d: Draft) => !!en.trim() && en !== d.source;

// the translations made in this tab, by language and English: opening the same prompt again costs nothing
const MAX = 60;
const memory = new Map<string, string>();
const key = (lang: string, en: string) => `${lang}\n${en}`;
export function remember(lang: string, en: string, text: string): void {
  memory.delete(key(lang, en));
  memory.set(key(lang, en), text);
  if (memory.size > MAX) memory.delete(memory.keys().next().value as string);
}
export function recall(lang: string, en: string): Draft {
  const text = en.trim() ? memory.get(key(lang, en)) : undefined;
  return text === undefined ? emptyDraft() : { text, synced: text, source: en };
}
