import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiError, BACKEND, fakeBackend, TAILORING_ID, TOKEN, type FakeBackend } from '../../test/backend';
import { installFakeChrome, pageSender, type FakeChrome } from '../../test/chrome';
import { dataUrl, filenameFromDisposition, MAX_DATA_URL_CHARS, safeDownloadName } from './download';
import { dispatch } from './handlers';

describe('the file name', () => {
  it('reads filename* (UTF-8) before the ASCII filename, as the backend sends both', () => {
    expect(
      filenameFromDisposition(`attachment; filename="_rv_z T_k_r - Example Kft - Engineer.pdf"; filename*=UTF-8''%C3%81rv%C3%ADz%20T%C3%BCk%C3%B6r%20-%20Example%20Kft%20-%20Engineer.pdf`),
    ).toBe('Árvíz Tükör - Example Kft - Engineer.pdf');
    expect(filenameFromDisposition('attachment; filename="Jordan Sample - CV.pdf"')).toBe('Jordan Sample - CV.pdf');
    expect(filenameFromDisposition('attachment; filename=plain.docx')).toBe('plain.docx');
    expect(filenameFromDisposition(`attachment; filename="fallback.pdf"; filename*=UTF-8''%E0%A4%A`)).toBe('fallback.pdf');
    expect(filenameFromDisposition('attachment')).toBeNull();
    expect(filenameFromDisposition(null)).toBeNull();
  });

  it.each([
    ['Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf', 'pdf', 'Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf'],
    ['Jordan Sample - Example - Engineer', 'docx', 'Jordan Sample - Example - Engineer.docx'],
    ['../../etc/passwd', 'pdf', '_.._etc_passwd.pdf'],
    ['C:\\Users\\x\\cv.pdf', 'pdf', 'C__Users_x_cv.pdf'],
    ['What? <Lead>: "QA" | *Now*.pdf', 'pdf', 'What_ _Lead__ _QA_ _ _Now_.pdf'],
    ['  .hidden name. ', 'pdf', 'hidden name.pdf'],
    ['tab\tand\nnewline.pdf', 'pdf', 'tab_and_newline.pdf'],
    ['CON.pdf', 'pdf', '_CON.pdf'],
    ['', 'pdf', 'cvenhanced-cv.pdf'],
    [null, 'docx', 'cvenhanced-cv.docx'],
    ['...', 'pdf', 'cvenhanced-cv.pdf'],
  ] as const)('%j as %s → %j', (name, format, expected) => {
    expect(safeDownloadName(name, format, 'cvenhanced-cv')).toBe(expected);
  });

  it('keeps long names under the limit and their extension', () => {
    const name = safeDownloadName(`${'Very long company name '.repeat(20)}.pdf`, 'pdf', 'x');
    expect(name.length).toBeLessThanOrEqual(154);
    expect(name.endsWith('.pdf')).toBe(true);
    expect(name).not.toMatch(/\s\.pdf$/);
  });
});

describe('dataUrl', () => {
  it('encodes bytes as base64, also in large chunks', () => {
    expect(dataUrl(new TextEncoder().encode('%PDF-1.7'), 'application/pdf')).toBe(`data:application/pdf;base64,${btoa('%PDF-1.7')}`);
    const big = new Uint8Array(100_000).map((_, i) => i % 256);
    const url = dataUrl(big, 'application/pdf');
    const decoded = Uint8Array.from(atob(url.slice(url.indexOf(',') + 1)), (c) => c.charCodeAt(0));
    expect(decoded).toEqual(big);
  });
});

describe('tailoring/download', () => {
  let chrome: FakeChrome;
  let backend: FakeBackend;
  const pdf = (headers: Record<string, string> = {}, bytes = new TextEncoder().encode('%PDF-1.7 tailored')) =>
    new Response(bytes, {
      status: 200,
      headers: {
        'Content-Type': 'application/pdf',
        'Content-Disposition': `attachment; filename="Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf"; filename*=UTF-8''Jordan%20Sample%20-%20Example%20Systems%20Kft%20-%20Senior%20Go%20Engineer.pdf`,
        ...headers,
      },
    });
  const download = (document: 'cv' | 'cover_letter', format: 'pdf' | 'docx') =>
    dispatch({ type: 'tailoring/download', payload: { tailoringId: TAILORING_ID, document, format } }, pageSender());

  beforeEach(async () => {
    chrome = installFakeChrome();
    backend = fakeBackend();
    vi.stubGlobal('fetch', backend.fetch);
    await chrome.storage.local.set({ backendUrl: BACKEND, token: TOKEN });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches the export with the token and saves it under the backend\'s name', async () => {
    backend.on('GET', '/api/v1/tailorings/{id}/export', pdf());
    expect(await download('cv', 'pdf')).toEqual({ ok: true, data: { filename: 'Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf' } });
    const [call] = backend.calls;
    expect(call?.path).toBe(`/api/v1/tailorings/${TAILORING_ID}/export`);
    expect(call?.url.searchParams.get('format')).toBe('pdf');
    expect(call?.authorization).toBe(`Bearer ${TOKEN}`);
    expect(chrome.downloads.download).toHaveBeenCalledWith({
      url: `data:application/pdf;base64,${btoa('%PDF-1.7 tailored')}`,
      filename: 'Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf',
      conflictAction: 'uniquify',
      saveAs: false,
    });
  });

  it('downloads the cover letter as DOCX from its own endpoint', async () => {
    const docx = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';
    backend.on(
      'GET',
      '/api/v1/tailorings/{id}/cover-letter/export',
      new Response(new TextEncoder().encode('PK'), { status: 200, headers: { 'Content-Type': docx, 'Content-Disposition': 'attachment; filename="Jordan Sample - Cover letter.docx"' } }),
    );
    expect(await download('cover_letter', 'docx')).toEqual({ ok: true, data: { filename: 'Jordan Sample - Cover letter.docx' } });
    expect(backend.calls[0]?.url.searchParams.get('format')).toBe('docx');
    expect(chrome.downloads.download).toHaveBeenCalledWith(expect.objectContaining({ url: `data:${docx};base64,${btoa('PK')}` }));
  });

  it('maps the backend\'s refusals and failures', async () => {
    backend.once('GET', '/api/v1/tailorings/{id}/export', apiError(409, 'TAILORING_NOT_READY'));
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'api', statusName: 'TAILORING_NOT_READY' } });
    backend.once('GET', '/api/v1/tailorings/{id}/export', apiError(503, 'RENDER_UNAVAILABLE'));
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'api', statusName: 'RENDER_UNAVAILABLE' } });
    backend.fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'));
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'network' } });
    // A 200 that is not the file (another server at the address).
    backend.once('GET', '/api/v1/tailorings/{id}/export', new Response('<html></html>', { status: 200, headers: { 'Content-Type': 'text/html' } }));
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'download_failed' } });
    expect(chrome.downloads.download).not.toHaveBeenCalled();
  });

  it('refuses a file over the data: URL limit, and reports an interrupted download', async () => {
    backend.once('GET', '/api/v1/tailorings/{id}/export', pdf({}, new Uint8Array(Math.ceil((MAX_DATA_URL_CHARS * 3) / 4) + 10)));
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'download_too_large' } });

    chrome.downloads.nextState = 'interrupted';
    backend.once('GET', '/api/v1/tailorings/{id}/export', pdf());
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'download_failed' } });

    chrome.downloads.download.mockRejectedValueOnce(new Error('Invalid filename'));
    backend.once('GET', '/api/v1/tailorings/{id}/export', pdf());
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'download_failed' } });
  });

  it('needs a paired extension', async () => {
    await chrome.storage.local.remove('token');
    expect(await download('cv', 'pdf')).toEqual({ ok: false, error: { code: 'not_paired' } });
    expect(backend.fetch).not.toHaveBeenCalled();
  });
});
