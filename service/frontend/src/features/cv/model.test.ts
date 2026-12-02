import { describe, expect, it } from 'vitest';
import { sampleDocument } from '@/test/cv';
import { editorReducer, initialState, saveStatus } from './editorReducer';
import {
  customKey,
  emptyDocument,
  isCvDate,
  isUrl,
  move,
  moveSection,
  newCustomSection,
  newItem,
  problems,
  removeCustomSection,
  sectionOrder,
  toggleHidden,
  toWire,
  uuidv7,
} from './model';
import { filenameFrom } from './queries';
import { ApiError } from '@/shared/api/errors';

describe('cv model', () => {
  it('makes UUIDv7 ids in time order', () => {
    const a = uuidv7(1_700_000_000_000);
    const b = uuidv7(1_700_000_000_001);
    expect(a).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
    expect(a < b).toBe(true);
    expect(newItem('work').id).not.toBe(newItem('work').id);
  });

  it('orders sections like the backend: the layout first, then the rest', () => {
    const doc = sampleDocument();
    const custom = newCustomSection();
    doc.custom_sections = [custom];
    const order = sectionOrder(doc);
    expect(order.slice(0, 4)).toEqual(['summary', 'work', 'skills', 'education']);
    expect(order.at(-1)).toBe(customKey(custom.id));
    const moved = moveSection(doc, 'skills', -1);
    expect(sectionOrder(moved).slice(0, 3)).toEqual(['summary', 'skills', 'work']);
    expect(moveSection(doc, 'summary', -1).layout.section_order[0]).toBe('summary');
    const hidden = toggleHidden(doc, 'work');
    expect(hidden.layout.hidden_sections).toEqual(['work']);
    expect(toggleHidden(hidden, 'work').layout.hidden_sections).toEqual([]);
    const removed = removeCustomSection(
      toggleHidden(moveSection(doc, customKey(custom.id), -1), customKey(custom.id)),
      custom.id,
    );
    expect(removed.custom_sections).toEqual([]);
    expect(removed.layout.section_order).not.toContain(customKey(custom.id));
    expect(removed.layout.hidden_sections).not.toContain(customKey(custom.id));
  });

  it('moves list items within bounds', () => {
    expect(move(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
    expect(move(['a', 'b', 'c'], 2, 1)).toEqual(['a', 'b', 'c']);
    expect(move(['a', 'b', 'c'], 0, -1)).toEqual(['a', 'b', 'c']);
  });

  it('finds what the backend would refuse', () => {
    expect(problems(sampleDocument())).toEqual({});
    const doc = sampleDocument();
    doc.basics.name = '  ';
    doc.basics.email = 'not-an-email';
    doc.basics.website = 'jordan.example.com';
    doc.work = [
      {
        ...newItem('work'),
        company: 'X',
        position: '',
        start_date: '2021-05',
        end_date: '2020-01',
      } as (typeof doc.work)[number],
    ];
    doc.skills = [{ id: uuidv7(), name: '', keywords: [] }];
    expect(problems(doc)).toEqual({
      'basics.name': 'required',
      'basics.email': 'email',
      'basics.website': 'url',
      'work.0.position': 'required',
      'work.0.end_date': 'endBeforeStart',
      'skills.0.name': 'required',
    });
    expect(isCvDate('2021-02-29')).toBe(false);
    expect(isCvDate('2024-02-29')).toBe(true);
    expect(isCvDate('2021-13')).toBe(false);
    expect(isUrl('https://example.com/x')).toBe(true);
    expect(isUrl('ftp://example.com')).toBe(false);
  });

  it('sends a trimmed document without empty optional values or blank bullets', () => {
    const doc = sampleDocument();
    doc.basics.headline = '';
    doc.basics.website = ' ';
    doc.basics.name = ' Jordan ';
    const work = doc.work[0]!;
    work.location = '';
    work.end_date = '';
    work.highlights = ['  first ', '', '   '];
    const wire = toWire(doc);
    expect(wire.basics.name).toBe('Jordan');
    expect(wire.basics.headline).toBe('');
    expect(wire.basics).not.toHaveProperty('website');
    expect(wire.work[0]).not.toHaveProperty('location');
    expect(wire.work[0]).not.toHaveProperty('end_date');
    expect(wire.work[0]?.highlights).toEqual(['first']);
    expect(wire.layout).toEqual(doc.layout);
  });

  it('starts empty from the sample, keeping the layout', () => {
    const empty = emptyDocument(sampleDocument());
    expect(empty.basics.name).toBe('');
    expect(empty.work).toEqual([]);
    expect(empty.layout.template_id).toBe('ats_classic');
    expect(problems(empty)).toEqual({ 'basics.name': 'required' });
  });

  it('reads the file name of a download', () => {
    expect(filenameFrom(`attachment; filename="_rv_z - CV.pdf"; filename*=UTF-8''%C3%81rv%C3%ADz%20-%20CV.pdf`)).toBe(
      'Árvíz - CV.pdf',
    );
    expect(filenameFrom('attachment; filename="Kim - CV.docx"')).toBe('Kim - CV.docx');
    expect(filenameFrom(null)).toBeNull();
  });
});

describe('editor reducer', () => {
  it('counts edits and saves, so an edit during a save is saved next', () => {
    let s = initialState(sampleDocument(), 0, true, null);
    expect(saveStatus(s, false)).toBe('sample');
    s = editorReducer(s, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name: 'Kim' } }) });
    expect(saveStatus(s, false)).toBe('pending');
    expect(saveStatus(s, true)).toBe('invalid');
    s = editorReducer(s, { type: 'saveStart' });
    expect(saveStatus(s, false)).toBe('saving');
    s = editorReducer(s, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name: 'Kim Lee' } }) });
    s = editorReducer(s, { type: 'saveSuccess', seq: 1, revision: 1, updatedAt: '2026-11-28T09:00:00Z' });
    expect(s.revision).toBe(1);
    expect(s.isSample).toBe(false);
    expect(saveStatus(s, false)).toBe('pending');
    s = editorReducer(s, { type: 'saveStart' });
    s = editorReducer(s, { type: 'saveSuccess', seq: 2, revision: 2, updatedAt: '2026-11-28T09:00:02Z' });
    expect(saveStatus(s, false)).toBe('saved');
  });

  it('keeps an edit that changes nothing from making the CV dirty', () => {
    const s = initialState(sampleDocument(), 3, false, null);
    expect(editorReducer(s, { type: 'edit', update: (d) => d })).toBe(s);
  });

  it('marks a conflict and an error', () => {
    let s = initialState(sampleDocument(), 3, false, null);
    s = editorReducer(s, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name: 'Kim' } }) });
    s = editorReducer(s, {
      type: 'saveFailed',
      error: new ApiError({ kind: 'api', statusName: 'CV_REVISION_CONFLICT' }),
      conflict: true,
    });
    expect(saveStatus(s, false)).toBe('conflict');
    let e = initialState(sampleDocument(), 3, false, null);
    e = editorReducer(e, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name: 'Kim' } }) });
    e = editorReducer(e, { type: 'saveFailed', error: new ApiError({ kind: 'network' }), conflict: false });
    expect(saveStatus(e, false)).toBe('error');
    e = editorReducer(e, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, name: 'Kim L' } }) });
    expect(e.error).toBeNull();
  });

  it('takes the photo and the new revision from the server, keeping local edits', () => {
    let s = initialState(sampleDocument(), 4, false, null);
    s = editorReducer(s, { type: 'edit', update: (d) => ({ ...d, basics: { ...d.basics, headline: 'Lead' } }) });
    s = editorReducer(s, { type: 'photoSaved', photoId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000aa', revision: 5 });
    expect(s.revision).toBe(5);
    expect(s.doc.basics.photo_id).toBe('0193b3a4-6f3e-7c2a-9d1e-5b8f0c0000aa');
    expect(s.doc.layout.photo_visible).toBe(true);
    expect(s.doc.basics.headline).toBe('Lead');
    s = editorReducer(s, { type: 'photoSaved', photoId: null, revision: 6 });
    expect(s.doc.basics.photo_id).toBeUndefined();
  });
});
