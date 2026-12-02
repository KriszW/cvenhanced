import { describe, expect, it } from 'vitest';
import { parse } from '../../test/helpers';
import { readPageText } from './pagetext';

describe('readPageText', () => {
  it('reads the main content, not the navigation, scripts or hidden parts', () => {
    const doc = parse(`<!doctype html><html lang="hu"><head><title> Backend fejlesztő – Példa Kft. </title></head><body>
      <nav>Home · Jobs · About</nav>
      <main>
        <h1>Backend fejlesztő</h1>
        <p>${'Go és PostgreSQL szolgáltatásokat építünk. '.repeat(8)}</p>
        <h2>Elvárások</h2><ul><li>Go</li><li>PostgreSQL</li></ul>
        <div hidden>Cookie banner text</div>
        <script>window.secret = 1</script>
      </main>
      <footer>© Példa Kft.</footer>
    </body></html>`);
    const page = readPageText(doc);
    expect(page.title).toBe('Backend fejlesztő – Példa Kft.');
    expect(page.lang).toBe('hu');
    expect(page.text).toContain('Backend fejlesztő');
    expect(page.text).toContain('- Go');
    expect(page.text).not.toContain('Home · Jobs');
    expect(page.text).not.toContain('Cookie banner');
    expect(page.text).not.toContain('window.secret');
    expect(page.text).not.toContain('©');
  });

  it('reads the body when there is no main element, or only a small one', () => {
    const doc = parse(`<html><body><main>Menu</main><div><h1>Welder</h1><p>We weld bridges.</p></div></body></html>`);
    expect(readPageText(doc).text).toContain('We weld bridges.');
  });

  it('caps the text and leaves out a lang that is not a language tag', () => {
    const doc = parse(`<html lang="not a tag"><body><p>${'word '.repeat(30_000)}</p></body></html>`);
    const page = readPageText(doc, 1_000);
    expect(page.text.length).toBeLessThanOrEqual(1_000);
    expect(page.lang).toBe('');
  });
});
