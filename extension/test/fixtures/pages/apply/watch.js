// Synthetic test helper (browser tests): records on the page whether a form was submitted or a
// submit/next control clicked by a script. The autofill must never do either; the tests read the
// data-submitted / data-clicked attributes of <html>. Fictional pages only.
(() => {
  const root = document.documentElement;
  document.addEventListener('submit', (event) => {
    root.dataset.submitted = 'yes';
    // A submission would leave the page; the tests want to see it, not lose it.
    event.preventDefault();
  });
  document.addEventListener(
    'click',
    (event) => {
      const target = event.composedPath()[0];
      if (!(target instanceof Element)) return;
      const control = target.closest('button[type="submit"], input[type="submit"], [data-automation-id="bottom-navigation-next-button"], [data-watch="navigation"]');
      // The tests' own clicks are trusted; a script's are not.
      if (control !== null && !event.isTrusted) root.dataset.clicked = control.textContent.trim() || 'control';
    },
    true,
  );
})();
