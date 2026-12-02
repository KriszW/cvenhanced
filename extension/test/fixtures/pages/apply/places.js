// Synthetic test helper: a location box that suggests places as one types (role="combobox" with a
// listbox), like the location fields of hosted application forms. Fictional data.
(() => {
  const PLACES = ['Budapest, Hungary', 'Debrecen, Hungary', 'Berlin, Germany', 'Vienna, Austria', 'Lisbon, Portugal'];
  for (const input of document.querySelectorAll('input[data-places]')) {
    const list = document.getElementById(input.getAttribute('aria-controls'));
    const close = () => {
      list.hidden = true;
      input.setAttribute('aria-expanded', 'false');
    };
    const show = () => {
      const typed = input.value.trim().toLowerCase();
      list.replaceChildren();
      if (typed === '') return close();
      for (const place of PLACES.filter((p) => p.toLowerCase().includes(typed))) {
        const option = document.createElement('li');
        option.setAttribute('role', 'option');
        option.textContent = place;
        option.addEventListener('mousedown', (event) => event.preventDefault());
        option.addEventListener('click', () => {
          input.value = place;
          input.dataset.chosen = place;
          close();
        });
        list.append(option);
      }
      list.hidden = list.children.length === 0;
      input.setAttribute('aria-expanded', String(!list.hidden));
    };
    // Suggestions arrive a moment after typing, as from a server.
    input.addEventListener('input', () => setTimeout(show, 150));
    input.addEventListener('keydown', (event) => {
      if (event.key === 'Escape') close();
    });
  }
})();
