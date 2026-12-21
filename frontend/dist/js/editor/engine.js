/* global LabelGeometry, LabelPlaceholders, LabelTextLayout, LabelPrintBits, LabelModel, bwipjs */
(function () {
  'use strict';

  const G = LabelGeometry;
  const TL = LabelTextLayout;
  const PB = LabelPrintBits;
  const Model = LabelModel;

  const BASE_PX_PER_MM = 96 / 25.4;
  const HANDLE_HIT_PX = 9;
  const ROT_HANDLE_DIST_PX = 28;
  const HANDLE_KEYS = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'];
  const ZOOM_STEPS = [10, 25, 50, 75, 100, 125, 150, 200, 300, 400, 500, 600, 800, 1000];
  const MAX_HISTORY = 100;

  function clone(v) { return JSON.parse(JSON.stringify(v)); }
  function round2(n) { return Math.round((Number(n) || 0) * 100) / 100; }
  function clamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }

  function normalizePage(page) {
    const p = page || {};
    const out = {
      widthMm: clamp(Number(p.widthMm) || 60, 5, 1000),
      heightMm: clamp(Number(p.heightMm) || 40, 5, 1000),
      gapMm: clamp(Number(p.gapMm) || 0, 0, 100),
      dpi: clamp(Math.round(Number(p.dpi) || 203), 100, 1200)
    };
    return out;
  }

  function normalizeDoc(doc) {
    const d = doc || {};
    return {
      page: normalizePage(d.page),
      objects: Array.isArray(d.objects) ? clone(d.objects) : []
    };
  }

  function friendlyBwipError(err) {
    let msg = err && err.message ? err.message : String(err);
    msg = msg.replace(/^bwipp\.[^:]+:\s*/i, '').replace(/^bwip-js:\s*/i, '');
    return msg || '条码内容无效';
  }

  class LabelEngine {
    constructor(options) {
      this.canvas = options.canvas;
      this.container = options.container;
      this.ctx = this.canvas.getContext('2d');
      this.onChange = options.onChange || function () {};
      this.onCursor = options.onCursor || function () {};
      this.getPreviewContext = options.getPreviewContext || function () { return {}; };

      this.doc = normalizeDoc(options.doc);
      this.selection = [];
      this.undoStack = [];
      this.redoStack = [];
      this.lastCoalesce = { key: null, time: 0 };
      this.clipboard = [];

      this.snapEnabled = true;
      this.gridEnabled = true;
      this.viewScale = BASE_PX_PER_MM;
      this.panX = 0;
      this.panY = 0;
      this.viewW = 1;
      this.viewH = 1;
      this.dpr = window.devicePixelRatio || 1;
      this.initializedView = false;
      this.interaction = null;
      this.hoverId = null;
      this.spaceDown = false;
      this.guides = [];
      this.editingObjectId = null;

      this.imageCache = new Map();
      this.processedImageCache = new Map();
      this.barcodeCache = new Map();

      this._renderQueued = false;
      this._onPointerDown = this.handlePointerDown.bind(this);
      this._onPointerMove = this.handlePointerMove.bind(this);
      this._onPointerUp = this.handlePointerUp.bind(this);
      this._onPointerLeave = this.handlePointerLeave.bind(this);
      this._onWheel = this.handleWheel.bind(this);
      this._onKeyDown = (e) => { if (e.code === 'Space' && !this.isEditingTarget(e.target)) { this.spaceDown = true; this.updateCursor(); } };
      this._onKeyUp = (e) => { if (e.code === 'Space') { this.spaceDown = false; this.updateCursor(); } };

      this.canvas.addEventListener('pointerdown', this._onPointerDown);
      this.canvas.addEventListener('pointermove', this._onPointerMove);
      this.canvas.addEventListener('pointerup', this._onPointerUp);
      this.canvas.addEventListener('pointercancel', this._onPointerUp);
      this.canvas.addEventListener('pointerleave', this._onPointerLeave);
      this.canvas.addEventListener('wheel', this._onWheel, { passive: false });
      window.addEventListener('keydown', this._onKeyDown);
      window.addEventListener('keyup', this._onKeyUp);

      this.resizeObserver = new ResizeObserver(() => this.resize());
      this.resizeObserver.observe(this.container);
      this.resize();
    }

    destroy() {
      this.resizeObserver.disconnect();
      window.removeEventListener('keydown', this._onKeyDown);
      window.removeEventListener('keyup', this._onKeyUp);
    }

    isEditingTarget(t) {
      if (!t) return false;
      const tag = t.tagName;
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || t.isContentEditable;
    }

    // ================= 视图 =================
    resize() {
      const w = Math.max(1, this.container.clientWidth);
      const h = Math.max(1, this.container.clientHeight);
      this.dpr = window.devicePixelRatio || 1;
      this.viewW = w;
      this.viewH = h;
      const bw = Math.round(w * this.dpr);
      const bh = Math.round(h * this.dpr);
      if (this.canvas.width !== bw || this.canvas.height !== bh) {
        this.canvas.width = bw;
        this.canvas.height = bh;
      }
      if (!this.initializedView) {
        this.initializedView = true;
        this.fitToView(true);
      } else {
        this.scheduleRender();
      }
    }

    fitToView(silent) {
      const page = this.doc.page;
      const margin = 56;
      const sx = (this.viewW - margin) / page.widthMm;
      const sy = (this.viewH - margin) / page.heightMm;
      this.viewScale = Math.max(0.3, Math.min(sx, sy));
      this.panX = (this.viewW - page.widthMm * this.viewScale) / 2;
      this.panY = (this.viewH - page.heightMm * this.viewScale) / 2;
      if (!silent) {
        this.emitState('view');
        this.scheduleRender();
      }
    }

    getZoomPercent() {
      return Math.round(this.viewScale / BASE_PX_PER_MM * 100);
    }

    setZoomScale(newScale, anchorView) {
      const anchor = anchorView || { x: this.viewW / 2, y: this.viewH / 2 };
      const docPt = this.viewToDoc(anchor.x, anchor.y);
      this.viewScale = clamp(newScale, 0.3, 60);
      this.panX = anchor.x - docPt.x * this.viewScale;
      this.panY = anchor.y - docPt.y * this.viewScale;
      this.emitState('view');
      this.scheduleRender();
    }

    setZoomPercent(pct, anchorView) {
      this.setZoomScale((Number(pct) || 100) / 100 * BASE_PX_PER_MM, anchorView);
    }

    zoomIn() {
      const cur = this.getZoomPercent();
      const next = ZOOM_STEPS.find((z) => z > cur + 1) || 1000;
      this.setZoomPercent(next);
    }

    zoomOut() {
      const cur = this.getZoomPercent();
      let next = ZOOM_STEPS[0];
      for (let i = ZOOM_STEPS.length - 1; i >= 0; i--) {
        if (ZOOM_STEPS[i] < cur - 1) { next = ZOOM_STEPS[i]; break; }
      }
      this.setZoomPercent(next);
    }

    docToView(x, y) {
      return { x: this.panX + x * this.viewScale, y: this.panY + y * this.viewScale };
    }

    viewToDoc(x, y) {
      return { x: (x - this.panX) / this.viewScale, y: (y - this.panY) / this.viewScale };
    }

    /** 画布视口坐标 → 命中的对象（无则返回 null） */
    getObjectAtView(viewPt) {
      const docPt = this.viewToDoc(viewPt.x, viewPt.y);
      return this.hitObject(docPt.x, docPt.y);
    }

    /** 保持当前缩放比例，把页面重新居中到可视区域 */
    recenterView() {
      const page = this.doc.page;
      this.panX = (this.viewW - page.widthMm * this.viewScale) / 2;
      this.panY = (this.viewH - page.heightMm * this.viewScale) / 2;
      this.scheduleRender();
    }

    /** 设置正在被内联编辑的对象（画布渲染时跳过它，避免与输入框重叠显示） */
    setEditingObject(id) {
      this.editingObjectId = id || null;
      this.scheduleRender();
    }

    eventPos(e) {
      const r = this.canvas.getBoundingClientRect();
      return { x: e.clientX - r.left, y: e.clientY - r.top };
    }

    setSnap(v) {
      this.snapEnabled = !!v;
      this.emitState('view');
    }

    setGrid(v) {
      this.gridEnabled = !!v;
      this.emitState('view');
      this.scheduleRender();
    }

    // ================= 状态 / 事件 =================
    emitState(reason) {
      this.onChange(this.getState(), reason);
    }

    emitSelection() {
      this.emitState('selection');
    }

    getState() {
      const selectedIds = new Set(this.selection);
      const layers = this.doc.objects.slice().reverse().map((o) => ({
        id: o.id,
        type: o.type,
        icon: this.layerIcon(o),
        label: this.layerLabel(o),
        selected: selectedIds.has(o.id)
      }));
      return {
        selection: this.selectedObjects().map(clone),
        layers: layers,
        objectsCount: this.doc.objects.length,
        page: clone(this.doc.page),
        canUndo: this.undoStack.length > 0,
        canRedo: this.redoStack.length > 0,
        zoomPercent: this.getZoomPercent(),
        snapEnabled: this.snapEnabled,
        gridEnabled: this.gridEnabled
      };
    }

    layerIcon(o) {
      return ({ text: 'T', barcode: '‖', qr: '▣', rect: '▭', line: '╱', image: '▨' })[o.type] || '?';
    }

    layerLabel(o) {
      const typeLabel = Model.TYPE_LABELS[o.type] || o.type;
      if (o.type === 'text' || o.type === 'barcode' || o.type === 'qr') {
        const txt = String(o.content == null ? '' : o.content).replace(/\s+/g, ' ').trim();
        return typeLabel + '：' + (txt ? (txt.length > 14 ? txt.slice(0, 14) + '…' : txt) : '（空）');
      }
      if (o.type === 'image') {
        const name = String(o.src || '').split('/').pop();
        return typeLabel + (name ? '：' + name : '（未设置）');
      }
      return typeLabel + ' ' + round2(o.w) + '×' + round2(o.h) + 'mm';
    }

    getDoc() { return clone(this.doc); }

    replaceDoc(doc) {
      this.doc = normalizeDoc(doc);
      this.selection = [];
      this.undoStack = [];
      this.redoStack = [];
      this.interaction = null;
      this.lastCoalesce = { key: null, time: 0 };
      this.fitToView(true);
      this.emitState('reset');
      this.scheduleRender();
    }

    getObject(id) {
      return this.doc.objects.find((o) => o.id === id) || null;
    }

    selectedObjects() {
      const set = new Set(this.selection);
      return this.doc.objects.filter((o) => set.has(o.id));
    }

    snapshot() { return JSON.stringify(this.doc); }

    restoreSnapshot(str) {
      this.doc = JSON.parse(str);
      const ids = new Set(this.doc.objects.map((o) => o.id));
      this.selection = this.selection.filter((id) => ids.has(id));
    }

    pushUndo(snapshotStr) {
      this.undoStack.push(snapshotStr);
      if (this.undoStack.length > MAX_HISTORY) this.undoStack.shift();
      this.redoStack = [];
    }

    cancelCoalesce() {
      this.lastCoalesce = { key: null, time: 0 };
    }

    commit(mutator, opts) {
      opts = opts || {};
      const now = Date.now();
      const coalesce = opts.coalesceKey &&
        this.lastCoalesce.key === opts.coalesceKey &&
        now - this.lastCoalesce.time < 1000;
      if (!coalesce) {
        this.pushUndo(this.snapshot());
      }
      mutator();
      if (opts.coalesceKey) this.lastCoalesce = { key: opts.coalesceKey, time: now };
      else this.cancelCoalesce();
      this.emitState('commit');
      this.scheduleRender();
      return true;
    }

    undo() {
      if (!this.undoStack.length) return;
      this.cancelCoalesce();
      this.redoStack.push(this.snapshot());
      this.restoreSnapshot(this.undoStack.pop());
      this.emitState('history');
      this.scheduleRender();
    }

    redo() {
      if (!this.redoStack.length) return;
      this.cancelCoalesce();
      this.undoStack.push(this.snapshot());
      this.restoreSnapshot(this.redoStack.pop());
      this.emitState('history');
      this.scheduleRender();
    }

    // ================= 对象操作 =================
    addObject(type, extra) {
      const page = this.doc.page;
      let obj = Model.createObject(type, extra);
      obj.x = Math.max(1, round2((page.widthMm - obj.w) / 2));
      obj.y = Math.max(1, Math.min(page.heightMm - obj.h - 1, 4 + (this.doc.objects.length % 7) * 4));
      if (this.snapEnabled) {
        obj.x = G.snapToDot(obj.x, page.dpi);
        obj.y = G.snapToDot(obj.y, page.dpi);
      }
      this.commit(() => {
        this.doc.objects.push(obj);
        this.selection = [obj.id];
      });
      return obj;
    }

    updateSelected(patch, opts) {
      if (!this.selection.length) return;
      const coalesceKey = opts && opts.coalesceKey ? opts.coalesceKey + ':' + this.selection.join(',') : null;
      this.commit(() => {
        for (const obj of this.selectedObjects()) {
          for (const key of Object.keys(patch)) {
            let val = patch[key];
            if (typeof val === 'number' && !isFinite(val)) continue;
            obj[key] = val;
          }
        }
      }, { coalesceKey: coalesceKey });
    }

    updateObject(id, patch, opts) {
      const obj = this.getObject(id);
      if (!obj) return;
      const coalesceKey = opts && opts.coalesceKey ? opts.coalesceKey + ':' + id : null;
      this.commit(() => {
        for (const key of Object.keys(patch)) {
          const val = patch[key];
          if (typeof val === 'number' && !isFinite(val)) continue;
          obj[key] = val;
        }
      }, { coalesceKey: coalesceKey });
    }

    selectById(id, additive) {
      if (!this.getObject(id)) return;
      if (additive) {
        const i = this.selection.indexOf(id);
        if (i >= 0) this.selection.splice(i, 1);
        else this.selection.push(id);
      } else {
        this.selection = [id];
      }
      this.cancelCoalesce();
      this.emitSelection();
      this.scheduleRender();
    }

    selectAll() {
      this.selection = this.doc.objects.map((o) => o.id);
      this.emitSelection();
      this.scheduleRender();
    }

    clearSelection() {
      if (!this.selection.length) return;
      this.selection = [];
      this.cancelCoalesce();
      this.emitSelection();
      this.scheduleRender();
    }

    deleteSelected() {
      if (!this.selection.length) return;
      const set = new Set(this.selection);
      this.commit(() => {
        this.doc.objects = this.doc.objects.filter((o) => !set.has(o.id));
        this.selection = [];
      });
    }

    copySelection() {
      if (!this.selection.length) return 0;
      this.clipboard = this.selectedObjects().map(clone);
      return this.clipboard.length;
    }

    cutSelection() {
      const n = this.copySelection();
      if (n) this.deleteSelected();
      return n;
    }

    pasteClipboard() {
      if (!this.clipboard.length) return;
      const offset = 2;
      const pasted = this.clipboard.map((src) => {
        const o = clone(src);
        o.id = Model.newId();
        o.x = o.x + offset;
        o.y = o.y + offset;
        return o;
      });
      this.commit(() => {
        this.doc.objects.push(...pasted);
        this.selection = pasted.map((o) => o.id);
      });
    }

    duplicateSelected() {
      if (!this.selection.length) return;
      const offset = 2;
      const copies = this.selectedObjects().map((src) => {
        const o = clone(src);
        o.id = Model.newId();
        o.x = o.x + offset;
        o.y = o.y + offset;
        return o;
      });
      this.commit(() => {
        this.doc.objects.push(...copies);
        this.selection = copies.map((o) => o.id);
      });
    }

    nudge(dx, dy, big) {
      if (!this.selection.length) return;
      const page = this.doc.page;
      const unit = this.snapEnabled ? (25.4 / page.dpi) : 0.5;
      const mult = big ? 10 : 1;
      const ddx = dx * unit * mult;
      const ddy = dy * unit * mult;
      this.commit(() => {
        for (const obj of this.selectedObjects()) {
          obj.x = obj.x + ddx;
          obj.y = obj.y + ddy;
        }
      }, { coalesceKey: 'nudge' });
    }

    rotateSelected(delta) {
      if (!this.selection.length) return;
      this.commit(() => {
        for (const obj of this.selectedObjects()) {
          obj.rotation = G.normDeg((obj.rotation || 0) + delta);
        }
      });
    }

    moveLayer(id, dir) {
      const i = this.doc.objects.findIndex((o) => o.id === id);
      if (i < 0) return;
      const j = dir === 'up' ? i + 1 : i - 1;
      if (j < 0 || j >= this.doc.objects.length) return;
      this.commit(() => {
        const arr = this.doc.objects;
        const tmp = arr[i]; arr[i] = arr[j]; arr[j] = tmp;
      });
    }

    zOrder(cmd) {
      if (!this.selection.length) return;
      const sel = new Set(this.selection);
      this.commit(() => {
        const arr = this.doc.objects;
        const selected = arr.filter((o) => sel.has(o.id));
        const others = arr.filter((o) => !sel.has(o.id));
        if (cmd === 'front') {
          this.doc.objects = others.concat(selected);
        } else if (cmd === 'back') {
          this.doc.objects = selected.concat(others);
        } else if (cmd === 'up') {
          const next = arr.slice();
          for (let i = next.length - 2; i >= 0; i--) {
            if (sel.has(next[i].id) && !sel.has(next[i + 1].id)) {
              const t = next[i]; next[i] = next[i + 1]; next[i + 1] = t;
            }
          }
          this.doc.objects = next;
        } else if (cmd === 'down') {
          const next = arr.slice();
          for (let i = 1; i < next.length; i++) {
            if (sel.has(next[i].id) && !sel.has(next[i - 1].id)) {
              const t = next[i]; next[i] = next[i - 1]; next[i - 1] = t;
            }
          }
          this.doc.objects = next;
        }
      });
    }

    alignSelection(mode) {
      const objs = this.selectedObjects();
      if (objs.length < 2) return;
      const bounds = objs.map((o) => ({ o: o, b: G.getAABB(o) }));
      const union = G.unionAABB(objs);
      const deltas = bounds.map(({ o, b }) => {
        let dx = 0, dy = 0;
        switch (mode) {
          case 'left': dx = union.x - b.x; break;
          case 'hcenter': dx = (union.x + union.w / 2) - (b.x + b.w / 2); break;
          case 'right': dx = union.x2 - b.x2; break;
          case 'top': dy = union.y - b.y; break;
          case 'vcenter': dy = (union.y + union.h / 2) - (b.y + b.h / 2); break;
          case 'bottom': dy = union.y2 - b.y2; break;
          default: break;
        }
        return { o: o, dx: dx, dy: dy };
      });
      this.commit(() => {
        for (const d of deltas) { d.o.x += d.dx; d.o.y += d.dy; }
      });
    }

    distributeSelection(axis) {
      const objs = this.selectedObjects();
      if (objs.length < 3) return;
      const items = objs.map((o) => {
        const b = G.getAABB(o);
        return { o: o, center: axis === 'h' ? b.x + b.w / 2 : b.y + b.h / 2 };
      }).sort((a, b) => a.center - b.center);
      const first = items[0].center;
      const last = items[items.length - 1].center;
      const step = (last - first) / (items.length - 1);
      const deltas = items.map((it, i) => {
        const target = first + step * i;
        return { o: it.o, delta: target - it.center };
      });
      this.commit(() => {
        for (const d of deltas) {
          if (axis === 'h') d.o.x += d.delta; else d.o.y += d.delta;
        }
      });
    }

    centerSelectionToPage(axis) {
      const objs = this.selectedObjects();
      if (!objs.length) return;
      const union = G.unionAABB(objs);
      const page = this.doc.page;
      let dx = 0, dy = 0;
      if (axis === 'h') dx = page.widthMm / 2 - (union.x + union.w / 2);
      else dy = page.heightMm / 2 - (union.y + union.h / 2);
      this.commit(() => {
        for (const o of objs) { o.x += dx; o.y += dy; }
      });
    }

    setPage(patch) {
      const next = normalizePage(Object.assign({}, this.doc.page, patch));
      const cur = this.doc.page;
      if (next.widthMm === cur.widthMm && next.heightMm === cur.heightMm &&
          next.gapMm === cur.gapMm && next.dpi === cur.dpi) return;
      this.commit(() => { this.doc.page = next; });
      this.fitToView(true);
      this.emitState('commit');
      this.scheduleRender();
    }

    // ================= 渲染 =================
    scheduleRender() {
      if (this._renderQueued) return;
      this._renderQueued = true;
      requestAnimationFrame(() => {
        this._renderQueued = false;
        this.render();
      });
    }

    render() {
      const ctx = this.ctx;
      const dpr = this.dpr;
      const W = this.viewW, H = this.viewH;
      const page = this.doc.page;
      const scale = this.viewScale;
      const pagePx = { x: this.panX, y: this.panY, w: page.widthMm * scale, h: page.heightMm * scale };

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, W, H);
      ctx.fillStyle = '#e8edf4';
      ctx.fillRect(0, 0, W, H);

      // 页面阴影
      ctx.save();
      ctx.shadowColor = 'rgba(15, 23, 42, 0.18)';
      ctx.shadowBlur = 24;
      ctx.shadowOffsetY = 6;
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(pagePx.x, pagePx.y, pagePx.w, pagePx.h);
      ctx.restore();

      // 页面内容
      ctx.save();
      ctx.beginPath();
      ctx.rect(pagePx.x, pagePx.y, pagePx.w, pagePx.h);
      ctx.clip();

      if (this.gridEnabled) this.drawGrid(ctx, pagePx, scale);

      const previewCtx = this.getPreviewContext() || {};
      for (const obj of this.doc.objects) {
        if (this.editingObjectId && obj.id === this.editingObjectId) continue;
        this.drawObject(ctx, obj, scale, previewCtx);
      }
      ctx.restore();

      // 页面边框
      ctx.strokeStyle = '#c3cedc';
      ctx.lineWidth = 1;
      ctx.strokeRect(Math.round(pagePx.x) + 0.5, Math.round(pagePx.y) + 0.5, Math.round(pagePx.w), Math.round(pagePx.h));

      // 智能对齐参考线（拖动时显示）
      if (this.guides && this.guides.length) {
        ctx.save();
        ctx.strokeStyle = '#e11d48';
        ctx.lineWidth = 1;
        ctx.setLineDash([5, 4]);
        for (const g of this.guides) {
          if (g.axis === 'x') {
            const vx = Math.round(this.panX + g.value * scale) + 0.5;
            ctx.beginPath();
            ctx.moveTo(vx, pagePx.y);
            ctx.lineTo(vx, pagePx.y + pagePx.h);
            ctx.stroke();
          } else {
            const vy = Math.round(this.panY + g.value * scale) + 0.5;
            ctx.beginPath();
            ctx.moveTo(pagePx.x, vy);
            ctx.lineTo(pagePx.x + pagePx.w, vy);
            ctx.stroke();
          }
        }
        ctx.restore();
      }

      // 悬停高亮
      if (this.hoverId && this.hoverId !== this.editingObjectId && !this.interaction && !this.selection.includes(this.hoverId)) {
        const hov = this.getObject(this.hoverId);
        if (hov) this.drawObjectOutline(ctx, hov, scale, 'rgba(37, 99, 235, 0.55)', 1.5);
      }

      // 选中对象轮廓
      const selected = this.selectedObjects().filter((o) => !(this.editingObjectId && o.id === this.editingObjectId));
      for (const obj of selected) {
        this.drawObjectOutline(ctx, obj, scale, '#2563eb', 1.5);
      }

      // 多选框选
      if (this.interaction && this.interaction.type === 'marquee') {
        const a = this.docToView(this.interaction.startDoc.x, this.interaction.startDoc.y);
        const b = this.docToView(this.interaction.currentDoc.x, this.interaction.currentDoc.y);
        const x = Math.min(a.x, b.x), y = Math.min(a.y, b.y), w = Math.abs(b.x - a.x), h = Math.abs(b.y - a.y);
        ctx.save();
        ctx.fillStyle = 'rgba(37, 99, 235, 0.08)';
        ctx.strokeStyle = '#2563eb';
        ctx.lineWidth = 1;
        ctx.setLineDash([4, 3]);
        ctx.fillRect(x, y, w, h);
        ctx.strokeRect(x + 0.5, y + 0.5, w, h);
        ctx.restore();
      }

      // 单选手柄
      if (selected.length === 1 && !this.interaction || (this.interaction && (this.interaction.type === 'resize' || this.interaction.type === 'rotate') && selected.length === 1)) {
        if (selected.length === 1) this.drawSelectionHandles(ctx, selected[0], scale);
      }
    }

    drawGrid(ctx, pagePx, scale) {
      const page = this.doc.page;
      const w = page.widthMm, h = page.heightMm;
      ctx.save();
      ctx.beginPath();
      ctx.rect(pagePx.x, pagePx.y, pagePx.w, pagePx.h);
      ctx.clip();
      const step = 5;
      // 点线网格：用圆头极短线段模拟均匀圆点，替代连续实线，减少对标签内容的干扰
      ctx.lineWidth = 1.2;
      ctx.lineCap = 'round';
      ctx.setLineDash([0.1, 4.5]);
      for (let x = step; x < w - 0.001; x += step) {
        const vx = Math.round(this.panX + x * scale) + 0.5;
        const major = Math.round(x) % 10 === 0;
        ctx.strokeStyle = major ? 'rgba(100, 116, 139, 0.62)' : 'rgba(148, 163, 184, 0.55)';
        ctx.beginPath(); ctx.moveTo(vx, pagePx.y); ctx.lineTo(vx, pagePx.y + pagePx.h); ctx.stroke();
      }
      for (let y = step; y < h - 0.001; y += step) {
        const vy = Math.round(this.panY + y * scale) + 0.5;
        const major = Math.round(y) % 10 === 0;
        ctx.strokeStyle = major ? 'rgba(100, 116, 139, 0.62)' : 'rgba(148, 163, 184, 0.55)';
        ctx.beginPath(); ctx.moveTo(pagePx.x, vy); ctx.lineTo(pagePx.x + pagePx.w, vy); ctx.stroke();
      }
      // 页面中心参考线（蓝色点线）
      ctx.strokeStyle = 'rgba(37, 99, 235, 0.32)';
      ctx.setLineDash([0.1, 4]);
      const cx = Math.round(this.panX + w / 2 * scale) + 0.5;
      const cy = Math.round(this.panY + h / 2 * scale) + 0.5;
      ctx.beginPath(); ctx.moveTo(cx, pagePx.y); ctx.lineTo(cx, pagePx.y + pagePx.h); ctx.stroke();
      ctx.beginPath(); ctx.moveTo(pagePx.x, cy); ctx.lineTo(pagePx.x + pagePx.w, cy); ctx.stroke();
      ctx.restore();
    }

    withObjectTransform(ctx, obj, scale, fn) {
      const center = G.center(obj);
      const vc = this.docToView(center.x, center.y);
      ctx.save();
      ctx.translate(vc.x, vc.y);
      ctx.rotate((Number(obj.rotation) || 0) * Math.PI / 180);
      const wPx = Math.max(0, obj.w * scale);
      const hPx = Math.max(0, obj.h * scale);
      ctx.translate(-wPx / 2, -hPx / 2);
      fn(wPx, hPx);
      ctx.restore();
    }

    drawObject(ctx, obj, scale, previewCtx) {
      switch (obj.type) {
        case 'text': this.drawText(ctx, obj, scale, previewCtx); break;
        case 'barcode':
        case 'qr': this.drawBarcode(ctx, obj, scale, previewCtx); break;
        case 'rect': this.drawRect(ctx, obj, scale); break;
        case 'line': this.drawLine(ctx, obj, scale); break;
        case 'image': this.drawImage(ctx, obj, scale); break;
        default: break;
      }
    }

    resolveContent(obj, previewCtx) {
      const raw = obj.content == null ? '' : String(obj.content);
      return LabelPlaceholders.resolve(raw, {
        data: previewCtx.data || null,
        seqIndex: previewCtx.seqIndex || 0,
        now: previewCtx.now || new Date(),
        sequenceStart: previewCtx.sequenceStart,
        keepUnresolved: true
      });
    }

    drawText(ctx, obj, scale, previewCtx) {
      const text = this.resolveContent(obj, previewCtx);
      this.withObjectTransform(ctx, obj, scale, (wPx, hPx) => {
        if (wPx < 0.5 || hPx < 0.5) return;
        ctx.save();
        ctx.beginPath();
        ctx.rect(0, 0, wPx, hPx);
        ctx.clip();
        const fontPx = Math.max(1, (Number(obj.fontSize) || 3) * scale);
        ctx.font = (obj.fontWeight === 'bold' ? '700 ' : '400 ') + fontPx + 'px "LabelSans"';
        ctx.textBaseline = 'alphabetic';
        ctx.fillStyle = '#000';
        const layout = TL.layout({
          text: text,
          boxW: wPx,
          boxH: hPx,
          fontSize: fontPx,
          lineHeight: obj.lineHeight,
          align: obj.align,
          valign: obj.valign,
          wrap: obj.wrap !== false
        }, (s) => ctx.measureText(s).width);
        for (const line of layout.lines) {
          if (!line.text) continue;
          ctx.fillText(line.text, line.x, line.baseline);
        }
        ctx.restore();
      });
    }

    getBarcodeEntry(obj, text) {
      const dpi = this.doc.page.dpi;
      const key = JSON.stringify([obj.type, obj.symbology, obj.ecc, obj.humanReadable, obj.w, obj.h, dpi, text]);
      if (this.barcodeCache.has(key)) return this.barcodeCache.get(key);
      let entry;
      const wPx = Math.max(1, Math.round(obj.w * dpi / 25.4));
      const hPx = Math.max(1, Math.round(obj.h * dpi / 25.4));
      try {
        const c = document.createElement('canvas');
        c.width = wPx; c.height = hPx;
        const cctx = c.getContext('2d');
        const tmp = document.createElement('canvas');
        const opts = {};
        if (obj.type === 'qr') {
          opts.bcid = 'qrcode';
          opts.text = text;
          opts.scale = 3;
          opts.eclevel = obj.ecc || 'M';
        } else {
          const sym = Model.findSymbology(obj.symbology);
          opts.bcid = sym.bwip;
          opts.text = text;
          opts.scale = 3;
          opts.height = 10;
          opts.includetext = !!obj.humanReadable;
          opts.textxalign = 'center';
        }
        opts.paddingwidth = 0;
        opts.paddingheight = 0;
        bwipjs.toCanvas(tmp, opts);
        cctx.imageSmoothingEnabled = true;
        cctx.imageSmoothingQuality = 'high';
        if (obj.type === 'qr') {
          const side = Math.min(wPx, hPx);
          cctx.drawImage(tmp, (wPx - side) / 2, (hPx - side) / 2, side, side);
        } else {
          cctx.drawImage(tmp, 0, 0, wPx, hPx);
        }
        entry = { canvas: c, error: null };
      } catch (err) {
        entry = { canvas: null, error: friendlyBwipError(err) };
      }
      this.barcodeCache.set(key, entry);
      if (this.barcodeCache.size > 240) {
        const firstKey = this.barcodeCache.keys().next().value;
        this.barcodeCache.delete(firstKey);
      }
      return entry;
    }

    drawBarcode(ctx, obj, scale, previewCtx) {
      const text = this.resolveContent(obj, previewCtx);
      this.withObjectTransform(ctx, obj, scale, (wPx, hPx) => {
        if (wPx < 0.5 || hPx < 0.5) return;
        if (!text) {
          this.drawGhostBox(ctx, wPx, hPx, '条码内容为空');
          return;
        }
        const entry = this.getBarcodeEntry(obj, text);
        if (entry.error) {
          this.drawGhostBox(ctx, wPx, hPx, '条码数据无效：' + entry.error);
          return;
        }
        ctx.save();
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(entry.canvas, 0, 0, wPx, hPx);
        ctx.restore();
      });
    }

    drawGhostBox(ctx, wPx, hPx, message) {
      ctx.save();
      ctx.fillStyle = 'rgba(254, 226, 226, 0.72)';
      ctx.strokeStyle = '#dc2626';
      ctx.lineWidth = 1;
      ctx.setLineDash([4, 3]);
      ctx.fillRect(0, 0, wPx, hPx);
      ctx.strokeRect(0.5, 0.5, Math.max(0, wPx - 1), Math.max(0, hPx - 1));
      ctx.setLineDash([]);
      ctx.fillStyle = '#991b1b';
      const fs = clamp(Math.min(wPx / 12, hPx / 3.2), 8, 12);
      ctx.font = '400 ' + fs + 'px ' + getComputedStyle(document.body).fontFamily;
      ctx.textBaseline = 'middle';
      ctx.textAlign = 'center';
      const maxChars = Math.max(4, Math.floor(wPx / (fs * 0.95)));
      const txt = message.length > maxChars ? message.slice(0, maxChars - 1) + '…' : message;
      ctx.fillText(txt, wPx / 2, hPx / 2);
      ctx.restore();
    }

    drawRect(ctx, obj, scale) {
      this.withObjectTransform(ctx, obj, scale, (wPx, hPx) => {
        if (wPx <= 0 || hPx <= 0) return;
        ctx.save();
        ctx.fillStyle = '#000';
        ctx.strokeStyle = '#000';
        if (obj.fill) {
          ctx.fillRect(0, 0, wPx, hPx);
        } else {
          const lw = Math.max(1, (Number(obj.strokeWidth) || 0.3) * scale);
          ctx.lineWidth = lw;
          ctx.strokeRect(lw / 2, lw / 2, Math.max(0, wPx - lw), Math.max(0, hPx - lw));
        }
        ctx.restore();
      });
    }

    drawLine(ctx, obj, scale) {
      this.withObjectTransform(ctx, obj, scale, (wPx, hPx) => {
        const lw = Math.max(1, (Number(obj.strokeWidth) || 0.3) * scale);
        ctx.save();
        ctx.strokeStyle = '#000';
        ctx.lineWidth = lw;
        const dash = window.LabelLineStyle ? window.LabelLineStyle.getLineDash(obj) : null;
        if (dash) {
          ctx.lineCap = dash.cap === 'round' ? 'round' : 'butt';
          ctx.setLineDash(dash.dashes.map((d) => Math.max(0.01, d * scale)));
        } else {
          ctx.lineCap = 'butt';
        }
        ctx.beginPath();
        ctx.moveTo(0, 0);
        ctx.lineTo(wPx, hPx);
        ctx.stroke();
        ctx.restore();
      });
    }

    getImageEntry(src) {
      if (!src) return { loaded: false, error: null, img: null };
      if (this.imageCache.has(src)) return this.imageCache.get(src);
      const entry = { loaded: false, error: null, img: new Image() };
      entry.img.onload = () => {
        entry.loaded = true;
        entry.error = null;
        // 清理该图片的处理缓存
        for (const key of Array.from(this.processedImageCache.keys())) {
          if (key.startsWith(JSON.stringify(src) + '|')) this.processedImageCache.delete(key);
        }
        this.scheduleRender();
      };
      entry.img.onerror = () => {
        entry.error = '图片加载失败';
        this.scheduleRender();
      };
      entry.img.src = src;
      this.imageCache.set(src, entry);
      return entry;
    }

    getProcessedImage(obj) {
      const entry = this.getImageEntry(obj.src);
      if (!entry.img) return { error: '未设置图片' };
      if (entry.error) return { error: entry.error };
      if (!entry.loaded) return { pending: true };
      const dpi = this.doc.page.dpi;
      const key = JSON.stringify(obj.src) + '|' + JSON.stringify([obj.w, obj.h, dpi, obj.fit, obj.threshold, obj.dither, obj.invert]);
      if (this.processedImageCache.has(key)) return { canvas: this.processedImageCache.get(key) };

      let w = Math.max(1, Math.round(obj.w * dpi / 25.4));
      let h = Math.max(1, Math.round(obj.h * dpi / 25.4));
      const maxDim = 1400;
      if (Math.max(w, h) > maxDim) {
        const k = maxDim / Math.max(w, h);
        w = Math.max(1, Math.round(w * k));
        h = Math.max(1, Math.round(h * k));
      }
      const c = document.createElement('canvas');
      c.width = w; c.height = h;
      const cctx = c.getContext('2d', { willReadFrequently: true });
      cctx.imageSmoothingEnabled = true;
      cctx.imageSmoothingQuality = 'high';
      const img = entry.img;
      const r = PB.fitRect(img.naturalWidth || img.width, img.naturalHeight || img.height, w, h, obj.fit || 'contain');
      if (r.sw > 0 && r.sh > 0 && r.dw > 0 && r.dh > 0) {
        cctx.drawImage(img, r.sx, r.sy, r.sw, r.sh, r.dx, r.dy, r.dw, r.dh);
      }
      const data = cctx.getImageData(0, 0, w, h).data;
      const gray = PB.rgbaToGray(data, w, h);
      const packed = PB.grayToBits(gray, w, h, {
        threshold: obj.threshold == null ? 128 : Number(obj.threshold),
        dither: obj.dither !== false,
        invert: !!obj.invert
      });
      const rgba = PB.bitsToOpaqueRgba(packed.bits, w, h, packed.rowBytes);
      const out = document.createElement('canvas');
      out.width = w; out.height = h;
      out.getContext('2d').putImageData(new ImageData(rgba, w, h), 0, 0);
      this.processedImageCache.set(key, out);
      while (this.processedImageCache.size > 60) {
        const firstKey = this.processedImageCache.keys().next().value;
        this.processedImageCache.delete(firstKey);
      }
      return { canvas: out };
    }

    drawImage(ctx, obj, scale) {
      this.withObjectTransform(ctx, obj, scale, (wPx, hPx) => {
        if (wPx < 0.5 || hPx < 0.5) return;
        if (!obj.src) {
          this.drawGhostBox(ctx, wPx, hPx, '未设置图片');
          return;
        }
        const res = this.getProcessedImage(obj);
        if (res.error) { this.drawGhostBox(ctx, wPx, hPx, res.error); return; }
        if (res.pending) {
          ctx.save();
          ctx.fillStyle = 'rgba(226, 232, 240, 0.75)';
          ctx.fillRect(0, 0, wPx, hPx);
          ctx.restore();
          return;
        }
        ctx.save();
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(res.canvas, 0, 0, wPx, hPx);
        ctx.restore();
      });
    }

    objectLocalToView(obj, lx, ly, scale) {
      const p = G.localToDoc(obj, lx, ly);
      return this.docToView(p.x, p.y);
    }

    drawObjectOutline(ctx, obj, scale, color, lineWidth) {
      ctx.save();
      ctx.strokeStyle = color;
      ctx.lineWidth = lineWidth;
      ctx.beginPath();
      const pts = [
        this.objectLocalToView(obj, 0, 0, scale),
        this.objectLocalToView(obj, obj.w, 0, scale),
        this.objectLocalToView(obj, obj.w, obj.h, scale),
        this.objectLocalToView(obj, 0, obj.h, scale)
      ];
      ctx.moveTo(pts[0].x, pts[0].y);
      for (let i = 1; i < 4; i++) ctx.lineTo(pts[i].x, pts[i].y);
      ctx.closePath();
      ctx.stroke();
      ctx.restore();
    }

    getHandlePositions(obj, scale) {
      const s = scale || this.viewScale;
      const out = [];
      const defs = {
        nw: [0, 0], n: [obj.w / 2, 0], ne: [obj.w, 0], e: [obj.w, obj.h / 2],
        se: [obj.w, obj.h], s: [obj.w / 2, obj.h], sw: [0, obj.h], w: [0, obj.h / 2]
      };
      for (const key of HANDLE_KEYS) {
        const d = defs[key];
        out.push({ key: key, ...this.objectLocalToView(obj, d[0], d[1], s) });
      }
      const top = this.objectLocalToView(obj, obj.w / 2, 0, s);
      const rot = this.objectLocalToView(obj, obj.w / 2, -ROT_HANDLE_DIST_PX / s, s);
      return { handles: out, top: top, rot: rot };
    }

    drawSelectionHandles(ctx, obj, scale) {
      const hp = this.getHandlePositions(obj, scale);
      ctx.save();
      // 旋转手柄连线
      ctx.strokeStyle = '#2563eb';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(hp.top.x, hp.top.y);
      ctx.lineTo(hp.rot.x, hp.rot.y);
      ctx.stroke();
      // 旋转手柄
      ctx.beginPath();
      ctx.arc(hp.rot.x, hp.rot.y, 5.5, 0, Math.PI * 2);
      ctx.fillStyle = '#ffffff';
      ctx.fill();
      ctx.strokeStyle = '#2563eb';
      ctx.lineWidth = 1.5;
      ctx.stroke();
      ctx.beginPath();
      ctx.arc(hp.rot.x, hp.rot.y, 2, 0, Math.PI * 2);
      ctx.fillStyle = '#2563eb';
      ctx.fill();
      // 缩放手柄
      for (const h of hp.handles) {
        const size = 8;
        ctx.fillStyle = '#ffffff';
        ctx.strokeStyle = '#2563eb';
        ctx.lineWidth = 1.5;
        ctx.beginPath();
        ctx.rect(Math.round(h.x - size / 2) + 0.5, Math.round(h.y - size / 2) + 0.5, size, size);
        ctx.fill();
        ctx.stroke();
      }
      // 尺寸提示
      const label = round2(obj.w) + ' × ' + round2(obj.h) + ' mm';
      ctx.font = '11px ' + getComputedStyle(document.body).fontFamily;
      const tw = ctx.measureText(label).width + 12;
      const bx = this.docToView(obj.x + obj.w / 2, obj.y + obj.h).x - tw / 2;
      const by = this.objectLocalToView(obj, obj.w / 2, obj.h, scale).y + 12;
      ctx.fillStyle = 'rgba(15, 23, 42, 0.82)';
      this.roundRect(ctx, bx, by, tw, 19, 4);
      ctx.fill();
      ctx.fillStyle = '#fff';
      ctx.textBaseline = 'middle';
      ctx.textAlign = 'left';
      ctx.fillText(label, bx + 6, by + 10);
      ctx.restore();
    }

    roundRect(ctx, x, y, w, h, r) {
      ctx.beginPath();
      ctx.moveTo(x + r, y);
      ctx.arcTo(x + w, y, x + w, y + h, r);
      ctx.arcTo(x + w, y + h, x, y + h, r);
      ctx.arcTo(x, y + h, x, y, r);
      ctx.arcTo(x, y, x + w, y, r);
      ctx.closePath();
    }

    // ================= 交互 =================
    hitObject(x, y) {
      const scale = this.viewScale;
      const objects = this.doc.objects;
      for (let i = objects.length - 1; i >= 0; i--) {
        const obj = objects[i];
        let tol = 3 / scale;
        if (obj.type === 'line') tol = Math.max((Number(obj.strokeWidth) || 0.3) / 2 + 4 / scale, 5 / scale);
        if (G.hitTest(obj, x, y, tol)) return obj;
      }
      return null;
    }

    hitHandle(obj, viewPt) {
      const hp = this.getHandlePositions(obj);
      const dist = (p) => Math.hypot(p.x - viewPt.x, p.y - viewPt.y);
      if (dist(hp.rot) <= HANDLE_HIT_PX + 2) return { type: 'rotate' };
      for (const h of hp.handles) {
        if (dist(h) <= HANDLE_HIT_PX) return { type: 'resize', handle: h.key };
      }
      return null;
    }

    updateCursor(viewPt) {
      if (this.interaction) {
        if (this.interaction.type === 'pan') this.canvas.style.cursor = 'grabbing';
        else if (this.interaction.type === 'drag') this.canvas.style.cursor = 'move';
        else if (this.interaction.type === 'resize') this.canvas.style.cursor = this.resizeCursor(this.interaction.handle, this.interaction.orig.rotation);
        else if (this.interaction.type === 'rotate') this.canvas.style.cursor = 'grabbing';
        else this.canvas.style.cursor = 'default';
        return;
      }
      if (this.spaceDown) { this.canvas.style.cursor = 'grab'; return; }
      if (this.selection.length === 1) {
        const obj = this.getObject(this.selection[0]);
        if (obj) {
          const h = this.hitHandle(obj, viewPt);
          if (h) {
            this.canvas.style.cursor = h.type === 'rotate' ? 'grab' : this.resizeCursor(h.handle, obj.rotation);
            return;
          }
        }
      }
      const docPt = this.viewToDoc(viewPt.x, viewPt.y);
      const hit = this.hitObject(docPt.x, docPt.y);
      this.canvas.style.cursor = hit ? 'move' : 'default';
    }

    resizeCursor(handle, rotation) {
      const baseAngles = { e: 0, se: 45, s: 90, sw: 135, w: 180, nw: 225, n: 270, ne: 315 };
      const a = ((baseAngles[handle] || 0) + (Number(rotation) || 0)) % 180;
      if (a < 22.5 || a >= 157.5) return 'ew-resize';
      if (a < 67.5) return 'nwse-resize';
      if (a < 112.5) return 'ns-resize';
      return 'nesw-resize';
    }

    handlePointerDown(e) {
      const view = this.eventPos(e);
      const docPt = this.viewToDoc(view.x, view.y);

      if (e.button === 1 || (e.button === 0 && this.spaceDown)) {
        e.preventDefault();
        this.interaction = { type: 'pan', startView: view, panX: this.panX, panY: this.panY };
        this.capturePointer(e);
        this.updateCursor(view);
        return;
      }
      if (e.button !== 0) return;
      e.preventDefault();
      this.canvas.focus && this.canvas.focus();
      this.guides = [];

      if (this.selection.length === 1) {
        const obj = this.getObject(this.selection[0]);
        if (obj) {
          const h = this.hitHandle(obj, view);
          if (h) {
            this.cancelCoalesce();
            if (h.type === 'rotate') {
              const c = G.center(obj);
              this.interaction = {
                type: 'rotate',
                before: this.snapshot(),
                orig: clone(obj),
                center: c,
                startAngle: Math.atan2(docPt.y - c.y, docPt.x - c.x),
                changed: false
              };
            } else {
              this.interaction = {
                type: 'resize',
                handle: h.handle,
                before: this.snapshot(),
                orig: clone(obj),
                changed: false
              };
            }
            this.capturePointer(e);
            this.updateCursor(view);
            return;
          }
        }
      }

      const hit = this.hitObject(docPt.x, docPt.y);
      if (hit) {
        if (e.shiftKey) {
          this.selectById(hit.id, true);
          return;
        }
        if (!this.selection.includes(hit.id)) {
          this.selection = [hit.id];
          this.cancelCoalesce();
          this.emitSelection();
          this.scheduleRender();
        }
        this.cancelCoalesce();
        const originals = new Map();
        for (const o of this.selectedObjects()) originals.set(o.id, { x: o.x, y: o.y });
        // 智能参考线目标：页面左/中/右、上/中/下，以及其他对象的边与中心
        const startBounds = G.unionAABB(this.selectedObjects());
        const xTargets = [0, this.doc.page.widthMm / 2, this.doc.page.widthMm];
        const yTargets = [0, this.doc.page.heightMm / 2, this.doc.page.heightMm];
        const selSet = new Set(this.selection);
        for (const o of this.doc.objects) {
          if (selSet.has(o.id)) continue;
          const b = G.getAABB(o);
          xTargets.push(b.x, b.x + b.w / 2, b.x2);
          yTargets.push(b.y, b.y + b.h / 2, b.y2);
        }
        this.interaction = {
          type: 'drag',
          before: this.snapshot(),
          startDoc: docPt,
          originals: originals,
          anchorId: hit.id,
          anchorOrig: { x: hit.x, y: hit.y },
          startBounds: startBounds,
          xTargets: xTargets,
          yTargets: yTargets,
          moved: false
        };
        this.capturePointer(e);
        this.updateCursor(view);
        return;
      }

      if (!e.shiftKey && this.selection.length) {
        this.selection = [];
        this.emitSelection();
      }
      this.interaction = {
        type: 'marquee',
        startDoc: docPt,
        currentDoc: docPt,
        additive: e.shiftKey,
        base: e.shiftKey ? this.selection.slice() : []
      };
      this.capturePointer(e);
      this.scheduleRender();
    }

    capturePointer(e) {
      try { this.canvas.setPointerCapture(e.pointerId); } catch (err) { /* ignore */ }
    }

    handlePointerMove(e) {
      const view = this.eventPos(e);
      const docPt = this.viewToDoc(view.x, view.y);
      this.onCursor(round2(docPt.x) + ', ' + round2(docPt.y) + ' mm');
      const it = this.interaction;
      if (!it) {
        // hover 状态
        let hoverId = null;
        if (!this.spaceDown) {
          const hit = this.hitObject(docPt.x, docPt.y);
          if (hit) hoverId = hit.id;
        }
        if (hoverId !== this.hoverId) {
          this.hoverId = hoverId;
          this.scheduleRender();
        }
        this.updateCursor(view);
        return;
      }

      if (it.type === 'pan') {
        this.panX = it.panX + (view.x - it.startView.x);
        this.panY = it.panY + (view.y - it.startView.y);
        this.scheduleRender();
        return;
      }

      if (it.type === 'drag') {
        let dx = docPt.x - it.startDoc.x;
        let dy = docPt.y - it.startDoc.y;
        const snap = this.snapEnabled && !e.altKey;
        const guides = [];
        if (snap) {
          const dpi = this.doc.page.dpi;
          // 先按打印点吸附
          dx = G.snapToDot(it.anchorOrig.x + dx, dpi) - it.anchorOrig.x;
          dy = G.snapToDot(it.anchorOrig.y + dy, dpi) - it.anchorOrig.y;
          // 再按对象/页面的边与中心线吸附（阈值按屏幕像素计，不随缩放变化）
          const threshold = 6 / this.viewScale;
          const sb = it.startBounds;
          let bestX = null;
          const edgesX = [sb.x + dx, sb.x + sb.w / 2 + dx, sb.x + sb.w + dx];
          for (const edge of edgesX) {
            for (const t of it.xTargets) {
              const diff = t - edge;
              if (Math.abs(diff) <= threshold && (!bestX || Math.abs(diff) < Math.abs(bestX.diff))) {
                bestX = { diff: diff, target: t };
              }
            }
          }
          if (bestX) { dx += bestX.diff; guides.push({ axis: 'x', value: bestX.target }); }
          let bestY = null;
          const edgesY = [sb.y + dy, sb.y + sb.h / 2 + dy, sb.y + sb.h + dy];
          for (const edge of edgesY) {
            for (const t of it.yTargets) {
              const diff = t - edge;
              if (Math.abs(diff) <= threshold && (!bestY || Math.abs(diff) < Math.abs(bestY.diff))) {
                bestY = { diff: diff, target: t };
              }
            }
          }
          if (bestY) { dy += bestY.diff; guides.push({ axis: 'y', value: bestY.target }); }
        }
        this.guides = guides;
        if (Math.abs(dx) > 0.0005 || Math.abs(dy) > 0.0005) it.moved = true;
        for (const [id, orig] of it.originals) {
          const obj = this.getObject(id);
          if (obj) { obj.x = orig.x + dx; obj.y = orig.y + dy; }
        }
        this.scheduleRender();
        return;
      }

      if (it.type === 'resize') {
        const obj = this.getObject(it.orig.id);
        if (!obj) return;
        const orig = it.orig;
        const dpi = this.doc.page.dpi;
        let px = docPt.x, py = docPt.y;
        if (this.snapEnabled && !e.altKey) {
          px = G.snapToDot(px, dpi);
          py = G.snapToDot(py, dpi);
        }
        const loc = G.docToLocal(orig, px, py);
        let left = 0, right = orig.w, top = 0, bottom = orig.h;
        const minSize = orig.type === 'line' ? 0 : 0.5;
        const hk = it.handle;
        if (hk.indexOf('w') >= 0) left = Math.min(loc.x, right - minSize);
        if (hk.indexOf('e') >= 0) right = Math.max(loc.x, left + minSize);
        if (hk.indexOf('n') >= 0) top = Math.min(loc.y, bottom - minSize);
        if (hk.indexOf('s') >= 0) bottom = Math.max(loc.y, top + minSize);
        const newW = Math.max(minSize, right - left);
        const newH = Math.max(minSize, bottom - top);
        const offX = (left + right) / 2 - orig.w / 2;
        const offY = (top + bottom) / 2 - orig.h / 2;
        const c0 = G.center(orig);
        const nc = G.rotatePoint(c0.x + offX, c0.y + offY, c0.x, c0.y, orig.rotation);
        const nx = nc.x - newW / 2;
        const ny = nc.y - newH / 2;
        if (Math.abs(nx - obj.x) > 0.001 || Math.abs(ny - obj.y) > 0.001 ||
            Math.abs(newW - obj.w) > 0.001 || Math.abs(newH - obj.h) > 0.001) {
          it.changed = true;
        }
        obj.x = nx; obj.y = ny; obj.w = newW; obj.h = newH;
        this.scheduleRender();
        return;
      }

      if (it.type === 'rotate') {
        const obj = this.getObject(it.orig.id);
        if (!obj) return;
        const angle = Math.atan2(docPt.y - it.center.y, docPt.x - it.center.x);
        const deltaDeg = (angle - it.startAngle) * 180 / Math.PI;
        const target = G.normDeg(it.orig.rotation + deltaDeg);
        if (target !== it.orig.rotation) it.changed = true;
        obj.rotation = target;
        this.scheduleRender();
        return;
      }

      if (it.type === 'marquee') {
        it.currentDoc = docPt;
        this.scheduleRender();
        return;
      }
    }

    handlePointerUp(e) {
      const it = this.interaction;
      if (!it) return;
      this.interaction = null;
      this.guides = [];
      try { this.canvas.releasePointerCapture(e.pointerId); } catch (err) { /* ignore */ }

      if (it.type === 'drag' && it.moved) {
        this.pushUndo(it.before);
        this.cancelCoalesce();
        this.emitState('commit');
      } else if ((it.type === 'resize' || it.type === 'rotate') && it.changed) {
        this.pushUndo(it.before);
        this.cancelCoalesce();
        this.emitState('commit');
      } else if (it.type === 'marquee') {
        const a = it.startDoc, b = it.currentDoc;
        const rect = {
          x: Math.min(a.x, b.x), y: Math.min(a.y, b.y),
          x2: Math.max(a.x, b.x), y2: Math.max(a.y, b.y)
        };
        rect.w = rect.x2 - rect.x; rect.h = rect.y2 - rect.y;
        let picked = [];
        if (Math.abs(b.x - a.x) > 1.5 / this.viewScale || Math.abs(b.y - a.y) > 1.5 / this.viewScale) {
          for (const obj of this.doc.objects) {
            if (G.rectsIntersect(rect, G.getAABB(obj))) picked.push(obj.id);
          }
        }
        if (it.additive) {
          const set = new Set(it.base);
          picked.forEach((id) => set.add(id));
          this.selection = Array.from(set);
        } else {
          this.selection = picked;
        }
        this.cancelCoalesce();
        this.emitSelection();
      }
      this.updateCursor(this.eventPos(e));
      this.scheduleRender();
    }

    handlePointerLeave() {
      if (!this.interaction) {
        this.hoverId = null;
        this.scheduleRender();
      }
    }

    handleWheel(e) {
      e.preventDefault();
      const view = this.eventPos(e);
      if (e.ctrlKey || e.metaKey) {
        const factor = Math.exp(-e.deltaY * 0.0018);
        this.setZoomScale(this.viewScale * factor, view);
      } else {
        this.panX -= e.deltaX;
        this.panY -= e.deltaY;
        this.scheduleRender();
      }
    }

    cancelInteraction() {
      const it = this.interaction;
      if (!it) return false;
      this.interaction = null;
      this.guides = [];
      if (it.before) {
        this.restoreSnapshot(it.before);
        this.emitState('cancel');
      }
      this.scheduleRender();
      return true;
    }
  }

  window.LabelEngine = LabelEngine;
})();
