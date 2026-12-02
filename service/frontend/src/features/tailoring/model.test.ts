import { describe, expect, it } from 'vitest';
import { sourceDocument, tailoredDocument, workId } from '@/test/tailoring';
import {
  editorRows,
  filenameFrom,
  findItem,
  fromInput,
  itemLabel,
  itemText,
  moveItem,
  paragraphsToText,
  sectionItems,
  setField,
  setShown,
  textToParagraphs,
  toInput,
  wordDiff,
} from './model';

const secondJob = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000002';

describe('wordDiff', () => {
  it('marks the words removed and added, keeping the rest', () => {
    expect(wordDiff('Cut latency by 40%.', 'Cut API latency by 40%.')).toEqual([
      { kind: 'same', text: 'Cut ' },
      { kind: 'added', text: 'API ' },
      { kind: 'same', text: 'latency by 40%.' },
    ]);
    expect(wordDiff('Ran the order service.', 'Ran the payment service.')).toEqual([
      { kind: 'same', text: 'Ran the ' },
      { kind: 'removed', text: 'order ' },
      { kind: 'added', text: 'payment ' },
      { kind: 'same', text: 'service.' },
    ]);
  });

  it('treats a word followed by other white space as the same word', () => {
    expect(wordDiff('Go\nPostgreSQL', 'Go PostgreSQL')).toEqual([{ kind: 'same', text: 'Go PostgreSQL' }]);
  });

  it('handles empty texts', () => {
    expect(wordDiff('', '')).toEqual([]);
    expect(wordDiff('', 'new text')).toEqual([{ kind: 'added', text: 'new text' }]);
    expect(wordDiff('old text', '')).toEqual([{ kind: 'removed', text: 'old text' }]);
  });
});

describe('the editor rows', () => {
  it('lists the tailored items first, then the main CV items left out', () => {
    const rows = editorRows(sourceDocument(), tailoredDocument(), 'work');
    expect(rows.map((r) => [r.item.id, r.shown])).toEqual([
      [workId, true],
      [secondJob, false],
    ]);
  });

  it('shows a left-out item again (after the shown ones) and hides it', () => {
    const source = sourceDocument();
    const shown = setShown(source, tailoredDocument(), 'work', secondJob, true);
    expect(sectionItems(shown, 'work').map((i) => i.id)).toEqual([workId, secondJob]);
    // Shown again, the item is the main CV's (its text is not rephrased).
    expect(sectionItems(shown, 'work')[1]).toEqual(source.work[1]);
    expect(setShown(source, shown, 'work', secondJob, true)).toBe(shown);
    expect(sectionItems(setShown(source, shown, 'work', workId, false), 'work').map((i) => i.id)).toEqual([secondJob]);
    // An id the main CV does not have is never added.
    expect(setShown(source, shown, 'work', 'unknown', true)).toBe(shown);
  });

  it('moves a shown item within bounds only', () => {
    const doc = setShown(sourceDocument(), tailoredDocument(), 'work', secondJob, true);
    expect(sectionItems(moveItem(doc, 'work', secondJob, -1), 'work').map((i) => i.id)).toEqual([secondJob, workId]);
    expect(moveItem(doc, 'work', workId, -1)).toBe(doc);
    expect(moveItem(doc, 'work', secondJob, 1)).toBe(doc);
    expect(moveItem(doc, 'work', 'unknown', 1)).toBe(doc);
  });

  it('sets a field from the text typed into it', () => {
    const doc = setField(tailoredDocument(), 'work', workId, 'highlights', 'lines', 'One\n\n  Two  \n');
    expect(sectionItems(doc, 'work')[0]?.['highlights']).toEqual(['One', 'Two']);
    const skills = setField(doc, 'skills', '0193b3a4-6f3e-7c2a-9d1e-5b8f0c000005', 'keywords', 'keywords', 'Go, , SQL ');
    expect(sectionItems(skills, 'skills')[0]?.['keywords']).toEqual(['Go', 'SQL']);
  });
});

describe('field texts', () => {
  it('turns values into the editor text and back', () => {
    expect(toInput('text', 'A summary')).toBe('A summary');
    expect(toInput('text', undefined)).toBe('');
    expect(toInput('lines', ['One', 'Two'])).toBe('One\nTwo');
    expect(toInput('keywords', ['Go', 'SQL'])).toBe('Go, SQL');
    expect(toInput('lines', 'not a list')).toBe('');
    expect(fromInput('text', ' kept as typed ')).toBe(' kept as typed ');
    expect(fromInput('lines', '')).toEqual([]);
  });

  it('names an item and gathers its rephrasable text', () => {
    const doc = sourceDocument();
    const found = findItem(doc, workId);
    expect(found?.section).toBe('work');
    expect(found && itemLabel(found.section, found.item)).toBe('Senior Backend Engineer, Example Payments Ltd.');
    expect(found && itemText(found.section, found.item)).toBe('Cut latency by 40%.');
    expect(findItem(doc, 'unknown')).toBeNull();
  });
});

describe('filenameFrom', () => {
  it('prefers the UTF-8 name and falls back to the plain one', () => {
    expect(
      filenameFrom(`attachment; filename="Jordan Sample - Acme.pdf"; filename*=UTF-8''Jordan%20Sample%20-%20%C3%81cme.pdf`),
    ).toBe('Jordan Sample - Ácme.pdf');
    expect(filenameFrom('attachment; filename="Jordan Sample - Acme.pdf"')).toBe('Jordan Sample - Acme.pdf');
    expect(filenameFrom(`attachment; filename*=UTF-8''%E0%A4%A; filename="plain.pdf"`)).toBe('plain.pdf');
    expect(filenameFrom(null)).toBeNull();
    expect(filenameFrom('attachment')).toBeNull();
  });
});

describe('letter paragraphs', () => {
  it('are separated by blank lines', () => {
    expect(paragraphsToText(['One.', 'Two.'])).toBe('One.\n\nTwo.');
    expect(textToParagraphs('One.\n \nTwo.\nStill two.\n\n\n')).toEqual(['One.', 'Two.\nStill two.']);
    expect(textToParagraphs('  \n\n ')).toEqual([]);
  });
});
