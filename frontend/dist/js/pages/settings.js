/* global Alpine, App */
function buildPrinterOptions(printers, defaultPrinter, current) {
  const opts = [];
  let defaultLabel = '跟随系统默认打印机';
  if (defaultPrinter) defaultLabel += '（' + defaultPrinter + '）';
  else defaultLabel += '（系统未设置默认打印机）';
  opts.push({ value: '', label: defaultLabel });
  const names = new Set();
  (printers || []).forEach((p) => {
    names.add(p.name);
    opts.push({ value: p.name, label: p.name + (p.isDefault ? '（系统默认）' : '') });
  });
  if (current && !names.has(current)) {
    opts.push({ value: current, label: current + '（当前配置，未在系统中找到）' });
  }
  return opts;
}

function settingsPage() {
  return {
    loading: true,
    saving: false,
    loaded: false,
    printers: [],
    defaultPrinter: '',
    printersError: '',

    form: {
      printerName: '',
      density: 8,
      speed: 4,
      defaultDpi: 203,
      defaultCopies: 1,
      textMode: 'hybrid',
      sequenceStart: 1
    },

    init() {
      this.load();
    },

    printerOptions() {
      return buildPrinterOptions(this.printers, this.defaultPrinter, this.form.printerName);
    },

    async load() {
      this.loading = true;
      try {
        const s = await App.api('GET', '/api/settings');
        this.printers = Array.isArray(s.printers) ? s.printers : [];
        this.defaultPrinter = s.defaultPrinter || '';
        this.printersError = s.printersError || '';
        this.form = {
          printerName: s.printerName || '',
          density: s.density == null ? 8 : s.density,
          speed: s.speed == null ? 4 : s.speed,
          defaultDpi: s.defaultDpi == null ? 203 : s.defaultDpi,
          defaultCopies: s.defaultCopies == null ? 1 : s.defaultCopies,
          textMode: s.textMode || 'hybrid',
          sequenceStart: s.sequenceStart == null ? 1 : s.sequenceStart
        };
        this.loaded = true;
      } catch (e) {
        App.toast('加载设置失败：' + e.message, 'error');
      } finally {
        this.loading = false;
      }
    },

    async save() {
      if (this.saving) return;
      this.saving = true;
      const payload = {
        printerName: this.form.printerName,
        density: Number(this.form.density),
        speed: Number(this.form.speed),
        defaultDpi: Number(this.form.defaultDpi) || 203,
        defaultCopies: Number(this.form.defaultCopies) || 1,
        textMode: this.form.textMode,
        sequenceStart: Number(this.form.sequenceStart) || 0
      };
      try {
        const s = await App.api('PUT', '/api/settings', payload);
        this.printers = Array.isArray(s.printers) ? s.printers : this.printers;
        this.defaultPrinter = s.defaultPrinter || '';
        this.printersError = s.printersError || '';
        this.form = {
          printerName: s.printerName || '',
          density: s.density == null ? 8 : s.density,
          speed: s.speed == null ? 4 : s.speed,
          defaultDpi: s.defaultDpi == null ? 203 : s.defaultDpi,
          defaultCopies: s.defaultCopies == null ? 1 : s.defaultCopies,
          textMode: s.textMode || 'hybrid',
          sequenceStart: s.sequenceStart == null ? 1 : s.sequenceStart
        };
        App.toast('设置已保存', 'success');
      } catch (e) {
        App.toast('保存失败：' + e.message, 'error');
      } finally {
        this.saving = false;
      }
    }
  };
}
window.settingsPage = settingsPage;
