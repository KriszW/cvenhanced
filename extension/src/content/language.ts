// The listing's language: a light stop-word count over the description (English, Hungarian,
// German), else the page's own lang attribute. The backend refines it later.
const STOPWORDS: Record<string, readonly string[]> = {
  en: ['the', 'and', 'you', 'with', 'for', 'our', 'will', 'are', 'your', 'to', 'of', 'we', 'in', 'is'],
  hu: ['és', 'a', 'az', 'hogy', 'egy', 'vagy', 'nem', 'is', 'valamint', 'számára', 'veled', 'csapat', 'munka', 'tapasztalat'],
  de: ['und', 'die', 'der', 'das', 'mit', 'für', 'wir', 'sie', 'du', 'ist', 'ein', 'eine', 'zu', 'bei', 'unser', 'dein', 'ihr'],
};

/** BCP 47 tag, or undefined when neither the text nor the page tells. */
export function detectLanguage(text: string, pageLang: string | null | undefined): string | undefined {
  const words = text.toLowerCase().slice(0, 20_000).match(/[\p{L}]+/gu) ?? [];
  if (words.length >= 30) {
    const scores = Object.entries(STOPWORDS).map(([lang, list]) => {
      const set = new Set(list);
      let hits = 0;
      for (const word of words) if (set.has(word)) hits++;
      return [lang, hits / words.length] as const;
    });
    scores.sort((a, b) => b[1] - a[1]);
    const [best, second] = scores;
    if (best !== undefined && second !== undefined && best[1] >= 0.04 && best[1] >= second[1] * 1.6) return best[0];
  }
  const lang = (pageLang ?? '').trim();
  return /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/.test(lang) ? lang : undefined;
}
