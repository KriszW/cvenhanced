import { describe, expect, it } from 'vitest';
import { sourceDocument, workId } from '@/test/tailoring';
import { evidenceLabels, groupByCategory, practiceCards, step, type InterviewPrep } from './interviewPrep';

const question = (id: string, category: InterviewPrep['questions'][number]['category']) => ({
  id,
  category,
  question: `Question ${id}?`,
  why_they_ask: 'Why.',
  talking_points: [{ text: 'Cut latency by 40%.', evidence_item_ids: [workId, '0193b3a4-6f3e-7c2a-9d1e-00000000dead'] }],
  notes: '',
  answer_draft: '',
});

describe('interview preparation', () => {
  it('groups questions in the categories’ order and leaves out empty ones', () => {
    const groups = groupByCategory([question('a', 'gap'), question('b', 'technical'), question('c', 'gap'), question('d', 'role')]);
    expect(groups.map((g) => [g.category, g.questions.map((q) => q.id)])).toEqual([
      ['role', ['d']],
      ['technical', ['b']],
      ['gap', ['a', 'c']],
    ]);
  });

  it('names the CV entries behind a talking point, once, without unknown ones', () => {
    expect(evidenceLabels(sourceDocument(), [workId, workId, '0193b3a4-6f3e-7c2a-9d1e-00000000dead'])).toEqual([
      'Senior Backend Engineer, Example Payments Ltd.',
    ]);
    expect(evidenceLabels(undefined, [workId])).toEqual([]);
  });

  it('makes practice cards in the list’s order, with the entries named', () => {
    const prep = { questions: [question('a', 'gap'), { ...question('b', 'technical'), answer_outline: 'Situation…' }] } as unknown as InterviewPrep;
    const cards = practiceCards(prep, sourceDocument());
    expect(cards.map((c) => c.id)).toEqual(['b', 'a']);
    expect(cards[0]).toMatchObject({ questionId: 'b', outline: 'Situation…', points: [{ text: 'Cut latency by 40%.', from: ['Senior Backend Engineer, Example Payments Ltd.'] }] });
    expect(cards[1]?.outline).toBeUndefined();
  });

  it('steps through the cards without leaving them', () => {
    expect(step(0, -1, 3)).toBe(0);
    expect(step(1, 1, 3)).toBe(2);
    expect(step(2, 1, 3)).toBe(2);
    expect(step(0, 1, 0)).toBe(0);
  });
});
