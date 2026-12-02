// Downloads of a tailored CV or its cover letter: the worker fetches the export with the token
// (D-26) and saves it with chrome.downloads under the name the backend gave it.
import { ExtensionError, type ExportDocument, type ExportFormat } from '../shared/messages';
import { requireBackend, statusNameOf, toExtensionError } from './api';
import { TIMEOUTS } from './remote';

export const MIME_TYPES: Record<ExportFormat, string> = {
  pdf: 'application/pdf',
  docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
};

/**
 * A service worker has no URL.createObjectURL, so the file goes to chrome.downloads as a data:
 * URL, which Chrome takes up to its URL limit (2 MiB): a file up to about 1.5 MB. A tailored CV
 * or a letter is a fraction of that.
 */
export const MAX_DATA_URL_CHARS = 2 * 1024 * 1024 - 64;

/** How long a download may take to finish before the worker answers anyway. */
const DOWNLOAD_WAIT_MS = 15_000;

/** The file name of a Content-Disposition header: `filename*` (RFC 5987, UTF-8) first, else `filename`. */
export function filenameFromDisposition(header: string | null): string | null {
  if (header === null) return null;
  const extended = /filename\*\s*=\s*([^;]+)/i.exec(header)?.[1]?.trim();
  if (extended !== undefined) {
    const parts = /^([\w-]+)'[^']*'(.+)$/.exec(extended);
    if (parts?.[1] !== undefined && parts[2] !== undefined && /^utf-8$/i.test(parts[1])) {
      try {
        return decodeURIComponent(parts[2]);
      } catch {
        // A broken encoding: fall back to the plain name.
      }
    }
  }
  const quoted = /filename\s*=\s*"((?:[^"\\]|\\.)*)"/i.exec(header)?.[1];
  if (quoted !== undefined) return quoted.replace(/\\(.)/g, '$1');
  return /filename\s*=\s*([^;\s]+)/i.exec(header)?.[1] ?? null;
}

const WINDOWS_RESERVED = /^(con|prn|aux|nul|com[0-9]|lpt[0-9]|conin\$|conout\$|clock\$)$/i;
/** Long enough for "<name> - <company> - <title> - Cover letter", short of path limits. */
const MAX_BASE_CHARS = 150;

/**
 * A name chrome.downloads accepts (it refuses paths, characters file systems refuse, leading or
 * trailing dots and spaces, and Windows device names), ending in the format's extension.
 */
export function safeDownloadName(name: string | null, format: ExportFormat, fallback: string): string {
  const extension = `.${format}`;
  let base = name ?? '';
  if (base.toLowerCase().endsWith(extension)) base = base.slice(0, -extension.length);
  base = base
    // eslint-disable-next-line no-control-regex -- control characters are what is being removed
    .replace(/[\u0000-\u001f\u007f"*/:<>?\\|]/g, '_')
    .replace(/\s+/g, ' ')
    .replace(/^[\s.]+|[\s.]+$/g, '');
  if (base.length > MAX_BASE_CHARS) base = base.slice(0, MAX_BASE_CHARS).replace(/[\s.]+$/g, '');
  if (base === '') base = fallback;
  if (WINDOWS_RESERVED.test(base.split('.')[0] ?? '')) base = `_${base}`;
  return `${base}${extension}`;
}

export function base64Of(bytes: Uint8Array): string {
  let binary = '';
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  return btoa(binary);
}

export function dataUrl(bytes: Uint8Array, mime: string): string {
  return `data:${mime};base64,${base64Of(bytes)}`;
}

/** Resolves when the download completes (or after a while); rejects when Chrome interrupts it. */
function waitForDownload(id: number, timeoutMs = DOWNLOAD_WAIT_MS): Promise<void> {
  return new Promise((resolve, reject) => {
    let settled = false;
    const finish = (error?: ExtensionError): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      chrome.downloads.onChanged.removeListener(listener);
      if (error === undefined) resolve();
      else reject(error);
    };
    const listener = (delta: chrome.downloads.DownloadDelta): void => {
      if (delta.id !== id) return;
      if (delta.state?.current === 'complete') finish();
      else if (delta.state?.current === 'interrupted') finish(new ExtensionError('download_failed'));
    };
    const timer = setTimeout(() => {
      finish();
    }, timeoutMs);
    chrome.downloads.onChanged.addListener(listener);
    // It may have finished before the listener was added.
    chrome.downloads
      .search({ id })
      .then(([item]) => {
        if (item?.state === 'complete') finish();
        else if (item?.state === 'interrupted') finish(new ExtensionError('download_failed'));
      })
      .catch(() => undefined);
  });
}

async function fetchExport(tailoringId: string, document: ExportDocument, format: ExportFormat) {
  const { client } = await requireBackend();
  const init = { params: { path: { id: tailoringId }, query: { format } }, parseAs: 'arrayBuffer' as const, signal: AbortSignal.timeout(TIMEOUTS.export) };
  try {
    return document === 'cv'
      ? await client.GET('/api/v1/tailorings/{id}/export', init)
      : await client.GET('/api/v1/tailorings/{id}/cover-letter/export', init);
  } catch (error) {
    throw toExtensionError(error);
  }
}

/** Fetches the export and saves it in the downloads folder; answers the file name used. */
export async function downloadExport(tailoringId: string, document: ExportDocument, format: ExportFormat): Promise<{ filename: string }> {
  const { data, error, response } = await fetchExport(tailoringId, document, format);
  if (!response.ok) throw new ExtensionError('api', statusNameOf(response, error));
  const mime = MIME_TYPES[format];
  if (data === undefined || !(response.headers.get('Content-Type') ?? '').startsWith(mime)) throw new ExtensionError('download_failed');
  const url = dataUrl(new Uint8Array(data), mime);
  if (url.length > MAX_DATA_URL_CHARS) throw new ExtensionError('download_too_large');
  const fallback = document === 'cv' ? 'cvenhanced-cv' : 'cvenhanced-cover-letter';
  const filename = safeDownloadName(filenameFromDisposition(response.headers.get('Content-Disposition')), format, fallback);
  let id: number;
  try {
    id = await chrome.downloads.download({ url, filename, conflictAction: 'uniquify', saveAs: false });
  } catch {
    throw new ExtensionError('download_failed');
  }
  await waitForDownload(id);
  return { filename };
}
