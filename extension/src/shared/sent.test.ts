import { describe, expect, it } from 'vitest';
import { applicationForm, confirmsApplication, findConfirmation, formFacts, isConfirmationUrl, looksLikeApplicationUrl, sendControlOf, submitKind, submitterOf } from './sent';

function doc(body: string, title = ''): Document {
  const d = new DOMParser().parseFromString(`<!doctype html><html><head><title>${title}</title></head><body>${body}</body></html>`, 'text/html');
  return d;
}

function form(html: string): { form: HTMLFormElement; submitter: Element | null } {
  // In the live document, so labels and styles resolve.
  document.body.innerHTML = html;
  const found = document.querySelector('form');
  if (found === null) throw new Error('no form');
  return { form: found, submitter: found.querySelector('[data-submitter]') };
}

describe('how a send control reads', () => {
  it.each(['Submit application', 'Apply', 'Apply now', 'Send', 'Send application', 'Jelentkezés elküldése', 'Jelentkezem', 'Beküldés', 'Küldés', 'Bewerbung absenden', 'Jetzt bewerben', 'Senden', 'Submit'])(
    '"%s" sends',
    (label) => {
      expect(submitKind(label)).toBe('final');
    },
  );

  it.each(['Next', 'Continue', 'Save and continue', 'Next: review your application', 'Tovább', 'Következő', 'Mentés', 'Weiter', 'Speichern', 'Search', 'Search jobs', 'Subscribe', 'Feliratkozás', 'Log in', 'Sign up', 'Upload CV', 'Abonnieren'])(
    '"%s" is a step or something else',
    (label) => {
      expect(submitKind(label)).toBe('step');
    },
  );

  it.each(['OK', 'Go', '', '→'])('"%s" says neither', (label) => {
    expect(submitKind(label)).toBe('unknown');
  });

  it('takes the submitter, else the default button; a submit input without a value reads "Submit"', () => {
    const { form: f } = form('<form><input name="q" /><input type="submit" /></form>');
    const control = submitterOf(f, null);
    expect(control?.getAttribute('type')).toBe('submit');
    expect(sendControlOf(control)).toBe(control);
  });

  it('finds the send control a click landed in, and ignores other buttons', () => {
    document.body.innerHTML = '<form><button type="button" id="next">Next</button><button id="go"><span>Submit application</span></button><a href="/x" id="link">Apply now</a></form>';
    expect(sendControlOf(document.querySelector('#go span'))?.id).toBe('go');
    expect(sendControlOf(document.querySelector('#next'))).toBeNull();
    expect(sendControlOf(document.querySelector('#link'))?.id).toBe('link');
    expect(sendControlOf(document.body)).toBeNull();
  });
});

describe('an application form', () => {
  it('has a CV upload and a send button', () => {
    const { form: f, submitter } = form(`<form>
      <label>Resume/CV <input type="file" name="resume" accept=".pdf,.doc,.docx" /></label>
      <input name="name" /><button data-submitter type="submit">Submit application</button></form>`);
    expect(applicationForm(f, submitter)).toEqual({ fieldCount: 2, cvAttached: false });
  });

  it('says when a CV was attached, never what it is', () => {
    const { form: f, submitter } = form('<form><input type="file" id="cv" name="cv" /><button data-submitter>Apply</button></form>');
    const input = f.querySelector('input')!;
    const files = [new File(['%PDF-'], 'Jordan Sample - CV.pdf', { type: 'application/pdf' })];
    Object.defineProperty(input, 'files', { get: () => files, configurable: true });
    expect(applicationForm(f, submitter)).toEqual({ fieldCount: 1, cvAttached: true });
    expect(formFacts(f)).toEqual({ fieldCount: 1, cvAttached: true });
  });

  it('or four fields with a name and an e-mail (English, Hungarian, German)', () => {
    const en = form(`<form><label for="n">Full name</label><input id="n" /><input type="email" name="email" />
      <input name="phone" /><textarea name="motivation"></textarea><button data-submitter>Send</button></form>`);
    expect(applicationForm(en.form, en.submitter)?.fieldCount).toBe(4);
    const hu = form(`<form><label>Vezetéknév <input name="vezeteknev" /></label><label>E-mail cím <input name="mail" /></label>
      <label>Telefon <input name="tel" /></label><select name="varos"><option>Budapest</option></select>
      <input type="submit" value="Jelentkezés elküldése" data-submitter /></form>`);
    expect(applicationForm(hu.form, hu.submitter)?.fieldCount).toBe(4);
    const de = form(`<form><input name="vorname" /><input name="nachname" /><input name="e-mail" />
      <label>Lebenslauf <input type="file" name="unterlagen" /></label><button data-submitter>Bewerbung absenden</button></form>`);
    expect(applicationForm(de.form, de.submitter)).toEqual({ fieldCount: 4, cvAttached: false });
  });

  it('is not a newsletter sign-up, a search box, a login, a contact form without its button, or a step', () => {
    const newsletter = form('<form><input type="email" name="email" placeholder="Your e-mail" /><button data-submitter>Subscribe</button></form>');
    expect(applicationForm(newsletter.form, newsletter.submitter)).toBeNull();
    const signup = form('<form><input type="email" name="email" /><button data-submitter>Send</button></form>');
    expect(applicationForm(signup.form, signup.submitter)).toBeNull();
    const search = form('<form role="search"><input type="search" name="q" /><input name="where" /><button data-submitter>Search jobs</button></form>');
    expect(applicationForm(search.form, search.submitter)).toBeNull();
    const login = form('<form><input type="email" name="email" /><input type="password" name="password" /><button data-submitter>Log in</button></form>');
    expect(applicationForm(login.form, login.submitter)).toBeNull();
    const noEmail = form('<form><input name="name" /><input name="phone" /><input name="city" /><input name="zip" /><button data-submitter>Send</button></form>');
    expect(applicationForm(noEmail.form, noEmail.submitter)).toBeNull();
    const step = form('<form><input type="file" name="resume" /><button data-submitter>Next</button></form>');
    expect(applicationForm(step.form, step.submitter)).toBeNull();
  });
});

describe('a confirmation', () => {
  it.each([
    'Thank you for applying!',
    'Thanks for your application',
    'Your application has been submitted',
    'Your application was sent to Example Systems Kft.',
    "We've received your application",
    'Application submitted',
    'You have successfully applied',
    'Köszönjük a jelentkezésed!',
    'Köszönjük, hogy jelentkeztél!',
    'A jelentkezésed sikeresen elküldtük',
    'Sikeres jelentkezés',
    'Megkaptuk a pályázatát',
    'Vielen Dank für Ihre Bewerbung',
    'Danke für deine Bewerbung!',
    'Ihre Bewerbung wurde erfolgreich übermittelt',
    'Wir haben Ihre Bewerbung erhalten',
    'Bewerbung erfolgreich versendet',
  ])('"%s" confirms', (text) => {
    expect(confirmsApplication(text)).toBe(true);
  });

  it.each([
    'Thank you for subscribing',
    'Thanks for signing up to our newsletter',
    'Thank you for your message',
    'Your message has been sent',
    'Thank you for your interest in this position',
    'Applied 3 days ago',
    'You have applied',
    'What happens after your application has been submitted?',
    'Search results',
    'Apply for this job',
    'Köszönjük, hogy feliratkoztál!',
    'Köszönjük az érdeklődést',
    'Vielen Dank für Ihre Nachricht',
    'Danke für Ihr Interesse',
    'Bewerbung',
  ])('"%s" does not', (text) => {
    expect(confirmsApplication(text)).toBe(false);
  });

  it('reads the title, headings, messages and dialogs, not hidden ones and not the body text', () => {
    expect(findConfirmation(doc('<p>Our team</p>', 'Thank you for applying – Example Systems'), 'https://jobs.example.com/thanks')).toBe(true);
    expect(findConfirmation(doc('<main><h1>Köszönjük a jelentkezésed!</h1></main>'), 'https://karrier.example.hu/koszonjuk')).toBe(true);
    expect(findConfirmation(doc('<div role="status">Your application has been received.</div>'), 'https://example.com/')).toBe(true);
    expect(findConfirmation(doc('<div class="application-success-message"><p>Vielen Dank für Ihre Bewerbung!</p></div>'), 'https://example.com/')).toBe(true);
    // A listing page that keeps its success message hidden until the form is sent.
    expect(findConfirmation(doc('<h1>Senior Go Engineer</h1><div class="success" hidden><h2>Thank you for applying!</h2></div>'), 'https://example.com/jobs/1')).toBe(false);
    expect(findConfirmation(doc('<h1>Go</h1><div class="success" style="display: none">Thank you for applying!</div>'), 'https://example.com/jobs/1')).toBe(false);
    expect(findConfirmation(doc('<h1>Senior Go Engineer</h1><p>Thank you for applying through our site.</p>'), 'https://example.com/jobs/1')).toBe(false);
    expect(findConfirmation(doc('<h2>Thank you for subscribing</h2>'), 'https://example.com/newsletter/thanks')).toBe(false);
  });

  it('knows the confirmation pages of the supported application systems by their address', () => {
    expect(isConfirmationUrl('https://job-boards.greenhouse.io/acme/jobs/4821/confirmation')).toBe(true);
    expect(isConfirmationUrl('https://jobs.lever.co/acme/0193b3a4/thanks')).toBe(true);
    expect(isConfirmationUrl('https://acme.jobs.personio.de/job/4821/success')).toBe(true);
    expect(findConfirmation(doc('<h1>Acme</h1>'), 'https://jobs.ashbyhq.com/acme/4821/application/confirmation')).toBe(true);
    // Another site's "thanks" says nothing on its own.
    expect(isConfirmationUrl('https://www.example.com/thank-you')).toBe(false);
    expect(isConfirmationUrl('https://job-boards.greenhouse.io/acme/jobs/4821')).toBe(false);
    expect(isConfirmationUrl('not a url')).toBe(false);
  });
});

describe('an application page', () => {
  it.each([
    'http://localhost:8484/careers/apply.html',
    'https://example.com/jobs/4821/application',
    'https://karrier.example.hu/jelentkezes/4821',
    'https://example.de/stellen/4821/bewerbung',
    'https://job-boards.greenhouse.io/acme/jobs/4821',
    'https://acme.wd3.myworkdayjobs.com/External/job/Budapest/Engineer_R-1',
  ])('%s looks like one', (href) => {
    expect(looksLikeApplicationUrl(href)).toBe(true);
  });

  it.each(['https://example.com/jobs/4821', 'https://news.example.com/applied-science', 'chrome://extensions', 'about:blank'])('%s does not', (href) => {
    expect(looksLikeApplicationUrl(href)).toBe(false);
  });
});
