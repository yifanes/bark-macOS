'use strict';
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
function esc(s) { return String(s == null ? '' : s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#39;'); }
function ic(name, size = 16) { return `<svg class="ic" viewBox="0 0 20 20" width="${size}" height="${size}" aria-hidden="true"><use href="#ic-${name}"/></svg>`; }
function parseDate(iso) { const d = new Date(iso); return isNaN(d.getTime()) ? null : d; }
const pad2 = n => String(n).padStart(2, '0');
function fmtTime(iso) {
  const d = parseDate(iso); if (!d) return '';
  const now = new Date();
  const base = `${pad2(d.getMonth()+1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  return d.getFullYear() === now.getFullYear() ? base : `${d.getFullYear()}-${base}`;
}
async function api(path, opts = {}) {
  const res = await fetch(path, { ...opts, headers: { 'Content-Type': 'application/json', ...(opts.headers || {}) } });
  let data = null; try { data = await res.json(); } catch (_) {}
  if (!res.ok) { const e = new Error((data && data.error) || `请求失败 (${res.status})`); e.status = res.status; throw e; }
  return data;
}
let toastTimer = null;
function toast(msg, kind = 'ok') {
  const el = $('#toast'); $('#toastText').textContent = msg;
  $('#toastIc').innerHTML = ic(kind === 'err' ? 'alert' : 'check', 15);
  el.classList.remove('ok','err'); el.classList.add(kind); el.hidden = false;
  requestAnimationFrame(() => el.classList.add('show'));
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.classList.remove('show'); setTimeout(() => { if (!el.classList.contains('show')) el.hidden = true; }, 260); }, 2600);
}
let confirmResolve = null;
function confirmDlg(title, text) {
  $('#confirmTitle').textContent = title; $('#confirmText').textContent = text;
  const dlg = $('#confirmDlg'); dlg.showModal();
  return new Promise(res => { confirmResolve = res; });
}
$('#confirmOkBtn').addEventListener('click', () => { $('#confirmDlg').close(); confirmResolve && confirmResolve(true); });
$('#confirmCancelBtn').addEventListener('click', () => { $('#confirmDlg').close(); confirmResolve && confirmResolve(false); });

// In the Wails window (?app=1) the macOS traffic lights overlay the header;
// reserve space for them. Headless/browser previews keep the tight padding.
if (new URLSearchParams(location.search).get('app') === '1') document.body.classList.add('app');

const state = { view: 'overview', config: null, records: [], search: '', sort: 'time', collapsedGroups: new Set(), lastPayload: '', stream: { status: '未连接', running: false }, notif: {}, launch: { enabled: false } };

function kv(k, v) { return `<div class="kv"><span>${esc(k)}</span><b>${esc(v == null || v === '' ? '—' : v)}</b></div>`; }
function setConn(kind, text) {
  const el = $('#conn'); el.classList.remove('ok','err','pending'); el.classList.add(kind);
  $('#connText').textContent = text;
}
function levelLabel(l) { return { active: '普通', passive: '静默', timeSensitive: '紧急', critical: '关键' }[l] || l; }
function displayTitle(r) { return (r.title || '').trim() || '未命名推送'; }
function displayBody(r) { return (r.body || '').trim() || (r.subtitle || '').trim() || '无内容'; }
function recordRow(r, idx) {
  const tags = [`<span class="tag ${esc(r.level || 'active')}">${esc(levelLabel(r.level))}</span>`];
  if (r.group) tags.push(`<span class="tag">${esc(r.group)}</span>`);
  if (r.isCall) tags.push(`<span class="tag critical">来电</span>`);
  if (r.isArchive === false) tags.push(`<span class="tag">未归档</span>`);
  if (r.bodyType === 'markdown') tags.push(`<span class="tag">Markdown</span>`);
  return `<article class="rec" data-id="${esc(r.id)}">
    <div style="flex:1;min-width:0">
      <div class="rec-title">${esc(displayTitle(r))}</div>
      ${r.subtitle ? `<div class="rec-sub">${esc(r.subtitle)}</div>` : ''}
      <div class="rec-body">${esc(displayBody(r))}</div>
      <div class="rec-meta">${tags.join('')}<span class="tag">${esc(fmtTime(r.receivedAt))}</span>${r.remoteID ? `<span class="tag mono">id ${esc(r.remoteID)}</span>` : ''}</div>
    </div>
    <div class="row-actions">
      ${r.url ? `<button type="button" class="icon-btn" data-act="open" title="打开链接">${ic('link',15)}</button>` : ''}
      <button type="button" class="icon-btn" data-act="copy" title="复制内容">${ic('copy',15)}</button>
      <button type="button" class="icon-btn" data-act="curl" title="生成 curl 回溯请求">${ic('terminal',15)}</button>
      <button type="button" class="icon-btn" data-act="del" title="删除">${ic('trash',15)}</button>
    </div>
  </article>`;
}
function renderOverview() {
  const cfg = state.config || {};
  const s = state.stream.status || '未连接';
  $('#ovStatus').innerHTML =
    kv('事件流', s) +
    kv('连接中', state.stream.running ? '是' : '否') +
    kv('最近载荷', state.lastPayload ? state.lastPayload.slice(0, 60) + (state.lastPayload.length > 60 ? '…' : '') : '还没有收到推送');
  $('#ovConnectBtn').textContent = state.stream.running ? '断开事件流' : '连接事件流';
  $('#ovDevice').innerHTML =
    kv('Device Key', cfg.deviceKey || '未注册') +
    kv('Stream Token', cfg.streamToken ? '已保存' : '未保存') +
    kv('Provider', cfg.providerID || '') +
    kv('Topic', cfg.topic || '');
  $('#ovServer').innerHTML =
    kv('地址', cfg.serverURL || '') +
    kv('Ping', state.pingMessage || '未测试') +
    kv('服务端信息', state.serverSummary || '未获取');
  const n = state.notif;
  // UNAuthorizationStatus: 0 notDetermined, 1 denied, 2 granted,
  // 3 provisional, 4 ephemeral. UNNotificationSetting: 0 notSupported,
  // 1 disabled, 2 enabled.
  const setting = v => v === 2 ? '已开启' : v === 1 ? '已关闭' : v === 0 ? '不支持' : '未读取';
  $('#ovNotif').innerHTML =
    kv('授权', n.auth != null ? ['未请求','已拒绝','已授权','临时授权','短期授权'][n.auth] || '未知' : '未读取') +
    kv('横幅', setting(n.alert)) +
    kv('声音', setting(n.sound)) +
    kv('通知中心', setting(n.center)) +
    kv('锁屏', setting(n.lock));
}
function renderRecords() {
  const q = state.search.trim().toLowerCase();
  let list = state.records.filter(r => {
    if (!q) return true;
    return [displayTitle(r), r.subtitle, r.body, r.group || '', r.remoteID || ''].join(' ').toLowerCase().includes(q);
  });
  $('#recCount').textContent = list.length;
  $('#recEmpty').hidden = list.length > 0;
  $('#recList').hidden = list.length === 0;
  if (state.sort !== 'group') {
    $('#recList').innerHTML = list.map(r => recordRow(r)).join('');
    return;
  }
  const groups = new Map();
  for (const r of list) {
    const key = (r.group || '').trim() || '未分组';
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(r);
  }
  $('#recList').innerHTML = [...groups.entries()].sort((a, b) => (a[0] === '未分组' ? 1 : b[0] === '未分组' ? -1 : a[1][0].receivedAt < b[1][0].receivedAt ? 1 : -1))
    .map(([k, rs]) => {
      const collapsed = state.collapsedGroups.has(k);
      return `<div class="rec-group" data-group="${esc(k)}">
        <button type="button" class="rec-group-head" aria-expanded="${!collapsed}" title="${collapsed ? '展开' : '折叠'}">
          <span class="rec-group-caret">${collapsed ? '›' : '⌄'}</span>
          <span>${esc(k)}</span>
          <span style="color:var(--muted);font-weight:400">(${rs.length})</span>
        </button>
        ${collapsed ? '' : rs.map(r => recordRow(r)).join('')}
      </div>`;
    }).join('');
}
async function refreshConfig() {
  state.config = await api('/app-api/config');
  const c = state.config;
  $('#srvURL').value = c.serverURL || '';
  $('#encAlgo').value = c.encryption?.algorithm || 'AES128';
  $('#encMode').value = c.encryption?.mode || 'CBC';
  $('#encKey').value = c.encryption?.key || '';
  $('#encIV').value = c.encryption?.iv || '';
  $('#devAppID').value = c.appID || '';
  $('#devProvider').value = c.providerID || '';
  $('#devTopic').value = c.topic || '';
  $('#devKeyView').value = c.deviceKey || '';
  $('#devTokenView').value = c.streamToken || '';
  $('#devStatus').textContent = c.deviceKey ? '已恢复本地注册' : '尚未注册';
  setSwitch($('#swAutoConnect'), !!c.autoConnectOnLaunch);
  renderOverview();
}
async function refreshRecords() {
  state.records = await api('/app-api/records');
  renderRecords(); renderOverview();
}
async function refreshStream() {
  try {
    const s = await api('/app-api/stream/status');
    state.stream = s;
    if (s.status === '已连接') setConn('ok', '已连接');
    else if (s.status.includes('重连') || s.status === '连接中…') setConn('pending', s.status);
    else setConn('', s.status);
  } catch (e) { setConn('err', '状态读取失败'); }
  renderOverview();
}
// Manual probe only: the first launch runs it once automatically, then the
// panel keeps the last result until the user presses 测试权限 again.
async function testPermission() {
  try {
    state.notif = await api('/app-api/notifications/settings');
    renderOverview();
    const auth = state.notif.auth;
    toast(auth === 2 ? '通知已授权' : auth === 1 ? '通知已拒绝' : '未检测到通知授权状态');
    return true;
  } catch (e) { toast(e.message, 'err'); return false; }
}
async function refreshNotif() {
  if (state.config?.notificationPermissionChecked) { renderOverview(); return; }
  if (await testPermission()) {
    try {
      state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, notificationPermissionChecked: true }) });
    } catch (_) {}
  }
  renderOverview();
}
$('#ovTestPermBtn').addEventListener('click', async () => {
  await testPermission();
  try { state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, notificationPermissionChecked: true }) }); } catch (_) {}
});
async function refreshLaunch() {
  try {
    const l = await api('/app-api/launch-at-login');
    state.launch = l;
    setSwitch($('#swLaunch'), !!l.enabled);
    $('#launchDesc').textContent = l.enabled ? '已启用' : '未启用';
  } catch (_) {}
}
function setSwitch(el, on) { el.classList.toggle('on', on); el.setAttribute('aria-checked', String(on)); }
function toggleSwitch(el, on) { setSwitch(el, on); return on; }
function showResult(id, ok, text) {
  const el = $(id); el.hidden = false; el.textContent = text;
  el.classList.toggle('err', !ok);
}
async function pingServer() {
  try {
    const r = await api('/app-api/ping', { method: 'POST' });
    state.pingMessage = r.message || 'ok';
    state.serverSummary = r.info ? `version: ${r.info.version || 'unknown'} · devices: ${r.info.devices ?? 0}` : '';
    renderOverview();
    return true;
  } catch (e) { state.pingMessage = '连接失败'; state.serverSummary = e.message; renderOverview(); return false; }
}
// Manual probe only: the first launch pings once automatically, then the
// card keeps the last result until the user presses 测试 again.
async function refreshServer() {
  if (state.config?.serverPingChecked) { renderOverview(); return; }
  if (await pingServer()) {
    try { state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, serverPingChecked: true }) }); } catch (_) {}
  }
  renderOverview();
}
$('#ovTestServerBtn').addEventListener('click', async () => {
  const ok = await pingServer();
  toast(ok ? `连接正常 · ${state.pingMessage}` : `连接失败 · ${state.serverSummary}`, ok ? 'ok' : 'err');
  try { state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, serverPingChecked: true }) }); } catch (_) {}
});
function switchView(name, persist = true) {
  state.view = name;
  $$('#nav button').forEach(b => b.classList.toggle('on', b.dataset.view === name));
  $$('.view').forEach(v => { v.hidden = v.id !== `view-${name}`; });
  requestAnimationFrame(moveSegThumb);
  if (persist && state.config && state.config.selectedTab !== name) {
    api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, selectedTab: name }) }).catch(() => {});
  }
}
function moveSegThumb() {
  const btn = $(`#nav button[data-view="${state.view}"]`); const thumb = $('#segThumb');
  if (!btn || !thumb) return;
  thumb.style.width = btn.offsetWidth + 'px';
  thumb.style.transform = `translateX(${btn.offsetLeft - 2}px)`;
}
$$('#nav button').forEach(b => b.addEventListener('click', () => switchView(b.dataset.view)));
window.addEventListener('resize', moveSegThumb);
$('#refreshBtn').addEventListener('click', async e => {
  const btn = e.currentTarget; btn.classList.add('spinning');
  await Promise.all([refreshConfig(), refreshRecords(), refreshStream(), refreshNotif(), refreshLaunch(), refreshServer()]);
  btn.classList.remove('spinning');
});
async function toggleStream() {
  try {
    if (state.stream.running) { await api('/app-api/stream/disconnect', { method: 'POST' }); toast('已断开'); }
    else { await api('/app-api/stream/connect', { method: 'POST' }); toast('连接中…'); }
  } catch (e) { toast(e.message, 'err'); }
  await refreshStream();
}
$('#ovConnectBtn').addEventListener('click', toggleStream);
$('#recEmptyConnect').addEventListener('click', toggleStream);
$('#ovTestBtn').addEventListener('click', async () => { try { await api('/app-api/notifications/test', { method: 'POST', body: JSON.stringify({ sound: 'chime' }) }); toast('已触发本地通知测试'); } catch (e) { toast(e.message, 'err'); } });
$('#ovAuthBtn').addEventListener('click', async () => { try { const r = await api('/app-api/notifications/request-auth', { method: 'POST' }); toast(r.granted ? '已授权' : '未授权'); await testPermission(); } catch (e) { toast(e.message, 'err'); } });
$('#ovOpenNotifBtn').addEventListener('click', () => api('/app-api/notifications/open-settings', { method: 'POST' }).catch(e => toast(e.message, 'err')));
$('#srvSaveBtn').addEventListener('click', async () => {
  try {
    const cfg = { ...state.config, serverURL: $('#srvURL').value.trim() };
    state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify(cfg) });
    const ok = await pingServer();
    showResult('#srvResult', ok, ok ? `已保存 · ${state.pingMessage}` : state.serverSummary);
    if (ok) toast('服务端配置已保存'); else toast('连接测试失败', 'err');
  } catch (e) { showResult('#srvResult', false, e.message); toast(e.message, 'err'); }
});
$('#encSaveBtn').addEventListener('click', async () => {
  try {
    const cfg = { ...state.config, encryption: { algorithm: $('#encAlgo').value, mode: $('#encMode').value, key: $('#encKey').value, iv: $('#encIV').value } };
    state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify(cfg) });
    showResult('#encResult', true, '已保存'); toast('加密配置已保存');
  } catch (e) { showResult('#encResult', false, e.message); toast(e.message, 'err'); }
});
$('#encKeyEye').addEventListener('click', () => { const i = $('#encKey'); i.type = i.type === 'password' ? 'text' : 'password'; });
$('#swAutoConnect').addEventListener('click', async () => {
  const on = toggleSwitch($('#swAutoConnect'), !state.config?.autoConnectOnLaunch);
  try { state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, autoConnectOnLaunch: on }) }); toast(on ? '已开启启动后自动连接' : '已关闭'); }
  catch (e) { toast(e.message, 'err'); await refreshConfig(); }
});
$('#swLaunch').addEventListener('click', async () => {
  try {
    const r = await api(state.launch.enabled ? '/app-api/launch-at-login/disable' : '/app-api/launch-at-login/enable', { method: 'POST' });
    state.launch = r; setSwitch($('#swLaunch'), !!r.enabled); $('#launchDesc').textContent = r.enabled ? '已启用' : '未启用';
    toast(r.enabled ? '已启用登录时启动' : '已关闭');
  } catch (e) { toast(e.message, 'err'); }
});
$('#openLoginSettingsBtn').addEventListener('click', () => api('/app-api/launch-at-login/open-settings', { method: 'POST' }).catch(e => toast(e.message, 'err')));
$('#devSaveBtn').addEventListener('click', async () => {
  try {
    state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, appID: $('#devAppID').value.trim(), providerID: $('#devProvider').value.trim(), topic: $('#devTopic').value.trim() }) });
    showResult('#devResult', true, '已保存'); toast('设备配置已保存');
  } catch (e) { showResult('#devResult', false, e.message); toast(e.message, 'err'); }
});
$('#devRegisterBtn').addEventListener('click', async () => {
  try {
    const r = await api('/app-api/register', { method: 'POST' });
    await refreshConfig();
    showResult('#devResult', true, `注册成功 · key: ${r.device_key || r.key || '未返回'}`);
    toast('注册成功');
  } catch (e) { showResult('#devResult', false, e.message); toast(e.message, 'err'); }
});
function bindEye(btnId, inputId) { $(btnId).addEventListener('click', () => { const i = $(inputId); i.type = i.type === 'password' ? 'text' : 'password'; }); }
bindEye('#devKeyEye', '#devKeyView'); bindEye('#devTokenEye', '#devTokenView');
async function copyVal(text, msg) {
  // Prefer the WebView clipboard (reliable in WKWebView); fall back to the
  // native NSPasteboard endpoint.
  try { await navigator.clipboard.writeText(text); toast(msg || '已复制'); return; }
  catch (_) {}
  try { await api('/app-api/clipboard', { method: 'POST', body: JSON.stringify({ text }) }); toast(msg || '已复制'); }
  catch (e) { toast(e.message, 'err'); }
}
$('#devKeyCopy').addEventListener('click', () => copyVal($('#devKeyView').value, 'Device Key 已复制'));
$('#devTokenCopy').addEventListener('click', () => copyVal($('#devTokenView').value, 'Stream Token 已复制'));
$('#recSearch').addEventListener('input', e => { state.search = e.target.value; $('#recSearchClear').hidden = !state.search; renderRecords(); });
$('#recSearchClear').addEventListener('click', () => { $('#recSearch').value = ''; state.search = ''; $('#recSearchClear').hidden = true; renderRecords(); $('#recSearch').focus(); });
$$('#recSortSeg button').forEach(b => b.addEventListener('click', () => {
  state.sort = b.dataset.sort;
  $$('#recSortSeg button').forEach(x => { x.classList.toggle('on', x === b); x.setAttribute('aria-selected', String(x === b)); });
  requestAnimationFrame(moveRecSegThumb);
  renderRecords();
}));
function moveRecSegThumb() {
  const seg = $('#recSortSeg'); const thumb = $('#recSegThumb'); const btn = $(`#recSortSeg button.on`);
  if (!seg || !thumb || !btn) return;
  thumb.style.width = btn.offsetWidth + 'px';
  thumb.style.transform = `translateX(${btn.offsetLeft - 2}px)`;
}
$('#recClearBtn').addEventListener('click', async () => {
  if (!(await confirmDlg('清空历史记录', '将删除全部通知记录，此操作不可恢复。'))) return;
  await api('/app-api/records', { method: 'DELETE' }); toast('历史记录已清空'); await refreshRecords();
});
function shellQuote(s) { return `'${String(s).replace(/'/g, `'\\''`)}'`; }
function buildCurl(rec) {
  const cfg = state.config || {};
  const base = (cfg.serverURL || '').replace(/\/+$/, '');
  const deviceKey = cfg.deviceKey || '';
  let raw = {};
  try { raw = JSON.parse(rec.rawPayload || '{}'); } catch (_) {}
  // Prefer the original payload (has device_key / original fields); fall
  // back to rebuilding from the resolved record fields.
  const body = Object.keys(raw).length ? raw : {
    title: rec.title, subtitle: rec.subtitle, body: rec.body,
    group: rec.group, url: rec.url, sound: rec.soundName,
    level: rec.level, volume: rec.volume, call: rec.isCall,
    device_key: deviceKey,
  };
  if (!body.device_key && deviceKey) body.device_key = deviceKey;
  const push = `curl -sS -X POST ${shellQuote(base + '/push')} \\\n  -H 'Content-Type: application/json' \\\n  -d ${shellQuote(JSON.stringify(body))}`;
  const title = encodeURIComponent(displayTitle(rec));
  const q = new URLSearchParams();
  if (rec.body) q.set('body', rec.body);
  if (rec.subtitle) q.set('subtitle', rec.subtitle);
  if (rec.group) q.set('group', rec.group);
  if (rec.url) q.set('url', rec.url);
  if (rec.soundName) q.set('sound', rec.soundName.replace(/\.caf$/, ''));
  if (rec.level && rec.level !== 'active') q.set('level', rec.level);
  if (rec.volume != null) q.set('volume', String(rec.volume));
  if (rec.isCall) q.set('call', '1');
  const path = `curl -sS -X POST ${shellQuote(base + '/' + encodeURIComponent(deviceKey) + '/' + title + (q.toString() ? '?' + q.toString() : ''))}`;
  return { push, path };
}
function showCurl(rec) {
  const c = buildCurl(rec);
  $('#curlPushPre').textContent = c.push;
  $('#curlPathPre').textContent = c.path;
  $('#curlDlg').showModal();
}
async function deleteRecord(id, title) {
  if (!(await confirmDlg('删除记录', `确定删除「${title}」吗？`))) return;
  try {
    await api(`/app-api/records/${encodeURIComponent(id)}`, { method: 'DELETE' });
    toast('已删除记录');
    await refreshRecords();
  } catch (e) { toast(e.message, 'err'); }
}
async function handleRecordAction(btn) {
  const row = btn.closest('.rec'); const id = row?.dataset.id;
  const rec = state.records.find(r => r.id === id);
  if (!rec) return;
  if (btn.dataset.act === 'copy') await copyVal((rec.copyText || '').trim() || [rec.title, rec.subtitle, rec.body].filter(Boolean).join('\n'));
  else if (btn.dataset.act === 'open' && rec.url) { try { await api('/app-api/open-url', { method: 'POST', body: JSON.stringify({ url: rec.url }) }); } catch (err) { toast(err.message, 'err'); } }
  else if (btn.dataset.act === 'curl') showCurl(rec);
  else if (btn.dataset.act === 'del') await deleteRecord(id, displayTitle(rec));
}
$('#recList').addEventListener('click', async e => {
  const head = e.target.closest('.rec-group-head');
  if (head) {
    const group = head.closest('.rec-group').dataset.group;
    if (state.collapsedGroups.has(group)) state.collapsedGroups.delete(group); else state.collapsedGroups.add(group);
    renderRecords();
    return;
  }
  const btn = e.target.closest('button[data-act]'); if (!btn) return;
  await handleRecordAction(btn);
});
let curlFeedbackTimer = null;
async function copyCurl(id, label) {
  try {
    try { await navigator.clipboard.writeText($(id).textContent); }
    catch (_) { await api('/app-api/clipboard', { method: 'POST', body: JSON.stringify({ text: $(id).textContent }) }); }
    const el = $('#curlFeedback'); el.textContent = `${label}已复制`; el.hidden = false;
    clearTimeout(curlFeedbackTimer);
    curlFeedbackTimer = setTimeout(() => { el.hidden = true; }, 1600);
  } catch (e) { toast(e.message, 'err'); }
}
$('#curlCloseBtn').addEventListener('click', () => $('#curlDlg').close());
$('#curlCopyPushBtn').addEventListener('click', () => copyCurl('#curlPushPre', 'curl /push '));
$('#curlCopyPathBtn').addEventListener('click', () => copyCurl('#curlPathPre', 'curl 路径版 '));
function connectEvents() {
  const es = new EventSource('/app-api/events');
  es.addEventListener('record', ev => {
    try {
      const rec = JSON.parse(ev.data);
      state.records = [rec, ...state.records.filter(r => r.id !== rec.id)].slice(0, 200);
      state.lastPayload = rec.rawPayload || '';
      renderRecords(); renderOverview();
    } catch (_) {}
  });
  es.onerror = () => { /* auto-reconnect by EventSource */ };
}
(async () => {
  await Promise.all([refreshConfig(), refreshRecords(), refreshStream(), refreshNotif(), refreshLaunch(), refreshServer()]);
  if (!state.config?.firstLaunchDone) {
    // First launch (including migration from the old app): always overview,
    // then remember it so later launches restore the last tab.
    switchView('overview', false);
    try { state.config = await api('/app-api/config', { method: 'PUT', body: JSON.stringify({ ...state.config, selectedTab: 'overview', firstLaunchDone: true }) }); } catch (_) {}
  } else {
    const tab = (state.config?.selectedTab || 'overview');
    if (['overview','server','device','records'].includes(tab)) switchView(tab, false); else switchView('overview', false);
  }
  moveSegThumb();
  moveRecSegThumb();
  setInterval(refreshStream, 5000);
  connectEvents();
})();
