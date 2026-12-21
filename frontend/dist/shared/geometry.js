/**
 * 几何工具（浏览器 / Node 共用）
 * 坐标系：mm，原点在标签左上角，x 向右，y 向下。
 * rotation 为顺时针角度（0/90/180/270），与 TSPL rotation 参数一致。
 * x,y,w,h 为旋转前的对象框。
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelGeometry = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  function mmToDots(mm, dpi) {
    return Math.round((Number(mm) || 0) * dpi / 25.4);
  }

  function dotsToMm(dots, dpi) {
    return dots * 25.4 / dpi;
  }

  function snapToDot(mm, dpi) {
    return Math.round(mm * dpi / 25.4) * 25.4 / dpi;
  }

  function round2(n) {
    return Math.round((Number(n) || 0) * 100) / 100;
  }

  function round3(n) {
    return Math.round((Number(n) || 0) * 1000) / 1000;
  }

  function clamp(v, lo, hi) {
    return Math.max(lo, Math.min(hi, v));
  }

  function normDeg(deg) {
    var d = Number(deg) || 0;
    d = ((d % 360) + 360) % 360;
    // 吸附到最近的 90 度
    return (Math.round(d / 90) * 90) % 360;
  }

  /** 绕 (cx,cy) 顺时针旋转点 */
  function rotatePoint(px, py, cx, cy, deg) {
    var r = (Number(deg) || 0) * Math.PI / 180;
    var cos = Math.cos(r), sin = Math.sin(r);
    var dx = px - cx, dy = py - cy;
    return { x: cx + dx * cos - dy * sin, y: cy + dx * sin + dy * cos };
  }

  /** 对象中心 */
  function center(obj) {
    return { x: obj.x + obj.w / 2, y: obj.y + obj.h / 2 };
  }

  /** 本地坐标（相对对象左上角，未旋转）→ 页面坐标 mm */
  function localToDoc(obj, lx, ly) {
    var c = center(obj);
    return rotatePoint(obj.x + lx, obj.y + ly, c.x, c.y, obj.rotation || 0);
  }

  /** 页面坐标 mm → 本地坐标（相对对象左上角，未旋转） */
  function docToLocal(obj, px, py) {
    var c = center(obj);
    var p = rotatePoint(px, py, c.x, c.y, -(obj.rotation || 0));
    return { x: p.x - obj.x, y: p.y - obj.y };
  }

  /** 对象旋转后的轴对齐包围盒（页面 mm） */
  function getAABB(obj) {
    var pts = [
      localToDoc(obj, 0, 0),
      localToDoc(obj, obj.w, 0),
      localToDoc(obj, obj.w, obj.h),
      localToDoc(obj, 0, obj.h)
    ];
    var minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
    for (var i = 0; i < pts.length; i++) {
      minX = Math.min(minX, pts[i].x);
      minY = Math.min(minY, pts[i].y);
      maxX = Math.max(maxX, pts[i].x);
      maxY = Math.max(maxY, pts[i].y);
    }
    return { x: minX, y: minY, w: maxX - minX, h: maxY - minY, x2: maxX, y2: maxY };
  }

  function unionAABB(objs) {
    if (!objs || !objs.length) return null;
    var out = { x: Infinity, y: Infinity, x2: -Infinity, y2: -Infinity };
    for (var i = 0; i < objs.length; i++) {
      var b = getAABB(objs[i]);
      out.x = Math.min(out.x, b.x);
      out.y = Math.min(out.y, b.y);
      out.x2 = Math.max(out.x2, b.x2);
      out.y2 = Math.max(out.y2, b.y2);
    }
    out.w = out.x2 - out.x;
    out.h = out.y2 - out.y;
    return out;
  }

  /** 点击命中（带容差 mm） */
  function hitTest(obj, px, py, tolerance) {
    var tol = tolerance || 0;
    var p = docToLocal(obj, px, py);
    return p.x >= -tol && p.y >= -tol && p.x <= obj.w + tol && p.y <= obj.h + tol;
  }

  /** 两个 AABB 是否相交 */
  function rectsIntersect(a, b) {
    return !(a.x2 < b.x || b.x2 < a.x || a.y2 < b.y || b.y2 < a.y);
  }

  /** 线段（对象本地）端点旋转后包围盒 */
  function lineEndpoints(obj) {
    return {
      a: localToDoc(obj, 0, 0),
      b: localToDoc(obj, obj.w, obj.h)
    };
  }

  return {
    mmToDots: mmToDots,
    dotsToMm: dotsToMm,
    snapToDot: snapToDot,
    round2: round2,
    round3: round3,
    clamp: clamp,
    normDeg: normDeg,
    rotatePoint: rotatePoint,
    center: center,
    localToDoc: localToDoc,
    docToLocal: docToLocal,
    getAABB: getAABB,
    unionAABB: unionAABB,
    hitTest: hitTest,
    rectsIntersect: rectsIntersect,
    lineEndpoints: lineEndpoints
  };
});
