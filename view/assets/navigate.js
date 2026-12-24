/* ARVES GO navigasi: pindah halaman terasa seperti aplikasi (SPA), padahal
 * server tetap mengirim HTML lengkap. SEO, link yang dibuka langsung dan
 * pengunjung tanpa JavaScript tidak berubah.
 *
 * Pasang di <head> layout:  {{arves_navigate}}
 *
 * Yang dipindah tanpa muat ulang: klik link dan form GET di situs sendiri.
 * Yang tetap muat ulang penuh seperti biasa: form POST (login, checkout,
 * CSRF dan pengalihan ke pembayaran tidak berubah), link ke situs lain,
 * target="_blank", download, berkas (.pdf, .png, ...), halaman dengan layout
 * atau aset lain, halaman dengan <script> di body, dan data-nav="off".
 *
 * Script aplikasi yang memasang sesuatu per halaman memakai dua event:
 *   document.addEventListener("arvesnav:before-swap", bersihkan)  // timer, SSE
 *   document.addEventListener("arvesnav:load", pasang)            // body baru
 */
(function () {
  "use strict";
  if (window.ArvesNavigate || !window.fetch || !window.DOMParser || !history.pushState) return;
  window.ArvesNavigate = true;

  // Bagian <head> yang berbeda antar halaman.
  var HEAD = 'title, meta[name], meta[property], meta[itemprop], link[rel="canonical"], ' +
    'link[rel="alternate"], link[rel="prev"], link[rel="next"], script[type="application/ld+json"]';
  var mine = assets(document);          // aset halaman yang dimuat penuh
  var stay = hasScript(document.body);  // halaman ber-script (iklan dll) tidak ditukar
  var current = pathOf(location);       // alamat halaman yang sedang tampil
  var controller = null, bar = null, live = null, hide = 0, trickle = 0, saver = 0;

  function each(list, fn) { Array.prototype.forEach.call(list, fn); }
  function pathOf(u) { return u.pathname + u.search; }

  function assets(doc) {
    return Array.prototype.map.call(doc.querySelectorAll('head script[src], head link[rel="stylesheet"]'), function (el) {
      return new URL(el.getAttribute("src") || el.getAttribute("href"), location.href).href;
    }).sort().join("\n");
  }

  function hasScript(body) {
    return Array.prototype.some.call(body.querySelectorAll("script"), function (s) {
      var type = (s.getAttribute("type") || "").trim().toLowerCase();
      return type === "" || type === "module" || type === "importmap" || /(java|ecma)script/.test(type);
    });
  }

  function off(el) { return !!(el && el.closest('[data-nav="off"]')); }
  function sameSite(url) { return url.origin === location.origin && /^https?:$/.test(url.protocol); }

  function emit(name, url) {
    document.dispatchEvent(new CustomEvent(name, { detail: { url: url.href } }));
  }

  // ---- garis loading di atas ----
  function progress(on) {
    if (!bar) {
      bar = document.createElement("div");
      bar.id = "arves-bar";
      bar.setAttribute("aria-hidden", "true");
      document.documentElement.appendChild(bar);
    }
    clearTimeout(hide);
    clearInterval(trickle);
    if (on) {
      var width = 15;
      bar.style.width = width + "%";
      bar.style.opacity = "1";
      trickle = setInterval(function () { width += (90 - width) * 0.15; bar.style.width = width + "%"; }, 300);
      hide = setTimeout(function () { progress(false); }, 30000);
    } else if (bar.style.opacity === "1") {
      bar.style.width = "100%";
      hide = setTimeout(function () { bar.style.opacity = "0"; bar.style.width = "0"; }, 250);
    }
  }

  // Judul baru dibacakan pembaca layar, seperti saat halaman dimuat penuh.
  function announce() {
    if (!live) {
      live = document.createElement("div");
      live.id = "arves-announce";
      live.setAttribute("aria-live", "assertive");
      live.setAttribute("aria-atomic", "true");
      document.documentElement.appendChild(live);
    }
    live.textContent = document.title;
  }

  // Muat penuh seperti tanpa script ini.
  function full(url, how) {
    if (how.pop) location.reload();
    else location.assign(url.href);
  }

  function abort() {
    if (controller) controller.abort();
    controller = null;
  }

  function visit(url, how) {
    if (stay) { full(url, how); return; }
    abort();
    var own = controller = new AbortController();
    progress(true);
    fetch(url.href, { credentials: "same-origin", headers: { Accept: "text/html,application/xhtml+xml" }, signal: own.signal })
      .then(function (res) {
        var type = res.headers.get("Content-Type") || "";
        var file = /attachment/i.test(res.headers.get("Content-Disposition") || "");
        if (!/^text\/html/i.test(type) || file) throw new Error("not a page");
        return res.text().then(function (html) {
          if (own !== controller) return;  // sudah ada klik yang lebih baru
          var final = new URL(res.url || url.href, location.href);
          if (!final.hash) final.hash = url.hash;
          var doc = new DOMParser().parseFromString(html, "text/html");
          if (!fits(doc)) { full(final, how); return; }
          show(doc, final, how);
        });
      })
      .catch(function () {
        // Gagal, pengalihan ke situs lain, atau bukan halaman: biar browser.
        if (own === controller) full(url, how);
      });
  }

  function fits(doc) {
    return !!doc.body && !doc.querySelector('meta[name="arves-nav"][content="off"]') &&
      assets(doc) === mine && !hasScript(doc.body);
  }

  function show(doc, url, how) {
    function swap() {
      controller = null;
      emit("arvesnav:before-swap", url);
      if (!how.pop) {
        savePosition();
        history.scrollRestoration = "manual";
        // Alamat yang sama (klik menu halaman ini) tidak menambah riwayat.
        history[url.href === location.href ? "replaceState" : "pushState"]({ arves: true }, "", url.href);
      }
      current = pathOf(url);
      each(document.head.querySelectorAll(HEAD), function (el) { el.remove(); });
      each(doc.head.querySelectorAll(HEAD), function (el) { document.head.appendChild(document.importNode(el, true)); });
      // DOMParser membaca isi <noscript> sebagai elemen biasa; buang.
      each(doc.body.querySelectorAll("noscript"), function (el) { el.remove(); });
      var body = document.adoptNode(doc.body);
      document.body.replaceWith(body);
      position(url, how.state);
      var focus = body.querySelector("[autofocus]");
      if (focus) focus.focus();
      if (window.htmx) window.htmx.process(body);
      announce();
      progress(false);
      emit("arvesnav:load", url);
    }
    if (!document.startViewTransition || matchMedia("(prefers-reduced-motion: reduce)").matches) {
      swap();
      return;
    }
    var transition = document.startViewTransition(swap);
    transition.ready.catch(function () {});  // tab tersembunyi: tanpa animasi
    transition.updateCallbackDone.catch(function () { location.reload(); });
  }

  // ---- posisi gulir ----
  function savePosition() {
    // Hanya kalau alamat masih milik halaman yang tampil.
    if (pathOf(location) !== current) return;
    var state = history.state && typeof history.state === "object" ? history.state : {};
    history.replaceState(Object.assign({}, state, { arves: true, x: window.scrollX, y: window.scrollY }), "");
  }

  function position(url, state) {
    var target = null;
    if (!state && url.hash.length > 1) {
      var id = url.hash.slice(1);
      try { id = decodeURIComponent(id); } catch (err) { /* pakai apa adanya */ }
      target = document.getElementById(id);
    }
    if (target) target.scrollIntoView();
    else window.scrollTo({ left: (state && state.x) || 0, top: (state && state.y) || 0, behavior: "instant" });
  }

  // ---- klik, form dan tombol kembali ----
  window.addEventListener("click", function (e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    var a = e.target.closest && e.target.closest("a[href]");
    if (!a || off(a) || a.hasAttribute("download")) return;
    var target = a.getAttribute("target");
    if (target && target !== "_self") return;
    if (/(^|\s)external(\s|$)/.test(a.getAttribute("rel") || "")) return;
    var href = a.getAttribute("href");
    if (href.charAt(0) === "#") return;
    var url = new URL(href, document.baseURI);
    if (!sameSite(url)) return;
    if (url.hash && pathOf(url) === pathOf(location)) return;      // bagian lain halaman ini
    if (/\.(?!html?$)[a-z0-9]{1,8}$/i.test(url.pathname)) return;  // berkas
    e.preventDefault();
    visit(url, {});
  });

  window.addEventListener("submit", function (e) {
    if (e.defaultPrevented) return;
    var form = e.target, button = e.submitter;
    var attr = function (name) {
      return (button && button.getAttribute("form" + name)) || form.getAttribute(name) || "";
    };
    if ((attr("target") || "_self") !== "_self" || off(form) || off(button)) return;
    var method = (attr("method") || "get").toLowerCase();
    if (method === "dialog") return;
    var url = new URL(attr("action") || location.href, document.baseURI);
    if (method !== "get" || !sameSite(url)) {
      // Dikirim browser seperti biasa; cukup tampilkan garis loading.
      abort();
      progress(true);
      return;
    }
    var data = new FormData(form);
    if (button && button.name) data.append(button.name, button.value);
    url.search = new URLSearchParams(data).toString();
    e.preventDefault();
    visit(url, {});
  });

  window.addEventListener("popstate", function () {
    if (pathOf(location) === current) {
      // Hanya pindah bagian (#) di halaman yang sama.
      abort();
      progress(false);
      var s = history.state;
      if (s && s.arves && typeof s.y === "number") window.scrollTo({ left: s.x, top: s.y, behavior: "instant" });
      return;
    }
    visit(new URL(location.href), { pop: true, state: history.state || { x: 0, y: 0 } });
  });

  window.addEventListener("scroll", function () {
    if (saver) return;
    saver = setTimeout(function () { saver = 0; savePosition(); }, 500);
  }, { passive: true });

  // Kembali dari situs lain lewat cache browser: garis loading jangan tersisa.
  window.addEventListener("pageshow", function (e) { if (e.persisted) progress(false); });

  // Muat ulang pada halaman yang posisinya kita simpan sendiri.
  var saved = history.state;
  var nav = window.performance && performance.getEntriesByType && performance.getEntriesByType("navigation")[0];
  if (saved && saved.arves && typeof saved.y === "number" && history.scrollRestoration === "manual" &&
      nav && (nav.type === "reload" || nav.type === "back_forward")) {
    window.addEventListener("load", function () { window.scrollTo({ left: saved.x, top: saved.y, behavior: "instant" }); });
  }
})();
