/* Tofu Visual Design Inspector (embedded in daemon/internal/api/preview.go).
 * Runs inside sandboxed preview iframes; communicates strictly via postMessage
 * with a per-session nonce. Zero external dependencies. */
(function () {
  if (window.__TOFU_INSPECTOR_LOADED__) return;
  window.__TOFU_INSPECTOR_LOADED__ = true;

  var cfg = window.__TOFU_PREVIEW__ || {};
  var NONCE = cfg.nonce || '';
  var mode = 'select'; // 'select' | 'annotate' | 'interact'
  var selectedEl = null;
  var hoveredEl = null;
  var editingEl = null;
  var pins = []; // [{ selector, index, kind }]
  // Map<HTMLElement, { origStyles: Record<string,string>, origText?: string, patchedStyles: Record<string,string>, textPatched?: boolean }>
  var stateMap = new WeakMap();
  var patchedEls = new Set();

  function post(type, data) {
    try {
      window.parent.postMessage(Object.assign({ __tofu: true, nonce: NONCE, type: type }, data || {}), '*');
    } catch (_) {}
  }

  // --- Isolated Shadow DOM overlay (never leaks CSS or gets picked) ---
  var host = document.createElement('div');
  host.id = '__tofu_design_root__';
  host.setAttribute('data-tofu-overlay', '1');
  host.style.cssText = 'all:initial;position:fixed;inset:0;pointer-events:none;z-index:2147483647;display:block;';
  var shadow = host.attachShadow ? host.attachShadow({ mode: 'open' }) : host;

  var styleEl = document.createElement('style');
  styleEl.textContent = [
    ':host { all: initial; position: fixed; inset: 0; pointer-events: none; z-index: 2147483647; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; }',
    '.box { position: fixed; box-sizing: border-box; pointer-events: none; display: none; }',
    '.hover { border: 1.5px solid #456888; background: rgba(69, 104, 136, 0.08); border-radius: 2px; }',
    '.select { border: 2px solid #b84a39; background: rgba(184, 74, 57, 0.04); border-radius: 2px; }',
    '.select.editing { border-style: dashed; background: rgba(179, 130, 54, 0.06); }',
    '.handle { position: absolute; width: 7px; height: 7px; background: #fbf9f4; border: 1.5px solid #b84a39; border-radius: 1px; box-sizing: border-box; }',
    '.h-tl { left: -4px; top: -4px; } .h-tr { right: -4px; top: -4px; } .h-bl { left: -4px; bottom: -4px; } .h-br { right: -4px; bottom: -4px; }',
    '.chip { position: fixed; display: none; pointer-events: none; font-size: 11px; line-height: 1.2; padding: 3px 7px; border-radius: 2px 4px 4px 2px; white-space: nowrap; max-width: 340px; overflow: hidden; text-overflow: ellipsis; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; box-shadow: 0 2px 8px rgba(24, 28, 36, 0.18); }',
    '.chip.hover-chip { background: #1e2430; color: #f6f3eb; border-left: 3px solid #6b9bc4; }',
    '.chip.select-chip { background: #1e2430; color: #f6f3eb; border-left: 3px solid #d46a56; }',
    '.guide { position: fixed; pointer-events: none; display: none; box-sizing: border-box; }',
    '.guide-pad { border-style: solid; border-color: rgba(179, 130, 54, 0.24); }',
    '.guide-mar { border-style: solid; border-color: rgba(69, 104, 136, 0.18); }',
    '.pin { position: fixed; pointer-events: auto; cursor: pointer; width: 22px; height: 22px; border-radius: 4px; border: 1.5px solid #b84a39; background: #fbf9f4; color: #b84a39; font-size: 11px; font-weight: 700; display: flex; align-items: center; justify-content: center; box-shadow: 0 2px 6px rgba(24, 28, 36, 0.18); font-family: ui-monospace, SFMono-Regular, monospace; transform: translate(-50%, -50%); transition: transform 100ms ease, background 100ms ease; }',
    '.pin:hover, .pin.active { background: #b84a39; color: #fbf9f4; transform: translate(-50%, -50%) scale(1.1); }',
    '.pin.edit { border-color: #456888; color: #456888; }',
    '.pin.edit:hover, .pin.edit.active { background: #456888; color: #fbf9f4; }',
    '.pins-layer { position: fixed; inset: 0; pointer-events: none; }'
  ].join('\n');
  shadow.appendChild(styleEl);

  var marginGuide = document.createElement('div');
  marginGuide.className = 'guide guide-mar';
  var paddingGuide = document.createElement('div');
  paddingGuide.className = 'guide guide-pad';
  var hoverBox = document.createElement('div');
  hoverBox.className = 'box hover';
  var hoverChip = document.createElement('div');
  hoverChip.className = 'chip hover-chip';
  var selectBox = document.createElement('div');
  selectBox.className = 'box select';
  ['h-tl', 'h-tr', 'h-bl', 'h-br'].forEach(function (cls) {
    var h = document.createElement('span');
    h.className = 'handle ' + cls;
    selectBox.appendChild(h);
  });
  var selectChip = document.createElement('div');
  selectChip.className = 'chip select-chip';
  var pinsLayer = document.createElement('div');
  pinsLayer.className = 'pins-layer';

  shadow.appendChild(marginGuide);
  shadow.appendChild(paddingGuide);
  shadow.appendChild(hoverBox);
  shadow.appendChild(selectBox);
  shadow.appendChild(hoverChip);
  shadow.appendChild(selectChip);
  shadow.appendChild(pinsLayer);

  function mountOverlay() {
    if (!host.parentNode && document.documentElement) {
      document.documentElement.appendChild(host);
    }
  }
  mountOverlay();
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', mountOverlay);
  }

  function isOverlayEl(el) {
    if (!el || el.nodeType !== 1) return true;
    if (el === host || el === document.documentElement || el === document.body) return el === host;
    return !!(el.closest && el.closest('[data-tofu-overlay]'));
  }

  // --- Color helpers ---
  function cssColorToHex(str) {
    if (!str || str === 'transparent') return { hex: '#000000', alpha: 0 };
    var m = String(str).match(/rgba?\(\s*([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)(?:[\s,/]+([\d.]+%?))?\s*\)/i);
    if (!m) {
      if (/^#[0-9a-f]{6}$/i.test(str)) return { hex: str.toLowerCase(), alpha: 1 };
      return { hex: '#000000', alpha: 1 };
    }
    var r = Math.max(0, Math.min(255, Math.round(parseFloat(m[1]))));
    var g = Math.max(0, Math.min(255, Math.round(parseFloat(m[2]))));
    var b = Math.max(0, Math.min(255, Math.round(parseFloat(m[3]))));
    var a = 1;
    if (m[4] !== undefined) {
      a = m[4].endsWith('%') ? parseFloat(m[4]) / 100 : parseFloat(m[4]);
    }
    var hex = '#' + [r, g, b].map(function (n) { return n.toString(16).padStart(2, '0'); }).join('');
    return { hex: hex, alpha: Number.isFinite(a) ? Math.round(a * 100) / 100 : 1 };
  }

  function pxNum(v) {
    var n = parseFloat(v);
    return Number.isFinite(n) ? Math.round(n * 10) / 10 : 0;
  }

  function escIdent(s) {
    if (window.CSS && typeof CSS.escape === 'function') return CSS.escape(s);
    return String(s).replace(/([^a-zA-Z0-9_-])/g, '\\$1');
  }

  // --- Deterministic concise CSS selector ---
  function cleanClasses(el) {
    if (!el.classList) return [];
    var out = [];
    for (var i = 0; i < el.classList.length; i++) {
      var c = el.classList[i];
      if (!c || c.startsWith('__tofu') || c.startsWith('svelte-')) continue;
      out.push(c);
    }
    return out;
  }

  function isUnique(sel) {
    try {
      return document.querySelectorAll(sel).length === 1;
    } catch (_) {
      return false;
    }
  }

  function buildSelector(el) {
    if (!el || el.nodeType !== 1) return '';
    if (el === document.body) return 'body';
    if (el.id && !/^\d/.test(el.id) && el.id.length < 48) {
      var byId = '#' + escIdent(el.id);
      if (isUnique(byId)) return byId;
    }
    var testId = el.getAttribute && el.getAttribute('data-testid');
    if (testId) {
      var byTest = '[data-testid="' + testId.replace(/"/g, '\\"') + '"]';
      if (isUnique(byTest)) return byTest;
    }

    var parts = [];
    var cur = el;
    var depth = 0;
    while (cur && cur.nodeType === 1 && cur !== document.documentElement && depth < 5) {
      var tag = cur.tagName.toLowerCase();
      if (cur === document.body) {
        parts.unshift('body');
        break;
      }
      if (cur.id && !/^\d/.test(cur.id) && cur.id.length < 48) {
        parts.unshift('#' + escIdent(cur.id));
        if (isUnique(parts.join(' > '))) return parts.join(' > ');
        break;
      }
      var cls = cleanClasses(cur).slice(0, 2);
      var seg = tag + (cls.length ? '.' + cls.map(escIdent).join('.') : '');
      var parent = cur.parentElement;
      if (parent) {
        var sameTag = [];
        for (var i = 0; i < parent.children.length; i++) {
          if (parent.children[i].tagName === cur.tagName) sameTag.push(parent.children[i]);
        }
        if (sameTag.length > 1) {
          // Check if classes alone distinguish it among siblings
          var matchingSibs = 0;
          if (cls.length) {
            for (var j = 0; j < sameTag.length; j++) {
              var ok = true;
              for (var k = 0; k < cls.length; k++) {
                if (!sameTag[j].classList.contains(cls[k])) { ok = false; break; }
              }
              if (ok) matchingSibs++;
            }
          }
          if (!cls.length || matchingSibs > 1) {
            seg += ':nth-of-type(' + (sameTag.indexOf(cur) + 1) + ')';
          }
        }
      }
      parts.unshift(seg);
      var joined = parts.join(' > ');
      if (isUnique(joined)) return joined;
      cur = parent;
      depth++;
    }
    return parts.join(' > ');
  }

  function shortLabel(el) {
    if (!el || el.nodeType !== 1) return '';
    var tag = el.tagName.toLowerCase();
    if (el.id) return tag + '#' + el.id;
    var cls = cleanClasses(el).slice(0, 2);
    return cls.length ? tag + '.' + cls.join('.') : tag;
  }

  // --- Dev-mode framework component & file:line extractor (React/Svelte/Vue/Astro) ---
  function extractSource(el) {
    var cur = el;
    for (var depth = 0; cur && cur.nodeType === 1 && depth < 6; depth++, cur = cur.parentElement) {
      // Svelte 4/5 dev mode
      if (cur.__svelte_meta && cur.__svelte_meta.loc) {
        var loc = cur.__svelte_meta.loc;
        return {
          framework: 'Svelte',
          file: loc.file || '',
          line: loc.line != null ? loc.line + 1 : null,
          component: loc.file ? loc.file.split(/[\\/]/).pop().replace(/\.svelte$/, '') : ''
        };
      }
      // Astro dev mode
      if (cur.getAttribute && cur.getAttribute('data-astro-source-file')) {
        var af = cur.getAttribute('data-astro-source-file');
        var al = cur.getAttribute('data-astro-source-loc') || '';
        return {
          framework: 'Astro',
          file: af,
          line: al ? parseInt(al.split(':')[0], 10) || null : null,
          component: af.split(/[\\/]/).pop()
        };
      }
      // Vue 3 dev mode
      if (cur.__vueParentComponent && cur.__vueParentComponent.type) {
        var vt = cur.__vueParentComponent.type;
        if (vt.__file || vt.__name || vt.name) {
          return {
            framework: 'Vue',
            file: vt.__file || '',
            line: null,
            component: vt.__name || vt.name || ''
          };
        }
      }
      // React 17/18/19 dev mode
      var keys = Object.keys(cur);
      for (var i = 0; i < keys.length; i++) {
        if (keys[i].startsWith('__reactFiber$') || keys[i].startsWith('__reactInternalInstance$')) {
          var fiber = cur[keys[i]];
          var hops = 0;
          var comp = '';
          while (fiber && hops < 12) {
            if (!comp && fiber.type && typeof fiber.type !== 'string') {
              comp = fiber.type.displayName || fiber.type.name || '';
            }
            if (fiber._debugSource && fiber._debugSource.fileName) {
              return {
                framework: 'React',
                file: fiber._debugSource.fileName,
                line: fiber._debugSource.lineNumber || null,
                component: comp || (fiber._debugOwner && fiber._debugOwner.type && (fiber._debugOwner.type.displayName || fiber._debugOwner.type.name)) || ''
              };
            }
            fiber = fiber.return;
            hops++;
          }
          if (comp) return { framework: 'React', file: '', line: null, component: comp };
        }
      }
    }
    return null;
  }

  function detectFramework() {
    if (document.querySelector('[data-astro-cid], [data-astro-source-file]')) return 'Astro';
    if (window.__NEXT_DATA__ || document.getElementById('__next')) return 'Next.js';
    if (document.querySelector('[class*="svelte-"]') || window.__svelte) return 'Svelte';
    if (window.__VUE__ || document.querySelector('[data-v-app]')) return 'Vue';
    var root = document.getElementById('root') || document.getElementById('app') || document.body;
    if (root && Object.keys(root).some(function (k) { return k.startsWith('__react'); })) return 'React';
    return 'HTML';
  }

  function hasDirectText(el) {
    if (!el || el.nodeType !== 1) return false;
    var tag = el.tagName.toLowerCase();
    if (/^(input|textarea|select|img|svg|canvas|video|audio|iframe|hr|br)$/.test(tag)) return false;
    var hasText = false;
    var hasComplexChild = false;
    for (var i = 0; i < el.childNodes.length; i++) {
      var n = el.childNodes[i];
      if (n.nodeType === 3 && n.textContent && n.textContent.trim().length > 0) hasText = true;
      if (n.nodeType === 1) {
        var ct = n.tagName.toLowerCase();
        if (!/^(span|strong|em|b|i|code|small|br|mark)$/.test(ct)) hasComplexChild = true;
      }
    }
    return hasText && !hasComplexChild;
  }

  function getBreadcrumb(el) {
    var items = [];
    var cur = el;
    var depth = 0;
    while (cur && cur.nodeType === 1 && cur !== document.documentElement && depth < 5) {
      items.unshift({ label: shortLabel(cur), depth: depth });
      if (cur === document.body) break;
      cur = cur.parentElement;
      depth++;
    }
    return items;
  }

  function inspectElement(el) {
    if (!el || el.nodeType !== 1) return null;
    var cs = window.getComputedStyle(el);
    var r = el.getBoundingClientRect();
    var fg = cssColorToHex(cs.color);
    var bg = cssColorToHex(cs.backgroundColor);
    var bc = cssColorToHex(cs.borderTopColor);
    var st = stateMap.get(el);
    var rawText = (el.textContent || '').trim().replace(/\s+/g, ' ');
    return {
      selector: buildSelector(el),
      label: shortLabel(el),
      tag: el.tagName.toLowerCase(),
      classes: cleanClasses(el),
      text: rawText.slice(0, 180),
      editableText: hasDirectText(el),
      rect: {
        x: Math.round(r.left),
        y: Math.round(r.top),
        width: Math.round(r.width),
        height: Math.round(r.height)
      },
      source: extractSource(el),
      breadcrumb: getBreadcrumb(el),
      patched: st ? Object.assign({}, st.patchedStyles) : {},
      origText: st && st.origText !== undefined ? st.origText : undefined,
      computed: {
        display: cs.display,
        flexDirection: cs.flexDirection,
        justifyContent: cs.justifyContent,
        alignItems: cs.alignItems,
        gap: cs.gap === 'normal' ? '0px' : cs.gap,
        paddingTop: cs.paddingTop,
        paddingRight: cs.paddingRight,
        paddingBottom: cs.paddingBottom,
        paddingLeft: cs.paddingLeft,
        marginTop: cs.marginTop,
        marginRight: cs.marginRight,
        marginBottom: cs.marginBottom,
        marginLeft: cs.marginLeft,
        fontSize: cs.fontSize,
        fontWeight: cs.fontWeight,
        lineHeight: cs.lineHeight,
        letterSpacing: cs.letterSpacing === 'normal' ? '0px' : cs.letterSpacing,
        textAlign: cs.textAlign,
        color: fg.hex,
        backgroundColor: bg.hex,
        backgroundAlpha: bg.alpha,
        borderRadius: cs.borderTopLeftRadius,
        borderWidth: cs.borderTopWidth,
        borderColor: bc.hex,
        opacity: cs.opacity,
        boxShadow: cs.boxShadow === 'none' ? 'none' : cs.boxShadow
      }
    };
  }

  // --- Overlay Positioning ---
  function positionChip(chip, rect, text) {
    chip.textContent = text;
    chip.style.display = 'block';
    var top = rect.top - 26;
    if (top < 6) top = rect.bottom + 6;
    if (top > window.innerHeight - 28) top = Math.max(6, rect.top + 6);
    var left = Math.max(6, Math.min(rect.left, window.innerWidth - 240));
    chip.style.top = top + 'px';
    chip.style.left = left + 'px';
  }

  function renderHover() {
    if (mode === 'interact' || !hoveredEl || hoveredEl === selectedEl || !document.contains(hoveredEl)) {
      hoverBox.style.display = 'none';
      hoverChip.style.display = 'none';
      return;
    }
    var r = hoveredEl.getBoundingClientRect();
    if (r.width === 0 && r.height === 0) {
      hoverBox.style.display = 'none';
      hoverChip.style.display = 'none';
      return;
    }
    hoverBox.style.display = 'block';
    hoverBox.style.left = r.left + 'px';
    hoverBox.style.top = r.top + 'px';
    hoverBox.style.width = r.width + 'px';
    hoverBox.style.height = r.height + 'px';
    var src = extractSource(hoveredEl);
    var hint = src && src.component ? ' · ' + src.component + (src.line ? ':' + src.line : '') : '';
    positionChip(hoverChip, r, shortLabel(hoveredEl) + ' · ' + Math.round(r.width) + '×' + Math.round(r.height) + hint);
  }

  function renderSelect() {
    if (mode === 'interact' || !selectedEl || !document.contains(selectedEl)) {
      selectBox.style.display = 'none';
      selectChip.style.display = 'none';
      marginGuide.style.display = 'none';
      paddingGuide.style.display = 'none';
      return;
    }
    var r = selectedEl.getBoundingClientRect();
    var cs = window.getComputedStyle(selectedEl);
    selectBox.style.display = 'block';
    selectBox.classList.toggle('editing', editingEl === selectedEl);
    selectBox.style.left = r.left + 'px';
    selectBox.style.top = r.top + 'px';
    selectBox.style.width = r.width + 'px';
    selectBox.style.height = r.height + 'px';

    // Padding guide (inside box)
    var pt = pxNum(cs.paddingTop), pr = pxNum(cs.paddingRight), pb = pxNum(cs.paddingBottom), pl = pxNum(cs.paddingLeft);
    if (pt > 0 || pr > 0 || pb > 0 || pl > 0) {
      paddingGuide.style.display = 'block';
      paddingGuide.style.left = r.left + 'px';
      paddingGuide.style.top = r.top + 'px';
      paddingGuide.style.width = r.width + 'px';
      paddingGuide.style.height = r.height + 'px';
      paddingGuide.style.borderWidth = pt + 'px ' + pr + 'px ' + pb + 'px ' + pl + 'px';
    } else {
      paddingGuide.style.display = 'none';
    }

    // Margin guide (outside box)
    var mt = Math.max(0, pxNum(cs.marginTop)), mr = Math.max(0, pxNum(cs.marginRight)), mb = Math.max(0, pxNum(cs.marginBottom)), ml = Math.max(0, pxNum(cs.marginLeft));
    if (mt > 0 || mr > 0 || mb > 0 || ml > 0) {
      marginGuide.style.display = 'block';
      marginGuide.style.left = (r.left - ml) + 'px';
      marginGuide.style.top = (r.top - mt) + 'px';
      marginGuide.style.width = (r.width + ml + mr) + 'px';
      marginGuide.style.height = (r.height + mt + mb) + 'px';
      marginGuide.style.borderWidth = mt + 'px ' + mr + 'px ' + mb + 'px ' + ml + 'px';
    } else {
      marginGuide.style.display = 'none';
    }

    var src = extractSource(selectedEl);
    var hint = src && src.component ? ' · ' + src.component + (src.line ? ':' + src.line : '') : '';
    positionChip(selectChip, r, shortLabel(selectedEl) + ' · ' + Math.round(r.width) + '×' + Math.round(r.height) + hint);
  }

  function renderPins() {
    while (pinsLayer.firstChild) pinsLayer.removeChild(pinsLayer.firstChild);
    if (!pins.length) return;
    var activeSel = selectedEl ? buildSelector(selectedEl) : '';
    pins.forEach(function (p) {
      var el = null;
      try { el = document.querySelector(p.selector); } catch (_) {}
      if (!el) return;
      var r = el.getBoundingClientRect();
      if (r.width === 0 && r.height === 0) return;
      if (r.bottom < -30 || r.top > window.innerHeight + 30) return;
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'pin' + (p.kind === 'edit' ? ' edit' : '') + (p.selector === activeSel ? ' active' : '');
      btn.textContent = String(p.index);
      btn.style.left = Math.max(14, Math.min(window.innerWidth - 14, r.right - 2)) + 'px';
      btn.style.top = Math.max(14, Math.min(window.innerHeight - 14, r.top + 2)) + 'px';
      btn.title = p.label || p.selector;
      btn.addEventListener('click', function (ev) {
        ev.preventDefault();
        ev.stopPropagation();
        selectElement(el, false);
        post('tofu:pinClick', { selector: p.selector });
      });
      pinsLayer.appendChild(btn);
    });
  }

  var rafPending = false;
  function scheduleRedraw() {
    if (rafPending) return;
    rafPending = true;
    requestAnimationFrame(function () {
      rafPending = false;
      renderHover();
      renderSelect();
      renderPins();
    });
  }

  function ensureState(el) {
    var st = stateMap.get(el);
    if (!st) {
      st = { origStyles: {}, patchedStyles: {} };
      stateMap.set(el, st);
    }
    return st;
  }

  function selectElement(el, openNote) {
    if (!el || isOverlayEl(el)) return;
    if (editingEl && editingEl !== el) finishInlineEdit(true);
    selectedEl = el;
    var info = inspectElement(el);
    scheduleRedraw();
    post('tofu:selected', { element: info, annotate: !!openNote });
  }

  // --- Inline text editing (Figma-style double click) ---
  function startInlineEdit(el) {
    if (!hasDirectText(el)) return;
    var st = ensureState(el);
    if (st.origText === undefined) st.origText = (el.textContent || '').trim();
    editingEl = el;
    el.setAttribute('contenteditable', 'true');
    el.style.outline = 'none';
    el.focus();
    try {
      var range = document.createRange();
      range.selectNodeContents(el);
      var sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    } catch (_) {}
    scheduleRedraw();
  }

  function finishInlineEdit(commit) {
    if (!editingEl) return;
    var el = editingEl;
    editingEl = null;
    el.removeAttribute('contenteditable');
    var st = stateMap.get(el);
    if (!commit && st && st.origText !== undefined) {
      el.textContent = st.origText;
    } else if (st) {
      var cur = (el.textContent || '').trim();
      if (cur !== st.origText) {
        st.textPatched = true;
        patchedEls.add(el);
        post('tofu:textChanged', {
          selector: buildSelector(el),
          from: st.origText,
          to: cur,
          element: inspectElement(el)
        });
      }
    }
    scheduleRedraw();
  }

  // --- DOM Event Handlers ---
  document.addEventListener('mousemove', function (e) {
    if (mode === 'interact' || editingEl) return;
    var el = document.elementFromPoint(e.clientX, e.clientY);
    if (!el || isOverlayEl(el) || el === document.body || el === document.documentElement) {
      if (hoveredEl) { hoveredEl = null; scheduleRedraw(); }
      return;
    }
    if (el !== hoveredEl) {
      hoveredEl = el;
      scheduleRedraw();
    }
  }, true);

  document.addEventListener('mouseleave', function () {
    if (hoveredEl) { hoveredEl = null; scheduleRedraw(); }
  });

  document.addEventListener('click', function (e) {
    if (mode === 'interact') return;
    if (editingEl && (e.target === editingEl || editingEl.contains(e.target))) return;
    if (isOverlayEl(e.target)) return;
    var el = document.elementFromPoint(e.clientX, e.clientY);
    if (!el || isOverlayEl(el) || el === document.documentElement) return;
    e.preventDefault();
    e.stopPropagation();
    e.stopImmediatePropagation();
    selectElement(el, mode === 'annotate');
  }, true);

  document.addEventListener('dblclick', function (e) {
    if (mode !== 'select') return;
    if (isOverlayEl(e.target)) return;
    var el = document.elementFromPoint(e.clientX, e.clientY);
    if (!el || isOverlayEl(el)) return;
    if (hasDirectText(el)) {
      e.preventDefault();
      e.stopPropagation();
      selectElement(el, false);
      startInlineEdit(el);
    }
  }, true);

  document.addEventListener('keydown', function (e) {
    if (editingEl) {
      if (e.key === 'Escape') {
        e.preventDefault();
        finishInlineEdit(false);
      } else if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        finishInlineEdit(true);
      }
      return;
    }
    if (mode === 'interact' || !selectedEl) return;
    if (e.key === 'Escape' || (e.altKey && e.key === 'ArrowUp')) {
      if (selectedEl.parentElement && selectedEl.parentElement !== document.documentElement) {
        e.preventDefault();
        selectElement(selectedEl.parentElement, false);
      }
    } else if (e.altKey && e.key === 'ArrowDown') {
      if (selectedEl.firstElementChild && !isOverlayEl(selectedEl.firstElementChild)) {
        e.preventDefault();
        selectElement(selectedEl.firstElementChild, false);
      }
    }
  }, true);

  document.addEventListener('focusout', function (e) {
    if (editingEl && e.target === editingEl) finishInlineEdit(true);
  }, true);

  window.addEventListener('scroll', scheduleRedraw, true);
  window.addEventListener('resize', scheduleRedraw);

  // --- Patching / Undo API ---
  function applyPatch(selector, styles, text) {
    var el = null;
    if (selectedEl && buildSelector(selectedEl) === selector) el = selectedEl;
    if (!el) {
      try { el = document.querySelector(selector); } catch (_) {}
    }
    if (!el) return;
    var st = ensureState(el);
    if (styles) {
      Object.keys(styles).forEach(function (k) {
        if (!(k in st.origStyles)) {
          st.origStyles[k] = el.style[k] || '';
        }
        var val = styles[k];
        if (val === null || val === undefined) {
          el.style[k] = st.origStyles[k];
          delete st.patchedStyles[k];
        } else {
          el.style[k] = val;
          st.patchedStyles[k] = val;
          patchedEls.add(el);
        }
      });
    }
    if (typeof text === 'string') {
      if (st.origText === undefined) st.origText = (el.textContent || '').trim();
      el.textContent = text;
      st.textPatched = text !== st.origText;
      if (st.textPatched) patchedEls.add(el);
    }
    scheduleRedraw();
    if (el === selectedEl) {
      post('tofu:selected', { element: inspectElement(el), annotate: false });
    }
  }

  function resetElement(selector, prop) {
    var el = null;
    if (selectedEl && buildSelector(selectedEl) === selector) el = selectedEl;
    if (!el) {
      try { el = document.querySelector(selector); } catch (_) {}
    }
    if (!el) return;
    var st = stateMap.get(el);
    if (!st) return;
    if (prop === '__text__') {
      if (st.origText !== undefined) {
        el.textContent = st.origText;
        st.textPatched = false;
      }
    } else if (prop) {
      if (prop in st.origStyles) {
        el.style[prop] = st.origStyles[prop];
        delete st.patchedStyles[prop];
      }
    } else {
      Object.keys(st.origStyles).forEach(function (k) {
        el.style[k] = st.origStyles[k];
      });
      if (st.origText !== undefined) el.textContent = st.origText;
      st.patchedStyles = {};
      st.textPatched = false;
      patchedEls.delete(el);
    }
    scheduleRedraw();
    if (el === selectedEl) {
      post('tofu:selected', { element: inspectElement(el), annotate: false });
    }
  }

  function resetAll() {
    patchedEls.forEach(function (el) {
      var st = stateMap.get(el);
      if (!st) return;
      Object.keys(st.origStyles).forEach(function (k) { el.style[k] = st.origStyles[k]; });
      if (st.origText !== undefined) el.textContent = st.origText;
      st.patchedStyles = {};
      st.textPatched = false;
    });
    patchedEls.clear();
    scheduleRedraw();
    if (selectedEl) {
      post('tofu:selected', { element: inspectElement(selectedEl), annotate: false });
    }
  }

  // --- Commands from Tofu Parent ---
  window.addEventListener('message', function (e) {
    var d = e.data;
    if (!d || !d.__tofu || d.nonce !== NONCE) return;
    switch (d.type) {
      case 'tofu:mode':
        mode = d.mode || 'select';
        if (mode === 'interact' && editingEl) finishInlineEdit(true);
        if (mode === 'interact') hoveredEl = null;
        scheduleRedraw();
        break;
      case 'tofu:patch':
        applyPatch(d.selector, d.styles, d.text);
        break;
      case 'tofu:reset':
        resetElement(d.selector, d.prop);
        break;
      case 'tofu:resetAll':
        resetAll();
        break;
      case 'tofu:setPins':
        pins = Array.isArray(d.pins) ? d.pins : [];
        scheduleRedraw();
        break;
      case 'tofu:selectBySelector':
        try {
          var target = document.querySelector(d.selector);
          if (target) {
            target.scrollIntoView({ behavior: 'smooth', block: 'center' });
            selectElement(target, false);
          }
        } catch (_) {}
        break;
      case 'tofu:selectAncestor':
        if (selectedEl && typeof d.depth === 'number') {
          var cur = selectedEl;
          for (var i = 0; i < d.depth && cur && cur.parentElement && cur.parentElement !== document.documentElement; i++) {
            cur = cur.parentElement;
          }
          if (cur) selectElement(cur, false);
        }
        break;
      case 'tofu:highlight':
        if (!d.selector) {
          hoveredEl = null;
        } else {
          try { hoveredEl = document.querySelector(d.selector); } catch (_) { hoveredEl = null; }
        }
        scheduleRedraw();
        break;
      case 'tofu:clearSelection':
        if (editingEl) finishInlineEdit(true);
        selectedEl = null;
        scheduleRedraw();
        break;
    }
  });

  function announceReady() {
    post('tofu:ready', {
      title: document.title || '',
      path: (window.__TOFU_VIRTUAL_PATH__ || location.pathname || '/'),
      framework: detectFramework(),
      viewport: { width: window.innerWidth, height: window.innerHeight }
    });
  }

  if (document.readyState === 'complete') {
    announceReady();
  } else {
    window.addEventListener('load', announceReady);
    document.addEventListener('DOMContentLoaded', announceReady);
  }
})();
