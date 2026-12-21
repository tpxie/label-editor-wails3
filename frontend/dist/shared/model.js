/**
 * 文档模型常量与工厂（浏览器 / Node 共用）
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelModel = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  var SYMBOLOGIES = [
    { value: 'code128', label: 'Code 128', bwip: 'code128', tspl: '128', hint: '任意 ASCII 字符' },
    { value: 'code39', label: 'Code 39', bwip: 'code39', tspl: '39', hint: '数字、大写字母及 - . 空格 $ / + %' },
    { value: 'code93', label: 'Code 93', bwip: 'code93', tspl: '93', hint: '数字、大写字母及部分符号' },
    { value: 'ean13', label: 'EAN-13', bwip: 'ean13', tspl: 'EAN13', hint: '12 或 13 位数字' },
    { value: 'ean8', label: 'EAN-8', bwip: 'ean8', tspl: 'EAN8', hint: '7 或 8 位数字' },
    { value: 'upca', label: 'UPC-A', bwip: 'upca', tspl: 'UPCA', hint: '11 或 12 位数字' },
    { value: 'upce', label: 'UPC-E', bwip: 'upce', tspl: 'UPCE', hint: '7 或 8 位数字' },
    { value: 'interleaved2of5', label: 'ITF（交叉 25 码）', bwip: 'interleaved2of5', tspl: 'ITF', hint: '偶数位数字' },
    { value: 'itf14', label: 'ITF-14', bwip: 'itf14', tspl: 'ITF14', hint: '13 或 14 位数字' },
    { value: 'rationalizedCodabar', label: 'Codabar', bwip: 'rationalizedCodabar', tspl: 'CODABAR', hint: '数字及 - $ : / . +，通常以 A-D 开头结尾' }
  ];

  var ECC_LEVELS = [
    { value: 'L', label: 'L（约 7% 纠错）' },
    { value: 'M', label: 'M（约 15% 纠错）' },
    { value: 'Q', label: 'Q（约 25% 纠错）' },
    { value: 'H', label: 'H（约 30% 纠错）' }
  ];

  var DPI_OPTIONS = [203, 300];

  var PAGE_PRESETS = [
    { name: '40 × 30 mm', widthMm: 40, heightMm: 30, gapMm: 2 },
    { name: '50 × 30 mm', widthMm: 50, heightMm: 30, gapMm: 2 },
    { name: '60 × 40 mm', widthMm: 60, heightMm: 40, gapMm: 2 },
    { name: '70 × 50 mm', widthMm: 70, heightMm: 50, gapMm: 2 },
    { name: '80 × 50 mm', widthMm: 80, heightMm: 50, gapMm: 2 },
    { name: '100 × 50 mm', widthMm: 100, heightMm: 50, gapMm: 2 },
    { name: '100 × 70 mm', widthMm: 100, heightMm: 70, gapMm: 2 },
    { name: '100 × 100 mm', widthMm: 100, heightMm: 100, gapMm: 2 },
    { name: '100 × 150 mm', widthMm: 100, heightMm: 150, gapMm: 2 }
  ];

  var PRINT_FONT_GROUPS = [
    { key: 'text', label: '文本' },
    { key: 'barcode', label: '条码 / 二维码' },
    { key: 'shape', label: '图形' },
    { key: 'image', label: '图片' }
  ];

  function newId(prefix) {
    var rnd = Math.random().toString(36).slice(2, 9);
    return (prefix || 'o') + '_' + Date.now().toString(36) + rnd;
  }

  function createPage(overrides) {
    overrides = overrides || {};
    var dpi = Number(overrides.dpi) || 203;
    return {
      widthMm: clampNum(overrides.widthMm, 10, 500, 60),
      heightMm: clampNum(overrides.heightMm, 10, 500, 40),
      gapMm: clampNum(overrides.gapMm, 0, 50, 2),
      dpi: dpi
    };
  }

  function clampNum(v, lo, hi, def) {
    var n = Number(v);
    if (!isFinite(n)) return def;
    return Math.max(lo, Math.min(hi, n));
  }

  function createDoc(overrides) {
    overrides = overrides || {};
    return {
      page: createPage(overrides.page || overrides),
      objects: Array.isArray(overrides.objects) ? overrides.objects : []
    };
  }

  function createObject(type, overrides) {
    var base = { id: newId(), type: type, x: 5, y: 5, w: 30, h: 10, rotation: 0 };
    var extra;
    switch (type) {
      case 'text':
        base.w = 36; base.h = 10;
        extra = {
          content: '文本',
          fontSize: 3.5,
          fontWeight: 'normal',
          lineHeight: 1.25,
          align: 'left',
          valign: 'top',
          wrap: true
        };
        break;
      case 'barcode':
        base.w = 45; base.h = 14;
        extra = { symbology: 'code128', content: '123456789012', humanReadable: true };
        break;
      case 'qr':
        base.w = 16; base.h = 16;
        extra = { content: 'https://example.com', ecc: 'M' };
        break;
      case 'line':
        base.w = 30; base.h = 0;
        extra = { strokeWidth: 0.4, lineStyle: 'solid', dashLength: 1.5, gapLength: 1.0 };
        break;
      case 'rect':
        base.w = 20; base.h = 12;
        extra = { strokeWidth: 0.4, fill: false };
        break;
      case 'image':
        base.w = 20; base.h = 20;
        extra = { src: '', fit: 'contain', threshold: 128, dither: true, invert: false };
        break;
      default:
        throw new Error('未知对象类型：' + type);
    }
    var out = base;
    var key;
    for (key in extra) out[key] = extra[key];
    if (overrides) {
      for (key in overrides) {
        if (Object.prototype.hasOwnProperty.call(overrides, key) && overrides[key] !== undefined) {
          out[key] = overrides[key];
        }
      }
    }
    return out;
  }

  var TYPE_LABELS = {
    text: '文本',
    barcode: '一维码',
    qr: '二维码',
    line: '直线',
    rect: '矩形',
    image: '图片'
  };

  var DEFAULT_SETTINGS = {
    printerName: '',
    density: 8,
    speed: 4,
    defaultDpi: 203,
    defaultCopies: 1,
    textMode: 'hybrid',
    sequenceStart: 1
  };

  /** TSPL 内置点阵字体（硬件点，与 dpi 无关） */
  var TSPL_BUILTIN_FONTS = [
    { name: '1', w: 8, h: 12 },
    { name: '2', w: 12, h: 20 },
    { name: '3', w: 16, h: 24 },
    { name: '4', w: 24, h: 32 },
    { name: '5', w: 32, h: 48 }
  ];

  function findSymbology(value) {
    for (var i = 0; i < SYMBOLOGIES.length; i++) {
      if (SYMBOLOGIES[i].value === value) return SYMBOLOGIES[i];
    }
    return SYMBOLOGIES[0];
  }

  return {
    SYMBOLOGIES: SYMBOLOGIES,
    ECC_LEVELS: ECC_LEVELS,
    DPI_OPTIONS: DPI_OPTIONS,
    PAGE_PRESETS: PAGE_PRESETS,
    TYPE_LABELS: TYPE_LABELS,
    DEFAULT_SETTINGS: DEFAULT_SETTINGS,
    TSPL_BUILTIN_FONTS: TSPL_BUILTIN_FONTS,
    newId: newId,
    createPage: createPage,
    createDoc: createDoc,
    createObject: createObject,
    findSymbology: findSymbology,
    clampNum: clampNum
  };
});
