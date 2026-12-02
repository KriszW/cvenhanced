import { describe, expect, it } from 'vitest';
import { buildManifest } from './manifest';

describe('manifest', () => {
  it('asks only for the permissions the README explains, and no host access at install', () => {
    const manifest = buildManifest({ version: '1.2.3' });
    expect(manifest.version).toBe('1.2.3');
    expect(manifest.permissions).toEqual(['storage', 'sidePanel', 'activeTab', 'scripting', 'downloads', 'notifications', 'alarms']);
    expect(manifest.host_permissions).toBeUndefined();
    expect(manifest.optional_host_permissions).toEqual(['http://*/*', 'https://*/*']);
    expect(manifest.web_accessible_resources).toBeUndefined();
    expect(manifest.externally_connectable).toBeUndefined();
  });

  it('runs the content script in top frames of web pages only', () => {
    const [script, ...rest] = buildManifest({ version: '1.0.0' }).content_scripts ?? [];
    expect(rest).toEqual([]);
    expect(script).toMatchObject({ matches: ['http://*/*', 'https://*/*'], js: ['content.js'], all_frames: false, run_at: 'document_idle' });
  });

  it('takes its texts from chrome.i18n', () => {
    const manifest = buildManifest({ version: '1.0.0' });
    expect(manifest.name).toBe('__MSG_extName__');
    expect(manifest.description).toBe('__MSG_extDescription__');
    expect(manifest.action?.default_title).toBe('__MSG_actionTitle__');
    expect(manifest.default_locale).toBe('en');
  });

  it('adds host permissions only for the browser-test build', () => {
    const manifest = buildManifest({ version: '1.0.0', testHostPermissions: ['http://localhost:8494/*'] });
    expect(manifest.host_permissions).toEqual(['http://localhost:8494/*']);
  });
});
