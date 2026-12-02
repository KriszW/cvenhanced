// The one theme of the extension: the web app's palette, fonts and radii (copied from
// service/frontend/src/theme.ts, which is the source; keep the two equal), so the panel, the options
// page, the toolbar badge and the icons look like CVEnhanced. No colour literal may appear anywhere
// else in the extension (lint). Only types are imported, so the build config can read the palette.
import type { CSSVariablesResolver, MantineColorsTuple, MantineThemeOverride } from '@mantine/core';

// Mineral emerald-spruce brand scale. Shades 8 and 9 carry text on light backgrounds (links, light
// variants) and filled button backgrounds with white text: verified >= 4.5:1 in both schemes.
export const brand: MantineColorsTuple = [
  '#e7faf6',
  '#c8f1e8',
  '#94e2d2',
  '#5fd1bc',
  '#38bfa7',
  '#22ab93',
  '#139680',
  '#0a826f',
  '#067160',
  '#045a4c',
];

// Burnished amber accent for review states and high-signal highlights.
export const accent: MantineColorsTuple = [
  '#fff5e6',
  '#fde8c8',
  '#fad096',
  '#f6b661',
  '#f2a13b',
  '#e88e20',
  '#d27a10',
  '#b46507',
  '#854700',
  '#6a3700',
];

// Deep architectural mineral obsidian-ink scale for dark mode (replaces flat neutral gray).
export const dark: MantineColorsTuple = [
  '#eef3f6',
  '#a3b1bf',
  '#7c8d9e',
  '#455666',
  '#283440',
  '#1c262f',
  '#141b21',
  '#0e1317',
  '#0a0e12',
  '#06090c',
];

/** Colours used outside Mantine: the toolbar badge and the generated icons. */
export const palette = {
  badgeBackground: brand[8],
  badgeText: '#ffffff',
  iconBackground: brand[8],
  iconForeground: '#ffffff',
} as const;

/**
 * The autofill's marks on a web page (outlines around the fields it filled) and its bar. The
 * outlines must stand out on any page, light or dark: strong shades, 2–3 px wide. Green: from
 * the profile or the CV; amber: to check; grey dashed: sensitive, left for you; red: required and
 * still empty. The bar uses the panel's dark shades (`overlay`), or its light ones (`overlayLight`).
 */
export const fillMarks = {
  filled: brand[6],
  review: accent[6],
  sensitive: '#7c8d9e',
  missing: '#e03131',
} as const;

export const overlay = {
  background: '#0e1317',
  surface: '#141b21',
  border: '#283440',
  text: '#a3b1bf',
  strongText: '#eef3f6',
  focus: brand[3],
  buttonBackground: brand[8],
  buttonText: '#ffffff',
  shadow: 'rgba(0, 0, 0, 0.5)',
} as const;

/**
 * The bar in the light scheme (the owner's setting, or the browser's with "System"): architectural
 * stone paper shades matching the panel in light mode. Text stays above 7:1 on its background.
 */
export const overlayLight: Record<keyof typeof overlay, string> = {
  background: '#ffffff',
  surface: '#f4f6f7',
  border: '#d8e0e6',
  text: '#4c5b6a',
  strongText: '#11181f',
  focus: brand[8],
  buttonBackground: brand[8],
  buttonText: '#ffffff',
  shadow: 'rgba(17, 24, 31, 0.16)',
};

/** Fades the last visible line of clipped text out (an alpha mask; its colour is never shown). */
export const fadeOutMask = 'linear-gradient(to bottom, #000 0%, #000 55%, transparent 100%)';

const fontStack =
  "'Plus Jakarta Sans Variable', system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif";

/**
 * The web app's default scheme (kept equal to it, scripts/check-theme-sync.mjs). The extension
 * itself follows the browser's scheme unless the owner picks one in the options (D-30): its pages
 * use Mantine's `auto` scheme, or the forced one; see src/shared/ui/app.tsx.
 */
export const defaultColorScheme = 'dark' as const;

export const theme: MantineThemeOverride = {
  primaryColor: 'brand',
  primaryShade: { light: 8, dark: 8 },
  colors: { brand, accent, dark },
  autoContrast: true,
  luminanceThreshold: 0.4,
  fontFamily: fontStack,
  fontFamilyMonospace: "ui-monospace, 'Cascadia Code', 'SFMono-Regular', Menlo, Consolas, 'Liberation Mono', monospace",
  headings: { fontFamily: fontStack, fontWeight: '650' },
  defaultRadius: 'md',
  radius: { xs: '3px', sm: '6px', md: '10px', lg: '14px', xl: '20px' },
  cursorType: 'pointer',
  focusRing: 'auto',
  respectReducedMotion: true,
};

/**
 * Semantic surface, ink, border and typography tokens for both colour schemes.
 * Secondary text (`--mantine-color-dimmed`) stays above 6:1 in both dark and light modes.
 */
export const cssVariablesResolver: CSSVariablesResolver = () => ({
  variables: {
    '--cve-font-display': "'Source Serif 4 Variable', Georgia, 'Times New Roman', serif",
    '--cve-text-h2': '1.25rem',
    '--cve-text-body': '0.9375rem',
    '--cve-text-sm': '0.84375rem',
    '--cve-ease-out': 'cubic-bezier(0.22, 1, 0.36, 1)',
  },
  light: {
    '--mantine-color-body': '#f4f6f7',
    '--mantine-color-text': '#11181f',
    '--mantine-color-dimmed': '#4c5b6a',
    '--cve-surface': '#ffffff',
    '--cve-surface-subtle': '#eaeff2',
    '--cve-surface-hover': '#edf2f5',
    '--cve-header-bg': 'rgba(244, 246, 247, 0.86)',
    '--cve-border': '#d8e0e6',
    '--cve-border-strong': '#b8c5d0',
    '--cve-brand-ink': '#067160',
    '--cve-brand-tint': 'rgba(6, 113, 96, 0.08)',
    '--cve-brand-tint-strong': 'rgba(6, 113, 96, 0.15)',
    '--cve-accent-ink': '#854700',
    '--cve-accent-tint': 'rgba(133, 71, 0, 0.09)',
    '--cve-shadow-sm': '0 1px 2px rgba(17, 24, 31, 0.04), 0 4px 14px rgba(17, 24, 31, 0.03)',
    '--cve-shadow-md': '0 2px 8px rgba(17, 24, 31, 0.06), 0 12px 28px rgba(17, 24, 31, 0.05)',
  },
  dark: {
    '--mantine-color-body': '#0e1317',
    '--mantine-color-text': '#eef3f6',
    '--mantine-color-dimmed': '#a3b1bf',
    '--cve-surface': '#141b21',
    '--cve-surface-subtle': '#1a232b',
    '--cve-surface-hover': '#1f2a33',
    '--cve-header-bg': 'rgba(14, 19, 23, 0.84)',
    '--cve-border': '#25313c',
    '--cve-border-strong': '#384958',
    '--cve-brand-ink': '#5fd1bc',
    '--cve-brand-tint': 'rgba(56, 191, 167, 0.12)',
    '--cve-brand-tint-strong': 'rgba(56, 191, 167, 0.2)',
    '--cve-accent-ink': '#f6b661',
    '--cve-accent-tint': 'rgba(242, 161, 59, 0.12)',
    '--cve-shadow-sm': '0 1px 2px rgba(0, 0, 0, 0.28), 0 6px 18px rgba(0, 0, 0, 0.22)',
    '--cve-shadow-md': '0 4px 12px rgba(0, 0, 0, 0.34), 0 18px 36px rgba(0, 0, 0, 0.28)',
  },
});
