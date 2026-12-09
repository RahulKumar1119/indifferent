/**
 * Post-build prerenderer (no SSR required).
 *
 * Boots headless Chrome against the production `dist` output, renders each
 * public route, and saves the resulting DOM as static `index.html` files.
 * Amplify then serves real files (HTTP 200 + full content) instead of relying
 * on the SPA fallback rewrite — which is what Googlebot needs to index us.
 *
 * Auth-gated routes are intentionally excluded: they need a live session.
 *
 * Usage: `node scripts/prerender.mjs [dist/frontend/browser]`
 */
import { createServer } from 'node:http';
import { readFile, stat } from 'node:fs/promises';
import { existsSync, mkdirSync, writeFileSync } from 'node:fs';
import { join, dirname, extname, resolve } from 'node:path';
import puppeteer from 'puppeteer';
import { prerenderRoutes } from './site-routes.mjs';

const DIST = resolve(process.argv[2] ?? 'dist/frontend/browser');
const PORT = 4329;
// The API the production build calls (environment.production.ts). The page
// asks it for What's New; the API only answers the real site's origin, so this
// script reads the list itself and hands it to the page (#370).
// PRERENDER_API changes where the list is read from, for a local test.
const API = 'https://api.indifferent.fun';
const READ_FROM = (process.env.PRERENDER_API ?? API).replace(/\/$/, '');
const API_ANSWERS = {};

/** Reads one public API answer once, for the pages that need it. A failure is
 * a warning, not a failed build: the page then shows an empty list until the
 * app loads the real one in the visitor's browser. */
async function apiAnswer(path) {
  if (!(path in API_ANSWERS)) {
    try {
      const res = await fetch(READ_FROM + path, { signal: AbortSignal.timeout(15000) });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      API_ANSWERS[path] = await res.text();
      JSON.parse(API_ANSWERS[path]);
    } catch (err) {
      console.warn(`  WARNING: could not read ${READ_FROM}${path} (${err.message}); the page is saved with an empty list`);
      API_ANSWERS[path] = JSON.stringify({ announcements: [] });
    }
  }
  return API_ANSWERS[path];
}

// Public routes come from one shared list, so the sitemap, the prerender and the
// SEO checks cannot drift apart. Journal articles are read from articles.json.
const ROUTES = prerenderRoutes();

const MIME = {
  '.html': 'text/html',
  '.js': 'text/javascript',
  '.mjs': 'text/javascript',
  '.css': 'text/css',
  '.json': 'application/json',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.ico': 'image/x-icon',
  '.webmanifest': 'application/manifest+json',
  '.txt': 'text/plain',
  '.xml': 'application/xml',
};

/** Minimal static server with SPA fallback, so every route boots the app. */
function serveStatic(root) {
  return new Promise((resolveServer) => {
    const server = createServer(async (req, res) => {
      try {
        const urlPath = decodeURIComponent(new URL(req.url, 'http://x').pathname);
        let file = join(root, urlPath);
        if (urlPath.endsWith('/')) file = join(file, 'index.html');
        // Anything that isn't a real file (routes, directories left by a
        // previous prerender run) falls back to the app shell.
        const st = await stat(file).catch(() => null);
        if (!st || !st.isFile()) file = join(root, 'index.html');
        const body = await readFile(file);
        res.writeHead(200, { 'Content-Type': MIME[extname(file)] ?? 'application/octet-stream' });
        res.end(body);
      } catch {
        res.writeHead(404);
        res.end('not found');
      }
    });
    server.listen(PORT, () => resolveServer(server));
  });
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function prerenderRoute(browser, base, route) {
  const page = await browser.newPage();
  const errors = [];
  page.on('pageerror', (err) => errors.push(`pageerror: ${String(err).slice(0, 160)}`));
  try {
    // The app reads this and starts no optional integration and shows no consent banner (#321).
    await page.evaluateOnNewDocument(() => {
      window.__PRERENDER__ = true;
    });
    // Decorative subresources only slow the render and can flake offline builds.
    await page.setRequestInterception(true);
    const whatsNew = await apiAnswer('/whats-new');
    page.on('request', (req) => {
      const u = new URL(req.url());
      if (u.origin === API && u.pathname === '/whats-new') {
        const cors = { 'access-control-allow-origin': `http://localhost:${PORT}`, 'access-control-allow-credentials': 'true' };
        if (req.method() === 'OPTIONS') return req.respond({ status: 204, headers: { ...cors, 'access-control-allow-headers': '*', 'access-control-allow-methods': 'GET' } });
        return req.respond({ status: 200, headers: { ...cors, 'content-type': 'application/json' }, body: whatsNew });
      }
      const type = req.resourceType();
      if (type === 'image' || type === 'media' || type === 'font') return req.abort();
      return req.continue();
    });
    await page.goto(`${base}${route === '/' ? '' : route}`, {
      waitUntil: 'networkidle2',
      timeout: 30000,
    });
    await sleep(2000); // let lazy chunks + bindings settle
    // The scroll reveal (appReveal) has armed every section below the fold in this
    // headless browser, which hides it (opacity 0) until it scrolls in. Saved as is,
    // crawlers and visitors without JavaScript would get those sections hidden. The
    // app bootstraps without hydration and re-renders, so the saved copy can show
    // every reveal as visible; the client arms them again (#256).
    await page.evaluate(() => {
      document.documentElement.classList.remove('js');
      for (const el of document.querySelectorAll('.reveal')) {
        el.classList.remove('reveal-armed');
        el.classList.add('is-visible');
      }
    });
    // The infographic maker adds its font stylesheets with the address of the page it runs on,
    // which here is the local server of this script. They must not be saved: the live page
    // adds its own, with the live address.
    await page.evaluate(() => {
      for (const el of document.querySelectorAll('link[data-infographic-font]')) el.remove();
    });
    const html = await page.content();
    if (!html.includes('<app-root')) throw new Error('app-root missing from DOM');
    if (html.includes('reveal-armed') || /<html[^>]*class="[^"]*\bjs\b/.test(html)) throw new Error('a scroll reveal is still armed, so its content would be hidden without JavaScript');
    if (html.includes('data-cookie-banner') || html.includes('data-cookie-preferences')) throw new Error('the consent banner or panel was saved into the prerendered page');
    if (/googletagmanager|googlesyndication/.test(html)) throw new Error('a Google script was saved into the prerendered page');
    if (html.includes(`localhost:${PORT}`)) throw new Error(`the saved page still points at the local prerender server (localhost:${PORT})`);
    if (errors.length > 0) throw new Error(errors[0]);
    if (route === '/whats-new' && (html.includes('data-testid="retry"') || !/data-testid="(list|empty)"/.test(html))) throw new Error("What's New was saved without its list");

    const outDir = route === '/' ? DIST : join(DIST, route);
    mkdirSync(outDir, { recursive: true });
    writeFileSync(join(outDir, 'index.html'), html);
    console.log(`  ✓ ${route} (${(html.length / 1024).toFixed(1)} KB)`);
  } finally {
    await page.close();
  }
}

async function main() {
  if (!existsSync(join(DIST, 'index.html'))) {
    console.error(`dist not found at ${DIST} — run ng build first`);
    process.exit(1);
  }
  const server = await serveStatic(DIST);
  const browser = await puppeteer.launch({
    headless: true,
    args: ['--no-sandbox', '--disable-setuid-sandbox', '--disable-gpu'],
  });
  const base = `http://localhost:${PORT}`;
  const failures = [];
  for (const route of ROUTES) {
    for (let attempt = 1; attempt <= 2; attempt++) {
      try {
        await prerenderRoute(browser, base, route);
        break;
      } catch (err) {
        console.error(`  ✗ ${route} (attempt ${attempt}): ${err.message}`);
        if (attempt === 2) failures.push(route);
        await sleep(1000);
      }
    }
  }
  await browser.close();
  server.close();
  console.log(`\nprerendered ${ROUTES.length - failures.length}/${ROUTES.length} routes`);
  if (failures.length > 0) {
    console.error('failed routes:', failures.join(', '));
    process.exit(1);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
