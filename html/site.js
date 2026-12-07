function applyRelease(info) {
  if (!/^\d+\.\d+\.\d+$/.test(info.version) || !info.assets) {
    throw new Error('Invalid release metadata');
  }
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
  downloads.forEach(([link, url]) => { link.href = url; });
  document.querySelectorAll('[data-version]').forEach((node) => { node.textContent = info.version; });
  if (Array.isArray(info.releaseNotes) && info.releaseNotes.every((note) => typeof note === 'string')) {
    document.querySelectorAll('[data-release-notes]').forEach((list) => {
      list.replaceChildren(...info.releaseNotes.map((note) => {
        const item = document.createElement('li');
        item.textContent = note;
        return item;
      }));
    });
  }
}

fetch('./update.json', { cache: 'no-store' })
  .then((response) => {
    if (!response.ok) throw new Error('Release metadata unavailable');
    return response.json();
  })
  .then(applyRelease)
  .catch(() => { /* Keep the versioned HTML links usable when metadata is unavailable. */ });
