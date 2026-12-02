// Prevents navigation on the synthetic newsletter form so the test can stay on the listing page.
(() => {
  const form = document.getElementById('newsletter_form');
  const status = document.getElementById('newsletter-status');
  form?.addEventListener('submit', (event) => {
    event.preventDefault();
    if (status !== null) status.textContent = 'Subscribed.';
  });
})();
