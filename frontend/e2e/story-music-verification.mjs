// Clicks through background music on the "Make the video" panel (#334) in a
// real browser against a fake API and a fake storage host, and prints what
// happened. Run with the dev server up:
//
//   npx ng serve --port 4300 --configuration development
//   STORY_URL=http://localhost:4300 MUSIC_FILE=/path/to/short.mp3 node e2e/story-music-verification.mjs
//
// MUSIC_FILE is a real MP3 (a few seconds is enough), so the browser's own
// reading of its length and the preview player are real. AXE_PATH, if set, is
// the path to axe.min.js; without it the accessibility scan is skipped.
import assert from 'node:assert/strict';
import { existsSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import puppeteer from 'puppeteer';

const BASE_URL = process.env.STORY_URL ?? 'http://localhost:4300';
const API = 'http://localhost:3000';
const STORAGE = 'https://bucket.s3.ap-south-1.amazonaws.com';
const MUSIC_FILE = process.env.MUSIC_FILE;
const AXE_PATH = process.env.AXE_PATH;
const SHOTS = process.env.STORY_SHOTS ?? '/tmp';
assert.ok(MUSIC_FILE && existsSync(MUSIC_FILE), 'set MUSIC_FILE to a short MP3');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const evidence = [];
const note = (line) => {
  evidence.push(line);
  console.log('  ' + line);
};
const CORS = {
  'access-control-allow-origin': BASE_URL,
  'access-control-allow-credentials': 'true',
  'access-control-allow-headers': 'authorization,content-type',
  'access-control-allow-methods': 'GET,POST,PUT,DELETE,OPTIONS',
};
const json = (request, status, body) =>
  request.respond({ status, headers: { ...CORS, 'content-type': 'application/json' }, body: JSON.stringify(body) });
const PIXEL = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
const LIBRARY = {
  enabled: true,
  provider: 'curated',
  tracks: [
    { id: 'calm-piano', title: 'Calm piano', artist: 'A. Player', mood: 'calm', seconds: 125, attribution: 'Calm piano by A. Player', license: 'CC BY 4.0', sourceUrl: 'https://example.org/calm' },
    { id: 'pix-1', title: 'Shortlist track with a long name to see it wrap on a phone', seconds: 61, attribution: 'By someone on Pixabay', license: 'Pixabay Content License', sourceUrl: 'https://pixabay.com/music/x', warning: 'NOT APPROVED FOR USER DISTRIBUTION' },
  ],
};

let world;
function reset(over = {}) {
  world = { requests: [], uploadLink: null, put: null, create: null, uploads: 0, videos: [], ...over };
}
function planRecord() {
  const scenes = [1, 2].map((n) => ({
    narration: ['The lighthouse stood alone on the cliff.', 'One morning the sea was calm again.'][n - 1],
    description: `Scene ${n}`, keywords: ['lighthouse'], mediaType: 'photo', duration: 5,
    media: { provider: 'pixabay', type: 'photo', id: String(100 + n) },
  }));
  const asset = (id) => ({ provider: 'pixabay', type: 'photo', id, previewUrl: PIXEL, pageUrl: `https://pixabay.com/${id}`, width: 1080, height: 1920, orientation: 'portrait', alt: `Picture ${id}`, author: 'Jo Doe', credit: `Photo ${id} by Jo Doe on Pixabay` });
  return {
    planId: 'plan-1', status: 'ready', revision: 2, createdAt: '2026-12-01T10:00:00Z', updatedAt: '2026-12-01T10:00:00Z',
    plan: { language: 'en', hook: 'The lighthouse stood alone.', totalSeconds: 10, scenes },
    media: scenes.map((s, i) => ({ ...s.media, asset: asset(String(101 + i)) })),
    mediaAttributions: [{ provider: 'pixabay', text: 'Photos provided by Pixabay', url: 'https://pixabay.com' }],
  };
}
function fakeApi(request) {
  const url = new URL(request.url());
  const path = url.pathname;
  const method = request.method();
  if (method === 'OPTIONS') return request.respond({ status: 204, headers: CORS });
  world.requests.push(`${method} ${url.origin === STORAGE ? 'storage' : ''}${path}`);
  if (url.origin === STORAGE) {
    world.put = { method, contentType: request.headers()['content-type'], authorization: request.headers()['authorization'] ?? null, bytes: Buffer.byteLength(request.postData() ?? '', 'binary') };
    return request.respond({ status: 200, headers: { ...CORS, 'access-control-allow-origin': '*' }, body: '' });
  }
  if (path === '/auth/refresh') return json(request, 200, { accessToken: 'e2e', expiresIn: 3600 });
  if (path === '/auth/me') return json(request, 200, { id: 'u1', email: 'e2e@example.com', name: 'E2E' });
  if (path === '/story-plans/limits') return json(request, 200, { enabled: true, minStoryChars: 30, maxStoryChars: 5000, minScenes: 2, maxScenes: 10, maxTotalSeconds: 90, perHour: 20 });
  if (path === '/story-plans/plan-1' && method === 'GET') return json(request, 200, planRecord());
  if (path === '/story-videos/limits') {
    return json(request, 200, {
      enabled: true, maxActive: 2, perDay: 10, maxSeconds: 90, voices: { en: ['Joanna', 'Matthew'] },
      ...(world.musicOff ? {} : { music: { enabled: true, upload: true, formats: ['audio/mpeg', 'audio/mp4', 'audio/wav'], maxUploadBytes: 26214400, dailyUploads: 20, defaultVolume: 0.25, library: 'curated' } }),
    });
  }
  if (path === '/story-videos/music' && method === 'GET') return json(request, 200, LIBRARY);
  if (path === '/story-videos/music-upload' && method === 'POST') {
    world.uploadLink = JSON.parse(request.postData() ?? '{}');
    world.uploads++;
    if (world.quotaGone) return json(request, 429, { code: 'QUOTA_EXCEEDED', message: "You have reached today's limit", details: { retryAfter: 3600 } });
    return json(request, 201, { uploadKey: 'storyvideo-music/u1/0193a.mp3', uploadUrl: `${STORAGE}/storyvideo-music/u1/0193a.mp3?X-Amz-Signature=abc`, contentType: 'audio/mpeg', expiresIn: 900 });
  }
  if (path === '/story-videos' && method === 'GET') return json(request, 200, { videos: world.videos, hasMore: false });
  if (path === '/story-videos' && method === 'POST') {
    world.create = JSON.parse(request.postData() ?? '{}');
    const now = new Date().toISOString();
    const v = { jobId: 'job-1', planId: 'plan-1', planRevision: 2, status: 'completed', progress: 100, language: 'en', voice: world.create.voice, caption: world.create.caption ?? {}, totalSeconds: 10, createdAt: now, updatedAt: now, completedAt: now, music: world.create.music ? { source: world.create.music.source, title: world.create.music.source === 'library' ? 'Calm piano' : 'Your music', attribution: world.create.music.source === 'library' ? 'Calm piano by A. Player' : undefined, volume: world.create.music.volume } : undefined };
    world.videos = [v];
    return json(request, 202, v);
  }
  if (/^\/story-videos\/job-1$/.test(path)) return json(request, 200, world.videos[0]);
  return json(request, 404, { code: 'NOT_FOUND', message: 'unknown ' + path });
}

const chrome = process.env.CHROME_PATH ?? ['/usr/bin/google-chrome', '/usr/bin/chromium'].find(existsSync);
const browser = await puppeteer.launch({ headless: true, ...(chrome ? { executablePath: chrome } : {}), args: ['--no-sandbox', '--disable-dev-shm-usage'] });
const problems = [];
async function openPage(theme = 'light', width = 1280) {
  const page = await browser.newPage();
  page.on('console', (msg) => {
    if (['error', 'warning'].includes(msg.type())) {
      const t = msg.text();
      if (/Failed to load resource.*(404|429|net::ERR)|frame-ancestors|dataplane\.rum|cognito/i.test(t)) return;
      problems.push(`${msg.type()}: ${t}`);
    }
  });
  page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`));
  // A saved cookie choice, so the banner does not cover the panel in the screenshots.
  const consent = JSON.stringify({ version: 1, savedAt: new Date().toISOString(), expiresAt: new Date(Date.now() + 86400000 * 100).toISOString(), choices: { analytics: false, advertising: false, functional: false } });
  await page.evaluateOnNewDocument((t, rec) => {
    localStorage.setItem('indifferent.session', 'e2e');
    localStorage.setItem('indifferent.consent.v1', rec);
    localStorage.setItem('app-theme', t);
  }, theme, consent);
  await page.setViewport({ width, height: 900, deviceScaleFactor: 1 });
  await page.setRequestInterception(true);
  page.on('request', (request) => {
    const u = new URL(request.url());
    if (u.origin === API || u.origin === STORAGE) return void fakeApi(request);
    if (u.hostname.includes('fonts.g')) return void request.abort();
    return void request.continue();
  });
  return page;
}
const goto = async (page) => {
  await page.goto(`${BASE_URL}/story/plan-1`, { waitUntil: 'networkidle2' });
  await page.waitForSelector('[data-testid="video-panel"]', { timeout: 20000 });
  await page.waitForFunction(() => !document.querySelector('[data-testid="loading"]'), { timeout: 10000 });
};
const text = (page, sel) => page.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim());
const click = (page, testid) => page.$eval(`[data-testid="${testid}"]`, (b) => b.click());
async function waitFor(page, fn, what, timeout = 15000) {
  try {
    await page.waitForFunction(fn, { timeout });
  } catch {
    throw new Error('timed out waiting for: ' + what);
  }
}
async function scrollToPicker(page) {
  await page.$eval('[data-testid="music-picker"]', (e) => e.scrollIntoView({ block: 'start' }));
  await sleep(1200);
}
const shot = (page, name) => page.screenshot({ path: join(SHOTS, `story-music-${name}.png`) });
async function axeScan(page, label) {
  if (!AXE_PATH) return note(`axe, ${label}: skipped (no AXE_PATH)`);
  await page.evaluate(readFileSync(AXE_PATH, 'utf8'));
  const violations = await page.evaluate(async () => {
    const r = await axe.run(document.querySelector('[data-testid="video-panel"]'), { runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21aa'] } });
    return r.violations.map((v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target.join(' ')).slice(0, 3), help: v.help }));
  });
  assert.deepEqual(violations, [], `axe (${label}): ${JSON.stringify(violations)}`);
  note(`axe, ${label}: no WCAG 2.1 A/AA violations in the panel`);
}
async function checkLayout(page, label) {
  const m = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth }));
  assert.ok(m.sw <= m.iw + 1, `${label}: page scrolls sideways (${m.sw} > ${m.iw})`);
  const short = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid="music-picker"] button, [data-testid="music-picker"] label:has(input), [data-testid="music-picker"] a, [data-testid="music-picker"] input[type=range]')]
      .filter((e) => e.offsetParent !== null)
      .map((e) => ({ t: (e.textContent || e.id).trim().replace(/\s+/g, ' ').slice(0, 40), h: Math.round(e.getBoundingClientRect().height) }))
      .filter((x) => x.h < 44),
  );
  assert.deepEqual(short, [], `${label}: controls under 44px: ${JSON.stringify(short)}`);
  const clipped = await page.evaluate(() => {
    const box = document.querySelector('[data-testid="music-picker"]').getBoundingClientRect();
    return [...document.querySelectorAll('[data-testid="music-picker"] *')]
      .filter((e) => e.offsetParent !== null && e.getBoundingClientRect().right > box.right + 1 && !e.matches('.sr-only, .pick input'))
      .map((e) => e.tagName + '.' + (e.className || '').toString().slice(0, 30));
  });
  assert.deepEqual(clipped, [], `${label}: content leaves the picker: ${clipped.join(', ')}`);
}

try {
  console.log('1. Music switched off on the site');
  reset({ musicOff: true });
  let page = await openPage('light', 1280);
  await goto(page);
  assert.equal(await page.$('[data-testid="music-picker"]'), null);
  assert.ok(!world.requests.some((r) => r.includes('/story-videos/music')));
  note('no music limits -> no picker, and no music request is made');
  await page.close();

  console.log('2. Off by default, layout at four widths in both themes');
  for (const theme of ['light', 'dark']) {
    for (const width of [320, 375, 768, 1280]) {
      reset();
      page = await openPage(theme, width);
      await goto(page);
      assert.equal(await page.$eval('[data-testid="music-off"]', (i) => i.checked), true);
      await checkLayout(page, `${theme} ${width}px, off`);
      await page.close();
    }
    note(`off, ${theme}: "No music" is chosen; no sideways scroll, nothing under 44px, nothing leaves the picker at 320 to 1280px`);
  }

  console.log('3. Your own music');
  for (const [theme, width] of [['light', 375], ['dark', 1280]]) {
    reset();
    page = await openPage(theme, width);
    await goto(page);
    await click(page, 'music-upload');
    await waitFor(page, () => document.querySelector('[data-testid="blocker"]')?.textContent.includes('Choose a music file'), 'the blocker');
    assert.equal(await page.$eval('[data-testid="make"]', (b) => b.disabled), true);
    if (theme === 'light') note('"Your own music" with no file: "Make the video" is off and says "Choose a music file, or turn music off."');
    const input = await page.$('[data-testid="music-file-input"]');
    await input.uploadFile(MUSIC_FILE);
    await waitFor(page, () => document.querySelector('[data-testid="music-file"]'), 'the uploaded file');
    const size = statSync(MUSIC_FILE).size;
    assert.deepEqual(world.uploadLink, { contentType: 'audio/mpeg', size, fileName: 'music.mp3' });
    assert.equal(world.put.method, 'PUT');
    assert.equal(world.put.contentType, 'audio/mpeg');
    assert.equal(world.put.authorization, null);
    assert.ok(!JSON.stringify(world.requests).includes(basename(MUSIC_FILE)));
    if (theme === 'light') note(`upload link asked with ${JSON.stringify(world.uploadLink)}; the real name "${basename(MUSIC_FILE)}" is in no request; PUT to storage with Content-Type audio/mpeg and no Authorization`);
    const meta = await text(page, '[data-testid="music-upload-box"] .meta');
    assert.match(meta, /^0:0\d · \d+ KB$/);
    const dur = await page.$eval('[data-testid="music-upload-box"] audio', (a) => new Promise((r) => (a.readyState >= 1 ? r(a.duration) : (a.onloadedmetadata = () => r(a.duration)))));
    assert.ok(dur > 1, 'the preview plays the file');
    if (theme === 'light') note(`the browser read the length ("${meta}") and the preview player has the file (${dur.toFixed(2)} s)`);
    await page.$eval('[data-testid="music-volume"]', (r) => {
      r.value = '40';
      r.dispatchEvent(new Event('input', { bubbles: true }));
    });
    assert.equal(await text(page, '[data-testid="music-volume-value"]'), '40%');
    await scrollToPicker(page);
    await checkLayout(page, `${theme} ${width}px, uploaded`);
    await shot(page, `uploaded-${theme}-${width}`);
    await axeScan(page, `uploaded, ${theme}, ${width}px`);
    await click(page, 'make');
    await waitFor(page, () => document.querySelector('[data-testid="music-fact"]'), 'the finished video');
    assert.deepEqual(world.create.music, { source: 'upload', key: 'storyvideo-music/u1/0193a.mp3', volume: 0.4 });
    if (theme === 'light') note(`"Make the video" sent music ${JSON.stringify(world.create.music)}; the finished video says "${await text(page, '[data-testid="music-fact"]')}"`);
    await page.close();
  }

  console.log("4. Today's uploads used up");
  reset({ quotaGone: true });
  page = await openPage('light', 375);
  await goto(page);
  await click(page, 'music-upload');
  await (await page.waitForSelector('[data-testid="music-file-input"]')).uploadFile(MUSIC_FILE);
  await waitFor(page, () => document.querySelector('[data-testid="music-error"]'), 'the error');
  const err = await text(page, '[data-testid="music-error"]');
  assert.match(err, /You have uploaded 20 music files today, which is the limit\. Try again in 1 hour\./);
  assert.equal(world.put, null);
  note(`a 429 on the link -> "${err}", and nothing is sent to storage`);
  await scrollToPicker(page);
  await shot(page, 'quota-light-375');
  await axeScan(page, 'quota error, light, 375px');
  await page.close();

  console.log('5. The library (the admin view, with a track not approved)');
  for (const [theme, width] of [['light', 375], ['dark', 375], ['light', 1280]]) {
    reset();
    page = await openPage(theme, width);
    await goto(page);
    await click(page, 'music-library');
    await waitFor(page, () => document.querySelector('[data-track="calm-piano"]'), 'the tracks');
    assert.equal(await text(page, '[data-testid="music-warning"]'), 'NOT APPROVED FOR USER DISTRIBUTION');
    await page.$eval('[data-track="calm-piano"] input', (i) => i.click());
    await waitFor(page, () => document.querySelector('[data-testid="music-source"]'), 'the source link');
    await scrollToPicker(page);
    await checkLayout(page, `${theme} ${width}px, library`);
    await shot(page, `library-${theme}-${width}`);
    await axeScan(page, `library, ${theme}, ${width}px`);
    if (theme === 'light' && width === 375) {
      await click(page, 'make');
      await waitFor(page, () => document.querySelector('[data-testid="music-credit"]'), 'the credit');
      assert.deepEqual(world.create.music, { source: 'library', id: 'calm-piano', volume: 0.25 });
      note(`library: tracks listed with licence and credit, the shortlist track marked "NOT APPROVED FOR USER DISTRIBUTION"; making sent ${JSON.stringify(world.create.music)}; the video shows "${await text(page, '[data-testid="music-credit"]')}"`);
      await shot(page, 'finished-light-375');
    }
    await page.close();
  }

  console.log('6. Keyboard');
  reset();
  page = await openPage('light', 1280);
  await goto(page);
  await page.focus('[data-testid="music-off"]');
  await page.keyboard.press('ArrowRight');
  await sleep(200);
  assert.equal(await page.$eval('[data-testid="music-upload"]', (i) => i.checked), true);
  await page.keyboard.press('Tab');
  const focused = await page.evaluate(() => document.activeElement?.getAttribute('data-testid'));
  assert.equal(focused, 'music-file-input');
  const ring = await page.$eval('.pick', (l) => getComputedStyle(l).outlineStyle);
  assert.equal(ring, 'solid');
  note('arrow keys move between the music choices; Tab reaches "Choose a music file", which shows a focus ring');
  await page.close();

  console.log('7. The browser console');
  assert.deepEqual(problems, [], 'console problems:\n' + problems.join('\n'));
  note('no console errors, warnings or uncaught exceptions');
  console.log(`\nstory music verification passed (${evidence.length} checks recorded)`);
  writeFileSync(join(SHOTS, 'story-music-evidence.txt'), evidence.join('\n') + '\n');
} finally {
  await browser.close();
}
