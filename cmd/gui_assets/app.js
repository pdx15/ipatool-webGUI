/**
 * ipatool GUI — Interactive Web Application Logic
 * UI strings are loaded at startup from assets/locales/*.json
 */

// Application State
const state = {
  lang: 'en', // active UI language; resolved by initLocalization() (saved choice → browser → manifest default)
  theme: localStorage.getItem('ipatool_theme') || 'dark',
  activeTab: 'search',
  os: null, // 'windows' | 'darwin' | 'linux' | ..., from /api/status
  version: null,
  updateInfo: null,
  account: null,
  accounts: [],
  activeAccountId: '',
  isAuthenticated: false,
  activeDownloads: new Map(), // jobId -> job object
  downloadHistory: JSON.parse(localStorage.getItem('ipatool_download_history') || '[]'),
  lastPendingLogin: null, // { loginAttemptId, endpoint }; password stays server-side for the short 2FA challenge
  currentJobId: null,
  lastVersionsName: '', // app name remembered when opening version history from a search card
  versionsPage: null,   // current version-history page state: { ids, page, ctx }
  versionsRequestId: 0, // ignores version-history responses from a prior account/request
  isDownloading: false, // prevent double-click on download buttons
  permissionReport: null, // last /api/permissions answer, re-rendered on language change
  completedJobIds: new Set(), // prevent duplicate toasts/handlers for same job
  purchases: {
    apps: [],            // purchase history items from /api/purchases
    loaded: false,       // true once a successful response was received
    loading: false,
    error: '',
    fetchedAt: null,
    fromCache: false,
    loadedFor: null,     // selected profile and DSID the list belongs to
    requestId: 0          // invalidates responses from a previously selected account
  }
};

// ==========================================
// Localization
// ==========================================
// UI strings live next to the app, one file per language:
//   assets/locales/index.json  — { "default": "<code>", "languages": ["<code>", ...] }
//   assets/locales/<code>.json — { "meta": { "code", "name", "htmlLang", "intlLocale" }, "strings": { ... } }
// To add a language, drop a new <code>.json next to the others and list the code
// in index.json — no JavaScript changes are needed.

const LOCALIZATION = {
  dir: 'assets/locales/',
  fallbackLang: 'en',
  manifest: null,          // { default, languages }
  dictionaries: new Map(), // code -> strings
  metas: new Map()         // code -> meta
};

// Strings of the currently active language. Missing keys fall back to English
// through t(), so a partially translated file is always safe to ship.
function getDict() {
  return LOCALIZATION.dictionaries.get(state.lang) || {};
}

function getLangMeta(code = state.lang) {
  return LOCALIZATION.metas.get(code) || {};
}

function availableLanguages() {
  const languages = LOCALIZATION.manifest && LOCALIZATION.manifest.languages;
  return Array.isArray(languages) && languages.length ? languages.map(String) : [LOCALIZATION.fallbackLang];
}

// Translate a key, substituting {placeholders}.
function t(key, vars) {
  let text = getDict()[key];
  if (text === undefined) {
    text = (LOCALIZATION.dictionaries.get(LOCALIZATION.fallbackLang) || {})[key];
  }
  if (text === undefined) return key;
  if (vars) {
    Object.keys(vars).forEach(k => {
      text = text.replaceAll(`{${k}}`, vars[k]);
    });
  }
  return text;
}

// Best supported match for the languages requested by the browser ('' when none).
function detectBrowserLanguage(available) {
  const requested = (navigator.languages && navigator.languages.length)
    ? navigator.languages
    : [navigator.language || ''];
  for (const tag of requested) {
    const primary = String(tag || '').toLowerCase().split('-')[0];
    if (primary && available.includes(primary)) return primary;
  }
  return '';
}

async function fetchLocaleFile(file) {
  const res = await fetch(`${LOCALIZATION.dir}${file}`, { cache: 'no-cache' });
  if (!res.ok) throw new Error(`${file}: HTTP ${res.status}`);
  return res.json();
}

async function loadLocale(code) {
  if (LOCALIZATION.dictionaries.has(code)) return;
  const data = await fetchLocaleFile(`${code}.json`);
  LOCALIZATION.dictionaries.set(code, data.strings || {});
  LOCALIZATION.metas.set(code, data.meta || {});
}

function setActiveLanguage(code) {
  state.lang = code;
  const meta = getLangMeta(code);
  document.documentElement.setAttribute('lang', meta.htmlLang || code);
}

// Resolves the startup language: explicit user choice → browser language →
// manifest default. Nothing is persisted here, so users who never picked a
// language keep following their browser/system language.
async function initLocalization() {
  try {
    LOCALIZATION.manifest = await fetchLocaleFile('index.json');
  } catch (err) {
    console.warn('Localization files are unavailable, keeping the markup defaults:', err);
    return;
  }

  const available = availableLanguages();
  const saved = (localStorage.getItem('ipatool_lang') || '').toLowerCase();
  let code = available.includes(saved) ? saved : '';
  if (!code) code = detectBrowserLanguage(available);
  if (!code) {
    const fallback = LOCALIZATION.manifest.default;
    code = available.includes(fallback) ? fallback : available[0];
  }

  try {
    await loadLocale(code);
  } catch (err) {
    console.warn(`Failed to load locale "${code}":`, err);
    return;
  }
  setActiveLanguage(code);
}

// Name of a language as its speakers write it. index.json carries the names so
// the menu is complete before any dictionary is fetched; a newly added language
// still shows up as its code in upper case.
function languageName(code) {
  const names = (LOCALIZATION.manifest && LOCALIZATION.manifest.names) || {};
  return names[code] || getLangMeta(code).name || String(code).toUpperCase();
}

function languageMenu() {
  return document.getElementById('lang-menu');
}

// Builds one entry per language from index.json, current language marked.
function renderLanguageMenu() {
  const menu = languageMenu();
  if (!menu) return;

  menu.textContent = '';
  menu.setAttribute('aria-label', t('lang_toggle_title'));

  availableLanguages().forEach(code => {
    const option = document.createElement('button');
    option.type = 'button';
    option.className = 'lang-option' + (code === state.lang ? ' is_active' : '');
    option.setAttribute('role', 'option');
    option.setAttribute('aria-selected', code === state.lang ? 'true' : 'false');
    option.dataset.lang = code;
    option.addEventListener('click', () => selectLanguage(code));

    const name = document.createElement('span');
    name.className = 'lang-option-name';
    name.textContent = languageName(code);

    const tag = document.createElement('span');
    tag.className = 'lang-option-code';
    tag.textContent = String(code).toUpperCase();

    const check = document.createElement('span');
    check.className = 'lang-option-check';
    check.textContent = code === state.lang ? '✓' : '';
    check.setAttribute('aria-hidden', 'true');

    option.append(name, tag, check);
    menu.appendChild(option);
  });
}

function setLanguageMenuOpen(open) {
  const menu = languageMenu();
  const button = document.getElementById('lang-toggle');
  const wrapper = document.getElementById('lang-select');
  if (!menu) return;

  if (open) renderLanguageMenu();
  menu.hidden = !open;
  if (wrapper) wrapper.classList.toggle('is_open', !!open);
  if (button) button.setAttribute('aria-expanded', open ? 'true' : 'false');
}

// Moves the focus inside the open menu, wrapping around at both ends.
function focusLanguageOption(delta) {
  const menu = languageMenu();
  if (!menu) return;
  const options = Array.from(menu.querySelectorAll('.lang-option'));
  if (!options.length) return;

  const current = options.indexOf(document.activeElement);
  const next = current === -1
    ? (delta > 0 ? 0 : options.length - 1)
    : (current + delta + options.length) % options.length;
  options[next].focus();
}

function toggleLanguageMenu(event) {
  if (event) event.stopPropagation();
  const menu = languageMenu();
  const willOpen = !!menu && menu.hidden;
  setLanguageMenuOpen(willOpen);
  if (!willOpen) return;

  const target = menu.querySelector('.lang-option.is_active') || menu.querySelector('.lang-option');
  if (target) target.focus();
}

// Loads the chosen language, remembers it and repaints the interface.
async function selectLanguage(code) {
  const langButton = document.getElementById('lang-toggle');
  setLanguageMenuOpen(false);
  if (langButton) langButton.focus();
  if (!code || code === state.lang) return;

  if (langButton) langButton.disabled = true;
  try {
    await loadLocale(code);
  } catch (err) {
    console.warn(`Failed to switch language to "${code}":`, err);
    return;
  } finally {
    if (langButton) langButton.disabled = false;
  }

  try {
    localStorage.setItem('ipatool_lang', code);
  } catch (err) {
    console.warn('Could not remember the selected language:', err);
  }
  setActiveLanguage(code);
  applyLanguage();
}

// Called once after the markup is ready: closes the menu on an outside click or
// Escape and lets the arrow keys walk the list.
function initLanguageMenu() {
  const langMenu = languageMenu();
  const langButton = document.getElementById('lang-toggle');

  renderLanguageMenu();
  setLanguageMenuOpen(false);

  document.addEventListener('click', (event) => {
    const wrapper = document.getElementById('lang-select');
    const target = event.target;
    if (wrapper && target instanceof Node && wrapper.contains(target)) return;
    setLanguageMenuOpen(false);
  });

  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape') return;
    const menu = languageMenu();
    if (!menu || menu.hidden) return;
    setLanguageMenuOpen(false);
    if (langButton) langButton.focus();
  });

  if (langButton) {
    langButton.addEventListener('keydown', (event) => {
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
      event.preventDefault();
      const menu = languageMenu();
      if (!menu || menu.hidden) setLanguageMenuOpen(true);
      focusLanguageOption(event.key === 'ArrowDown' ? 1 : -1);
    });
  }

  if (langMenu) {
    langMenu.addEventListener('keydown', (event) => {
      const menu = languageMenu();
      if (!menu) return;
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        focusLanguageOption(event.key === 'ArrowDown' ? 1 : -1);
      } else if (event.key === 'Home' || event.key === 'End') {
        event.preventDefault();
        const options = Array.from(menu.querySelectorAll('.lang-option'));
        const target = event.key === 'Home' ? options[0] : options[options.length - 1];
        if (target) target.focus();
      } else if (event.key === 'Tab') {
        setLanguageMenuOpen(false);
      }
    });
  }
}

// Apply UI Localization
function applyLanguage() {
  const dict = getDict();
  document.querySelectorAll('[data-i18n]').forEach(el => {
    const key = el.getAttribute('data-i18n');
    if (dict[key]) {
      // Use innerHTML for elements that may contain HTML (like FAQ answers)
      const value = dict[key];
      if (value.includes('<')) {
        el.innerHTML = value;
      } else {
        el.textContent = value;
      }
    }
  });

  document.querySelectorAll('[data-i18n-placeholder]').forEach(el => {
    const key = el.getAttribute('data-i18n-placeholder');
    if (dict[key]) el.setAttribute('placeholder', dict[key]);
  });

  document.querySelectorAll('[data-i18n-title]').forEach(el => {
    const key = el.getAttribute('data-i18n-title');
    if (dict[key]) el.setAttribute('title', dict[key]);
  });

  const langLabel = document.getElementById('lang-label');
  if (langLabel) langLabel.textContent = state.lang.toUpperCase();
  renderLanguageMenu();

  // Re-render purchase history so table buttons/meta follow the language.
  if (typeof renderPurchases === 'function') renderPurchases();
  if (typeof renderDevmode === 'function') renderDevmode();
  if (typeof renderPermissions === 'function' && state.permissionReport) renderPermissions(state.permissionReport, false);
  if (typeof renderInstallDevices === 'function' && (installState.devices || []).length) renderInstallDevices();
  if (typeof renderVersionsPage === 'function' && state.versionsPage) renderVersionsPage();

  // Refresh dynamic account labels as well as the static translated markup.
  updateAccountStatusPill();
  renderAccountsList();
  updateBatchAccountContextLabels();
  renderBrandVersion();
  if (typeof renderDownloadsTab === 'function') renderDownloadsTab();
  if (typeof renderQueue === 'function') renderQueue();
  if (typeof renderLibrary === 'function') renderLibrary();
  if (typeof renderLibraryDevices === 'function') renderLibraryDevices();

  // Re-run iCloud presence check so its text follows the selected language.
  checkICloudStatus();
}

// Theme handling
function applyTheme() {
  document.documentElement.setAttribute('data-theme', state.theme);
  const darkIcon = document.getElementById('theme-icon-dark');
  const lightIcon = document.getElementById('theme-icon-light');
  if (darkIcon && lightIcon) {
    if (state.theme === 'dark') {
      darkIcon.style.display = 'block';
      lightIcon.style.display = 'none';
    } else {
      darkIcon.style.display = 'none';
      lightIcon.style.display = 'block';
    }
  }
}

function toggleTheme() {
  state.theme = state.theme === 'dark' ? 'light' : 'dark';
  localStorage.setItem('ipatool_theme', state.theme);
  applyTheme();
}

// Tab Switching
function switchTab(tabName) {
  state.activeTab = tabName;
  if (tabName === 'devmode') refreshMCPServerStatus();
  document.querySelectorAll('.tab-btn').forEach(btn => {
    btn.classList.toggle('active', btn.getAttribute('data-tab') === tabName);
  });
  document.querySelectorAll('.tab-content').forEach(sec => {
    sec.classList.toggle('active', sec.id === `tab-${tabName}`);
  });

  if (tabName === 'downloads') {
    renderDownloadsTab();
    renderQueue();
    startActiveDownloadsPolling();
    startQueuePolling();
  } else {
    stopActiveDownloadsPolling();
    stopQueuePolling();
  }

  if (tabName === 'library') {
    renderLibrary();
    if (!libraryState.loaded) refreshLibrary(true);
    loadLibraryFolder();
    refreshLibraryDevices();
  }

  if (tabName === 'install') {
    refreshInstallDevices();
    startInstallDevicesPolling();
  } else {
    stopInstallDevicesPolling();
  }

  if (tabName === 'devmode') {
    renderDevmode();
  }

  if (tabName === 'purchases') {
    // First load normally happens right after sign-in; this covers the case
    // where that request failed or the user opened the tab before it ran.
    if (state.isAuthenticated && !state.purchases.loaded && !state.purchases.loading) {
      refreshPurchases(false);
    } else {
      renderPurchases();
    }
  }
}

// Toast Notifications
function showToast(message, type = 'info') {
  const container = document.getElementById('toast-container');
  if (!container) return;

  const toast = document.createElement('div');
  toast.className = `toast toast-${type}`;
  
  let icon = 'ℹ️';
  if (type === 'success') icon = '✅';
  if (type === 'error') icon = '❌';

  toast.innerHTML = `<span>${icon}</span><span>${message}</span>`;
  container.appendChild(toast);

  setTimeout(() => {
    toast.style.opacity = '0';
    toast.style.transform = 'translateY(10px)';
    setTimeout(() => toast.remove(), 250);
  }, 4000);
}

// Helper: Copy to Clipboard
function copyToClipboard(text, msg) {
  navigator.clipboard.writeText(text).then(() => {
    showToast(msg || getDict().copied_toast, 'success');
  }).catch(() => {
    showToast(t('copy_failed'), 'error');
  });
}

// Helper: Parse App Store URL
function parseAppStoreUrl(input) {
  if (!input) return input;
  const match = input.match(/id(\d+)/i);
  if (match && match[1]) {
    return match[1];
  }
  return input.trim();
}

// Helper: Format bytes
function formatBytes(bytes) {
  if (!bytes || bytes === 0) return '0 B';
  const k = 1024;
  const sizes = ['B', 'KB', 'MB', 'GB'];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
}

// Helper: Toggle Password Visibility
function togglePasswordVisibility(inputId) {
  const input = document.getElementById(inputId);
  if (input) {
    input.type = input.type === 'password' ? 'text' : 'password';
  }
}

// ==========================================
// API Interaction & Account Management
// ==========================================

function activeAccountField(accountId = state.activeAccountId) {
  return accountId ? { accountId } : {};
}

function withActiveAccountQuery(query = '', accountId = state.activeAccountId) {
  const accountID = accountId;
  if (!accountID) return query;
  const separator = query ? '&' : '';
  return `${query}${separator}accountId=${encodeURIComponent(accountID)}`;
}

// Shows/hides platform-specific pieces of the UI once the server-reported OS
// is known. The iCloud-for-Windows card exists only on Windows: macOS syncs with
// the device through the system, and Linux has no such component at all.
function applyPlatformVisibility() {
  const isWindows = state.os === 'windows';

  const icloudCard = document.getElementById('icloud-presence-card');
  if (icloudCard) icloudCard.style.display = isWindows ? '' : 'none';
}

async function checkICloudStatus() {
  // The iCloud presence check is a Windows-only feature.
  if (state.os !== 'windows') return;

  const textEl = document.getElementById('icloud-status-text');
  const iconEl = document.getElementById('icloud-status-icon');
  const linkEl = document.getElementById('icloud-download-link');
  if (!textEl) return;
  const dict = getDict();

  try {
    const res = await fetch('/api/icloud/status');
    const data = await res.json();

    if (data.installed) {
      if (iconEl) iconEl.textContent = '✅';
      if (data.variant === 'classic') {
        textEl.textContent = `${dict.icloud_installed} ${dict.icloud_installed_classic}`;
      } else {
        textEl.textContent = dict.icloud_installed;
      }
      if (linkEl) linkEl.style.display = 'none';
    } else {
      if (iconEl) iconEl.textContent = '❌';
      textEl.textContent = dict.icloud_not_installed;
      if (linkEl) {
        linkEl.href = data.downloadUrl || dict.icloud_store_url || 'https://updates.cdn-apple.com/2020/windows/001-39935-20200911-1A70AA56-F448-11EA-8CC0-99D41950005E/iCloudSetup.exe';
        linkEl.style.display = 'inline-flex';
      }
    }
  } catch (err) {
    textEl.textContent = dict.anisette_alert_desc || '—';
  }
}

function applyAccountStatus(data) {
  const previousActiveAccountId = state.activeAccountId;
  state.isAuthenticated = Boolean(data && data.authenticated);
  state.account = data && data.account ? data.account : null;
  state.accounts = data && Array.isArray(data.accounts) ? data.accounts : [];
  state.activeAccountId = (data && data.activeAccountId) || (state.account && state.account.id) || '';
  if (previousActiveAccountId && previousActiveAccountId !== state.activeAccountId) {
    clearVersionHistoryForAccountChange();
  }
  if (data && data.os) state.os = data.os;
  if (data && data.version) state.version = data.version;
  updateAccountUI();
  onAuthStateChanged();
}

async function fetchStatus() {
  try {
    const res = await fetch('/api/status');
    const data = await res.json();
    applyAccountStatus(data);

    renderBrandVersion();
    checkAppUpdate();
    applyPlatformVisibility();
  } catch (err) {
    console.error('Failed to fetch status:', err);
    state.isAuthenticated = false;
    state.account = null;
    state.accounts = [];
    state.activeAccountId = '';
    updateAccountUI();
  }
}

function cleanWebGUIVersion(raw) {
  if (!raw) return '';
  return String(raw)
    .trim()
    .replace(/^[vV]/, '')
    .replace(/-webgui$/i, '')
    .trim();
}

function compareWebGUIVersionStrings(a, b) {
  const parse = (val) => {
    const clean = cleanWebGUIVersion(val);
    if (!clean || clean.toLowerCase() === 'dev') return null;
    const m = clean.match(/^(\d+(?:\.\d+)*)([a-zA-Z]*)$/);
    if (!m) return null;
    const nums = m[1].split('.').map(n => parseInt(n, 10));
    while (nums.length < 3) nums.push(0);
    return { nums, suffix: (m[2] || '').toLowerCase() };
  };
  const pa = parse(a);
  const pb = parse(b);
  if (!pa || !pb) return 0;
  const len = Math.max(pa.nums.length, pb.nums.length);
  for (let i = 0; i < len; i++) {
    const av = pa.nums[i] || 0;
    const bv = pb.nums[i] || 0;
    if (av !== bv) return av > bv ? 1 : -1;
  }
  if (pa.suffix !== pb.suffix) {
    return pa.suffix > pb.suffix ? 1 : -1;
  }
  return 0;
}

let updateCheckDone = false;

async function checkAppUpdate() {
  if (updateCheckDone) return;
  updateCheckDone = true;

  try {
    const res = await fetch('/api/update-check');
    const data = await res.json();
    if (res.ok && data && data.success) {
      if (data.currentVersion && !state.version) {
        state.version = data.currentVersion;
      }
      if (data.latestVersion) {
        state.updateInfo = {
          latestVersion: cleanWebGUIVersion(data.latestVersion),
          updateAvailable: !!data.updateAvailable,
          releasesUrl: data.releasesUrl || 'https://github.com/pdx15/ipatool-webGUI/releases'
        };
        renderBrandVersion();
        return;
      }
    }
  } catch (_) {
    // Fall back to direct GitHub API check below
  }

  try {
    const ghRes = await fetch('https://api.github.com/repos/pdx15/ipatool-webGUI/releases/latest');
    if (!ghRes.ok) return;
    const ghData = await ghRes.json();
    const latestClean = cleanWebGUIVersion(ghData.tag_name || ghData.name || '');
    const currentClean = cleanWebGUIVersion(state.version || '');
    if (latestClean) {
      state.updateInfo = {
        latestVersion: latestClean,
        updateAvailable: !!(currentClean && currentClean.toLowerCase() !== 'dev' && compareWebGUIVersionStrings(latestClean, currentClean) > 0),
        releasesUrl: ghData.html_url || 'https://github.com/pdx15/ipatool-webGUI/releases'
      };
      renderBrandVersion();
    }
  } catch (_) {
    // Ignore offline / rate-limit errors
  }
}

function renderBrandVersion() {
  const verEl = document.getElementById('brand-version');
  const pillEl = document.getElementById('brand-update-pill');
  if (!verEl) return;

  const displayVer = cleanWebGUIVersion(state.version || '');
  if (!displayVer) {
    verEl.style.display = 'none';
    if (pillEl) pillEl.style.display = 'none';
    return;
  }

  const releasesUrl = (state.updateInfo && state.updateInfo.releasesUrl) || 'https://github.com/pdx15/ipatool-webGUI/releases';
  verEl.textContent = displayVer;
  verEl.href = releasesUrl;
  verEl.style.display = 'inline-block';

  const hasUpdate = !!(state.updateInfo && state.updateInfo.updateAvailable && state.updateInfo.latestVersion);
  verEl.classList.toggle('has-update', hasUpdate);

  if (hasUpdate) {
    const latest = state.updateInfo.latestVersion;
    const tip = t('update_tip_available', { latest, current: displayVer });
    verEl.title = tip;
    if (pillEl) {
      pillEl.href = releasesUrl;
      pillEl.title = tip;
      pillEl.textContent = t('update_pill_new', { latest });
      pillEl.style.display = 'inline-flex';
    }
  } else {
    verEl.title = t('version_tip_current', { current: displayVer });
    if (pillEl) {
      pillEl.style.display = 'none';
    }
  }
}

function updateAccountStatusPill() {
  const pill = document.getElementById('account-status-pill');
  const text = document.getElementById('account-status-text');
  if (!pill || !text) return;

  const dict = getDict();
  if (state.isAuthenticated && state.account) {
    pill.className = 'account-pill logged-in';
    const email = state.account.email || '';
    const name = state.account.name || email.split('@')[0] || email || 'Apple ID';
    text.textContent = `🟢 ${name}${email ? ` (${email})` : ''}`;
  } else {
    pill.className = 'account-pill logged-out';
    text.textContent = `🔴 ${dict.auth_not_logged_in}`;
  }
}

function renderAccountsList() {
  const list = document.getElementById('accounts-list');
  const empty = document.getElementById('accounts-empty');
  const count = document.getElementById('accounts-count');
  if (!list) return;

  list.replaceChildren();
  const accounts = Array.isArray(state.accounts) ? state.accounts : [];
  if (count) count.textContent = String(accounts.length);
  if (empty) empty.style.display = accounts.length ? 'none' : 'block';

  const dict = getDict();
  accounts.forEach(account => {
    const row = document.createElement('div');
    row.className = `account-profile-row${account.id === state.activeAccountId ? ' is-active' : ''}`;

    const details = document.createElement('div');
    details.className = 'account-profile-details';
    const title = document.createElement('strong');
    title.textContent = account.name || (account.email ? account.email.split('@')[0] : account.email) || 'Apple ID';
    const email = document.createElement('span');
    email.className = 'text-secondary account-profile-email';
    email.textContent = account.email || '';
    details.append(title, email);

    const badge = document.createElement('span');
    badge.className = account.active ? 'badge badge-success' : 'badge';
    badge.textContent = account.active ? dict.accounts_active : (account.authenticated ? dict.auth_logged_in : dict.accounts_not_authenticated);

    const actions = document.createElement('div');
    actions.className = 'account-profile-actions';
    if (!account.active) {
      const switchButton = document.createElement('button');
      switchButton.type = 'button';
      switchButton.className = 'btn btn-outline btn-sm';
      switchButton.textContent = dict.accounts_switch;
      switchButton.addEventListener('click', () => activateAccount(account.id));
      actions.appendChild(switchButton);
    }
    const removeButton = document.createElement('button');
    removeButton.type = 'button';
    removeButton.className = 'btn btn-outline btn-sm account-remove-btn';
    removeButton.textContent = '×';
    removeButton.title = dict.logout_btn;
    removeButton.setAttribute('aria-label', dict.logout_btn);
    removeButton.addEventListener('click', () => removeAccount(account.id));
    actions.appendChild(removeButton);

    row.append(details, badge, actions);
    list.appendChild(row);
  });
}

function updateAccountUI() {
  updateAccountStatusPill();
  renderAccountsList();

  const loggedInBox = document.getElementById('account-logged-in-box');
  const addBox = document.getElementById('account-add-box');
  const authenticated = Boolean(state.isAuthenticated && state.account);
  if (loggedInBox) loggedInBox.style.display = authenticated ? 'block' : 'none';
  if (addBox) addBox.style.display = 'block';

  if (authenticated) {
    const nameEl = document.getElementById('account-user-name');
    const emailEl = document.getElementById('account-user-email');
    const countryEl = document.getElementById('account-country');
    const dsidEl = document.getElementById('account-dsid');
    const initialsEl = document.getElementById('account-initials');

    if (nameEl) nameEl.textContent = state.account.name || t('default_user_name');
    if (emailEl) emailEl.textContent = state.account.email || '';
    if (countryEl) countryEl.textContent = state.account.storefront || 'Apple App Store';
    if (dsidEl) dsidEl.textContent = state.account.dsid || '—';
    if (initialsEl) {
      const char = (state.account.name || state.account.email || 'A')[0].toUpperCase();
      initialsEl.textContent = char;
    }
  }
}

async function activateAccount(accountId) {
  if (!accountId || accountId === state.activeAccountId) return;
  try {
    const res = await fetch('/api/accounts/activate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ accountId })
    });
    const data = await res.json();
    if (!res.ok || !data.success) {
      showToast(data.message || t('account_switch_failed'), 'error');
      return;
    }
    applyAccountStatus(data);
    showToast(getDict().accounts_switched_toast, 'success');
  } catch (err) {
    showToast(t('account_switch_error'), 'error');
  }
}

async function removeAccount(accountId) {
  if (!accountId) return;
  const dict = getDict();
  if (!confirm(dict.accounts_remove_confirm)) return;
  try {
    const res = await fetch('/api/accounts/remove', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ accountId })
    });
    const data = await res.json();
    if (!res.ok || !data.success) {
      showToast(data.message || t('account_remove_failed'), 'error');
      return;
    }
    applyAccountStatus(data);
    showToast(dict.accounts_removed_toast, 'success');
  } catch (err) {
    showToast(t('account_remove_error'), 'error');
  }
}

// Handle Login
async function handleLogin(e) {
  e.preventDefault();
  const email = document.getElementById('login-email').value.trim();
  const password = document.getElementById('login-password').value;
  const submitBtn = document.getElementById('login-submit-btn');

  if (!email || !password) {
    showToast(t('login_fill_fields'), 'error');
    return;
  }

  const originalHtml = submitBtn.innerHTML;
  submitBtn.disabled = true;
  submitBtn.textContent = t('login_submitting');

  await submitLogin('/api/auth/login', email, password, '', submitBtn, originalHtml);
}

// Login submission helper (reused for 2FA retry).
async function submitLogin(endpoint, email, password, authCode, submitBtn, originalHtml) {
  const isChallenge = Boolean(authCode && state.lastPendingLogin?.loginAttemptId);
  const payload = isChallenge
    ? { loginAttemptId: state.lastPendingLogin.loginAttemptId, authCode }
    : { email, password };
  try {
    const res = await fetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    const data = await res.json();

    if (data.authCodeRequired) {
      // The backend keeps the short-lived password challenge; the browser only
      // retains its opaque attempt ID while the user enters the 2FA code.
      state.lastPendingLogin = { loginAttemptId: data.loginAttemptId, endpoint };
      open2FAModal();
      showToast(t('login_2fa_required'), 'info');
    } else if (data.anisetteRequired) {
      showToast(t('icloud_error_toast', { message: data.message || t('icloud_error_hint') }), 'error');
      switchTab('account');
    } else if (data.success) {
      close2FAModal();
      const form = document.getElementById('login-form');
      if (form) form.reset();
      applyAccountStatus(data);
      showToast(t('login_success_toast', { email: data.account.email }), 'success');
    } else {
      showToast(data.message || t('login_auth_error'), 'error');
    }
  } catch (err) {
    showToast(t('server_offline_error'), 'error');
  } finally {
    const passwordInput = document.getElementById('login-password');
    if (!isChallenge && passwordInput) passwordInput.value = '';
    if (submitBtn) {
      submitBtn.disabled = false;
      if (originalHtml) submitBtn.innerHTML = originalHtml;
    }
    applyLanguage();
  }
}

// 2FA Modal Handlers
function open2FAModal() {
  const modal = document.getElementById('two-factor-modal');
  const input = document.getElementById('two-factor-code');
  if (modal) {
    modal.style.display = 'flex';
    if (input) {
      input.value = '';
      input.focus();
    }
  }
}

function close2FAModal() {
  const modal = document.getElementById('two-factor-modal');
  if (modal) modal.style.display = 'none';
  state.lastPendingLogin = null;
}

async function handle2FASubmit(e) {
  e.preventDefault();
  const code = document.getElementById('two-factor-code').value.trim();
  const submitBtn = document.getElementById('two-factor-submit-btn');

  if (!code || code.length < 6) {
    showToast(t('enter_2fa_code'), 'error');
    return;
  }

  if (!state.lastPendingLogin) {
    close2FAModal();
    return;
  }

  const originalHtml = submitBtn.innerHTML;
  submitBtn.disabled = true;
  submitBtn.textContent = t('verifying_code');

  // Reuse the same login flow that triggered the 2FA prompt (standard or the
  // macOS MZFinance test path), so the retry does not switch flows.
  const endpoint = state.lastPendingLogin.endpoint || '/api/auth/login';
  await submitLogin(endpoint, '', '', code, submitBtn, originalHtml);
}

// Remove the active Apple ID profile and revoke its local session.
async function confirmLogout() {
  if (state.activeAccountId) await removeAccount(state.activeAccountId);
}

// ==========================================
// App Search & Browse
// ==========================================

function quickSearch(term) {
  const input = document.getElementById('search-input');
  if (input) {
    input.value = term;
    handleSearch(new Event('submit'));
  }
}

function clearSearch() {
  const input = document.getElementById('search-input');
  const clearBtn = document.getElementById('search-clear-btn');
  if (input) {
    input.value = '';
    input.focus();
  }
  if (clearBtn) clearBtn.style.display = 'none';
  document.getElementById('search-results-wrapper').style.display = 'none';
  document.getElementById('search-empty').style.display = 'block';
  document.getElementById('search-no-results').style.display = 'none';
}

// Fetches both result groups for a search: the apps that were removed from the
// App Store but stay downloadable by ID (the Apps_ID_List.txt catalog) and the
// official App Store results. /api/search/all returns them in the order the UI
// renders them — removed apps first — so the grouping does not depend on which
// of two parallel responses happens to arrive earlier. If the merged endpoint
// is unavailable (older backend), fall back to the two separate endpoints.
async function fetchSearchResults(term, platform, limit) {
  const termParam = `term=${encodeURIComponent(term)}`;
  try {
    const res = await fetch(`/api/search/all?${withActiveAccountQuery(`${termParam}&platform=${platform}&limit=${limit}`)}`);
    if (res.ok) {
      const data = await res.json();
      if (data && data.success) {
        return {
          apps: data.official?.results || [],
          removedApps: data.removed?.results || [],
          message: data.official?.error || ''
        };
      }
    }
  } catch (e) { /* merged endpoint unavailable — use the separate ones */ }

  const [searchRes, removedRes] = await Promise.all([
    fetch(`/api/search?${withActiveAccountQuery(`${termParam}&platform=${platform}&limit=${limit}`)}`),
    fetch(`/api/removed-apps?${termParam}&limit=${limit}`)
  ]);
  const data = await searchRes.json();
  if (!data.success) {
    return { apps: [], removedApps: [], message: data.message || t('search_error') };
  }

  let removedData = { success: false, results: [] };
  try {
    removedData = await removedRes.json();
  } catch (e) { /* removed list endpoint unavailable — treat as empty */ }

  return {
    apps: data.results || [],
    removedApps: (removedData && removedData.success) ? (removedData.results || []) : [],
    message: ''
  };
}

async function handleSearch(e) {
  if (e) e.preventDefault();
  let term = document.getElementById('search-input').value.trim();
  const platform = document.getElementById('search-platform').value;
  const limit = document.getElementById('search-limit').value;

  if (!term) {
    showToast(t('search_query_empty'), 'info');
    return;
  }

  // Check if it's an App Store URL
  term = parseAppStoreUrl(term);

  const loadingEl = document.getElementById('search-loading');
  const emptyEl = document.getElementById('search-empty');
  const noResultsEl = document.getElementById('search-no-results');
  const resultsWrapper = document.getElementById('search-results-wrapper');
  const resultsGrid = document.getElementById('search-results-grid');
  const resultsCount = document.getElementById('results-count');
  const clearBtn = document.getElementById('search-clear-btn');

  if (clearBtn) clearBtn.style.display = 'block';
  emptyEl.style.display = 'none';
  noResultsEl.style.display = 'none';
  resultsWrapper.style.display = 'none';
  loadingEl.style.display = 'block';

  try {
    const { apps, removedApps, message } = await fetchSearchResults(term, platform, limit);

    loadingEl.style.display = 'none';

    if (message) {
      showToast(message, 'error');
      if (removedApps.length === 0) {
        emptyEl.style.display = 'block';
        return;
      }
    }

    const officialSection = document.getElementById('official-results-section');
    const officialHeader = document.getElementById('official-results-header');
    const removedSection = document.getElementById('removed-results-section');
    const removedGrid = document.getElementById('removed-results-grid');
    const removedCount = document.getElementById('removed-results-count');

    resultsGrid.innerHTML = '';
    removedGrid.innerHTML = '';

    // Removed apps are rendered first (their section comes before the official
    // one in index.html), so they are the first thing you see after a search.
    if (removedApps.length > 0) {
      removedSection.style.display = 'block';
      removedCount.textContent = batchText('removed_found', { count: removedApps.length });
      removedApps.forEach(app => removedGrid.appendChild(createRemovedAppCard(app, platform)));
    } else {
      removedSection.style.display = 'none';
    }

    if (apps.length > 0) {
      officialSection.style.display = 'block';
      resultsCount.textContent = batchText('results_found', { count: apps.length });
      apps.forEach(app => resultsGrid.appendChild(createAppCard(app, platform)));
    } else {
      officialSection.style.display = 'none';
    }

    // The divider only makes sense when both groups are on screen; otherwise
    // the official results would start with a stray horizontal rule.
    if (officialHeader) {
      officialHeader.classList.toggle('results-header-divider', removedApps.length > 0 && apps.length > 0);
    }

    if (apps.length === 0 && removedApps.length === 0) {
      noResultsEl.style.display = 'block';
      resultsWrapper.style.display = 'none';
      return;
    }

    resultsWrapper.style.display = 'block';
  } catch (err) {
    loadingEl.style.display = 'none';
    showToast(t('server_connection_error'), 'error');
    emptyEl.style.display = 'block';
  }
}

function createAppCard(app, platform) {
  const card = document.createElement('div');
  card.className = 'app-card';

  const iconUrl = app.artworkUrl512 || app.artworkUrl100 || app.artworkUrl60;
  const priceText = app.price === 0 || !app.price ? (getDict().free_price || 'Free') : (app.formattedPrice || `$${app.price}`);
  const dict = getDict();
  const dlBtnText = platformOSLabel(platform) === 'macOS' ? (dict.download_btn_pkg || dict.download_btn) : dict.download_btn;

  card.innerHTML = `
    <div class="app-main-info">
      ${iconUrl ? `<img src="${iconUrl}" alt="${app.trackName}" class="app-icon-img" loading="lazy" onerror="this.outerHTML='<div class=\\'app-icon-fallback\\'>📱</div>'">` : `<div class="app-icon-fallback">📱</div>`}
      <div class="app-meta">
        <h3 class="app-name" title="${app.trackName}">${app.trackName || t('purchases_unknown_app')}</h3>
        <p class="app-artist" title="${app.artistName || app.sellerName || ''}">${app.artistName || app.sellerName || 'Apple Developer'}</p>
        <div class="app-badges">
          <span class="badge badge-price">${priceText}</span>
          ${app.version ? `<span class="badge badge-version">v${app.version}</span>` : ''}
          ${app.fileSizeBytes ? `<span class="badge">${formatBytes(app.fileSizeBytes)}</span>` : ''}
          <span class="badge">${platform.toUpperCase()}</span>
        </div>
      </div>
    </div>

    <div class="app-identifiers">
      <div class="id-row">
        <span class="id-label">${t('bundle_id_label')}</span>
        <span class="id-value">
          <code>${app.bundleId}</code>
          <button type="button" class="copy-icon-btn" onclick="copyToClipboard('${app.bundleId}')" title="${t('copy_tooltip')}">📋</button>
        </span>
      </div>
      <div class="id-row">
        <span class="id-label">${t('app_id_label')}</span>
        <span class="id-value">
          <code>${app.trackId}</code>
          <button type="button" class="copy-icon-btn" onclick="copyToClipboard('${app.trackId}')" title="${t('copy_tooltip')}">📋</button>
        </span>
      </div>
    </div>

    <div class="app-actions">
      <button class="btn btn-primary" onclick="startAppDownload('${app.bundleId}', ${app.trackId}, '${platform}', '${app.trackName.replace(/'/g, "\\'")}', '${iconUrl || ''}')">
        ⬇️ ${dlBtnText}
      </button>
      <button class="btn btn-outline" onclick="purchaseApp('${app.bundleId}', '${platform}')" title="${t('acquire_license_tooltip')}">
        🛒 ${dict.license_btn}
      </button>
      <button class="btn btn-outline" onclick="viewAppVersions('${app.bundleId}', ${app.trackId}, '${app.trackName.replace(/'/g, "\\'")}', '${platform}')" title="${t('batch_version_history')}">
        🕒 ${dict.versions_btn}
      </button>
    </div>
  `;

  return card;
}

// Renders a card for an app that was removed from the App Store but is still
// downloadable by its numeric App ID (from the Apps_ID_List.txt catalog).
// Unlike official results there is no artwork or bundle ID, so only App ID
// based actions (download / version history) are offered.
function createRemovedAppCard(app, platform) {
  const card = document.createElement('div');
  card.className = 'app-card removed-app-card';

  const dict = getDict();
  const dlBtnText = platformOSLabel(platform) === 'macOS' ? (dict.download_btn_pkg || dict.download_btn) : dict.download_btn;
  const name = app.name || String(app.appId);
  const nameEsc = String(name).replace(/'/g, "\\'");
  const appId = Number(app.appId) || 0;

  card.innerHTML = `
    <div class="app-main-info">
      <div class="app-icon-fallback removed-icon">🗄️</div>
      <div class="app-meta">
        <h3 class="app-name" title="${batchEscapeHtml(name)}">${batchEscapeHtml(name)}</h3>
        <p class="app-artist">App ID: <code>${appId}</code></p>
        <div class="app-badges">
          <span class="badge badge-removed">${dict.removed_badge}</span>
          <span class="badge">${platform.toUpperCase()}</span>
        </div>
      </div>
    </div>

    <div class="app-identifiers">
      <div class="id-row">
        <span class="id-label">${t('app_id_label')}</span>
        <span class="id-value">
          <code>${appId}</code>
          <button type="button" class="copy-icon-btn" onclick="copyToClipboard('${appId}')" title="${t('copy_tooltip')}">📋</button>
        </span>
      </div>
    </div>

    <div class="app-actions">
      <button class="btn btn-primary" onclick="startAppDownload('', ${appId}, '${platform}', '${nameEsc}', '')">
        ⬇️ ${dlBtnText}
      </button>
      <button class="btn btn-outline" onclick="viewAppVersions('', ${appId}, '${nameEsc}', '${platform}')" title="${t('batch_version_history')}">
        🕒 ${dict.versions_btn}
      </button>
    </div>
  `;

  return card;
}

// Purchase App License
async function purchaseApp(bundleId, platform = 'iphone') {
  if (!state.isAuthenticated) {
    showToast(t('need_account_for_license'), 'error');
    switchTab('account');
    return;
  }

  showToast(t('license_requesting_toast', { bundleId }), 'info');

  try {
    const res = await fetch('/api/purchase', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ bundleId, platform, ...activeAccountField() })
    });
    const data = await res.json();

    if (data.success) {
      if (data.alreadyOwned) {
        showToast(t('license_already_owned'), 'success');
      } else {
        showToast(t('license_success'), 'success');
      }
    } else {
      showToast(data.message || t('license_error'), 'error');
    }
  } catch (err) {
    showToast(t('server_request_error'), 'error');
  }
}

// ==========================================
// Download Execution & Real-Time Progress
// ==========================================

async function startAppDownload(bundleId, appId, platform, appName, iconUrl, versionId = '') {
  if (!state.isAuthenticated) {
    showToast(t('need_account_for_download'), 'error');
    switchTab('account');
    return;
  }

  // Prevent double-click
  if (state.isDownloading) {
    return;
  }
  state.isDownloading = true;

  // Open download progress modal
  openDownloadModal(appName, bundleId, iconUrl, platform);

  try {
    const res = await fetch('/api/download', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...activeAccountField(),
        bundleId: bundleId || '',
        appId: appId ? parseInt(appId, 10) : 0,
        appName: appName || '',
        platform: platform || 'iphone',
        externalVersionId: versionId || '',
        purchase: true // auto purchase enabled
      })
    });
    const data = await res.json();

    if (!data.success) {
      state.isDownloading = false;
      updateDownloadModalError(data.message || t('download_start_error'));
      return;
    }

    state.currentJobId = data.jobId;
    trackDownloadProgress(data.jobId, appName, bundleId, iconUrl, platform);
  } catch (err) {
    state.isDownloading = false;
    updateDownloadModalError(t('download_start_local_error'));
  }
}

function updateDownloadModalStepLabels(platform) {
  const isMac = platformOSLabel(platform) === 'macOS';
  const stepDownloadText = document.querySelector('#step-download .step-text');
  if (stepDownloadText) {
    const key = isMac ? 'step_download_pkg' : 'step_download';
    stepDownloadText.setAttribute('data-i18n', key);
    stepDownloadText.textContent = batchText(key);
  }
}

function openDownloadModal(title, subtitle, iconUrl, platform = 'iphone') {
  const modal = document.getElementById('download-modal');
  const titleEl = document.getElementById('dl-modal-title');
  const subEl = document.getElementById('dl-modal-subtitle');
  const iconEl = document.getElementById('dl-modal-icon');
  const fillEl = document.getElementById('dl-progress-bar-fill');
  const percentEl = document.getElementById('dl-progress-percent');
  const bytesEl = document.getElementById('dl-progress-bytes');
  const speedEl = document.getElementById('dl-progress-speed');
  const errorBox = document.getElementById('dl-error-box');
  const openBtn = document.getElementById('dl-modal-open-btn');

  if (titleEl) titleEl.textContent = title || t('dl_modal_default_title');
  if (subEl) subEl.textContent = subtitle || t('dl_modal_default_subtitle');
  if (iconEl) {
    if (iconUrl) {
      iconEl.innerHTML = `<img src="${iconUrl}" style="width:64px;height:64px;border-radius:14px;">`;
    } else {
      iconEl.textContent = '📦';
    }
  }

  if (fillEl) fillEl.style.width = '0%';
  if (percentEl) percentEl.textContent = '0%';
  if (bytesEl) bytesEl.textContent = '0 / 0 MB';
  if (speedEl) speedEl.textContent = '—';
  if (errorBox) errorBox.style.display = 'none';
  updateDownloadModalWarning('');
  if (openBtn) openBtn.style.display = 'none';

  // Reset steps
  document.querySelectorAll('.dl-step').forEach(step => step.className = 'dl-step');
  updateDownloadModalStepLabels(platform);
  const stepLicense = document.getElementById('step-license');
  if (stepLicense) stepLicense.classList.add('active');

  if (modal) modal.style.display = 'flex';
}

// Maps a server-side job warning to the localised text shown in the UI.
function localizeJobWarning(warning) {
  if (!warning) return '';
  return String(warning).split(/\n+/).filter(Boolean).map((item) => {
    if (item === 'ipatool-gui-filename-fallback') return batchText('filename_warning');
    if (/sinf/i.test(item)) return batchText('no_sinf_warning');
    return item;
  }).join(' ');
}

function updateDownloadModalWarning(warning) {
  const box = document.getElementById('dl-warning-box');
  const text = document.getElementById('dl-warning-text');
  if (!box || !text) return;
  const msg = localizeJobWarning(warning);
  text.textContent = msg;
  box.style.display = msg ? 'block' : 'none';
}

function updateDownloadModalError(errMsg) {
  const errorBox = document.getElementById('dl-error-box');
  const errorText = document.getElementById('dl-error-text');
  if (errorBox && errorText) {
    errorText.textContent = errMsg;
    errorBox.style.display = 'block';
  }
}

function closeDownloadModal() {
  const modal = document.getElementById('download-modal');
  if (modal) modal.style.display = 'none';
}

function trackDownloadProgress(jobId, appName, bundleId, iconUrl, platform = 'iphone') {
  const fillEl = document.getElementById('dl-progress-bar-fill');
  const percentEl = document.getElementById('dl-progress-percent');
  const bytesEl = document.getElementById('dl-progress-bytes');
  const speedEl = document.getElementById('dl-progress-speed');
  const subEl = document.getElementById('dl-modal-subtitle');
  const openBtn = document.getElementById('dl-modal-open-btn');

  let handling = false; // Prevent parallel callback execution

  const interval = setInterval(async () => {
    // Skip if already handling or job already fully processed
    if (handling || state.completedJobIds.has(jobId)) return;
    handling = true;

    try {
      const res = await fetch(`/api/download/status?jobId=${jobId}`);
      const job = await res.json();

      if (!job.id) {
        clearInterval(interval);
        handling = false;
        return;
      }

      const effectivePlatform = job.platform || platform || 'iphone';
      const isMac = platformOSLabel(effectivePlatform) === 'macOS' || /\.pkg$/i.test(job.outputPath || '');
      updateDownloadModalStepLabels(isMac ? 'macos' : effectivePlatform);

      // Update state
      state.activeDownloads.set(jobId, job);
      updateDownloadsBadge();
      renderActiveDownloadsTab();

      // Update modal progress bar
      const pct = Math.min(100, Math.max(0, job.progress || 0));
      if (fillEl) fillEl.style.width = `${pct}%`;
      if (percentEl) percentEl.textContent = `${pct.toFixed(1)}%`;
      if (bytesEl) {
        bytesEl.textContent = job.totalBytes > 0
          ? `${formatBytes(job.bytesRead)} / ${formatBytes(job.totalBytes)}`
          : `${formatBytes(job.bytesRead)}`;
      }
      if (speedEl) speedEl.textContent = job.speed || '';

      // Update steps
      const stepLic = document.getElementById('step-license');
      const stepDl = document.getElementById('step-download');
      const stepSinf = document.getElementById('step-sinf');
      if (job.status === 'purchasing' || job.status === 'queued') {
        if (stepLic) {
          stepLic.classList.remove('completed');
          stepLic.classList.add('active');
        }
        if (stepDl) stepDl.classList.remove('active', 'completed');
        if (stepSinf) stepSinf.classList.remove('active', 'completed');
        if (subEl) subEl.textContent = t('dl_modal_status_licensing');
      } else if (job.status === 'downloading') {
        if (stepLic) {
          stepLic.classList.remove('active');
          stepLic.classList.add('completed');
        }
        if (stepDl) {
          stepDl.classList.remove('completed');
          stepDl.classList.add('active');
        }
        if (stepSinf) stepSinf.classList.remove('active', 'completed');
        if (subEl) subEl.textContent = t('dl_modal_status_downloading');
      } else if (job.status === 'patching') {
        if (stepLic) {
          stepLic.classList.remove('active');
          stepLic.classList.add('completed');
        }
        if (stepDl) {
          stepDl.classList.remove('active');
          stepDl.classList.add('completed');
        }
        if (stepSinf) {
          stepSinf.classList.remove('completed');
          stepSinf.classList.add('active');
        }
        if (subEl) subEl.textContent = t('dl_modal_status_patching');
      } else if (job.status === 'paused') {
        // A paused job lives in the download queue; it must not block starting
        // another download and it keeps its own progress in the queue card.
        state.isDownloading = false;
        if (subEl) subEl.textContent = batchText('batch_download_status_paused');
        if (speedEl) speedEl.textContent = '';
      } else if (job.status === 'cancelled') {
        clearInterval(interval);
        state.activeDownloads.delete(jobId);
        state.isDownloading = false;
        updateDownloadsBadge();
        renderActiveDownloadsTab();
        if (subEl) subEl.textContent = batchText('batch_download_status_cancelled');
        showToast(batchText('queue_cancelled_toast'), 'info');
        handling = false;
        return;
      } else if (job.status === 'completed') {
        clearInterval(interval);

        // Skip if already processed (prevents duplicate toasts from parallel callbacks)
        if (state.completedJobIds.has(jobId)) {
          handling = false;
          return;
        }
        state.completedJobIds.add(jobId);

        document.getElementById('step-sinf')?.classList.add('completed');
        document.getElementById('step-complete')?.classList.add('completed');
        if (subEl) subEl.textContent = batchText(isMac ? 'dl_completed_pkg' : 'dl_completed_ipa');
        if (fillEl) fillEl.style.width = '100%';
        if (percentEl) percentEl.textContent = '100%';
        if (openBtn) {
          openBtn.style.display = 'inline-flex';
          openBtn.setAttribute('data-path', job.outputPath || '');
        }

        addToHistory({
          appName: job.appName || appName || bundleId,
          bundleId: job.bundleId || bundleId,
          version: job.version || '',
          outputPath: job.outputPath,
          bytes: job.totalBytes,
          date: new Date().toLocaleString()
        });

        state.activeDownloads.delete(jobId);
        state.isDownloading = false;
        updateDownloadsBadge();
        renderActiveDownloadsTab();
        if (job.warning) {
          updateDownloadModalWarning(job.warning);
          showToast(localizeJobWarning(job.warning), 'warning');
        } else {
          showToast(t('file_saved_toast', { path: job.outputPath }), 'success');
        }
        handling = false;
        return;
      } else if (job.status === 'error') {
        clearInterval(interval);
        updateDownloadModalError(job.error || t('dl_modal_download_failed'));
        state.activeDownloads.delete(jobId);
        state.isDownloading = false;
        updateDownloadsBadge();
        renderActiveDownloadsTab();
        handling = false;
        return;
      }

      handling = false;
    } catch (err) {
      console.error('Progress poll error:', err);
      handling = false;
    }
  }, 1000);
}

function openCompletedFolder() {
  const openBtn = document.getElementById('dl-modal-open-btn');
  const path = openBtn ? openBtn.getAttribute('data-path') : '';
  openOutputFolder(path);
}

// ==========================================
// Direct Download Form
// ==========================================

async function handleDirectDownload(e) {
  e.preventDefault();
  const rawId = document.getElementById('direct-app-id').value.trim();
  const platform = document.getElementById('direct-platform').value;
  const versionId = document.getElementById('direct-version-id').value.trim();
  const purchase = document.getElementById('direct-purchase').checked;

  if (!rawId) {
    showToast(t('direct_specify_id'), 'error');
    return;
  }

  const parsedId = parseAppStoreUrl(rawId);
  const isNumeric = /^\d+$/.test(parsedId);

  const bundleId = isNumeric ? '' : parsedId;
  const appId = isNumeric ? parsedId : 0;

  await startAppDownload(bundleId, appId, platform, parsedId, '', versionId);
}

// ==========================================
// Version History Tab
// ==========================================

function clearVersionHistoryForAccountChange() {
  state.versionsRequestId += 1;
  state.versionsPage = null;
  state.lastVersionsName = '';
  state.lastVersionsAppId = 0;
  state.lastVersionsInput = '';

  const loading = document.getElementById('versions-loading');
  const container = document.getElementById('versions-container');
  const tableBody = document.getElementById('versions-table-body');
  const title = document.getElementById('versions-app-title');
  const bundle = document.getElementById('versions-app-bundle');
  const badge = document.getElementById('versions-count-badge');
  if (loading) loading.style.display = 'none';
  if (container) container.style.display = 'none';
  if (tableBody) tableBody.replaceChildren();
  if (title) title.textContent = '';
  if (bundle) bundle.textContent = '';
  if (badge) badge.textContent = '';
  ['versions-pager-top', 'versions-pager-bottom'].forEach(id => {
    const pager = document.getElementById(id);
    if (pager) pager.replaceChildren();
  });
}

async function viewAppVersions(bundleId, appId, appName, platform = 'iphone') {
  switchTab('versions');
  // Remember the app name and numeric ID so /api/versions and metadata batches
  // do not need to re-run Lookup when opened from an existing app card.
  state.lastVersionsName = appName || '';
  state.lastVersionsAppId = Number(appId) || 0;
  state.lastVersionsInput = String(bundleId || appId || '').trim();
  const platformSelect = document.getElementById('versions-platform');
  if (platformSelect && platform) {
    platformSelect.value = platform;
  }
  const input = document.getElementById('versions-input');
  if (input) {
    input.value = bundleId || appId;
    handleFetchVersions(new Event('submit'));
  }
}

// Fetches the Display Version and Release Date for a single build and fills
// the corresponding cells in the version history table.
async function fetchVersionMetadata(bundleId, appId, versionId, platform = 'iphone', accountId = state.activeAccountId) {
  try {
    const params = new URLSearchParams({ bundleId, appId: String(appId), versionId: String(versionId), platform, ...activeAccountField(accountId) });
    const res = await fetch(`/api/version-metadata?${params}`);
    const data = await res.json();
    const dispEl = document.getElementById(`disp-ver-${versionId}`);
    const dateEl = document.getElementById(`date-ver-${versionId}`);
    if (!dispEl && !dateEl) return;

    if (data.success) {
      if (dispEl) dispEl.innerHTML = renderDisplayVersionCell(data.displayVersion, data.minimumOSVersion, platform);
      if (dateEl) dateEl.textContent = data.releaseDate || '—';
    } else {
      if (dispEl) dispEl.textContent = '—';
      if (dateEl) dateEl.textContent = '—';
    }
  } catch (err) {
    const dispEl = document.getElementById(`disp-ver-${versionId}`);
    const dateEl = document.getElementById(`date-ver-${versionId}`);
    if (dispEl) dispEl.textContent = '—';
    if (dateEl) dateEl.textContent = '—';
  }
}

function platformOSLabel(platform) {
  switch (String(platform || '').toLowerCase()) {
    case 'ipad':
    case 'ipados':
      return 'iPadOS';
    case 'appletv':
    case 'apple-tv':
    case 'tvos':
      return 'tvOS';
    case 'watch':
    case 'watchos':
    case 'applewatch':
    case 'apple-watch':
      return 'watchOS';
    case 'vision':
    case 'visionos':
    case 'visionpro':
    case 'xros':
    case 'realitydevice':
      return 'visionOS';
    case 'mac':
    case 'macos':
    case 'osx':
      return 'macOS';
    default:
      return 'iOS';
  }
}

// Builds the inner HTML of a "Display Version" table cell: the app version and,
// when known, a small OS badge showing the minimum supported OS version from
// the selected build's Info.plist / package metadata.
function renderDisplayVersionCell(displayVersion, minimumOSVersion, platform = 'iphone') {
  const version = batchEscapeHtml(displayVersion || '—');
  const minOS = String(minimumOSVersion || '').trim();
  if (!minOS) return version;
  const osLabel = platformOSLabel(platform);
  const title = batchText('min_ios_badge_title').replace(/\biOS\b/g, osLabel);
  return `${version} <span class="badge badge-ios" title="${batchEscapeHtml(title)}">${batchEscapeHtml(osLabel)} ${batchEscapeHtml(minOS)}</span>`;
}

async function handleFetchVersions(e) {
  e.preventDefault();
  const rawInput = document.getElementById('versions-input').value.trim();
  if (!rawInput) return;

  const parsed = parseAppStoreUrl(rawInput);
  const isNumeric = /^\d+$/.test(parsed);

  const matchedPreset = state.lastVersionsInput && (rawInput === state.lastVersionsInput || parsed === state.lastVersionsInput);
  const presetName = matchedPreset ? (state.lastVersionsName || '') : '';
  const presetAppId = matchedPreset ? (Number(state.lastVersionsAppId) || 0) : 0;
  if (!matchedPreset) {
    state.lastVersionsName = '';
    state.lastVersionsAppId = 0;
    state.lastVersionsInput = '';
  }

  const bundleId = isNumeric ? '' : parsed;
  const appId = isNumeric ? parsed : (presetAppId ? String(presetAppId) : '');
  const platform = document.getElementById('versions-platform')?.value || 'iphone';

  const loading = document.getElementById('versions-loading');
  const container = document.getElementById('versions-container');
  const tableBody = document.getElementById('versions-table-body');
  const titleEl = document.getElementById('versions-app-title');
  const badgeEl = document.getElementById('versions-count-badge');
  const bundleEl = document.getElementById('versions-app-bundle');
  const accountId = state.activeAccountId;
  const requestId = ++state.versionsRequestId;

  loading.style.display = 'block';
  container.style.display = 'none';

  try {
    const params = new URLSearchParams({ bundleId, appId, platform, ...activeAccountField(accountId) });
    const res = await fetch(`/api/versions?${params}`);
    const data = await res.json();
    if (requestId !== state.versionsRequestId || accountId !== state.activeAccountId) return;
    loading.style.display = 'none';

    if (!data.success) {
      showToast(data.message || t('versions_fetch_failed'), 'error');
      return;
    }

    const versions = data.externalVersionIdentifiers || [];
    const appName = data.name || presetName || '';
    const resolvedAppId = Number(data.appID || appId) || 0;
    if (resolvedAppId > 0) {
      state.lastVersionsAppId = resolvedAppId;
      state.lastVersionsName = appName;
      state.lastVersionsInput = parsed;
    }
    titleEl.textContent = appName || data.bundleID || parsed;
    bundleEl.textContent = `Bundle ID: ${data.bundleID || parsed}`;
    badgeEl.textContent = t('versions_count_label', { count: versions.length });

    // Show versions in reverse order (newest first), one page at a time.
    state.versionsPage = {
      ids: [...versions].reverse(),
      page: 1,
      ctx: {
        bundleId: data.bundleID || bundleId,
        appId: resolvedAppId,
        appName: appName || data.bundleID || parsed,
        platform,
        accountId
      }
    };

    container.style.display = 'block';
    renderVersionsPage();
  } catch (err) {
    if (requestId !== state.versionsRequestId || accountId !== state.activeAccountId) return;
    loading.style.display = 'none';
    showToast(t('server_connection_error'), 'error');
  }
}

// ==========================================
// Version list paging (shared by the Version History tab and the batch tab)
// ==========================================

// Number of builds shown per page. Apps like Chrome or Instagram have several
// hundred builds; rendering all of them at once (and fetching metadata for
// each) made the page sluggish and hammered Apple with requests.
const VERSIONS_PAGE_SIZE_KEY = 'ipatool_versions_page_size';
const VERSIONS_PAGE_SIZES = [25, 50, 100, 0]; // 0 = all

function versionsPageSize() {
  const stored = parseInt(localStorage.getItem(VERSIONS_PAGE_SIZE_KEY), 10);
  if (VERSIONS_PAGE_SIZES.includes(stored)) return stored;
  return 50;
}

function setVersionsPageSize(size) {
  localStorage.setItem(VERSIONS_PAGE_SIZE_KEY, String(size));
}

// Splits `ids` into the slice for `page` and returns paging info.
function versionsSlice(ids, page) {
  const size = versionsPageSize();
  const total = ids.length;
  const pages = size > 0 ? Math.max(1, Math.ceil(total / size)) : 1;
  const current = Math.min(Math.max(1, page), pages);
  const from = size > 0 ? (current - 1) * size : 0;
  const to = size > 0 ? Math.min(total, from + size) : total;
  return { size, total, pages, page: current, from, to, ids: ids.slice(from, to) };
}

// Builds the pager toolbar (first/prev/next/last, page-size select). `onPage`
// is invoked with the new page number; `onSize` after the page size changed.
function buildVersionsPager(info, onPage, onSize) {
  const pager = document.createElement('div');
  pager.className = 'versions-pager';

  const summary = document.createElement('span');
  summary.className = 'versions-pager-summary text-secondary';
  summary.textContent = info.total === 0
    ? ''
    : `${batchText('pager_range', { from: info.from + 1, to: info.to, total: info.total })} · ${batchText('pager_page_of', { page: info.page, pages: info.pages })}`;
  pager.appendChild(summary);

  const nav = document.createElement('div');
  nav.className = 'versions-pager-nav';

  const mkBtn = (label, target, disabled) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'btn btn-outline btn-sm';
    b.textContent = label;
    b.disabled = disabled;
    b.addEventListener('click', () => onPage(target));
    return b;
  };

  if (info.pages > 1) {
    nav.appendChild(mkBtn(batchText('pager_first'), 1, info.page === 1));
    nav.appendChild(mkBtn(batchText('pager_prev'), info.page - 1, info.page === 1));
    nav.appendChild(mkBtn(batchText('pager_next'), info.page + 1, info.page === info.pages));
    nav.appendChild(mkBtn(batchText('pager_last'), info.pages, info.page === info.pages));
  }

  const sizeLabel = document.createElement('label');
  sizeLabel.className = 'versions-pager-size text-secondary';
  sizeLabel.textContent = batchText('pager_per_page') + ' ';
  const select = document.createElement('select');
  select.className = 'select-control select-sm';
  VERSIONS_PAGE_SIZES.forEach(size => {
    const opt = document.createElement('option');
    opt.value = String(size);
    opt.textContent = size === 0 ? batchText('pager_all') : String(size);
    opt.selected = size === info.size;
    select.appendChild(opt);
  });
  select.addEventListener('change', () => {
    setVersionsPageSize(parseInt(select.value, 10));
    onSize();
  });
  sizeLabel.appendChild(select);
  nav.appendChild(sizeLabel);

  pager.appendChild(nav);
  return pager;
}

// Fetches display version / release date / minimum OS for the given builds.
// The visible page is sent to the server in chunks (POST /api/version-metadata/batch)
// and the server fans the Apple calls of each chunk out in parallel. Doing it
// client-side with one fetch per build never got past the browser's
// ~6-connections-per-host cap, while Apple answers each metadata request in
// ~25 s regardless of parallelism — so one chunk finishes in roughly the time
// of a single request. 50 per chunk triggered HTTP 502 for about a third of
// the uncached builds, hence 10 (a 50-row page = 5 sequential chunks). Must
// not exceed versionMetadataBatchLimit in cmd/gui.go.
// `fill(vId, data|null)` writes one result into the table; `isStale()` lets
// the caller abort when the user already moved to another page.
const METADATA_BATCH_SIZE = 5;
const METADATA_CONCURRENCY = 2;

async function fillVersionMetadata(ids, params, fill, isStale) {
  const chunks = [];
  for (let i = 0; i < ids.length; i += METADATA_BATCH_SIZE) {
    chunks.push(ids.slice(i, i + METADATA_BATCH_SIZE));
  }

  let nextIdx = 0;
  const worker = async () => {
    while (nextIdx < chunks.length) {
      if (isStale && isStale()) return;
      const chunk = chunks[nextIdx++];
      let results = {};
      try {
        const res = await fetch('/api/version-metadata/batch', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ...params, ...activeAccountField(params.accountId || state.activeAccountId), versionIds: chunk }),
        });
        const data = await res.json();
        results = (data && data.results) || {};
      } catch (err) {
        results = {};
      }
      if (isStale && isStale()) return;
      chunk.forEach(vId => {
        const item = results[vId];
        fill(vId, item && item.success ? item : null);
      });
    }
  };

  const workers = [];
  const workerCount = Math.min(METADATA_CONCURRENCY, chunks.length);
  for (let w = 0; w < workerCount; w++) {
    workers.push(worker());
  }
  await Promise.all(workers);
}

// Renders the current page of the Version History tab.
function renderVersionsPage() {
  const ps = state.versionsPage;
  const tableBody = document.getElementById('versions-table-body');
  const pagerTop = document.getElementById('versions-pager-top');
  const pagerBottom = document.getElementById('versions-pager-bottom');
  if (!ps || !tableBody) return;

  const info = versionsSlice(ps.ids, ps.page);
  ps.page = info.page;
  const token = (ps.renderToken = (ps.renderToken || 0) + 1);
  const { bundleId, appId, appName, platform = 'iphone' } = ps.ctx;
  const appNameEsc = (appName || '').replace(/'/g, "\\'");

  tableBody.innerHTML = '';
  info.ids.forEach((vId, i) => {
    const globalIdx = info.from + i;
    const row = document.createElement('tr');
    row.innerHTML = `
      <td><code>${vId}</code> ${globalIdx === 0 ? `<span class="badge badge-success">${batchText('batch_latest_badge')}</span>` : ''}</td>
      <td id="disp-ver-${vId}">…</td>
      <td id="date-ver-${vId}">…</td>
      <td>
        <button class="btn btn-primary btn-sm" onclick="startAppDownload('${bundleId}', ${appId}, '${platform}', '${appNameEsc || bundleId}', '', '${vId}')">
          ⬇️ ${batchText('batch_download_single')}
        </button>
      </td>
    `;
    tableBody.appendChild(row);
  });

  const goPage = page => { ps.page = page; renderVersionsPage(); scrollVersionsTableIntoView(); };
  const onSize = () => { ps.page = 1; renderVersionsPage(); };
  [pagerTop, pagerBottom].forEach(el => {
    if (!el) return;
    el.innerHTML = '';
    el.appendChild(buildVersionsPager(info, goPage, onSize));
  });

  fillVersionMetadata(
    info.ids,
    { bundleId: bundleId || '', appId: Number(appId) || 0, platform, accountId: ps.ctx.accountId || state.activeAccountId },
    (vId, data) => {
      const dispEl = document.getElementById(`disp-ver-${vId}`);
      const dateEl = document.getElementById(`date-ver-${vId}`);
      if (dispEl) dispEl.innerHTML = data ? renderDisplayVersionCell(data.displayVersion, data.minimumOSVersion, platform) : '—';
      if (dateEl) dateEl.textContent = data ? (data.releaseDate || '—') : '—';
    },
    () => ps.renderToken !== token || ps.ctx.accountId !== state.activeAccountId
  );
}

function scrollVersionsTableIntoView() {
  const el = document.getElementById('versions-pager-top');
  if (el && typeof el.scrollIntoView === 'function') el.scrollIntoView({ block: 'start', behavior: 'smooth' });
}

// ==========================================
// Purchase History (owned apps)
// ==========================================

// Called whenever the authenticated account may have changed (startup status
// startup check, login or logout). Loads the purchase list once per
// account; explicit refreshes go through refreshPurchases(true).
function onAuthStateChanged() {
  const p = state.purchases;
  const dsid = state.isAuthenticated && state.account ? (state.account.dsid || state.account.email) : null;
  const accountKey = dsid ? `${state.activeAccountId}:${dsid}` : null;

  if (!accountKey) {
    p.requestId += 1;
    p.apps = [];
    p.loaded = false;
    p.loading = false;
    p.error = '';
    p.fetchedAt = null;
    p.fromCache = false;
    p.loadedFor = null;
    renderPurchases();
    return;
  }

  if (p.loadedFor !== accountKey) {
    p.requestId += 1;
    p.apps = [];
    p.loaded = false;
    p.loading = false;
    p.error = '';
    p.fetchedAt = null;
    p.fromCache = false;
    p.loadedFor = accountKey;
    renderPurchases();
    refreshPurchases(false);
  }
}

// Loads the purchase history. force=true bypasses the server-side cache and
// asks Apple again; force=false returns the cached copy when one exists.
async function refreshPurchases(force) {
  const p = state.purchases;
  if (!state.isAuthenticated) {
    renderPurchases();
    return;
  }
  if (p.loading) return;

  const accountId = state.activeAccountId;
  const requestId = ++p.requestId;
  const isCurrentRequest = () => requestId === p.requestId && accountId === state.activeAccountId;
  p.loading = true;
  p.error = '';
  renderPurchases();

  try {
    const query = withActiveAccountQuery(force ? 'refresh=1' : '');
    const res = await fetch(`/api/purchases${query ? `?${query}` : ''}`);
    const data = await res.json().catch(() => ({}));
    if (!isCurrentRequest()) return;

    if (!res.ok || !data.success) {
      p.error = data.message || `HTTP ${res.status}`;
      if (res.status === 401 && !force) {
        // Session is unusable; do not spam toasts on the silent initial load.
        console.warn('purchase history:', p.error);
      } else {
        showToast(`${batchText('purchases_load_failed')}: ${p.error}`, 'error');
      }
      return;
    }

    // Current GUI servers return `items` with a Unix-seconds timestamp;
    // accept the older `apps`/ISO timestamp shape as well.
    const rawItems = Array.isArray(data.items) ? data.items : (Array.isArray(data.apps) ? data.apps : []);
    p.apps = rawItems.map(normalizePurchaseItem);
    p.loaded = true;
    p.fetchedAt = parsePurchaseDate(data.fetchedAt) || new Date();
    p.fromCache = !!data.cached;

    if (force) {
      showToast(batchText('purchases_loaded_toast', { count: p.apps.length }), 'success');
    }
  } catch (err) {
    if (!isCurrentRequest()) return;
    p.error = err.message || String(err);
    if (force) showToast(batchText('purchases_load_failed'), 'error');
  } finally {
    if (isCurrentRequest()) {
      p.loading = false;
      renderPurchases();
    }
  }
}

function normalizePurchaseItem(item) {
  if (!item || typeof item !== 'object') return {};
  return {
    ...item,
    appId: item.appId ?? item.trackId ?? item.id ?? 0,
    bundleId: item.bundleId ?? item.bundleID ?? item.bundleIdentifier ?? '',
    name: item.name ?? item.trackName ?? '',
    version: item.version ?? item.displayVersion ?? '',
    tvosVersion: item.tvosVersion ?? '',
    purchaseDate: item.purchaseDate ?? item.date ?? '',
    hiddenFromStorefront: !!(item.hiddenFromStorefront || item.delisted)
  };
}

// Go sends fetchedAt as Unix seconds and purchaseDate as `YYYY-MM-DD HH:mm:ss`;
// normalize both, while continuing to accept ISO strings from older/demo APIs.
function parsePurchaseDate(value) {
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  if (value === null || value === undefined || value === '') return null;

  if (typeof value === 'number' || (typeof value === 'string' && /^\d+(?:\.\d+)?$/.test(value.trim()))) {
    const numeric = Number(value);
    if (!Number.isFinite(numeric)) return null;
    const milliseconds = Math.abs(numeric) < 1e12 ? numeric * 1000 : numeric;
    const date = new Date(milliseconds);
    return Number.isNaN(date.getTime()) ? null : date;
  }

  let text = String(value).trim();
  if (!text) return null;
  if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(text)) {
    text = text.replace(' ', 'T');
  }
  const date = new Date(text);
  return Number.isNaN(date.getTime()) ? null : date;
}

function formatPurchaseDate(value) {
  const d = parsePurchaseDate(value);
  if (!d) return '—';
  return d.toLocaleString(getLangMeta().intlLocale || 'en-US', {
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit'
  });
}

function purchaseAppOSLabels(a) {
  const validPlatforms = Array.isArray(a?.platforms)
    ? a.platforms.filter(pl => pl && String(pl).toLowerCase() !== 'unknown')
    : [];
  return [...new Set((validPlatforms.length ? validPlatforms : ['iphone']).map(pl => platformOSLabel(pl)))];
}

function filteredPurchases() {
  const p = state.purchases;
  const q = (document.getElementById('purchases-filter')?.value || '').trim().toLowerCase();
  const osFilter = document.getElementById('purchases-os-filter')?.value || 'all';
  const onlyHidden = !!document.getElementById('purchases-only-hidden')?.checked;
  return p.apps.filter(a => {
    if (onlyHidden && !a.hiddenFromStorefront) return false;
    if (osFilter && osFilter !== 'all' && !purchaseAppOSLabels(a).includes(osFilter)) return false;
    if (!q) return true;
    return (
      (a.name || '').toLowerCase().includes(q) ||
      (a.bundleId || '').toLowerCase().includes(q) ||
      String(a.appId || '').includes(q)
    );
  });
}

function renderPurchases() {
  const p = state.purchases;
  const els = {
    needAuth: document.getElementById('purchases-need-auth'),
    loading: document.getElementById('purchases-loading'),
    error: document.getElementById('purchases-error'),
    errorText: document.getElementById('purchases-error-text'),
    empty: document.getElementById('purchases-empty'),
    container: document.getElementById('purchases-container'),
    body: document.getElementById('purchases-table-body'),
    countBadge: document.getElementById('purchases-count-badge'),
    navBadge: document.getElementById('purchases-badge'),
    updated: document.getElementById('purchases-updated'),
    refreshBtn: document.getElementById('purchases-refresh-btn')
  };
  if (!els.container) return; // tab markup not present

  const show = (el, on) => { if (el) el.style.display = on ? '' : 'none'; };

  // Nav badge with total owned count.
  if (els.navBadge) {
    if (p.loaded && p.apps.length > 0) {
      els.navBadge.textContent = p.apps.length;
      els.navBadge.style.display = '';
    } else {
      els.navBadge.style.display = 'none';
    }
  }

  if (els.refreshBtn) {
    els.refreshBtn.classList.toggle('is-loading', p.loading);
    els.refreshBtn.disabled = !state.isAuthenticated;
  }

  if (els.updated) {
    if (p.fetchedAt) {
      let txt = batchText('purchases_updated_at', { time: formatPurchaseDate(p.fetchedAt.toISOString()) });
      if (p.fromCache) txt += ` (${batchText('purchases_from_cache')})`;
      els.updated.textContent = txt;
      const sevenDaysMs = 7 * 24 * 60 * 60 * 1000;
      const isStale = (Date.now() - p.fetchedAt.getTime()) > sevenDaysMs;
      els.updated.classList.toggle('is-stale', isStale);
      els.updated.title = isStale ? t('purchases_cache_stale_tip') : '';
    } else {
      els.updated.textContent = '';
      els.updated.classList.remove('is-stale');
      els.updated.title = '';
    }
  }

  show(els.needAuth, false);
  show(els.loading, false);
  show(els.error, false);
  show(els.empty, false);
  show(els.container, false);

  if (!state.isAuthenticated) {
    show(els.needAuth, true);
    if (els.countBadge) els.countBadge.textContent = '0';
    return;
  }

  if (p.loading && !p.loaded) {
    show(els.loading, true);
    return;
  }

  if (p.error && !p.loaded) {
    if (els.errorText) els.errorText.textContent = p.error;
    show(els.error, true);
    return;
  }

  if (p.loaded && p.apps.length === 0) {
    show(els.empty, true);
    if (els.countBadge) els.countBadge.textContent = '0';
    return;
  }

  const list = filteredPurchases();
  const osFilter = document.getElementById('purchases-os-filter')?.value || 'all';
  const hiddenTotal = p.apps.filter(a => {
    if (!a.hiddenFromStorefront) return false;
    if (osFilter && osFilter !== 'all' && !purchaseAppOSLabels(a).includes(osFilter)) return false;
    return true;
  }).length;
  const hiddenCountEl = document.getElementById('purchases-hidden-count');
  if (hiddenCountEl) {
    hiddenCountEl.textContent = String(hiddenTotal);
  }
  const hiddenWrapEl = document.getElementById('purchases-hidden-toggle-wrap');
  if (hiddenWrapEl) {
    hiddenWrapEl.title = t('purchases_hidden_toggle_tip');
  }
  if (els.countBadge) {
    els.countBadge.textContent = list.length === p.apps.length
      ? `${p.apps.length}`
      : `${list.length} / ${p.apps.length}`;
  }

  show(els.container, true);
  if (!els.body) return;

  if (list.length === 0) {
    els.body.innerHTML = `<tr><td colspan="5" class="text-secondary" style="text-align:center;padding:24px">${batchEscapeHtml(batchText('purchases_no_match'))}</td></tr>`;
    return;
  }

  const dlLabel = batchEscapeHtml(batchText('purchases_download'));
  const verLabel = batchEscapeHtml(batchText('purchases_versions'));
  const unknown = batchText('purchases_unknown_app');
  const hiddenTip = batchEscapeHtml(t('purchases_hidden_app_tip'));

  const rows = list.map(a => {
    const name = a.name || unknown;
    const nameEsc = batchEscapeHtml(name);
    const bundleEsc = batchEscapeHtml(a.bundleId || '');
    const nameJs = name.replace(/\\/g, '\\\\').replace(/'/g, "\\'");
    const bundleJs = (a.bundleId || '').replace(/\\/g, '\\\\').replace(/'/g, "\\'");
    const appId = Number(a.appId) || 0;
    const validPlatforms = Array.isArray(a.platforms)
      ? a.platforms.filter(pl => pl && String(pl).toLowerCase() !== 'unknown')
      : [];
    const matchedPlatform = (osFilter && osFilter !== 'all')
      ? validPlatforms.find(pl => platformOSLabel(pl) === osFilter)
      : '';
    const itemPlatform = matchedPlatform || validPlatforms[0] || 'iphone';
    const osLabels = purchaseAppOSLabels(a);
    const displayVer = (osFilter === 'tvOS' || (osLabels.length === 1 && osLabels[0] === 'tvOS'))
      ? (a.tvosVersion || a.version)
      : (a.version || a.tvosVersion);
    const osBadgesCell = osLabels
      .map(lbl => {
        if (lbl === 'tvOS' && osFilter !== 'tvOS' && a.tvosVersion && a.version && a.tvosVersion !== a.version) {
          return ` <span class="badge badge-ios">${batchEscapeHtml(`tvOS ${a.tvosVersion}`)}</span>`;
        }
        return ` <span class="badge badge-ios">${batchEscapeHtml(lbl)}</span>`;
      })
      .join('');
    const versionCell = displayVer ? ` <span class="badge badge-version">${batchEscapeHtml(displayVer)}</span>` : '';
    const hiddenCell = a.hiddenFromStorefront ? `<span class="badge-hidden-storefront" title="${hiddenTip}">!</span>` : '';
    return `
      <tr>
        <td>${nameEsc}${hiddenCell}${versionCell}${osBadgesCell}</td>
        <td><code>${bundleEsc || '—'}</code></td>
        <td><code>${appId || '—'}</code></td>
        <td>${formatPurchaseDate(a.purchaseDate)}</td>
        <td>
          <div class="purchases-row-actions">
            <button class="btn btn-primary btn-sm" onclick="startAppDownload('${bundleJs}', ${appId}, '${itemPlatform}', '${nameJs}', '')">⬇️ ${dlLabel}</button>
            <button class="btn btn-outline btn-sm" onclick="viewAppVersions('${bundleJs}', ${appId}, '${nameJs}', '${itemPlatform}')">🕒 ${verLabel}</button>
          </div>
        </td>
      </tr>`;
  });

  els.body.innerHTML = rows.join('');
}

// Saves the (filtered) purchase list in the same "Name: AppID" format the
// mass-download tab accepts, directly to the current working folder.
async function exportPurchasesList() {
  const list = filteredPurchases();
  if (!list.length) {
    showToast(batchText('purchases_nothing_to_export'), 'error');
    return;
  }

  const content = list
    .map(a => `${(a.name || a.bundleId || a.appId)}: ${a.appId}`)
    .join('\n') + '\n';

  const who = state.account ? (state.account.email || 'apple').replace(/[^\w.@-]+/g, '_') : 'apple';
  const filename = `purchases-${who}.txt`;

  try {
    const res = await fetch('/api/save-list', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ filename, content })
    });
    const data = await res.json();
    if (data && data.success) {
      showToast(batchText('purchases_saved_toast', { path: data.path || filename }), 'success');
      return;
    }
    showToast((data && data.message) || batchText('purchases_save_failed'), 'error');
  } catch (err) {
    showToast(batchText('purchases_save_failed'), 'error');
  }
}

// ==========================================
// Downloads & History Manager
// ==========================================

function updateDownloadsBadge() {
  const badge = document.getElementById('downloads-badge');
  const count = state.activeDownloads.size;
  if (badge) {
    if (count > 0) {
      badge.textContent = count;
      badge.style.display = 'inline-block';
    } else {
      badge.style.display = 'none';
    }
  }
}

// Renders the "Активные загрузки" section on the Downloads tab from the
// client-side job map. Terminal jobs are removed from the map by their own
// pollers, so this list only shows jobs that are still running.
function renderActiveDownloadsTab() {
  const listEl = document.getElementById('active-downloads-list');
  const noEl = document.getElementById('no-active-downloads');
  if (!listEl) return;

  const jobs = Array.from(state.activeDownloads.values())
    .sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0));
  const active = jobs.filter(j => j.status !== 'completed' && j.status !== 'error' && j.status !== 'cancelled');

  // If nothing is active, restore the built-in empty state placeholder.
  if (active.length === 0) {
    listEl.innerHTML = '';
    if (noEl) listEl.appendChild(noEl);
    return;
  }

  listEl.innerHTML = '';
  active.forEach(job => {
    const pct = Math.min(100, Math.max(0, job.progress || 0));
    const statusLabel = getDict()[`batch_download_status_${job.status}`] || job.status;
    const el = document.createElement('div');
    el.className = 'active-download-card';
    const accountLabel = job.accountEmail
      ? `<div class="active-dl-account">Apple ID: ${batchEscapeHtml(job.accountEmail)}</div>`
      : '';
    el.innerHTML = `
      <div class="active-dl-header">
        <div class="active-dl-title" title="${(job.appName || job.bundleId || job.id || '').replace(/"/g, '&quot;')}">
          ${(job.appName || job.bundleId || job.id || '').replace(/</g, '&lt;')}
        </div>
        <span class="badge ${job.status === 'error' ? 'badge-error' : 'badge-version'}">${statusLabel}</span>
      </div>
      ${accountLabel}
      <div class="dl-progress-bar-bg">
        <div class="dl-progress-bar-fill" style="width:${pct}%"></div>
      </div>
      <div class="dl-progress-stats">
        <span>${pct.toFixed(1)}%</span>
        <span>${job.totalBytes > 0 ? `${formatBytes(job.bytesRead)} / ${formatBytes(job.totalBytes)}` : (job.bytesRead ? formatBytes(job.bytesRead) : '')} ${job.speed || ''}</span>
      </div>
      ${job.status === 'error' ? `<div class="text-secondary" style="margin-top:6px">${(job.error || '').replace(/</g, '&lt;')}</div>` : ''}
    `;
    listEl.appendChild(el);
  });
}

// Fetches active jobs from the server so the Downloads tab is also correct
// after a page reload or for jobs started from other tabs (e.g. batch).
async function refreshActiveDownloads() {
  try {
    const res = await fetch('/api/downloads/active');
    const data = await res.json();
    if (!data.success) return;

    const live = new Map();
    (data.jobs || []).forEach(job => {
      if (job && job.id) live.set(job.id, job);
    });

    // Merge server state; keep locally-known jobs that are not yet reported
    // (e.g. just queued) and drop nothing while they are still active.
    live.forEach((job, id) => state.activeDownloads.set(id, job));
    const activeIds = new Set(live.keys());
    state.activeDownloads.forEach((job, id) => {
      // Once a job is terminal, its poller removes it; if the server no longer
      // lists it and it is not terminal here, drop the stale entry.
      const keepable = job.status === 'paused' || (job.status !== 'completed' && job.status !== 'error' && job.status !== 'cancelled');
      if (!activeIds.has(id) && !keepable) {
        state.activeDownloads.delete(id);
      }
    });

    updateDownloadsBadge();
    renderActiveDownloadsTab();

    // Stop background /api/downloads/active polling once no server-side jobs
    // remain or when trackDownloadProgress is already polling the single job.
    if (live.size === 0 || (state.isDownloading && live.size <= 1)) {
      stopActiveDownloadsPolling();
    }
  } catch (err) {
    console.error('Active downloads refresh error:', err);
  }
}

let activeDownloadsTimer = null;

function startActiveDownloadsPolling() {
  if (activeDownloadsTimer) return;
  if (state.isDownloading && state.activeDownloads.size <= 1) {
    renderActiveDownloadsTab();
    return;
  }
  refreshActiveDownloads();
  activeDownloadsTimer = setInterval(refreshActiveDownloads, 3000);
}

function stopActiveDownloadsPolling() {
  if (activeDownloadsTimer) {
    clearInterval(activeDownloadsTimer);
    activeDownloadsTimer = null;
  }
}

function addToHistory(item) {
  // Check for duplicates by outputPath (if provided) within last 10 seconds
  const now = Date.now();
  const isDuplicate = state.downloadHistory.some(existing => {
    // Match by outputPath if both have it
    if (item.outputPath && existing.outputPath && item.outputPath === existing.outputPath) {
      // Check if existing entry is recent (within 10 seconds)
      if (existing._timestamp) {
        const age = now - existing._timestamp;
        if (age < 10000) return true;
      }
    }
    return false;
  });
  
  if (isDuplicate) {
    return; // Skip duplicate
  }
  
  // Add timestamp for duplicate detection
  item._timestamp = now;
  
  state.downloadHistory.unshift(item);
  if (state.downloadHistory.length > 50) {
    state.downloadHistory = state.downloadHistory.slice(0, 50);
  }
  localStorage.setItem('ipatool_download_history', JSON.stringify(state.downloadHistory));
  renderDownloadsTab();
}

function renderDownloadsTab() {
  const historyList = document.getElementById('downloads-history-list');
  const noHistory = document.getElementById('no-history-downloads');
  if (!historyList) return;

  if (state.downloadHistory.length === 0) {
    historyList.innerHTML = '';
    if (noHistory) historyList.appendChild(noHistory);
    return;
  }

  historyList.innerHTML = '';
  state.downloadHistory.forEach((item, idx) => {
    const el = document.createElement('div');
    el.className = 'history-item';
    const fileName = item.outputPath ? item.outputPath.split(/[\\/]/).pop() : `${item.bundleId}.ipa`;

    el.innerHTML = `
      <div class="history-info">
        <div class="history-file-icon">📦</div>
        <div>
          <div class="history-filename">${item.appName || fileName}</div>
          <div class="history-meta">${fileName} • ${formatBytes(item.bytes)} • ${item.date || ''}</div>
        </div>
      </div>
      <div class="app-actions">
        <button class="btn btn-outline btn-sm" onclick="openOutputFolder('${item.outputPath ? item.outputPath.replace(/\\/g, '\\\\') : ''}')">
          📂 ${t('in_explorer_btn')}
        </button>
        <button class="btn btn-outline btn-sm" onclick="copyToClipboard('${item.outputPath ? item.outputPath.replace(/\\/g, '\\\\') : ''}')">
          📋 ${t('copy_path_btn')}
        </button>
        <button class="icon-btn-inline" onclick="removeFromHistory(${idx})" title="${t('remove_from_list_title')}">
          🗑️
        </button>
      </div>
    `;
    historyList.appendChild(el);
  });
}

function removeFromHistory(idx) {
  state.downloadHistory.splice(idx, 1);
  localStorage.setItem('ipatool_download_history', JSON.stringify(state.downloadHistory));
  renderDownloadsTab();
}

function refreshDownloadsHistory() {
  renderDownloadsTab();
  showToast(t('history_refreshed'), 'info');
}

async function openOutputFolder(path = '') {
  try {
    const res = await fetch('/api/open-folder', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || t('open_folder_failed'), 'error');
    }
  } catch (err) {
    showToast(t('open_folder_error'), 'error');
  }
}

// ==========================================
// Download queue (pause / resume / reorder)
// ==========================================
// The server owns the queue: it runs one download at a time by default and
// keeps a paused transfer's bytes in "<file>.tmp", so resuming continues from
// where it stopped. This section only mirrors /api/queue and sends controls.

const queueState = {
  items: [],
  concurrency: 1,
  timer: null,
  loading: false
};

// Statuses that mean the queue is actively working on the job.
const QUEUE_RUNNING_STATUSES = ['downloading', 'purchasing', 'patching'];
// Statuses that mean nothing more will happen for the job.
const QUEUE_TERMINAL_STATUSES = ['completed', 'error', 'cancelled'];

function queueStatusLabel(status) {
  const label = getDict()[`batch_download_status_${status}`];
  return label || status || '';
}

function queueStatusRank(status) {
  return QUEUE_RUNNING_STATUSES.indexOf(status) >= 0 ? 0 : 1;
}

async function refreshQueue() {
  if (queueState.loading) return;
  queueState.loading = true;
  try {
    const res = await fetch('/api/queue');
    const data = await res.json();
    if (!data.success) return;
    queueState.items = Array.isArray(data.items) ? data.items : [];
    queueState.concurrency = data.concurrency || 1;
    renderQueue();
  } catch (err) {
    console.error('Queue refresh error:', err);
  } finally {
    queueState.loading = false;
  }
}

function renderQueue() {
  const listEl = document.getElementById('queue-list');
  const emptyEl = document.getElementById('queue-empty');
  if (!listEl) return;

  const items = queueState.items
    .filter(item => item && item.jobId && QUEUE_TERMINAL_STATUSES.indexOf(item.status) < 0)
    .sort((a, b) => {
      const rank = queueStatusRank(a.status) - queueStatusRank(b.status);
      if (rank !== 0) return rank;
      const position = (a.position || 0) - (b.position || 0);
      if (position !== 0 && a.position && b.position) return position;
      return (a.createdAt || 0) - (b.createdAt || 0);
    });

  if (emptyEl) emptyEl.style.display = items.length === 0 ? 'block' : 'none';

  listEl.innerHTML = '';
  items.forEach(item => listEl.appendChild(buildQueueRow(item)));
}

function buildQueueRow(item) {
  const paused = item.paused || item.status === 'paused';
  const pct = Math.min(100, Math.max(0, item.progress || 0));
  const name = item.appName || item.bundleId || item.jobId;
  const waiting = !QUEUE_RUNNING_STATUSES.includes(item.status);
  const badgeClass = item.status === 'error' ? 'badge-error' : (paused ? 'badge-warning' : 'badge-version');

  const row = document.createElement('div');
  row.className = `queue-row${paused ? ' queue-row-paused' : ''}`;
  row.setAttribute('data-job-id', item.jobId);

  const bytes = item.totalBytes > 0
    ? `${formatBytes(item.bytesRead)} / ${formatBytes(item.totalBytes)}`
    : (item.bytesRead ? formatBytes(item.bytesRead) : '');
  const position = item.position > 0
    ? `<span class="queue-position" title="${batchEscapeHtml(batchText('queue_position'))}">${item.position}</span>`
    : '<span class="queue-position queue-position-active">▶</span>';
  const groupBadge = item.group
    ? `<span class="badge badge-outline">${batchEscapeHtml(batchText('queue_group_batch'))}</span>`
    : '';
  const warning = item.warning
    ? `<div class="queue-warning">${batchEscapeHtml(localizeJobWarning(item.warning))}</div>`
    : '';
  const error = item.error
    ? `<div class="queue-error">${batchEscapeHtml(item.error)}</div>`
    : '';

  const actionButtons = [];
  if (waiting) {
    actionButtons.push(`<button type="button" class="btn btn-outline btn-xs" data-queue-action="move" data-delta="-1" data-job-id="${batchEscapeHtml(item.jobId)}" title="${batchEscapeHtml(batchText('queue_btn_up'))}">↑</button>`);
    actionButtons.push(`<button type="button" class="btn btn-outline btn-xs" data-queue-action="move" data-delta="1" data-job-id="${batchEscapeHtml(item.jobId)}" title="${batchEscapeHtml(batchText('queue_btn_down'))}">↓</button>`);
  }
  if (paused) {
    actionButtons.push(`<button type="button" class="btn btn-outline btn-xs" data-queue-action="resume" data-job-id="${batchEscapeHtml(item.jobId)}">▶ ${batchEscapeHtml(batchText('queue_btn_resume'))}</button>`);
  } else {
    actionButtons.push(`<button type="button" class="btn btn-outline btn-xs" data-queue-action="pause" data-job-id="${batchEscapeHtml(item.jobId)}">⏸ ${batchEscapeHtml(batchText('queue_btn_pause'))}</button>`);
  }
  actionButtons.push(`<button type="button" class="btn btn-outline btn-xs btn-danger-outline" data-queue-action="cancel" data-job-id="${batchEscapeHtml(item.jobId)}">✕ ${batchEscapeHtml(batchText('queue_btn_cancel'))}</button>`);

  row.innerHTML = `
    ${position}
    <div class="queue-main">
      <div class="queue-title-row">
        <span class="queue-title" title="${batchEscapeHtml(name)}">${batchEscapeHtml(name)}</span>
        <span class="badge ${badgeClass}">${batchEscapeHtml(queueStatusLabel(item.status))}</span>
        ${groupBadge}
      </div>
      <div class="dl-progress-bar-bg">
        <div class="dl-progress-bar-fill" style="width:${pct}%"></div>
      </div>
      <div class="dl-progress-stats">
        <span>${pct.toFixed(1)}%</span>
        <span>${batchEscapeHtml(bytes)} ${batchEscapeHtml(item.speed || '')}</span>
      </div>
      ${warning}
      ${error}
    </div>
    <div class="queue-actions">${actionButtons.join('')}</div>
  `;

  return row;
}

// One delegated listener for every queue button: rows are re-rendered on each
// poll, so per-button handlers would be replaced all the time.
function handleQueueListClick(event) {
  const button = event.target.closest('[data-queue-action]');
  if (!button) return;
  const jobId = button.getAttribute('data-job-id');
  const action = button.getAttribute('data-queue-action');
  if (!jobId || !action) return;
  if (action === 'move') {
    moveQueueItem(jobId, Number(button.getAttribute('data-delta')) || 0);
    return;
  }
  queueAction(action, jobId);
}

async function queueAction(action, jobId) {
  try {
    const res = await fetch(`/api/queue/${action}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('queue_action_failed'), 'error');
    } else if (action === 'pause') {
      showToast(batchText('queue_paused_toast'), 'info');
    } else if (action === 'resume') {
      showToast(batchText('queue_resumed_toast'), 'info');
    } else if (action === 'cancel') {
      showToast(batchText('queue_cancelled_toast'), 'info');
    }
  } catch (err) {
    showToast(batchText('queue_action_failed'), 'error');
  }
  refreshQueue();
}

async function moveQueueItem(jobId, delta) {
  if (!delta) return;
  try {
    const res = await fetch('/api/queue/move', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId, delta })
    });
    const data = await res.json();
    if (!data.success) showToast(data.message || batchText('queue_action_failed'), 'error');
  } catch (err) {
    showToast(batchText('queue_action_failed'), 'error');
  }
  refreshQueue();
}

async function setAllQueuePaused(paused) {
  try {
    const res = await fetch(paused ? '/api/queue/pause-all' : '/api/queue/resume-all', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({})
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('queue_action_failed'), 'error');
    } else {
      const count = data.count || 0;
      showToast(batchText(paused ? 'queue_all_paused_toast' : 'queue_all_resumed_toast', { count }), 'info');
    }
  } catch (err) {
    showToast(batchText('queue_action_failed'), 'error');
  }
  refreshQueue();
}

function pauseAllDownloads() {
  return setAllQueuePaused(true);
}

function resumeAllDownloads() {
  return setAllQueuePaused(false);
}

function startQueuePolling() {
  if (queueState.timer) return;
  refreshQueue();
  queueState.timer = setInterval(refreshQueue, 2500);
}

function stopQueuePolling() {
  if (queueState.timer) {
    clearInterval(queueState.timer);
    queueState.timer = null;
  }
}

// ==========================================
// Local library of downloaded packages
// ==========================================
// /api/library lists the .ipa/.pkg files of the download folder, so a package
// that was just downloaded can be installed again with one click instead of
// being uploaded through the browser.

const LIBRARY_SORTS = ['date', 'name', 'size', 'version'];

// Sorting by account made the list jump between unrelated packages; the account
// is a filter instead. Packages without a record use this sentinel value, so the
// filter can tell "no account" from "no filter".
const LIBRARY_NO_ACCOUNT = '__none__';

// OS families the filter offers, in the order the select shows them.
const LIBRARY_OS_FAMILIES = ['ios', 'tvos', 'macos', 'other'];

const libraryState = {
  items: [],
  directory: '',
  sort: LIBRARY_SORTS.indexOf(localStorage.getItem('ipatool_library_sort')) >= 0
    ? localStorage.getItem('ipatool_library_sort')
    : 'date',
  order: localStorage.getItem('ipatool_library_order') || 'desc',
  account: localStorage.getItem('ipatool_library_account') || '',
  os: localStorage.getItem('ipatool_library_os') || '',
  device: localStorage.getItem('ipatool_library_device') || '',
  selected: new Set(),
  loading: false,
  loaded: false
};

function formatLibraryDate(unixSeconds) {
  if (!unixSeconds) return '';
  try {
    return new Date(unixSeconds * 1000).toLocaleString(getLangMeta().intlLocale || undefined);
  } catch (err) {
    return new Date(unixSeconds * 1000).toISOString().slice(0, 16).replace('T', ' ');
  }
}

function libraryItemName(item) {
  return item.displayName || item.fileName || '';
}

function sortLibraryItems(items) {
  const factor = libraryState.order === 'asc' ? 1 : -1;
  const sorted = items.slice();
  sorted.sort((a, b) => {
    let result = 0;
    switch (libraryState.sort) {
      case 'name':
        result = libraryItemName(a).localeCompare(libraryItemName(b), undefined, { sensitivity: 'base' });
        break;
      case 'size':
        result = (a.sizeBytes || 0) - (b.sizeBytes || 0);
        break;
      case 'version':
        result = String(a.version || '').localeCompare(String(b.version || ''), undefined, { numeric: true });
        break;
      default:
        result = (a.modifiedAt || 0) - (b.modifiedAt || 0);
    }
    if (result === 0) result = String(a.fileName).localeCompare(String(b.fileName));
    return result * factor;
  });
  return sorted;
}

// The OS of a package is read from the platform the package reports (.pkg is
// macOS by definition), so one filter covers both the archive metadata and the
// file name fallback.
function libraryOSFamily(item) {
  const platform = String(item.platform || '').toLowerCase();
  if (platform.indexOf('mac') >= 0 || String(item.extension || '').toLowerCase() === '.pkg') return 'macos';
  if (platform.indexOf('tv') >= 0) return 'tvos';
  if (platform.indexOf('phone') >= 0 || platform.indexOf('pad') >= 0) return 'ios';
  if (platform === 'ios' || platform === 'ipados') return 'ios';
  return 'other';
}

function libraryOSLabel(family) {
  switch (family) {
    case 'ios': return 'iOS / iPadOS';
    case 'tvos': return 'tvOS';
    case 'macos': return 'macOS';
    default: return batchText('library_filter_os_other');
  }
}

// Both filters only hide rows: the folder stays intact, so clearing a filter
// brings the packages straight back.
function libraryMatchesFilters(item) {
  if (libraryState.account) {
    const account = String(item.account || '');
    if (libraryState.account === LIBRARY_NO_ACCOUNT ? account !== '' : account !== libraryState.account) return false;
  }
  if (libraryState.os && libraryOSFamily(item) !== libraryState.os) return false;
  return true;
}

async function refreshLibrary(reportErrors = false) {
  if (libraryState.loading) return;
  libraryState.loading = true;
  try {
    const params = new URLSearchParams({ sort: libraryState.sort, order: libraryState.order });
    const res = await fetch(`/api/library?${params.toString()}`);
    const data = await res.json();
    if (!data.success) {
      if (reportErrors) showToast(data.message || batchText('library_load_failed'), 'error');
      return;
    }
    libraryState.items = Array.isArray(data.items) ? data.items : [];
    libraryState.directory = data.directory || '';
    libraryState.loaded = true;
    renderLibrary();
  } catch (err) {
    if (reportErrors) showToast(batchText('library_load_failed'), 'error');
    console.error('Library refresh error:', err);
  } finally {
    libraryState.loading = false;
  }
}

// The library folder is remembered by the server (settings.json in the state
// directory), not in the browser: a download without an explicit path and the
// library list have to agree on the same folder, and that survives a restart.
const libraryFolderState = {
  loaded: false,
  busy: false
};

// applyLibraryFolder paints the folder the server reports.
function applyLibraryFolder(data) {
  const input = document.getElementById('library-folder-input');
  const stateEl = document.getElementById('library-folder-state');
  const resetBtn = document.getElementById('library-folder-reset');
  if (input && document.activeElement !== input) input.value = data.directory || '';
  if (stateEl) {
    stateEl.textContent = data.isDefault
      ? batchText('library_folder_state_default')
      : batchText('library_folder_state_custom');
  }
  if (resetBtn) resetBtn.disabled = !!data.isDefault;

  // The download tabs show the same folder read-only: the destination is a
  // library setting, not something each download types in.
  for (const id of ['direct-save-folder', 'batch-save-folder']) {
    const field = document.getElementById(id);
    if (field) field.value = data.directory || '';
  }
}

async function loadLibraryFolder(force = false) {
  if (libraryFolderState.loaded && !force) return;
  try {
    const res = await fetch('/api/library/directory');
    const data = await res.json();
    if (!data.success) return;
    libraryFolderState.loaded = true;
    applyLibraryFolder(data);
  } catch (err) {
    console.error('Library folder load error:', err);
  }
}

// saveLibraryFolder stores the folder and refreshes the list. An empty path
// means "back to the default folder".
async function saveLibraryFolder(path, options = {}) {
  if (libraryFolderState.busy) return false;
  const input = document.getElementById('library-folder-input');
  const value = typeof path === 'string' ? path.trim() : (input ? input.value.trim() : '');
  if (!value && !options.allowEmpty) {
    showToast(batchText('library_folder_empty'), 'error');
    return false;
  }

  libraryFolderState.busy = true;
  try {
    const res = await fetch('/api/library/directory', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path: value })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('library_folder_save_failed'), 'error');
      return false;
    }
    libraryFolderState.loaded = true;
    applyLibraryFolder(data);
    showToast(options.toast || batchText('library_folder_saved'), 'success');
    await refreshLibrary(true);
    return true;
  } catch (err) {
    console.error('Library folder save error:', err);
    showToast(batchText('library_folder_save_failed'), 'error');
    return false;
  } finally {
    libraryFolderState.busy = false;
  }
}

function resetLibraryFolder() {
  return saveLibraryFolder('', { allowEmpty: true, toast: batchText('library_folder_reset_done') });
}

// pickLibraryFolder opens the dialog of the host system. Cancelling it changes
// nothing, so an accidental click cannot move the library.
async function pickLibraryFolder() {
  if (libraryFolderState.busy) return;
  libraryFolderState.busy = true;
  let chosen = '';
  try {
    const res = await fetch('/api/library/directory/pick', { method: 'POST' });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('library_folder_pick_failed'), 'error');
      return;
    }
    chosen = data.path || '';
  } catch (err) {
    console.error('Library folder pick error:', err);
    showToast(batchText('library_folder_pick_failed'), 'error');
    return;
  } finally {
    libraryFolderState.busy = false;
  }
  if (!chosen) return;
  const input = document.getElementById('library-folder-input');
  if (input) input.value = chosen;
  await saveLibraryFolder(chosen);
}

// Install progress is written into the row the user clicked, so the nodes are
// kept in a map: the rows themselves are rebuilt on every refresh.
const libraryRowStateNodes = new Map();

// The same goes for the install log of each package: the row that shows it is
// rebuilt whenever the tab is opened again, so the last text and the log are
// remembered per file and re-applied after a re-render. A finished install
// therefore still says "installed" (with its log) when the user comes back.
const libraryRowLogNodes = new Map();
const libraryInstallResults = new Map(); // fileName -> { text, error, log }

function renderLibrary() {
  const listEl = document.getElementById('library-list');
  const emptyEl = document.getElementById('library-empty');
  const directoryEl = document.getElementById('library-directory');
  const summaryEl = document.getElementById('library-summary');
  const orderBtn = document.getElementById('library-order-btn');
  const sortSelect = document.getElementById('library-sort');
  if (!listEl) return;

  if (sortSelect && sortSelect.value !== libraryState.sort) sortSelect.value = libraryState.sort;
  if (orderBtn) orderBtn.textContent = libraryState.order === 'asc' ? '↑' : '↓';

  if (directoryEl) directoryEl.textContent = libraryState.directory || '';

  renderLibraryFilters();

  const total = libraryState.items.length;
  const items = libraryVisibleItems();
  const totalBytes = items.reduce((sum, item) => sum + (item.sizeBytes || 0), 0);

  if (summaryEl) {
    if (!items.length) {
      summaryEl.textContent = '';
    } else if (items.length === total) {
      summaryEl.textContent = `${batchText('library_count', { count: total })} · ${formatBytes(totalBytes)}`;
    } else {
      // A filter is on: say how much of the folder is on screen, and how big
      // that part is, so nobody mistakes it for the whole library.
      summaryEl.textContent = batchText('library_summary_filtered', {
        shown: items.length,
        total,
        size: formatBytes(totalBytes)
      });
    }
  }

  if (emptyEl) {
    const filtersActive = !!(libraryState.account || libraryState.os);
    emptyEl.style.display = items.length === 0 ? 'block' : 'none';
    const emptyText = document.getElementById('library-empty-text');
    if (emptyText) {
      const key = filtersActive && total > 0 ? 'library_empty_filtered' : 'library_empty';
      emptyText.setAttribute('data-i18n', key);
      emptyText.textContent = batchText(key);
    }
  }

  // A package that disappeared from the folder cannot stay selected; a filter
  // must not drop the selection of rows it merely hides.
  const available = new Set(libraryState.items.map(item => item.fileName));
  libraryState.selected.forEach(fileName => {
    if (!available.has(fileName)) libraryState.selected.delete(fileName);
  });
  // A package that left the folder takes its install log with it.
  Array.from(libraryInstallResults.keys()).forEach(fileName => {
    if (!available.has(fileName)) libraryInstallResults.delete(fileName);
  });

  listEl.innerHTML = '';
  libraryRowStateNodes.clear();
  libraryRowLogNodes.clear();
  items.forEach(item => listEl.appendChild(buildLibraryRow(item)));
  updateLibraryBadge();
  updateLibrarySelectionUI();
}

// The selects are rebuilt from the folder contents, so the account list follows
// what is actually on disk instead of a stored history of accounts.
function renderLibraryFilters() {
  const accountSelect = document.getElementById('library-account-filter');
  const osSelect = document.getElementById('library-os-filter');
  const items = libraryState.items;

  if (accountSelect) {
    const accounts = Array.from(new Set(items.map(item => String(item.account || '')).filter(Boolean)))
      .sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));
    const hasUnknown = items.some(item => !item.account);

    // A saved account whose only package was deleted must not hide everything.
    if (libraryState.account && libraryState.account !== LIBRARY_NO_ACCOUNT && accounts.indexOf(libraryState.account) < 0) {
      libraryState.account = '';
      localStorage.removeItem('ipatool_library_account');
    }
    if (libraryState.account === LIBRARY_NO_ACCOUNT && !hasUnknown) {
      libraryState.account = '';
      localStorage.removeItem('ipatool_library_account');
    }

    accountSelect.innerHTML = '';
    accountSelect.appendChild(libraryFilterOption(batchText('library_filter_account_all'), ''));
    accounts.forEach(account => accountSelect.appendChild(libraryFilterOption(account, account)));
    if (hasUnknown) {
      accountSelect.appendChild(libraryFilterOption(batchText('library_filter_account_none'), LIBRARY_NO_ACCOUNT));
    }
    accountSelect.value = libraryState.account;
  }

  if (osSelect) {
    const families = LIBRARY_OS_FAMILIES.filter(family => items.some(item => libraryOSFamily(item) === family));

    if (libraryState.os && families.indexOf(libraryState.os) < 0) {
      libraryState.os = '';
      localStorage.removeItem('ipatool_library_os');
    }

    osSelect.innerHTML = '';
    osSelect.appendChild(libraryFilterOption(batchText('library_filter_os_all'), ''));
    families.forEach(family => osSelect.appendChild(libraryFilterOption(libraryOSLabel(family), family)));
    osSelect.value = libraryState.os;
  }
}

function libraryFilterOption(label, value) {
  const option = document.createElement('option');
  option.value = value;
  option.textContent = label;
  return option;
}

// Items after the filters and in the sort order, i.e. what the list shows now.
function libraryVisibleItems() {
  return sortLibraryItems(libraryState.items.filter(libraryMatchesFilters));
}

function libraryInstallableItems(items = libraryVisibleItems()) {
  return items.filter(item => (item.extension || '').toLowerCase() === '.ipa');
}

function buildLibraryRow(item) {
  const fileName = item.fileName || '';
  const name = libraryItemName(item) || batchText('library_unknown_app');
  const extension = (item.extension || '').toLowerCase();
  const canInstall = extension === '.ipa';
  const meta = [];
  if (item.version) meta.push(`v${item.version}`);
  if (item.minimumOSVersion) meta.push(`${item.platform || 'iOS'} ${item.minimumOSVersion}+`);
  else if (item.platform) meta.push(item.platform);
  if (item.account) meta.push(item.account);
  meta.push(formatBytes(item.sizeBytes || 0));
  meta.push(formatLibraryDate(item.modifiedAt));

  const selected = libraryState.selected.has(fileName);
  const accountBadge = item.account
    ? `<span class="badge badge-outline" title="${batchEscapeHtml(batchText(item.accountSource === 'package' ? 'library_account_from_package' : 'library_account_from_filename'))}">👤 ${batchEscapeHtml(item.account)}</span>`
    : '';

  const row = document.createElement('div');
  row.className = 'library-row';
  row.setAttribute('data-file-name', fileName);

  const installButton = canInstall
    ? `<button type="button" class="btn btn-primary btn-sm" data-library-action="install" data-file-name="${batchEscapeHtml(fileName)}">📲 ${batchEscapeHtml(batchText('library_install'))}</button>`
    : `<button type="button" class="btn btn-outline btn-sm" disabled title="${batchEscapeHtml(batchText('library_pkg_hint'))}">📲 ${batchEscapeHtml(batchText('library_install'))}</button>`;

  row.innerHTML = `
    <label class="library-check" title="${batchEscapeHtml(batchText('library_select_row'))}">
      <input type="checkbox" data-library-select="${batchEscapeHtml(fileName)}"${selected ? ' checked' : ''}${canInstall ? '' : ' disabled'}>
    </label>
    <div class="library-icon">${extension === '.pkg' ? '🗜️' : '📦'}</div>
    <div class="library-main">
      <div class="library-title-row">
        <span class="library-title" title="${batchEscapeHtml(fileName)}">${batchEscapeHtml(name)}</span>
        ${accountBadge}
        ${item.metadataSource === 'filename' ? `<span class="badge badge-outline" title="${batchEscapeHtml(batchText('library_metadata_filename_hint'))}">${batchEscapeHtml(batchText('library_metadata_filename'))}</span>` : ''}
      </div>
      <div class="library-meta">${meta.map(part => batchEscapeHtml(part)).join(' <span class="library-meta-sep">·</span> ')}</div>
      <div class="library-file" title="${batchEscapeHtml(fileName)}">${batchEscapeHtml(fileName)}</div>
    </div>
    <div class="library-actions">
      ${installButton}
      <button type="button" class="btn btn-outline btn-sm btn-danger-outline" data-library-action="delete" data-file-name="${batchEscapeHtml(fileName)}">🗑 ${batchEscapeHtml(batchText('library_delete'))}</button>
    </div>
  `;

  // The progress line spans the whole row, so it can be updated in place while
  // the rest of the row stays untouched.
  const stateEl = document.createElement('div');
  stateEl.className = 'library-install-state';
  row.appendChild(stateEl);
  libraryRowStateNodes.set(fileName, stateEl);

  // The log of ideviceinstaller, folded away until this package actually
  // installs - the same panel the install tab shows.
  const logDetails = document.createElement('details');
  logDetails.className = 'install-log-details library-log';
  logDetails.hidden = true;
  logDetails.innerHTML = `<summary>${batchEscapeHtml(batchText('install_log_title'))}</summary><pre class="install-log-output"></pre>`;
  row.appendChild(logDetails);
  libraryRowLogNodes.set(fileName, logDetails.querySelector('.install-log-output'));

  applyLibraryInstallResult(fileName);

  return row;
}

// saveLibraryInstallResult remembers the last known state of one package, so a
// rebuilt row looks the same as the one that was on screen before.
function saveLibraryInstallResult(fileName, patch) {
  const current = libraryInstallResults.get(fileName) || { text: '', error: false, log: '' };
  libraryInstallResults.set(fileName, { ...current, ...patch });
}

// applyLibraryInstallResult writes the remembered state back into the row of a
// package, if that row exists right now.
function applyLibraryInstallResult(fileName) {
  const saved = libraryInstallResults.get(fileName);
  if (!saved) return;

  const stateEl = libraryRowStateNodes.get(fileName);
  if (stateEl) {
    stateEl.textContent = saved.text || '';
    stateEl.classList.toggle('is-error', !!saved.error);
  }

  const pre = libraryRowLogNodes.get(fileName);
  if (!pre) return;

  const log = saved.log || '';
  pre.textContent = log;
  const details = pre.closest('details');
  if (details) details.hidden = log.trim() === '';
}

// deviceTransports says how a phone can be reached: a phone on a cable and in
// the same Wi-Fi is listed by both sides, and the server merges the two entries
// into one card. Older answers have no usb/wireless fields, hence the fallback.
function deviceTransports(device) {
  const usb = device.usb !== undefined ? !!device.usb : !device.network;
  const wireless = device.wireless !== undefined ? !!device.wireless : !!device.network;

  const list = [];
  if (usb) list.push('USB');
  if (wireless) list.push(batchText('install_network_badge'));
  // Xcode is the route to an Apple TV that pairs through RemotePairing: the
  // local tools cannot see it at all, so the card says how it will be reached.
  if (device.coreDevice) list.push('Xcode');

  return list;
}

function handleLibraryListClick(event) {
  const button = event.target.closest('[data-library-action]');
  if (!button) return;
  const fileName = button.getAttribute('data-file-name');
  if (!fileName) return;
  const action = button.getAttribute('data-library-action');
  if (action === 'install') {
    installFromLibrary(fileName);
    return;
  }
  if (action === 'cancel-install') {
    cancelLibraryInstall(fileName);
    return;
  }
  deleteLibraryItem(fileName);
}

function setLibrarySort(value) {
  if (LIBRARY_SORTS.indexOf(value) < 0) return;
  libraryState.sort = value;
  localStorage.setItem('ipatool_library_sort', value);
  renderLibrary();
}

function toggleLibraryOrder() {
  libraryState.order = libraryState.order === 'asc' ? 'desc' : 'asc';
  localStorage.setItem('ipatool_library_order', libraryState.order);
  renderLibrary();
}

function setLibraryAccountFilter(account) {
  libraryState.account = account || '';
  if (libraryState.account) {
    localStorage.setItem('ipatool_library_account', libraryState.account);
  } else {
    localStorage.removeItem('ipatool_library_account');
  }
  renderLibrary();
}

function setLibraryOSFilter(family) {
  libraryState.os = family || '';
  if (libraryState.os) {
    localStorage.setItem('ipatool_library_os', libraryState.os);
  } else {
    localStorage.removeItem('ipatool_library_os');
  }
  renderLibrary();
}

function setLibraryDevice(udid) {
  libraryState.device = udid || '';
  localStorage.setItem('ipatool_library_device', libraryState.device);
}

// Refreshes both sides of the library tab: the folder contents and the device
// list, so a device plugged in while the tab is open shows up as well.
// The folder is read first and the phones are asked in the background: on macOS
// the network probe can spend ten seconds and more on the devices that are not
// answering, and the list of packages must not wait for it.
let libraryTabRefreshing = false;

async function refreshLibraryTab() {
  if (libraryTabRefreshing) return;

  libraryTabRefreshing = true;
  setLibraryRefreshBusy(true);

  try {
    await Promise.all([refreshLibrary(true), loadLibraryFolder(true)]);
  } finally {
    libraryTabRefreshing = false;
    setLibraryRefreshBusy(false);
  }

  refreshLibraryDevices();
}

// The button stays disabled and its icon turns while the folder is being read.
function setLibraryRefreshBusy(busy) {
  const button = document.getElementById('library-refresh-btn');
  const icon = document.getElementById('library-refresh-icon');

  if (button) button.disabled = busy;
  if (icon) icon.classList.toggle('spinning', busy);
}

// Fills the device picker with the same device list the install tab uses.
async function refreshLibraryDevices() {
  try {
    const res = await fetch('/api/install/devices');
    const data = await res.json();
    if (!data.success) return;
    installState.devices = data.devices || [];
    installState.toolsAvailable = !!data.toolsAvailable;
    installState.tools = data.tools || [];
    installState.network = data.network || null;
    renderLibraryDevices();
  } catch (err) {
    console.error('Library devices error:', err);
  }
}

function renderLibraryDevices() {
  const select = document.getElementById('library-device');
  if (!select) return;

  const devices = installState.devices || [];
  select.innerHTML = '';

  if (!devices.length) {
    const option = document.createElement('option');
    option.value = '';
    option.textContent = batchText('library_no_devices');
    select.appendChild(option);
    select.disabled = true;
    return;
  }

  select.disabled = false;

  const placeholder = document.createElement('option');
  placeholder.value = '';
  placeholder.textContent = batchText('library_device_none');
  select.appendChild(placeholder);

  devices.forEach(device => {
    const option = document.createElement('option');
    option.value = device.udid;
    const label = device.modelName || device.name || device.udid;
    const transport = deviceTransports(device).join(' · ');
    option.textContent = `${label} (${transport})`;
    select.appendChild(option);
  });

  const known = devices.some(device => device.udid === libraryState.device);
  if (known) {
    select.value = libraryState.device;
  } else {
    libraryState.device = '';
    select.value = '';
  }
}

function libraryDeviceByUDID(udid) {
  return (installState.devices || []).find(device => device.udid === udid) || null;
}

function setLibraryRowState(fileName, text, isError) {
  const el = libraryRowStateNodes.get(fileName);
  if (!el) return;
  el.textContent = text || '';
  el.classList.toggle('is-error', !!isError);
}

// The row keeps a cancel button while its packge is waiting or installing.
function setLibraryRowInstallState(fileName, text, options = {}) {
  saveLibraryInstallResult(fileName, { text: text || '', error: !!options.error });

  const el = libraryRowStateNodes.get(fileName);
  if (!el) return;

  el.textContent = text || '';
  el.classList.toggle('is-error', !!options.error);

  if (!options.cancellable) return;

  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'btn btn-outline btn-xs';
  button.textContent = batchText('library_cancel_install');
  button.setAttribute('data-library-action', 'cancel-install');
  button.setAttribute('data-file-name', fileName);
  el.appendChild(button);
}

// setLibraryRowInstallLog replaces the log of one package: the text is kept
// even while the row is not on screen, so a log that arrived on another tab is
// there when the user returns.
function setLibraryRowInstallLog(fileName, log) {
  saveLibraryInstallResult(fileName, { log: log || '' });
  applyLibraryInstallResult(fileName);
}

// ---------- selection ----------

function librarySelectionInstallable() {
  return libraryInstallableItems();
}

function updateLibrarySelectionUI() {
  const listEl = document.getElementById('library-list');
  const selectedCount = libraryState.selected.size;
  const installable = librarySelectionInstallable();
  const countEl = document.getElementById('library-selected-count');
  const selectAllEl = document.getElementById('library-select-all');
  const installSelectedBtn = document.getElementById('library-install-selected');
  const installAllBtn = document.getElementById('library-install-all');

  if (listEl) {
    const rows = listEl.querySelectorAll('.library-row');
    rows.forEach(row => {
      const fileName = row.getAttribute('data-file-name');
      const box = row.querySelector('[data-library-select]');
      if (box) box.checked = libraryState.selected.has(fileName);
    });
  }

  if (countEl) countEl.textContent = selectedCount ? batchText('library_selected_count', { count: selectedCount }) : '';

  if (selectAllEl) {
    const selectedInstallable = installable.filter(item => libraryState.selected.has(item.fileName)).length;
    selectAllEl.checked = installable.length > 0 && selectedInstallable === installable.length;
    selectAllEl.indeterminate = selectedInstallable > 0 && selectedInstallable < installable.length;
  }

  if (installSelectedBtn) installSelectedBtn.disabled = selectedCount === 0;
  if (installAllBtn) installAllBtn.disabled = installable.length === 0;
}

function toggleLibrarySelection(fileName, checked) {
  if (checked) {
    libraryState.selected.add(fileName);
  } else {
    libraryState.selected.delete(fileName);
  }

  updateLibrarySelectionUI();
}

function setLibrarySelectAll(checked) {
  libraryState.selected.clear();

  if (checked) {
    librarySelectionInstallable().forEach(item => libraryState.selected.add(item.fileName));
  }

  updateLibrarySelectionUI();
}

function handleLibraryListChange(event) {
  const box = event.target && event.target.closest ? event.target.closest('[data-library-select]') : null;
  if (!box) return;

  toggleLibrarySelection(box.getAttribute('data-library-select'), !!box.checked);
}

// ---------- installation ----------

// Installs of the library are tracked in one poller: a batch of fifty packages
// costs one status request per tick instead of fifty.
const libraryInstallJobs = new Map(); // jobId -> fileName
const libraryInstallJobIds = new Map(); // fileName -> jobId
let libraryInstallTimer = null;

function trackLibraryInstalls(entries) {
  (entries || []).forEach(entry => {
    if (!entry || !entry.jobId || !entry.fileName) return;

    libraryInstallJobs.set(entry.jobId, entry.fileName);
    libraryInstallJobIds.set(entry.fileName, entry.jobId);
    setLibraryRowInstallLog(entry.fileName, '');

    const position = Number(entry.queuePosition) || 0;
    setLibraryRowInstallState(
      entry.fileName,
      position > 1 ? batchText('library_install_queued_row', { position }) : batchText('install_status_queued'),
      { cancellable: true }
    );
  });

  startLibraryInstallPolling();
}

function startLibraryInstallPolling() {
  if (libraryInstallTimer || libraryInstallJobs.size === 0) return;

  libraryInstallTimer = setInterval(pollLibraryInstalls, 900);
  pollLibraryInstalls();
}

function stopLibraryInstallPolling() {
  if (libraryInstallTimer) {
    clearInterval(libraryInstallTimer);
    libraryInstallTimer = null;
  }
}

function forgetLibraryInstall(jobId) {
  const fileName = libraryInstallJobs.get(jobId);
  libraryInstallJobs.delete(jobId);
  if (fileName) libraryInstallJobIds.delete(fileName);
  return fileName;
}

async function pollLibraryInstalls() {
  if (libraryInstallJobs.size === 0) {
    stopLibraryInstallPolling();
    return;
  }

  const jobIds = Array.from(libraryInstallJobs.keys());

  try {
    const res = await fetch(`/api/install/statuses?jobIds=${encodeURIComponent(jobIds.join(','))}`);
    const data = await res.json();
    if (!data.success) return;

    const seen = new Set();

    (data.jobs || []).forEach(job => {
      const fileName = libraryInstallJobs.get(job.id);
      if (!fileName) return;

      seen.add(job.id);

      if (job.log) setLibraryRowInstallLog(fileName, job.log);

      if (job.status === 'completed') {
        forgetLibraryInstall(job.id);
        setLibraryRowInstallState(fileName, batchText('install_completed'));
        showToast(`${fileName}: ${batchText('install_completed')}`, 'success');
        return;
      }

      if (job.status === 'error' || job.status === 'cancelled') {
        forgetLibraryInstall(job.id);
        const message = job.error || batchText(job.status === 'cancelled' ? 'install_cancelled' : 'install_error');
        setLibraryRowInstallState(fileName, message, { error: job.status === 'error' });
        if (job.status === 'error') showToast(`${fileName}: ${message}`, 'error');
        return;
      }

      const position = Number(job.queuePosition) || 0;
      const label = job.status === 'queued'
        ? (position > 1 ? batchText('library_install_queued_row', { position }) : batchText('install_status_queued'))
        : (job.message || batchText(`install_status_${job.status}`) || job.status);
      setLibraryRowInstallState(fileName, label, { cancellable: true });
    });

    // Jobs the server no longer knows about (pruned tracker) stop being polled.
    jobIds.forEach(jobId => {
      if (seen.has(jobId)) return;
      const fileName = forgetLibraryInstall(jobId);
      if (fileName) setLibraryRowInstallState(fileName, '');
    });

    if (libraryInstallJobs.size === 0) stopLibraryInstallPolling();
  } catch (err) {
    console.error('Library install poll error:', err);
  }
}

async function cancelLibraryInstall(fileName) {
  const jobId = libraryInstallJobIds.get(fileName);
  if (!jobId) return;

  try {
    const res = await fetch('/api/install/cancel', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('install_error'), 'error');
      return;
    }

    forgetLibraryInstall(jobId);
    setLibraryRowInstallState(fileName, batchText('install_cancelled'));
  } catch (err) {
    showToast(batchText('install_error'), 'error');
  }
}

async function installFromLibrary(fileName) {
  if (!libraryState.device) {
    showToast(batchText('library_needs_device'), 'error');
    return;
  }

  const device = libraryDeviceByUDID(libraryState.device);
  const deviceName = device ? (device.modelName || device.name || device.udid) : '';

  setLibraryRowState(fileName, batchText('library_install_starting'));

  try {
    const res = await fetch('/api/library/install', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        fileName,
        udid: libraryState.device,
        deviceName,
        network: !!(device && device.network)
      })
    });
    const data = await res.json();
    if (!data.success) {
      setLibraryRowState(fileName, data.message || batchText('install_error'), true);
      showToast(data.message || batchText('install_error'), 'error');
      return;
    }

    installState.currentJobId = data.jobId;
    showToast(batchText('library_install_started_toast'), 'success');
    trackLibraryInstalls([{ fileName, jobId: data.jobId, queuePosition: data.queuePosition }]);
  } catch (err) {
    setLibraryRowState(fileName, batchText('install_error'), true);
    showToast(batchText('install_error'), 'error');
  }
}

// Queues several library packages for the selected device. The server installs
// them one after another, so nothing collides on the device.
async function installLibraryPackages(fileNames) {
  const files = (fileNames || []).filter(Boolean);

  if (!files.length) {
    showToast(batchText('library_install_none_selected'), 'error');
    return;
  }

  if (!libraryState.device) {
    showToast(batchText('library_needs_device'), 'error');
    return;
  }

  const device = libraryDeviceByUDID(libraryState.device);
  const deviceName = device ? (device.modelName || device.name || device.udid) : '';

  files.forEach(fileName => setLibraryRowState(fileName, batchText('library_install_starting')));

  try {
    const res = await fetch('/api/library/install-batch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        fileNames: files,
        udid: libraryState.device,
        deviceName,
        network: !!(device && device.network)
      })
    });
    const data = await res.json();

    if (!data.success) {
      files.forEach(fileName => setLibraryRowState(fileName, data.message || batchText('install_error'), true));
      showToast(data.message || batchText('install_error'), 'error');
      return;
    }

    (data.skipped || []).forEach(entry => {
      setLibraryRowState(entry.fileName, entry.message || batchText('install_error'), true);
    });

    const jobs = Array.isArray(data.jobs) ? data.jobs : [];
    trackLibraryInstalls(jobs);
    showToast(batchText('library_install_queued_toast', { count: jobs.length }), 'success');
  } catch (err) {
    files.forEach(fileName => setLibraryRowState(fileName, batchText('install_error'), true));
    showToast(batchText('install_error'), 'error');
  }
}

function installSelectedFromLibrary() {
  return installLibraryPackages(Array.from(libraryState.selected));
}

function installAllFromLibrary() {
  return installLibraryPackages(libraryInstallableItems().map(item => item.fileName));
}

async function deleteLibraryItem(fileName) {
  const item = libraryState.items.find(entry => entry.fileName === fileName);
  const name = item ? libraryItemName(item) : fileName;
  if (!window.confirm(batchText('library_delete_confirm', { name }))) return;

  try {
    const res = await fetch('/api/library/delete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fileName })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('library_delete_failed'), 'error');
      return;
    }
    libraryState.items = libraryState.items.filter(entry => entry.fileName !== fileName);
    libraryState.selected.delete(fileName);
    renderLibrary();
    showToast(batchText('library_deleted_toast'), 'success');
  } catch (err) {
    showToast(batchText('library_delete_failed'), 'error');
  }
}

function updateLibraryBadge() {
  const badge = document.getElementById('library-badge');
  if (!badge) return;
  const count = libraryState.items.length;
  if (count > 0) {
    badge.textContent = count;
    badge.style.display = 'inline-block';
  } else {
    badge.style.display = 'none';
  }
}

// ==========================================
// Batch Mass Download Tab
// ==========================================

const batchState = {
  items: [],              // parsed [{ appId, name }]
  results: null,          // last check job payload
  selected: new Set(),    // appIds whose card checkbox is ticked (download latest)
  selectedVersions: {},   // appId -> a specific versionId picked in version history
  addedToHistory: new Set(),
  checkPoll: null,
  downloadPoll: null,
  batchId: null,        // id of the running mass-download job (needed to skip)
  accountId: '',        // account used for the current check and its follow-up downloads
  accountEmail: '',     // visible identity for that batch context
  contextId: 0,         // invalidates version-history responses from an older batch
  downloadContextId: 0, // invalidates status responses from an older download batch
  downloadAccountId: '',
  downloadAccountEmail: '',
  retryAccountId: '',    // keeps retries tied to the account used by the failed batch
  retryAccountEmail: '',
  retryable: [],         // items left over when a batch finished (retry queue)
  retrying: false
};

// Watchdog settings are read straight from the form so a retry reuses
// whatever the user currently has configured.
function batchWatchdogSettings() {
  return {
    stallTimeoutSec: parseInt(document.getElementById('batch-stall-timeout')?.value, 10) || 0,
    itemTimeoutSec: parseInt(document.getElementById('batch-item-timeout')?.value, 10) || 0
  };
}

// An item the batch gave up on: either the watchdog fired or the user skipped
// it. Errors are included too so the retry queue covers every failure.
function isBatchRetryable(item) {
  return item.status === 'stalled' || item.status === 'skipped' || item.status === 'error';
}

// Parse a txt list into [{appId, name}]. Supports "Name: 568903335",
// plain IDs, App Store URLs and various separators.
function parseBatchList(text) {
  const items = [];
  const seen = new Set();

  (text || '').split(/\r?\n/).forEach(raw => {
    const line = raw.trim();
    if (!line) return;

    const urlMatch = line.match(/id(\d{4,})/i);
    let idStr = urlMatch ? urlMatch[1] : null;
    let namePart = line;

    if (idStr) {
      namePart = line.replace(new RegExp('id' + idStr + '\\b', 'i'), '').trim();
      if (/^https?:\/\/|apps\.apple\.com|\//i.test(namePart)) {
        namePart = '';
      }
    } else {
      const nums = line.match(/\d{4,}/g);
      if (!nums || nums.length === 0) return;
      idStr = nums[nums.length - 1];
      namePart = line.slice(0, line.lastIndexOf(idStr)).trim();
    }

    const appId = parseInt(idStr, 10);
    if (!appId || seen.has(appId)) return;
    seen.add(appId);

    namePart = namePart.replace(/^[\s\-–—:;,.()]+|[\s\-–—:;,.()]+$/g, '').trim();
    items.push({ appId, name: namePart || String(appId) });
  });

  return items;
}

// Alias kept for the batch/install flows, which were written against the old helper.
function batchText(key, vars) {
  return t(key, vars);
}

function updateBatchAccountContextLabels() {
  const resultsEl = document.getElementById('batch-results-account');
  const downloadEl = document.getElementById('batch-download-account');
  if (resultsEl) {
    resultsEl.textContent = batchState.accountEmail
      ? batchText('batch_account_label', { email: batchState.accountEmail })
      : '';
  }
  if (downloadEl) {
    downloadEl.textContent = batchState.downloadAccountEmail
      ? batchText('batch_download_account_label', { email: batchState.downloadAccountEmail })
      : '';
  }
}

function batchEscapeHtml(str) {
  return String(str || '')
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

function updateBatchParsedSummary() {
  const summary = document.getElementById('batch-parsed-summary');
  const countEl = document.getElementById('batch-parsed-count');
  const input = document.getElementById('batch-paste-area');
  const items = parseBatchList(input ? input.value : '');
  if (summary) summary.style.display = items.length > 0 ? 'block' : 'none';
  if (countEl) countEl.textContent = batchText('batch_parsed_count', { count: items.length });
}

async function handleBatchFileChange(e) {
  const file = e.target.files && e.target.files[0];
  if (!file) return;
  const text = await file.text();
  const pasteArea = document.getElementById('batch-paste-area');
  if (pasteArea) pasteArea.value = text;
  updateBatchParsedSummary();
}

async function handleBatchCheck(e) {
  e.preventDefault();

  if (!state.isAuthenticated) {
    showToast(batchText('batch_need_auth'), 'error');
    switchTab('account');
    return;
  }

  const pasteArea = document.getElementById('batch-paste-area');
  const items = parseBatchList(pasteArea ? pasteArea.value : '');
  if (items.length === 0) {
    showToast(batchText('batch_no_items'), 'error');
    return;
  }

  const platform = document.getElementById('batch-platform')?.value || 'iphone';
  const purchase = document.getElementById('batch-purchase')?.checked !== false;
  const outputEl = document.getElementById('batch-parsed-summary');
  const btn = document.getElementById('batch-check-btn');
  if (btn) btn.disabled = true;
  const batchAccountId = state.activeAccountId;
  const batchAccountEmail = state.account?.email || '';

  try {
    const res = await fetch('/api/batch/check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...activeAccountField(batchAccountId),
        platform,
        items,
        purchase,
        // A probe that never answers would hold up the rest of the list, so
        // it is time-boxed too.
        itemTimeoutSec: parseInt(document.getElementById('batch-check-timeout')?.value, 10) || 0
      })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || t('batch_check_start_error'), 'error');
      return;
    }
    const batchContextId = ++batchState.contextId;
    batchState.items = items;
    batchState.accountId = batchAccountId;
    batchState.accountEmail = batchAccountEmail;
    batchState.results = null;
    batchState.selected = new Set();
    batchState.selectedVersions = {};
    batchState.addedToHistory = new Set();
    document.getElementById('batch-results-card').style.display = 'none';
    document.getElementById('batch-download-card').style.display = 'none';
    document.getElementById('batch-check-progress-card').style.display = 'block';
    document.getElementById('batch-check-progress-fill').style.width = '0%';
    document.getElementById('batch-check-progress-percent').textContent = '0%';
    pollBatchCheck(data.jobId, items, batchContextId);
  } catch (err) {
    showToast(t('server_connection_error'), 'error');
  } finally {
    if (btn) btn.disabled = false;
  }
}

function pollBatchCheck(jobId, items, contextId = batchState.contextId) {
  if (batchState.checkPoll) clearInterval(batchState.checkPoll);
  batchState.checkPoll = null;
  const fillEl = document.getElementById('batch-check-progress-fill');
  const percentEl = document.getElementById('batch-check-progress-percent');
  const textEl = document.getElementById('batch-check-progress-text');

  // Pre-build the status list so each line can be updated in place.
  const statusBox = document.getElementById('batch-available-list');
  if (statusBox) {
    statusBox.innerHTML = '';
    items.forEach(item => {
      const row = document.createElement('div');
      row.className = 'batch-status-row';
      row.id = `batch-row-${item.appId}`;
      row.innerHTML = `
        <span class="batch-status-icon" id="batch-status-icon-${item.appId}">⏳</span>
        <span class="batch-status-name" title="${batchEscapeHtml(item.name)}">${batchEscapeHtml(item.name)}</span>
        <code class="batch-status-id">${item.appId}</code>
        <span class="batch-status-label" id="batch-status-label-${item.appId}">…</span>
      `;
      statusBox.appendChild(row);
    });
  }

  let pollId = null;
  const stopPolling = () => {
    if (pollId) clearInterval(pollId);
    if (batchState.checkPoll === pollId) batchState.checkPoll = null;
  };
  pollId = setInterval(async () => {
    try {
      const res = await fetch(`/api/batch/check/status?jobId=${jobId}`);
      const job = await res.json();
      if (contextId !== batchState.contextId) {
        stopPolling();
        return;
      }
      if (!job.id) {
        stopPolling();
        return;
      }
      if (job.accountId) batchState.accountId = job.accountId;
      if (job.accountEmail) batchState.accountEmail = job.accountEmail;

      const pct = Math.min(100, Math.max(0, job.progress || 0));
      if (fillEl) fillEl.style.width = `${pct}%`;
      if (percentEl) percentEl.textContent = `${pct.toFixed(1)}%`;
      if (textEl) textEl.textContent = batchText('batch_check_progress_text', {
        done: job.done || 0,
        total: job.total || 0,
        pct: job.total > 0 ? (100 / job.total).toFixed(2) : '0'
      });

      (job.items || []).forEach(item => {
        const iconEl = document.getElementById(`batch-status-icon-${item.appId}`);
        const labelEl = document.getElementById(`batch-status-label-${item.appId}`);
        if (iconEl) {
          iconEl.textContent = item.status === 'available' ? '✅' :
            item.status === 'license-required' ? '⛔' :
            item.status === 'stalled' ? '⏱️' :
            item.status === 'error' ? '⚠️' : '⏳';
        }
        if (labelEl) {
          labelEl.textContent = item.status === 'available' ? `v${item.version || '?'}` :
            item.status === 'license-required' ? t('license_required_label') :
            item.status === 'stalled' ? batchText('batch_stalled_status') :
            item.status === 'error' ? (item.error || t('status_error_label')) : '…';
        }
      });

      if (job.status === 'completed') {
        stopPolling();
        batchState.results = job;
        renderBatchResults(job);
      }
    } catch (err) {
      console.error('Batch check poll error:', err);
    }
  }, 500);
  batchState.checkPoll = pollId;
}

function renderBatchResults(job) {
  if (job.accountId) batchState.accountId = job.accountId;
  if (job.accountEmail) batchState.accountEmail = job.accountEmail;
  const resultsCard = document.getElementById('batch-results-card');
  const summaryEl = document.getElementById('batch-results-summary');
  const availableEl = document.getElementById('batch-available-list');
  const filteredBox = document.getElementById('batch-filtered-box');
  const filteredEl = document.getElementById('batch-filtered-list');
  const platform = document.getElementById('batch-platform')?.value || 'iphone';

  const available = (job.items || []).filter(i => i.status === 'available');
  const filtered = (job.items || []).filter(i => i.status !== 'available');

  if (summaryEl) {
    summaryEl.textContent = batchText('batch_results_summary', {
      available: available.length,
      total: job.total || 0,
      filtered: filtered.length
    });
  }
  updateBatchAccountContextLabels();

  if (availableEl) {
    availableEl.innerHTML = '';
    available.forEach((item, idx) => {
      const card = document.createElement('div');
      card.className = 'app-card batch-app-card';
      card.innerHTML = `
        <div class="batch-app-select">
          <label class="checkbox-label">
            <input type="checkbox" class="batch-app-checkbox" data-appid="${item.appId}" ${idx < 10 ? 'checked' : ''}>
            <span class="checkbox-custom"></span>
            <span class="checkbox-text">
              <span class="app-name">${batchEscapeHtml(item.name)}</span>
              <span class="app-artist">App ID: <code>${item.appId}</code> · v${batchEscapeHtml(item.version || '?')}</span>
            </span>
          </label>
        </div>
        <div class="app-actions">
          <details class="batch-versions-details" data-appid="${item.appId}" data-name="${batchEscapeHtml(item.name)}">
            <summary class="btn btn-outline btn-sm">🕒 ${batchText('batch_version_history')}</summary>
            <div class="batch-versions-box" id="batch-versions-${item.appId}">
              <div class="text-secondary">${batchText('batch_versions_loading')}</div>
            </div>
          </details>
        </div>
      `;
      card.querySelector('.batch-app-checkbox').addEventListener('change', ev => {
        if (ev.target.checked) {
          batchState.selected.add(item.appId);
        } else {
          batchState.selected.delete(item.appId);
        }
        // Toggling the card checkbox controls the "latest version" selection;
        // it clears any specific version picked in the history table and
        // unticks its checkbox so the two selections never conflict.
        if (batchState.selectedVersions[item.appId]) {
          delete batchState.selectedVersions[item.appId];
          document.querySelectorAll(`.batch-version-checkbox[data-appid="${item.appId}"]`).forEach(box => {
            box.checked = false;
          });
        }
      });
      if (idx < 10) batchState.selected.add(item.appId);

      const details = card.querySelector('.batch-versions-details');
      details.addEventListener('toggle', () => {
        if (details.open) loadBatchVersions(item, platform);
      });

      availableEl.appendChild(card);
    });
    if (available.length === 0) {
      availableEl.innerHTML = `<div class="state-container card"><div class="empty-icon">😕</div><p>${batchText('batch_no_items')}</p></div>`;
    }
  }

  if (filteredBox) filteredBox.style.display = filtered.length > 0 ? 'block' : 'none';
  if (filteredEl) {
    filteredEl.innerHTML = '';
    filtered.forEach(item => {
      const row = document.createElement('div');
      row.className = 'batch-filtered-row';
      row.innerHTML = `
        <span class="batch-status-icon">${item.status === 'license-required' ? '⛔' : item.status === 'stalled' ? '⏱️' : '⚠️'}</span>
        <span>${batchEscapeHtml(item.name)}</span>
        <code class="batch-status-id">${item.appId}</code>
        ${item.status === 'license-required'
          ? `<span class="badge badge-error">${t('license_required_label')}</span>`
          : `<span class="badge badge-error">${batchEscapeHtml(item.error || t('status_error_label'))}</span>`}
      `;
      filteredEl.appendChild(row);
    });
  }

  resultsCard.style.display = 'block';
}

// Loads version history for one app card (lazily on first expand). Uses
// app-scoped DOM ids so multiple apps can be expanded simultaneously. Unlike
// the standalone Version History tab (which has a per-row "Download" button),
// the batch variant shows a checkbox per version plus a "Download selected"
// button so several builds can be queued at once.
async function loadBatchVersions(item, platform) {
  const container = document.getElementById(`batch-versions-${item.appId}`);
  if (!container || container.dataset.loaded === '1') return;
  container.dataset.loaded = '1';
  const contextId = batchState.contextId;
  const accountId = batchState.accountId || state.activeAccountId;

  let ids = item.externalVersionIdentifiers || [];
  if (ids.length === 0) {
    // Fall back to the version-history endpoint when the check response did
    // not carry the build list.
    try {
      const params = new URLSearchParams({ appId: String(item.appId), platform: platform || 'iphone', ...activeAccountField(accountId) });
      const res = await fetch(`/api/versions?${params}`);
      const data = await res.json();
      if (contextId !== batchState.contextId) return;
      if (data.success && (data.externalVersionIdentifiers || []).length > 0) {
        ids = data.externalVersionIdentifiers;
      }
    } catch (err) { /* ignore */ }
  }

  if (ids.length === 0) {
    container.innerHTML = `<div class="text-secondary">${batchText('batch_no_versions')}</div>`;
    return;
  }

  const reversed = [...ids].reverse();
  const pageState = {
    page: 1,
    renderToken: 0,
    platform: platform || 'iphone',
    accountId,
    contextId
  };

  // If a specific build was picked earlier, open the page that contains it.
  const picked = batchState.selectedVersions[item.appId];
  if (picked) {
    const idx = reversed.indexOf(picked);
    const size = versionsPageSize();
    if (idx >= 0 && size > 0) pageState.page = Math.floor(idx / size) + 1;
  }

  renderBatchVersionsPage(container, item, reversed, pageState);
}

// Renders one page of the batch-tab version table for a single app. The
// picked version is kept in batchState.selectedVersions, so switching pages
// does not lose the selection.
function renderBatchVersionsPage(container, item, reversed, pageState) {
  const info = versionsSlice(reversed, pageState.page);
  pageState.page = info.page;
  const token = ++pageState.renderToken;

  const table = document.createElement('table');
  table.className = 'versions-table batch-versions-table';
  table.innerHTML = `
    <thead>
      <tr>
        <th>${batchText('version_col_build')}</th>
        <th>${batchText('version_col_display')}</th>
        <th>${batchText('version_col_select')}</th>
      </tr>
    </thead>
    <tbody></tbody>
  `;
  const tbody = table.querySelector('tbody');

  info.ids.forEach((vId, i) => {
    const globalIdx = info.from + i;
    const row = document.createElement('tr');
    const isPicked = batchState.selectedVersions[item.appId] === vId;
    row.innerHTML = `
      <td><code>${vId}</code> ${globalIdx === 0 ? `<span class="badge badge-success">${batchText('batch_latest_badge')}</span>` : ''}</td>
      <td id="batch-disp-${item.appId}-${vId}">…</td>
      <td class="batch-version-select-cell">
        <label class="checkbox-label">
          <input type="checkbox" class="batch-version-checkbox" data-appid="${item.appId}" data-versionid="${batchEscapeHtml(vId)}" ${isPicked ? 'checked' : ''}>
          <span class="checkbox-custom"></span>
        </label>
      </td>
    `;
    const cb = row.querySelector('.batch-version-checkbox');
    cb.addEventListener('change', ev => {
      onBatchVersionPicked(item.appId, vId, ev.target.checked);
    });
    tbody.appendChild(row);
  });

  const hint = document.createElement('div');
  hint.className = 'batch-versions-hint text-secondary';
  hint.textContent = batchText('batch_version_pick_hint');

  const rerender = page => {
    pageState.page = page;
    renderBatchVersionsPage(container, item, reversed, pageState);
  };
  const pagerTop = buildVersionsPager(info, rerender, () => rerender(1));
  const pagerBottom = buildVersionsPager(info, rerender, () => rerender(1));

  container.innerHTML = '';
  container.appendChild(pagerTop);
  container.appendChild(table);
  if (info.pages > 1) container.appendChild(pagerBottom);
  container.appendChild(hint);

  fillVersionMetadata(
    info.ids,
    { appId: Number(item.appId) || 0, platform: pageState.platform || 'iphone', accountId: pageState.accountId },
    (vId, data) => {
      // Only the display version is filled in: unlike the version history on
      // its own tab, the batch table has no release-date column.
      const dispEl = document.getElementById(`batch-disp-${item.appId}-${vId}`);
      if (dispEl) dispEl.innerHTML = data ? renderDisplayVersionCell(data.displayVersion, data.minimumOSVersion, pageState.platform) : '—';
    },
    () => pageState.renderToken !== token || pageState.contextId !== batchState.contextId
  );
}

// Handles ticking/unticking a specific version in an app's version-history
// table. Picking a version means "download this build with the rest instead of
// the latest": it selects the app for the batch (and ticks the card checkbox),
// records the chosen versionId, and enforces a single pick per app. Unticking
// clears the pick so the app falls back to the latest version (card stays
// selected).
function onBatchVersionPicked(appId, versionId, checked) {
  if (checked) {
    // Only one version per app can be picked: untick any sibling checkbox.
    document.querySelectorAll(`.batch-version-checkbox[data-appid="${appId}"]`).forEach(box => {
      if (box.getAttribute('data-versionid') !== versionId) box.checked = false;
    });
    batchState.selectedVersions[appId] = versionId;
    batchState.selected.add(appId);
    // Ticking a version replaces the "latest" selection driven by the card
    // checkbox, so clear the card checkbox to signal a specific build is used.
    const cardBox = document.querySelector(`.batch-app-checkbox[data-appid="${appId}"]`);
    if (cardBox) cardBox.checked = false;
  } else {
    delete batchState.selectedVersions[appId];
    // No version picked anymore: fall back to the latest version and reflect
    // that by re-ticking the card checkbox.
    batchState.selected.add(appId);
    const cardBox = document.querySelector(`.batch-app-checkbox[data-appid="${appId}"]`);
    if (cardBox) cardBox.checked = true;
  }
}

// Saves the list of apps that passed the Apple ID check (status "available")
// back to a text file in the same "Name: AppID" format as Apps_ID_List.txt,
// so the remaining apps can be reused later.
async function saveBatchList() {
  const results = batchState.results;
  if (!results) return;

  const available = (results.items || []).filter(i => i.status === 'available');
  if (available.length === 0) {
    showToast(batchText('batch_no_items'), 'error');
    return;
  }

  const content = available
    .map(i => `${i.name || i.appId}: ${i.appId}`)
    .join('\n') + '\n';

  const filename = 'apps_list.txt';
  try {
    const res = await fetch('/api/save-list', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ filename, content })
    });
    const data = await res.json();
    if (data && data.success) {
      showToast(batchText('purchases_saved_toast', { path: data.path || filename }), 'success');
      return;
    }
    showToast((data && data.message) || batchText('purchases_save_failed'), 'error');
  } catch (err) {
    showToast(batchText('purchases_save_failed'), 'error');
  }
}

function batchSelectAll(select) {
  const boxes = document.querySelectorAll('.batch-app-checkbox');
  boxes.forEach(box => {
    box.checked = select;
    const appId = parseInt(box.getAttribute('data-appid'), 10);
    if (select) batchState.selected.add(appId);
    else batchState.selected.delete(appId);
  });
  // "Select all/none" drives the latest-version selection, so drop any specific
  // version picks and untick their checkboxes to keep the two views consistent.
  batchState.selectedVersions = {};
  document.querySelectorAll('.batch-version-checkbox').forEach(box => {
    box.checked = false;
  });
}

async function startBatchDownload() {
  if (!state.isAuthenticated) {
    showToast(batchText('batch_need_auth'), 'error');
    switchTab('account');
    return;
  }

  const results = batchState.results;
  if (!results) return;

  const available = (results.items || []).filter(i => i.status === 'available');
  const selected = available.filter(i => batchState.selected.has(i.appId));
  if (selected.length === 0) {
    showToast(batchText('batch_no_selected'), 'error');
    return;
  }

  await startBatchDownloadFor(selected, 'batch-download-btn', batchState.accountId || state.activeAccountId);
}

// Shared entry point for a fresh mass download and for a retry of the items a
// previous run gave up on.
async function startBatchDownloadFor(items, btnId, requestedAccountId = '') {
  const platform = document.getElementById('batch-platform')?.value || 'iphone';
  const purchase = document.getElementById('batch-purchase')?.checked !== false;
  const accountId = requestedAccountId || batchState.accountId || state.activeAccountId;
  const accountEmail = btnId === 'batch-retry-btn'
    ? (batchState.retryAccountEmail || batchState.downloadAccountEmail || '')
    : (batchState.accountEmail || state.account?.email || '');

  const btn = btnId ? document.getElementById(btnId) : null;
  if (btn) btn.disabled = true;

  try {
    const res = await fetch('/api/batch/download', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...activeAccountField(accountId),
        platform,
        purchase,
        ...batchWatchdogSettings(),
        items: items.map(i => ({
          appId: i.appId,
          name: i.name,
          externalVersionId: i.externalVersionId || i.versionId || batchState.selectedVersions[i.appId] || ''
        }))
      })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || t('batch_download_start_error'), 'error');
      return false;
    }

    // A new batch replaces the previous rows, so drop the old retry queue.
    const downloadContextId = ++batchState.downloadContextId;
    batchState.batchId = data.batchId;
    batchState.downloadAccountId = accountId;
    batchState.downloadAccountEmail = accountEmail;
    updateBatchAccountContextLabels();
    batchState.retryable = [];
    batchState.retryAccountId = '';
    batchState.retryAccountEmail = '';
    hideBatchRetry();

    const downloadCard = document.getElementById('batch-download-card');
    downloadCard.style.display = 'block';
    document.getElementById('batch-download-progress-fill').style.width = '0%';
    document.getElementById('batch-download-progress-percent').textContent = '0%';
    pollBatchDownload(data.batchId, items, accountId, downloadContextId);
    // The progress card renders at the bottom of the page, so bring it into
    // view right away — otherwise it is not obvious the download has started.
    requestAnimationFrame(() => {
      downloadCard.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    showToast(batchText('batch_download_started_toast'), 'success');

    return true;
  } catch (err) {
    showToast(t('server_connection_error'), 'error');
    return false;
  } finally {
    if (btn) btn.disabled = false;
  }
}

// Manual escape hatch: tell the server to give up on one app so the batch
// carries on with the next one. Useful when an app is visibly stuck but has
// not reached the automatic timeouts yet.
async function skipBatchItem(appId) {
  if (!batchState.batchId) return;

  try {
    const res = await fetch('/api/batch/download/skip', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ batchId: batchState.batchId, appId })
    });
    const data = await res.json();
    if (!data.success) {
      showToast(data.message || batchText('batch_skip_error'), 'error');
      return;
    }
    showToast(batchText('batch_skip_toast'), 'success');
  } catch (err) {
    showToast(t('server_connection_error'), 'error');
  }
}

function showBatchRetry(count) {
  const box = document.getElementById('batch-download-actions');
  if (!box) return;

  if (!count) {
    box.style.display = 'none';
    return;
  }

  const label = document.getElementById('batch-retry-count');
  if (label) label.textContent = ` (${count})`;
  box.style.display = 'block';
}

function hideBatchRetry() {
  const box = document.getElementById('batch-download-actions');
  if (box) box.style.display = 'none';
}

// Re-run only the apps the previous batch gave up on or failed on. Everything
// that already succeeded is left alone.
async function retryBatchFailed() {
  if (batchState.retrying || batchState.retryable.length === 0) return;

  batchState.retrying = true;

  try {
    await startBatchDownloadFor(
      batchState.retryable,
      'batch-retry-btn',
      batchState.retryAccountId || batchState.downloadAccountId || batchState.accountId || state.activeAccountId
    );
  } finally {
    batchState.retrying = false;
  }
}

function pollBatchDownload(batchId, items, accountId = batchState.downloadAccountId, contextId = batchState.downloadContextId) {
  if (batchState.downloadPoll) clearInterval(batchState.downloadPoll);
  batchState.downloadPoll = null;
  const fillEl = document.getElementById('batch-download-progress-fill');
  const percentEl = document.getElementById('batch-download-progress-percent');
  const textEl = document.getElementById('batch-download-progress-text');
  const detailEl = document.getElementById('batch-download-progress-detail');
  const itemsEl = document.getElementById('batch-download-items');

  if (itemsEl) {
    itemsEl.innerHTML = '';
    items.forEach(item => {
      const row = document.createElement('div');
      row.className = 'batch-download-row';
      row.id = `batch-dl-row-${item.appId}`;
      row.innerHTML = `
        <div class="batch-download-row-head">
          <span class="batch-status-name">${batchEscapeHtml(item.name)}</span>
          <code class="batch-status-id">${item.appId}</code>
          <span class="batch-status-label" id="batch-dl-label-${item.appId}">${batchText('batch_download_status_queued')}</span>
        </div>
        <div class="dl-progress-bar-bg slim">
          <div id="batch-dl-fill-${item.appId}" class="dl-progress-bar-fill" style="width:0%"></div>
        </div>
        <div class="batch-download-row-foot">
          <span id="batch-dl-detail-${item.appId}" class="text-secondary">—</span>
          <button id="batch-dl-skip-${item.appId}" class="btn btn-outline btn-sm" style="display:none" onclick="skipBatchItem(${item.appId})">⏭ ${batchText('batch_skip_btn')}</button>
          <button id="batch-dl-open-${item.appId}" class="btn btn-outline btn-sm" style="display:none" onclick="openOutputFolder('')">📂 ${batchText('open_folder_btn')}</button>
        </div>
      `;
      itemsEl.appendChild(row);
    });
  }

  let pollId = null;
  const stopPolling = () => {
    if (pollId) clearInterval(pollId);
    if (batchState.downloadPoll === pollId) batchState.downloadPoll = null;
  };
  pollId = setInterval(async () => {
    try {
      const res = await fetch(`/api/batch/download/status?batchId=${batchId}`);
      const job = await res.json();
      if (contextId !== batchState.downloadContextId) {
        stopPolling();
        return;
      }
      if (!job.id) {
        stopPolling();
        return;
      }
      if (job.accountId) batchState.downloadAccountId = job.accountId;
      if (job.accountEmail) batchState.downloadAccountEmail = job.accountEmail;
      updateBatchAccountContextLabels();

      const pct = Math.min(100, Math.max(0, job.progress || 0));
      if (fillEl) fillEl.style.width = `${pct}%`;
      if (percentEl) percentEl.textContent = `${pct.toFixed(1)}%`;
      if (textEl) {
        let summary = batchText('batch_download_progress_done', {
          done: job.completedCount || 0,
          total: job.total || 0,
          errors: job.errors || 0
        });
        if (job.skipped) {
          summary += ' ' + batchText('batch_download_skipped_count', { skipped: job.skipped });
        }
        textEl.textContent = summary;
      }

      (job.items || []).forEach(item => {
        const labelEl = document.getElementById(`batch-dl-label-${item.appId}`);
        const fill = document.getElementById(`batch-dl-fill-${item.appId}`);
        const detail = document.getElementById(`batch-dl-detail-${item.appId}`);
        const openBtn = document.getElementById(`batch-dl-open-${item.appId}`);
        const skipBtn = document.getElementById(`batch-dl-skip-${item.appId}`);

        // "Skip" is offered while the item is still doing something — it is
        // the way out when an app hangs below the automatic timeouts.
        if (skipBtn) {
          const busy = item.status === 'queued' || item.status === 'purchasing' ||
            item.status === 'downloading' || item.status === 'patching';
          skipBtn.style.display = busy ? 'inline-flex' : 'none';
        }

        const statusKey = `batch_download_status_${item.status}`;
        if (labelEl) labelEl.textContent = getDict()[statusKey] || item.status;
        if (fill) fill.style.width = `${Math.min(100, item.progress || 0)}%`;
        if (detail) {
          let detailText;
          if (item.status === 'error' || item.status === 'stalled' || item.status === 'skipped') {
            detailText = item.error || '';
          } else if (item.totalBytes > 0) {
            const sizePart = `${formatBytes(item.bytesRead || 0)} / ${formatBytes(item.totalBytes)}`;
            detailText = item.outputPath ? `${sizePart} · ${item.outputPath}` : sizePart;
          } else {
            detailText = item.outputPath || '';
          }
          // Surface a hang early instead of waiting for the watchdog: while
          // an item is downloading, stalledFor counts the seconds that passed
          // without a single new byte.
          if (item.status === 'downloading' && (item.stalledFor || 0) >= 10) {
            detailText += (detailText ? ' · ' : '') +
              batchText('batch_stalled_hint', { sec: Math.round(item.stalledFor) });
          }
          detail.textContent = detailText;
          if (item.warning && !detail.querySelector('.batch-dl-warning')) {
            const warn = document.createElement('div');
            warn.className = 'batch-dl-warning';
            warn.textContent = '⚠️ ' + localizeJobWarning(item.warning);
            detail.appendChild(warn);
          }
        }

        if (item.status === 'completed') {
          if (openBtn) {
            openBtn.style.display = 'inline-flex';
            openBtn.setAttribute('onclick', `openOutputFolder('${(item.outputPath || '').replace(/\\/g, '\\\\').replace(/'/g, "\\'")}')`);
          }
          if (!batchState.addedToHistory.has(item.appId)) {
            batchState.addedToHistory.add(item.appId);
            addToHistory({
              appName: item.name,
              bundleId: '',
              version: '',
              outputPath: item.outputPath,
              bytes: item.totalBytes || item.bytesRead || 0,
              date: new Date().toLocaleString()
            });
          }
        }

        // Feed the Downloads tab / badge via the per-app job, and drop the
        // entry once its job reaches a terminal state.
        if (item.jobId) {
          if (item.status === 'completed' || item.status === 'error' ||
              item.status === 'stalled' || item.status === 'skipped') {
            state.activeDownloads.delete(item.jobId);
          } else {
            state.activeDownloads.set(item.jobId, {
              id: item.jobId,
              appName: item.name,
              bundleId: '',
              appId: item.appId,
              version: '',
              progress: item.progress || 0,
              bytesRead: item.bytesRead || 0,
              totalBytes: item.totalBytes || 0,
              speed: '',
              status: item.status,
              error: item.error || '',
              outputPath: item.outputPath || '',
              createdAt: Date.now() / 1000
            });
          }
          updateDownloadsBadge();
          renderActiveDownloadsTab();
        }
      });

      if (job.status === 'completed') {
        stopPolling();
        showToast(batchText('batch_download_done_title'), 'success');

        // Queue everything that did not make it through so the user can retry
        // just those apps without touching the successful ones.
        batchState.retryable = (job.items || []).filter(isBatchRetryable)
          .map(i => ({ appId: i.appId, name: i.name, versionId: i.versionId || '' }));
        batchState.retryAccountId = accountId || batchState.downloadAccountId;
        batchState.retryAccountEmail = job.accountEmail || batchState.downloadAccountEmail || '';
        showBatchRetry(batchState.retryable.length);
      }
    } catch (err) {
      console.error('Batch download poll error:', err);
    }
  }, 500);
  batchState.downloadPoll = pollId;
}

// ==========================================
// Install .IPA to a connected iOS device
// ==========================================

const installState = {
  devices: [],
  // The chosen device, kept here instead of in the DOM: the cards and the select
  // are two views of the same choice, and the list repaints every few seconds.
  selectedUDID: '',
  // The Wi-Fi switch panel opened from a card, plus the last answer it got.
  // The cards are rebuilt from the device list every five seconds, so without
  // this the panel disappeared right after it was opened — sometimes between
  // the click and the answer.
  wifiPanel: null,
  toolsAvailable: false,
  tools: [],
  network: null,
  // hostOS and the shim status decide whether the install tab offers to turn
  // Wi-Fi discovery on: on macOS that needs one administrator prompt.
  hostOS: '',
  netmuxd: null,
  listError: '',
  currentJobId: null,
  pairJobId: null,
  pairModalUDID: '',
  pairPollTimer: null
};

let installPollTimer = null;

let installDevicesTimer = null;
let installDevicesInFlight = false;

// A Wi-Fi device shows up minutes after the tab was opened and can drop off the
// network at any moment, so the list refreshes itself while the tab is visible.
function startInstallDevicesPolling() {
  if (installDevicesTimer) return;
  installDevicesTimer = setInterval(() => refreshInstallDevices(true), 5000);
}

function stopInstallDevicesPolling() {
  if (installDevicesTimer) {
    clearInterval(installDevicesTimer);
    installDevicesTimer = null;
  }
}

async function refreshInstallDevices(quiet) {
  const loading = document.getElementById('install-devices-loading');
  const empty = document.getElementById('install-devices-empty');
  const list = document.getElementById('install-devices-list');

  // A background poll must not stack up behind a slow mDNS scan.
  if (installDevicesInFlight) return;

  // The quiet refresh keeps the current cards on screen: wiping them every five
  // seconds would make the selected device blink.
  const first = shouldShowDeviceSpinner(quiet);
  if (first) {
    if (loading) loading.style.display = 'block';
    if (empty) empty.style.display = 'none';
    if (list) list.innerHTML = '';
  }

  installDevicesInFlight = true;

  try {
    const res = await fetch('/api/install/devices');
    const data = await res.json();
    if (loading) loading.style.display = 'none';

    if (!data.success) {
      if (!quiet) showToast(data.message || batchText('install_devices_refresh_error'), 'error');
      if (!installState.devices.length && empty) empty.style.display = 'block';
      return;
    }

    installState.devices = data.devices || [];
    installState.toolsAvailable = !!data.toolsAvailable;
    installState.tools = data.tools || [];
    installState.network = data.network || null;
    installState.hostOS = data.hostOS || '';
    installState.netmuxd = data.netmuxd || null;
    installState.listError = data.listError || '';
    renderInstallDriverStatus(data.driver);
    renderInstallDevices();
  } catch (err) {
    if (loading) loading.style.display = 'none';
    if (!installState.devices.length && empty) empty.style.display = 'block';
    if (!quiet) showToast(batchText('install_devices_refresh_error'), 'error');
  } finally {
    installDevicesInFlight = false;
  }
}

// The banner above the list: without the discovery shim a phone on iOS 17+ is
// simply missing from the list, and nothing on the tab said why.
function renderNetmuxdNotice() {
  const notice = document.getElementById('install-netmuxd-notice');
  if (!notice) return;

  const netmuxd = installState.netmuxd || null;
  const mac = (installState.hostOS || '') === 'darwin';
  const devices = installState.devices || [];
  // A device the Apple service already lists over Wi-Fi is proof the shim is
  // not needed: the banner is a hint for a list that came up empty, not a
  // verdict about a working set-up.
  // A set-top box that Xcode found proves nothing about the shim: it is listed by
  // devicectl, not by the local tools.
  const visibleOverWiFi = devices.some(dev => !dev.coreDevice && (dev.wireless !== undefined ? !!dev.wireless : !!dev.network));
  const show = mac && !!netmuxd && !!netmuxd.available && !netmuxd.running && !visibleOverWiFi;
  notice.style.display = show ? 'flex' : 'none';
}

// Turning it on asks for the administrator password once; the list is refreshed
// afterwards so the phone appears without a manual reload.
async function enableNetmuxdFromInstall(button) {
  const original = button ? button.textContent : '';

  if (button) {
    button.disabled = true;
    button.textContent = '⏳ ' + batchText('install_netmuxd_starting');
  }

  try {
    const res = await fetch('/api/install/netmuxd/start', { method: 'POST' });
    const data = await res.json().catch(() => ({}));

    if (data.error) {
      showToast(batchText('install_netmuxd_failed') + ': ' + data.error, 'error');
    } else {
      showToast(batchText('install_netmuxd_started'), 'success');
    }
  } catch (err) {
    showToast(batchText('install_netmuxd_failed'), 'error');
  } finally {
    if (button) {
      button.disabled = false;
      button.textContent = original;
    }
  }

  await refreshInstallDevices(true);
}

// The spinner is for the first load and for an explicit refresh only.
function shouldShowDeviceSpinner(quiet) {
  return !quiet || !(installState.devices && installState.devices.length);
}

// Device cards, the device selector and the network hints, all drawn from the
// cached device list so a language switch can repaint them without refetching.
function renderInstallDevices() {
  const devices = installState.devices || [];
  const list = document.getElementById('install-devices-list');
  const select = document.getElementById('install-device-select');
  const empty = document.getElementById('install-devices-empty');
  const warning = document.getElementById('install-tools-warning');
  const warningText = document.getElementById('install-tools-warning-text');
  const networkHint = document.getElementById('install-network-hint');
  const networkMissing = document.getElementById('install-network-missing');

  renderNetmuxdNotice();

  // The four steps are the whole Wi-Fi setup, so they stay next to the device
  // list all the time: a short reminder is cheaper than opening the diagnostic
  // panel every time a phone is added, and it costs one small block.
  const wifiSteps = document.getElementById('install-wifi-steps');
  if (wifiSteps) wifiSteps.style.display = 'block';

  const networkTools = installState.network || null;
  const pairToolMissing = !!(networkTools && networkTools.pairTool && networkTools.pairTool.found === false);

  if (networkHint) networkHint.style.display = 'block';
  if (networkMissing) networkMissing.style.display = pairToolMissing ? 'flex' : 'none';

  // Refresh the device selector while preserving the prior selection. The choice
  // lives in installState, not in the select: reading it back from the DOM is
  // what used to throw away a device picked on the right-hand side.
  const previous = installState.selectedUDID;
  if (select) {
    select.innerHTML = '';
    const placeholder = document.createElement('option');
    placeholder.value = '';
    placeholder.textContent = batchText('install_device_select_placeholder');
    select.appendChild(placeholder);
    devices.forEach(dev => {
      const opt = document.createElement('option');
      opt.value = dev.udid;
      const label = dev.modelName || dev.name || dev.udid;
      const parts = [label];
      if (dev.productVersion) parts.push(dev.platform === 'tvos' ? `tvOS ${dev.productVersion}` : `iOS ${dev.productVersion}`);
      if (dev.name && dev.name !== dev.modelName) parts.push(dev.name);
      parts.push(...deviceTransports(dev));
      opt.textContent = parts.join(' · ');
      select.appendChild(opt);
    });
    if (previous && devices.some(d => d.udid === previous)) {
      select.value = previous;
    } else {
      // A device that was unplugged or dropped off the network cannot stay
      // selected, otherwise the form would install to a phone that is gone.
      select.value = '';
      installState.selectedUDID = '';
    }
    select.setAttribute('data-udid', select.value);
    // Assigned as a property so a repaint cannot stack duplicate listeners.
    select.onchange = () => selectInstallDevice(select.value);
  }

  // A panel belongs to one device: when the phone is unplugged or drops off the
  // network its panel is dropped with it instead of pointing at nothing.
  if (installState.wifiPanel && !devices.some(dev => dev.udid === installState.wifiPanel.udid)) {
    installState.wifiPanel = null;
  }

  if (list) {
    list.innerHTML = '';
    devices.forEach(dev => {
      const card = document.createElement('div');
      card.className = 'install-device-card' + (installState.selectedUDID === dev.udid ? ' selected' : '');
      card.setAttribute('data-udid', dev.udid);
      const label = dev.modelName || dev.name || batchText('install_device_select_placeholder');
      const nameSuffix = dev.name && dev.name !== dev.modelName ? dev.name : '';
      const version = dev.productVersion || '';
      const versionLabel = version ? (dev.platform === 'tvos' ? `tvOS ${version}` : `iOS ${version}`) : '';

      // The transports sit side by side - a phone on a cable and in the same
      // Wi-Fi carries both badges - while the pairing state keeps its own line.
      const transportBadges = deviceTransports(dev)
        .map(transport => `<span class="install-device-badge">${batchEscapeHtml(transport)}</span>`)
        .join('');
      const wireless = dev.wireless !== undefined ? !!dev.wireless : !!dev.network;
      let statusBadges = '';
      if (wireless || !dev.paired) {
        // A set-top box that exists only because it advertises itself has no
        // CoreDevice record yet: "pairing needed" would read the same as a
        // phone, while this card waits for the pairing that creates the record.
        const waitingForCoreDevice = !dev.paired && dev.coreDevice && dev.coreDeviceState === 'pairing';
        const badgeLabel = waitingForCoreDevice
          ? batchText('install_pair_pending_coredevice')
          : (dev.paired ? batchText('install_pair_paired') : batchText('install_pair_needed'));
        statusBadges = `<span class="install-device-badge ${dev.paired ? 'is_ok' : 'is_warn'}">${batchEscapeHtml(badgeLabel)}</span>`;
      }

      // The card is a full-width row now, so the identity stays on the left and
      // the state (badges, charge) and the buttons sit on the right. Markup follows
      // that split: wrapping everything in one meta block left half the row empty.
      card.innerHTML = `
        <div class="install-device-icon">${dev.platform === 'tvos' ? '📺' : '📱'}</div>
        <div class="install-device-meta">
          <div class="install-device-name">${batchEscapeHtml(label)}${nameSuffix ? ` <span class="install-device-model">${batchEscapeHtml(nameSuffix)}</span>` : ''}</div>
          <div class="install-device-udid">${batchEscapeHtml(dev.udid)}</div>
          <div class="install-device-detail">
            ${batchEscapeHtml(versionLabel)}
            ${dev.modelName && dev.modelName !== dev.name ? ` · ${batchEscapeHtml(dev.modelName)}` : ''}
          </div>
          <div class="install-device-actions">
            ${!dev.paired ? `<button type="button" class="btn btn-outline btn-sm install-pair-btn">🔗 <span>${batchEscapeHtml(batchText('install_pair_btn'))}</span></button>` : ''}
            ${dev.coreDevice ? '' : `<button type="button" class="btn btn-outline btn-sm install-wifi-btn">📶 <span>${batchEscapeHtml(batchText('install_wifi_btn'))}</span></button>`}
          </div>
        </div>
        <div class="install-device-side">
          <div class="install-device-badges">
            <div class="install-device-transports">${transportBadges}</div>
            ${statusBadges}
          </div>
          ${installBatteryLine(dev)}
        </div>
        ${installBatteryWarning(dev)}
        ${wireless ? `<div class="install-device-note">💡 ${batchEscapeHtml(batchText('install_network_keep_awake'))}</div>` : ''}
      `;
      const pairButton = card.querySelector('.install-pair-btn');
      if (pairButton) {
        pairButton.addEventListener('click', (event) => {
          event.stopPropagation();
          openPairModal(dev.udid);
        });
      }
      const wifiButton = card.querySelector('.install-wifi-btn');
      if (wifiButton) {
        wifiButton.addEventListener('click', (event) => {
          event.stopPropagation();
          openWifiSyncing(card, dev.udid);
        });
      }
      card.addEventListener('click', () => selectInstallDevice(dev.udid));
      list.appendChild(card);

      // The list is repainted every five seconds; a panel the user just opened
      // has to come back with its card instead of vanishing under the cursor.
      if (installState.wifiPanel && installState.wifiPanel.udid === dev.udid) {
        openWifiPanel(card, dev.udid, installState.wifiPanel.data);
      }
    });
  }

  if (empty) empty.style.display = devices.length === 0 ? 'block' : 'none';

  renderInstallNetworkIssue(devices);

  if (warning && warningText) {
    if (installState.toolsAvailable) {
      warning.style.display = 'none';
    } else {
      warning.style.display = 'flex';
      warningText.textContent = batchText('install_tools_missing_desc');
    }
  }
}

// The battery line explains why a phone keeps dropping off Wi-Fi: a phone on a
// charger survives a locked screen, one that is running out of charge does not.
function installBatteryLine(device) {
  const percent = Number(device.batteryPercent) || 0;
  if (percent <= 0) return '';

  const state = batchText(device.onPower ? 'install_battery_on_power' : 'install_battery_on_battery');
  const low = !device.onPower && percent <= 20;

  return `<div class="install-device-battery${low ? ' is_low' : ''}">🔋 ${percent} % · ${batchEscapeHtml(state)}</div>`;
}

// A phone on a low battery is minutes away from Low Power Mode, which locks the
// screen sooner and takes it off the network, so the warning is only for a
// network device that is not being charged.
function installBatteryWarning(device) {
  const percent = Number(device.batteryPercent) || 0;
  if (!device.network || device.onPower || percent <= 0 || percent > 20) return '';

  return `<div class="install-device-warning">⚠️ ${batchEscapeHtml(batchText('install_battery_low', { percent }))}</div>`;
}

// selectInstallDevice keeps every view of the choice in step: the cards on the
// left, the selector on the right and the state the form reads. Both columns
// write through here, so picking a phone on one side no longer undoes the other.
function selectInstallDevice(udid) {
  const known = (installState.devices || []).some(dev => dev.udid === udid);
  installState.selectedUDID = known ? udid : '';

  const select = document.getElementById('install-device-select');
  if (select) {
    select.value = installState.selectedUDID;
    select.setAttribute('data-udid', installState.selectedUDID);
  }

  const list = document.getElementById('install-devices-list');
  const cards = list && list.children ? Array.prototype.slice.call(list.children) : [];
  cards.forEach(card => {
    const matches = !!installState.selectedUDID &&
      card.getAttribute('data-udid') === installState.selectedUDID;
    card.classList.toggle('selected', matches);
  });
}

// renderInstallNetworkIssue explains the most common reason the Wi-Fi list is
// empty - a build without the network switch or an error from idevice_id - and
// keeps the diagnostics button reachable in every "no network device" case.
function renderInstallNetworkIssue(devices) {
  const issue = document.getElementById('install-network-issue');
  const issueText = document.getElementById('install-network-issue-text');
  if (!issue) return;

  // `network` selects the transport for installs; a merged USB + Wi-Fi phone
  // keeps that false so installs prefer USB, while `wireless` still records that
  // Wi-Fi discovery succeeded and should suppress the empty-network notice.
  const hasNetworkDevice = (devices || []).some(dev => dev.network || dev.wireless);
  const network = installState.network || null;
  const listSupported = !(network && network.listSupported === false);
  const listError = installState.listError || (network && network.listError) || '';

  if (hasNetworkDevice) {
    issue.style.display = 'none';
    return;
  }

  issue.style.display = 'flex';

  if (issueText) {
    if (!listSupported) {
      issueText.textContent = batchText('install_network_flag_missing');
    } else if (listError) {
      issueText.textContent = listError;
    } else {
      issueText.textContent = batchText('install_network_none_found_desc');
    }
  }
}

// toggleNetmuxd starts or stops the shim that makes newer iOS devices visible.
// openWifiSyncing asks the phone for its Wi-Fi switch. The value lives on the
// device, not in the GUI: iTunes writes it when its checkbox is ticked, and the
// tools reach the phone over the network only once it is on.
async function openWifiSyncing(card, udid) {
  // A second click on the same device closes the panel. It has to be possible:
  // the panel now survives repaints, so it would otherwise stay open forever.
  if (installState.wifiPanel && installState.wifiPanel.udid === udid) {
    installState.wifiPanel = null;
    const opened = card.querySelector('.install-wifi-panel');
    if (opened) opened.remove();
    return;
  }

  installState.wifiPanel = { udid, data: null };
  const panel = openWifiPanel(card, udid, null);
  if (!panel) return;

  try {
    const res = await fetch('/api/install/wifi-connections?udid=' + encodeURIComponent(udid));
    const data = await res.json().catch(() => ({}));
    drawWifiPanel(udid, data, panel);
  } catch (err) {
    drawWifiPanel(udid, { error: String((err && err.message) || err) }, panel);
  }
}

// openWifiPanel draws the panel inside the card's identity column, or only
// reports the loading line when there is no answer yet.
function openWifiPanel(card, udid, data) {
  const meta = card.querySelector('.install-device-meta');
  if (!meta) return null;

  let panel = card.querySelector('.install-wifi-panel');
  if (!panel) {
    panel = document.createElement('div');
    panel.className = 'install-device-note install-wifi-panel';
    meta.appendChild(panel);
  }

  if (data) {
    renderWifiSyncing(panel, udid, data);
  } else {
    panel.textContent = '⏳ ' + batchText('install_wifi_loading');
  }

  return panel;
}

// drawWifiPanel stores the answer and paints it on whichever card is on screen
// now: the fetch can outlive the card it was started from.
function drawWifiPanel(udid, data, panel) {
  installState.wifiPanel = { udid, data };

  const card = findInstallCard(udid);
  if (card) {
    openWifiPanel(card, udid, data);
    return;
  }
  if (panel) renderWifiSyncing(panel, udid, data);
}

// findInstallCard looks the device up in the list that is drawn on screen.
function findInstallCard(udid) {
  const list = document.getElementById('install-devices-list');
  if (!list) return null;
  const cards = list.children || [];
  for (const card of cards) {
    if (card.getAttribute && card.getAttribute('data-udid') === udid) return card;
  }
  return null;
}

// renderWifiSyncing draws the state line and the button that flips it.
function renderWifiSyncing(panel, udid, data) {
  panel.innerHTML = '';

  const close = document.createElement('button');
  close.type = 'button';
  close.className = 'btn btn-outline btn-sm install-wifi-close';
  close.textContent = '✕';
  close.title = batchText('close_btn');
  close.setAttribute('aria-label', batchText('close_btn'));
  close.addEventListener('click', (event) => {
    event.stopPropagation();
    installState.wifiPanel = null;
    panel.remove();
  });

  if (data.error) {
    const state = document.createElement('div');
    state.textContent = '⚠️ ' + batchText('install_wifi_failed') + ': ' + data.error;
    panel.appendChild(state);
    panel.appendChild(close);
    return;
  }

  const state = document.createElement('div');
  state.textContent = (data.enabled ? '✅ ' : '• ')
    + batchText(data.enabled ? 'install_wifi_state_on' : 'install_wifi_state_off');
  panel.appendChild(state);

  const hint = document.createElement('div');
  hint.className = 'install-wifi-hint';
  hint.textContent = batchText('install_wifi_hint');
  panel.appendChild(hint);

  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'btn btn-outline btn-sm';
  button.setAttribute('data-action', data.enabled ? 'wifi-connections-disable' : 'wifi-connections-enable');
  button.textContent = batchText(data.enabled ? 'install_wifi_disable' : 'install_wifi_enable');
  button.addEventListener('click', async (event) => {
    event.stopPropagation();
    button.disabled = true;

    try {
      const res = await fetch('/api/install/wifi-connections', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ udid, enabled: !data.enabled }),
      });
      const answer = await res.json().catch(() => ({}));
      // Stored as well: the cards may be rebuilt before the next repaint and the
      // panel has to come back with the new state, not with the old one.
      installState.wifiPanel = { udid, data: answer };
      renderWifiSyncing(panel, udid, answer);

      if (answer.error) {
        showToast(batchText('install_wifi_failed') + ': ' + answer.error, 'error');
      } else {
        showToast(batchText(answer.enabled ? 'install_wifi_state_on' : 'install_wifi_state_off'), 'success');
      }
    } catch (err) {
      showToast(batchText('install_wifi_failed'), 'error');
      button.disabled = false;
    }
  });

  panel.appendChild(button);
  panel.appendChild(close);
}

async function toggleNetmuxd(button, start) {
  const original = button ? button.textContent : '';

  if (button) {
    button.disabled = true;
    button.textContent = '⏳ ' + batchText(start ? 'install_netmuxd_starting' : 'install_netmuxd_stopping');
  }

  try {
    const res = await fetch(`/api/install/netmuxd/${start ? 'start' : 'stop'}`, { method: 'POST' });
    const data = await res.json().catch(() => ({}));

    if (data.error) {
      showToast(batchText('install_netmuxd_failed') + ': ' + data.error, 'error');
    } else {
      showToast(batchText(start ? 'install_netmuxd_started' : 'install_netmuxd_stopped'), 'success');
    }
  } catch (err) {
    showToast(batchText('install_netmuxd_failed'), 'error');
  } finally {
    if (button) {
      button.disabled = false;
      button.textContent = original;
    }
  }

  await runWifiDebug();
  await refreshInstallDevices(true);
}

// restartWifiService asks the backend to stop and start Apple's mux service. The
// elevation prompt comes from Windows itself, so the button is only a trigger.
async function restartWifiService(button) {
  const original = button ? button.textContent : '';

  if (button) {
    button.disabled = true;
    button.textContent = '⏳ ' + batchText('install_wifi_service_restart_running');
  }

  try {
    const res = await fetch('/api/install/wifi-service/restart', { method: 'POST' });
    const data = await res.json().catch(() => ({}));

    if (data.success) {
      showToast(batchText('install_wifi_service_restart_ok'), 'success');
    } else {
      showToast(batchText('install_wifi_service_restart_fail'), 'error');
    }
  } catch (err) {
    showToast(batchText('install_wifi_service_restart_fail'), 'error');
  } finally {
    if (button) {
      button.disabled = false;
      button.textContent = original;
    }
  }

  await runWifiDebug();
  await refreshInstallDevices(true);
}

// ---------- Wi-Fi diagnostics ----------

async function toggleWifiDebug() {
  const panel = document.getElementById('install-wifi-debug');
  if (!panel) return;

  const visible = panel.style.display === 'block';
  panel.style.display = visible ? 'none' : 'block';

  if (!visible) await runWifiDebug();
}

async function runWifiDebug() {
  const body = document.getElementById('install-wifi-debug-body');
  if (!body) return;

  body.textContent = batchText('install_wifi_debug_loading');

  try {
    const res = await fetch('/api/install/wifi-debug');
    const report = await res.json();
    renderWifiDebug(report);
  } catch (err) {
    body.textContent = batchText('install_wifi_debug_failed');
  }
}

// renderWifiDebug paints the server report: the five checks with their result,
// the raw idevice_id output and the per-device pairing answers, plus the steps
// worth trying on this operating system.
function renderWifiDebug(report) {
  const body = document.getElementById('install-wifi-debug-body');
  if (!body) return;

  body.innerHTML = '';

  // netmuxd: Apple's service ignores the "-supportsRP" form newer iPhones
  // advertise, the bundled shim discovers those devices itself and proxies
  // everything else to Apple, so iTunes keeps working.
  const netmuxd = report.netmuxd || null;
  // The shim ships in the Windows and macOS archives; a missing binary there is
  // worth mentioning once.
  if (netmuxd && !netmuxd.available && !netmuxd.running && ['windows', 'darwin'].includes(report.hostOS || '')) {
    const missing = document.createElement('div');
    missing.className = 'install-device-note';
    missing.textContent = batchText('install_netmuxd_missing');
    body.appendChild(missing);
  }

  if (netmuxd && (netmuxd.available || netmuxd.running)) {
    const row = document.createElement('div');
    row.className = 'wifi-debug-service';

    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'btn btn-outline btn-sm';
    button.setAttribute('data-action', netmuxd.running ? 'netmuxd-stop' : 'netmuxd-start');
    button.textContent = (netmuxd.running ? '⏹ ' : '▶ ') + batchText(netmuxd.running ? 'install_netmuxd_stop' : 'install_netmuxd_start');
    button.addEventListener('click', () => toggleNetmuxd(button, !netmuxd.running));
    row.appendChild(button);

    const hint = document.createElement('span');
    hint.className = 'wifi-debug-service-hint';
    // Two readable states instead of a bare hint: "running on port 61000" told
    // nothing to someone whose phone was simply not listed.
    const state = netmuxd.running
      ? `${batchText('install_netmuxd_running')} (127.0.0.1:${netmuxd.port}).`
      : `${batchText('install_netmuxd_state_stopped')}.`;
    hint.textContent = `${state} ${batchText('install_netmuxd_hint')}`;
    row.appendChild(hint);

    body.appendChild(row);

    if (netmuxd.log) {
      const log = document.createElement('pre');
      log.className = 'wifi-debug-raw';
      log.textContent = `${batchText('wifi_debug_netmuxd_log')}:\n${netmuxd.log}`;
      body.appendChild(log);
    }
  }

  // The service that does the discovery sometimes forgets an unlocked phone; a
  // restart brings it back without a trip to services.msc.
  if ((report.hostOS || '') === 'windows') {
    const tools = document.createElement('div');
    tools.className = 'wifi-debug-service';

    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'btn btn-outline btn-sm';
    button.setAttribute('data-action', 'wifi-service-restart');
    button.textContent = '🔄 ' + batchText('install_wifi_service_restart');
    button.addEventListener('click', () => restartWifiService(button));
    tools.appendChild(button);

    const hint = document.createElement('span');
    hint.className = 'wifi-debug-service-hint';
    hint.textContent = batchText('install_wifi_service_restart_hint');
    tools.appendChild(hint);

    body.appendChild(tools);
  }

  // The verdict comes first: the checklist below explains the state, this line
  // says what to do about it.
  const verdict = report.verdict || null;
  if (verdict && verdict.id) {
    const box = document.createElement('div');
    box.className = 'wifi-debug-verdict is_' + (verdict.id === 'wifi_verdict_ok' ? 'ok' : 'warn');
    box.textContent = batchText(verdict.id);
    if (verdict.detail) {
      const detail = document.createElement('code');
      detail.className = 'wifi-debug-detail';
      detail.textContent = String(verdict.detail);
      box.appendChild(detail);
    }
    body.appendChild(box);
  }

  const checks = Array.isArray(report.checks) ? report.checks : [];
  checks.forEach(check => {
    const row = document.createElement('div');
    row.className = 'wifi-debug-check ' + (check.informational ? 'is_info' : (check.ok ? 'is_ok' : 'is_warn'));

    const icon = document.createElement('span');
    icon.className = 'wifi-debug-icon';
    icon.textContent = check.informational ? 'ℹ️' : (check.ok ? '✅' : '⚠️');
    row.appendChild(icon);

    const text = document.createElement('div');
    const title = document.createElement('div');
    title.className = 'wifi-debug-title';
    title.textContent = batchText(check.labelKey || check.id);
    text.appendChild(title);

    if (check.detail) {
      const detail = document.createElement('code');
      detail.className = 'wifi-debug-detail';
      detail.textContent = String(check.detail);
      text.appendChild(detail);
    }
    if (check.informational) {
      const note = document.createElement('div');
      note.className = 'wifi-debug-note';
      note.textContent = batchText(check.infoKey || 'wifi_check_linux_netmuxd_info');
      text.appendChild(note);
    }

    row.appendChild(text);
    body.appendChild(row);
  });

  const raw = [];
  if (report.listCommand) raw.push(`${batchText('wifi_debug_command')}: ${report.listCommand}`);
  if (report.browseCommand) raw.push(`${batchText('wifi_debug_command')}: ${report.browseCommand}`);
  if (report.browseOutput) raw.push(`${batchText('wifi_debug_browse')}:\n${report.browseOutput}`);
  if (Array.isArray(report.advertisements) && report.advertisements.length) {
    const lines = report.advertisements.map(advert => {
      const instance = advert.instance || String(advert);
      // The UDID is what the pairing record here says this phone is; without it
      // the phone announces itself to a computer that cannot answer.
      const paired = advert.udid ? ` → ${advert.udid}` : ` → ${batchText('wifi_debug_advert_unpaired')}`;
      if (advert.remotePairing) {
        const version = advert.protocolVersion ? ' ' + advert.protocolVersion : '';
        return `${instance} — ${batchText('wifi_debug_advert_rp')}${version}${paired}`;
      }
      return `${instance} — ${batchText('wifi_debug_advert_classic')}${paired}`;
    });
    raw.push(`${batchText('wifi_debug_advertisements')}:\n${lines.join('\n')}`);
  }
  // A set-top box waiting for a CoreDevice pairing is advertised before
  // devicectl knows it: this line is where it shows up first.
  if (report.pairableCommand) raw.push(`${batchText('wifi_debug_command')}: ${report.pairableCommand}`);
  if (Array.isArray(report.pairable) && report.pairable.length) {
    raw.push(`${batchText('wifi_debug_pairable')}:\n${report.pairable.join('\n')}`);
  }
  if (report.lookupCommand) raw.push(`${batchText('wifi_debug_command')}: ${report.lookupCommand}`);
  if (report.lookupOutput) raw.push(`${batchText('wifi_debug_resolve')}:\n${report.lookupOutput}`);
  if (report.addressCommand) raw.push(`${batchText('wifi_debug_command')}: ${report.addressCommand}`);
  if (report.addressOutput) raw.push(`${batchText('wifi_debug_address')}:\n${report.addressOutput}`);
  if (report.toolDebug) raw.push(`${batchText('wifi_debug_tool_log')}:\n${report.toolDebug}`);
  // CoreDevice is a separate stack: an Apple TV is listed by devicectl, so its
  // command and output belong in the same report rather than in a second panel.
  if (report.coreDevice && report.coreDevice.command) {
    raw.push(`${batchText('wifi_debug_command')}: ${report.coreDevice.command}`);
  }
  if (report.coreDevice && report.coreDevice.output) {
    raw.push(`${batchText('wifi_debug_coredevice_log')}:\n${report.coreDevice.output}`);
  }
  if (report.localList) raw.push(`${batchText('wifi_debug_local_list')}:\n${report.localList}`);
  if (Array.isArray(report.attempts) && report.attempts.length) raw.push(`${batchText('wifi_debug_attempts')}: ${report.attempts.join(', ')}`);
  if (report.listOutput) raw.push(`${batchText('wifi_debug_output')}:
${report.listOutput}`);
  if (report.listError) raw.push(`${batchText('wifi_debug_error')}:
${report.listError}`);

  (report.devices || []).forEach(device => {
    raw.push(`\n${device.udid} (${device.paired ? batchText('install_pair_paired') : batchText('install_pair_needed')})`);
    if (device.pairOutput) raw.push(device.pairOutput);
    if (device.infoOutput) raw.push(device.infoOutput);
  });

  const tools = report.tools || {};
  const toolLines = Object.keys(tools).map(name => `${name}: ${tools[name] || batchText('wifi_debug_tool_missing')}`);
  if (toolLines.length) raw.push(`\n${batchText('wifi_debug_tools')}:\n${toolLines.join('\n')}`);

  if (raw.length) {
    const pre = document.createElement('pre');
    pre.className = 'wifi-debug-raw';
    pre.textContent = raw.join('\n');
    body.appendChild(pre);
  }

  // The checklist follows the chain that has to work: the tooling and the
  // network, the phone's screen and power, then its own Wi-Fi switch.
  const hints = [
    'wifi_hint_unlock',
    'wifi_hint_ios',
    'wifi_hint_network',
    'wifi_hint_service',
    `wifi_hint_${report.hostOS || 'linux'}`,
  ];
  const list = document.createElement('ul');
  list.className = 'wifi-debug-hints';
  hints.forEach(key => {
    const text = batchText(key);
    if (!text || text === key) return;

    const item = document.createElement('li');
    item.textContent = text;
    list.appendChild(item);
  });

  if (list.children.length) body.appendChild(list);
}

// ---------- Wi-Fi pairing (Apple TV / network devices) ----------

function installDeviceByUDID(udid) {
  return (installState.devices || []).find(d => d.udid === udid) || null;
}

function setPairModalStatus(text, isError) {
  const status = document.getElementById('pair-modal-status');
  if (!status) return;
  status.textContent = text || '';
  status.classList.toggle('is_error', !!isError);
}

// The pairing dialog is answered in two pieces: a locale key, and the finished
// Russian sentence the backend keeps for anything reading the API. The key wins,
// so the dialog follows the interface language; the sentence is what an older
// page (or a language without the key) shows. A failure that carries an inner
// message - a tool that exited - gets it through {error}.
function pairJobText(text, key, vars) {
  if (key) {
    const sentence = batchText(key, vars);
    if (sentence !== key) return sentence;
  }
  return text || '';
}

function pairJobStatusText(job) {
  if (!job) return batchText('install_pair_waiting');
  return pairJobText(job.message, job.messageKey, { error: job.errorParam || '' }) ||
    batchText('install_pair_waiting');
}

// A pairing failure the backend recognises arrives twice: as a locale key with
// the device's error code, and as a finished sentence in job.error. The key is
// what gets shown, so the message follows the interface language; job.error is
// the fallback for a page that does not know the key yet.
function pairJobErrorText(job) {
  const fallback = (job && job.error) || batchText('install_pair_failed');
  if (!job || !job.errorKey) return fallback;

  // A failure with no code behind it (a timeout, a closed console window) is a
  // plain sentence.
  if (!job.errorCode) {
    return pairJobText(job.error, job.errorKey, { error: job.errorParam || '' }) || fallback;
  }

  const sentence = batchText(job.errorKey);
  if (sentence === job.errorKey) return fallback;

  const detail = batchText('pair_err_code_detail', {
    code: job.errorCode,
    name: job.errorName || ''
  });
  // Chinese and Japanese open the parenthetical with a full-width bracket, which
  // carries its own spacing; a space in front of it reads as a typo.
  const glue = /^[\u3000-\u303f\uff00-\uffef]/.test(detail) ? '' : ' ';

  let text = sentence + glue + detail;

  if (job.errorAdviceKey) {
    const advice = batchText(job.errorAdviceKey);
    // After a full-width stop Chinese and Japanese start the next sentence
    // without a space, too.
    const gap = /[\u3002\uff01\uff1f]$/.test(detail) ? '' : ' ';
    if (advice !== job.errorAdviceKey) text += gap + advice;
  }

  return text;
}

function setPairLog(text) {
  const log = document.getElementById('pair-modal-log');
  const details = document.getElementById('pair-modal-log-details');
  if (log) log.textContent = text || '';
  if (details) details.style.display = text ? 'block' : 'none';
}

function setPairBusy(busy) {
  const startBtn = document.getElementById('pair-start-btn');
  const closeBtn = document.getElementById('pair-modal-close');
  if (startBtn) startBtn.disabled = !!busy;
  if (closeBtn) closeBtn.disabled = false;
}

function openPairModal(udid) {
  const device = installDeviceByUDID(udid);
  if (!device) return;

  installState.pairModalUDID = udid;
  installState.pairJobId = null;
  installState.pairConsoleJob = false;
  // A CoreDevice Apple TV is paired by Xcode's devicectl, not by idevicepair:
  // there is no lockdown record to write, so the tool hints do not apply.
  const coreDevice = !!device.coreDevice;
  installState.pairModalCoreDevice = coreDevice;

  const modal = document.getElementById('pair-modal');
  const deviceLabel = document.getElementById('pair-modal-device');
  const manualBlock = document.getElementById('pair-modal-manual');
  const manualCommand = document.getElementById('pair-modal-command');
  const pinForm = document.getElementById('pair-pin-form');
  const pinInput = document.getElementById('pair-pin-input');
  const startBtn = document.getElementById('pair-start-btn');
  const steps = document.getElementById('pair-modal-steps');
  const toolsMissing = document.getElementById('pair-modal-tools-missing');

  const support = installState.network || null;
  const manual = (support && support.manualCommand) || '';
  const pairTool = support && support.pairTool ? support.pairTool : null;
  const pairToolFound = coreDevice ? true : (!pairTool || pairTool.found !== false);
  const manualOnly = coreDevice ? false : (!!manual && (!support || support.wirelessPairing === false));

  if (deviceLabel) {
    const label = device.modelName || device.name || device.udid;
    // A device whose record was just deleted has no name yet, so the label and
    // the UDID are the same string - showing it twice reads like a bug.
    deviceLabel.textContent = label === device.udid ? device.udid : `${label} · ${device.udid}`;
  }

  // Apple TV pairing has its own instructions; for anything else (an iPhone or an
  // Apple TV that answers no properties yet) the generic Wi-Fi note fits better.
  const desc = document.getElementById('pair-modal-desc');
  if (desc) {
    desc.textContent = batchText(device.platform === 'tvos'
      ? 'install_pair_desc'
      : (device.network ? 'install_network_hint' : 'install_pair_desc_usb'));
  }
  if (steps) steps.style.display = manualOnly ? 'none' : 'flex';
  if (toolsMissing) toolsMissing.style.display = pairToolFound ? 'none' : 'flex';
  if (manualBlock) manualBlock.style.display = manualOnly ? 'flex' : 'none';
  if (manualCommand) manualCommand.textContent = manual || '—';
  if (pinForm) pinForm.style.display = 'none';
  if (pinInput) pinInput.value = '';
  if (startBtn) {
    // On Windows the button opens the console window the PIN has to be typed
    // into, so it stays available even when the browser cannot take the PIN.
    startBtn.style.display = pairToolFound ? 'inline-flex' : 'none';
    startBtn.disabled = false;
  }

  setPairModalStatus(batchText('install_pair_ready'), false);
  setPairLog('');

  if (modal) modal.style.display = 'flex';
}

function closePairModal(silent) {
  const wasRunning = !!installState.pairJobId && !silent;
  const jobId = installState.pairJobId;
  // A Windows pairing lives in its own console window, so closing the dialog must
  // neither kill it nor stop watching: the list is refreshed when that window
  // closes, even if the user is already looking at the Apple TV.
  const keepWatching = !!installState.pairConsoleJob && !silent;

  if (installState.pairPollTimer && !keepWatching) {
    clearInterval(installState.pairPollTimer);
    installState.pairPollTimer = null;
  }
  if (!keepWatching) {
    installState.pairJobId = null;
    installState.pairConsoleJob = false;
  }
  installState.pairModalUDID = '';

  const modal = document.getElementById('pair-modal');
  if (modal) modal.style.display = 'none';

  if (wasRunning && jobId && !installState.pairConsoleJob) {
    fetch('/api/install/pair/cancel', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId })
    }).catch(() => {});
  }
}

async function startPairing() {
  const udid = installState.pairModalUDID;
  if (!udid) return;
  const device = installDeviceByUDID(udid);
  // A phone on a cable is paired over USB; only a network device needs the
  // wireless flow with its PIN.
  const coreDevice = !!installState.pairModalCoreDevice;
  const wireless = coreDevice || !!(device && device.network && !device.paired);

  setPairBusy(true);
  setPairModalStatus(batchText('install_pair_waiting'), false);
  setPairLog('');

  try {
    const res = await fetch('/api/install/pair', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        udid,
        // The name travels with the pairing command; the model alone gives the
        // Mac nothing to talk to when the box announces its own name.
        deviceName: device ? (device.name || device.modelName || '') : '',
        wireless,
        coreDevice
      })
    });
    const data = await res.json().catch(() => ({}));

    if (!data.success) {
      if (data.manualCommand) {
        const manualBlock = document.getElementById('pair-modal-manual');
        const manualCommand = document.getElementById('pair-modal-command');
        const startBtn = document.getElementById('pair-start-btn');
        if (manualCommand) manualCommand.textContent = data.manualCommand;
        if (manualBlock) manualBlock.style.display = 'flex';
        if (startBtn) startBtn.style.display = 'none';
        setPairModalStatus(
          pairJobText(data.message, data.messageKey, { error: data.messageParam }) ||
            batchText('install_pair_manual_title'),
          true
        );
        return;
      }
      setPairModalStatus(
        pairJobText(data.message, data.messageKey, { error: data.messageParam }) ||
          batchText('install_pair_failed'),
        true
      );
      return;
    }

    installState.pairJobId = data.jobId;
    pollPairJob();
  } catch (err) {
    setPairModalStatus(batchText('install_pair_failed'), true);
  } finally {
    setPairBusy(false);
  }
}

function pollPairJob() {
  if (installState.pairPollTimer) clearInterval(installState.pairPollTimer);

  installState.pairPollTimer = setInterval(async () => {
    const jobId = installState.pairJobId;
    if (!jobId) return;

    try {
      const res = await fetch(`/api/install/pair/status?jobId=${encodeURIComponent(jobId)}`);
      if (!res.ok) {
        // The job may have been evicted from the bounded list.
        clearInterval(installState.pairPollTimer);
        installState.pairPollTimer = null;
        setPairModalStatus(batchText('install_pair_failed'), true);
        return;
      }
      const job = await res.json();
      setPairLog(job.log || '');
      installState.pairConsoleJob = job.console === true;

      if (job.status === 'console') {
        // Windows: idevicepair owns a console window, the PIN is typed there.
        const pinForm = document.getElementById('pair-pin-form');
        if (pinForm) pinForm.style.display = 'none';
        setPairModalStatus(pairJobStatusText(job), false);
        return;
      }

      if (job.status === 'pin_required') {
        const pinForm = document.getElementById('pair-pin-form');
        const pinInput = document.getElementById('pair-pin-input');
        if (pinForm) pinForm.style.display = 'block';
        setPairModalStatus(batchText('install_pair_pin_hint'), false);
        if (pinInput && document.activeElement !== pinInput) pinInput.focus();
        return;
      }

      if (job.status === 'completed') {
        clearInterval(installState.pairPollTimer);
        installState.pairPollTimer = null;
        setPairModalStatus(batchText('install_pair_success'), false);
        showToast(batchText('install_pair_success'), 'success');
        closePairModal(true);
        refreshInstallDevices();
        return;
      }

      if (job.status === 'error' || job.status === 'cancelled') {
        clearInterval(installState.pairPollTimer);
        installState.pairPollTimer = null;
        setPairModalStatus(pairJobErrorText(job), true);
        return;
      }

      if (job.message || job.messageKey) setPairModalStatus(pairJobStatusText(job), false);
    } catch (err) {
      // Keep polling on a transient network error.
    }
  }, 1000);
}

async function submitPairPin(event) {
  event.preventDefault();
  const input = document.getElementById('pair-pin-input');
  const jobId = installState.pairJobId;
  const pin = input ? input.value.replace(/\D/g, '') : '';

  if (!jobId) return;
  if (!pin) {
    setPairModalStatus(batchText('install_pair_pin_required'), true);
    return;
  }

  const form = document.getElementById('pair-pin-form');
  if (form) form.style.display = 'none';
  setPairModalStatus(batchText('install_pair_pin_sent'), false);

  try {
    const res = await fetch('/api/install/pair/pin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId, pin })
    });
    const data = await res.json().catch(() => ({}));
    if (!data.success) {
      if (form) form.style.display = 'block';
      setPairModalStatus(
        pairJobText(data.message, data.messageKey, { error: data.messageParam }) ||
          batchText('install_pair_failed'),
        true
      );
      return;
    }
    if (input) input.value = '';
  } catch (err) {
    if (form) form.style.display = 'block';
    setPairModalStatus(batchText('install_pair_failed'), true);
  }
}

async function cancelPairing() {
  const jobId = installState.pairJobId;
  if (jobId) {
    fetch('/api/install/pair/cancel', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ jobId })
    }).catch(() => {});
  }
  closePairModal(true);
}

async function copyPairCommand() {
  const command = document.getElementById('pair-modal-command');
  const text = command ? command.textContent : '';
  if (!text || text === '—') return;

  try {
    await navigator.clipboard.writeText(text);
    showToast(batchText('copied_toast'), 'success');
  } catch (err) {
    // Fallback for browsers without the async clipboard API.
    try {
      const area = document.createElement('textarea');
      area.value = text;
      document.body.appendChild(area);
      area.select();
      document.execCommand('copy');
      document.body.removeChild(area);
      showToast(batchText('copied_toast'), 'success');
    } catch (err2) {
      showToast(batchText('copy_failed'), 'error');
    }
  }
}

function updateInstallFileChosen() {
  const input = document.getElementById('install-file-input');
  const text = document.getElementById('install-drop-text');
  const icon = document.getElementById('install-drop-icon');
  if (!input || !text) return;

  const file = input.files && input.files[0];
  if (file) {
    text.textContent = `${batchText('install_file_selected')} ${file.name}`;
    if (icon) icon.textContent = '✅';
  } else {
    text.textContent = batchText('install_dropzone_text');
    if (icon) icon.textContent = '📦';
  }
}

function renderInstallDriverStatus(driver) {
  const card = document.getElementById('install-driver-card');
  const iconEl = document.getElementById('install-driver-icon');
  const titleEl = document.getElementById('install-driver-title');
  const textEl = document.getElementById('install-driver-text');
  const linksEl = document.getElementById('install-driver-links');
  if (!card) return;

  const dict = getDict();
  const links = [];

  if (!driver || driver.required === false) {
    // macOS/Linux or unknown state: Apple Mobile Device Support is not needed.
    card.style.display = 'none';
    return;
  }

  card.style.display = 'flex';
  if (iconEl) iconEl.textContent = driver.installed ? '✅' : '⚠️';
  if (titleEl) titleEl.textContent = dict.install_driver_check_title;
  if (textEl) textEl.textContent = driver.installed ? dict.install_driver_ok : dict.install_driver_missing;

  if (linksEl) {
    linksEl.innerHTML = '';
    if (!driver.installed && driver.downloadUrl) {
      const a1 = document.createElement('a');
      a1.href = driver.downloadUrl;
      a1.target = '_blank';
      a1.rel = 'noopener';
      a1.className = 'btn btn-outline btn-sm';
      a1.textContent = '⬇️ ' + dict.install_driver_download;
      linksEl.appendChild(a1);
    }
    if (!driver.installed && driver.itunesUrl) {
      const a2 = document.createElement('a');
      a2.href = driver.itunesUrl;
      a2.target = '_blank';
      a2.rel = 'noopener';
      a2.className = 'btn btn-outline btn-sm';
      a2.textContent = '🍏 ' + dict.install_driver_itunes;
      linksEl.appendChild(a2);
    }
  }
}

async function handleInstallSubmit(e) {
  e.preventDefault();

  const select = document.getElementById('install-device-select');
  const fileInput = document.getElementById('install-file-input');
  const udid = select ? select.value : '';
  const deviceName = select && select.selectedIndex >= 0 ? select.options[select.selectedIndex].textContent : '';
  const file = fileInput && fileInput.files && fileInput.files[0];

  if (!udid) {
    showToast(batchText('install_needs_device'), 'error');
    return;
  }
  if (!file) {
    showToast(batchText('install_needs_file'), 'error');
    return;
  }

  const btn = document.getElementById('install-submit-btn');
  if (btn) {
    btn.disabled = true;
    btn.textContent = '⏳ ...';
  }

  const device = installDeviceByUDID(udid);
  const formData = new FormData();
  formData.append('udid', udid);
  formData.append('deviceName', deviceName);
  // Devices reached over Wi-Fi need ideviceinstaller -n on the server side.
  if (device && device.network) formData.append('network', '1');
  formData.append('file', file, file.name);

  try {
    const res = await fetch('/api/install/upload', {
      method: 'POST',
      body: formData
    });
    const data = await res.json();

    if (!data.success) {
      showToast(data.message || batchText('install_error'), 'error');
      return;
    }

    installState.currentJobId = data.jobId;
    showInstallProgressCard(deviceName, file.name);
    pollInstallJob(data.jobId);
    showToast(batchText('install_started_toast'), 'success');
  } catch (err) {
    showToast(batchText('install_error'), 'error');
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.innerHTML = `📲 <span>${batchText('install_button')}</span>`;
    }
  }
}

function showInstallProgressCard(deviceName, fileName) {
  const card = document.getElementById('install-progress-card');
  const subtitle = document.getElementById('install-progress-subtitle');
  const fill = document.getElementById('install-progress-fill');
  const percent = document.getElementById('install-progress-percent');
  const message = document.getElementById('install-progress-message');
  const log = document.getElementById('install-progress-log');

  if (card) card.style.display = 'block';
  if (subtitle) subtitle.textContent = `${deviceName || ''} · ${fileName || ''}`.trim();
  if (fill) {
    fill.classList.remove('installing');
    fill.style.width = '0%';
  }
  if (percent) percent.textContent = '0%';
  if (message) message.textContent = batchText('install_status_queued');
  if (log) log.textContent = '';

  if (card) card.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function pollInstallJob(jobId) {
  if (installPollTimer) clearInterval(installPollTimer);

  const fill = document.getElementById('install-progress-fill');
  const percent = document.getElementById('install-progress-percent');
  const message = document.getElementById('install-progress-message');
  const log = document.getElementById('install-progress-log');
  const subtitle = document.getElementById('install-progress-subtitle');

  installPollTimer = setInterval(async () => {
    try {
      const res = await fetch(`/api/install/status?jobId=${jobId}`);
      const job = await res.json();
      if (!job.id) {
        clearInterval(installPollTimer);
        installPollTimer = null;
        return;
      }

      if (log && job.log) log.textContent = job.log;

      if (job.status === 'completed') {
        clearInterval(installPollTimer);
        installPollTimer = null;
        if (fill) {
          fill.classList.remove('installing');
          fill.style.width = '100%';
        }
        if (percent) percent.textContent = '100%';
        if (message) message.textContent = batchText('install_completed');
        if (subtitle) subtitle.textContent = `${job.deviceName || job.udid || ''} · ${job.fileName || ''}`.trim();
        showToast(batchText('install_completed'), 'success');
      } else if (job.status === 'error') {
        clearInterval(installPollTimer);
        installPollTimer = null;
        if (fill) {
          fill.classList.remove('installing');
          fill.style.width = '100%';
        }
        if (percent) percent.textContent = '—';
        if (message) message.textContent = job.error || batchText('install_error');
        showToast(job.error || batchText('install_error'), 'error');
      } else if (job.status === 'cancelled') {
        clearInterval(installPollTimer);
        installPollTimer = null;
        if (fill) {
          fill.classList.remove('installing');
          fill.style.width = '0%';
        }
        if (percent) percent.textContent = '—';
        if (message) message.textContent = batchText('install_cancelled');
      } else {
        if (fill) {
          fill.classList.add('installing');
          fill.style.width = '100%';
        }
        if (percent) percent.textContent = '…';
        const position = Number(job.queuePosition) || 0;
        const label = job.status === 'queued' && position > 1
          ? batchText('install_status_queued_position', { position })
          : (batchText(`install_status_${job.status}`) || job.status);
        if (message) message.textContent = job.message || label;
      }
    } catch (err) {
      console.error('Install poll error:', err);
    }
  }, 700);
}

// ==========================================
// Developer mode: server response log
// ==========================================
// Everything the interface learns from the backend arrives as a request to
// /api/…, so one wrapper around fetch sees all of it. Recording is off until
// the user turns it on: responses can carry account data, and an always-on
// buffer would quietly grow in the background for every user.

const DEVLOG_LIMIT = 200;
const DEVLOG_BODY_LIMIT = 512 * 1024;

const devlog = {
  enabled: false,
  paused: false,
  originalFetch: null,
  entries: [],
  seq: 0,
  selectedId: null,
};

// A request that belongs to the log: same-origin API calls only, so locale
// files and the release check do not push the real answers out of the buffer.
function devlogPath(url) {
  if (!url) return '';
  try {
    const parsed = new URL(url, window.location.href);
    if (parsed.origin !== window.location.origin) return '';
    if (!parsed.pathname.startsWith('/api/')) return '';
    return parsed.pathname + parsed.search;
  } catch (err) {
    return '';
  }
}

function describeDevlogRequest(input, init) {
  let url = '';
  let method = 'GET';

  if (typeof input === 'string') {
    url = input;
  } else if (input && typeof input.url === 'string') {
    url = input.url;
    method = input.method || method;
  }

  if (init && init.method) method = String(init.method);

  let body = '';
  if (init && typeof init.body === 'string') body = init.body;

  return { url, method: method.toUpperCase(), body };
}

function devlogByteLength(text) {
  if (!text) return 0;
  try {
    return new TextEncoder().encode(text).length;
  } catch (err) {
    return text.length;
  }
}

// Pretty-print JSON when the body is JSON, otherwise keep it as it arrived.
function devlogPretty(text) {
  if (!text) return '';
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch (err) {
    return text;
  }
}

function devlogTime(at) {
  try {
    return at.toLocaleTimeString(undefined, { hour12: false });
  } catch (err) {
    return at.toISOString().slice(11, 19);
  }
}

function installDevlogRecorder() {
  if (devlog.originalFetch || typeof window.fetch !== 'function') return;

  devlog.originalFetch = window.fetch.bind(window);

  window.fetch = async function devlogFetch(input, init) {
    const started = performance.now();
    const request = describeDevlogRequest(input, init);
    // The decision is made when the request starts, so a response that lands
    // after the mode was switched off is not recorded.
    const capture = devlog.enabled && !devlog.paused && devlogPath(request.url) !== '';

    let response;
    try {
      response = await devlog.originalFetch(input, init);
    } catch (err) {
      if (capture) {
        devlogRecord({
          request,
          status: 0,
          ok: false,
          ms: performance.now() - started,
          body: '',
          error: String((err && err.message) || err),
        });
      }
      throw err;
    }

    if (capture) {
      const ms = performance.now() - started;
      // A copy is read, so the caller still owns the original body.
      response.clone().text()
        .then(body => devlogRecord({ request, status: response.status, ok: response.ok, ms, body, error: '' }))
        .catch(() => devlogRecord({
          request,
          status: response.status,
          ok: response.ok,
          ms,
          body: '',
          error: t('devmode_body_unreadable'),
        }));
    }

    return response;
  };
}

function devlogRecord(result) {
  if (!devlog.enabled || devlog.paused) return;

  const body = typeof result.body === 'string' ? result.body : '';
  const truncated = body.length > DEVLOG_BODY_LIMIT;

  devlog.entries.push({
    id: ++devlog.seq,
    at: new Date(),
    method: result.request.method,
    url: result.request.url,
    path: devlogPath(result.request.url),
    status: result.status,
    ok: !!result.ok,
    ms: Math.round(result.ms),
    bytes: devlogByteLength(body),
    body: truncated ? body.slice(0, DEVLOG_BODY_LIMIT) : body,
    truncated,
    requestBody: result.request.body,
    error: result.error || '',
  });

  if (devlog.entries.length > DEVLOG_LIMIT) {
    devlog.entries.splice(0, devlog.entries.length - DEVLOG_LIMIT);
  }

  if (state.activeTab === 'devmode') {
    renderDevmode();
  } else {
    const count = document.getElementById('devmode-count');
    if (count) count.textContent = String(devlog.entries.length);
  }
}

function devlogVisibleEntries() {
  const filterEl = document.getElementById('devmode-filter');
  const errorsEl = document.getElementById('devmode-errors-only');
  const needle = ((filterEl && filterEl.value) || '').trim().toLowerCase();
  const errorsOnly = !!(errorsEl && errorsEl.checked);

  return devlog.entries.filter(entry => {
    if (errorsOnly && entry.ok && !entry.error) return false;
    if (!needle) return true;
    const haystack = `${entry.path} ${entry.requestBody} ${entry.body}`.toLowerCase();
    return haystack.includes(needle);
  });
}

function devlogEntryText(entry) {
  const lines = [];
  lines.push(`### ${entry.method} ${entry.path}`);
  lines.push(`# ${t('devmode_col_time')}: ${entry.at.toISOString()}`);
  lines.push(`# ${t('devmode_col_status')}: ${entry.error ? `error — ${entry.error}` : entry.status}`);
  lines.push(`# ${entry.ms} ${t('devmode_col_ms')} · ${entry.bytes} ${t('devmode_col_size')}`);
  lines.push(`# URL: ${entry.url}`);
  if (entry.truncated) lines.push(`# ${t('devmode_truncated')}`);

  if (entry.requestBody) {
    lines.push('', '# request:', devlogPretty(entry.requestBody));
  }

  lines.push('', '# response:', devlogPretty(entry.body) || '(empty)');

  return lines.join('\n');
}

function devlogRow(entry) {
  const row = document.createElement('button');
  row.type = 'button';
  row.className = 'devmode-row';
  if (entry.id === devlog.selectedId) row.classList.add('is_selected');
  if (entry.error || entry.status >= 400 || entry.status === 0) row.classList.add('is_error');
  row.addEventListener('click', () => {
    devlog.selectedId = entry.id;
    renderDevmode();
  });

  const cells = [
    ['devmode-cell devmode-cell-time', devlogTime(entry.at)],
    ['devmode-cell devmode-cell-request', `${entry.method} ${entry.path}`],
    ['devmode-cell devmode-cell-status', entry.error ? 'ERR' : String(entry.status)],
    ['devmode-cell devmode-cell-num', String(entry.ms)],
    ['devmode-cell devmode-cell-num', String(entry.bytes)],
  ];

  cells.forEach(([className, text]) => {
    const cell = document.createElement('span');
    cell.className = className;
    cell.textContent = text;
    row.appendChild(cell);
  });

  return row;
}

function renderDevmode() {
  const list = document.getElementById('devmode-list');
  if (!list) return;

  const entries = devlogVisibleEntries();
  const empty = document.getElementById('devmode-empty');
  const count = document.getElementById('devmode-count');

  if (count) count.textContent = String(devlog.entries.length);
  if (empty) empty.hidden = entries.length > 0;

  list.textContent = '';
  // Newest first, like the network panel of the developer tools.
  entries.slice().reverse().forEach(entry => list.appendChild(devlogRow(entry)));

  const selected = devlog.entries.find(entry => entry.id === devlog.selectedId);
  devlogShowDetail(selected || null);
}

function devlogShowDetail(entry) {
  const title = document.getElementById('devmode-detail-title');
  const body = document.getElementById('devmode-detail-body');
  if (!title || !body) return;

  if (!entry) {
    title.textContent = t('devmode_no_selection');
    title.removeAttribute('title');
    body.textContent = '';
    return;
  }

  const status = entry.error ? `ERR · ${entry.error}` : String(entry.status);
  title.textContent = `${entry.method} ${entry.path} · ${status} · ${entry.ms} ${t('devmode_col_ms')}`;
  title.setAttribute('title', entry.url);
  body.textContent = devlogEntryText(entry);
}

function renderMCPServerStatus(status) {
  const toggle = document.getElementById('devmode-mcp-enabled');
  const statusText = document.getElementById('devmode-mcp-status-text');
  const indicator = document.getElementById('devmode-mcp-status-indicator');
  const endpointRow = document.getElementById('devmode-mcp-endpoint-row');
  const endpoint = document.getElementById('devmode-mcp-endpoint');
  if (!toggle || !statusText || !indicator || !endpointRow || !endpoint) return;

  const running = !!(status && status.running);
  toggle.checked = running;
  statusText.textContent = t(running ? 'devmode_mcp_running' : 'devmode_mcp_stopped');
  indicator.classList.toggle('is-running', running);
  const address = status && status.endpoint ? status.endpoint : '';
  endpointRow.hidden = !running || !address;
  endpoint.textContent = address;
}

async function refreshMCPServerStatus() {
  try {
    const res = await fetch('/api/mcp/status');
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    renderMCPServerStatus(await res.json());
  } catch (err) {
    const statusText = document.getElementById('devmode-mcp-status-text');
    const indicator = document.getElementById('devmode-mcp-status-indicator');
    const endpointRow = document.getElementById('devmode-mcp-endpoint-row');
    if (statusText) statusText.textContent = t('devmode_mcp_unavailable');
    if (indicator) indicator.classList.remove('is-running');
    if (endpointRow) endpointRow.hidden = true;
  }
}

async function setMCPServerEnabled(enabled) {
  const toggle = document.getElementById('devmode-mcp-enabled');
  const statusText = document.getElementById('devmode-mcp-status-text');
  const endpointRow = document.getElementById('devmode-mcp-endpoint-row');
  if (toggle) toggle.disabled = true;
  if (statusText) statusText.textContent = t(enabled ? 'devmode_mcp_starting' : 'devmode_mcp_stopping');
  if (endpointRow) endpointRow.hidden = true;

  try {
    const res = await fetch(enabled ? '/api/mcp/start' : '/api/mcp/stop', { method: 'POST' });
    const data = await res.json();
    if (!res.ok) throw new Error(data.message || `HTTP ${res.status}`);
    renderMCPServerStatus(data);
    showToast(t(enabled ? 'devmode_mcp_running' : 'devmode_mcp_stopped'), 'success');
  } catch (err) {
    if (toggle) toggle.checked = !enabled;
    await refreshMCPServerStatus();
    showToast(`${t('devmode_mcp_failed')}: ${String(err.message || err)}`, 'error');
  } finally {
    if (toggle) toggle.disabled = false;
  }
}

function setDevmodeEnabled(enabled) {
  devlog.enabled = !!enabled;
  try {
    localStorage.setItem('ipatool_devmode', devlog.enabled ? '1' : '0');
  } catch (err) {
    // A blocked storage only costs the preference, not the log itself.
  }

  if (!devlog.enabled) {
    devlog.entries = [];
    devlog.selectedId = null;
    devlog.paused = false;

    ['devmode-pause', 'devmode-errors-only'].forEach(id => {
      const el = document.getElementById(id);
      if (el) el.checked = false;
    });
    const filter = document.getElementById('devmode-filter');
    if (filter) filter.value = '';
  }

  applyDevmodeVisibility();
  renderDevmode();
}

function applyDevmodeVisibility() {
  const toggle = document.getElementById('devmode-enabled');
  if (toggle) toggle.checked = devlog.enabled;
  const panel = document.getElementById('devmode-panel');
  if (panel) panel.hidden = !devlog.enabled;
  const hint = document.getElementById('devmode-offhint');
  if (hint) hint.hidden = devlog.enabled;
}

function setDevmodePaused(paused) {
  devlog.paused = !!paused;
}

function clearDevmodeLog() {
  devlog.entries = [];
  devlog.selectedId = null;
  renderDevmode();
}

function devlogFileName() {
  const stamp = new Date().toISOString().replace(/[-:]/g, '').replace(/\..+/, '').replace('T', '-');
  return `ipatool-devmode-${stamp}.txt`;
}

function downloadTextFile(filename, text) {
  const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// Writes the log (or the one selected answer) as a plain text file, so a slow
// lookup can be handed over without screenshots.
function saveDevmodeLog(scope) {
  if (!devlog.entries.length) {
    showToast(t('devmode_nothing_to_save'), 'warning');
    return;
  }

  let entries = devlog.entries;
  if (scope === 'selected') {
    const entry = devlog.entries.find(item => item.id === devlog.selectedId);
    if (!entry) {
      showToast(t('devmode_select_first'), 'warning');
      return;
    }
    entries = [entry];
  }

  const header = [
    `# ipatool webGUI — ${t('tab_devmode')}`,
    `# ${new Date().toISOString()}`,
    `# ${entries.length} / ${devlog.entries.length}`,
    '',
  ];

  downloadTextFile(devlogFileName(), header.join('\n') + entries.map(devlogEntryText).join('\n\n'));
  showToast(t('devmode_saved'), 'success');
}

function initDevmode() {
  try {
    devlog.enabled = localStorage.getItem('ipatool_devmode') === '1';
  } catch (err) {
    devlog.enabled = false;
  }

  applyDevmodeVisibility();
  renderDevmode();
}

// Installed at load time: the wrapper has to be in place before the first
// request of the page, otherwise the startup answers are missing from the log.
installDevlogRecorder();

// ==========================================
// First-run permission check
// ==========================================
// The GUI executes the helpers shipped in the tools folder and writes downloads
// next to itself, so a missing executable bit or a macOS quarantine attribute
// surfaces much later as "permission denied" in the middle of a download. The
// check runs as soon as the page opens; the modal only comes up when there is
// something to repair, and the button in the navbar reopens it on demand.

async function checkPermissions(auto) {
  const verdict = document.getElementById('permissions-verdict');

  if (verdict) verdict.textContent = t('permissions_checking');

  try {
    const res = await fetch('/api/permissions', { cache: 'no-cache' });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);

    const report = await res.json();
    state.permissionReport = report;
    renderPermissions(report, auto);

    // The first launch is the only moment the user is guaranteed to look: speak
    // up when something is broken, stay quiet when it is not.
    if (auto && report && report.needsFix) openPermissionsModal();

    return report;
  } catch (err) {
    if (verdict) verdict.textContent = String(err.message || err);
    if (!auto) openPermissionsModal();
    return null;
  }
}

function renderPermissions(report, auto) {
  const body = document.getElementById('permissions-checks');
  const verdict = document.getElementById('permissions-verdict');
  const fixBtn = document.getElementById('permissions-fix-btn');
  const usbBox = document.getElementById('usb-access-box');
  const usbCommands = document.getElementById('usb-access-commands');
  const commandsBox = document.getElementById('permissions-commands-box');
  const commandsEl = document.getElementById('permissions-commands');
  const navBtn = document.getElementById('permissions-btn');

  if (!body) return;

  const checks = Array.isArray(report.checks) ? report.checks : [];
  const failing = checks.filter(check => !check.ok);

  // The USB block is Linux-only and only appears when something is missing.
  if (usbBox) {
    const usbBroken = (report.platform || '') === 'linux'
      && checks.some(check => check.id === 'perm_usb_access' && !check.ok);
    usbBox.style.display = usbBroken ? 'flex' : 'none';
  }
  if (usbCommands) {
    const commands = Array.isArray(report.commands) ? report.commands : [];
    const usbLines = commands.filter(line => line.indexOf('udev') >= 0 || line.indexOf('usbmuxd') >= 0);
    usbCommands.textContent = usbLines.join('\n');
    usbCommands.style.display = usbLines.length ? 'block' : 'none';
  }

  body.textContent = '';

  checks.forEach(check => {
    const row = document.createElement('div');
    row.className = 'wifi-debug-check ' + (check.ok ? 'is_ok' : 'is_warn');

    const icon = document.createElement('span');
    icon.className = 'wifi-debug-icon';
    icon.textContent = check.ok ? '✅' : (check.fixed ? '🔧' : '⚠️');
    row.appendChild(icon);

    const text = document.createElement('div');

    const title = document.createElement('div');
    title.className = 'wifi-debug-title';
    title.textContent = t(check.labelKey || check.id);
    text.appendChild(title);

    if (check.detail) {
      const detail = document.createElement('code');
      detail.className = 'wifi-debug-detail';
      detail.textContent = String(check.detail);
      text.appendChild(detail);
    }

    if (check.fixed) {
      const badge = document.createElement('span');
      badge.className = 'permissions-badge is_fixed';
      badge.textContent = t('permissions_fixed_badge');
      text.appendChild(badge);
    } else if (!check.ok && check.fixError) {
      const badge = document.createElement('span');
      badge.className = 'permissions-badge is_failed';
      badge.textContent = `${t('permissions_failed_badge')}: ${check.fixError}`;
      text.appendChild(badge);
    }

    row.appendChild(text);
    body.appendChild(row);
  });

  if (verdict) {
    verdict.className = 'wifi-debug-verdict ' + (failing.length ? '' : 'is_ok');
    if (!failing.length && !(report.fixed > 0)) {
      verdict.textContent = t('permissions_all_ok');
    } else if (!failing.length) {
      verdict.textContent = t('permissions_fixed_count', { count: report.fixed });
    } else {
      verdict.textContent = t('permissions_needs_fix', { count: failing.length });
    }
  }

  const commands = Array.isArray(report.commands) ? report.commands : [];
  if (commandsBox && commandsEl) {
    commandsBox.style.display = commands.length ? '' : 'none';
    commandsEl.textContent = commands.join('\n');
  }

  if (fixBtn) fixBtn.style.display = report.canFix ? '' : 'none';
  if (navBtn) navBtn.style.display = report.needsFix ? '' : 'none';
}

// Linux: a cable-connected iPhone needs a udev rule and a running mux service.
// The button installs both with a single administrator prompt, which is the only
// part of the setup that cannot live inside the archive.
async function enableUSBAccess(btn) {
  const box = document.getElementById('usb-access-box');
  const hint = box ? box.querySelector('p') : null;

  if (btn) btn.disabled = true;
  if (hint) hint.textContent = t('usb_access_working');

  try {
    const res = await fetch('/api/system/usb-access', { method: 'POST' });
    const data = await res.json();

    if (!data.success) {
      showToast(data.message || t('usb_access_failed'), 'error');
      return;
    }

    showToast(t('usb_access_done'), 'success');
    await checkPermissions(false);
  } catch (err) {
    showToast(t('usb_access_failed'), 'error');
    console.error('USB access setup error:', err);
  } finally {
    if (btn) btn.disabled = false;
    if (hint) hint.textContent = t('usb_access_hint');
  }
}

function openPermissionsModal() {
  const modal = document.getElementById('permissions-modal');
  if (!modal) return;

  modal.style.display = 'flex';

  // Opening by hand runs a fresh check: the files may have been repaired in a
  // terminal since the page loaded.
  if (!state.permissionReport) checkPermissions(false);
}

function closePermissionsModal() {
  const modal = document.getElementById('permissions-modal');
  if (modal) modal.style.display = 'none';
}

async function fixPermissions(btn) {
  const verdict = document.getElementById('permissions-verdict');

  if (btn) btn.disabled = true;
  if (verdict) verdict.textContent = t('permissions_fixing');

  try {
    const res = await fetch('/api/permissions/fix', { method: 'POST' });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);

    const report = await res.json();
    state.permissionReport = report;
    renderPermissions(report, false);

    if (report.needsFix) {
      showToast(t('permissions_fix_incomplete'), 'error');
    } else {
      showToast(t('permissions_fixed_count', { count: report.fixed || 0 }), 'success');
    }
  } catch (err) {
    if (verdict) verdict.textContent = String(err.message || err);
    showToast(String(err.message || err), 'error');
  } finally {
    if (btn) btn.disabled = false;
  }
}

// ==========================================
// Initialization
// ==========================================

document.addEventListener('DOMContentLoaded', async () => {
  await initLocalization();
  applyTheme();
  applyLanguage();
  initLanguageMenu();
  initDevmode();
  refreshMCPServerStatus();
  fetchStatus();
  checkICloudStatus();
  // The first screen is the only one where a broken install is cheap to repair.
  checkPermissions(true);
  renderDownloadsTab();
  refreshActiveDownloads();
  // The download tabs show the library folder read-only, so it is loaded once
  // on start instead of waiting for the Library tab to be opened.
  loadLibraryFolder();

  // Search input typing listeners
  const searchInput = document.getElementById('search-input');
  const clearBtn = document.getElementById('search-clear-btn');
  if (searchInput && clearBtn) {
    searchInput.addEventListener('input', () => {
      clearBtn.style.display = searchInput.value.length > 0 ? 'block' : 'none';
    });
  }

  // Batch mass download listeners
  const batchForm = document.getElementById('batch-form');
  if (batchForm) batchForm.addEventListener('submit', handleBatchCheck);
  const batchFileInput = document.getElementById('batch-file-input');
  if (batchFileInput) batchFileInput.addEventListener('change', handleBatchFileChange);
  const batchPasteArea = document.getElementById('batch-paste-area');
  if (batchPasteArea) batchPasteArea.addEventListener('input', updateBatchParsedSummary);

  // Queue and library rows are re-rendered on every poll, so their buttons are
  // handled by one delegated listener per list.
  const queueList = document.getElementById('queue-list');
  if (queueList) queueList.addEventListener('click', handleQueueListClick);
  const libraryList = document.getElementById('library-list');
  if (libraryList) {
    libraryList.addEventListener('click', handleLibraryListClick);
    libraryList.addEventListener('change', handleLibraryListChange);
  }

  // The library badge shows how many packages are waiting in the folder.
  refreshLibrary(false);
  renderLibraryDevices();
});
