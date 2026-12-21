/**
 * 占位符解析（浏览器 / Node 共用）
 *
 * 语法：
 *   {{字段名}}                     数据源字段
 *   {{@seq}}                       序列号，默认从 1 开始、步长 1
 *   {{@seq:起始值:步长}}            自定义序列号，如 {{@seq:1000:2}}
 *   {{@date}} / {{@date:格式}}      日期，默认 yyyy-MM-dd
 *   {{@time}} / {{@time:格式}}      时间，默认 HH:mm:ss
 *   {{@datetime}} / {{@now:格式}}   日期时间，默认 yyyy-MM-dd HH:mm:ss
 *
 * 格式 token：yyyy yy MM M dd d HH H mm m ss s SSS
 */
(function (root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory();
  } else {
    root.LabelPlaceholders = factory();
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  var PLACEHOLDER_RE = /\{\{\s*([^{}]+?)\s*\}\}/g;
  var TOKEN_RE = /yyyy|yy|MM|M|dd|d|HH|H|mm|m|ss|s|SSS/g;

  function pad(n, len) {
    var s = String(Math.abs(n));
    while (s.length < len) s = '0' + s;
    return (n < 0 ? '-' : '') + s;
  }

  function formatDateTime(date, pattern) {
    var d = date instanceof Date ? date : new Date(date);
    var map = {
      yyyy: String(d.getFullYear()),
      yy: pad(d.getFullYear() % 100, 2),
      MM: pad(d.getMonth() + 1, 2),
      M: String(d.getMonth() + 1),
      dd: pad(d.getDate(), 2),
      d: String(d.getDate()),
      HH: pad(d.getHours(), 2),
      H: String(d.getHours()),
      mm: pad(d.getMinutes(), 2),
      m: String(d.getMinutes()),
      ss: pad(d.getSeconds(), 2),
      s: String(d.getSeconds()),
      SSS: pad(d.getMilliseconds(), 3)
    };
    return String(pattern).replace(TOKEN_RE, function (t) {
      return map[t] !== undefined ? map[t] : t;
    });
  }

  /**
   * 解析 {{...}} 内部内容
   * @returns {{kind:string, name?:string, start?:number, step?:number, format?:string}}
   */
  function parseToken(inner) {
    var s = String(inner == null ? '' : inner).trim();
    if (s.charAt(0) === '@') {
      var parts = s.slice(1).split(':');
      var keyword = parts.shift().trim().toLowerCase();
      var rest = parts.join(':');
      if (keyword === 'seq') {
        var start = 1;
        var step = 1;
        var explicitStart = false;
        if (parts.length > 0 && parts[0].trim() !== '') {
          var sv = Number(parts[0]);
          if (isFinite(sv)) { start = sv; explicitStart = true; }
        }
        if (parts.length > 1 && parts[1].trim() !== '') {
          var tv = Number(parts[1]);
          if (isFinite(tv) && tv !== 0) step = tv;
        }
        return { kind: 'seq', start: start, step: step, explicitStart: explicitStart };
      }
      if (keyword === 'date') {
        return { kind: 'date', format: rest || 'yyyy-MM-dd' };
      }
      if (keyword === 'time') {
        return { kind: 'time', format: rest || 'HH:mm:ss' };
      }
      if (keyword === 'datetime' || keyword === 'now') {
        return { kind: 'datetime', format: rest || 'yyyy-MM-dd HH:mm:ss' };
      }
      // 未知 @ 变量：按普通字段名处理
      return { kind: 'field', name: s };
    }
    return { kind: 'field', name: s };
  }

  /**
   * 解析模板字符串
   * @param {string} str
   * @param {{data?:Object, seqIndex?:number, now?:Date, keepUnresolved?:boolean}} ctx
   */
  function resolve(str, ctx) {
    if (str == null) return '';
    ctx = ctx || {};
    var data = ctx.data || null;
    var seqIndex = ctx.seqIndex || 0;
    var now = ctx.now || new Date();
    var keep = ctx.keepUnresolved !== false;
    return String(str).replace(PLACEHOLDER_RE, function (match, inner) {
      var token = parseToken(inner);
      if (token.kind === 'seq') {
        var start = token.start;
        if (!token.explicitStart && ctx.sequenceStart !== undefined && ctx.sequenceStart !== null) {
          var ss = Number(ctx.sequenceStart);
          if (isFinite(ss)) start = ss;
        }
        return String(start + token.step * seqIndex);
      }
      if (token.kind === 'date') return formatDateTime(now, token.format);
      if (token.kind === 'time') return formatDateTime(now, token.format);
      if (token.kind === 'datetime') return formatDateTime(now, token.format);
      // field
      if (data && Object.prototype.hasOwnProperty.call(data, token.name)) {
        var v = data[token.name];
        return v == null ? '' : String(v);
      }
      return keep ? match : '';
    });
  }

  /** 返回字符串中引用的数据字段列表（去重） */
  function fieldsOf(str) {
    var out = [];
    if (str == null) return out;
    String(str).replace(PLACEHOLDER_RE, function (match, inner) {
      var token = parseToken(inner);
      if (token.kind === 'field' && out.indexOf(token.name) < 0) out.push(token.name);
      return match;
    });
    return out;
  }

  /** 是否包含任意占位符 */
  function hasPlaceholder(str) {
    PLACEHOLDER_RE.lastIndex = 0;
    return PLACEHOLDER_RE.test(String(str == null ? '' : str));
  }

  /** 是否包含动态变量（序列号 / 日期时间） */
  function hasDynamic(str) {
    var found = false;
    if (str == null) return false;
    String(str).replace(PLACEHOLDER_RE, function (match, inner) {
      var token = parseToken(inner);
      if (token.kind !== 'field') found = true;
      return match;
    });
    return found;
  }

  return {
    PLACEHOLDER_RE: PLACEHOLDER_RE,
    parseToken: parseToken,
    resolve: resolve,
    fieldsOf: fieldsOf,
    hasPlaceholder: hasPlaceholder,
    hasDynamic: hasDynamic,
    formatDateTime: formatDateTime
  };
});
