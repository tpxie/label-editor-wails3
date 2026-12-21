/* 通用自定义下拉选择器（Alpine 组件工厂）：替代原生 <select>，不依赖原生弹出层 */
function cselect(cfg) {
  cfg = cfg || {};
  return {
    open: false,
    menuStyle: '',
    cfg: cfg,

    options() {
      const o = typeof this.cfg.options === 'function' ? this.cfg.options() : this.cfg.options;
      return o || [];
    },
    getValue() {
      if (typeof this.cfg.get === 'function') return this.cfg.get();
      return this.cfg.value;
    },
    isDisabled() {
      try { return !!(this.cfg.disabled && this.cfg.disabled()); } catch (e) { return false; }
    },
    hasValue() {
      const v = this.getValue();
      return this.options().some((o) => String(o.value) === String(v));
    },
    displayLabel() {
      const v = this.getValue();
      const found = this.options().find((o) => String(o.value) === String(v));
      return found ? found.label : (this.cfg.placeholder || '');
    },
    isSelected(v) {
      return String(v) === String(this.getValue());
    },
    toggle() {
      if (this.isDisabled()) return;
      if (this.open) { this.open = false; return; }
      this.open = true;
      this.$nextTick(() => this.positionMenu());
    },
    openMenu() {
      if (this.isDisabled()) return;
      this.open = true;
      this.$nextTick(() => this.positionMenu());
    },
    positionMenu() {
      if (!this.open) return;
      const btn = this.$refs.btn;
      const menu = this.$refs.menu;
      if (!btn || !menu) return;
      const r = btn.getBoundingClientRect();
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      let width = Math.max(r.width, Number(this.cfg.menuMinWidth) || 0);
      width = Math.min(width, vw - 16);
      let left = r.left;
      if (left + width > vw - 8) left = Math.max(8, vw - 8 - width);
      if (left < 8) left = 8;
      const maxH = Math.min(Number(this.cfg.menuMaxHeight) || 260, vh - 16);
      const mh = Math.min(menu.scrollHeight + 2, maxH);
      let top = r.bottom + 5;
      if (top + mh > vh - 8 && r.top - 5 - mh >= 8) top = r.top - 5 - mh;
      if (top + mh > vh - 8) top = Math.max(8, vh - 8 - mh);
      this.menuStyle = 'left:' + Math.round(left) + 'px;top:' + Math.round(top) + 'px;width:' + Math.round(width) + 'px;max-height:' + Math.round(maxH) + 'px;';
    },
    choose(v) {
      this.open = false;
      if (this.isDisabled()) return;
      const old = this.getValue();
      if (String(old) === String(v) && !this.cfg.alwaysFire) return;
      if (typeof this.cfg.set === 'function') this.cfg.set(v);
      if (typeof this.cfg.onChange === 'function') this.cfg.onChange(v, old);
    },
    onScroll(e) {
      if (!this.open) return;
      const menu = this.$refs.menu;
      if (menu && e.target && (e.target === menu || menu.contains(e.target))) return;
      this.open = false;
    }
  };
}
window.cselect = cselect;
