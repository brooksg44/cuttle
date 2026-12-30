// CuttleHMI: what an operator page needs to talk to a cuttle controller. A page
// in the project's server.hmi folder loads /hmi.css and /hmi.js, then:
//
//   const hmi = CuttleHMI.connect(show)     show(hmi) runs on every update
//   hmi.get('WeightSP')                     a point
//   hmi.get('qcs.sig.WIC_Active')           an input or output of a block, at any depth
//   hmi.set('WeightSP', 81)                 write a setpoint
//   hmi.send('buttons.START')               send an event listed in server.events
//   hmi.error                               why the last write was refused, or ''
//   hmi.online, hmi.fault, hmi.badSources   the health of what is on the screen
//
// Controls that keep themselves up to date; host is an element's id, or nothing to place the result yourself:
//
//   hmi.text('speed', () => hmi.num('ST401_Speed'))            the text of an element
//   hmi.field('grade', 'WeightSP', {label, unit, min, max})    a number entry for a setpoint; see number below
//   hmi.check('modes', 'QcsAuto', 'Automatic')                 a checkbox for a BOOL setpoint
//   hmi.command('cmds', 'Start', () => hmi.send('x.START'), () => hmi.get('seq.Step') === 0)
//                                                              a button, usable while the last function says so
//   hmi.live(f)                                                call f on every update
//   hmi.health(banner)                                         fill a banner; returns a word for what is wrong, or ''
'use strict';
const CuttleHMI = (() => {
  const NS = 'http://www.w3.org/2000/svg';
  const el = (tag, props = {}, ...kids) => { const e = Object.assign(document.createElement(tag), props); e.append(...kids); return e; };
  const svg = (tag, attrs, text) => { const e = document.createElementNS(NS, tag); for (const k in attrs) e.setAttribute(k, attrs[k]); if (text !== undefined) e.textContent = text; return e; };

  function connect(show) {
    let values = new Map(), bad = {};
    const hmi = {
      online: false, fault: '', badSources: [], error: '',
      get: k => values.get(k.toLowerCase()),
      num: (k, digits = 1) => { const v = hmi.get(k); return typeof v === 'number' ? v.toFixed(digits) : '--'; },
      // stale: the device behind a point is not answering, so its value is an old one
      stale: k => k.toLowerCase() in bad,
      set: (name, value) => post('point', name, value),
      send: name => post('event', name),
      live: f => { live.push(f); },
      text: (id, f) => hmi.live(() => { const e = document.getElementById(id), t = f(); if (e.textContent !== t) e.textContent = t; }),
      field(host, point, o) {
        const f = number({ ...o, onset: v => hmi.set(point, o.whole ? Math.round(v) : v) });
        place(host, f.el);
        hmi.live(() => f.show(hmi.get(point)));
        return f.el;
      },
      check(host, point, text, name = text) {
        const c = el('input', { type: 'checkbox' });
        c.setAttribute('aria-label', name);
        c.onchange = () => hmi.set(point, c.checked);
        hmi.live(() => { c.checked = hmi.get(point) === true; });
        return place(host, el('label', {}, c, ' ' + text));
      },
      command(host, text, run, allowed = () => true, name = text) {
        const b = el('button', { textContent: text, disabled: true });
        b.setAttribute('aria-label', name);
        b.onclick = run;
        gates.push(() => { b.disabled = !hmi.online || !values.size || !allowed(); });
        return place(host, b);
      },
      health(banner) {
        const lines = [!hmi.online && values.size ? 'The controller is not answering. These are the last values received.' : '',
          hmi.fault ? 'The controller has halted. ' + hmi.fault : '',
          hmi.online && hmi.badSources.length ? 'The controller has no connection to the machine. Measurements are the last ones received.' : '',
          hmi.error ? 'The controller refused a change. ' + hmi.error : ''].filter(Boolean).join('\n');
        banner.hidden = !lines;
        if (banner.textContent !== lines) banner.textContent = lines;
        return !hmi.online ? (values.size ? 'Controller offline' : 'Connecting') : hmi.fault ? 'Controller halted' : hmi.badSources.length ? 'No machine' : '';
      },
    };
    const live = [], gates = [], place = (host, e) => { if (host) document.getElementById(host).append(e); return e; };
    const update = () => { if (values.size) for (const f of live) f(); for (const f of gates) f(); show(hmi); };
    async function post(what, name, value) {
      const headers = { 'Content-Type': 'application/json' }, token = sessionStorage.getItem('cuttle-token');
      if (token) headers.Authorization = 'Bearer ' + token;
      let err = '';
      try {
        const r = await fetch('/api/' + what, { method: 'POST', headers, body: JSON.stringify({ name, value }) });
        if (r.status === 401) askToken();
        if (!r.ok) err = `${name}: ${(await r.json()).error}`;
      } catch { err = `${name}: the controller did not answer`; }
      hmi.error = err;
      update();
      return !err;
    }
    function askToken() {
      if (document.getElementById('cuttle-token')) return;
      const i = el('input', { id: 'cuttle-token', type: 'password', placeholder: 'write token' });
      i.setAttribute('aria-label', 'Write token');
      i.onchange = () => { sessionStorage.setItem('cuttle-token', i.value); i.remove(); hmi.error = ''; update(); };
      document.querySelector('header').append(i);
      i.focus();
    }
    const offline = () => { hmi.online = false; document.documentElement.classList.add('offline'); update(); };
    let quiet;
    const stream = new EventSource('/api/stream');
    stream.onmessage = e => {
      const s = JSON.parse(e.data);
      values = new Map();
      for (const i of s.instances) for (const k in i.vars) values.set((i.path + '.' + k).toLowerCase(), i.vars[k]);
      for (const p of s.points) values.set(p.name.toLowerCase(), p.value);
      bad = {};
      for (const k in s.quality || {}) bad[k.toLowerCase()] = s.quality[k];
      hmi.fault = (s.faults || []).join('\n');
      hmi.badSources = (s.sources || []).filter(x => x.state !== 'connected').map(x => x.id);
      hmi.online = true;
      document.documentElement.classList.remove('offline');
      // The controller speaks at least every 2 s; a dead network says nothing at all.
      clearTimeout(quiet); quiet = setTimeout(offline, 6000);
      update();
    };
    stream.onerror = offline;
    return hmi;
  }

  // trend draws lines against the clock. series: [{name, color, dashed, get}], where get() gives a number, or
  // anything else when there is nothing to draw. Returns {add(), draw()}: a sample of every line, and a redraw.
  function trend(host, { series, height = 190, seconds = 180, label = 'Trend' }) {
    const L = 50, R = 14, T = 10, B = 24, GAP = 2500;
    const lines = series.map(s => ({ ...s, pts: [] }));
    const fmt = v => Math.abs(v) >= 100 ? v.toFixed(0) : v.toFixed(1), clock = t => new Date(t).toTimeString().slice(3, 8);
    const legend = el('div', { className: 'legend' }), pic = svg('svg', { role: 'img', 'aria-label': label, height });
    for (const s of lines) { const i = el('i'); i.style.background = s.color; s.now = el('b'); legend.append(el('span', {}, i, s.name + ' ', s.now)); }
    host.classList.add('trend'); host.append(legend, pic);
    let cursor = null;
    pic.onpointermove = e => { cursor = e.clientX - pic.getBoundingClientRect().left; draw(); };
    pic.onpointerleave = () => { cursor = null; draw(); };
    function add() {
      const t = Date.now();
      for (const s of lines) {
        const v = s.get();
        if (typeof v === 'number' && isFinite(v)) s.pts.push({ t, v });
        while (s.pts.length && s.pts[0].t < t - seconds * 1000) s.pts.shift();
      }
    }
    function draw() {
      const w = pic.clientWidth, end = Date.now(), start = end - seconds * 1000;
      if (!w) return;
      let lo = Infinity, hi = -Infinity;
      for (const s of lines) for (const p of s.pts) { lo = Math.min(lo, p.v); hi = Math.max(hi, p.v); }
      if (lo > hi) { lo = 0; hi = 1; }
      const pad = (hi - lo) * 0.12 || 1; lo -= pad; hi += pad;
      const x = t => L + (t - start) / (end - start) * (w - L - R), y = v => T + (hi - v) / (hi - lo) * (height - T - B);
      pic.setAttribute('viewBox', `0 0 ${w} ${height}`);
      pic.replaceChildren();
      for (const f of [0, 0.25, 0.5, 0.75, 1]) {
        const v = lo + f * (hi - lo), t = start + f * (end - start);
        pic.append(svg('line', { class: 'g', x1: L, x2: w - R, y1: y(v), y2: y(v) }),
          svg('text', { x: L - 6, y: y(v) + 4, 'text-anchor': 'end' }, hi - lo < 1 ? v.toFixed(2) : fmt(v)),
          svg('text', { x: x(t), y: height - 6, 'text-anchor': f === 1 ? 'end' : 'middle' }, clock(t)));
      }
      const at = cursor !== null && cursor >= L && cursor <= w - R ? start + (cursor - L) / (w - L - R) * (end - start) : null;
      if (at) pic.append(svg('line', { class: 'x', x1: cursor, x2: cursor, y1: T, y2: height - B }), svg('text', { x: cursor + 5, y: T + 10 }, clock(at)));
      for (const s of lines) {
        // A line breaks where nothing was received: the values in between are not known.
        const d = s.pts.map((p, i) => `${i && p.t - s.pts[i - 1].t < GAP ? 'L' : 'M'}${x(p.t).toFixed(1)} ${y(p.v).toFixed(1)}`).join('');
        const line = svg('path', { d, 'stroke-dasharray': s.dashed ? '6 5' : 'none' }); line.style.stroke = s.color;
        pic.append(line);
        let p = s.pts.at(-1);
        if (at) p = s.pts.reduce((a, b) => !a || Math.abs(b.t - at) < Math.abs(a.t - at) ? b : a, null);
        s.now.textContent = p && Math.abs(p.t - (at || end)) < GAP ? fmt(p.v) : '--';
      }
    }
    return { add, draw };
  }

  // number is an entry that writes only on Enter or Set. While it is being edited the live value leaves it alone.
  // Returns {el, show(value)}.
  function number({ label, name = label, unit = '', min = -Infinity, max = Infinity, step = 1, onset }) {
    const input = el('input', { type: 'number', step }), set = el('button', { textContent: 'Set', disabled: true });
    if (isFinite(min)) input.min = min;
    if (isFinite(max)) input.max = max;
    input.setAttribute('aria-label', name + (unit ? ` (${unit})` : '')); set.setAttribute('aria-label', 'Set ' + name);
    const box = el('div', { className: 'field' }, el('span', { textContent: label + (unit ? ` (${unit})` : '') }), el('span', { className: 'row' }, input, set));
    let live = '', editing = false;
    const stop = () => { editing = false; set.disabled = true; box.classList.remove('pending'); input.setCustomValidity(''); input.value = live; };
    input.oninput = () => { editing = true; input.setCustomValidity(''); const p = input.value !== live; set.disabled = !p; box.classList.toggle('pending', p); };
    const commit = async () => {
      if (set.disabled) return;
      const v = input.valueAsNumber;
      if (Number.isNaN(v) || v < min || v > max) { input.setCustomValidity(isFinite(min) && isFinite(max) ? `Enter ${min} to ${max}` : Number.isNaN(v) ? 'Enter a number' : v < min ? `At least ${min}` : `At most ${max}`); input.reportValidity(); return; }
      live = String(v); // until the controller confirms it, or gives back the old value
      if (await onset(v)) stop(); else { editing = true; set.disabled = false; }
    };
    set.onclick = commit;
    input.onkeydown = e => { if (e.key === 'Enter') commit(); if (e.key === 'Escape') stop(); };
    input.onblur = () => { if (set.disabled) stop(); };
    return { el: box, show(v) { live = typeof v === 'number' ? String(+v.toFixed(4)) : ''; if (!editing) input.value = live; else if (input.value === live) stop(); } };
  }

  // theme returns a button that switches between dark and light, and remembers.
  function theme() {
    const root = document.documentElement, b = el('button');
    const use = t => { root.dataset.theme = t; b.textContent = t === 'dark' ? 'Light' : 'Dark'; b.title = `Switch to ${t === 'dark' ? 'light' : 'dark'}`; };
    use(localStorage.getItem('cuttle-theme') || 'dark');
    b.onclick = () => { const t = root.dataset.theme === 'dark' ? 'light' : 'dark'; localStorage.setItem('cuttle-theme', t); use(t); };
    return b;
  }

  return { connect, trend, number, theme, el };
})();
