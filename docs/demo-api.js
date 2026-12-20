/* Static GitHub Pages demo adapter.
 *
 * The GUI in docs/ is a byte-for-byte copy of the interface the binary serves;
 * only the backend is different. This file replaces window.fetch for every
 * /api/ request with deterministic, local-only data, so all tabs - including
 * the developer mode tab, which records these answers - can be explored without
 * an Apple ID, a phone or a working libimobiledevice install.
 */
(function () {
  'use strict';

  // A real browser always has fetch; the fallback keeps the demo loadable in
  // environments without it (old embedded webviews, headless page tests).
  const originalFetch = typeof window.fetch === 'function'
    ? window.fetch.bind(window)
    : () => Promise.reject(new Error('fetch is not available'));

  // ---------- responses ----------

  // A hand-rolled Response: the developer mode tab reads a clone of every body,
  // and that has to work in every browser the demo is opened in.
  function makeResponse(data, status) {
    const code = status || 200;
    const text = JSON.stringify(data);
    const make = () => ({
      ok: code >= 200 && code < 300,
      status: code,
      statusText: '',
      headers: {
        get: () => 'application/json; charset=utf-8',
        has: () => true
      },
      json: () => Promise.resolve(JSON.parse(text)),
      text: () => Promise.resolve(text),
      clone: () => make()
    });
    return make();
  }

  const json = (data, status) => makeResponse(data, status);
  const fail = message => json({ success: false, message }, 400);

  function requestBody(raw) {
    if (typeof raw !== 'string' || raw === '') return {};
    try {
      return JSON.parse(raw);
    } catch (_) {
      return {};
    }
  }

  const nowSeconds = () => Math.floor(Date.now() / 1000);

  // ---------- demo state ----------

  const ACCOUNT = { email: 'demo@example.com', name: 'Demo Apple ID', directoryServicesId: 'demo' };
  const DEMO_VERSION = '2.8.0';

  // The devices mirror what the install tab shows on a real machine: an iPhone
  // over the network on a charger, a phone on a cable that still has to be
  // paired, an Apple TV and a phone that is about to hit Low Power Mode.
  const devices = [
    {
      udid: '00008101-000545601EB8001E',
      name: 'iPhone 12',
      modelName: 'iPhone 12',
      productType: 'iPhone13,2',
      productName: 'iPhone 12',
      productVersion: '18.2',
      serialNumber: 'F17DEMO12345',
      network: true,
      wireless: true,
      paired: true,
      platform: 'ios',
      batteryPercent: 82,
      onPower: true
    },
    {
      udid: '6d0e2f0b8c9a4f3e1a7b5c0d2e3f4a5b6c7d8e9f',
      name: 'iPhone 7',
      modelName: 'iPhone 7',
      productType: 'iPhone9,1',
      productName: 'iPhone 7',
      productVersion: '15.8.3',
      serialNumber: 'C39DEMO6789',
      usb: true,
      wireless: true,
      paired: false,
      platform: 'ios',
      batteryPercent: 15,
      onPower: false
    },
    {
      udid: '0a1b2c3d4e5f60718293a4b5c6d7e8f9a0b1c2d3',
      name: 'Apple TV',
      modelName: 'Apple TV 4K (3rd generation)',
      productType: 'AppleTV14,1',
      productName: 'Apple TV',
      productVersion: '18.2',
      network: true,
      wireless: true,
      paired: true,
      platform: 'tvos',
      batteryPercent: 0,
      onPower: false
    },
    {
      udid: 'cf1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c',
      name: 'iPhone 12 у окна',
      modelName: 'iPhone 12',
      productType: 'iPhone13,2',
      productName: 'iPhone 12',
      productVersion: '18.2',
      network: true,
      wireless: true,
      paired: true,
      platform: 'ios',
      batteryPercent: 12,
      onPower: false
    }
  ];

  // Which phones the demo reports as switched to Wi-Fi syncing.
  const wifiSyncing = {
    '00008101-000545601EB8001E': true,
    '0a1b2c3d4e5f60718293a4b5c6d7e8f9a0b1c2d3': true,
    'cf1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c': false
  };

  let netmuxdRunning = true;

  const megabytes = size => size * 1024 * 1024;

  // The library folder can be changed on the Library tab; the demo remembers the
  // choice only for the lifetime of the page.
  const LIBRARY_FOLDER_DEFAULT = 'C:\\Users\\demo\\Downloads\\ipatool';
  let libraryFolder = LIBRARY_FOLDER_DEFAULT;

  const library = [
    { fileName: 'WhatsApp_24.1.0.ipa', displayName: 'WhatsApp', version: '24.1.0', platform: 'ios', account: 'demo@example.com', extension: '.ipa', sizeBytes: megabytes(204), modifiedAt: 1765450000, metadataSource: 'archive', bundleId: 'net.whatsapp.WhatsApp', minimumOSVersion: '15.1' },
    { fileName: 'Telegram_11.2.3.ipa', displayName: 'Telegram', version: '11.2.3', platform: 'ios', account: 'demo@example.com', extension: '.ipa', sizeBytes: megabytes(113), modifiedAt: 1765440000, metadataSource: 'archive', bundleId: 'ph.telegra.Telegraph', minimumOSVersion: '12.0' },
    { fileName: 'YouTube_19.44.1.ipa', displayName: 'YouTube', version: '19.44.1', platform: 'ios', account: '', extension: '.ipa', sizeBytes: megabytes(196), modifiedAt: 1765350000, metadataSource: 'filename', bundleId: 'com.google.ios.youtube' },
    { fileName: 'Numbers_14.2.pkg', displayName: 'Numbers', version: '14.2', platform: 'macos', account: 'work@example.com', extension: '.pkg', sizeBytes: megabytes(298), modifiedAt: 1765250000, metadataSource: 'archive' },
    { fileName: 'Infuse_7.8.1.ipa', displayName: 'Infuse', version: '7.8.1', platform: 'tvos', account: 'demo@example.com', extension: '.ipa', sizeBytes: megabytes(181), modifiedAt: 1765150000, metadataSource: 'archive' }
  ];

  // Install jobs, by id: a phone takes a couple of seconds per package.
  const installJobs = new Map();
  const pairJobs = new Map();

  const queue = [
    { jobId: 'demo-queue-1', appName: 'KION – оригинальный кинотеатр', bundleId: 'ru.mts.tvh', platform: 'iphone', status: 'downloading', progress: 34, bytesRead: megabytes(70), totalBytes: megabytes(206), createdAt: nowSeconds() - 40 },
    { jobId: 'demo-queue-2', appName: 'Okko: Кино и Сериалы', bundleId: 'ru.more.play', platform: 'iphone', status: 'queued', progress: 0, bytesRead: 0, totalBytes: megabytes(188), position: 1, createdAt: nowSeconds() - 30 },
    { jobId: 'demo-queue-3', appName: 'Infuse', bundleId: 'com.firecore.infuse', platform: 'iphone', status: 'queued', progress: 0, bytesRead: 0, totalBytes: megabytes(181), position: 2, createdAt: nowSeconds() - 20 }
  ];

  const searches = [
    { appId: 1451612172, name: 'KION – оригинальный кинотеатр', bundleId: 'ru.mts.tvh', version: '5.20.3', platforms: ['iphone', 'ipad', 'appletv'] },
    { appId: 448868000, name: 'Okko: Кино и Сериалы', bundleId: 'ru.more.play', version: '14.4.0', platforms: ['iphone', 'ipad', 'appletv'] },
    { appId: 1136220934, name: 'Infuse', bundleId: 'com.firecore.infuse', version: '8.1.2', platforms: ['iphone', 'ipad', 'appletv', 'macos'] },
    { appId: 568903335, name: '1Password 7', bundleId: 'com.agilebits.onepassword-ios', version: '7.9.11', platforms: ['iphone', 'ipad'] },
    { appId: 1289583905, name: 'Pixelmator Pro', bundleId: 'com.pixelmatorteam.pixelmator.x', version: '3.6.14', platforms: ['macos'] },
    { appId: 1207581673, name: 'Duffy - Steps Complication', bundleId: 'com.bigbluefrog.duffy', version: '2.4', platforms: ['iphone', 'watchos'] }
  ];

  const storeApp = (entry, index) => ({
    appId: entry.appId,
    trackId: entry.appId,
    name: entry.name,
    trackName: entry.name,
    bundleId: entry.bundleId,
    artistName: 'Demo Developer',
    version: entry.version,
    price: 0,
    artworkUrl512: '',
    fileSizeBytes: megabytes(80 + index * 7),
    platforms: entry.platforms
  });

  function searchResults(platform) {
    const wanted = String(platform || '').toLowerCase();
    const matched = searches.filter(entry => !wanted || entry.platforms.indexOf(wanted) >= 0);
    const list = matched.length ? matched : searches;
    return list.map(storeApp);
  }

  const purchases = searches.map((entry, index) => ({
    appId: entry.appId,
    bundleId: entry.bundleId,
    name: entry.name,
    version: entry.version,
    tvosVersion: entry.platforms.indexOf('appletv') >= 0 ? '26.1.0' : '',
    purchaseDate: `2026-0${(index % 9) + 1}-1${index % 9} 10:12:00`,
    platforms: entry.platforms,
    hiddenFromStorefront: index % 3 === 2
  }));

  let purchasesFetchedAt = nowSeconds() - 3600;
  let batchCheckJob = null;
  let batchDownloadJob = null;
  const activeDownloads = new Map();

  // ---------- install helpers ----------

  // The install tab gets the same devices the demo describes; a network phone
  // that has not been paired yet is hidden, exactly like the real list does.
  function publicDevice(device) {
    return Object.assign({}, device);
  }

  function startInstallJob(name, device) {
    const id = `demo-install-${Date.now()}-${Math.floor(Math.random() * 1000)}`;
    installJobs.set(id, { id, fileName: name, deviceName: device ? (device.name || device.udid) : '', started: Date.now(), done: false });
    return id;
  }

  // What ideviceinstaller prints, stage by stage: the log panel of the library
  // shows exactly this text.
  const installStages = [
    ['CreatingStagingDirectory', 5],
    ['ExtractingPackage', 15],
    ['InspectingPackage', 20],
    ['TakingInstallLock', 20],
    ['PreflightingApplication', 30],
    ['VerifyingApplication', 40],
    ['CreatingContainer', 50],
    ['InstallingApplication', 60],
    ['PostflightingApplication', 70],
    ['SandboxingApplication', 80],
    ['GeneratingApplicationMap', 90],
    ['Complete', 100]
  ];

  function installLog(name, progress) {
    const lines = [`Copying '${name}' to device... DONE.`, `Installing '${name}'`];
    installStages.forEach(([stage, at]) => {
      if (progress >= at) lines.push(`Install: ${stage} (${at}%)`);
    });
    return lines.join('\n') + '\n';
  }

  function installJobView(job) {
    const elapsed = Date.now() - job.started;
    const done = elapsed > 2600;
    const progress = done ? 100 : Math.min(99, Math.round((elapsed / 2600) * 100));
    return {
      id: job.id,
      fileName: job.fileName,
      deviceName: job.deviceName,
      status: done ? 'completed' : 'installing',
      progress,
      message: done ? 'Install complete' : `Installing ${job.fileName}`,
      log: installLog(job.fileName, progress),
      createdAt: Math.floor(job.started / 1000)
    };
  }

  // ---------- pairing ----------

  function pairJobView(job) {
    const elapsed = Date.now() - job.started;
    if (job.cancelled) {
      return { id: job.id, udid: job.udid, deviceName: job.deviceName, wireless: job.wireless, status: 'cancelled', error: 'Pairing cancelled' };
    }
    if (elapsed > 2400 || job.confirmed) {
      const device = devices.find(item => item.udid === job.udid);
      if (device) device.paired = true;
      return { id: job.id, udid: job.udid, deviceName: job.deviceName, wireless: job.wireless, status: 'completed', log: 'Paired.' };
    }
    return {
      id: job.id,
      udid: job.udid,
      deviceName: job.deviceName,
      wireless: job.wireless,
      status: 'pairing',
      log: 'Waiting for the phone to accept the pairing request...'
    };
  }

  // ---------- Wi-Fi diagnostics ----------

  const tools = [
    { name: 'idevice_id', path: 'C:\\ipatool-webGUI\\tools\\idevice_id.exe', found: true, kind: 'list' },
    { name: 'idevicedeviceinfo', path: 'C:\\ipatool-webGUI\\tools\\idevicedeviceinfo.exe', found: true, kind: 'info' },
    { name: 'ideviceinstaller', path: 'C:\\ipatool-webGUI\\tools\\ideviceinstaller.exe', found: true, kind: 'install' },
    { name: 'idevicepair', path: 'C:\\ipatool-webGUI\\tools\\idevicepair.exe', found: true, kind: 'pair' }
  ];

  const networkSupport = {
    pairTool: { name: 'idevicepair', path: 'C:\\ipatool-webGUI\\tools\\idevicepair.exe', found: true, wirelessUsable: true, manualCommand: '' },
    listSupported: true,
    installSupported: true,
    wirelessPairing: true,
    manualCommand: '',
    listError: ''
  };

  const driverReport = {
    available: true,
    installed: true,
    running: true,
    serviceRunning: true,
    version: '17.0.0.1',
    detail: 'Apple Mobile Device Support (demo)'
  };

  // ---------- routing ----------

  function route(path, params, method, body) {
    // --- status and accounts ---
    if (path === '/api/status') {
      return json({
        success: true,
        authenticated: true,
        os: 'windows',
        version: DEMO_VERSION,
        account: ACCOUNT,
        accounts: [{ id: ACCOUNT.email, email: ACCOUNT.email, name: ACCOUNT.name }],
        activeAccountId: ACCOUNT.email
      });
    }
    if (path === '/api/accounts/activate' || path === '/api/accounts/remove') {
      return json({ success: true, account: ACCOUNT, accounts: [{ id: ACCOUNT.email, email: ACCOUNT.email }] });
    }
    if (path === '/api/icloud/status') return json({ success: true, installed: true, variant: 'classic' });
    if (path === '/api/update-check') {
      return json({
        success: true,
        updateAvailable: false,
        currentVersion: DEMO_VERSION,
        latestVersion: DEMO_VERSION,
        releaseUrl: 'https://github.com/pdx15/ipatool-webGUI/releases'
      });
    }

    // --- search, purchases, versions ---
    if (path === '/api/search' || path === '/api/search/all') {
      const results = searchResults(params.get('platform'));
      const removed = [{ appId: 568903335, name: '1Password 7' }, { appId: 448868000, name: 'Okko (старая версия)' }];
      if (path === '/api/search/all') {
        return json({ success: true, official: { results }, removed: { results: removed } });
      }
      return json({ success: true, results });
    }
    if (path === '/api/removed-apps') return json({ success: true, results: [] });

    if (path === '/api/purchases') {
      const refresh = params.get('refresh') === '1';
      if (refresh) purchasesFetchedAt = nowSeconds();
      return json({
        success: true,
        count: purchases.length,
        items: purchases,
        cached: !refresh,
        fetchedAt: purchasesFetchedAt
      });
    }
    if (path === '/api/save-list') {
      const file = body.filename || 'purchases-demo@example.com.txt';
      return json({ success: true, filename: file, path: `C:\\ipatool-webGUI\\${file}` });
    }
    if (path === '/api/purchase') return json({ success: true, message: 'Licence acquired (demo)' });

    if (path === '/api/versions') {
      const platform = params.get('platform') || 'iphone';
      return json({
        success: true,
        appID: Number(params.get('appId')) || 1451612172,
        name: 'KION – оригинальный кинотеатр',
        bundleID: params.get('bundleId') || 'ru.mts.tvh',
        externalVersionIdentifiers: platform === 'appletv'
          ? ['865120101', '872340102', '883790103']
          : ['854001100', '861220150', '868324193']
      });
    }
    if (path === '/api/version-metadata/batch') {
      const ids = body.versionIds || [];
      const results = {};
      ids.forEach((id, index) => {
        results[id] = {
          success: true,
          displayVersion: `3.${ids.length - index}.0`,
          releaseDate: '2026-09-07',
          minimumOSVersion: body.platform === 'appletv' ? 'tvOS 15.0' : 'iOS 16.0'
        };
      });
      return json({ success: true, results });
    }
    if (path === '/api/version-metadata') {
      return json({ success: true, displayVersion: '3.1.0', releaseDate: '2026-09-07', minimumOSVersion: 'iOS 16.0' });
    }

    // --- downloads and the queue ---
    if (path === '/api/downloads/active') {
      const jobs = Array.from(activeDownloads.values()).map(job => {
        const elapsed = Date.now() - job.startedAt;
        const progress = Math.min(100, Math.round((elapsed / 4000) * 100));
        return Object.assign({}, job, {
          status: progress >= 100 ? 'completed' : 'downloading',
          progress,
          bytesRead: Math.round((job.totalBytes * progress) / 100)
        });
      });
      return json({ success: true, jobs });
    }
    if (path === '/api/download') {
      const jobId = `demo-dl-${Date.now()}`;
      const name = body.appName || body.bundleId || 'DemoApp';
      activeDownloads.set(jobId, {
        id: jobId,
        appName: name,
        bundleId: body.bundleId || 'com.demo.app',
        appId: body.appId || 100000001,
        platform: body.platform || 'iphone',
        progress: 0,
        totalBytes: megabytes(90),
        bytesRead: 0,
        startedAt: Date.now(),
        outputPath: `C:\\ipatool-webGUI\\apps\\${name}_3.1.0.ipa`
      });
      return json({ success: true, jobId });
    }
    if (path === '/api/download/status') {
      const job = activeDownloads.get(params.get('id') || params.get('jobId'));
      if (!job) return json({ success: false, message: 'job not found' }, 404);
      const progress = Math.min(100, Math.round(((Date.now() - job.startedAt) / 4000) * 100));
      return json(Object.assign({ success: true }, job, {
        status: progress >= 100 ? 'completed' : 'downloading',
        progress,
        bytesRead: Math.round((job.totalBytes * progress) / 100)
      }));
    }

    if (path === '/api/queue') return json({ success: true, items: queue, concurrency: 1, paused: false });
    if (path === '/api/queue/move') {
      const at = queue.findIndex(item => item.jobId === body.jobId);
      const to = at + (Number(body.delta) || 0);
      if (at >= 0 && to >= 0 && to < queue.length) {
        const [moved] = queue.splice(at, 1);
        queue.splice(to, 0, moved);
        queue.forEach((item, index) => { item.position = item.status === 'downloading' ? 0 : index + 1; });
      }
      return json({ success: true });
    }
    if (path === '/api/queue/pause-all' || path === '/api/queue/resume-all') {
      const paused = path.endsWith('pause-all');
      queue.forEach(item => { if (item.status !== 'downloading') item.status = paused ? 'paused' : 'queued'; });
      return json({ success: true, paused });
    }
    if (path.indexOf('/api/queue/') === 0) {
      const action = path.slice('/api/queue/'.length);
      const item = queue.find(entry => entry.jobId === body.jobId);
      if (item) {
        if (action === 'pause') item.status = 'paused';
        if (action === 'resume') item.status = 'queued';
        if (action === 'cancel') queue.splice(queue.indexOf(item), 1);
      }
      return json({ success: true });
    }

    // --- local library ---
    // The demo keeps the chosen folder in memory: reloading the page brings the
    // default back, which is exactly what a static page can offer.
    if (path === '/api/library/directory') {
      if (method === 'POST') {
        const next = String(body.path || '').trim();
        libraryFolder = next === '' ? LIBRARY_FOLDER_DEFAULT : next;
      }
      return json({
        success: true,
        directory: libraryFolder,
        defaultDirectory: LIBRARY_FOLDER_DEFAULT,
        isDefault: libraryFolder === LIBRARY_FOLDER_DEFAULT
      });
    }
    if (path === '/api/library/directory/pick') {
      // There is no native dialog behind a web page, so the demo answers with a
      // fixed folder to show what the button does.
      return json({ success: true, path: 'C:\\Users\\demo\\Documents\\ipatool-library' });
    }
    if (path === '/api/library') {
      const sorted = library.slice().sort((a, b) => b.modifiedAt - a.modifiedAt);
      return json({ success: true, directory: libraryFolder, sort: params.get('sort') || 'date', order: params.get('order') || 'desc', items: sorted });
    }
    if (path === '/api/library/install') {
      if (!body.udid) return fail('udid is required');
      const device = devices.find(item => item.udid === body.udid);
      return json({ success: true, jobId: startInstallJob(body.fileName, device), queuePosition: 0 });
    }
    if (path === '/api/library/install-batch') {
      const files = body.fileNames || [];
      if (!body.udid) return fail('udid is required');
      const device = devices.find(item => item.udid === body.udid);
      const jobs = files.map((name, index) => ({
        fileName: name,
        jobId: startInstallJob(name, device),
        queuePosition: index
      }));
      return json({ success: true, jobs, skipped: [] });
    }
    if (path === '/api/library/delete') {
      const at = library.findIndex(item => item.fileName === body.fileName);
      if (at >= 0) library.splice(at, 1);
      return json({ success: true });
    }

    // --- install tab ---
    if (path === '/api/install/devices') {
      return json({
        success: true,
        devices: devices.filter(device => device.paired || !device.network).map(publicDevice),
        tools,
        driver: driverReport,
        listError: '',
        hostOS: 'windows',
        infoTool: tools[1].path,
        installTool: tools[2].path,
        toolsAvailable: true,
        network: networkSupport,
        // The install tab draws its "Wi-Fi discovery is off" banner from here.
        netmuxd: { available: true, running: netmuxdRunning, port: 61000, log: '' }
      });
    }
    if (path === '/api/install/statuses') {
      const ids = String(params.get('jobIds') || '').split(',').filter(Boolean);
      const jobs = ids
        .map(id => installJobs.get(id))
        .filter(Boolean)
        .map(job => {
          const view = installJobView(job);
          return { id: view.id, status: view.status, progress: view.progress, message: view.message, error: '', log: view.log };
        });
      return json({ success: true, jobs });
    }
    if (path === '/api/install/upload') {
      return json({ success: true, jobId: startInstallJob('Uploaded package.ipa', null) });
    }
    if (path === '/api/install/status') {
      // The tab reads the job itself from the answer, not from a wrapper field.
      const job = installJobs.get(params.get('jobId'));
      if (!job) return json({ success: false, message: 'job not found' }, 404);
      return json(installJobView(job));
    }
    if (path === '/api/install/cancel') return json({ success: true });

    if (path === '/api/install/wifi-connections') {
      const udid = String(method === 'POST' ? body.udid : params.get('udid') || '');
      if (!udid) return fail('udid is required');
      if (method === 'POST') wifiSyncing[udid] = !!body.enabled;
      const enabled = !!wifiSyncing[udid];
      return json({
        success: true,
        udid,
        found: true,
        enabled,
        value: enabled ? 'true' : 'false'
      });
    }
    if (path === '/api/install/netmuxd/start' || path === '/api/install/netmuxd/stop') {
      netmuxdRunning = path.endsWith('start');
      return json({ success: true, running: netmuxdRunning, path: 'C:\\ipatool-webGUI\\tools\\netmuxd.exe' });
    }
    if (path === '/api/install/wifi-service/restart') {
      return json({ success: true, message: 'Apple Mobile Device Service restarted (demo)' });
    }
    if (path === '/api/install/wifi-debug') {
      return json({
        success: true,
        hostOS: 'windows',
        tools,
        network: networkSupport,
        driver: driverReport,
        netmuxd: { available: true, running: netmuxdRunning, port: 61000, path: 'C:\\ipatool-webGUI\\tools\\netmuxd.exe', log: 'Adding network device 00008101-000545601EB8001E' },
        bonjour: { name: 'Bonjour Service', found: true, running: true, detail: '1.0.0.0' },
        service: { name: 'Apple Mobile Device Service', found: true, running: true },
        muxdevices: [],
        wifiDevices: devices.filter(device => device.network).map(device => device.udid),
        version: DEMO_VERSION
      });
    }

    if (path === '/api/install/pair') {
      const udid = String(body.udid || '');
      const device = devices.find(item => item.udid === udid);
      if (!device) return fail('unknown device');
      const id = `demo-pair-${Date.now()}`;
      pairJobs.set(id, { id, udid, deviceName: device.name || udid, wireless: !!body.network || !!device.network, started: Date.now() });
      return json({ success: true, jobId: id, command: 'idevicepair -u ' + udid + ' pair' });
    }
    if (path === '/api/install/pair/status') {
      // Same here: the dialog reads job.status straight from the answer.
      const job = pairJobs.get(params.get('jobId'));
      if (!job) return json({ success: false, message: 'job not found' }, 404);
      return json(Object.assign({ success: true }, pairJobView(job)));
    }
    if (path === '/api/install/pair/pin') {
      const job = pairJobs.get(body.jobId);
      if (job) {
        job.confirmed = true;
        job.pin = body.pin || '';
      }
      return json({ success: true });
    }
    if (path === '/api/install/pair/cancel') {
      const job = pairJobs.get(body.jobId);
      if (job) job.cancelled = true;
      return json({ success: true });
    }

    // --- batch tools ---
    if (path === '/api/batch/check') {
      const items = body.items || [];
      batchCheckJob = {
        id: 'demo-check',
        status: 'running',
        total: items.length,
        started: Date.now(),
        items: items.map((item, index) => ({ appId: item.appId, name: item.name || `Demo App ${index + 1}`, status: 'checking' }))
      };
      return json({ success: true, jobId: batchCheckJob.id, total: items.length });
    }
    if (path === '/api/batch/check/status') {
      if (!batchCheckJob) return json({});
      const done = Math.min(batchCheckJob.total, Math.floor((Date.now() - batchCheckJob.started) / 180));
      batchCheckJob.items.forEach((item, index) => {
        if (index < done) {
          item.status = 'available';
          item.version = `2.${index}.0`;
        }
      });
      batchCheckJob.done = done;
      batchCheckJob.progress = batchCheckJob.total ? (done / batchCheckJob.total) * 100 : 100;
      batchCheckJob.status = done >= batchCheckJob.total ? 'completed' : 'running';
      return json(batchCheckJob);
    }
    if (path === '/api/batch/download') {
      const items = body.items || [];
      batchDownloadJob = {
        id: 'demo-batch',
        status: 'running',
        total: items.length,
        started: Date.now(),
        items: items.map((item, index) => ({
          appId: item.appId,
          name: item.name || `Demo App ${index + 1}`,
          status: 'queued',
          progress: 0,
          totalBytes: megabytes(90 + index),
          bytesRead: 0
        }))
      };
      return json({ success: true, batchId: batchDownloadJob.id, total: items.length });
    }
    if (path === '/api/batch/download/skip') return json({ success: true });
    if (path === '/api/batch/download/status') {
      if (!batchDownloadJob) return json({});
      const elapsed = Math.floor((Date.now() - batchDownloadJob.started) / 250);
      batchDownloadJob.items.forEach((item, index) => {
        if (index < elapsed) {
          item.status = 'completed';
          item.progress = 100;
          item.outputPath = `demo/downloads/${item.name}.ipa`;
        } else if (index === elapsed && index < batchDownloadJob.total) {
          item.status = 'downloading';
          item.progress = Math.min(99, ((Date.now() - batchDownloadJob.started) % 9000) / 90);
        }
      });
      const done = batchDownloadJob.items.filter(item => item.status === 'completed').length;
      batchDownloadJob.completedCount = done;
      batchDownloadJob.errors = 0;
      batchDownloadJob.progress = batchDownloadJob.items.reduce((sum, item) => sum + (item.status === 'completed' ? 100 : item.progress || 0), 0) / Math.max(1, batchDownloadJob.total);
      if (done === batchDownloadJob.total) batchDownloadJob.status = 'completed';
      return json(batchDownloadJob);
    }

    if (path === '/api/open-folder') return json({ success: true, path: 'C:\\Users\\demo\\Downloads\\ipatool' });

    return json({ success: true });
  }

  // ---------- fetch replacement ----------

  window.fetch = function demoFetch(input, init) {
    const raw = typeof input === 'string' ? input : (input && input.url) || '';
    const method = String((init && init.method) || (input && input.method) || 'GET').toUpperCase();
    let url;
    try {
      url = new URL(raw, window.location.href);
    } catch (_) {
      return originalFetch(input, init);
    }

    const apiAt = url.pathname.indexOf('/api/');
    if (apiAt < 0) return originalFetch(input, init);

    const path = url.pathname.slice(apiAt);
    const body = requestBody(init && init.body);
    return Promise.resolve(route(path, url.searchParams, method, body));
  };

  // The donate tab shows a QR code the binary renders on the fly; a static site
  // has no endpoint behind it, so the demo hides the empty image instead.
  document.addEventListener('DOMContentLoaded', () => {
    Array.prototype.forEach.call(document.querySelectorAll('img[src="/api/qrcode"]'), img => {
      img.style.display = 'none';
    });
  });
})();
