async page => {
  // Only what Playwright looks up in its own world is used here: getAttribute,
  // count, inputValue and the like. evaluate would run among the scripts of the
  // page, and ariaSnapshot would make the numbers of the last snapshot void.
  const names = ['type', 'autocomplete', 'name', 'id', 'placeholder', 'aria-label', 'role', 'href', 'download', 'contenteditable', 'value', 'title', 'alt'];
  const tags = ['a', 'button', 'input', 'select', 'textarea', 'option', 'summary', 'label', 'area'];
  const near = 'xpath=ancestor-or-self::*[self::a[@href] or self::area or self::button or self::input or self::select or self::textarea or self::option or self::summary or self::label or @role or @onclick or @contenteditable][1]';
  const quick = { timeout: 2000 };
  const attrsOf = async el => {
    const attrs = {};
    for (const n of names) {
      const v = await el.getAttribute(n, quick);
      if (v !== null) attrs[n] = v;
    }
    return attrs;
  };
  const about = async at => {
    if (await at.count() !== 1) return { Tag: '' };
    const el = at.locator(near);
    if (await el.count() !== 1) return { Tag: '' };
    let tag = 'other';
    for (const t of tags) if (await el.locator('xpath=self::' + t).count()) tag = t;
    const handle = await el.elementHandle(quick);
    const frame = await handle.ownerFrame();
    const attrs = await attrsOf(el);
    let words = attrs['aria-label'] || '';
    if (!words && !['input', 'select', 'textarea'].includes(tag)) words = await el.innerText(quick);
    if (!words) words = (tag === 'input' && ['submit', 'button', 'reset'].includes((attrs.type || '').toLowerCase()) && attrs.value) || attrs.title || attrs.alt || '';
    return { Tag: tag, Attrs: attrs, Words: words.trim().replace(/\s+/g, ' ').slice(0, 200), Frame: frame ? frame.url() : '' };
  };
  const out = { URL: page.url(), Controls: [], Focus: null, Fields: [] };
  for (const ref of REFS) out.Controls.push(await about(page.locator('aria-ref=' + ref)));
  const fields = ['type', 'autocomplete', 'name', 'id', 'placeholder', 'aria-label'].map(a => `input[${a}]`).join(',');
  for (const frame of page.frames()) {
    const focus = frame.locator('*:focus');
    if (await focus.count() === 1 && !await focus.locator('xpath=self::iframe').count()) out.Focus = await about(focus);
    const all = frame.locator(fields);
    const n = Math.min(await all.count(), 200);
    for (let i = 0; i < n; i++) {
      const el = all.nth(i);
      const attrs = {};
      for (const a of ['type', 'autocomplete', 'name', 'id', 'placeholder', 'aria-label']) {
        const v = await el.getAttribute(a, quick);
        if (v !== null) attrs[a] = v;
      }
      if (['hidden', 'checkbox', 'radio', 'submit', 'button', 'reset', 'image', 'file'].includes((attrs.type || '').toLowerCase())) continue;
      out.Fields.push({ Attrs: attrs, Value: await el.inputValue(quick), Shown: await el.isVisible() });
    }
  }
  return out;
}
