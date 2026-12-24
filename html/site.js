function releaseEntries(info) {
  const entries = [info, ...(info.history || [])];
  const versions = new Set();
  for (const entry of entries) {
    if (!entry || !/^\d+\.\d+\.\d+$/.test(entry.version) || versions.has(entry.version) ||
        typeof entry.title !== 'string' || !entry.title.trim() ||
        typeof entry.date !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(entry.date) ||
        !Number.isFinite(Date.parse(entry.date)) || new Date(entry.date).toISOString().slice(0, 10) !== entry.date ||
        !Array.isArray(entry.releaseNotes) || !entry.releaseNotes.length ||
        !entry.releaseNotes.every((note) => typeof note === 'string' && note.trim())) {
      throw new Error('Invalid release metadata');
    }
    versions.add(entry.version);
  }
  return entries.sort((a, b) => {
    const left = a.version.split('.').map(Number);
    const right = b.version.split('.').map(Number);
    return right[0] - left[0] || right[1] - left[1] || right[2] - left[2];
  });
}

function noteItems(notes) {
  return notes.map((note) => {
    const item = document.createElement('li');
    item.textContent = note;
    return item;
  });
}

function renderChangelog(entries) {
  const list = document.querySelector('[data-changelog]');
  if (!list) return;
  const template = list.firstElementChild;
  const articles = entries.map((entry, index) => {
    const article = template.cloneNode(true);
    article.id = `v${entry.version}`;
    article.setAttribute('aria-labelledby', `title-v${entry.version}`);
    const heading = article.querySelector('h2');
    heading.id = `title-v${entry.version}`;
    heading.textContent = `v${entry.version}`;
    article.querySelector('.latest-label').hidden = index !== 0;
    const date = article.querySelector('time');
    date.dateTime = entry.date;
    date.textContent = entry.date.replaceAll('-', '.');
    article.querySelector('h3').textContent = entry.title;
    article.querySelector('ul').replaceChildren(...noteItems(entry.releaseNotes));
    return article;
  });
  const links = entries.map((entry, index) => {
    const link = document.createElement('a');
    link.href = `#v${entry.version}`;
    link.textContent = `v${entry.version}`;
    if (index === 0) {
      const label = document.createElement('small');
      label.textContent = '最新';
      link.append(label);
    }
    return link;
  });
  list.replaceChildren(...articles);
  document.querySelector('[data-version-nav]').replaceChildren(...links);
}

function applyRelease(info) {
  const entries = releaseEntries(info);
  if (entries[0].version !== info.version || !info.assets) throw new Error('Invalid current release');
  const base = new URL(info.downloadUrl);
  if (base.protocol !== 'https:' || base.username || base.password || base.search || base.hash ||
      base.pathname.replace(/\/$/, '') !== `/apix/${info.version}`) {
    throw new Error('Invalid download directory');
  }
  const downloads = [...document.querySelectorAll('[data-download]')].map((link) => {
    const name = info.assets[link.dataset.download];
    if (typeof name !== 'string' || !/^[a-zA-Z0-9._-]+$/.test(name) || !name.startsWith(`apix-${info.version}-`)) {
      throw new Error('Invalid release asset');
    }
    return [link, `${base.href.replace(/\/$/, '')}/${name}`];
  });
  renderChangelog(entries);
  downloads.forEach(([link, url]) => { link.href = url; });
  document.querySelectorAll('[data-version]').forEach((node) => { node.textContent = info.version; });
  document.querySelectorAll('[data-release-title]').forEach((node) => { node.textContent = info.title; });
  document.querySelectorAll('[data-release-date]').forEach((node) => {
    node.dateTime = info.date;
    node.textContent = info.date.replaceAll('-', '.');
  });
  document.querySelectorAll('[data-release-notes]').forEach((list) => {
    list.replaceChildren(...noteItems(info.releaseNotes));
  });
}

const themeButton = document.querySelector('.theme-toggle');
const systemTheme = matchMedia('(prefers-color-scheme: dark)');
let preferredTheme;
try { preferredTheme = localStorage.getItem('apix-site-theme'); } catch {}
if (preferredTheme !== 'light' && preferredTheme !== 'dark') preferredTheme = null;

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  themeButton.setAttribute('aria-label', theme === 'dark' ? '切换到浅色主题' : '切换到深色主题');
  document.querySelector('meta[name="theme-color"]').content = theme === 'dark' ? '#101216' : '#ffffff';
}

applyTheme(preferredTheme || (systemTheme.matches ? 'dark' : 'light'));
themeButton.hidden = false;
themeButton.addEventListener('click', () => {
  preferredTheme = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  applyTheme(preferredTheme);
  try { localStorage.setItem('apix-site-theme', preferredTheme); } catch {}
});
systemTheme.addEventListener('change', (event) => {
  if (!preferredTheme) applyTheme(event.matches ? 'dark' : 'light');
});

fetch('./update.json', { cache: 'no-store' })
  .then((response) => {
    if (!response.ok) throw new Error('Release metadata unavailable');
    return response.json();
  })
  .then(applyRelease)
  .catch(() => { /* Static release notes and downloads remain available offline. */ });
