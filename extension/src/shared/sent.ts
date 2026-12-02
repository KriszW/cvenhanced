// Signs in a page that the owner sent an application (A-09), read by the content script (the top
// frame, on pages that may hold an application) and by the autofill script (in the frames of a form
// it filled): whether a form looks like an application form, how its send control reads, and
// whether the page confirms an application. Reading only: nothing here changes the page, calls the
// network or reads extension storage, and nothing of what a field holds leaves these functions
// (only counts and yes/no).

/** Folds text for the patterns: lower case, accents removed, ß as ss, one space between words. */
export function foldText(text: string): string {
  return text.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/ß/g, 'ss').replace(/\s+/g, ' ').trim();
}

// ---- the send control -------------------------------------------------------------------------

/**
 * How a form's send control reads: `final` sends the application ("Submit application",
 * "Jelentkezés elküldése", "Bewerbung absenden"), `step` moves within a form or does something
 * else ("Next", "Tovább", "Weiter", "Save", "Search", "Subscribe"), `unknown` says neither.
 */
export type SubmitKind = 'final' | 'step' | 'unknown';

const STEP_WORDS =
  /\b(next|continue|back|previous|prev|save|draft|search|find|filter|log ?in|sign ?(in|up)|register|subscribe|newsletter|upload|attach|add|edit|review|preview|tovabb|kovetkezo|vissza|mentes|kereses|keres|bejelentkezes|regisztracio|feliratkozas|feliratkozom|feltoltes|weiter|zuruck|speichern|suchen|anmelden|registrieren|abonnieren|hochladen|fortfahren|vorschau)\b/;
const FINAL_WORDS =
  /\b(apply|applying|submit|send|finish|complete)\b|application|jelentkez|palyaz|bekuld|elkuld|kuldes|bewerb|absenden|abschicken|einreichen|ubermitteln|senden/;

export function submitKind(label: string): SubmitKind {
  const text = foldText(label);
  if (text === '') return 'unknown';
  // "Next: review your application" is a step, though it names the application.
  if (STEP_WORDS.test(text)) return 'step';
  return FINAL_WORDS.test(text) ? 'final' : 'unknown';
}

/** The label a control shows: its accessible name, text, or value (a submit input without one reads "Submit", as the browser draws it). */
export function controlLabel(el: Element): string {
  const aria = el.getAttribute('aria-label') ?? '';
  if (aria.trim() !== '') return aria.slice(0, 200);
  if (el instanceof HTMLInputElement) {
    const own = el.value || el.alt || el.title;
    return (own === '' && el.type === 'submit' ? 'Submit' : own).slice(0, 200);
  }
  return (el.textContent || (el.getAttribute('title') ?? '')).slice(0, 200);
}

const SUBMIT_SELECTOR = 'button:not([type]), button[type="submit"], input[type="submit"], input[type="image"]';

/** The control that sent a form: the event's submitter, else the form's default button (Enter in a field). */
export function submitterOf(form: HTMLFormElement, submitter: Element | null | undefined): Element | null {
  if (submitter instanceof Element) return submitter;
  return form.querySelector(SUBMIT_SELECTOR);
}

/** A button the owner may press to send (a submit button, or a button/link that reads like one). */
export function sendControlOf(target: EventTarget | null): Element | null {
  if (!(target instanceof Element)) return null;
  const control = target.closest('button, input[type="submit"], input[type="image"], input[type="button"], [role="button"], a[href]');
  if (control === null) return null;
  const kind = submitKind(controlLabel(control));
  if (kind === 'final') return control;
  if (kind === 'unknown' && control.matches(SUBMIT_SELECTOR) && control.closest('form') !== null) return control;
  return null;
}

// ---- the application form ---------------------------------------------------------------------

/** What the worker hears about a form that was sent: counts and yes/no, never what it holds. */
export interface FormFacts {
  /** Fields the form has (text-like inputs, choices, selects, text areas, uploads). */
  fieldCount: number;
  /** A CV or résumé was chosen in its upload field. */
  cvAttached: boolean;
}

const NOT_FIELDS = new Set(['hidden', 'submit', 'button', 'reset', 'image', 'search']);
const CV_WORDS = /resume|\bcv\b|curriculum|lebenslauf|onelet|bewerbungsunterlagen|unterlagen|attachment|anhang|csatol/;
const NAME_WORDS = /\b(full ?name|first ?name|last ?name|given ?name|family ?name|surname|your name|name)\b|vorname|nachname|keresztnev|vezeteknev|\bnev\b|teljes nev/;
const EMAIL_WORDS = /\b(e ?mail|mail)\b/;

function hintsOf(el: Element): string {
  const parts = [el.getAttribute('name'), el.id, el.getAttribute('autocomplete'), el.getAttribute('aria-label'), el.getAttribute('placeholder'), el.getAttribute('accept')];
  const labels = (el as Partial<HTMLInputElement>).labels;
  if (labels != null) for (const label of labels) parts.push(label.textContent);
  // Attribute values: "first_name", "candidateEmail" → words.
  return foldText(parts.filter((p): p is string => typeof p === 'string').join(' ').replace(/([a-z])([A-Z])/g, '$1 $2').replace(/[_[\]-]+/g, ' '));
}

function formFields(form: HTMLFormElement): Element[] {
  return [...form.elements].filter((el) => {
    if (el instanceof HTMLInputElement) return !NOT_FIELDS.has(el.type);
    return el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement;
  });
}

/** A form's counts, whatever it looks like. */
export function formFacts(form: HTMLFormElement): FormFacts {
  const fields = formFields(form);
  let cvAttached = false;
  for (const el of fields) {
    if (el instanceof HTMLInputElement && el.type === 'file' && (el.files?.length ?? 0) > 0 && isCvInput(el)) cvAttached = true;
  }
  return { fieldCount: fields.length, cvAttached };
}

function isCvInput(el: HTMLInputElement): boolean {
  const hints = hintsOf(el);
  return CV_WORDS.test(hints) || /pdf|docx?\b|msword|officedocument/.test(hints);
}

/**
 * Whether a sent form looks like an application form: an upload field for a CV or résumé, or at
 * least four fields with a name and an e-mail; and a send control that reads like sending it
 * (apply, submit, send, jelentkezés, beküldés, bewerben, absenden…). A newsletter (one e-mail
 * field, "Subscribe"), a search box or a login form is not. Its counts, or null when it is not one.
 */
export function applicationForm(form: HTMLFormElement, submitter: Element | null | undefined): FormFacts | null {
  const control = submitterOf(form, submitter);
  if (control === null || submitKind(controlLabel(control)) !== 'final') return null;
  const fields = formFields(form);
  const hasCv = fields.some((el) => el instanceof HTMLInputElement && el.type === 'file' && isCvInput(el));
  if (!hasCv) {
    if (fields.length < 4) return null;
    const textual = fields.filter((el) => !(el instanceof HTMLInputElement) || ['text', 'email', ''].includes(el.type));
    const hasName = textual.some((el) => NAME_WORDS.test(hintsOf(el)) && !EMAIL_WORDS.test(hintsOf(el)));
    const hasEmail = fields.some((el) => (el instanceof HTMLInputElement && el.type === 'email') || EMAIL_WORDS.test(hintsOf(el)));
    if (!hasName || !hasEmail) return null;
  }
  return formFacts(form);
}

// ---- the confirmation -------------------------------------------------------------------------

/**
 * What a page says once an application is in, in English, Hungarian and German, written folded
 * (see foldText). Status lines ("Applied 3 days ago", "You have applied") and thanks for other
 * things ("Thank you for subscribing", "for your message", "for your interest") do not count.
 */
export const CONFIRMATION_PATTERNS: readonly RegExp[] = [
  // en
  /\bthanks?( you)?( so much| very much)? for (your )?(applying|application|submitting your application)\b/,
  /\b(your|the) (job )?application (has been|have been|was|is) (successfully )?(submitted|received|sent|completed|complete)\b/,
  /\bwe('ve| have) (successfully )?received your (job )?application\b/,
  /^(your )?application (successfully )?(submitted|received|sent|complete|completed)\b/,
  /\b(you('ve| have) )?successfully applied\b/,
  // hu
  /\bkoszonjuk,? hogy (jelentkez|palyaz)/,
  /\bkoszonjuk (a |az )?(jelentkezes|palyazat)/,
  /\b(a |az )?(jelentkezes|palyazat)\w* (sikeresen )?(elkuldve|elkuldtuk|elkuldted|elkuldes|bekuldve|beerkezett|megerkezett|rogzitettuk|rogzitve|sikeres)\b/,
  /\bsikeres(en)? (jelentkez|palyaz|elkuldted|bekuldted)/,
  /\bmegkaptuk (a |az )?(jelentkezes|palyazat)/,
  // de
  /\b(vielen )?dank(e)?( schon)? fur (ihre|deine) bewerbung\b/,
  /\b(ihre|deine) bewerbung (wurde|ist) (erfolgreich )?(versendet|verschickt|ubermittelt|eingegangen|abgeschickt|gesendet|eingereicht|angekommen)\b/,
  /\bwir haben (ihre|deine) bewerbung (erfolgreich )?(erhalten|bekommen)\b/,
  /^(ihre |deine )?bewerbung (erfolgreich )?(versendet|verschickt|ubermittelt|eingegangen|abgeschickt|gesendet|eingereicht)\b/,
];

/** Whether one piece of text (a title, a heading, a message) confirms an application. A question never does. */
export function confirmsApplication(text: string): boolean {
  const folded = foldText(text);
  if (folded === '' || folded.length > 300 || folded.includes('?')) return false;
  return CONFIRMATION_PATTERNS.some((p) => p.test(folded));
}

/**
 * The application systems the extension supports (D-13) and the paths of their confirmation
 * pages. Written against what such pages commonly use, not checked on live sites.
 */
const ATS_HOSTS = /(^|\.)(greenhouse\.io|lever\.co|myworkdayjobs\.com|myworkdaysite\.com|smartrecruiters\.com|ashbyhq\.com|teamtailor\.com|jobs\.personio\.(de|com))$/;
const CONFIRMATION_PATH = /\/(confirmation|confirmed|thanks|thank-you|thank_you|thankyou|success|submitted|application-submitted|applied)(\/|$)/;

/** Whether the address is an application system's confirmation page. */
export function isConfirmationUrl(href: string): boolean {
  try {
    const url = new URL(href);
    return ATS_HOSTS.test(url.hostname.toLowerCase()) && CONFIRMATION_PATH.test(url.pathname.toLowerCase());
  } catch {
    return false;
  }
}

const APPLICATION_PATH = /\b(apply|application|applications|bewerbung|bewerben|jelentkez\w*|palyaz\w*)\b/;

/** Whether the address looks like an application page (an application system, or a path that says so). */
export function looksLikeApplicationUrl(href: string): boolean {
  try {
    const url = new URL(href);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return false;
    return ATS_HOSTS.test(url.hostname.toLowerCase()) || APPLICATION_PATH.test(foldText(decodeURIComponent(url.pathname).replace(/[/_.-]+/g, ' ')));
  } catch {
    return false;
  }
}

function hidden(el: Element): boolean {
  let node: Element | null = el;
  for (let depth = 0; node !== null && depth < 40; depth++, node = node.parentElement) {
    if (node.hasAttribute('hidden') || node.getAttribute('aria-hidden') === 'true') return true;
    const inline = (node as Partial<HTMLElement>).style;
    if (inline !== undefined && (inline.display === 'none' || inline.visibility === 'hidden')) return true;
    const view = node.ownerDocument.defaultView;
    if (view === null) continue;
    const style = view.getComputedStyle(node);
    if (style.display === 'none' || style.visibility === 'hidden') return true;
  }
  return false;
}

/** Where a confirmation is said: headings, messages and dialogs (not a page's body text, where an FAQ may say anything). */
const CONFIRMATION_PLACES = 'h1, h2, h3, [role="alert"], [role="status"], [role="dialog"], [aria-live], [class*="success" i], [class*="confirm" i], [class*="thank" i], [id*="success" i], [id*="confirm" i], [id*="thank" i]';
const MAX_PLACES = 60;

/**
 * Whether the page confirms an application: the address of an application system's confirmation
 * page, or the title, a visible heading or message saying so.
 */
export function findConfirmation(doc: Document, href: string): boolean {
  try {
    if (isConfirmationUrl(href) || confirmsApplication(doc.title)) return true;
    let checked = 0;
    for (const el of doc.querySelectorAll(CONFIRMATION_PLACES)) {
      if (++checked > MAX_PLACES) break;
      const text = el.textContent;
      if (text.length <= 600 && confirmsApplication(text) && !hidden(el)) return true;
    }
    return false;
  } catch {
    return false;
  }
}
