(function () {
  'use strict';

  const App = {};

  App.api = async function (method, url, body, opts) {
    opts = opts || {};
    const init = { method: method, headers: Object.assign({}, opts.headers || {}) };
    if (body !== undefined && body !== null) {
      if (body instanceof Blob || body instanceof FormData || body instanceof ArrayBuffer || body instanceof URLSearchParams) {
        init.body = body;
      } else if (typeof body === 'string') {
        init.body = body;
      } else {
        init.headers['Content-Type'] = 'application/json';
        init.body = JSON.stringify(body);
      }
    }
    let res;
    try {
      res = await fetch(url, init);
    } catch (e) {
      throw new Error('请求失败，请确认应用正在运行');
    }
    const ct = res.headers.get('content-type') || '';
    if (opts.response === 'blob') {
      if (!res.ok) {
        let msg = '请求失败 (' + res.status + ')';
        try {
          const j = await res.json();
          if (j && j.error) msg = j.error;
        } catch (e) { /* ignore */ }
        const err = new Error(msg);
        err.status = res.status;
        throw err;
      }
      return { blob: await res.blob(), headers: res.headers };
    }
    let data;
    if (ct.includes('application/json')) {
      data = await res.json();
    } else {
      data = await res.text();
    }
    if (!res.ok) {
      const err = new Error((data && data.error) ? data.error : ('请求失败 (' + res.status + ')'));
      err.status = res.status;
      err.data = data;
      throw err;
    }
    return data;
  };

  App.escapeHtml = function (s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c];
    });
  };

  App.toast = function (message, type, duration) {
    let wrap = document.getElementById('toast-wrap');
    if (!wrap) {
      wrap = document.createElement('div');
      wrap.id = 'toast-wrap';
      wrap.className = 'toast-wrap';
      document.body.appendChild(wrap);
    }
    const el = document.createElement('div');
    el.className = 'toast' + (type ? ' ' + type : '');
    el.textContent = message;
    wrap.appendChild(el);
    const ms = duration || (type === 'error' ? 5000 : 2600);
    setTimeout(function () {
      el.style.transition = 'opacity .2s, transform .2s';
      el.style.opacity = '0';
      el.style.transform = 'translateY(-6px)';
      setTimeout(function () { el.remove(); }, 220);
    }, ms);
  };

  App.confirm = function (title, message, opts) {
    opts = opts || {};
    return new Promise(function (resolve) {
      const backdrop = document.createElement('div');
      backdrop.className = 'modal-backdrop';
      backdrop.style.zIndex = '300';
      backdrop.innerHTML =
        '<div class="modal" role="dialog" aria-modal="true" style="max-width:430px">' +
          '<div class="modal-header"><div class="modal-title"></div></div>' +
          '<div class="modal-body"><div class="confirm-msg" style="color:var(--text-2);line-height:1.7;white-space:pre-wrap"></div></div>' +
          '<div class="modal-footer">' +
            '<button class="btn" data-act="cancel"></button>' +
            '<button class="btn ' + (opts.danger ? 'btn-danger-solid' : 'btn-primary') + '" data-act="ok"></button>' +
          '</div>' +
        '</div>';
      backdrop.querySelector('.modal-title').textContent = title || '确认';
      backdrop.querySelector('.confirm-msg').textContent = message || '';
      backdrop.querySelector('[data-act="cancel"]').textContent = opts.cancelText || '取消';
      backdrop.querySelector('[data-act="ok"]').textContent = opts.okText || '确定';
      function close(result) {
        document.removeEventListener('keydown', onKey);
        backdrop.remove();
        resolve(result);
      }
      function onKey(e) {
        if (e.key === 'Escape') close(false);
        if (e.key === 'Enter') close(true);
      }
      backdrop.addEventListener('click', function (e) {
        if (e.target === backdrop) close(false);
      });
      backdrop.querySelector('[data-act="cancel"]').addEventListener('click', function () { close(false); });
      backdrop.querySelector('[data-act="ok"]').addEventListener('click', function () { close(true); });
      document.addEventListener('keydown', onKey);
      document.body.appendChild(backdrop);
      const okBtn = backdrop.querySelector('[data-act="ok"]');
      setTimeout(function () { okBtn.focus(); }, 30);
    });
  };

  /**
   * 原生 JS 自定义下拉选择器（用于非 Alpine 场景，如打印对话框）
   * 菜单挂载到 document.body 并使用 fixed 定位，避免被弹窗滚动/裁剪。
   */
  App.createSelect = function (container, config) {
    config = config || {};
    let options = config.options || [];
    let value = config.value == null ? '' : config.value;
    let disabled = !!config.disabled;
    let open = false;
    let menuEl = null;

    container.innerHTML = '';
    const root = document.createElement('div');
    root.className = 'cselect' + (config.small ? ' cselect-sm' : '');
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'cselect-btn';
    const valEl = document.createElement('span');
    valEl.className = 'cselect-value';
    const caret = document.createElement('span');
    caret.className = 'cselect-caret';
    btn.appendChild(valEl);
    btn.appendChild(caret);
    root.appendChild(btn);
    container.appendChild(root);

    function findOption(v) {
      return options.find(function (o) { return String(o.value) === String(v); });
    }
    function renderValue() {
      const found = findOption(value);
      valEl.textContent = found ? found.label : (config.placeholder || '');
      valEl.classList.toggle('placeholder', !found);
      btn.disabled = disabled || !!config.disabled;
      btn.title = valEl.textContent || '';
    }
    function onDocDown(e) {
      if (root.contains(e.target) || (menuEl && menuEl.contains(e.target))) return;
      close();
    }
    function onResize() { close(); }
    function onScroll(e) {
      if (menuEl && (e.target === menuEl || menuEl.contains(e.target))) return;
      close();
    }
    function onKey(e) {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        close();
        try { btn.focus(); } catch (err) { /* ignore */ }
      }
    }
    function close() {
      if (!open) return;
      open = false;
      root.classList.remove('open');
      if (menuEl) { menuEl.remove(); menuEl = null; }
      document.removeEventListener('pointerdown', onDocDown, true);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('scroll', onScroll, true);
      document.removeEventListener('keydown', onKey, true);
    }
    function positionMenu() {
      if (!menuEl) return;
      const r = btn.getBoundingClientRect();
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      let width = Math.max(r.width, Number(config.menuMinWidth) || 0);
      width = Math.min(width, vw - 16);
      let left = r.left;
      if (left + width > vw - 8) left = Math.max(8, vw - 8 - width);
      if (left < 8) left = 8;
      const maxH = Math.min(Number(config.menuMaxHeight) || 260, vh - 16);
      const mh = Math.min(menuEl.scrollHeight + 2, maxH);
      let top = r.bottom + 5;
      if (top + mh > vh - 8 && r.top - 5 - mh >= 8) top = r.top - 5 - mh;
      if (top + mh > vh - 8) top = Math.max(8, vh - 8 - mh);
      menuEl.style.left = Math.round(left) + 'px';
      menuEl.style.top = Math.round(top) + 'px';
      menuEl.style.width = Math.round(width) + 'px';
      menuEl.style.maxHeight = Math.round(maxH) + 'px';
    }
    function renderMenu() {
      if (!menuEl) return;
      menuEl.innerHTML = '';
      if (!options.length) {
        const empty = document.createElement('div');
        empty.className = 'cselect-empty';
        empty.textContent = '无可选项';
        menuEl.appendChild(empty);
        return;
      }
      options.forEach(function (opt) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'cselect-option' + (String(opt.value) === String(value) ? ' selected' : '');
        const lab = document.createElement('span');
        lab.className = 'cselect-option-label';
        lab.textContent = opt.label;
        const chk = document.createElement('span');
        chk.className = 'cselect-check';
        chk.textContent = '✓';
        b.appendChild(lab);
        b.appendChild(chk);
        b.addEventListener('click', function (e) {
          e.stopPropagation();
          choose(opt.value);
        });
        menuEl.appendChild(b);
      });
    }
    function openMenu() {
      if (open || disabled || config.disabled) return;
      open = true;
      root.classList.add('open');
      menuEl = document.createElement('div');
      menuEl.className = 'cselect-menu';
      renderMenu();
      document.body.appendChild(menuEl);
      positionMenu();
      document.addEventListener('pointerdown', onDocDown, true);
      window.addEventListener('resize', onResize);
      window.addEventListener('scroll', onScroll, true);
      document.addEventListener('keydown', onKey, true);
    }
    function choose(v) {
      if (disabled || config.disabled) return;
      const old = value;
      close();
      if (String(old) === String(v) && !config.alwaysFire) return;
      value = v;
      renderValue();
      if (typeof config.onChange === 'function') config.onChange(v, old);
    }
    btn.addEventListener('click', function (e) {
      e.stopPropagation();
      if (open) close(); else openMenu();
    });
    renderValue();

    return {
      root: root,
      button: btn,
      getValue: function () { return value; },
      setValue: function (v, silent) {
        value = v;
        renderValue();
        if (!silent && typeof config.onChange === 'function') config.onChange(v);
      },
      setOptions: function (opts) {
        options = opts || [];
        renderValue();
        if (open) renderMenu();
      },
      setDisabled: function (d) {
        disabled = !!d;
        renderValue();
        if (disabled) close();
      },
      close: close
    };
  };

  /** 单按钮提示弹窗（用于展示 JSON 校验失败详情等） */
  App.alert = function (title, message, opts) {
    opts = opts || {};
    return new Promise(function (resolve) {
      const backdrop = document.createElement('div');
      backdrop.className = 'modal-backdrop';
      backdrop.style.zIndex = '400';
      backdrop.innerHTML =
        '<div class="modal" role="alertdialog" aria-modal="true" style="max-width:560px">' +
          '<div class="modal-header"><div class="modal-title"></div></div>' +
          '<div class="modal-body"><div class="alert-msg"></div></div>' +
          '<div class="modal-footer">' +
            '<button class="btn btn-primary" data-act="ok"></button>' +
          '</div>' +
        '</div>';
      backdrop.querySelector('.modal-title').textContent = title || '提示';
      backdrop.querySelector('.alert-msg').textContent = message || '';
      const okBtn = backdrop.querySelector('[data-act="ok"]');
      okBtn.textContent = opts.okText || '知道了';
      let done = false;
      function close() {
        if (done) return;
        done = true;
        document.removeEventListener('keydown', onKey);
        backdrop.remove();
        resolve(true);
      }
      function onKey(e) {
        if (e.key === 'Escape' || e.key === 'Enter') {
          e.preventDefault();
          e.stopPropagation();
          close();
        }
      }
      backdrop.addEventListener('mousedown', function (e) { if (e.target === backdrop) close(); });
      okBtn.addEventListener('click', close);
      document.addEventListener('keydown', onKey, true);
      document.body.appendChild(backdrop);
      setTimeout(function () { okBtn.focus(); }, 30);
    });
  };

  App.copyText = async function (text) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(String(text));
        return true;
      }
    } catch (e) { /* fallback */ }
    try {
      const ta = document.createElement('textarea');
      ta.value = String(text);
      ta.style.position = 'fixed';
      ta.style.left = '-9999px';
      ta.style.top = '0';
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      const ok = document.execCommand('copy');
      ta.remove();
      return ok;
    } catch (e) {
      return false;
    }
  };

  App.blobToDataURL = function (blob) {
    return new Promise(function (resolve, reject) {
      const reader = new FileReader();
      reader.onload = function () { resolve(reader.result); };
      reader.onerror = function () { reject(new Error('读取图片数据失败')); };
      reader.readAsDataURL(blob);
    });
  };

  /** 收集模板文档中引用的图片并内嵌到导出 JSON 的 images 字段 */
  App.embedTemplateImages = async function (payload) {
    if (!payload || !payload.doc) return payload;
    const objects = Array.isArray(payload.doc.objects) ? payload.doc.objects : [];
    const srcs = Array.from(new Set(objects.filter(function (o) { return o.type === 'image' && o.src; }).map(function (o) { return o.src; })));
    payload.images = payload.images || {};
    for (const src of srcs) {
      const res = await fetch(src, { credentials: 'same-origin' });
      if (!res.ok) throw new Error('读取图片失败：' + String(src).split('/').pop() + '（可能已被删除）');
      let mime = (res.headers.get('content-type') || '').split(';')[0].trim().toLowerCase();
      if (!/^image\//.test(mime) || mime === 'image/svg+xml') {
        mime = window.LabelTemplateJson ? LabelTemplateJson.guessImageMime(src) : 'image/png';
      }
      if (mime === 'image/jpg') mime = 'image/jpeg';
      const blob = await res.blob();
      let dataUrl = await App.blobToDataURL(blob);
      if (!/^data:image\//.test(dataUrl)) {
        dataUrl = 'data:' + mime + ';base64,' + (dataUrl.split(',')[1] || '');
      }
      payload.images[src] = { mime: mime, data: dataUrl };
    }
    return payload;
  };

  App.prompt = function (title, message, opts) {
    opts = opts || {};
    return new Promise(function (resolve) {
      const backdrop = document.createElement('div');
      backdrop.className = 'modal-backdrop';
      backdrop.style.zIndex = '300';
      backdrop.innerHTML =
        '<div class="modal" role="dialog" aria-modal="true" style="max-width:430px">' +
          '<div class="modal-header"><div class="modal-title"></div></div>' +
          '<div class="modal-body">' +
            '<div class="prompt-msg" style="color:var(--text-2);line-height:1.7;white-space:pre-wrap"></div>' +
            '<input class="input" data-field="value" autocomplete="off">' +
          '</div>' +
          '<div class="modal-footer">' +
            '<button class="btn" data-act="cancel"></button>' +
            '<button class="btn btn-primary" data-act="ok"></button>' +
          '</div>' +
        '</div>';
      backdrop.querySelector('.modal-title').textContent = title || '输入';
      backdrop.querySelector('.prompt-msg').textContent = message || '';
      const input = backdrop.querySelector('[data-field="value"]');
      input.type = opts.type === 'password' ? 'password' : 'text';
      input.value = opts.value || '';
      input.placeholder = opts.placeholder || '';
      if (opts.maxLength) input.maxLength = opts.maxLength;
      backdrop.querySelector('[data-act="cancel"]').textContent = opts.cancelText || '取消';
      backdrop.querySelector('[data-act="ok"]').textContent = opts.okText || '确定';
      let done = false;
      function close(result) {
        if (done) return;
        done = true;
        document.removeEventListener('keydown', onKey);
        backdrop.remove();
        resolve(result);
      }
      function submit() {
        const v = input.value;
        if (opts.required !== false && !v.trim()) { App.toast('请输入内容', 'warn'); input.focus(); return; }
        close(v);
      }
      function onKey(e) {
        if (e.key === 'Escape') close(null);
        if (e.key === 'Enter' && document.activeElement === input) { e.preventDefault(); submit(); }
      }
      backdrop.addEventListener('mousedown', function (e) { if (e.target === backdrop) close(null); });
      backdrop.querySelector('[data-act="cancel"]').addEventListener('click', function () { close(null); });
      backdrop.querySelector('[data-act="ok"]').addEventListener('click', submit);
      document.addEventListener('keydown', onKey);
      document.body.appendChild(backdrop);
      setTimeout(function () { input.focus(); input.select(); }, 30);
    });
  };

  App.fmtDate = function (iso, withSeconds) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return String(iso);
    const p = function (n) { return String(n).padStart(2, '0'); };
    const s = d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
    return withSeconds ? s + ':' + p(d.getSeconds()) : s;
  };

  App.fmtBytes = function (n) {
    n = Number(n) || 0;
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / 1024 / 1024).toFixed(2) + ' MB';
  };

  App.debounce = function (fn, ms) {
    let t;
    return function () {
      const args = arguments, self = this;
      clearTimeout(t);
      t = setTimeout(function () { fn.apply(self, args); }, ms);
    };
  };

  App.downloadBlob = function (blob, filename) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    setTimeout(function () {
      a.remove();
      URL.revokeObjectURL(url);
    }, 1500);
  };

  App.getQuery = function (name) {
    return new URLSearchParams(location.search).get(name);
  };

  App.jobStatus = {
    queued: { label: '排队中', cls: 'queued', badge: 'badge-amber' },
    sent: { label: '发送中', cls: 'sent', badge: 'badge-blue' },
    done: { label: '已完成', cls: 'done', badge: 'badge-green' },
    failed: { label: '失败', cls: 'failed', badge: 'badge-red' }
  };

  App.statusOf = function (s) {
    return App.jobStatus[s] || { label: s || '未知', cls: '', badge: '' };
  };

  App.recordRangeCount = function (range, total) {
    // 仅用于前端提示：解析 "1-3,5" / 数组 / 空
    if (!range || String(range).trim() === '' || range === 'all') return total;
    let parts;
    if (Array.isArray(range)) parts = range.map(String);
    else parts = String(range).split(/[,，;；\s]+/).filter(Boolean);
    let count = 0;
    for (const raw of parts) {
      const part = String(raw).trim();
      const m = /^(\d+)\s*[-~]\s*(\d+)$/.exec(part);
      if (m) {
        const a = parseInt(m[1], 10), b = parseInt(m[2], 10);
        if (a < 1 || b > total || a > b) return null;
        count += b - a + 1;
      } else if (/^\d+$/.test(part)) {
        const n = parseInt(part, 10);
        if (n < 1 || n > total) return null;
        count += 1;
      } else {
        return null;
      }
    }
    return count;
  };

  window.App = App;
})();
