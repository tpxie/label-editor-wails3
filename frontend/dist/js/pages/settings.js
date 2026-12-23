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

    mcpConfig: null,
    mcpLoading: false,
    mcpShowToken: false,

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
      this.loadMcpConfig();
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
    },

    // ===== MCP 接口配置 =====
    async loadMcpConfig() {
      this.mcpLoading = true;
      try {
        this.mcpConfig = await App.api('GET', '/api/mcp/config');
      } catch (e) {
        App.toast('加载 MCP 配置失败：' + e.message, 'error');
      } finally {
        this.mcpLoading = false;
      }
    },

    mcpEndpointUrl() {
      if (this.mcpConfig && this.mcpConfig.endpointUrl) return this.mcpConfig.endpointUrl;
      const base = (location.origin && location.origin !== 'null' && !/wails\.localhost/.test(location.origin))
        ? location.origin
        : 'http://127.0.0.1:3000';
      return base + ((this.mcpConfig && this.mcpConfig.endpointPath) || '/mcp');
    },

    mcpClientExample() {
      const token = (this.mcpConfig && this.mcpConfig.token) || '<MCP_TOKEN>';
      return JSON.stringify({
        mcpServers: {
          'label-editor': {
            type: 'http',
            url: this.mcpEndpointUrl(),
            headers: { Authorization: 'Bearer ' + token }
          }
        }
      }, null, 2);
    },

    async updateMcpEnabled(enabled) {
      this.mcpConfig = Object.assign({}, this.mcpConfig || {}, { enabled: enabled });
      try {
        this.mcpConfig = await App.api('PUT', '/api/mcp/config', { enabled: enabled });
        App.toast(enabled ? 'MCP 接口已启用' : 'MCP 接口已关闭', 'success');
      } catch (e) {
        App.toast('保存 MCP 状态失败：' + e.message, 'error');
        this.loadMcpConfig();
      }
    },

    async regenerateMcpToken() {
      const ok = await App.confirm('重新生成 MCP 令牌', '生成新令牌后，原来使用旧令牌的 MCP 客户端将立即无法连接，需要更新令牌。确认继续？', {
        okText: '生成新令牌', danger: true
      });
      if (!ok) return;
      try {
        this.mcpConfig = await App.api('PUT', '/api/mcp/config', { regenerateToken: true });
        this.mcpShowToken = true;
        App.toast('MCP 令牌已重新生成，旧令牌已失效', 'success');
      } catch (e) {
        App.toast('生成失败：' + e.message, 'error');
      }
    },

    async copyMcpText(text, label) {
      const ok = await App.copyText(text);
      if (ok) App.toast(label + '已复制', 'success');
      else App.toast('复制失败，请手动选中复制', 'warn');
    }
  };
}
window.settingsPage = settingsPage;
