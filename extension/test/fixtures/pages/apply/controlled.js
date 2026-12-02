// Synthetic test helper: inputs whose value lives in a script's state, like a framework's
// controlled components. The state follows only input and change events; when a field loses focus
// (or the state re-renders), the field shows the state again. A value set without those events
// is lost, and the summary line shows what the "framework" holds. Fictional page only.
(() => {
  const state = {};
  const fields = [...document.querySelectorAll('[data-controlled]')];
  const summary = document.getElementById('state-summary');
  const render = () => {
    for (const el of fields) {
      if (el.type === 'radio' || el.type === 'checkbox') el.checked = (state[el.name] ?? []).includes(el.value);
      else el.value = state[el.name] ?? '';
    }
    if (summary !== null) summary.textContent = JSON.stringify(state);
  };
  for (const el of fields) {
    const update = () => {
      if (el.type === 'checkbox') {
        const set = new Set(state[el.name] ?? []);
        if (el.checked) set.add(el.value);
        else set.delete(el.value);
        state[el.name] = [...set];
      } else if (el.type === 'radio') {
        if (el.checked) state[el.name] = [el.value];
      } else {
        state[el.name] = el.value;
      }
      if (summary !== null) summary.textContent = JSON.stringify(state);
    };
    el.addEventListener('input', update);
    el.addEventListener('change', update);
    el.addEventListener('focusout', () => setTimeout(render, 0));
  }
  // Re-renders now and then, as frameworks do.
  setInterval(render, 400);
  render();
})();
