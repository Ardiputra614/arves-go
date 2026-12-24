/* ARVES GO realtime client. No build step, no library.
 *
 *   Arves.listen("orders", "created", data => console.log(data))
 *   Arves.presence("presence-room.1", { here: list => {}, join: m => {}, leave: m => {} })
 *   Arves.send("chat", { text: "halo" })
 *
 * Without JavaScript of your own:
 *   <tbody data-arves-channel="orders" data-arves-event="row" data-arves-swap="beforeend"></tbody>
 *   <div hx-get="/stats" hx-trigger="arves:created" data-arves-channel="orders"></div>
 *
 * The server route is /ws; change it with <meta name="arves-ws" content="/realtime/ws">.
 */
(function () {
  "use strict";
  var sockets = {};

  function url(channel) {
    var meta = document.querySelector('meta[name="arves-ws"]');
    var path = (meta && meta.content) || "/ws";
    var proto = location.protocol === "https:" ? "wss://" : "ws://";
    var sep = path.indexOf("?") < 0 ? "?" : "&";
    return proto + location.host + path + sep + "channel=" + encodeURIComponent(channel);
  }

  function socket(channel) {
    var s = sockets[channel];
    if (s) return s;
    s = sockets[channel] = { handlers: [], ws: null, wait: 1000, closed: false, queue: [] };
    function open() {
      var ws = new WebSocket(url(channel));
      s.ws = ws;
      ws.onopen = function () {
        s.wait = 1000;
        while (s.queue.length) ws.send(s.queue.shift());
      };
      ws.onmessage = function (e) {
        var msg;
        try { msg = JSON.parse(e.data); } catch (err) { return; }
        s.handlers.slice().forEach(function (h) {
          if (h.event === "*" || h.event === msg.event) h.fn(msg.data, msg.event);
        });
      };
      ws.onclose = function () {
        if (s.closed) return;
        setTimeout(open, s.wait); // the server restarted or the network dropped
        s.wait = Math.min(s.wait * 2, 30000);
      };
    }
    open();
    return s;
  }

  function listen(channel, event, fn) {
    var s = socket(channel);
    var h = { event: event, fn: fn };
    s.handlers.push(h);
    return function stop() {
      s.handlers = s.handlers.filter(function (x) { return x !== h; });
      if (!s.handlers.length) {
        s.closed = true;
        if (s.ws) s.ws.close();
        delete sockets[channel];
      }
    };
  }

  function presence(channel, on) {
    on = on || {};
    return listen(channel, "*", function (data, event) {
      if (event === "presence:here" && on.here) on.here(data);
      if (event === "presence:join" && on.join) on.join(data);
      if (event === "presence:leave" && on.leave) on.leave(data);
    });
  }

  function send(channel, data) {
    var s = socket(channel);
    var text = typeof data === "string" ? data : JSON.stringify(data);
    if (s.ws && s.ws.readyState === 1) s.ws.send(text);
    else s.queue.push(text);
  }

  var swaps = { beforeend: 1, afterbegin: 1, beforebegin: 1, afterend: 1 };

  function bind(el) {
    if (el.__arves) return;
    el.__arves = true;
    var want = el.getAttribute("data-arves-event") || "*";
    el.__arvesStop = listen(el.getAttribute("data-arves-channel"), want, function (data, event) {
      el.dispatchEvent(new CustomEvent("arves:" + event, { detail: data, bubbles: true }));
      var how = el.getAttribute("data-arves-swap");
      if (!how || typeof data !== "string") return;
      if (swaps[how]) el.insertAdjacentHTML(how, data);
      else if (how === "innerHTML") el.innerHTML = data;
      else if (how === "outerHTML") el.outerHTML = data;
      if (window.htmx && el.isConnected) window.htmx.process(el);
    });
  }

  function scan(root) {
    if (root.matches && root.matches("[data-arves-channel]")) bind(root);
    if (root.querySelectorAll) root.querySelectorAll("[data-arves-channel]").forEach(bind);
  }

  // {{arves_navigate}} replaces the body: stop listening for the old one.
  document.addEventListener("arvesnav:before-swap", function () {
    document.body.querySelectorAll("[data-arves-channel]").forEach(function (el) {
      if (el.__arvesStop) el.__arvesStop();
      el.__arves = false;
    });
  });

  document.addEventListener("DOMContentLoaded", function () {
    scan(document);
    new MutationObserver(function (list) {
      list.forEach(function (m) { m.addedNodes.forEach(scan); });
    }).observe(document.documentElement, { childList: true, subtree: true });
  });

  window.Arves = { listen: listen, presence: presence, send: send };
})();
