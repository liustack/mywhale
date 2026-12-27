async page => {
  // The user is to see the button they are asked about, wherever on the page it is.
  const [ref] = REFS;
  if (ref) await page.locator('aria-ref=' + ref).scrollIntoViewIfNeeded({ timeout: 2000 }).catch(() => {});
  const shot = await page.screenshot({ type: 'jpeg', quality: 70, scale: 'css', timeout: 5000 });
  return shot.toString('base64');
}
