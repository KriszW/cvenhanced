// The manifest source. The build (vite.config.ts) writes it to dist/manifest.json with the
// package version. Permissions are explained in README.md ("Permissions").

export interface ManifestOptions {
  version: string;
  /**
   * Extra host permissions granted at install. Empty for the real build; the browser-test build
   * adds the test backend and the fixture server, because a test cannot click Chrome's
   * permission prompt (README.md, "Browser tests").
   */
  testHostPermissions?: string[];
}

export function buildManifest({ version, testHostPermissions = [] }: ManifestOptions): chrome.runtime.ManifestV3 {
  return {
    manifest_version: 3,
    name: '__MSG_extName__',
    short_name: '__MSG_extShortName__',
    description: '__MSG_extDescription__',
    default_locale: 'en',
    version,
    // chrome.sidePanel with openPanelOnActionClick and per-document messaging.
    minimum_chrome_version: '116',
    icons: { '16': 'icons/icon-16.png', '32': 'icons/icon-32.png', '48': 'icons/icon-48.png', '128': 'icons/icon-128.png' },
    action: {
      default_title: '__MSG_actionTitle__',
      default_icon: { '16': 'icons/icon-16.png', '32': 'icons/icon-32.png' },
    },
    side_panel: { default_path: 'sidepanel.html' },
    options_ui: { page: 'options.html', open_in_tab: true },
    background: { service_worker: 'service-worker.js', type: 'module' },
    permissions: ['storage', 'sidePanel', 'activeTab', 'scripting', 'downloads', 'notifications', 'alarms'],
    // Only the backend address the user enters is ever requested (at pairing).
    optional_host_permissions: ['http://*/*', 'https://*/*'],
    ...(testHostPermissions.length > 0 ? { host_permissions: testHostPermissions } : {}),
    content_scripts: [
      {
        matches: ['http://*/*', 'https://*/*'],
        js: ['content.js'],
        run_at: 'document_idle',
        all_frames: false,
      },
    ],
    content_security_policy: { extension_pages: "script-src 'self'; object-src 'self'" },
  };
}
