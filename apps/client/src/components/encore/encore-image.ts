export interface EncoreCard {
  brand: string;
  year: number;
  youAre: string;
  persona: string;
  artistsLabel: string;
  artists: string[];
  tracksLabel: string;
  tracks: { title: string; artist: string }[];
  minutesLabel: string;
  minutes: string;
  genreLabel?: string;
  genre?: string;
  footer: string;
}

const WIDTH = 1080;
const HEIGHT = 1920;
const MARGIN = 96;

function fit(ctx: CanvasRenderingContext2D, text: string, maxWidth: number) {
  if (ctx.measureText(text).width <= maxWidth) {
    return text;
  }

  let end = text.length;
  while (end > 0 && ctx.measureText(`${text.slice(0, end)}…`).width > maxWidth) {
    end--;
  }
  return `${text.slice(0, end)}…`;
}

async function prepareCanvas(width: number, height: number) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new Error('canvas unavailable');
  }

  await document.fonts.ready;
  const hue = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--hue')) || 280;
  const family = getComputedStyle(document.body).fontFamily;
  const font = (weight: number, size: number) => `${weight} ${size}px ${family}`;

  const background = ctx.createLinearGradient(0, 0, width * 0.4, height);
  background.addColorStop(0, `oklch(0.34 0.15 ${hue})`);
  background.addColorStop(1, `oklch(0.14 0.07 ${hue + 60})`);
  ctx.fillStyle = background;
  ctx.fillRect(0, 0, width, height);
  for (const [x, y, r, shift] of [
    [width * 0.1, height * 0.12, Math.max(width, height) * 0.32, 30],
    [width * 0.95, height * 0.8, Math.max(width, height) * 0.36, 90],
  ]) {
    const glow = ctx.createRadialGradient(x, y, 0, x, y, r);
    glow.addColorStop(0, `oklch(0.62 0.22 ${hue + shift} / 0.55)`);
    glow.addColorStop(1, `oklch(0.62 0.22 ${hue + shift} / 0)`);
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, width, height);
  }

  return { canvas, ctx, hue, font };
}

function toPng(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('image encoding failed'))), 'image/png'));
}

const COVER = 1000;

export async function renderEncoreCover({ brand, year, caption }: { brand: string; year: number; caption: string }): Promise<Blob> {
  const { canvas, ctx, hue, font } = await prepareCanvas(COVER, COVER);

  const [cx, cy, radius] = [COVER * 0.8, COVER * 0.27, COVER * 0.36];
  ctx.save();
  ctx.shadowColor = 'rgba(0, 0, 0, 0.5)';
  ctx.shadowBlur = 60;
  ctx.fillStyle = '#0d0d0f';
  ctx.beginPath();
  ctx.arc(cx, cy, radius, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
  ctx.strokeStyle = 'rgba(255, 255, 255, 0.06)';
  ctx.lineWidth = 2;
  for (let r = radius * 0.4; r < radius - 6; r += 9) {
    ctx.beginPath();
    ctx.arc(cx, cy, r, 0, Math.PI * 2);
    ctx.stroke();
  }
  const sheen = ctx.createLinearGradient(cx - radius, cy - radius, cx + radius, cy + radius);
  sheen.addColorStop(0.35, 'rgba(255, 255, 255, 0)');
  sheen.addColorStop(0.5, 'rgba(255, 255, 255, 0.12)');
  sheen.addColorStop(0.65, 'rgba(255, 255, 255, 0)');
  ctx.fillStyle = sheen;
  ctx.beginPath();
  ctx.arc(cx, cy, radius, 0, Math.PI * 2);
  ctx.fill();
  ctx.fillStyle = `oklch(0.66 0.22 ${hue + 40})`;
  ctx.beginPath();
  ctx.arc(cx, cy, radius * 0.34, 0, Math.PI * 2);
  ctx.fill();
  ctx.fillStyle = '#0d0d0f';
  ctx.beginPath();
  ctx.arc(cx, cy, 12, 0, Math.PI * 2);
  ctx.fill();

  ctx.fillStyle = 'white';
  ctx.globalAlpha = 0.8;
  ctx.font = font(700, 40);
  ctx.letterSpacing = '14px';
  ctx.fillText(brand.toUpperCase(), 124, 180);
  ctx.letterSpacing = '0px';
  ctx.globalAlpha = 1;

  ctx.font = font(900, 300);
  ctx.lineWidth = 3;
  ctx.strokeStyle = 'white';
  for (const [baseline, alpha] of [
    [470, 0.18],
    [595, 0.4],
  ]) {
    ctx.globalAlpha = alpha;
    ctx.strokeText(String(year), 112, baseline);
  }
  ctx.globalAlpha = 1;
  ctx.fillText(String(year), 112, 720);

  ctx.globalAlpha = 0.8;
  ctx.font = font(600, 40);
  ctx.fillText(caption, 124, 800);
  ctx.globalAlpha = 1;

  return toPng(canvas);
}

export async function renderEncoreImage(card: EncoreCard): Promise<Blob> {
  const { canvas, ctx, font } = await prepareCanvas(WIDTH, HEIGHT);

  const width = WIDTH - MARGIN * 2;
  ctx.fillStyle = 'white';
  ctx.textBaseline = 'alphabetic';

  ctx.globalAlpha = 0.75;
  ctx.font = font(700, 34);
  ctx.letterSpacing = '12px';
  ctx.fillText(card.brand.toUpperCase(), MARGIN, 170);
  ctx.letterSpacing = '0px';
  ctx.globalAlpha = 1;

  ctx.font = font(900, 240);
  ctx.fillText(String(card.year), MARGIN - 10, 400);

  ctx.globalAlpha = 0.8;
  ctx.font = font(500, 42);
  ctx.fillText(card.youAre, MARGIN, 500);
  ctx.globalAlpha = 1;
  ctx.font = font(900, 84);
  ctx.fillText(fit(ctx, card.persona, width), MARGIN, 590);

  let y = 720;
  ctx.globalAlpha = 0.65;
  ctx.font = font(700, 32);
  ctx.letterSpacing = '4px';
  ctx.fillText(card.artistsLabel.toUpperCase(), MARGIN, y);
  ctx.letterSpacing = '0px';
  ctx.globalAlpha = 1;
  for (const [i, name] of card.artists.entries()) {
    y += 66;
    ctx.globalAlpha = 0.5;
    ctx.font = font(800, 50);
    ctx.fillText(String(i + 1), MARGIN, y);
    ctx.globalAlpha = 1;
    ctx.font = font(700, 50);
    ctx.fillText(fit(ctx, name, width - 70), MARGIN + 70, y);
  }

  y += 100;
  ctx.globalAlpha = 0.65;
  ctx.font = font(700, 32);
  ctx.letterSpacing = '4px';
  ctx.fillText(card.tracksLabel.toUpperCase(), MARGIN, y);
  ctx.letterSpacing = '0px';
  ctx.globalAlpha = 1;
  for (const [i, track] of card.tracks.entries()) {
    y += 84;
    ctx.globalAlpha = 0.5;
    ctx.font = font(800, 50);
    ctx.fillText(String(i + 1), MARGIN, y);
    ctx.globalAlpha = 1;
    ctx.font = font(700, 46);
    ctx.fillText(fit(ctx, track.title, width - 70), MARGIN + 70, y);
    ctx.globalAlpha = 0.65;
    ctx.font = font(500, 30);
    ctx.fillText(fit(ctx, track.artist, width - 70), MARGIN + 70, y + 36);
    ctx.globalAlpha = 1;
  }

  const bottom = HEIGHT - 220;
  ctx.globalAlpha = 0.65;
  ctx.font = font(700, 30);
  ctx.fillText(card.minutesLabel.toUpperCase(), MARGIN, bottom);
  if (card.genreLabel && card.genre) {
    ctx.fillText(card.genreLabel.toUpperCase(), WIDTH / 2, bottom);
  }
  ctx.globalAlpha = 1;
  ctx.font = font(900, 76);
  ctx.fillText(card.minutes, MARGIN, bottom + 80);
  if (card.genre) {
    ctx.fillText(fit(ctx, card.genre, width / 2), WIDTH / 2, bottom + 80);
  }

  ctx.globalAlpha = 0.5;
  ctx.font = font(600, 30);
  ctx.fillText(card.footer, MARGIN, HEIGHT - 70);
  ctx.globalAlpha = 1;

  return toPng(canvas);
}

export async function shareEncoreImage(blob: Blob, filename: string, title: string) {
  const file = new File([blob], filename, { type: 'image/png' });
  if (navigator.canShare?.({ files: [file] })) {
    try {
      await navigator.share({ files: [file], title });
      return;
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') {
        return;
      }
    }
  }

  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  URL.revokeObjectURL(url);
}
