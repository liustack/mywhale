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
})();
