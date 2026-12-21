/**
 * 标签模板 JSON 导入导出（浏览器 / Node 共用）
 * 导出格式（format=tsc-label-template, version=1）：
 * {
 *   "format": "tsc-label-template",
 *   "version": 1,
 *   "exportedAt": "2026-...",
 *   "name": "标签名称",
 *   "category": "分类",
 *   "doc": { "page": { widthMm, heightMm, gapMm, dpi }, "objects": [ ... ] },
 *   "images": { "/uploads/xxx.png": { "mime": "image/png", "data": "data:image/png;base64,..." } }
 * }
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory(require('./model'));
  } else {
    root.LabelTemplateJson = factory(root.LabelModel);
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function (model) {
  'use strict';

  var FORMAT = 'tsc-label-template';
  var VERSION = 1;
  var MAX_OBJECTS = 1000;
  var MAX_IMAGE_BYTES = 15 * 1024 * 1024;
  var MAX_TOTAL_IMAGE_BYTES = 25 * 1024 * 1024;
  var MAX_IMAGES = 50;
  var ALLOWED_MIMES = ['image/png', 'image/jpeg', 'image/gif', 'image/bmp', 'image/webp'];
  var MIME_BY_EXT = { '.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg', '.gif': 'image/gif', '.bmp': 'image/bmp', '.webp': 'image/webp' };
  var EXT_BY_MIME = { 'image/png': '.png', 'image/jpeg': '.jpg', 'image/gif': '.gif', 'image/bmp': '.bmp', 'image/webp': '.webp' };
  var TYPES = ['text', 'barcode', 'qr', 'line', 'rect', 'image'];
  var SYMBOLOGIES = (model && model.SYMBOLOGIES ? model.SYMBOLOGIES : []).map(function (s) { return s.value; });
  var ALIGNS = ['left', 'center', 'right'];
  var VALIGNS = ['top', 'middle', 'bottom'];
  var FONT_WEIGHTS = ['normal', 'bold'];
  var ECCS = ['L', 'M', 'Q', 'H'];
  var LINE_STYLES = ['solid', 'dashed', 'dotted', 'dashdot'];
  var FITS = ['contain', 'cover', 'fill'];
  var ROTATIONS = [0, 90, 180, 270];
  var UPLOAD_RE = /^\/uploads\/[A-Za-z0-9._-]+$/;
  var ID_RE = /^[A-Za-z0-9_.-]{1,64}$/;

  function isPlainObject(v) {
    return v !== null && typeof v === 'object' && !Array.isArray(v);
  }
  function isNum(v) {
    return typeof v === 'number' && isFinite(v);
  }
  function clone(v) {
    return JSON.parse(JSON.stringify(v));
  }
  function normalizeMime(m) {
    var s = String(m || '').trim().toLowerCase();
    if (s === 'image/jpg') return 'image/jpeg';
    return s;
  }
  function guessImageMime(src) {
    var s = String(src || '').toLowerCase();
    var idx = s.lastIndexOf('.');
    var ext = idx >= 0 ? s.slice(idx) : '';
    return MIME_BY_EXT[ext] || 'image/png';
  }
  function mimeToExt(mime) {
    return EXT_BY_MIME[normalizeMime(mime)] || '.png';
  }

  /** 生成合法文件名：tsc-标签名称.json（仅替换 Windows/Unix 不允许的字符） */
  function sanitizeFilename(name) {
    var s = String(name == null ? '' : name).trim();
    s = s.replace(/[\\/:*?"<>|\u0000-\u001f]/g, '_');
    s = s.replace(/[. ]+$/g, '');
    if (!s) s = '未命名模板';
    if (s.length > 80) s = s.slice(0, 80).trim();
    return s || '未命名模板';
  }
  function exportFilename(name) {
    return 'tsc-' + sanitizeFilename(name) + '.json';
  }

  function buildExport(input) {
    input = input || {};
    var doc = input.doc && typeof input.doc === 'object' ? clone(input.doc) : { page: model.createPage({}), objects: [] };
    var images = {};
    if (input.images && typeof input.images === 'object') images = input.images;
    return {
      format: FORMAT,
      version: VERSION,
      exportedAt: new Date().toISOString(),
      name: String(input.name == null ? '未命名模板' : input.name).trim() || '未命名模板',
      category: String(input.category == null ? '未分类' : input.category).trim() || '未分类',
      doc: doc,
      images: images
    };
  }

  /**
   * 严格校验导入 JSON，返回清洗后的 { name, category, doc, images }
   * images 中每项为 { mime, data, base64 }，供服务端解码落盘。
   * 校验失败时抛出带中文路径说明的 Error（最多列出前 8 条）。
   */
  function parseImport(data) {
    var errors = [];
    function err(path, msg) {
      errors.push((path ? path + '：' : '') + msg);
    }

    if (!isPlainObject(data)) {
      throw new Error('JSON 根节点必须是一个对象，无法导入');
    }

    if (data.format !== FORMAT) {
      err('format', '必须为 "' + FORMAT + '"（请选择由本系统导出的模板 JSON 文件）');
    }
    if (data.version !== VERSION) {
      err('version', '仅支持版本 ' + VERSION + '，当前为 ' + JSON.stringify(data.version));
    }

    // ===== 名称与分类 =====
    var name = '';
    if (data.name === undefined || data.name === null) {
      err('name', '缺少必填字段（标签名称）');
    } else if (typeof data.name !== 'string') {
      err('name', '必须为字符串');
    } else {
      name = data.name.trim();
      if (!name) err('name', '标签名称不能为空');
      else if (name.length > 100) err('name', '标签名称不能超过 100 个字符');
    }
    var category = '未分类';
    if (data.category !== undefined && data.category !== null) {
      if (typeof data.category !== 'string') {
        err('category', '必须为字符串');
      } else {
        var c = data.category.trim();
        if (c.length > 50) err('category', '分类不能超过 50 个字符');
        category = c || '未分类';
      }
    }

    // ===== 文档结构 =====
    var page = { widthMm: 60, heightMm: 40, gapMm: 0, dpi: 203 };
    var objects = [];
    if (!isPlainObject(data.doc)) {
      err('doc', '必须为对象（包含 page 与 objects）');
    } else {
      var srcDoc = data.doc;
      if (!isPlainObject(srcDoc.page)) {
        err('doc.page', '必须为对象（包含 widthMm / heightMm / gapMm / dpi）');
      } else {
        var pg = srcDoc.page;
        page.widthMm = readNum(pg, 'widthMm', 'doc.page.widthMm', undefined, 5, 1000, { required: true });
        page.heightMm = readNum(pg, 'heightMm', 'doc.page.heightMm', undefined, 5, 1000, { required: true });
        page.gapMm = readNum(pg, 'gapMm', 'doc.page.gapMm', 0, 0, 100, {});
        page.dpi = readNum(pg, 'dpi', 'doc.page.dpi', 203, 100, 1200, { integer: true });
      }

      if (!Array.isArray(srcDoc.objects)) {
        err('doc.objects', '必须为对象数组');
      } else {
        if (srcDoc.objects.length > MAX_OBJECTS) {
          err('doc.objects', '对象数量不能超过 ' + MAX_OBJECTS + ' 个，当前为 ' + srcDoc.objects.length + ' 个');
        }
        var seenIds = {};
        var limit = Math.min(srcDoc.objects.length, MAX_OBJECTS);
        for (var i = 0; i < limit; i++) {
          var obj = validateObject(srcDoc.objects[i], 'doc.objects[' + i + ']', seenIds);
          if (obj) objects.push(obj);
        }
      }
    }

    // ===== 内嵌图片 =====
    var images = {};
    if (data.images !== undefined && data.images !== null) {
      if (!isPlainObject(data.images)) {
        err('images', '必须为对象（键为原图片路径，值为 { mime, data }）');
      } else {
        var keys = Object.keys(data.images);
        if (keys.length > MAX_IMAGES) {
          err('images', '内嵌图片数量不能超过 ' + MAX_IMAGES + ' 张');
        }
        var totalBytes = 0;
        for (var k = 0; k < Math.min(keys.length, MAX_IMAGES); k++) {
          var key = keys[k];
          var path = 'images["' + key + '"]';
          if (!UPLOAD_RE.test(key)) {
            err(path, '键必须为 /uploads/ 下的图片路径');
            continue;
          }
          var item = data.images[key];
          if (!isPlainObject(item)) {
            err(path, '必须为对象 { mime, data }');
            continue;
          }
          var itemMime = normalizeMime(item.mime);
          if (ALLOWED_MIMES.indexOf(itemMime) < 0) {
            err(path + '.mime', '必须为 png / jpeg / gif / bmp / webp');
            continue;
          }
          if (typeof item.data !== 'string') {
            err(path + '.data', '缺少 base64 图片数据（data:image/...;base64,...）');
            continue;
          }
          var m = /^data:(image\/[a-z+.-]+);base64,([A-Za-z0-9+/]+={0,2})$/.exec(item.data);
          if (!m) {
            err(path + '.data', '格式必须为 data:image/...;base64,<base64>');
            continue;
          }
          var dataMime = normalizeMime(m[1]);
          if (ALLOWED_MIMES.indexOf(dataMime) < 0) {
            err(path + '.data', '仅支持 PNG / JPEG / GIF / BMP / WEBP 图片');
            continue;
          }
          if (dataMime !== itemMime) {
            err(path + '.mime', '与 data URL 中的图片类型（' + dataMime + '）不一致');
            continue;
          }
          var b64 = m[2];
          if (b64.length % 4 !== 0) {
            err(path + '.data', 'base64 长度无效');
            continue;
          }
          var padding = b64.slice(-2) === '==' ? 2 : (b64.slice(-1) === '=' ? 1 : 0);
          var bytes = Math.floor(b64.length * 3 / 4) - padding;
          if (bytes <= 0) {
            err(path + '.data', '图片数据为空');
            continue;
          }
          if (bytes > MAX_IMAGE_BYTES) {
            err(path + '.data', '单张图片不能超过 15MB');
            continue;
          }
          totalBytes += bytes;
          if (totalBytes > MAX_TOTAL_IMAGE_BYTES) {
            err('images', '内嵌图片总大小不能超过 25MB');
            break;
          }
          images[key] = { mime: dataMime, data: item.data, base64: b64 };
        }
      }
    }

    if (errors.length) {
      var shown = errors.slice(0, 8);
      if (errors.length > 8) shown.push('……共 ' + errors.length + ' 处校验错误');
      throw new Error(shown.join('\n'));
    }

    return {
      name: name,
      category: category,
      doc: { page: page, objects: objects },
      images: images
    };

    // ===== 校验辅助函数 =====
    function readNum(src, key, path, def, min, max, opts) {
      opts = opts || {};
      var v = src[key];
      if (v === undefined || v === null) {
        if (opts.required) { err(path, '缺少必填字段'); return 0; }
        return def;
      }
      if (!isNum(v)) {
        err(path, '必须为数字');
        return def === undefined ? 0 : def;
      }
      if (opts.integer && Math.floor(v) !== v) {
        err(path, '必须为整数');
      }
      if (v < min || v > max) {
        err(path, '必须在 ' + min + '–' + max + ' 之间，当前为 ' + v);
        return Math.max(min, Math.min(max, v));
      }
      return v;
    }

    function readStr(src, key, path, def, opts) {
      opts = opts || {};
      var v = src[key];
      if (v === undefined || v === null) {
        if (opts.required) err(path, '缺少必填字段');
        return def === undefined ? '' : def;
      }
      if (typeof v !== 'string') {
        err(path, '必须为字符串');
        return def === undefined ? '' : def;
      }
      if (opts.maxLen != null && v.length > opts.maxLen) {
        err(path, '长度不能超过 ' + opts.maxLen + ' 个字符');
        return v.slice(0, opts.maxLen);
      }
      return v;
    }

    function readEnum(src, key, path, def, list) {
      var v = src[key];
      if (v === undefined || v === null) return def;
      if (list.indexOf(v) < 0) {
        err(path, '必须为以下值之一：' + list.join(' / '));
        return def;
      }
      return v;
    }

    function readBool(src, key, path, def) {
      var v = src[key];
      if (v === undefined || v === null) return def;
      if (typeof v !== 'boolean') {
        err(path, '必须为布尔值 true / false');
        return def;
      }
      return v;
    }

    function validateObject(raw, path, seenIds) {
      if (!isPlainObject(raw)) {
        err(path, '必须为对象');
        return null;
      }
      var type = raw.type;
      if (TYPES.indexOf(type) < 0) {
        err(path + '.type', '必须为 ' + TYPES.join(' / ') + ' 之一');
        return null;
      }

      var id = '';
      if (typeof raw.id !== 'string' || !ID_RE.test(raw.id)) {
        err(path + '.id', '必须为 1–64 位字母、数字、下划线、点或短横线组成的字符串');
      } else if (seenIds[raw.id]) {
        err(path + '.id', '与前面的对象重复：' + raw.id);
      } else {
        id = raw.id;
        seenIds[raw.id] = true;
      }

      var obj = { id: id, type: type };
      obj.x = readNum(raw, 'x', path + '.x', 0, -1000, 1000, { required: true });
      obj.y = readNum(raw, 'y', path + '.y', 0, -1000, 1000, { required: true });
      obj.w = readNum(raw, 'w', path + '.w', 20, 0, 2000, { required: true });
      obj.h = readNum(raw, 'h', path + '.h', 10, 0, 2000, { required: true });
      var rotation = raw.rotation;
      if (rotation === undefined || rotation === null) {
        obj.rotation = 0;
      } else if (!isNum(rotation) || ROTATIONS.indexOf(rotation) < 0) {
        err(path + '.rotation', '必须为 0 / 90 / 180 / 270 之一');
        obj.rotation = 0;
      } else {
        obj.rotation = rotation;
      }

      switch (type) {
        case 'text':
          obj.content = readStr(raw, 'content', path + '.content', '', { required: true, maxLen: 5000 });
          obj.fontSize = readNum(raw, 'fontSize', path + '.fontSize', 3.5, 0.5, 300, {});
          obj.fontWeight = readEnum(raw, 'fontWeight', path + '.fontWeight', 'normal', FONT_WEIGHTS);
          obj.lineHeight = readNum(raw, 'lineHeight', path + '.lineHeight', 1.25, 0.5, 5, {});
          obj.align = readEnum(raw, 'align', path + '.align', 'left', ALIGNS);
          obj.valign = readEnum(raw, 'valign', path + '.valign', 'top', VALIGNS);
          obj.wrap = readBool(raw, 'wrap', path + '.wrap', true);
          break;
        case 'barcode':
          obj.symbology = readEnum(raw, 'symbology', path + '.symbology', 'code128', SYMBOLOGIES);
          obj.content = readStr(raw, 'content', path + '.content', '', { required: true, maxLen: 1000 });
          obj.humanReadable = readBool(raw, 'humanReadable', path + '.humanReadable', true);
          break;
        case 'qr':
          obj.content = readStr(raw, 'content', path + '.content', '', { required: true, maxLen: 2000 });
          obj.ecc = readEnum(raw, 'ecc', path + '.ecc', 'M', ECCS);
          break;
        case 'line':
          obj.strokeWidth = readNum(raw, 'strokeWidth', path + '.strokeWidth', 0.4, 0.05, 20, {});
          obj.lineStyle = readEnum(raw, 'lineStyle', path + '.lineStyle', 'solid', LINE_STYLES);
          obj.dashLength = readNum(raw, 'dashLength', path + '.dashLength', 1.5, 0.1, 100, {});
          obj.gapLength = readNum(raw, 'gapLength', path + '.gapLength', 1.0, 0.1, 100, {});
          break;
        case 'rect':
          obj.strokeWidth = readNum(raw, 'strokeWidth', path + '.strokeWidth', 0.4, 0.05, 20, {});
          obj.fill = readBool(raw, 'fill', path + '.fill', false);
          break;
        case 'image':
          obj.src = readStr(raw, 'src', path + '.src', '', { maxLen: 300 });
          if (obj.src && !UPLOAD_RE.test(obj.src)) {
            err(path + '.src', '必须为 /uploads/ 下的图片路径或空字符串');
          }
          obj.fit = readEnum(raw, 'fit', path + '.fit', 'contain', FITS);
          obj.threshold = readNum(raw, 'threshold', path + '.threshold', 128, 0, 255, { integer: true });
          obj.dither = readBool(raw, 'dither', path + '.dither', true);
          obj.invert = readBool(raw, 'invert', path + '.invert', false);
          break;
        default:
          break;
      }
      return obj;
    }
  }

  return {
    FORMAT: FORMAT,
    VERSION: VERSION,
    sanitizeFilename: sanitizeFilename,
    exportFilename: exportFilename,
    buildExport: buildExport,
    parseImport: parseImport,
    guessImageMime: guessImageMime,
    mimeToExt: mimeToExt
  };
});
