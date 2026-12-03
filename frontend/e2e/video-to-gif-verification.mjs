// Real-browser check of the video to GIF tool (#379). Not part of `ng test`.
//   cd frontend && npx ng build --configuration development
//   node e2e/video-to-gif-verification.mjs [outDir]
// Needs ffmpeg and ffprobe on the PATH to make the test videos and to inspect the GIFs, and network access to
// cdn.jsdelivr.net for the FFmpeg.wasm core (the only request that may leave localhost; everything else is blocked).
// Serves dist/frontend/browser with the report-only policy from customHttp.yml as an enforced header, opens real
// MP4, MOV, WebM, MKV and M4V files, makes GIFs through the page's own buttons and checks each downloaded GIF with
// ffprobe: size, frame rate, frame count, duration, looping, and that the frames come from the selected part of the
// video (the test video is red, then green, then blue). Also checks speed, a file the browser cannot play, a damaged
// file, an unsupported file, the duration limit, cancel and retry, phone width, and that nothing but the core is
// fetched. Exit 1 on any failure.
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
const outDir = path.resolve(process.argv[2] ?? path.join(os.homedir(), 'shots379/video-to-gif'));
fs.mkdirSync(outDir, { recursive: true });
const dist = path.join(root, 'dist/frontend/browser');
if (!fs.existsSync(path.join(dist, 'index.html'))) throw new Error('Build first: npx ng build --configuration development');
const work = fs.mkdtempSync(path.join(os.tmpdir(), 'video-to-gif-'));
const downloadDir = path.join(work, 'downloads');
fs.mkdirSync(downloadDir);
process.on('exit', () => fs.rmSync(work, { recursive: true, force: true }));
const ff = (...a) => execFileSync('ffmpeg', ['-loglevel', 'error', '-y', ...a], { stdio: 'inherit' });
const probe = (file) =>
  JSON.parse(execFileSync('ffprobe', ['-v', 'error', '-count_frames', '-show_streams', '-show_format', '-of', 'json', file]).toString());

// --- test videos: 2 s red, 2 s green, 2 s blue, so a frame says which part of the video it came from
const f = (n) => path.join(work, n);
const colours = ['red', '0x00c800', 'blue'].map((c) => ['-f', 'lavfi', '-i', `color=c=${c}:s=1280x720:r=30:d=2`]).flat();
const concat = ['-filter_complex', '[0:v][1:v][2:v]concat=n=3:v=1:a=0[v]', '-map', '[v]'];
ff(...colours, '-f', 'lavfi', '-i', 'sine=f=440:d=6', ...concat, '-map', '3:a', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', f('clip.mp4'));
ff('-i', f('clip.mp4'), '-c', 'copy', f('clip.mov'));
ff('-i', f('clip.mp4'), '-c', 'copy', f('clip.mkv'));
ff('-i', f('clip.mp4'), '-c', 'copy', f('clip.m4v'));
ff(...colours, ...concat, '-s', '640x360', '-c:v', 'libvpx-vp9', '-b:v', '300k', f('clip.webm'));
// MPEG-4 Part 2 in Matroska: FFmpeg reads it, Chrome cannot play it.
ff(...colours, ...concat, '-s', '480x270', '-c:v', 'mpeg4', '-q:v', '5', f('noplay.mkv'));
ff('-f', 'lavfi', '-i', 'color=c=red:s=320x568:r=30:d=40', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', f('long-portrait.mp4'));
fs.writeFileSync(f('damaged.mp4'), Buffer.from(Array.from({ length: 200000 }, (_, i) => (i * 7919) % 256)));
fs.writeFileSync(f('notes.avi'), 'not a video');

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
const posted = [];

async function openPage(width = 1280, height = 1000) {
  const page = await browser.newPage();
  await page.setViewport({ width, height });
  await page.setRequestInterception(true);
  page.on('request', (r) => {
    const u = r.url();
    if (r.method() !== 'GET') posted.push(`${r.method()} ${u}`);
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
  await page.goto(`${base}/tools/video-to-gif`, { waitUntil: 'networkidle0' });
  return page;
}

const clickText = (page, selector, text) =>
  page.evaluate(
    (s, t) => {
      const b = [...document.querySelectorAll(s)].find((e) => e.textContent.trim() === t || e.textContent.trim().includes(t));
      if (!b) throw new Error('no ' + s + ' with ' + t);
      b.click();
    },
    selector,
    text,
  );

async function open(page, name) {
  const input = await page.$('input[aria-label="Choose a video to turn into a GIF"]');
  await input.uploadFile(f(name));
  // Done when this file's name shows, as the open video or in an error.
  await page.waitForFunction(
    (n) =>
      !document.querySelector('[data-testid="reading"]') &&
      ((document.querySelector('[data-testid="file-info"]')?.textContent ?? '').startsWith(n + ':') ||
        (document.querySelector('[data-testid="file-error"]')?.textContent ?? '').includes(n)),
    { timeout: 180000 },
    name,
  );
  return page.$eval('[data-testid="file-error"]', (e) => e.textContent.trim()).catch(() => '');
}

async function typeTimes(page, start, end) {
  for (const [id, v] of [['start-text', start], ['end-text', end]]) {
    await page.$eval(`[data-testid="${id}"]`, (e, value) => {
      e.value = value;
      e.dispatchEvent(new Event('change', { bubbles: true }));
    }, v);
  }
}

async function makeAndDownload(page) {
  for (const n of fs.readdirSync(downloadDir)) fs.rmSync(path.join(downloadDir, n));
  const before = await page.$eval('[data-testid="result-gif"]', (img) => img.src).catch(() => '');
  const t0 = Date.now();
  await page.click('[data-testid="make"]');
  // Done when a GIF with a new address shows and the work has stopped, or when it failed.
  await page.waitForFunction(
    (old) => {
      if (document.querySelector('[data-testid="cancel"]')) return false;
      if (document.querySelector('[data-testid="make-error"]')) return true;
      const img = document.querySelector('[data-testid="result-gif"]');
      return !!img && img.src !== old;
    },
    { timeout: 10 * 60 * 1000 },
    before,
  );
  const seconds = (Date.now() - t0) / 1000;
  const err = await page.$eval('[data-testid="make-error"]', (e) => e.textContent).catch(() => '');
  if (err) return { error: err, seconds };
  const name = await page.$eval('[data-testid="download"]', (e) => e.getAttribute('download'));
  const info = await page.$eval('[data-testid="result-info"]', (e) => e.textContent.trim());
  const shown = await page.$eval('[data-testid="result-gif"]', (img) => img.complete && img.naturalWidth > 0);
  await page.click('[data-testid="download"]');
  const out = path.join(downloadDir, name);
  for (let i = 0; i < 100 && !fs.existsSync(out); i++) await new Promise((r) => setTimeout(r, 100));
  return { out, name, info, shown, seconds };
}

/** The average colour of a GIF's frame n, as [r, g, b]. */
function frameColour(gif, n) {
  const raw = execFileSync('ffmpeg', ['-v', 'error', '-i', gif, '-vf', `select=eq(n\\,${n}),scale=1:1`, '-frames:v', '1', '-f', 'rawvideo', '-pix_fmt', 'rgb24', '-']);
  return [...raw.subarray(0, 3)];
}
const isGreen = ([r, g, b]) => g > 150 && r < 80 && b < 80;

function checkGif(label, out, want) {
  const p = probe(out);
  const v = p.streams[0];
  const loops = fs.readFileSync(out).includes(Buffer.from('NETSCAPE2.0'));
  check(v.codec_name === 'gif' && v.width === want.width && v.height === want.height, `${label}: GIF ${v.width}x${v.height} (want ${want.width}x${want.height})`);
  // A GIF stores each frame's delay in hundredths of a second, so ffprobe guesses 12 fps (8.33) as 12000/1001;
  // the frame count and the duration below check those.
  if (want.fps !== 12) check(v.r_frame_rate === `${want.fps}/1`, `${label}: ${v.r_frame_rate} fps (want ${want.fps})`);
  const frames = Number(v.nb_read_frames);
  check(Math.abs(frames - want.frames) <= 1, `${label}: ${frames} frames (want ${want.frames})`);
  check(Math.abs(Number(p.format.duration) - want.seconds) < 0.15, `${label}: ${p.format.duration} s (want ${want.seconds})`);
  check(loops, `${label}: loops forever`);
  if (want.green) {
    const firstLast = [frameColour(out, 0), frameColour(out, frames - 1)];
    check(firstLast.every(isGreen), `${label}: first and last frames are from the green part (${JSON.stringify(firstLast)})`);
  }
}

try {
  // ---- page basics
  let page = await openPage();
  check((await page.title()).startsWith('Video to GIF Converter'), 'page title');
  const canonical = await page.$eval('link[rel="canonical"]', (e) => e.href).catch(() => '');
  check(canonical === 'https://indifferent.fun/tools/video-to-gif/', `canonical ${canonical}`);
  check(!external.length, 'nothing is fetched from outside before a GIF is made');
  await page.screenshot({ path: path.join(outDir, '01-empty.png') });

  // ---- unsupported and damaged files
  check((await open(page, 'notes.avi')).includes('is not a supported video'), 'an AVI is refused with a message');
  const damaged = await open(page, 'damaged.mp4');
  check(damaged.includes('could not be read'), `a damaged MP4 is refused: ${damaged.slice(0, 80)}`);

  // ---- MP4: the green part, 2.2 s to 3.8 s, 480 px, 15 fps
  check((await open(page, 'clip.mp4')) === '', 'the MP4 opens');
  const fileInfo = await page.$eval('[data-testid="file-info"]', (e) => e.textContent);
  check(fileInfo.includes('0:06.0') && fileInfo.includes('1280\u00d7720'), `file info: ${fileInfo}`);
  check((await page.$eval('[data-testid="end-text"]', (e) => e.value)) === '0:05.0', 'the first selection is 5 seconds');
  await typeTimes(page, '2.2', '0:03.8');
  check((await page.$eval('[data-testid="summary"]', (e) => e.textContent)).includes('480\u00d7270'), 'the summary shows 480x270');
  await page.screenshot({ path: path.join(outDir, '02-selected.png') });
  let r = await makeAndDownload(page);
  check(!r.error, `the MP4 GIF is made in ${r.seconds?.toFixed(1)} s ${r.error ?? ''}`);
  if (!r.error) {
    check(r.shown, 'the GIF shows on the page');
    check(r.name === 'clip-2_2s.gif', `download name ${r.name}`);
    checkGif('MP4', r.out, { width: 480, height: 270, fps: 15, frames: 24, seconds: 1.6, green: true });
    check(/480\u00d7270, 0:01\.6, 15 fps, \d+ KB/.test(r.info), `result info: ${r.info}`);
    await page.screenshot({ path: path.join(outDir, '03-result.png'), fullPage: true });
  }
  check(external.length === 2 && external.every((u) => u.startsWith('https://cdn.jsdelivr.net/npm/@ffmpeg/core-st@0.11.1/')), `only the core was fetched: ${external.join(', ')}`);

  // ---- speed 2x, 10 fps, 320 px: 1.6 s of video makes 0.8 s of GIF
  await clickText(page, '[aria-labelledby="g-speed-label"] button', '2\u00d7');
  await clickText(page, '[aria-labelledby="g-fps-label"] button', '10');
  await clickText(page, '[aria-labelledby="g-width-label"] button', '320 px');
  r = await makeAndDownload(page);
  check(!r.error, `the 2x GIF is made ${r.error ?? ''}`);
  if (!r.error) checkGif('2x speed', r.out, { width: 320, height: 180, fps: 10, frames: 8, seconds: 0.8, green: true });

  // ---- the other formats, each at its defaults over the green part
  for (const name of ['clip.mov', 'clip.mkv', 'clip.m4v', 'clip.webm']) {
    check((await open(page, name)) === '', `${name} opens`);
    await typeTimes(page, '2.2', '3.8');
    await clickText(page, '[aria-labelledby="g-speed-label"] button', '1\u00d7');
    await clickText(page, '[aria-labelledby="g-fps-label"] button', '12');
    r = await makeAndDownload(page);
    check(!r.error, `${name}: GIF made ${r.error ?? ''}`);
    if (!r.error) checkGif(name, r.out, { width: 480, height: 270, fps: 12, frames: 19, seconds: 1.6, green: true });
  }

  // ---- a file the browser cannot play: FFmpeg reads it, no preview, times typed
  check((await open(page, 'noplay.mkv')) === '', 'the MPEG-4 Part 2 MKV opens through the engine');
  check(!!(await page.$('[data-testid="no-preview"]')), 'it says there is no preview');
  await clickText(page, '[aria-labelledby="g-fps-label"] button', '15');
  const noPlayInfo = await page.$eval('[data-testid="file-info"]', (e) => e.textContent);
  check(noPlayInfo.includes('480\u00d7270') && noPlayInfo.includes('0:06.0'), `engine file info: ${noPlayInfo}`);
  await typeTimes(page, '2.2', '3.8');
  r = await makeAndDownload(page);
  check(!r.error, `unplayable MKV: GIF made ${r.error ?? ''}`);
  if (!r.error) checkGif('unplayable MKV', r.out, { width: 480, height: 270, fps: 15, frames: 24, seconds: 1.6, green: true });
  await page.screenshot({ path: path.join(outDir, '04-no-preview.png'), fullPage: true });

  // ---- the duration limit, and that slower speed halves what can be selected
  check((await open(page, 'long-portrait.mp4')) === '', 'a 40 s portrait video opens');
  const widths = await page.$$eval('[aria-labelledby="g-width-label"] button', (bs) => bs.map((b) => b.textContent.trim()));
  check(JSON.stringify(widths) === JSON.stringify(['240 px', '320 px']), `widths offered for a 320 px video: ${widths}`);
  await typeTimes(page, '0', '25');
  let problem = await page.$eval('[data-testid="problem"]', (e) => e.textContent).catch(() => '');
  check(problem.includes('up to 20 seconds'), `25 s is refused: ${problem}`);
  check(await page.$eval('[data-testid="make"]', (b) => b.disabled), 'the Make button is off while the selection is too long');
  await typeTimes(page, '0', '12');
  await clickText(page, '[aria-labelledby="g-speed-label"] button', '0.5\u00d7');
  problem = await page.$eval('[data-testid="problem"]', (e) => e.textContent).catch(() => '');
  check(problem.includes('select up to 0:10.0'), `12 s at half speed is refused: ${problem}`);

  // ---- cancel, then retry
  await clickText(page, '[aria-labelledby="g-speed-label"] button', '1\u00d7');
  await typeTimes(page, '0', '20');
  await page.click('[data-testid="make"]');
  await page.waitForFunction(() => /Choosing the colours, \d+%/.test(document.querySelector('[data-testid="progress-text"]')?.textContent ?? ''), { timeout: 120000 });
  const progressShot = path.join(outDir, '05-progress.png');
  await page.screenshot({ path: progressShot });
  await page.click('[data-testid="cancel"]');
  await page.waitForSelector('[data-testid="cancelled"]', { timeout: 10000 });
  check(!(await page.$('[data-testid="result"]')), 'cancel leaves no GIF');
  await typeTimes(page, '0', '2');
  r = await makeAndDownload(page);
  check(!r.error, `after cancel, a new GIF is made ${r.error ?? ''}`);
  if (!r.error) checkGif('after cancel', r.out, { width: 320, height: 568, fps: 15, frames: 30, seconds: 2 });
  await page.close();

  // ---- phone width: nothing wider than the screen
  page = await openPage(375, 812);
  await open(page, 'clip.mp4');
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  check(overflow <= 0, `no sideways scroll at 375 px (${overflow})`);
  const small = await page.$$eval('main button, main a, main input', (els) =>
    els.filter((e) => e.offsetParent && e.type !== 'range' && e.getBoundingClientRect().height < 44 && !e.closest('p')).map((e) => e.textContent.trim() || e.getAttribute('aria-label')),
  );
  check(!small.length, `tap targets at least 44 px: ${small.join(', ')}`);
  await page.screenshot({ path: path.join(outDir, '06-phone.png'), fullPage: true });
  await page.close();

  check(!violations.length, `no CSP violations ${violations.join(' | ')}`);
  check(!external.some((u) => u.startsWith('BLOCKED')), `no other outside requests ${external.filter((u) => u.startsWith('BLOCKED')).join(', ')}`);
  check(!posted.length, `nothing was sent anywhere: ${posted.join(', ')}`);
} finally {
  await browser.close();
  server.close();
}
console.log(failures.length ? `\n${failures.length} FAILED` : '\nall passed');
process.exit(failures.length ? 1 : 0);
