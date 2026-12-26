// ARVES Panel behaviour: sidebar, theme, accent, command palette (Ctrl+K),
// toasts, row menus, bulk select and confirm before deleting.
(() => {
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const root = document.documentElement;
  const store = (k, v) => { try { if (v === undefined) return localStorage.getItem(k); localStorage.setItem(k, v); } catch (_) {} };

  // theme and accent, remembered in this browser
  // data-theme on <html> fixes the theme, for a layout that has only one.
  const dark = root.dataset.theme || store("arvesTheme");
  root.classList.toggle("dark", dark ? dark === "dark" : matchMedia("(prefers-color-scheme: dark)").matches);
  const acc = store("arvesAccent");
  if (acc) root.dataset.accent = acc;

  document.addEventListener("DOMContentLoaded", () => {
    $("#theme")?.addEventListener("click", () => {
      const d = !root.classList.contains("dark");
      root.classList.toggle("dark", d);
      store("arvesTheme", d ? "dark" : "light");
    });
    $$("[data-acc]").forEach((b) => b.addEventListener("click", () => {
      root.dataset.accent = b.dataset.acc;
      store("arvesAccent", b.dataset.acc);
    }));

    // sidebar
    if (store("arvesMini") === "1") document.body.classList.add("mini");
    $("#mini")?.addEventListener("click", () => {
      document.body.classList.toggle("mini");
      store("arvesMini", document.body.classList.contains("mini") ? "1" : "0");
    });
    $("#menu")?.addEventListener("click", () => document.body.classList.add("open"));
    $("#shade")?.addEventListener("click", () => document.body.classList.remove("open"));

    // toasts
    const box = $("#toasts");
    const toast = (msg) => {
      const t = document.createElement("div");
      t.className = "toast";
      t.innerHTML = '<span class="chip"></span><span></span>';
      t.children[1].textContent = msg;
      t.children[0].innerHTML = '<svg class="ic" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M20 6 9 17l-5-5"/></svg>';
      box.append(t);
      setTimeout(() => t.remove(), 4500);
    };
    if (box?.dataset.toast) toast(box.dataset.toast);

    // row menus
    document.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-menu]");
      $$(".menu").forEach((m) => { if (!btn || m !== btn.nextElementSibling) m.hidden = true; });
      if (btn) btn.nextElementSibling.hidden = !btn.nextElementSibling.hidden;
    });

    // confirm before destructive actions
    document.addEventListener("click", (e) => {
      const b = e.target.closest("[data-confirm]");
      if (b && !confirm(b.dataset.confirm)) e.preventDefault();
    });

    // filters apply on change
    $$("select[data-auto]").forEach((s) => s.addEventListener("change", () => s.form.submit()));

    // bulk select
    const all = $("#checkAll"), bar = $("#bulkBar"), n = $("#bulkN");
    const sync = () => {
      const c = $$(".rowcb:checked").length;
      if (bar) { bar.hidden = c === 0; n.textContent = c + " dipilih"; }
    };
    all?.addEventListener("change", () => { $$(".rowcb").forEach((cb) => (cb.checked = all.checked)); sync(); });
    $$(".rowcb").forEach((cb) => cb.addEventListener("change", sync));

    // command palette
    const cmd = $("#cmd"), input = $("#cmdIn"), items = $$("#cmdList a");
    if (!cmd) return; // a layout of your own may leave the palette out
    let sel = 0;
    const visible = () => items.filter((a) => !a.parentElement.hidden);
    const draw = () => {
      const q = input.value.toLowerCase();
      items.forEach((a) => (a.parentElement.hidden = !a.textContent.toLowerCase().includes(q)));
      const v = visible();
      sel = Math.min(sel, Math.max(v.length - 1, 0));
      items.forEach((a) => a.classList.remove("sel"));
      v[sel]?.classList.add("sel");
    };
    const open = () => { cmd.hidden = false; input.value = ""; sel = 0; draw(); input.focus(); };
    const close = () => (cmd.hidden = true);
    $("#cmdBtn")?.addEventListener("click", open);
    $("[data-close]", cmd)?.addEventListener("click", close);
    input?.addEventListener("input", () => { sel = 0; draw(); });
    addEventListener("keydown", (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") { e.preventDefault(); cmd.hidden ? open() : close(); return; }
      if (cmd.hidden) return;
      const v = visible();
      if (e.key === "Escape") close();
      if (e.key === "ArrowDown") { sel = (sel + 1) % Math.max(v.length, 1); draw(); e.preventDefault(); }
      if (e.key === "ArrowUp") { sel = (sel - 1 + v.length) % Math.max(v.length, 1); draw(); e.preventDefault(); }
      if (e.key === "Enter" && v[sel]) location.href = v[sel].href;
    });
  });
})();
