'use strict';
const $ = s => document.querySelector(s);
const all = s => [...document.querySelectorAll(s)];
function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text != null) node.textContent = text;
  return node;
}
function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const use = document.createElementNS(svg.namespaceURI, 'use');
  use.setAttribute('href', '/icons.svg#' + name);
  svg.setAttribute('aria-hidden', 'true');
  svg.append(use);
  return svg;
}
all('[data-icon]').forEach(n => n.replaceWith(icon(n.dataset.icon)));
let model, tab = 'all', toastTimer, timer, stopped = false, requestId = 0, lastList = '';
const jobs = [];
const params = new URLSearchParams(location.hash.slice(1));
if (location.hash) history.replaceState(null, '', '/');
const os = /Android|iPhone|iPad|Windows|Mac/.exec(navigator.userAgent)?.[0] || '电脑';
$('#name').value = os + ' · ' + String(Math.floor(Math.random() * 900 + 100));
function status(text, off = false) {
  $('#status span').textContent = text;
  $('#status').classList.toggle('off', off);
}
function toast(text) {
  clearTimeout(toastTimer);
  $('#toast').textContent = text;
  $('#toast').hidden = false;
  toastTimer = setTimeout(() => $('#toast').hidden = true, 3000);
}
function modal(title, lines, confirm, action) {
  $('dialog h3').textContent = title;
  $('#body').replaceChildren(...lines.map(t => typeof t === 'string' ? el('p', '', t) : t));
  $('#cancel').hidden = !action;
  $('#ok').textContent = confirm || '知道了';
  $('#ok').onclick = async () => {
    $('dialog').close();
    if (action) try { await action(); } catch (e) { toast(e.message); }
  };
  $('dialog').showModal();
}
$('#close').onclick = $('#cancel').onclick = () => $('dialog').close();
$('#help').onclick = () => modal('使用帮助', [
  '1. 两台电脑在同一局域网打开轻传 1.1，点击「附近设备」中的电脑，核对数字并由对方允许加入。新标签页用于互传，原标签页保留自己的空间。', 
  '只使用浏览器的同事可以通过邀请链接、扫码或地址和连接码加入。',
  '2. 拖入文件或点击「选择文件」即可共享。文件夹请先压缩成 ZIP。所有已加入的设备都能查看和下载。',
  '3. 同事发来的文件自动保存到发起人的接收文件夹。其他设备需点击下载。传输期间请保持电脑唤醒。',
  '4. 连接不上时，请检查是否使用了访客 Wi-Fi、网络隔离或代理，并允许轻传访问专用网络。',
  '轻传使用局域网 HTTP 明文传输，仅适合可信网络。请妥善保管连接码，使用完毕后点击退出。'
]);
async function api(path, body) {
  let res;
  try {
    res = await fetch('/api/' + path, body === undefined ? {} : {
      method: 'POST', headers: {'X-Qingchuan': '1', 'Content-Type': 'application/json'},
      body: JSON.stringify(body)
    });
  } catch { throw Error('连接已断开，请检查网络和发起设备'); }
  if (!res.ok) throw Object.assign(Error((await res.text()).trim()), {status: res.status});
  return res.status === 204 ? null : res.json();
}
function show(view) {
  for (const id of ['room','login','end','waiting']) $('#' + id).hidden = view !== id;
  $('#exit').hidden = view !== 'room';
}
function clearJobs() {
  for (const j of jobs.splice(0)) j.req?.abort();
  lastList = '';
  $('#list').replaceChildren();
}
function loginScreen() {
  clearTimeout(timer);
  requestId++;
  model = null;
  clearJobs();
  $('dialog').close();
  show('login');
  status('等待加入', true);
}
async function join(body) {
  $('#form button').disabled = true;
  $('#error').textContent = '';
  try {
    await api('login', body);
    $('#pin').value = '';
    await sync();
  } catch (e) {
    loginScreen();
    $('#error').textContent = e.message;
  } finally { $('#form button').disabled = false; }
}
$('#form').onsubmit = e => {
  e.preventDefault();
  join({name: $('#name').value.trim(), code: $('#pin').value});
};
async function sync() {
  const seq = ++requestId;
  clearTimeout(timer);
  try {
    const data = await api('state');
    if (seq !== requestId || stopped) return;
    if (model && model.me.id !== data.me.id) clearJobs();
    model = data;
    show('room');
    const host = data.me.owner;
    status(data.offline ? '未连接局域网' : data.testing ? '本机测试' : '局域网已连接', data.offline);
    $('#people span').textContent = '空间内 ' + data.people.length + ' 台';
    renderNearby(data);
    $('#invite').hidden = $('#folder').hidden = !host;
    $('#guest').hidden = host;
    $('#exit span').textContent = host ? '退出' : '离开';
    $('#exit').title = host ? '退出轻传' : '离开空间';
    if (host) {
      $('#folder').title = '打开接收文件夹 · ' + data.folder;
      $('#address span').textContent = data.offline ? '仅本机可用' : data.address;
      $('#copy').disabled = $('#address').disabled = $('#reset').disabled = data.offline;
      $('#qrBox').hidden = data.offline;
      $('#code').textContent = data.offline ? '—' : data.code;
      if (!data.offline && $('#qr').dataset.code !== data.code) {
        $('#qr').dataset.code = data.code;
        $('#qr').src = '/api/qr?t=' + Date.now();
      }
      $('#hint').textContent = data.offline ? '请接入局域网后退出并重新启动轻传' : '同事打开链接或扫码即可加入';
    } else {
      $('#guest .host b').textContent = data.host;
      $('#guest > b').textContent = data.me.name;
    }
    render();
  } catch (e) {
    if (seq !== requestId || stopped) return;
    if (e.status === 401) {
      const hadSession = !!model;
      loginScreen();
      if (hadSession) $('#error').textContent = '连接已失效，请向发起人获取新连接码';
      return;
    }
    status('连接已断开，正在重试', true);
    if (!model) { show('login'); $('#error').textContent = e.message; }
  }
  if (seq === requestId && !stopped) timer = setTimeout(sync, 2200);
}
$('#people').onclick = () => {
  const nodes = model.people.sort((a,b) => Number(b.owner)-Number(a.owner)).map(p => {
    const line = el('div','person');
    line.append(icon(/Android|iPhone/.test(p.name)?'Smartphone':'Monitor'),
      el('span','',p.name + (p.owner ? ' · 发起人' : '') + (p.id === model.me.id ? '（我）' : '')), el('i','dot'));
    return line;
  });
  modal('在线设备', nodes);
};
async function copy(text) {
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(text);
    else {
      const field = el('textarea');
      field.value = text;
      document.body.append(field);
      field.select();
      const done = document.execCommand('copy');
      field.remove();
      if (!done) throw Error();
    }
    toast('已复制到剪贴板');
  } catch { modal('请手动复制', [text]); }
}
$('#address').onclick = () => copy('http://' + model.address);
$('#copy').onclick = () => copy('http://' + model.address + '/#join=' + model.code);
$('#folder').onclick = () => api('folder',{}).catch(e => toast(e.message));
$('#reset').onclick = () => modal('更换连接码？', [
  '所有同事将断开连接，当前列表中的文件将停止共享。已保存的文件会保留。'
], '确认换码', async () => {
  await api('reset', {});
  clearJobs();
  await sync();
  toast('已更换连接码');
});
$('#exit').onclick = () => {
  const host = model.me.owner;
  modal(host ? '退出轻传？' : '离开传输空间？', [host ?
    '所有设备将断开连接，传输会中断。收到的文件仍保存在 ' + model.folder :
    '你已发送的文件仍会保留在发起人的电脑上。'], host ? '结束共享' : '离开', async () => {
    await api(host ? 'stop' : 'leave', {});
    loginScreen();
    if (host) {
      stopped = true;
      show('end');
      status('已退出', true);
    }
  });
};
function size(n) {
  const unit = ['B','KB','MB','GB','TB'];
  let i = 0;
  while (n >= 1024 && i < 4) { n /= 1024; i++; }
  return Number(n.toFixed(i ? 1 : 0)) + ' ' + unit[i];
}
function type(name) {
  const ext = name.toLowerCase().split('.').pop();
  if (/^(png|gif|jpe?g|webp|svg|heic)$/.test(ext)) return ['FileImage','pic'];
  if (/^(mp4|mov|avi|mkv|webm)$/.test(ext)) return ['FileVideo','pic'];
  if (/^(mp3|wav|aac|m4a)$/.test(ext)) return ['FileAudio','pic'];
  if (/^(zip|rar|7z|tar|gz)$/.test(ext)) return ['FileArchive','zip'];
  if (/^(csv|xlsx?|numbers)$/.test(ext)) return ['Sheet','xls'];
  if (/^(pptx?|key)$/.test(ext)) return ['Presentation','pdf'];
  if (/^(pdf|docx?|txt|md|pages)$/.test(ext)) return ['FileText',ext === 'pdf' ? 'pdf' : ''];
  return ['File',''];
}
function action(symbol, title, fn) {
  const btn = el('button');
  btn.title = title;
  btn.setAttribute('aria-label',title);
  btn.append(icon(symbol));
  btn.onclick = fn;
  return btn;
}
function row(file, job) {
  const line = el('div','file');
  const [symbol, tone] = type(file.name);
  const tile = el('div','filetype ' + tone);
  tile.append(icon(symbol));
  const info = el('div','info');
  const name = el('b','',file.name);
  name.title = file.name;
  const meta = el('div','meta');
  info.append(name, meta);
  line.append(tile,info);
  if (job) {
    if (job.error) {
      meta.append(el('span','warn',job.error));
      line.append(action('RotateCw','重试', () => {job.error = ''; pump();}));
    } else {
      meta.append(el('span','',job.message || '等待发送'));
      const progress = el('progress');
      progress.max = 100;
      progress.value = job.percent || 0;
      info.append(progress);
    }
    line.append(action('X',job.error ? '移除' : '取消发送', () => {
      jobs.splice(jobs.indexOf(job),1);
      job.req?.abort();
      pump();
    }));
  } else {
    const mine = file.by === model.me.id;
    const stamp = new Date(file.time).toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit',hour12:false});
    const label = mine ? '我发送的' : (model.me.owner ? '已保存 · ' : '来自 ') + file.sender;
    meta.append(icon(mine ? 'ArrowUpRight' : 'ArrowDownLeft'),el('span','',label + '  ·  ' + size(file.size) + '  ·  ' + stamp));
    const link = el('a');
    link.href = '/api/file/' + file.id;
    link.title = '下载 ' + file.name;
    link.append(icon('Download'), el('span','','下载'));
    line.append(link);
    if (mine || model.me.owner) line.append(action('X','停止共享', () =>
      modal('停止共享？', ['将从所有设备的列表中移除「' + file.name + '」。已保存的副本会保留。'], '停止共享', async () => {
        await api('remove/' + file.id, {});
        await sync();
      })));
  }
  return line;
}
function visibleFiles() {
  return model.files.filter(f => tab === 'all' || (tab === 'out') === (f.by === model.me.id));
}
function render() {
  if (!model) return;
  const files = visibleFiles();
  const queue = tab === 'in' ? [] : jobs;
  const key = JSON.stringify([tab,files.map(f=>f.id),queue.map(j=>[j.file.name,j.message,j.error,j.percent])]);
  if (key === lastList) return;
  lastList = key;
  $('#list').replaceChildren(...queue.map(j => row(j.file,j)), ...files.reverse().map(f => row(f)));
  $('#empty').hidden = !!(files.length || queue.length);
  $('#empty span').textContent = {all:'暂无传输记录',out:'暂无发送记录',in:'暂无接收记录'}[tab];
  $('#zip').hidden = files.length < 2;
}
$('#zip').onclick = () => {
  const files = visibleFiles();
  if (files.length > 100) {
    const links = [];
    for(let start = 0; start < files.length; start += 100) {
      const batch = files.slice(start,start+100);
      const link = el('a','secondary','下载第 ' + (start + 1) + ' 至 ' + (start + batch.length) + ' 个文件');
      link.href = '/api/zip?ids=' + batch.map(f=>f.id).join(',');
      links.push(link);
    }
    return modal('分批下载',links);
  }
  location.href = '/api/zip?ids=' + files.map(f => f.id).join(',');
};
function selectTab(id) {
  tab = id;
  all('nav button').forEach(b => b.classList.toggle('active', b.dataset.tab === tab));
  render();
}
all('nav button').forEach(b => b.onclick = () => selectTab(b.dataset.tab));
function pump() {
  while (model && jobs.filter(j=>j.req).length < 2) {
    const job = jobs.find(j=>!j.req && !j.error);
    if (!job) break;
    const req = job.req = new XMLHttpRequest();
    req.open('POST','/api/upload');
    req.setRequestHeader('X-Qingchuan','1');
    req.setRequestHeader('X-File-Name',encodeURIComponent(job.file.name));
    const start = performance.now();
    let last = 0;
    job.message = '正在发送';
    job.percent = 0;
    req.upload.onprogress = e => {
      const now = performance.now();
      if (now-last < 150 && e.loaded < e.total) return;
      last = now;
      job.percent = Math.floor(100 * e.loaded / (e.total || 1));
      job.message = job.percent + '% · ' + size(e.loaded) + ' / ' + size(job.file.size) + ' · ' + size(e.loaded * 1000 / Math.max(1,now-start)) + '/s';
      render();
    };
    req.onloadend = () => {
      if (!jobs.includes(job)) return;
      job.req = null;
      if (req.status === 200) {
        jobs.splice(jobs.indexOf(job),1);
        const file = JSON.parse(req.responseText);
        if (!model.files.some(f=>f.id===file.id)) model.files.push(file);
        sync();
      } else {
        job.error = req.responseText.trim() || '发送失败，请检查网络或文件权限';
        if (req.status === 401) sync();
      }
      pump();
    };
    req.send(job.file);
  }
  render();
}
function send(files) {
  if (!model || !files.length) return;
  jobs.push(...Array.from(files, file => ({file})));
  selectTab('all');
  pump();
}
$('#choose').onclick = () => $('#picker').click();
$('#picker').onchange = e => {send(e.target.files);e.target.value = '';};
const drop = $('#drop');
window.ondragover = e => {e.preventDefault(); if (model) drop.classList.add('drag');};
window.ondragleave = e => {if (!e.relatedTarget) drop.classList.remove('drag');};
window.ondrop = e => {
  e.preventDefault();
  drop.classList.remove('drag');
  if ([...e.dataTransfer.items].some(i => i.webkitGetAsEntry?.()?.isDirectory)) {
    toast('请先把文件夹压缩成 ZIP，再拖入发送');
    return;
  }
  send(e.dataTransfer.files);
};
window.onbeforeunload = e => { if (jobs.some(j=>j.req)) { e.preventDefault(); e.returnValue = ''; } };
document.addEventListener('visibilitychange', () => {if (!document.hidden && model) sync();});
let nearbyKey = '', waitingTicket, pollTimer;
function renderNearby(data) {
  const visible = data.me.owner && !data.offline && !data.testing;
  $('#nearby').hidden = !visible;
  if (!visible) return;
  const key = JSON.stringify([data.peers,data.pending,data.discoverable,data.discoveryReady,data.me.name]);
  if (key === nearbyKey) return;
  nearbyKey = key;
  const count = data.peers.length;
  $('#total').textContent = count;
  $('#myName').textContent = '本机 · ' + data.me.name;
  const button = $('#visibility');
  button.replaceChildren(icon(data.discoverable ? 'Eye' : 'EyeOff'),data.discoverable ? '本机可见' : '本机已隐藏');
  button.title = data.discoverable ? '点击隐藏本机，不再接受附近设备申请' : '点击让附近设备发现本机';
  button.setAttribute('aria-pressed',String(data.discoverable));
  $('#peers').replaceChildren(...data.peers.map(p => {
    const link = el('a','peer');
    const hash = new URLSearchParams({request:p.id,name:data.me.name});
    link.href = 'http://' + p.address + '/#' + hash;
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
    const description = el('div');
    const platform = ({darwin:'Mac',windows:'Windows'})[p.os] || '电脑';
    description.append(el('b','',p.name),el('small','',platform + ' · ' + p.address.split(':')[0]));
    link.append(icon('Monitor'),description,el('span','','申请加入'),icon('ArrowUpRight'));
    link.title = '申请加入 ' + p.name + ' 的空间 · ' + p.address;
    return link;
  }));
  $('#discoveryHint').hidden = count > 0 && data.discoveryReady;
  $('#discoveryHint').textContent = data.discoveryReady ?
    '正在查找同一局域网内的电脑，请让同事也打开轻传 1.1 并保持本机可见。' :
    '附近发现暂不可用。请检查局域网权限，或通过右侧邀请链接加入。';
  document.title = (data.pending.length ? '有连接申请 · ' : '') + '轻传 · 局域网文件互传';
  $('#pending').replaceChildren(...data.pending.map(a => {
    const box = el('div','request');
    const description = el('div');
    description.append(el('b','',a.name + ' 申请加入 · ' + a.ip),
      el('small','','请核对数字。允许后，对方可下载本空间全部文件并向你发送文件。'));
    const buttons = el('div','buttons');
    const deny = el('button','deny','拒绝');
    const allow = el('button','primary allow','允许加入');
    buttons.append(deny, allow);
    async function decide(yes) {
      allow.disabled = deny.disabled = true;
      try {
        await api('decide',{id:a.id,allow:yes});
        toast(yes ? '已允许对方加入' : '已拒绝连接');
      } catch (e) { toast(e.message); }
      finally { allow.disabled = deny.disabled = false; await sync(); }
    }
    allow.onclick = () => decide(true);
    deny.onclick = () => decide(false);
    box.append(description,el('strong','',a.check),buttons);
    return box;
  }));
}
$('#visibility').onclick = async () => {
  try {
    const visible = !model.discoverable;
    await api('visibility',{visible});
    await sync();
    toast(visible ? '本机已对附近设备可见' : '已隐藏本机，现有连接不受影响');
  } catch (e) {toast(e.message);}
};
function waitEnded(reason) {
  clearTimeout(pollTimer);
  waitingTicket = null;
  $('#waiting h1').textContent = reason;
  $('#match').hidden = $('#waitHint').hidden = true;
  $('#waitText').textContent = '可关闭此页，返回自己的轻传窗口重新发起申请。';
  $('#withdraw').textContent = '使用连接码加入';
  $('#withdraw').onclick = loginScreen;
  status('未加入',true);
}
async function requestAccess() {
  show('waiting');
  status('正在申请');
  $('#withdraw').disabled = true;
  $('#name').value = params.get('name') || $('#name').value;
  try {
    const request = await api('ask',{target:params.get('request'),name:$('#name').value});
    if (request.joined) return sync();
    waitingTicket = {id:request.id,ticket:request.ticket};
    $('#waitText').textContent = '正在申请加入「' + request.host + '」的空间';
    $('#match').textContent = request.check;
    $('#withdraw').disabled = false;
    $('#withdraw').onclick = () => {
      api('poll',{...waitingTicket,cancel:true}).catch(()=>{});
      waitEnded('已取消申请');
    };
    const deadline = Date.now() + 82000;
    async function poll() {
      if (!waitingTicket) return;
      if (Date.now() > deadline) return waitEnded('连接申请已过期');
      try {
        const result = await api('poll',waitingTicket);
        if (!waitingTicket) return;
        if (result.joined) {
          waitingTicket = null;
          await sync();
          return;
        }
        pollTimer = setTimeout(poll,1100);
      } catch (e) { if (waitingTicket) waitEnded(e.message); }
    }
    poll();
  } catch (e) {
    $('#withdraw').disabled = false;
    waitEnded(e.message);
  }
}
window.addEventListener('pagehide', () => {
  if (waitingTicket) fetch('/api/poll',{method:'POST',keepalive:true,headers:{'X-Qingchuan':'1','Content-Type':'application/json'},body:JSON.stringify({...waitingTicket,cancel:true})}).catch(()=>{});
});

if (params.has('request')) requestAccess();
else if (params.has('host')) join({host:params.get('host')});
else if (params.has('join')) {
  $('#pin').value = params.get('join');
  join({code:$('#pin').value,name:$('#name').value});
} else sync();
