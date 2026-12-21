/**
 * 线条样式（实线 / 虚线 / 点线 / 点划线）共用定义（浏览器 / Node）
 * 长度单位均为 mm。返回的 dashes 可直接按当前单位（画布 px、bitmap dot、PDF pt）换算使用。
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelLineStyle = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  var STYLES = [
    { value: 'solid', label: '实线' },
    { value: 'dashed', label: '虚线' },
    { value: 'dotted', label: '点线' },
    { value: 'dashdot', label: '点划线' }
  ];

  function normalizeStyle(v) {
    return (v === 'dashed' || v === 'dotted' || v === 'dashdot') ? v : 'solid';
  }

  /**
   * 计算线条虚线参数
   * @param {Object} obj 线条对象（strokeWidth / lineStyle / dashLength / gapLength）
   * @returns {null | {dashes:number[], cap:'butt'|'round'}}
   *   dashes 为 mm 单位的线段/间隔交替数组；实线返回 null
   */
  function getLineDash(obj) {
    obj = obj || {};
    var style = normalizeStyle(obj.lineStyle);
    if (style === 'solid') return null;
    var sw = Math.max(0.05, Number(obj.strokeWidth) || 0.3);
    var dash = Number(obj.dashLength);
    if (!isFinite(dash) || dash <= 0) dash = 1.5;
    var gap = Number(obj.gapLength);
    if (!isFinite(gap) || gap <= 0) gap = 1.0;
    var EPS = 0.01;

    if (style === 'dashed') {
      return { dashes: [Math.max(0.05, dash), Math.max(0.05, gap)], cap: 'butt' };
    }
    if (style === 'dotted') {
      // 极短线段 + 圆头线帽形成圆点：点直径约等于线宽，gapLength 表示圆点之间的净间距
      return { dashes: [EPS, Math.max(0.05, gap) + sw], cap: 'round' };
    }
    // 点划线：圆头长划 + 圆点；圆头线帽会使可见长度两端各多出 sw/2，因此这里预先扣除
    var visualDash = Math.max(dash, sw * 1.2);
    var dashSeg = Math.max(EPS, visualDash - sw);
    var gapSeg = Math.max(0.05, gap) + sw;
    return { dashes: [dashSeg, gapSeg, EPS, gapSeg], cap: 'round' };
  }

  return {
    STYLES: STYLES,
    normalizeStyle: normalizeStyle,
    getLineDash: getLineDash
  };
});
