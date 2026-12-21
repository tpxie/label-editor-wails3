/* global App, LabelModel, LabelEngine, PrintDialog */
let engineInstance = null;

function editorPage() {
  return {
    loading: true,
    error: '',
    templateId: null,
    name: '',
    category: '',
    updatedAt: null,
    savedOnce: false,
    savedDocJson: '',
    savedName: '',
    savedCategory: '',
    dirty: false,
    saving: false,
    exporting: false,
    exportingImage: false,
    uploading: false,
    tab: 'props',

    // 引擎状态镜像
    obj: null,
    selection: [],
    multi: false,
    selCount: 0,
    layers: [],
    objectsCount: 0,
    page: { widthMm: 60, heightMm: 40, gapMm: 2, dpi: 203 },
    canUndo: false,
    canRedo: false,
    zoomPct: 100,
    snapOn: true,
    gridOn: true,

    cursorText: '—',
    statusText: '就绪',

    // 数据预览
    datasources: [],
    previewDsId: '',
    previewDsDetail: null,
    previewRows: [],
    previewCols: [],
    previewIdx: 0,
    settings: { sequenceStart: 0 },

    // 常量
    symbologies: LabelModel.SYMBOLOGIES,
    eccLevels: LabelModel.ECC_LEVELS,
    lineStyles: window.LabelLineStyle ? LabelLineStyle.STYLES : [
      { value: 'solid', label: '实线' }, { value: 'dashed', label: '虚线' }, { value: 'dotted', label: '点线' }, { value: 'dashdot', label: '点划线' }
    ],
    dpiOptions: LabelModel.DPI_OPTIONS,
    pagePresets: LabelModel.PAGE_PRESETS,

    // 版本
    versionsOpen: false,
    versions: [],
    versionsLoading: false,

    // 编辑体验相关状态
    sideCollapsed: false,
    zoomMenuOpen: false,
    ctxMenu: { open: false, x: 0, y: 0, objId: null },
    inlineEdit: { open: false, objId: null, value: '', orig: '', style: '' },

    async init() {
      this.templateId = Number(App.getQuery('id'));
      if (!this.templateId) {
        this.error = '缺少模板 ID，请从模板库进入。';
        this.loading = false;
        return;
      }
      try {
        this.sideCollapsed = localStorage.getItem('label.editor.sideCollapsed') === '1';
        // 等待中文字体加载，保证画布测量与预览/打印一致
        if (document.fonts && document.fonts.load) {
          try {
            await Promise.all([
              document.fonts.load('400 20px "LabelSans"', '中文Aa123'),
              document.fonts.load('700 20px "LabelSans"', '中文Aa123')
            ]);
          } catch (e) { /* 字体加载失败时仍继续，画布会回退到系统字体 */ }
        }
        const results = await Promise.all([
          App.api('GET', '/api/templates/' + this.templateId),
          App.api('GET', '/api/datasources'),
          App.api('GET', '/api/settings').catch(() => ({}))
        ]);
        const tpl = results[0];
        this.datasources = results[1];
        this.settings = Object.assign({ sequenceStart: 0 }, results[2]);
        this.name = tpl.name;
        this.category = tpl.category;
        this.updatedAt = tpl.updatedAt;

        // 恢复上次预览的数据源；没有则默认选第一个
        const savedDs = localStorage.getItem('label.editor.ds');
        if (savedDs && this.datasources.some((d) => String(d.id) === savedDs)) {
          this.previewDsId = savedDs;
        } else if (this.datasources.length) {
          this.previewDsId = String(this.datasources[0].id);
        }
        await this.loadPreviewData();

        this.$nextTick(() => {
          engineInstance = new LabelEngine({
            canvas: this.$refs.canvas,
            container: this.$refs.stage,
            doc: tpl.doc,
            onChange: (state, reason) => this.applyEngineState(state, reason),
            onCursor: (text) => { this.cursorText = text; },
            getPreviewContext: () => this.buildPreviewCtx()
          });
          this.applyEngineState(engineInstance.getState(), 'init');
          this.savedDocJson = JSON.stringify(engineInstance.getDoc());
          this.savedName = this.name;
          this.savedCategory = this.category;
          this.savedOnce = true;
          this.dirty = false;
          this.loading = false;
          this.statusText = '已加载 · ' + this.fmtDateTime(tpl.updatedAt) + ' 保存';
          this.updateTitle();
          window.addEventListener('beforeunload', (e) => {
            if (this.dirty) {
              e.preventDefault();
              e.returnValue = '';
            }
          });
          this.tryRefreshDefaultDpi();
        });
      } catch (e) {
        this.error = e.message || '加载模板失败';
        this.loading = false;
      }
    },

    tryRefreshDefaultDpi() {
      // 无实际作用：默认 DPI 已保存在模板 page.dpi 中
    },

    fmtDateTime(iso) { return App.fmtDate(iso, true); },
    typeLabel(t) { return LabelModel.TYPE_LABELS[t] || t; },
    fmtNum(n) {
      const v = Number(n);
      if (!isFinite(v)) return '0';
      return String(Math.round(v * 100) / 100);
    },
    round(n, digits) {
      const p = Math.pow(10, digits || 2);
      return Math.round((Number(n) || 0) * p) / p;
    },

    applyEngineState(state, reason) {
      this.selection = state.selection;
      this.obj = state.selection.length === 1 ? state.selection[0] : null;
      this.multi = state.selection.length > 1;
      this.selCount = state.selection.length;
      this.layers = state.layers;
      this.objectsCount = state.objectsCount;
      this.page = state.page;
      this.canUndo = state.canUndo;
      this.canRedo = state.canRedo;
      this.zoomPct = state.zoomPercent;
      this.snapOn = state.snapEnabled;
      this.gridOn = state.gridEnabled;
      if (['commit', 'history', 'cancel', 'reset', 'init'].includes(reason)) this.checkDirty();
    },

    checkDirty() {
      if (!engineInstance) { this.dirty = false; this.updateTitle(); return; }
      const docChanged = JSON.stringify(engineInstance.getDoc()) !== this.savedDocJson;
      const metaChanged = (this.name.trim() || '未命名模板') !== this.savedName || (this.category.trim() || '未分类') !== this.savedCategory;
      this.dirty = docChanged || metaChanged;
      this.updateTitle();
    },

    updateTitle() {
      const name = this.name.trim() || '未命名模板';
      document.title = (this.dirty ? '● ' : '') + name + ' · 标签编辑器';
    },

    // ================= 数据预览 =================
    buildPreviewCtx() {
      const row = this.previewRows.length ? this.previewRows[this.previewIdx] : null;
      return {
        data: row,
        seqIndex: this.previewIdx,
        now: new Date(),
        sequenceStart: this.settings && this.settings.sequenceStart != null ? Number(this.settings.sequenceStart) : 1,
        keepUnresolved: true
      };
    },

    async loadPreviewData() {
      if (!this.previewDsId) {
        this.previewDsDetail = null;
        this.previewRows = [];
        this.previewCols = [];
        this.previewIdx = 0;
        localStorage.removeItem('label.editor.ds');
        this.refreshPreview();
        return;
      }
      try {
        const d = await App.api('GET', '/api/datasources/' + this.previewDsId);
        this.previewDsDetail = d;
        this.previewCols = d.columns.slice();
        this.previewRows = d.rows;
        this.previewIdx = 0;
        localStorage.setItem('label.editor.ds', String(d.id));
      } catch (e) {
        App.toast('加载预览数据源失败：' + e.message, 'error');
        this.previewRows = [];
        this.previewCols = [];
      }
      this.refreshPreview();
    },

    refreshPreview() {
      if (engineInstance) engineInstance.scheduleRender();
    },

    onPreviewDsChange() {
      this.loadPreviewData();
    },

    stepPreview(delta) {
      if (!this.previewRows.length) return;
      this.previewIdx = Math.max(0, Math.min(this.previewRows.length - 1, this.previewIdx + delta));
      this.refreshPreview();
    },

    // ================= 保存 / 导出 / 打印 =================
    async save(silent) {
      if (!engineInstance || this.saving) return false;
      const name = this.name.trim() || '未命名模板';
      const category = this.category.trim() || '未分类';
      this.saving = true;
      this.statusText = '正在保存…';
      try {
        const t = await App.api('PUT', '/api/templates/' + this.templateId, {
          name: name,
          category: category,
          doc: engineInstance.getDoc()
        });
        this.name = t.name;
        this.category = t.category;
        this.updatedAt = t.updatedAt;
        this.savedDocJson = JSON.stringify(engineInstance.getDoc());
        this.savedName = t.name;
        this.savedCategory = t.category;
        this.savedOnce = true;
        this.dirty = false;
        this.statusText = '已保存 ' + this.fmtDateTime(t.updatedAt);
        this.updateTitle();
        if (!silent) App.toast('模板已保存（已生成历史快照）', 'success');
        return true;
      } catch (e) {
        this.statusText = '保存失败';
        if (!silent) App.toast('保存失败：' + e.message, 'error');
        else App.toast('保存失败：' + e.message, 'error');
        return false;
      } finally {
        this.saving = false;
      }
    },

    async exportPdf() {
      if (this.exporting || !engineInstance) return;
      if (this.dirty) {
        const ok = await this.save(true);
        if (!ok) return;
      }
      this.exporting = true;
      this.statusText = '正在生成 PDF…';
      try {
        const res = await App.api('POST', '/api/export/pdf', {
          templateId: this.templateId,
          dataSourceId: this.previewDsId ? Number(this.previewDsId) : null,
          // 工具栏「导出 PDF」= 当前预览的单张标签；批量导出请点击「打印」在弹窗中选择范围
          recordRange: this.previewDsId ? String(this.previewIdx + 1) : null,
          copies: 1,
          sequenceStart: Number(this.settings.sequenceStart) || 0
        }, { response: 'blob' });
        App.downloadBlob(res.blob, (this.name.trim() || '标签') + '.pdf');
        this.statusText = 'PDF 已导出';
        App.toast(this.previewDsId ? '已导出当前预览记录为 PDF（批量导出请点「打印」）' : 'PDF 已生成并开始下载', 'success');
      } catch (e) {
        this.statusText = '导出失败';
        App.toast('导出 PDF 失败：' + e.message, 'error');
      } finally {
        this.exporting = false;
      }
    },

    async exportImage() {
      if (this.exportingImage || !engineInstance) return;
      if (this.dirty) {
        const ok = await this.save(true);
        if (!ok) return;
      }
      this.exportingImage = true;
      this.statusText = '正在生成图片…';
      try {
        const res = await App.api('POST', '/api/export/image', {
          templateId: this.templateId,
          dataSourceId: this.previewDsId ? Number(this.previewDsId) : null,
          recordRange: this.previewDsId ? String(this.previewIdx + 1) : null,
          copies: 1,
          sequenceStart: Number(this.settings.sequenceStart) || 0,
          scale: 2,
          keepUnresolved: true
        }, { response: 'blob' });
        const base = this.name.trim() || '未命名模板';
        const filename = 'tsc-' + LabelTemplateJson.sanitizeFilename(base) + '.png';
        App.downloadBlob(res.blob, filename);
        this.statusText = '已导出 ' + filename;
        App.toast(this.previewDsId ? '已导出当前预览记录为图片：' + filename : '已导出图片：' + filename, 'success');
      } catch (e) {
        this.statusText = '导出图片失败';
        App.toast('导出图片失败：' + e.message, 'error', 6000);
      } finally {
        this.exportingImage = false;
      }
    },

    async exportJson() {
      if (!engineInstance) return;
      try {
        const displayName = this.name.trim() || '未命名模板';
        const payload = LabelTemplateJson.buildExport({
          name: displayName,
          category: this.category.trim() || '未分类',
          doc: engineInstance.getDoc()
        });
        await App.embedTemplateImages(payload);
        const filename = LabelTemplateJson.exportFilename(displayName);
        App.downloadBlob(new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' }), filename);
        this.statusText = '已导出 ' + filename;
        App.toast('已导出 ' + filename, 'success');
      } catch (e) {
        App.toast('导出 JSON 失败：' + e.message, 'error', 6000);
      }
    },

    openPrint() {
      PrintDialog.open({
        templateId: this.templateId,
        templateName: this.name || '未命名模板',
        dataSourceId: this.previewDsId || '',
        getTemplateName: () => this.name || '未命名模板',
        beforeRequest: async () => {
          if (!this.dirty) return;
          const ok = await this.save(true);
          if (!ok) throw new Error('保存模板失败，已取消操作');
        }
      });
    },

    // ================= 版本 =================
    async openVersions() {
      this.versionsOpen = true;
      this.versionsLoading = true;
      this.versions = [];
      try {
        this.versions = await App.api('GET', '/api/templates/' + this.templateId + '/versions');
      } catch (e) {
        App.toast('加载历史版本失败：' + e.message, 'error');
      } finally {
        this.versionsLoading = false;
      }
    },

    async restoreVersion(v) {
      const msg = '确定将模板恢复到 v' + v.version + '（' + App.fmtDate(v.savedAt, true) + '）吗？\n' +
        (this.dirty ? '当前有未保存的修改，将一并丢失。' : '恢复操作会生成一条新的历史快照，可再次回滚。');
      const ok = await App.confirm('恢复历史版本', msg, { okText: '恢复此版本' });
      if (!ok) return;
      try {
        const t = await App.api('POST', '/api/templates/' + this.templateId + '/versions/' + v.id + '/restore', {});
        engineInstance.replaceDoc(t.doc);
        this.name = t.name;
        this.category = t.category;
        this.updatedAt = t.updatedAt;
        this.savedDocJson = JSON.stringify(engineInstance.getDoc());
        this.savedName = t.name;
        this.savedCategory = t.category;
        this.dirty = false;
        this.updateTitle();
        this.versionsOpen = false;
        this.statusText = '已恢复到 v' + v.version + '（已生成新快照）';
        App.toast('已恢复到 v' + v.version, 'success');
      } catch (e) {
        App.toast('恢复失败：' + e.message, 'error');
      }
    },

    // ================= 工具栏 =================
    undo() { if (engineInstance) engineInstance.undo(); },
    redo() { if (engineInstance) engineInstance.redo(); },
    toggleSnap() { if (engineInstance) engineInstance.setSnap(!this.snapOn); },
    toggleGrid() { if (engineInstance) engineInstance.setGrid(!this.gridOn); },
    zoomIn() { if (engineInstance) engineInstance.zoomIn(); this.zoomMenuOpen = false; },
    zoomOut() { if (engineInstance) engineInstance.zoomOut(); this.zoomMenuOpen = false; },
    zoomFit() { if (engineInstance) engineInstance.fitToView(); this.zoomMenuOpen = false; },
    zoomTo(pct) {
      if (engineInstance) engineInstance.setZoomPercent(Number(pct) || 100);
      this.zoomMenuOpen = false;
    },

    toggleSidePanel() {
      this.sideCollapsed = !this.sideCollapsed;
      localStorage.setItem('label.editor.sideCollapsed', this.sideCollapsed ? '1' : '0');
      this.ctxMenu.open = false;
      this.zoomMenuOpen = false;
      this.$nextTick(() => {
        requestAnimationFrame(() => {
          if (!engineInstance) return;
          engineInstance.resize();
          engineInstance.recenterView();
          this.statusText = this.sideCollapsed ? '已收起右侧面板' : '已展开右侧面板';
        });
      });
    },

    addObject(type) {
      if (!engineInstance) return;
      engineInstance.addObject(type);
      this.tab = 'props';
      this.statusText = '已添加' + (LabelModel.TYPE_LABELS[type] || type);
      if (['text', 'barcode', 'qr'].includes(type)) this.focusContent(true);
    },

    /** 聚焦右侧内容输入框（新增对象 / 双击对象 / 右键编辑内容） */
    focusTitle() {
      this.$nextTick(() => {
        const el = this.$refs.titleInput;
        if (el) {
          try { el.focus(); el.select(); } catch (e) { /* ignore */ }
        }
      });
    },

    resetTitleInput() {
      this.name = this.savedName || this.name;
      this.checkDirty();
      const el = this.$refs.titleInput;
      if (el) el.blur();
    },

    focusContent(selectAll) {
      if (!this.obj || !['text', 'barcode', 'qr'].includes(this.obj.type)) return;
      this.tab = 'props';
      this.$nextTick(() => {
        const el = this.$refs.contentInput;
        if (!el) return;
        try {
          el.focus();
          if (selectAll !== false) el.select();
        } catch (e) { /* ignore */ }
      });
    },

    // ================= 画布双击 / 内联编辑 / 右键菜单 =================
    onStageDoubleClick(e) {
      if (!engineInstance) return;
      this.ctxMenu.open = false;
      const r = this.$refs.canvas.getBoundingClientRect();
      const hit = engineInstance.getObjectAtView({ x: e.clientX - r.left, y: e.clientY - r.top });
      if (!hit) return;
      if (hit.type === 'text') {
        // 文本对象：直接在画布上内联编辑
        this.openInlineEditor(hit.id);
        return;
      }
      if (engineInstance.selection.length !== 1 || engineInstance.selection[0] !== hit.id) {
        engineInstance.selectById(hit.id, false);
      }
      if (hit.type === 'barcode' || hit.type === 'qr') {
        this.focusContent(true);
        this.statusText = '正在编辑' + this.typeLabel(hit.type) + '内容';
      } else {
        this.tab = 'props';
      }
    },

    /** 在画布上打开文本对象的内联编辑框（位置、旋转、字号与画布一致） */
    openInlineEditor(id) {
      if (!engineInstance) return;
      const obj = engineInstance.getObject(id);
      if (!obj || obj.type !== 'text') return;
      if (this.inlineEdit.open) this.closeInlineEditor(true);

      const scale = engineInstance.viewScale;
      const w = Math.max(24, obj.w * scale);
      const h = Math.max(20, obj.h * scale);
      const cx = engineInstance.panX + (obj.x + obj.w / 2) * scale;
      const cy = engineInstance.panY + (obj.y + obj.h / 2) * scale;
      // 内联编辑字体与画布字号一致，并保证最小 16px，低缩放时也便于阅读与输入
      const fontPx = Math.max(16, (Number(obj.fontSize) || 3.5) * scale);
      const lineHeight = Math.max(0.5, Number(obj.lineHeight) || 1.25);
      const weight = obj.fontWeight === 'bold' ? 700 : 400;
      const align = obj.align === 'center' ? 'center' : (obj.align === 'right' ? 'right' : 'left');
      const raw = obj.content == null ? '' : String(obj.content);

      this.ctxMenu.open = false;
      this.zoomMenuOpen = false;
      if (engineInstance.selection.length !== 1 || engineInstance.selection[0] !== id) {
        engineInstance.selectById(id, false);
      }
      this.tab = 'props';
      engineInstance.setEditingObject(id);
      this.inlineEdit = {
        open: true,
        objId: id,
        value: raw,
        orig: raw,
        style:
          'left:' + (cx - w / 2).toFixed(2) + 'px;' +
          'top:' + (cy - h / 2).toFixed(2) + 'px;' +
          'width:' + w.toFixed(2) + 'px;' +
          'height:' + h.toFixed(2) + 'px;' +
          'transform:rotate(' + (Number(obj.rotation) || 0) + 'deg);' +
          'font-size:' + fontPx.toFixed(2) + 'px;' +
          'line-height:' + lineHeight + ';' +
          'font-weight:' + weight + ';' +
          'text-align:' + align + ';'
      };
      this.statusText = '正在直接编辑文本：Ctrl+Enter 完成，Esc 取消';
      this.$nextTick(() => {
        const el = this.$refs.inlineInput;
        if (el) {
          try { el.focus(); el.select(); } catch (err) { /* ignore */ }
        }
      });
    },

    /** 关闭内联编辑框；commit=true 时提交修改，false 时放弃修改 */
    closeInlineEditor(commit) {
      const ed = this.inlineEdit;
      if (!ed || !ed.open) return;
      this.inlineEdit = { open: false, objId: null, value: '', orig: '', style: '' };
      if (engineInstance) engineInstance.setEditingObject(null);
      if (commit && engineInstance) {
        const newVal = String(ed.value == null ? '' : ed.value);
        const obj = engineInstance.getObject(ed.objId);
        if (obj && newVal !== ed.orig) {
          engineInstance.updateObject(ed.objId, { content: newVal }, { coalesceKey: 'inline:' + ed.objId });
          this.statusText = '文本已更新';
        }
      } else if (!commit) {
        this.statusText = '已取消编辑';
      }
      // 如果焦点还在被移除的编辑框上，归还焦点给画布，方便继续用快捷键
      this.$nextTick(() => {
        const ae = document.activeElement;
        if (!ae || ae === document.body || (ae.classList && ae.classList.contains('inline-editor'))) {
          try { if (this.$refs.canvas) this.$refs.canvas.focus({ preventScroll: true }); } catch (err) { /* ignore */ }
        }
      });
    },

    onInlineBlur() {
      if (this.inlineEdit.open) this.closeInlineEditor(true);
    },

    onInlineKeydown(e) {
      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        e.stopPropagation();
        this.closeInlineEditor(true);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        this.closeInlineEditor(false);
      }
    },

    /** 在内联编辑时点击画布其他区域/侧栏：提交并关闭编辑框 */
    onStagePointerDown(e) {
      if (!this.inlineEdit.open) return;
      const t = e.target;
      if (t && t.closest && t.closest('.inline-edit-wrap')) return;
      this.closeInlineEditor(true);
    },

    /** 字号输入框上滚动鼠标滚轮微调字号（上滚增大、下滚减小，Shift 加速，Alt 精细） */
    onFontSizeWheel(e) {
      if (!engineInstance || !this.obj || this.obj.type !== 'text') return;
      const dir = e.deltaY < 0 ? 1 : (e.deltaY > 0 ? -1 : 0);
      if (!dir) return;
      const step = e.shiftKey ? 0.5 : (e.altKey ? 0.05 : 0.1);
      const cur = Number(this.obj.fontSize) || 3.5;
      const next = Math.round(Math.min(300, Math.max(0.5, cur + dir * step)) * 100) / 100;
      if (next === cur) return;
      engineInstance.updateObject(this.obj.id, { fontSize: next }, { coalesceKey: 'prop:fontSize:wheel' });
      this.statusText = '字号 ' + next + ' mm';
      this.$nextTick(() => {
        const el = this.$refs.fontSizeInput;
        if (el) el.value = this.fmtNum(next);
      });
    },

    openContextMenu(e) {
      if (!engineInstance) return;
      const stageRect = this.$refs.stage.getBoundingClientRect();
      const canvasRect = this.$refs.canvas.getBoundingClientRect();
      const hit = engineInstance.getObjectAtView({ x: e.clientX - canvasRect.left, y: e.clientY - canvasRect.top });
      if (hit) {
        if (!engineInstance.selection.includes(hit.id)) engineInstance.selectById(hit.id, false);
      } else {
        engineInstance.clearSelection();
      }
      this.zoomMenuOpen = false;
      this.ctxMenu = { open: true, x: e.clientX - stageRect.left, y: e.clientY - stageRect.top, objId: hit ? hit.id : null };
      this.$nextTick(() => {
        requestAnimationFrame(() => {
          const el = this.$refs.ctxMenu;
          if (!el || !this.ctxMenu.open) return;
          const w = el.offsetWidth || 200;
          const h = el.offsetHeight || 260;
          const stageW = this.$refs.stage.clientWidth || 0;
          const stageH = this.$refs.stage.clientHeight || 0;
          this.ctxMenu.x = Math.max(6, Math.min(this.ctxMenu.x, stageW - w - 6));
          this.ctxMenu.y = Math.max(6, Math.min(this.ctxMenu.y, stageH - h - 6));
        });
      });
    },

    closeContextMenu() {
      if (this.ctxMenu.open) this.ctxMenu.open = false;
    },

    ctxEditLabel() {
      if (this.multi || !this.obj) return '';
      if (this.obj.type === 'text') return '编辑文本内容';
      if (this.obj.type === 'barcode') return '编辑条码内容';
      if (this.obj.type === 'qr') return '编辑二维码内容';
      return '';
    },

    ctxAction(action) {
      this.ctxMenu.open = false;
      if (!engineInstance) return;
      switch (action) {
        case 'edit':
          if (this.obj && this.obj.type === 'text') this.openInlineEditor(this.obj.id);
          else this.focusContent(true);
          break;
        case 'duplicate':
          engineInstance.duplicateSelected();
          this.statusText = '已复制一份到画布';
          break;
        case 'copy': {
          const n = engineInstance.copySelection();
          if (n) this.statusText = '已复制 ' + n + ' 个对象';
          break;
        }
        case 'cut': {
          const n = engineInstance.cutSelection();
          if (n) this.statusText = '已剪切 ' + n + ' 个对象';
          break;
        }
        case 'paste':
          engineInstance.pasteClipboard();
          this.statusText = '已粘贴';
          break;
        case 'front':
        case 'up':
        case 'down':
        case 'back':
          engineInstance.zOrder(action);
          break;
        case 'centerH':
          engineInstance.centerSelectionToPage('h');
          break;
        case 'centerV':
          engineInstance.centerSelectionToPage('v');
          break;
        case 'delete':
          engineInstance.deleteSelected();
          break;
        case 'selectAll':
          engineInstance.selectAll();
          break;
        case 'fit':
          this.zoomFit();
          break;
        case 'zoom100':
          this.zoomTo(100);
          break;
        case 'zoom200':
          this.zoomTo(200);
          break;
        default:
          break;
      }
    },

    triggerAddImage() {
      this.$refs.addImageInput.click();
    },

    triggerReplaceImage() {
      if (!this.obj || this.obj.type !== 'image') return;
      this.$refs.replaceImageInput.click();
    },

    async uploadImageFile(file) {
      if (!file) return null;
      if (!/^image\//.test(file.type || '')) {
        App.toast('请选择图片文件（PNG / JPG / GIF / BMP / WEBP）', 'warn');
        return null;
      }
      if (file.size > 15 * 1024 * 1024) {
        App.toast('图片过大（最大 15MB）', 'warn');
        return null;
      }
      this.uploading = true;
      this.statusText = '正在上传图片…';
      try {
        const up = await App.api('POST', '/api/uploads', file, {
          headers: {
            'Content-Type': file.type || 'application/octet-stream',
            'X-File-Name': encodeURIComponent(file.name || 'image')
          }
        });
        this.statusText = '图片已上传';
        return up;
      } catch (e) {
        App.toast('上传失败：' + e.message, 'error');
        this.statusText = '上传失败';
        return null;
      } finally {
        this.uploading = false;
      }
    },

    async onAddImageFile(e) {
      const file = e.target.files && e.target.files[0];
      e.target.value = '';
      if (!file) return;
      const up = await this.uploadImageFile(file);
      if (!up) return;
      const maxW = Math.min(34, Math.max(6, this.page.widthMm - 4));
      const maxH = Math.min(28, Math.max(6, this.page.heightMm - 4));
      let w = maxW;
      let h = w * up.height / Math.max(1, up.width);
      if (h > maxH) { h = maxH; w = h * up.width / Math.max(1, up.height); }
      engineInstance.addObject('image', { src: up.url, w: this.round(Math.max(3, w), 2), h: this.round(Math.max(3, h), 2) });
      this.tab = 'props';
      App.toast('图片已添加到画布', 'success');
    },

    async onReplaceImageFile(e) {
      const file = e.target.files && e.target.files[0];
      e.target.value = '';
      if (!file || !this.obj || this.obj.type !== 'image') return;
      const up = await this.uploadImageFile(file);
      if (!up) return;
      engineInstance.updateObject(this.obj.id, { src: up.url });
      App.toast('图片已更换', 'success');
    },

    // ================= 属性编辑 =================
    setProp(key, value) {
      if (!engineInstance || !this.obj) return;
      if (this.obj[key] === value) return;
      engineInstance.updateObject(this.obj.id, { [key]: value }, { coalesceKey: 'prop:' + key });
    },

    setNumFromEvent(key, e, opts) {
      if (!engineInstance || !this.obj) return;
      const el = e.target;
      let n = Number(el.value);
      if (!isFinite(n) || el.value === '') {
        el.value = this.fmtNum(this.obj[key]);
        return;
      }
      opts = opts || {};
      if (opts.int) n = Math.round(n);
      if (opts.min != null) n = Math.max(opts.min, n);
      if (opts.max != null) n = Math.min(opts.max, n);
      n = Math.round(n * 1000) / 1000;
      if (this.obj[key] === n) {
        el.value = this.fmtNum(n);
        return;
      }
      engineInstance.updateObject(this.obj.id, { [key]: n }, { coalesceKey: 'prop:' + key });
      if (el.value !== '' && Number(el.value) !== n) el.value = n;
      else if (Number(el.value) === n) el.value = this.fmtNum(n);
    },

    setRangeProp(key, e, opts) {
      if (!engineInstance || !this.obj) return;
      let n = Number(e.target.value);
      if (!isFinite(n)) return;
      if (opts && opts.int) n = Math.round(n);
      engineInstance.updateObject(this.obj.id, { [key]: n }, { coalesceKey: 'prop:' + key });
    },

    setRotation(deg) {
      if (!engineInstance || !this.obj) return;
      engineInstance.updateObject(this.obj.id, { rotation: Number(deg) || 0 });
    },

    rotateSelected(delta) {
      if (engineInstance) engineInstance.rotateSelected(delta);
    },

    symbologyHint() {
      if (!this.obj || this.obj.type !== 'barcode') return '';
      const s = LabelModel.findSymbology(this.obj.symbology);
      return s ? s.hint : '';
    },

    insertToken(token) {
      if (!engineInstance || !this.obj) return;
      if (!['text', 'barcode', 'qr'].includes(this.obj.type)) return;
      const el = this.$refs.contentInput;
      const cur = String(this.obj.content == null ? '' : this.obj.content);
      let pos = cur.length;
      let focused = false;
      if (el && document.activeElement === el && typeof el.selectionStart === 'number') {
        pos = el.selectionStart;
        focused = true;
        if (typeof el.selectionEnd === 'number' && el.selectionEnd !== el.selectionStart) {
          // 替换选中内容
          const next = cur.slice(0, el.selectionStart) + token + cur.slice(el.selectionEnd);
          this.setProp('content', next);
          this.$nextTick(() => { this.setCaret(el, el.selectionStart + token.length); });
          return;
        }
      }
      const next = focused ? cur.slice(0, pos) + token + cur.slice(pos) : cur + token;
      this.setProp('content', next);
      const caret = focused ? pos + token.length : next.length;
      this.$nextTick(() => { this.setCaret(el, caret); });
    },

    setCaret(el, pos) {
      if (!el) return;
      try {
        el.focus();
        el.setSelectionRange(pos, pos);
      } catch (e) { /* ignore */ }
    },

    // ================= 对齐 / 图层 / 页面 =================
    align(mode) { if (engineInstance) engineInstance.alignSelection(mode); },
    distribute(axis) { if (engineInstance) engineInstance.distributeSelection(axis); },
    centerPage(axis) { if (engineInstance) engineInstance.centerSelectionToPage(axis); },
    zOrder(cmd) { if (engineInstance) engineInstance.zOrder(cmd); },
    moveLayer(id, dir) { if (engineInstance) engineInstance.moveLayer(id, dir); },
    selectLayer(id, e) { if (engineInstance) engineInstance.selectById(id, e.shiftKey); },
    duplicateSelected() { if (engineInstance) engineInstance.duplicateSelected(); },
    deleteSelected() { if (engineInstance) engineInstance.deleteSelected(); },

    applyPagePresetValue(value) {
      const idx = Number(value);
      if (isNaN(idx) || idx < 0 || !engineInstance) return;
      const p = this.pagePresets[idx];
      if (!p) return;
      engineInstance.setPage({ widthMm: p.widthMm, heightMm: p.heightMm, gapMm: p.gapMm });
      this.statusText = '已应用页面尺寸：' + p.name;
    },

    setPageFromEvent(key, e) {
      if (!engineInstance) return;
      const el = e.target;
      let n = Number(el.value);
      const limits = { widthMm: [5, 1000], heightMm: [5, 1000], gapMm: [0, 100] };
      if (!isFinite(n) || el.value === '' || !limits[key]) {
        el.value = this.fmtNum(engineInstance.doc.page[key]);
        return;
      }
      n = Math.max(limits[key][0], Math.min(limits[key][1], n));
      engineInstance.setPage({ [key]: n });
      el.value = this.fmtNum(engineInstance.doc.page[key]);
    },

    setPageDpiValue(dpi) {
      if (!engineInstance) return;
      engineInstance.setPage({ dpi: Number(dpi) || 203 });
    },

    pageDotsText() {
      const p = this.page;
      return Math.round(p.widthMm * p.dpi / 25.4) + ' × ' + Math.round(p.heightMm * p.dpi / 25.4) + ' dots/页';
    },

    // ================= 键盘快捷键 =================
    onKey(e) {
      const t = e.target;
      const editing = t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable);
      const mod = e.ctrlKey || e.metaKey;
      if (mod) {
        const k = (e.key || '').toLowerCase();
        if (k === 's') { e.preventDefault(); if (this.inlineEdit.open) this.closeInlineEditor(true); this.save(); return; }
        if (!editing) {
          if (k === '=' || k === '+') { e.preventDefault(); this.zoomIn(); return; }
          if (k === '-') { e.preventDefault(); this.zoomOut(); return; }
          if (k === '0') { e.preventDefault(); this.zoomTo(100); return; }
        }
        if (editing) return;
        if (!engineInstance) return;
        if (k === 'z') { e.preventDefault(); if (e.shiftKey) this.redo(); else this.undo(); return; }
        if (k === 'y') { e.preventDefault(); this.redo(); return; }
        if (k === 'c') { e.preventDefault(); const n = engineInstance.copySelection(); if (n) this.statusText = '已复制 ' + n + ' 个对象'; return; }
        if (k === 'x') { e.preventDefault(); const n = engineInstance.cutSelection(); if (n) this.statusText = '已剪切 ' + n + ' 个对象'; return; }
        if (k === 'v') { e.preventDefault(); engineInstance.pasteClipboard(); return; }
        if (k === 'd') { e.preventDefault(); engineInstance.duplicateSelected(); return; }
        if (k === 'a') { e.preventDefault(); engineInstance.selectAll(); return; }
        if (k === ']') { e.preventDefault(); engineInstance.zOrder('front'); return; }
        if (k === '[') { e.preventDefault(); engineInstance.zOrder('back'); return; }
        return;
      }
      if (editing || !engineInstance) return;
      switch (e.key) {
        case 'Delete':
        case 'Backspace':
          e.preventDefault();
          engineInstance.deleteSelected();
          break;
        case 'Escape':
          if (this.ctxMenu.open || this.zoomMenuOpen) {
            this.ctxMenu.open = false;
            this.zoomMenuOpen = false;
          } else if (!engineInstance.cancelInteraction()) {
            engineInstance.clearSelection();
          }
          break;
        case 'ArrowLeft':
          e.preventDefault(); engineInstance.nudge(-1, 0, e.shiftKey); break;
        case 'ArrowRight':
          e.preventDefault(); engineInstance.nudge(1, 0, e.shiftKey); break;
        case 'ArrowUp':
          e.preventDefault(); engineInstance.nudge(0, -1, e.shiftKey); break;
        case 'ArrowDown':
          e.preventDefault(); engineInstance.nudge(0, 1, e.shiftKey); break;
        case '=':
        case '+':
          e.preventDefault(); this.zoomIn(); break;
        case '-':
          e.preventDefault(); this.zoomOut(); break;
        case '0':
          e.preventDefault(); this.zoomTo(100); break;
        case 'f':
        case 'F':
          e.preventDefault(); this.zoomFit(); break;
        default:
          break;
      }
    }
  };
}

window.editorPage = editorPage;
