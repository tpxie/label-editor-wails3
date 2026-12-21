/**
 * 单色位图处理（浏览器预览 / 服务端 TSPL 共用）
 * 位图打包格式：每行按字节对齐（ceil(w/8) 字节），MSB 在左，1 = 打印黑点。
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelPrintBits = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  /** RGBA → 灰度（0 黑 255 白），透明部分合成到白底 */
  function rgbaToGray(rgba, w, h) {
    var gray = new Float32Array(w * h);
    for (var i = 0, p = 0; i < w * h; i++, p += 4) {
      var a = rgba[p + 3] / 255;
      var r = rgba[p] * a + 255 * (1 - a);
      var g = rgba[p + 1] * a + 255 * (1 - a);
      var b = rgba[p + 2] * a + 255 * (1 - a);
      gray[i] = 0.299 * r + 0.587 * g + 0.114 * b;
    }
    return gray;
  }

  /**
   * 灰度 → 打包 1bit 位图
   * @param {Float32Array|Uint8ClampedArray|Array<number>} gray
   * @param {number} w
   * @param {number} h
   * @param {{threshold?:number, dither?:boolean, invert?:boolean}} [opts]
   * @returns {{bits:Uint8Array, rowBytes:number, width:number, height:number}}
   */
  function grayToBits(gray, w, h, opts) {
    opts = opts || {};
    var threshold = opts.threshold == null ? 128 : Number(opts.threshold);
    var dither = opts.dither !== false;
    var invert = !!opts.invert;
    var rowBytes = Math.ceil(w / 8);
    var bits = new Uint8Array(rowBytes * h);
    // 反色统一转为"取反后的灰度"再做阈值 / 误差扩散
    var buf = new Float32Array(gray);
    if (invert) {
      for (var k = 0; k < buf.length; k++) buf[k] = 255 - buf[k];
    }

    for (var y = 0; y < h; y++) {
      for (var x = 0; x < w; x++) {
        var idx = y * w + x;
        var old = buf[idx];
        var black = old < threshold;
        if (dither) {
          var newVal = black ? 0 : 255;
          var err = old - newVal;
          if (x + 1 < w) buf[idx + 1] += err * 7 / 16;
          if (y + 1 < h) {
            var row = idx + w;
            if (x > 0) buf[row - 1] += err * 3 / 16;
            buf[row] += err * 5 / 16;
            if (x + 1 < w) buf[row + 1] += err * 1 / 16;
          }
        }
        if (black) {
          bits[y * rowBytes + (x >> 3)] |= 0x80 >> (x & 7);
        }
      }
    }
    return { bits: bits, rowBytes: rowBytes, width: w, height: h };
  }

  /** Alpha 通道 → 打包 1bit 位图（文本抗锯齿阈值化，1 = 有墨） */
  function alphaToBits(alpha, w, h, threshold) {
    var th = threshold == null ? 96 : threshold;
    var rowBytes = Math.ceil(w / 8);
    var bits = new Uint8Array(rowBytes * h);
    for (var y = 0; y < h; y++) {
      for (var x = 0; x < w; x++) {
        if (alpha[y * w + x] >= th) {
          bits[y * rowBytes + (x >> 3)] |= 0x80 >> (x & 7);
        }
      }
    }
    return { bits: bits, rowBytes: rowBytes, width: w, height: h };
  }

  /** 打包 1bit 位图 → RGBA（浏览器预览用，黑点不透明，白点透明） */
  function bitsToRgba(bits, w, h, rowBytes) {
    var rb = rowBytes || Math.ceil(w / 8);
    var rgba = new Uint8ClampedArray(w * h * 4);
    for (var y = 0; y < h; y++) {
      for (var x = 0; x < w; x++) {
        var on = (bits[y * rb + (x >> 3)] >> (7 - (x & 7))) & 1;
        var p = (y * w + x) * 4;
        if (on) {
          rgba[p] = 0; rgba[p + 1] = 0; rgba[p + 2] = 0; rgba[p + 3] = 255;
        } else {
          rgba[p] = 255; rgba[p + 1] = 255; rgba[p + 2] = 255; rgba[p + 3] = 0;
        }
      }
    }
    return rgba;
  }

  /** 灰度 → RGBA（黑白，不透明；用于预览） */
  function bitsToOpaqueRgba(bits, w, h, rowBytes) {
    var rgba = bitsToRgba(bits, w, h, rowBytes);
    for (var i = 3; i < rgba.length; i += 4) rgba[i] = 255;
    return rgba;
  }

  /**
   * 等比/裁剪适配矩形
   * @param {number} sw 源宽
   * @param {number} sh 源高
   * @param {number} dw 目标宽
   * @param {number} dh 目标高
   * @param {'contain'|'cover'|'fill'} fit
   * @returns {{sx:number, sy:number, sw:number, sh:number, dx:number, dy:number, dw:number, dh:number}}
   */
  function fitRect(sw, sh, dw, dh, fit) {
    if (fit === 'fill' || !sw || !sh || !dw || !dh) {
      return { sx: 0, sy: 0, sw: sw, sh: sh, dx: 0, dy: 0, dw: dw, dh: dh };
    }
    if (fit === 'cover') {
      var scaleC = Math.max(dw / sw, dh / sh);
      var cw = dw / scaleC;
      var ch = dh / scaleC;
      return { sx: (sw - cw) / 2, sy: (sh - ch) / 2, sw: cw, sh: ch, dx: 0, dy: 0, dw: dw, dh: dh };
    }
    // contain
    var scaleI = Math.min(dw / sw, dh / sh);
    var iw = sw * scaleI;
    var ih = sh * scaleI;
    return { sx: 0, sy: 0, sw: sw, sh: sh, dx: (dw - iw) / 2, dy: (dh - ih) / 2, dw: iw, dh: ih };
  }

  return {
    rgbaToGray: rgbaToGray,
    grayToBits: grayToBits,
    alphaToBits: alphaToBits,
    bitsToRgba: bitsToRgba,
    bitsToOpaqueRgba: bitsToOpaqueRgba,
    fitRect: fitRect
  };
});
