/* global Alpine, App */
function datasourcesPage() {
  return {
    loading: true,
    list: [],
    currentId: null,
    name: '',
    type: 'manual',
    columns: [],
    rows: [],
    savedSnapshot: '',
    saving: false,
    updatedAt: null,

    importOpen: false,
    importName: '',
    importFileName: '',
    importCsv: '',
    importSize: 0,
    importing: false,

    init() {
      this.loadList();
    },

    snapshot() {
      return JSON.stringify({ name: this.name, columns: this.columns, rows: this.rows });
    },

    get dirty() {
      return this.currentId !== null && this.snapshot() !== this.savedSnapshot;
    },

    async loadList(selectId) {
      this.loading = true;
      try {
        this.list = await App.api('GET', '/api/datasources');
        const targetId = selectId != null ? selectId : this.currentId;
        if (this.list.length) {
          const found = this.list.find((d) => d.id === targetId) || this.list[0];
          await this.select(found.id, true);
        } else {
          this.currentId = null;
          this.name = '';
          this.columns = [];
          this.rows = [];
          this.savedSnapshot = '';
        }
      } catch (e) {
        App.toast('加载数据源失败：' + e.message, 'error');
      } finally {
        this.loading = false;
      }
    },

    async select(id, force) {
      if (!force && this.dirty && id !== this.currentId) {
        const ok = await App.confirm('放弃未保存的修改？', '当前数据源有未保存的修改，切换后将丢失。', { okText: '放弃并切换', danger: true });
        if (!ok) return;
      }
      if (id === this.currentId && !force) return;
      try {
        const d = await App.api('GET', '/api/datasources/' + id);
        this.currentId = d.id;
        this.name = d.name;
        this.type = d.type;
        this.columns = d.columns.slice();
        this.rows = d.rows.map((r) => Object.assign({}, r));
        this.updatedAt = d.updatedAt;
        this.savedSnapshot = this.snapshot();
      } catch (e) {
        App.toast('加载失败：' + e.message, 'error');
      }
    },

    async createBlank() {
      if (this.dirty) {
        const ok = await App.confirm('放弃未保存的修改？', '当前数据源有未保存的修改，新建后将丢失。', { okText: '放弃并新建', danger: true });
        if (!ok) return;
      }
      try {
        const d = await App.api('POST', '/api/datasources', {
          name: '未命名数据源',
          columns: ['字段1', '字段2'],
          rows: [{ '字段1': '', '字段2': '' }]
        });
        await this.loadList();
        await this.select(d.id, true);
        App.toast('已新建数据源', 'success');
      } catch (e) {
        App.toast('新建失败：' + e.message, 'error');
      }
    },

    addRow() {
      const row = {};
      this.columns.forEach((c) => { row[c] = ''; });
      this.rows.push(row);
    },

    removeRow(idx) {
      this.rows.splice(idx, 1);
    },

    uniqueColumnName(base) {
      let name = base;
      let n = 2;
      while (this.columns.includes(name)) name = base + '_' + (n++);
      return name;
    },

    addColumn() {
      let n = this.columns.length + 1;
      let name = '字段' + n;
      while (this.columns.includes(name)) { n++; name = '字段' + n; }
      this.columns.push(name);
      this.rows.forEach((r) => { r[name] = ''; });
    },

    renameColumn(idx, newName) {
      const oldName = this.columns[idx];
      const trimmed = String(newName == null ? '' : newName).trim();
      if (!trimmed || trimmed === oldName) return;
      if (this.columns.includes(trimmed)) {
        App.toast('列名已存在：' + trimmed, 'warn');
        return;
      }
      this.columns[idx] = trimmed;
      this.rows.forEach((r) => {
        r[trimmed] = r[oldName] == null ? '' : r[oldName];
        delete r[oldName];
      });
    },

    async removeColumn(idx) {
      if (this.columns.length <= 1) {
        App.toast('至少保留一列', 'warn');
        return;
      }
      const col = this.columns[idx];
      const ok = await App.confirm('删除列', '确定删除列「' + col + '」及其所有数据吗？', { okText: '删除', danger: true });
      if (!ok) return;
      this.columns.splice(idx, 1);
      this.rows.forEach((r) => { delete r[col]; });
    },

    async save() {
      if (this.currentId === null || this.saving) return;
      const name = this.name.trim() || '未命名数据源';
      if (!this.columns.length) { App.toast('至少需要一个字段列', 'warn'); return; }
      this.saving = true;
      try {
        const d = await App.api('PUT', '/api/datasources/' + this.currentId, {
          name: name,
          columns: this.columns,
          rows: this.rows
        });
        this.name = d.name;
        this.columns = d.columns.slice();
        this.rows = d.rows.map((r) => Object.assign({}, r));
        this.updatedAt = d.updatedAt;
        this.savedSnapshot = this.snapshot();
        const item = this.list.find((x) => x.id === d.id);
        if (item) {
          item.name = d.name;
          item.columns = d.columns.slice();
          item.rowCount = d.rows.length;
          item.updatedAt = d.updatedAt;
        }
        App.toast('数据源已保存', 'success');
      } catch (e) {
        App.toast('保存失败：' + e.message, 'error');
      } finally {
        this.saving = false;
      }
    },

    async remove() {
      if (this.currentId === null) return;
      const ok = await App.confirm('删除数据源', '确定要删除数据源「' + this.name + '」吗？此操作无法撤销。', { okText: '删除', danger: true });
      if (!ok) return;
      try {
        await App.api('DELETE', '/api/datasources/' + this.currentId);
        const wasCurrent = this.currentId;
        this.currentId = null;
        this.savedSnapshot = this.snapshot();
        App.toast('数据源已删除', 'success');
        await this.loadList(this.list.find((d) => d.id !== wasCurrent)?.id);
      } catch (e) {
        App.toast('删除失败：' + e.message, 'error');
      }
    },

    // ===== CSV 导入 =====
    openImport() {
      this.importOpen = true;
      this.importName = '';
      this.importFileName = '';
      this.importCsv = '';
      this.importSize = 0;
    },

    async onImportFile(e) {
      const file = e.target.files && e.target.files[0];
      if (!file) return;
      if (file.size > 5 * 1024 * 1024) {
        App.toast('CSV 文件过大（最大 5MB）', 'warn');
        e.target.value = '';
        return;
      }
      try {
        const buf = await file.arrayBuffer();
        let text;
        try {
          text = new TextDecoder('utf-8', { fatal: true }).decode(buf);
        } catch (e1) {
          // Excel 另存的 CSV 常见为 ANSI / GBK 编码，自动回退解码
          try {
            text = new TextDecoder('gb18030', { fatal: true }).decode(buf);
          } catch (e2) {
            text = new TextDecoder('utf-8').decode(buf);
          }
        }
        this.importCsv = text;
        this.importSize = file.size;
        this.importFileName = file.name;
        if (!this.importName) this.importName = file.name.replace(/\.[^.]+$/, '');
        const preview = [];
        const lines = text.replace(/^\uFEFF/, '').split(/\r?\n/).filter((l) => l.trim()).slice(0, 3);
        lines.forEach((l) => preview.push(l.length > 90 ? l.slice(0, 90) + '…' : l));
        const el = document.getElementById('csv-preview');
        if (el) el.textContent = preview.join('\n');
      } catch (err) {
        App.toast('读取文件失败：' + err.message, 'error');
      }
    },

    async doImport() {
      if (this.importing) return;
      if (!this.importCsv.trim()) { App.toast('请选择 CSV 文件', 'warn'); return; }
      if (this.dirty) {
        const ok = await App.confirm('放弃未保存的修改？', '当前数据源有未保存的修改，导入新数据源后将丢失。', { okText: '放弃并导入', danger: true });
        if (!ok) return;
      }
      const name = this.importName.trim() || this.importFileName.replace(/\.[^.]+$/, '') || 'CSV 数据源';
      this.importing = true;
      try {
        const d = await App.api('POST', '/api/datasources/import-csv', { name: name, csv: this.importCsv });
        this.importOpen = false;
        await this.loadList();
        await this.select(d.id, true);
        App.toast('已导入 ' + d.rows.length + ' 条记录、' + d.columns.length + ' 列', 'success');
      } catch (e) {
        App.toast('导入失败：' + e.message, 'error');
      } finally {
        this.importing = false;
      }
    },

    fmt(iso) { return App.fmtDate(iso); }
  };
}
window.datasourcesPage = datasourcesPage;
