// Draws the extension's icons from the theme's colours and writes them as PNG, so no image
// (and no colour literal) has to live outside src/theme.ts. Used by vite.config.ts.
import { crc32, deflateSync } from 'node:zlib';

type Rgb = readonly [number, number, number];

export function hexToRgb(hex: string): Rgb {
  const match = /^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex);
  if (!match) throw new Error(`not a #rrggbb colour: ${hex}`);
  return [parseInt(match[1] ?? '0', 16), parseInt(match[2] ?? '0', 16), parseInt(match[3] ?? '0', 16)];
}

function chunk(type: string, data: Buffer): Buffer {
  const length = Buffer.alloc(4);
  length.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body) >>> 0);
  return Buffer.concat([length, body, crc]);
}

/** RGBA pixels (row-major) to a PNG file. */
export function encodePng(width: number, height: number, rgba: Uint8Array): Buffer {
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header[8] = 8; // bit depth
  header[9] = 6; // RGBA
  const rows = Buffer.alloc((width * 4 + 1) * height);
  for (let y = 0; y < height; y++) {
    rows[y * (width * 4 + 1)] = 0; // no filter
    Buffer.from(rgba.buffer, rgba.byteOffset + y * width * 4, width * 4).copy(rows, y * (width * 4 + 1) + 1);
  }
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', header),
    chunk('IDAT', deflateSync(rows, { level: 9 })),
    chunk('IEND', Buffer.alloc(0)),
  ]);
}

/** Coverage (0..1) of the icon's shapes at a point in unit coordinates (0..1). */
function shape(x: number, y: number): { background: boolean; mark: boolean } {
  // Rounded square.
  const r = 0.22;
  const dx = Math.max(r - x, x - (1 - r), 0);
  const dy = Math.max(r - y, y - (1 - r), 0);
  const background = dx * dx + dy * dy <= r * r;
  // A "C": a ring open to the right, and a small check-like bar inside.
  const cx = x - 0.5;
  const cy = y - 0.5;
  const distance = Math.sqrt(cx * cx + cy * cy);
  const angle = Math.atan2(cy, cx);
  const ring = distance >= 0.2 && distance <= 0.31 && Math.abs(angle) >= 0.75;
  const bar = x >= 0.47 && x <= 0.68 && y >= 0.455 && y <= 0.545;
  return { background, mark: ring || bar };
}

/** The icon at one size: the mark in `foreground` on a rounded square of `background`. */
export function iconPng(size: number, background: string, foreground: string): Buffer {
  const bg = hexToRgb(background);
  const fg = hexToRgb(foreground);
  const samples = 4;
  const rgba = new Uint8Array(size * size * 4);
  for (let py = 0; py < size; py++) {
    for (let px = 0; px < size; px++) {
      let inside = 0;
      let mark = 0;
      for (let sy = 0; sy < samples; sy++) {
        for (let sx = 0; sx < samples; sx++) {
          const s = shape((px + (sx + 0.5) / samples) / size, (py + (sy + 0.5) / samples) / size);
          if (s.background) {
            inside++;
            if (s.mark) mark++;
          }
        }
      }
      const total = samples * samples;
      const markShare = inside === 0 ? 0 : mark / inside;
      const i = (py * size + px) * 4;
      for (let c = 0; c < 3; c++) {
        rgba[i + c] = Math.round((bg[c] ?? 0) * (1 - markShare) + (fg[c] ?? 0) * markShare);
      }
      rgba[i + 3] = Math.round((inside / total) * 255);
    }
  }
  return encodePng(size, size, rgba);
}
