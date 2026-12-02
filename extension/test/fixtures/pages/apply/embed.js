// Synthetic test helper: puts the embedded application form into an iframe from the origin given
// as ?frame= (only a local test server: localhost or 127.0.0.1).
(() => {
  const frame = new URLSearchParams(location.search).get('frame') ?? '';
  if (!/^http:\/\/(localhost|127\.0\.0\.1):\d+$/.test(frame)) return;
  const iframe = document.createElement('iframe');
  iframe.src = `${frame}/apply/embedded-form.html`;
  iframe.title = 'Application form';
  iframe.width = '640';
  iframe.height = '560';
  document.getElementById('form-slot').append(iframe);
})();
