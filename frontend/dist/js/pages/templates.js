/* global Alpine, App, PrintDialog, LabelModel */
function templatesPage() {
  return {
    loading: true,
    items: [],
    categories: [],
    q: '',
    category: '',
    createOpen: false,
    creating: false,
    importing: false,
    dragId: null,
    dragOverId: null,
    dragOverAfter: false,
    defaultDpi: 203,
    form: { name: '', category: '', widthMm: 60, heightMm: 40, gapMm: 2, dpi: 203 },
    presets: LabelModel.PAGE_PRESETS,

    init() {
      const params = new URLSearchParams(location.search);
      if (params.get('category')) this.category = params.get('category');
      this.load();
      App.api('GET', '/api/settings').then((s) => {
        if (s && s.defaultDpi) this.defaultDpi = Number(s.defaultDpi) || 203;
      }).catch(() => {});
    },

    async load() {
      this.loading = true;
      try {
        const qs = new URLSearchParams();
        if (this.q.trim()) qs.set('q', this.q.trim());
        if (this.category) qs.set('category', this.category);
        const [items, cats] = await Promise.all([
          App.api('GET', '/api/templates' + (qs.toString() ? '?' + qs.toString() : '')),
          App.api('GET', '/api/templates/categories')
        ]);
        this.items = items;
        const catSet = new Set(cats);
        items.forEach((t) => catSet.add(t.category));
        this.categories = Array.from(catSet).filter(Boolean);
      } catch (e) {
        App.toast('加载失败：' + e.message, 'error');
      } finally {
        this.loading = false;
      }
    },

    paperStyle(t) {
      const maxW = 168, maxH = 88;
      const s = Math.min(maxW / Math.max(1, t.widthMm), maxH / Math.max(1, t.heightMm));
      const w = Math.max(58, Math.round(t.widthMm * s) + 16);
      const h = Math.max(36, Math.round(t.heightMm * s) + 14);
      return 'width:' + w + 'px;height:' + h + 'px';
    },

    fmt(iso) { return App.fmtDate(iso); },

    // ===== 自定义拖拽排序 =====
    onDragStart(t, e) {
      if (this.items.length < 2) {
        if (e && e.preventDefault) e.preventDefault();
        return;
      }
      this.dragId = t.id;
      this.dragOverId = null;
      this.dragOverAfter = false;
      if (e && e.dataTransfer) {
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', String(t.id)); } catch (err) { /* ignore */ }
      }
    },

    onDragEnd() {
      this.dragId = null;
      this.dragOverId = null;
      this.dragOverAfter = false;
    },

    onCardDragOver(t, e) {
      if (this.dragId == null || t.id === this.dragId) return;
      const rect = e.currentTarget.getBoundingClientRect();
      const dx = (e.clientX - rect.left) / Math.max(1, rect.width) - 0.5;
      const dy = (e.clientY - rect.top) / Math.max(1, rect.height) - 0.5;
      const after = Math.abs(dx) >= Math.abs(dy) ? dx > 0 : dy > 0;
      if (this.dragOverId !== t.id || this.dragOverAfter !== after) {
        this.dragOverId = t.id;
        this.dragOverAfter = after;
      }
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
    },

    onCardDragLeave(t, e) {
      if (this.dragOverId !== t.id) return;
      const to = e.relatedTarget;
      if (to && e.currentTarget.contains(to)) return;
      this.dragOverId = null;
    },

    async onCardDrop(t, e) {
      const dragId = this.dragId;
      if (dragId == null) return;
      const after = this.dragOverId === t.id ? this.dragOverAfter : false;
      this.onDragEnd();
      if (dragId === t.id) return;
      const from = this.items.findIndex((x) => x.id === dragId);
      if (from < 0) return;
      const dragged = this.items[from];
      const rest = this.items.filter((x) => x.id !== dragId);
      let to = rest.findIndex((x) => x.id === t.id);
      if (to < 0) return;
      if (after) to += 1;
      rest.splice(to, 0, dragged);
      // 顺序未变化时不请求接口
      if (rest.every((x, i) => x.id === this.items[i].id)) return;
      this.items = rest;
      try {
        await App.api('POST', '/api/templates/reorder', { ids: rest.map((x) => x.id) });
        App.toast('模板顺序已保存', 'success');
      } catch (err) {
        App.toast('保存排序失败：' + err.message, 'error');
        this.load();
      }
    },

    openCreate() {
      this.form = { name: '', category: this.category || '', widthMm: 60, heightMm: 40, gapMm: 2, dpi: this.defaultDpi || 203 };
      this.createOpen = true;
    },

    applyPreset(idx) {
      const i = Number(idx);
      if (isNaN(i) || i < 0) return;
      const p = this.presets[i];
      if (!p) return;
      this.form.widthMm = p.widthMm;
      this.form.heightMm = p.heightMm;
      this.form.gapMm = p.gapMm;
    },

    async create() {
      if (this.creating) return;
      const name = this.form.name.trim();
      if (!name) { App.toast('请输入模板名称', 'warn'); return; }
      if (!(this.form.widthMm >= 5 && this.form.widthMm <= 1000) || !(this.form.heightMm >= 5 && this.form.heightMm <= 1000)) {
        App.toast('标签尺寸需在 5–1000 mm 之间', 'warn');
        return;
      }
      this.creating = true;
      try {
        const t = await App.api('POST', '/api/templates', {
          name: name,
          category: this.form.category.trim() || '未分类',
          widthMm: Number(this.form.widthMm),
          heightMm: Number(this.form.heightMm),
          gapMm: Number(this.form.gapMm) || 0,
          dpi: Number(this.form.dpi) || 203
        });
        location.href = '/editor.html?id=' + t.id;
      } catch (e) {
        App.toast('创建失败：' + e.message, 'error');
      } finally {
        this.creating = false;
      }
    },

    edit(t) { location.href = '/editor.html?id=' + t.id; },

    print(t) { PrintDialog.open({ templateId: t.id, templateName: t.name }); },

    // ===== 导出 JSON =====
    async exportJson(t) {
      try {
        const tpl = await App.api('GET', '/api/templates/' + t.id);
        const payload = LabelTemplateJson.buildExport({
          name: tpl.name,
          category: tpl.category,
          doc: tpl.doc
        });
        await App.embedTemplateImages(payload);
        const filename = LabelTemplateJson.exportFilename(tpl.name);
        App.downloadBlob(new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' }), filename);
        App.toast('已导出 ' + filename, 'success');
      } catch (e) {
        App.toast('导出 JSON 失败：' + e.message, 'error', 6000);
      }
    },

    // ===== 导入 JSON =====
    triggerImport() {
      if (this.importing) return;
      const input = this.$refs.importInput;
      if (!input) return;
      input.value = '';
      input.click();
    },

    async onImportFile(e) {
      const file = e.target.files && e.target.files[0];
      e.target.value = '';
      if (!file) return;
      await this.handleImportFile(file);
    },

    async handleImportFile(file) {
      if (this.importing) return;
      this.importing = true;
      try {
        if (file.size > 35 * 1024 * 1024) {
          await App.alert('导入失败', 'JSON 文件过大（最大 35MB）');
          return;
        }
        let text;
        try {
          text = await file.text();
        } catch (err) {
          await App.alert('导入失败', '读取文件失败：' + err.message);
          return;
        }
        let data;
        try {
          data = JSON.parse(String(text).replace(/^\uFEFF/, ''));
        } catch (err) {
          await App.alert('JSON 解析失败', '文件不是合法的 JSON 格式：\n' + err.message);
          return;
        }
        let parsed;
        try {
          parsed = LabelTemplateJson.parseImport(data);
        } catch (err) {
          await App.alert('JSON 校验未通过', err.message);
          return;
        }
        const imageCount = Object.keys(parsed.images || {}).length;
        const page = parsed.doc.page;
        const summary = '文件：' + file.name + '\n' +
          '标签名称：' + parsed.name + '\n' +
          '分类：' + parsed.category + '\n' +
          '页面尺寸：' + page.widthMm + ' × ' + page.heightMm + ' mm，间隙 ' + page.gapMm + ' mm，' + page.dpi + ' dpi\n' +
          '对象数量：' + parsed.doc.objects.length + ' 个\n' +
          '内嵌图片：' + imageCount + ' 张\n\n' +
          '确认导入为一个新的标签模板并打开编辑器？';
        const ok = await App.confirm('导入标签模板 JSON', summary, { okText: '导入并打开', cancelText: '取消' });
        if (!ok) return;
        try {
          const tpl = await App.api('POST', '/api/templates/import', data);
          App.toast('标签模板已导入', 'success');
          location.href = '/editor.html?id=' + tpl.id;
        } catch (err) {
          await App.alert('导入失败', err.message);
        }
      } finally {
        this.importing = false;
      }
    },

    async rename(t) {
      const newName = await App.prompt('重命名标签', '请输入新的标签模板名称（显示在模板库、编辑器标题与打印记录中）。', {
        value: t.name,
        placeholder: '标签名称',
        okText: '保存名称',
        maxLength: 100
      });
      if (newName == null) return;
      const name = newName.trim();
      if (!name) { App.toast('标签名称不能为空', 'warn'); return; }
      if (name === t.name) return;
      try {
        const updated = await App.api('PUT', '/api/templates/' + t.id, { name: name });
        t.name = updated.name;
        t.updatedAt = updated.updatedAt;
        App.toast('标签名称已修改', 'success');
        // 重新加载以使排序与搜索结果保持最新
        this.load();
      } catch (e) {
        App.toast('重命名失败：' + e.message, 'error');
      }
    },

    async duplicate(t) {
      try {
        await App.api('POST', '/api/templates/' + t.id + '/duplicate', {});
        App.toast('已复制模板', 'success');
        this.load();
      } catch (e) {
        App.toast('复制失败：' + e.message, 'error');
      }
    },

    async remove(t) {
      const ok = await App.confirm('删除模板', '确定要删除模板「' + t.name + '」吗？\n历史打印记录会保留，但此操作无法撤销。', { okText: '删除', danger: true });
      if (!ok) return;
      try {
        await App.api('DELETE', '/api/templates/' + t.id);
        App.toast('模板已删除', 'success');
        this.load();
      } catch (e) {
        App.toast('删除失败：' + e.message, 'error');
      }
    }
  };
}
window.templatesPage = templatesPage;
