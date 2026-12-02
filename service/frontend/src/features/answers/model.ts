import type { Schemas } from '@/shared/api/client';
import type { Answer } from './queries';

// The limits of a saved answer, as the API states them (Schemas['SaveAnswer']).
export const maxQuestion = 1000;
export const maxAnswer = 10000;
export const maxTags = 20;
export const maxTag = 50;

/** The languages offered for an answer (any BCP 47 tag is accepted; these are the usual ones). */
export const answerLanguages = ['en', 'hu', 'de', 'fr', 'es', 'it', 'nl', 'pt', 'pl'] as const;

export interface AnswerDraft {
  question: string;
  answer: string;
  /** '' for any language. */
  language: string;
  tags: string[];
}

export function emptyDraft(): AnswerDraft {
  return { question: '', answer: '', language: '', tags: [] };
}

export function draftOf(a: Answer): AnswerDraft {
  return { question: a.question, answer: a.answer, language: a.language ?? '', tags: [...a.tags] };
}

/** Characters as the API counts them (Unicode code points). */
function charCount(s: string): number {
  return Array.from(s).length;
}

export type DraftProblem = { key: 'required' } | { key: 'tooLong'; max: number } | { key: 'tagsTooMany'; max: number };

/** What is wrong with a draft, per field (the API checks the same). */
export function draftProblems(d: AnswerDraft): Partial<Record<'question' | 'answer' | 'tags', DraftProblem>> {
  const problems: Partial<Record<'question' | 'answer' | 'tags', DraftProblem>> = {};
  const question = d.question.trim();
  const answer = d.answer.trim();
  if (!question) problems.question = { key: 'required' };
  else if (charCount(question) > maxQuestion) problems.question = { key: 'tooLong', max: maxQuestion };
  if (!answer) problems.answer = { key: 'required' };
  else if (charCount(answer) > maxAnswer) problems.answer = { key: 'tooLong', max: maxAnswer };
  if (d.tags.length > maxTags) problems.tags = { key: 'tagsTooMany', max: maxTags };
  else if (d.tags.some((tag) => charCount(tag) > maxTag)) problems.tags = { key: 'tooLong', max: maxTag };
  return problems;
}

/** The request body of a draft: trimmed, language and tags left out when empty. */
export function draftToWire(d: AnswerDraft): Schemas['SaveAnswer'] {
  const body: Schemas['SaveAnswer'] = { question: d.question.trim(), answer: d.answer.trim() };
  if (d.language) body.language = d.language;
  const tags = d.tags.map((tag) => tag.trim()).filter(Boolean);
  body.tags = tags;
  return body;
}
