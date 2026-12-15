const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const { test } = require('node:test');
const vm = require('node:vm');

const source = readFileSync(join(__dirname, 'site.js'), 'utf8');
const release = JSON.parse(readFileSync(join(__dirname, 'update.json'), 'utf8'));

function node() {
  return {
    textContent: '', dataset: {}, hidden: false, children: [], attributes: {}, listeners: {},
    setAttribute(name, value) { this.attributes[name] = value; },
    addEventListener(name, callback) { this.listeners[name] = callback; },
    replaceChildren(...children) { this.children = children; },
    append(child) { this.children.push(child); },
  };
}

function entry() {
  const article = node();
  const fields = Object.fromEntries(['h2', 'h3', 'time', 'ul', '.latest-label'].map((key) => [key, node()]));
  article.querySelector = (selector) => fields[selector];
  article.cloneNode = () => entry();
  return article;
}

function harness({ savedTheme = null, systemDark = false, storageBlocked = false, fetchResult } = {}) {
  const theme = node();
  const meta = node();
  const list = node();
  list.firstElementChild = entry();
  const nav = node();
  const version = node();
  const title = node();
  const date = node();
  const notes = node();
  const downloads = Object.keys(release.assets).map((key) => {
    const link = node();
    link.dataset.download = key;
    link.href = 'unchanged';
    return link;
  });
  const selectors = { '.theme-toggle': theme, 'meta[name="theme-color"]': meta, '[data-changelog]': list, '[data-version-nav]': nav };
  const groups = { '[data-version]': [version], '[data-release-title]': [title], '[data-release-date]': [date], '[data-release-notes]': [notes], '[data-download]': downloads };
  const system = { matches: systemDark, addEventListener(name, callback) { this.change = callback; } };
  const storage = {
    value: savedTheme,
    getItem() { if (storageBlocked) throw new Error('Storage denied'); return this.value; },
    setItem(key, value) { if (storageBlocked) throw new Error('Storage denied'); this.value = value; },
  };
  const context = vm.createContext({
    URL,
    document: {
      documentElement: { dataset: {} },
      querySelector: (selector) => selectors[selector] || null,
      querySelectorAll: (selector) => groups[selector] || [],
      createElement: node,
    },
    localStorage: storage,
    matchMedia: () => system,
    fetch: () => fetchResult ? Promise.resolve(fetchResult) : Promise.reject(new Error('Offline')),
  });
  vm.runInContext(source, context);
  return { context, theme, meta, list, nav, version, title, date, notes, downloads, system, storage };
}

test('current release updates all downloads, latest notes and history navigation', () => {
  const app = harness();
  app.context.applyRelease(release);
  assert.equal(app.version.textContent, release.version);
  assert.equal(app.title.textContent, release.title);
  assert.equal(app.date.dateTime, release.date);
  assert.deepEqual(app.notes.children.map((item) => item.textContent), release.releaseNotes);
  for (const link of app.downloads) assert.equal(link.href, release.downloadUrl + release.assets[link.dataset.download]);
  const entries = [release, ...release.history];
  assert.deepEqual(app.list.children.map((article) => article.id), entries.map((item) => `v${item.version}`));
  assert.deepEqual(app.nav.children.map((link) => link.href), entries.map((item) => `#v${item.version}`));
  assert.equal(app.list.children[0].querySelector('.latest-label').hidden, false);
  assert.equal(app.list.children[1].querySelector('.latest-label').hidden, true);
  assert.equal(app.list.children[0].attributes['aria-labelledby'], `title-v${release.version}`);
  assert.ok(app.downloads.every((link) => release.assets[link.dataset.download]));
});

test('a new release updates downloads and retains the previous release in history', () => {
  const app = harness();
  const next = {
    ...release,
    version: '2.0.0',
    downloadUrl: release.downloadUrl.replace(release.version, '2.0.0'),
    title: '下一个版本',
    assets: Object.fromEntries(Object.entries(release.assets).map(([key, value]) => [key, value.replace(release.version, '2.0.0')])),
    history: [release, ...release.history],
  };
  app.context.applyRelease(next);
  assert.equal(app.list.children[0].id, 'v2.0.0');
  assert.equal(app.list.children[1].id, `v${release.version}`);
  assert.equal(app.version.textContent, '2.0.0');
  assert.ok(app.downloads.every((link) => link.href.includes('/2.0.0/apix-2.0.0-')));
});

test('semantic versions sort numerically rather than lexically', () => {
  const app = harness();
  const info = { ...release, version: '1.0.10', history: [{ ...release, version: '1.0.9' }, { ...release, version: '1.0.2' }] };
  assert.equal(app.context.releaseEntries(info).map((item) => item.version).join(','), '1.0.10,1.0.9,1.0.2');
});

test('a release without historical entries still renders', () => {
  const app = harness();
  app.context.applyRelease({ ...release, history: [] });
  assert.equal(app.list.children.length, 1);
  assert.equal(app.nav.children.length, 1);
});

test('malformed metadata never partially changes download links or version', () => {
  const invalid = [
    { ...release, date: '2026-02-30' },
    { ...release, date: 'not-a-date' },
    { ...release, title: '' },
    { ...release, version: '1.0.7<script>' },
    { ...release, releaseNotes: [123] },
    { ...release, releaseNotes: [] },
    { ...release, history: [release] },
    { ...release, history: {} },
    { ...release, history: [{ ...release, version: '9.0.0' }] },
    { ...release, downloadUrl: 'javascript:alert(1)' },
    { ...release, downloadUrl: release.downloadUrl.replace('https:', 'http:') },
    { ...release, downloadUrl: release.downloadUrl + '?redirect=1' },
    { ...release, assets: { ...release.assets, 'linux-arm64-tar': '../unsafe.tar.gz' } },
    { ...release, assets: {} },
  ];
  for (const info of invalid) {
    const app = harness();
    assert.throws(() => app.context.applyRelease(info));
    assert.equal(app.version.textContent, '');
    assert.equal(app.list.children.length, 0);
    assert.ok(app.downloads.every((link) => link.href === 'unchanged'));
  }
});

test('release text is assigned as text instead of executable markup', () => {
  const app = harness();
  const text = '<img src=x onerror=alert(1)>';
  app.context.applyRelease({ ...release, title: text, releaseNotes: [text] });
  assert.equal(app.list.children[0].querySelector('h3').textContent, text);
  assert.equal(app.list.children[0].querySelector('ul').children[0].textContent, text);
  assert.equal(app.notes.children[0].innerHTML, undefined);
});

test('theme follows system until manually selected and remembers selection', () => {
  const app = harness({ systemDark: true });
  assert.equal(app.context.document.documentElement.dataset.theme, 'dark');
  assert.equal(app.theme.attributes['aria-label'], '切换到浅色主题');
  app.system.change({ matches: false });
  assert.equal(app.context.document.documentElement.dataset.theme, 'light');
  app.theme.listeners.click();
  assert.equal(app.storage.value, 'dark');
  assert.equal(app.meta.content, '#101216');
  app.system.change({ matches: false });
  assert.equal(app.context.document.documentElement.dataset.theme, 'dark');
  const restored = harness({ savedTheme: app.storage.value });
  assert.equal(restored.context.document.documentElement.dataset.theme, 'dark');
});

test('unavailable storage and invalid stored themes do not break the page', () => {
  const app = harness({ storageBlocked: true });
  assert.equal(app.theme.hidden, false);
  assert.doesNotThrow(() => app.theme.listeners.click());
  assert.equal(app.context.document.documentElement.dataset.theme, 'dark');
  const invalid = harness({ savedTheme: 'unexpected', systemDark: true });
  assert.equal(invalid.context.document.documentElement.dataset.theme, 'dark');
});

test('failed fetches and invalid JSON preserve static fallback content', async () => {
  for (const fetchResult of [undefined, { ok: false }, { ok: true, json: () => Promise.reject(new Error('Invalid JSON')) }]) {
    const app = harness({ fetchResult });
    await new Promise(setImmediate);
    assert.equal(app.list.children.length, 0);
    assert.ok(app.downloads.every((link) => link.href === 'unchanged'));
  }
});

test('successful metadata fetch renders history', async () => {
  const app = harness({ fetchResult: { ok: true, json: () => Promise.resolve(release) } });
  await new Promise(setImmediate);
  assert.equal(app.version.textContent, release.version);
  assert.equal(app.list.children.length, 1 + release.history.length);
});

test('static fallback matches release metadata and deployed pages are allowlisted', () => {
  const home = readFileSync(join(__dirname, 'index.html'), 'utf8');
  const changelog = readFileSync(join(__dirname, 'changelog.html'), 'utf8');
  const allowlist = readFileSync(join(__dirname, '.assetsignore'), 'utf8');
  for (const info of [release, ...release.history]) {
    assert.ok(changelog.includes(`id="v${info.version}"`));
    assert.ok(changelog.includes(`datetime="${info.date}"`));
    assert.ok(changelog.includes(info.title));
    for (const note of info.releaseNotes) assert.ok(changelog.includes(note));
  }
  for (const [key, filename] of Object.entries(release.assets)) {
    assert.ok(home.includes(`href="${release.downloadUrl}${filename}" data-download="${key}"`));
  }
  for (const file of ['index.html', 'changelog.html', 'site.js', 'style.css', 'update.json']) assert.ok(allowlist.includes(`!/${file}`));
});

test('site pages use the canonical SVG icon and link to the public repository', () => {
  const icon = readFileSync(join(__dirname, 'icon.svg'), 'utf8');
  const repoUrl = 'https://github.com/nuo010/apix';
  const allowlist = readFileSync(join(__dirname, '.assetsignore'), 'utf8');
  assert.match(icon, /<svg\b/i);
  assert.ok(allowlist.includes('!/icon.svg'));
  for (const filename of ['index.html', 'changelog.html']) {
    const page = readFileSync(join(__dirname, filename), 'utf8');
    assert.ok(page.includes('<link rel="icon" href="icon.svg" type="image/svg+xml">'));
    assert.ok(page.includes('<link rel="apple-touch-icon" href="icon.png">'));
    assert.ok(page.includes(`class="github-link" href="${repoUrl}" target="_blank" rel="noopener noreferrer"`));
    assert.ok(page.includes('<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M12 2a10 10 0 0 0-3.16 19.49'));
  }
});
