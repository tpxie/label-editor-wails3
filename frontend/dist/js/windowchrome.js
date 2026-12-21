/* 无边框窗口的自定义标题栏与窗口控制按钮（Wails v3 runtime） */
(function () {
  'use strict';

  function winApi() {
    return window.wails && window.wails.Window ? window.wails.Window : null;
  }

  function callWin(method) {
    const api = winApi();
    if (!api || typeof api[method] !== 'function') return Promise.resolve();
    try {
      const r = api[method]();
      return r && typeof r.then === 'function' ? r.catch(function () {}) : Promise.resolve(r);
    } catch (e) {
      return Promise.resolve();
    }
  }

  function refreshMaxButton(btn) {
    if (!btn) return;
    callWin('IsMaximised').then(function (maximised) {
      if (typeof maximised !== 'boolean') return;
      btn.dataset.maximised = maximised ? '1' : '0';
      btn.title = maximised ? '还原' : '最大化';
      btn.setAttribute('aria-label', btn.title);
      const maxIcon = btn.querySelector('.wc-max');
      const restoreIcon = btn.querySelector('.wc-restore');
      if (maxIcon) maxIcon.style.display = maximised ? 'none' : '';
      if (restoreIcon) restoreIcon.style.display = maximised ? '' : 'none';
    });
  }

  function buildTitlebar() {
    if (document.getElementById('app-titlebar')) return;

    const bar = document.createElement('div');
    bar.id = 'app-titlebar';
    bar.className = 'app-titlebar';
    bar.innerHTML =
      '<div class="app-titlebar-brand">' +
        '<span class="app-titlebar-logo">▦</span>' +
        '<span class="app-titlebar-name">标签工坊</span>' +
        '<span class="app-titlebar-sub">标签编辑与本机打印</span>' +
      '</div>' +
      '<div class="app-titlebar-actions">' +
        '<button type="button" class="app-win-btn" data-win="min" title="最小化" aria-label="最小化">' +
          '<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M2 6h8" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>' +
        '</button>' +
        '<button type="button" class="app-win-btn" data-win="max" title="最大化" aria-label="最大化">' +
          '<svg class="wc-max" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><rect x="2" y="2" width="8" height="8" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>' +
          '<svg class="wc-restore" style="display:none" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M3.5 3.5V2h6.5v6.5H8.5M2 3.5h6.5V10H2z" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>' +
        '</button>' +
        '<button type="button" class="app-win-btn" data-win="close" title="关闭" aria-label="关闭">' +
          '<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M2.5 2.5l7 7M9.5 2.5l-7 7" fill="none" stroke="currentColor" stroke-width="1.1"/></svg>' +
        '</button>' +
      '</div>';
    document.body.insertBefore(bar, document.body.firstChild);

    const btnMin = bar.querySelector('[data-win="min"]');
    const btnMax = bar.querySelector('[data-win="max"]');
    const btnClose = bar.querySelector('[data-win="close"]');

    function toggleMax() {
      callWin('ToggleMaximise').then(function () {
        setTimeout(function () { refreshMaxButton(btnMax); }, 60);
      });
    }

    btnMin.addEventListener('click', function () { callWin('Minimise'); });
    btnMax.addEventListener('click', toggleMax);
    btnClose.addEventListener('click', function () { callWin('Close'); });

    // 双击标题栏空白/品牌区域切换最大化 / 还原
    bar.addEventListener('dblclick', function (e) {
      if (e.target && e.target.closest && e.target.closest('button')) return;
      toggleMax();
    });

    refreshMaxButton(btnMax);
    window.addEventListener('resize', function () { refreshMaxButton(btnMax); });
    setTimeout(function () { refreshMaxButton(btnMax); }, 400);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', buildTitlebar);
  } else {
    buildTitlebar();
  }
})();
