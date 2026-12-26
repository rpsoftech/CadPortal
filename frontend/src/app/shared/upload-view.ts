/** What an upload shows while it runs: a bar, a percentage with sizes, or the reason it failed. */
export interface UploadView {
  busy: boolean;
  /** 0 to 100, or null while the size is not known yet (the bar then moves without a figure). */
  progress: number | null;
  label: string;
  error: string;
}

export const UPLOAD_IDLE: UploadView = { busy: false, progress: null, label: '', error: '' };

/** Sizes as people read them: "850 KB", "2.4 MB". */
export function sizeText(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** The view for an upload that has sent `loaded` of `total` bytes. */
export function uploadView(loaded: number, total: number): UploadView {
  if (!(total > 0)) return { busy: true, progress: null, label: 'Uploading…', error: '' };
  const pct = Math.min(100, Math.round((100 * loaded) / total));
  const label =
    pct >= 100 ? 'Saving…' : `Uploading ${pct}% (${sizeText(loaded)} of ${sizeText(total)})`;
  return { busy: true, progress: pct, label, error: '' };
}
