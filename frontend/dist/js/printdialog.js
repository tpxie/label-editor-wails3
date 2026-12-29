(function () {
  'use strict';

  const PrintDialog = {};

  function readStored() {
    try { return JSON.parse(localStorage.getItem('label.printPrefs') || '{}'); } catch (e) { return {}; }
  }
  function writeStored(obj) {
    try { localStorage.setItem('label.printPrefs', JSON.stringify(obj)); } catch (e) { /* ignore */ }
  }

  PrintDialog.open = async function (options) {
    const opts = options || {};
    if (!opts.templateId) { App.toast('缺少模板信息', 'error'); return; }

    let settings, datasources;
    try {
      const results = await Promise.all([
        App.api('GET', '/api/settings'),
        App.api('GET', '/api/datasources')
      ]);
      settings = results[0];
      datasources = results[1];
    } catch (e) {
      App.toast(e.message, 'error');
      return;
    }

    const stored = readStored();
    const storedRotation = Number(stored.rotation);
    const state = {
      dsId: '',
      dsDetail: null,
      copies: Number(stored.copies) > 0 ? Number(stored.copies) : (Number(settings.defaultCopies) || 1),
      seqStart: Number(settings.sequenceStart) || 0,
      rotation: [0, 90, 180, 270].indexOf(storedRotation) >= 0 ? storedRotation : 0,
      range: '',
      job: null,
      pollTimer: null,
      busy: false
    };

    if (opts.dataSourceId) {
      const found = datasources.find(function (d) { return String(d.id) === String(opts.dataSourceId); });
      if (found) state.dsId = String(found.id);
    } else if (stored.dataSourceId) {
      const found2 = datasources.find(function (d) { return String(d.id) === String(stored.dataSourceId); });
      if (found2) state.dsId = String(found2.id);
    }

    const backdrop = document.createElement('div');
    backdrop.className = 'modal-backdrop';
    backdrop.style.zIndex = '200';
    backdrop.innerHTML =
      '<div class="modal modal-lg" role="dialog" aria-modal="true">' +
        '<div class="modal-header">' +
          '<div><div class="modal-title">打印 / 导出 PDF</div><div class="modal-sub pd-tpl-name"></div></div>' +
          '<button class="modal-close" data-act="close" title="关闭">×</button>' +
        '</div>' +
        '<div class="modal-body">' +
          '<div class="pd-warn"></div>' +
          '<div class="grid-2">' +
            '<div class="field">' +
              '<label class="field-label">数据源</label>' +
              '<div class="cselect-host" data-field="ds"></div>' +
              '<div class="field-hint">选择数据源后，模板里的 {{字段名}} 会按每条记录替换。</div>' +
            '</div>' +
            '<div class="field">' +
              '<label class="field-label">记录范围</label>' +
              '<input class="input" data-field="range" placeholder="默认全部记录">' +
              '<div class="field-hint pd-range-hint"></div>' +
            '</div>' +
          '</div>' +
          '<div class="grid-3">' +
            '<div class="field">' +
              '<label class="field-label">份数（每张标签重复次数）</label>' +
              '<input class="input" type="number" min="1" max="999" step="1" data-field="copies">' +
            '</div>' +
            '<div class="field">' +
              '<label class="field-label">序列号起始值</label>' +
              '<input class="input" type="number" step="1" data-field="seq">' +
            '</div>' +
            '<div class="field">' +
              '<label class="field-label">整张标签旋转（顺时针）</label>' +
              '<div class="cselect-host" data-field="rotation"></div>' +
            '</div>' +
          '</div>' +
          '<div class="field-hint" style="margin-top:-4px">' +
            '<code>{{@seq}}</code> 逐张自增；<code>{{@date}}</code> / <code>{{@time}}</code> 打印时间。<br>' +
            '整张标签旋转会随打印、PDF、PNG 导出一致生效；90° / 270° 会交换标签宽高。' +
          '</div>' +
          '<div class="pd-summary"></div>' +
          '<div class="pd-job" style="display:none"></div>' +
        '</div>' +
        '<div class="modal-footer">' +
          '<span class="pd-pdf-hint muted small" style="margin-right:auto"></span>' +
          '<button class="btn" data-act="close">关闭</button>' +
          '<button class="btn" data-act="pdf">导出 PDF</button>' +
          '<button class="btn btn-success" data-act="print">提交打印</button>' +
        '</div>' +
      '</div>';

    document.body.appendChild(backdrop);

    const $ = function (sel) { return backdrop.querySelector(sel); };
    const dsHost = $('[data-field="ds"]');
    const rotHost = $('[data-field="rotation"]');
    const elRange = $('[data-field="range"]');
    const elCopies = $('[data-field="copies"]');
    const elSeq = $('[data-field="seq"]');
    const elSummary = $('.pd-summary');
    const elJob = $('.pd-job');
    const elWarn = $('.pd-warn');
    const elRangeHint = $('.pd-range-hint');
    const btnPrint = $('[data-act="print"]');
    const btnPdf = $('[data-act="pdf"]');

    const getTemplateName = function () {
      return (opts.getTemplateName && opts.getTemplateName()) || opts.templateName || '未命名模板';
    };
    $('.pd-tpl-name').textContent = getTemplateName();
    $('.pd-pdf-hint').textContent = 'PDF 与标签同尺寸，适合存档或普通打印机。';

    // 数据源选项（自定义下拉选择器，不使用原生 select）
    const dsOptions = [{ value: '', label: '不绑定数据源（仅单张标签）' }].concat(datasources.map(function (d) {
      return { value: String(d.id), label: d.name + '（' + d.rowCount + ' 条）' };
    }));
    const dsSelect = App.createSelect(dsHost, {
      options: dsOptions,
      value: state.dsId,
      placeholder: '不绑定数据源（仅单张标签）',
      menuMinWidth: 260,
      onChange: function (v) {
        state.dsId = v;
        state.range = '';
        elRange.value = '';
        state.dsDetail = null;
        updateRangeUi();
        renderSummary();
        loadDetailForSelected();
      }
    });
    const rotationSelect = App.createSelect(rotHost, {
      options: [
        { value: '0', label: '0°（不旋转）' },
        { value: '90', label: '90° 顺时针（宽高互换）' },
        { value: '180', label: '180° 倒置' },
        { value: '270', label: '270° 顺时针（宽高互换）' }
      ],
      value: String(state.rotation),
      menuMinWidth: 248,
      onChange: function (v) {
        state.rotation = Number(v) || 0;
        renderSummary();
      }
    });

    function getTargetPrinter() {
      return String(settings.printerName || settings.defaultPrinter || '').trim();
    }

    if (!getTargetPrinter()) {
      elWarn.innerHTML = '<div class="warn-banner">尚未选择可用打印机，暂时无法提交打印；你仍然可以导出 PDF。请先到 <a href="/settings.html">打印设置</a> 选择宿主机上的打印机（或在 Windows 中设置默认打印机）。</div>';
      btnPrint.disabled = true;
    } else {
      elWarn.innerHTML = '';
    }

    elCopies.value = state.copies;
    elSeq.value = state.seqStart;

    function updateRangeUi() {
      if (state.dsId) {
        elRange.disabled = false;
        elRange.placeholder = state.dsDetail ? ('默认全部 ' + state.dsDetail.rows.length + ' 条，可填 1-10 或 1,3,5') : '加载中…';
        elRangeHint.textContent = state.dsDetail
          ? ('共 ' + state.dsDetail.rows.length + ' 条记录；留空表示全部。例：1-5 或 1,3,8')
          : '';
      } else {
        elRange.disabled = true;
        elRange.value = '';
        elRange.placeholder = '未绑定数据源时固定生成 1 张标签';
        elRangeHint.textContent = '需要批量打印时请先选择数据源（可在「数据源」页创建或导入 CSV）。';
      }
    }

    function computePlan() {
      let recordCount = 1;
      let error = '';
      if (state.dsId) {
        if (!state.dsDetail) return { error: '数据源加载中…' };
        const total = state.dsDetail.rows.length;
        if (total <= 0) return { error: '该数据源没有任何记录' };
        const c = App.recordRangeCount(state.range, total);
        if (c === null) {
          return { error: '记录范围格式无效或超出范围（共 ' + total + ' 条）' };
        }
        recordCount = c;
      }
      const copies = Math.round(Number(state.copies));
      if (!(copies >= 1 && copies <= 999)) return { error: '份数需为 1–999 的整数' };
      return { recordCount: recordCount, copies: copies, total: recordCount * copies, error: error };
    }

    function renderSummary() {
      const plan = computePlan();
      const dsName = state.dsId && state.dsDetail ? state.dsDetail.name : '不绑定数据源';
      const rows = [];
      rows.push(['模板', App.escapeHtml(getTemplateName())]);
      rows.push(['打印机', App.escapeHtml(getTargetPrinter() || '未配置')]);
      rows.push(['数据源', App.escapeHtml(dsName)]);
      if (plan.error) {
        rows.push(['记录数', '<span class="text-danger">' + App.escapeHtml(plan.error) + '</span>']);
        rows.push(['预计生成', '—']);
      } else {
        const totalRec = state.dsId && state.dsDetail ? state.dsDetail.rows.length : 1;
        const rangeText = state.dsId && state.range.trim() ? (plan.recordCount + ' 条（范围：' + App.escapeHtml(state.range.trim()) + '）') : (state.dsId ? ('全部 ' + totalRec + ' 条') : '单张');
        rows.push(['记录数', rangeText]);
        rows.push(['份数 / 序列号起始', plan.copies + ' 份 / ' + (Number(state.seqStart) || 0)]);
        const rot = Number(state.rotation) || 0;
        rows.push(['整张旋转', rot + '°' + (rot === 90 || rot === 270 ? '（宽高互换）' : '')]);
        rows.push(['预计生成', '<b>' + plan.total + ' 张标签</b>']);
      }
      elSummary.innerHTML = rows.map(function (r) {
        return '<div class="row"><span>' + r[0] + '</span><span>' + r[1] + '</span></div>';
      }).join('');
      btnPrint.disabled = !!plan.error || state.busy || !getTargetPrinter();
      btnPdf.disabled = !!plan.error || state.busy;
    }

    function validatePayload() {
      const plan = computePlan();
      if (plan.error) { App.toast(plan.error, 'error'); return null; }
      const copies = Math.round(Number(state.copies));
      const seq = Number(state.seqStart);
      state.copies = copies;
      state.seqStart = isFinite(seq) ? Math.round(seq) : 0;
      return {
        templateId: Number(opts.templateId),
        dataSourceId: state.dsId ? Number(state.dsId) : null,
        recordRange: state.dsId ? (state.range.trim() === '' ? null : state.range.trim()) : null,
        copies: state.copies,
        sequenceStart: state.seqStart,
        rotation: Number(state.rotation) || 0
      };
    }

    async function ensureSaved() {
      if (typeof opts.beforeRequest === 'function') await opts.beforeRequest();
      $('.pd-tpl-name').textContent = getTemplateName();
    }

    async function loadDetailForSelected() {
      if (!state.dsId) {
        state.dsDetail = null;
        updateRangeUi();
        renderSummary();
        return;
      }
      try {
        const d = await App.api('GET', '/api/datasources/' + state.dsId);
        if (String(d.id) !== String(state.dsId)) return;
        state.dsDetail = d;
        updateRangeUi();
        renderSummary();
      } catch (e) {
        App.toast('加载数据源失败：' + e.message, 'error');
        state.dsDetail = null;
        renderSummary();
      }
    }

    function stopPoll() {
      if (state.pollTimer) { clearTimeout(state.pollTimer); state.pollTimer = null; }
    }

    function renderJob() {
      const job = state.job;
      if (!job) { elJob.style.display = 'none'; return; }
      const info = App.statusOf(job.status);
      elJob.style.display = '';
      elJob.className = 'pd-job ' + info.cls;
      let html = '<div class="pd-status-line"><span class="dot' + (job.status === 'queued' || job.status === 'sent' ? ' pulse' : '') + '"></span>' +
        '打印任务 #' + job.id + '：' + info.label + '</div>';
      if (job.payloadSummary) html += '<div class="small" style="margin-top:3px">' + App.escapeHtml(job.payloadSummary) + '</div>';
      if (job.status === 'failed' && job.error) html += '<div class="err">' + App.escapeHtml(job.error) + '</div>';
      if (job.status === 'done') html += '<div class="small" style="margin-top:3px">已提交到宿主机打印队列，请到打印机旁确认出纸。</div>';
      elJob.innerHTML = html;
      if (job.status === 'failed' && job.error && job.id > 0) {
        const btn = document.createElement('button');
        btn.className = 'btn btn-sm';
        btn.style.marginTop = '8px';
        btn.textContent = '重试此任务';
        btn.addEventListener('click', async function () {
          btn.disabled = true;
          try {
            const newJob = await App.api('POST', '/api/print-jobs/' + job.id + '/retry', {});
            state.job = newJob;
            renderJob();
            pollJob();
          } catch (e) {
            App.toast('重试失败：' + e.message, 'error');
            btn.disabled = false;
          }
        });
        elJob.appendChild(btn);
      }
    }

    function pollJob() {
      stopPoll();
      const id = state.job && state.job.id;
      if (!id) return;
      state.pollTimer = setTimeout(async function () {
        try {
          const job = await App.api('GET', '/api/print-jobs/' + id);
          state.job = job;
          renderJob();
          if (job.status === 'done' || job.status === 'failed') {
            if (job.status === 'done') App.toast('打印任务已提交成功', 'success');
          } else {
            pollJob();
          }
        } catch (e) {
          pollJob();
        }
      }, 600);
    }

    function setBusy(v) {
      state.busy = v;
      btnPrint.textContent = v ? '处理中…' : '提交打印';
      renderSummary();
    }

    function close() {
      stopPoll();
      try { dsSelect.close(); } catch (err) { /* ignore */ }
      try { rotationSelect.close(); } catch (err) { /* ignore */ }
      document.removeEventListener('keydown', onKey);
      backdrop.remove();
      if (typeof opts.onClose === 'function') opts.onClose();
    }

    function onKey(e) {
      if (e.key === 'Escape') close();
    }

    // ===== 事件 =====
    elRange.addEventListener('input', function () {
      state.range = elRange.value;
      renderSummary();
    });
    elCopies.addEventListener('input', function () {
      state.copies = elCopies.value;
      renderSummary();
    });
    elSeq.addEventListener('input', function () {
      state.seqStart = elSeq.value;
      renderSummary();
    });

    backdrop.querySelectorAll('[data-act="close"]').forEach(function (b) { b.addEventListener('click', close); });
    backdrop.addEventListener('mousedown', function (e) { if (e.target === backdrop) close(); });
    document.addEventListener('keydown', onKey);

    btnPdf.addEventListener('click', async function () {
      const payload = validatePayload();
      if (!payload) return;
      setBusy(true);
      try {
        await ensureSaved();
        const res = await App.api('POST', '/api/export/pdf', payload, { response: 'blob' });
        App.downloadBlob(res.blob, getTemplateName() + '.pdf');
        writeStored({ dataSourceId: state.dsId || stored.dataSourceId || '', copies: state.copies, rotation: state.rotation });
        App.toast('PDF 已开始下载', 'success');
      } catch (e) {
        App.toast(e.message, 'error');
      } finally {
        setBusy(false);
      }
    });

    btnPrint.addEventListener('click', async function () {
      const payload = validatePayload();
      if (!payload) return;
      setBusy(true);
      state.job = null;
      renderJob();
      try {
        await ensureSaved();
        const job = await App.api('POST', '/api/print', payload);
        writeStored({ dataSourceId: state.dsId || stored.dataSourceId || '', copies: state.copies, rotation: state.rotation });
        state.job = job;
        renderJob();
        pollJob();
      } catch (e) {
        state.job = { id: 0, status: 'failed', error: e.message, payloadSummary: '' };
        renderJob();
        App.toast(e.message, 'error');
      } finally {
        setBusy(false);
      }
    });

    updateRangeUi();
    renderSummary();
    loadDetailForSelected();
    setTimeout(function () { elCopies.focus(); elCopies.select(); }, 50);
  };

  window.PrintDialog = PrintDialog;
})();
