(() => {
  // The frames that the system lets the page draw.
  const next = requestAnimationFrame.bind(window);
  let n = 0;
  const frame = () => { n++; next(frame); };
  next(frame);
  Object.defineProperty(window, Symbol.for("mywhale.frames"), { get: () => n });

  // Muting a page does not keep it from speaking.
  if (window.SpeechSynthesis) SpeechSynthesis.prototype.speak = function () {};

  // Escape and Cmd+W leave the page, whatever it does with keys: it never hears
  // of them, so WebKit gives them to the app as keys nobody wanted.
  addEventListener("keydown", (e) => {
    if (e.key === "Escape" || (e.metaKey && (e.key === "w" || e.code === "KeyW"))) e.stopImmediatePropagation();
  }, true);

  // What the page wants from outside where WebKit stops it and tells nobody: in
  // workers, <object>, <embed>, ping and preconnect.
  const list = new Set();
  const note = (address, base) => {
    try {
      const u = new URL(address, base);
      if (!["mywhale-page:", "blob:", "data:", "about:", "javascript:"].includes(u.protocol) && list.size < 20) list.add(u.href);
    } catch {}
  };
  const places = 'object[data], embed[src], a[ping], area[ping], link[rel~="preconnect" i][href], link[rel~="dns-prefetch" i][href]';
  const all = () => {
    for (const e of document.querySelectorAll(places)) {
      for (const a of (e.getAttribute("ping") ?? e.getAttribute("data") ?? e.getAttribute("src") ?? e.getAttribute("href")).split(/\s+/)) note(a, e.baseURI);
    }
    const out = [...list];
    for (let i = 0; i < frames.length; i++) {
      try { out.push(...frames[i][Symbol.for("mywhale.wanted")]); } catch {}
    }
    return out;
  };
  Object.defineProperty(window, Symbol.for("mywhale.wanted"), { get: all });

  // A worker made from text, the only kind there may be, gets a line before its
  // own that says what it asks for.
  const inside = (name) => {
    const told = new BroadcastChannel(name);
    const tell = (a) => { try { told.postMessage(String((a && a.url) || a)); } catch {} };
    for (const f of ["fetch", "importScripts", "WebSocket", "EventSource"]) {
      const real = self[f];
      if (real) self[f] = new Proxy(real, {
        apply: (to, me, args) => { f === "importScripts" ? args.forEach(tell) : tell(args[0]); return Reflect.apply(to, self, args); },
        construct: (to, args, as) => { tell(args[0]); return Reflect.construct(to, args, as); },
      });
    }
    const open = XMLHttpRequest.prototype.open;
    XMLHttpRequest.prototype.open = function (how, where, ...rest) { tell(where); return open.call(this, how, where, ...rest); };
  };
  const Real = window.Worker;
  if (!Real) return;
  const name = "mywhale." + Math.random();
  const blob = URL.createObjectURL.bind(URL);
  let heard;
  window.Worker = new Proxy(Real, {
    construct: (to, [address, ...rest], as) => {
      try {
        if (new URL(address, document.baseURI).protocol === "blob:") {
          if (!heard) {
            heard = new BroadcastChannel(name);
            heard.onmessage = (e) => note(e.data);
          }
          const r = new XMLHttpRequest();
          r.open("GET", address, false);
          r.send();
          address = blob(new Blob([`(${inside})(${JSON.stringify(name)});`, r.responseText], { type: "text/javascript" }));
        }
      } catch {}
      return Reflect.construct(to, [address, ...rest], as);
    },
  });
})();
