// Real-browser check of the merge video tool (#365). Not part of `ng test`.
//   cd frontend && npx ng build --configuration development
//   node e2e/merge-video-verification.mjs [outDir]
// Needs ffmpeg and ffprobe on the PATH to make the test files and to inspect the output, and network access to
// cdn.jsdelivr.net for the FFmpeg.wasm core (the only request that may leave localhost; everything else is blocked).
// Serves dist/frontend/browser, uploads real clips of mixed shapes (a landscape video with sound, a portrait video
// without sound, a square photo, a music file), exports through the page's own buttons and checks the downloaded MP4
// with ffprobe: size, duration, audio present, and a frame from each clip by its colour. Also checks the fast join
// (no re-encode), the cancel button, and that nothing but the core is fetched. The pages are served with the
// report-only policy from customHttp.yml as an enforced header, so a worker or wasm step the policy would block fails
// here. Exit 1 on any failure.
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, '..');
const require = createRequire(path.join(root, '/'));
const puppeteer = require('puppeteer');

const outDir = path.resolve(process.argv[2] ?? path.join(os.homedir(), 'shots365/merge-video'));
fs.mkdirSync(outDir, { recursive: true });
const dist = path.join(root, 'dist/frontend/browser');
if (!fs.existsSync(path.join(dist, 'index.html'))) throw new Error('Build first: npx ng build --configuration development');

const work = fs.mkdtempSync(path.join(os.tmpdir(), 'merge-video-'));
const downloadDir = path.join(work, 'downloads');
fs.mkdirSync(downloadDir);
process.on('exit', () => fs.rmSync(work, { recursive: true, force: true }));

const ff = (...a) => execFileSync('ffmpeg', ['-loglevel', 'error', '-y', ...a], { stdio: 'inherit' });
const probe = (file) => JSON.parse(execFileSync('ffprobe', ['-v', 'error', '-show_streams', '-show_format', '-of', 'json', file]).toString());

// --- real test files: one colour per clip so a frame says which clip it came from
const f = (n) => path.join(work, n);
const H264 = ['-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-r', '30'];
ff('-f', 'lavfi', '-i', 'color=c=red:s=640x360:r=30:d=3', '-f', 'lavfi', '-i', 'sine=f=440:d=3', ...H264, '-c:a', 'aac', '-ar', '44100', '-ac', '2', f('red-landscape.mp4'));
ff('-f', 'lavfi', '-i', 'color=c=0x00c800:s=360x640:r=30:d=2', ...H264, f('green-portrait.mp4'));
ff('-f', 'lavfi', '-i', 'color=c=blue:s=300x300', '-frames:v', '1', f('blue-square.png'));
ff('-f', 'lavfi', '-i', 'sine=f=220:d=2', f('music.mp3'));
// two clips with identical settings, for the fast join
ff('-f', 'lavfi', '-i', 'color=c=red:s=480x270:r=30:d=2', '-f', 'lavfi', '-i', 'sine=f=440:d=2', ...H264, '-c:a', 'aac', '-ar', '44100', '-ac', '2', f('same-1.mp4'));
ff('-f', 'lavfi', '-i', 'color=c=0x00c800:s=480x270:r=30:d=2', '-f', 'lavfi', '-i', 'sine=f=330:d=2', ...H264, '-c:a', 'aac', '-ar', '44100', '-ac', '2', f('same-2.mp4'));

// --- the report-only policy from customHttp.yml, sent as an enforced header (as e2e/csp-verification.mjs does)
const yml = fs.readFileSync(path.resolve(root, '../customHttp.yml'), 'utf8');
const policyMatch = /key: Content-Security-Policy-Report-Only\s+value: >-\n((?:\s{10,}.*\n?)+)/.exec(yml);
if (!policyMatch) throw new Error('could not read the report-only policy from customHttp.yml');
const policy = policyMatch[1].split('\n').map((l) => l.trim()).filter(Boolean).join(' ').replace(/;?\s*report-uri [^;]*;?\s*$/, '');

// --- static server with the single page app fallback
const mime = { '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.ico': 'image/x-icon', '.webp': 'image/webp' };
const server = http.createServer((req, res) => {
  let p = '/';
  try {
    p = decodeURIComponent(req.url.split('?')[0]);
  } catch {
    /* a malformed escape gets the app page */
  }
  let file = path.resolve(dist, '.' + path.posix.normalize('/' + p));
  const inside = file === dist || file.startsWith(dist + path.sep);
  if (p.includes('\0') || !inside || !fs.existsSync(file) || fs.statSync(file).isDirectory()) file = path.join(dist, 'index.html');
  res.writeHead(200, { 'content-type': mime[path.extname(file)] ?? 'application/octet-stream', 'content-security-policy': policy });
  fs.createReadStream(file).pipe(res);
});
await new Promise((r) => server.listen(0, '127.0.0.1', r));
const base = `http://127.0.0.1:${server.address().port}`;

const failures = [];
const check = (ok, msg) => {
  console.log(ok ? '  ok  ' : '  FAIL', msg);
  if (!ok) failures.push(msg);
};

const browser = await puppeteer.launch({
  executablePath: process.env.CHROME_BIN || '/usr/bin/google-chrome',
  headless: 'new',
  args: ['--no-sandbox', '--disable-gpu'],
});
await (await browser.target().createCDPSession()).send('Browser.setDownloadBehavior', { behavior: 'allow', downloadPath: downloadDir });

const external = [];
const violations = [];
async function openPage() {
  const page = await browser.newPage();
  await page.setViewport({ width: 1280, height: 1000 });
  await page.setRequestInterception(true);
  page.on('request', (r) => {
    const u = r.url();
    if (u.startsWith(base) || u.startsWith('data:') || u.startsWith('blob:')) return r.continue();
    if (u.startsWith('https://cdn.jsdelivr.net/npm/@ffmpeg/core-st@')) {
      external.push(u);
      return r.continue();
    }
    external.push('BLOCKED ' + u);
    return r.abort();
  });
  page.on('pageerror', (e) => console.log('  page error:', String(e).slice(0, 200)));
  await page.evaluateOnNewDocument(() => {
    document.addEventListener('securitypolicyviolation', (e) => console.log('CSP-VIOLATION ' + e.violatedDirective + ' ' + e.blockedURI));
  });
  page.on('console', (m) => m.text().startsWith('CSP-VIOLATION') && violations.push(m.text()));
  await page.goto(`${base}/tools/merge-video`, { waitUntil: 'networkidle0' });
  return page;
}

const clickText = (page, selector, text) =>
  page.evaluate(
    (s, t) => {
      const b = [...document.querySelectorAll(s)].find((e) => e.textContent.trim().includes(t));
      if (!b) throw new Error('no ' + s + ' with ' + t);
      b.click();
    },
    selector,
    text,
  );

async function addFiles(page, names) {
  const input = await page.$('input[aria-label="Choose videos and photos to join"]');
  await input.uploadFile(...names.map(f));
  await page.waitForFunction((n) => document.querySelectorAll('[data-testid="clips"] li').length === n, { timeout: 60000 }, names.length);
}

async function exportAndWait(page) {
  for (const n of fs.readdirSync(downloadDir)) fs.rmSync(path.join(downloadDir, n));
  await page.click('[data-testid="export"]');
  await page.waitForFunction(() => document.querySelector('[data-testid="download-link"]') || document.querySelector('[data-testid="export-error"]'), { timeout: 15 * 60 * 1000 });
  const err = await page.$eval('[data-testid="export-error"]', (e) => e.textContent).catch(() => '');
  if (err) return { error: err };
  const out = path.join(downloadDir, 'merged-video.mp4');
  for (let i = 0; i < 100 && !fs.existsSync(out); i++) await new Promise((r) => setTimeout(r, 100));
  const note = await page.$eval('[data-testid="done-note"]', (e) => e.textContent);
  return { out, note };
}

/** Colour of the centre of the frame at t seconds, as [r, g, b]. */
function pixelAt(file, t) {
  const raw = execFileSync('ffmpeg', ['-loglevel', 'error', '-ss', String(t), '-i', file, '-frames:v', '1', '-vf', 'crop=2:2:iw/2:ih/2,scale=1:1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-']);
  return [raw[0], raw[1], raw[2]];
}
const dominant = (rgb) => ['red', 'green', 'blue'][rgb.indexOf(Math.max(...rgb))];

// --- 1. mixed shapes: re-encode to 9:16 with a crossfade and music over the clips' sound
console.log('mixed shapes, 9:16, crossfade, music kept under:');
{
  const page = await openPage();
  await addFiles(page, ['red-landscape.mp4', 'green-portrait.mp4', 'blue-square.png']);
  const rows = await page.$$eval('[data-testid="clips"] li strong', (e) => e.map((x) => x.textContent));
  check(rows.join() === 'red-landscape.mp4,green-portrait.mp4,blue-square.png', 'the clips are listed in the order they were added');
  // reorder by the buttons, then back
  await page.click('button[aria-label="Move red-landscape.mp4 down"]');
  await page.click('button[aria-label="Move red-landscape.mp4 up"]');
  await clickText(page, 'button', '9:16');
  await clickText(page, 'button', '720p');
  await page.click('[data-testid="crossfade"]');
  await (await page.$('input[aria-label="Choose a music file"]')).uploadFile(f('music.mp3'));
  await page.waitForSelector('[data-testid="music-name"]');
  await page.screenshot({ path: path.join(outDir, 'editor.png'), fullPage: true });
  const t0 = Date.now();
  const r = await exportAndWait(page);
  console.log(`  (export took ${Math.round((Date.now() - t0) / 1000)} s)`);
  if (r.error) check(false, 'export failed: ' + r.error);
  else {
    fs.copyFileSync(r.out, path.join(outDir, 'mixed.mp4'));
    const p = probe(r.out);
    const v = p.streams.find((s) => s.codec_type === 'video');
    const a = p.streams.find((s) => s.codec_type === 'audio');
    check(v.codec_name === 'h264' && v.width === 720 && v.height === 1280, `H.264 at 720x1280 (got ${v.codec_name} ${v.width}x${v.height})`);
    check(!!a && a.codec_name === 'aac', 'AAC audio is present');
    const d = Number(p.format.duration);
    check(Math.abs(d - 7) < 0.3, `duration is about 7 s: 3 + 2 + 3 less two 0.5 s crossfades (got ${d.toFixed(2)})`);
    check(dominant(pixelAt(r.out, 1)) === 'red', 'a frame from the first clip (red) at 1 s');
    check(dominant(pixelAt(r.out, 3.5)) === 'green', 'a frame from the second clip (green) at 3.5 s');
    check(dominant(pixelAt(r.out, 6)) === 'blue', 'a frame from the photo (blue) at 6 s');
    check(/Converted and joined at 720×1280/.test(r.note), 'the page says it converted and joined');
  }
  await page.close();
}

// --- 2. black bars, no crossfade, 16:9, with the music replacing the sound
console.log('bars, 16:9, no crossfade, music replaces the sound:');
{
  const page = await openPage();
  await addFiles(page, ['red-landscape.mp4', 'green-portrait.mp4']);
  await clickText(page, 'button', '16:9');
  await clickText(page, 'button', '720p');
  await clickText(page, 'button', 'Black bars');
  await (await page.$('input[aria-label="Choose a music file"]')).uploadFile(f('music.mp3'));
  await page.waitForSelector('[data-testid="keep-sound"]');
  await page.click('[data-testid="keep-sound"]'); // untick: replace
  const r = await exportAndWait(page);
  if (r.error) check(false, 'export failed: ' + r.error);
  else {
    const p = probe(r.out);
    const v = p.streams.find((s) => s.codec_type === 'video');
    check(v.width === 1280 && v.height === 720, `1280x720 (got ${v.width}x${v.height})`);
    check(Math.abs(Number(p.format.duration) - 5) < 0.3, `duration is about 5 s (got ${Number(p.format.duration).toFixed(2)})`);
    check(!!p.streams.find((s) => s.codec_type === 'audio'), 'audio is present (the music)');
    // the portrait green clip sits in the middle of a 16:9 frame with black bars at the sides
    const edge = execFileSync('ffmpeg', ['-loglevel', 'error', '-ss', '4', '-i', r.out, '-frames:v', '1', '-vf', 'crop=2:2:2:360,scale=1:1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-']);
    check(Math.max(edge[0], edge[1], edge[2]) < 40, 'the side of the portrait clip is black (bars, not blur)');
    check(dominant(pixelAt(r.out, 4)) === 'green', 'the portrait clip is in the middle');
  }
  await page.close();
}

// --- 3. the fast join
console.log('fast join of matching clips:');
{
  const page = await openPage();
  await addFiles(page, ['same-1.mp4', 'same-2.mp4']);
  const t0 = Date.now();
  const r = await exportAndWait(page);
  console.log(`  (export took ${Math.round((Date.now() - t0) / 1000)} s)`);
  if (r.error) check(false, 'export failed: ' + r.error);
  else {
    check(/without re-encoding/.test(r.note), 'the page says it joined without re-encoding');
    const p = probe(r.out);
    const v = p.streams.find((s) => s.codec_type === 'video');
    check(v.width === 480 && v.height === 270, `the size is unchanged (got ${v.width}x${v.height})`);
    check(Math.abs(Number(p.format.duration) - 4) < 0.2, `duration is 4 s (got ${Number(p.format.duration).toFixed(2)})`);
    check(!!p.streams.find((s) => s.codec_type === 'audio'), 'audio is present');
    check(dominant(pixelAt(r.out, 1)) === 'red' && dominant(pixelAt(r.out, 3)) === 'green', 'frames from both clips');
  }
  await page.close();
}

// --- 4. cancel, then export again on the same page
console.log('cancel and try again:');
{
  const page = await openPage();
  await addFiles(page, ['red-landscape.mp4', 'green-portrait.mp4', 'blue-square.png']);
  await clickText(page, 'button', '9:16');
  await clickText(page, 'button', '1080p');
  await page.click('[data-testid="export"]');
  // wait until the join itself reports progress, so Cancel stops a render and not the engine download
  await page.waitForFunction(() => /Joining, \d+%/.test(document.querySelector('[data-testid="progress-text"]')?.textContent ?? ''), { timeout: 120000 });
  // the page must stay responsive while FFmpeg works in its worker
  const t = Date.now();
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => r(null))));
  check(Date.now() - t < 1000, `the page still paints during the render (${Date.now() - t} ms for one frame)`);
  await page.click('[data-testid="cancel"]');
  await page.waitForSelector('[data-testid="export"]', { timeout: 5000 });
  check(true, 'the export button comes back after Cancel');
  check(!(await page.$('[data-testid="export-error"]')), 'cancelling shows no error');
  const r = await exportAndWait(page);
  check(!r.error && fs.existsSync(r.out ?? ''), r.error ? 'second export failed: ' + r.error : 'a second export after the cancel finishes');
  await page.close();
}

console.log('requests that left localhost:', [...new Set(external)].join('\n  ') || 'none');
check(violations.length === 0, `no Content-Security-Policy violations${violations.length ? ': ' + [...new Set(violations)].join(', ') : ''}`);
check(external.every((u) => u.startsWith('https://cdn.jsdelivr.net/npm/@ffmpeg/core-st@0.11.1/')), 'only the FFmpeg core was fetched from outside');

await browser.close();
server.close();
if (failures.length) {
  console.log(`\n${failures.length} FAILED`);
  process.exit(1);
}
console.log('\nall checks passed');
