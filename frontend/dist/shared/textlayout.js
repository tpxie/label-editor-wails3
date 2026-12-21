/**
 * 文本排版（浏览器 / Node 共用）
 * 单位无关：传入什么单位（px / pt），measure 就按什么单位测量。
 * 两端共用同一份换行逻辑，避免"屏幕上换行和打印不一致"。
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelTextLayout = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  // 字形基线相对行中心的位置（以字号为 1）
  var BASELINE_SHIFT = 0.36;

  var TOKEN_RE = /[\u2E80-\u9FFF\uF900-\uFAFF\uFF00-\uFFEF\u3000-\u303F]|[^\s\u2E80-\u9FFF\uF900-\uFAFF\uFF00-\uFFEF\u3000-\u303F]+|\s+/g;

  function tokenize(paragraph) {
    var tokens = [];
    var m;
    TOKEN_RE.lastIndex = 0;
    while ((m = TOKEN_RE.exec(paragraph)) !== null) {
      tokens.push(m[0]);
    }
    return tokens;
  }

  function splitLongToken(token, boxW, measure) {
    // 超长单词按字符拆开
    var parts = [];
    var cur = '';
    for (var i = 0; i < token.length; i++) {
      var next = cur + token[i];
      if (cur && measure(next) > boxW) {
        parts.push(cur);
        cur = token[i];
      } else {
        cur = next;
      }
    }
    if (cur) parts.push(cur);
    return parts;
  }

  /**
   * @param {Object} opts
   * @param {string} opts.text
   * @param {number} opts.boxW 文本框宽度（单位同 measure）
   * @param {number} opts.boxH 文本框高度
   * @param {number} opts.fontSize 字号
   * @param {number} [opts.lineHeight=1.25] 行高倍数
   * @param {string} [opts.align='left'] left|center|right
   * @param {string} [opts.valign='top'] top|middle|bottom
   * @param {boolean} [opts.wrap=true]
   * @param {function(string):number} opts.measure 测量字符串宽度
   */
  function layout(opts, measure) {
    var text = String(opts.text == null ? '' : opts.text).replace(/\r\n?/g, '\n').replace(/\t/g, '    ');
    var boxW = Math.max(0, Number(opts.boxW) || 0);
    var boxH = Math.max(0, Number(opts.boxH) || 0);
    var fontSize = Math.max(0.1, Number(opts.fontSize) || 1);
    var lineHeightMul = Math.max(0.5, Number(opts.lineHeight) || 1.25);
    var align = opts.align || 'left';
    var valign = opts.valign || 'top';
    var wrap = opts.wrap !== false;
    var lineH = fontSize * lineHeightMul;

    var paragraphs = text.split('\n');
    var lines = [];
    for (var p = 0; p < paragraphs.length; p++) {
      var para = paragraphs[p];
      if (!wrap || boxW <= 0) {
        lines.push(para);
        continue;
      }
      if (para === '') {
        lines.push('');
        continue;
      }
      var tokens = tokenize(para);
      var cur = '';
      for (var t = 0; t < tokens.length; t++) {
        var tok = tokens[t];
        var candidate = cur + tok;
        if (measure(candidate) <= boxW + 1e-6) {
          cur = candidate;
          continue;
        }
        // 当前 token 放不下：先按原样输出当前行（不裁剪任何空格），再从新行继续放置 token
        if (cur !== '') {
          lines.push(cur);
          cur = '';
        }
        if (measure(tok) <= boxW + 1e-6) {
          cur = tok;
        } else {
          var parts = splitLongToken(tok, boxW, measure);
          for (var i = 0; i < parts.length; i++) {
            if (i < parts.length - 1) lines.push(parts[i]);
            else cur = parts[i];
          }
        }
      }
      // 保留行尾空格（用于居中/右对齐或下一行缩进排版）
      lines.push(cur);
    }

    var totalHeight = lines.length * lineH;
    var offsetY = 0;
    if (totalHeight < boxH) {
      if (valign === 'middle') offsetY = (boxH - totalHeight) / 2;
      else if (valign === 'bottom') offsetY = boxH - totalHeight;
    }

    var outLines = [];
    for (var j = 0; j < lines.length; j++) {
      var w = measure(lines[j]);
      var x = 0;
      if (align === 'center') x = (boxW - w) / 2;
      else if (align === 'right') x = boxW - w;
      var yTop = offsetY + j * lineH;
      outLines.push({
        text: lines[j],
        x: x,
        yTop: yTop,
        width: w,
        baseline: yTop + lineH / 2 + fontSize * BASELINE_SHIFT
      });
    }

    return {
      lines: outLines,
      lineHeight: lineH,
      totalHeight: totalHeight,
      offsetY: offsetY,
      fontSize: fontSize,
      overflowY: totalHeight > boxH + 0.5,
      maxLineWidth: outLines.reduce(function (m, l) { return Math.max(m, l.width); }, 0)
    };
  }

  return {
    BASELINE_SHIFT: BASELINE_SHIFT,
    layout: layout,
    tokenize: tokenize,
    formatPlaceholder: '{{字段名}}'
  };
});
