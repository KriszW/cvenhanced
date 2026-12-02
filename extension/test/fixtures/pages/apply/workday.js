// Synthetic test helper: web components in the style of Workday's application wizard. Each field
// is a custom element with an open shadow root holding the real control; its question is a label
// in the light DOM of a `data-automation-id="formField-…"` container. Dropdowns are buttons that
// open a listbox; the upload is a hidden file input behind a "Select files" label. The wizard
// shows one step at a time ("Next" is a button of type "button"). Fictional page only.
(() => {
  const css = (text) => {
    const style = document.createElement('style');
    style.textContent = text;
    return style;
  };

  class TextInput extends HTMLElement {
    connectedCallback() {
      if (this.shadowRoot) return;
      const root = this.attachShadow({ mode: 'open' });
      const control = document.createElement(this.getAttribute('multiline') === '' ? 'textarea' : 'input');
      if (control instanceof HTMLInputElement) control.type = this.getAttribute('type') ?? 'text';
      control.setAttribute('data-automation-id', this.getAttribute('automation') ?? '');
      if (this.hasAttribute('required')) control.setAttribute('aria-required', 'true');
      root.append(css('input, textarea { width: 20em; }'), control);
    }
  }

  class Dropdown extends HTMLElement {
    connectedCallback() {
      if (this.shadowRoot) return;
      const root = this.attachShadow({ mode: 'open' });
      const button = document.createElement('button');
      button.type = 'button';
      button.setAttribute('aria-haspopup', 'listbox');
      button.setAttribute('aria-expanded', 'false');
      button.setAttribute('aria-controls', 'options');
      button.setAttribute('data-automation-id', this.getAttribute('automation') ?? '');
      if (this.hasAttribute('required')) button.setAttribute('aria-required', 'true');
      button.textContent = 'Select One';
      const list = document.createElement('ul');
      list.id = 'options';
      list.setAttribute('role', 'listbox');
      list.hidden = true;
      for (const label of (this.getAttribute('options') ?? '').split('|')) {
        const option = document.createElement('li');
        option.setAttribute('role', 'option');
        option.setAttribute('aria-selected', 'false');
        option.textContent = label;
        option.addEventListener('click', () => {
          for (const other of list.children) other.setAttribute('aria-selected', 'false');
          option.setAttribute('aria-selected', 'true');
          button.textContent = label;
          this.dataset.value = label;
          list.hidden = true;
          button.setAttribute('aria-expanded', 'false');
        });
        list.append(option);
      }
      button.addEventListener('click', () => {
        list.hidden = !list.hidden;
        button.setAttribute('aria-expanded', String(!list.hidden));
      });
      root.append(css('[role="listbox"] { list-style: none; border: 1px solid; padding: 0; }'), button, list);
    }
  }

  class FileUpload extends HTMLElement {
    connectedCallback() {
      if (this.shadowRoot) return;
      const root = this.attachShadow({ mode: 'open' });
      const zone = document.createElement('div');
      zone.className = 'drop';
      const label = document.createElement('label');
      label.htmlFor = 'file';
      label.textContent = 'Select files';
      const input = document.createElement('input');
      input.id = 'file';
      input.type = 'file';
      input.accept = '.pdf,.docx';
      input.setAttribute('data-automation-id', 'file-upload-input-ref');
      input.style.display = 'none';
      const status = document.createElement('p');
      status.setAttribute('data-automation-id', 'file-upload-status');
      input.addEventListener('change', () => {
        status.textContent = input.files.length > 0 ? `Uploaded: ${input.files[0].name}` : '';
      });
      zone.append('Drop files here or ', label, input, status);
      root.append(css('.drop { border: 2px dashed; padding: 12px; }'), zone);
    }
  }

  customElements.define('wd-text-input', TextInput);
  customElements.define('wd-dropdown', Dropdown);
  customElements.define('wd-file-upload', FileUpload);

  const steps = [...document.querySelectorAll('[data-step]')];
  let current = 0;
  const show = () => {
    steps.forEach((step, i) => {
      step.hidden = i !== current;
    });
    document.getElementById('step-title').textContent = steps[current].getAttribute('data-title');
  };
  document.querySelector('[data-automation-id="bottom-navigation-next-button"]').addEventListener('click', () => {
    if (current < steps.length - 1) current++;
    show();
  });
  show();
})();
