import type { Schemas } from '@/shared/api/client';
import { findItem, itemLabel, type CvDocument } from './model';

export type InterviewPrep = Schemas['InterviewPrep'];
export type InterviewPrepLatest = Schemas['InterviewPrepLatest'];
export type InterviewQuestion = Schemas['InterviewQuestion'];
export type QuestionCategory = Schemas['InterviewQuestionCategory'];
export type InterviewPrepRule = Schemas['InterviewPrepRule'];
export type InterviewPrepFinding = Schemas['InterviewPrepFinding'];
export type BasicInterviewPrep = Schemas['BasicInterviewPrep'];
export type BasicInterviewQuestion = Schemas['BasicInterviewQuestion'];

/** The categories in the order a preparation shows them. */
export const questionCategories: readonly QuestionCategory[] = ['role', 'technical', 'behavioural', 'motivation', 'company', 'gap'];
export const defaultQuestions = 12;

/** Questions grouped by category, in the categories' order, empty groups left out. */
export function groupByCategory<T extends { category: QuestionCategory }>(questions: readonly T[]): { category: QuestionCategory; questions: T[] }[] {
  return questionCategories
    .map((category) => ({ category, questions: questions.filter((q) => q.category === category) }))
    .filter((g) => g.questions.length > 0);
}

/** The names of the CV entries with these ids (as the CV shows them), unknown ones left out. */
export function evidenceLabels(doc: CvDocument | undefined, ids: readonly string[]): string[] {
  if (!doc) return [];
  const out: string[] = [];
  for (const id of ids) {
    const found = findItem(doc, id);
    const label = found ? itemLabel(found.section, found.item) : '';
    if (label !== '' && !out.includes(label)) out.push(label);
  }
  return out;
}

/** A question as practice mode shows it: the question first, the rest once asked for. */
export interface PracticeCard {
  id: string;
  category: QuestionCategory;
  question: string;
  whyTheyAsk?: string;
  points: { text: string; from: string[] }[];
  outline?: string;
  gapRequirement?: string;
  gapStrategy?: string;
  hint?: string;
  /** The AI question the owner's notes belong to (basic questions have none). */
  questionId?: string;
}

/** The practice cards of a ready preparation, in the order the list shows them. */
export function practiceCards(prep: InterviewPrep, doc: CvDocument | undefined): PracticeCard[] {
  return groupByCategory(prep.questions).flatMap((g) =>
    g.questions.map((q) => ({
      id: q.id,
      questionId: q.id,
      category: q.category,
      question: q.question,
      whyTheyAsk: q.why_they_ask,
      points: q.talking_points.map((p) => ({ text: p.text, from: evidenceLabels(doc, p.evidence_item_ids) })),
      ...(q.answer_outline ? { outline: q.answer_outline } : {}),
      ...(q.gap_requirement ? { gapRequirement: q.gap_requirement } : {}),
      ...(q.gap_strategy ? { gapStrategy: q.gap_strategy } : {}),
    })),
  );
}

/** The next position in practice mode, kept within the cards. */
export function step(index: number, delta: number, total: number): number {
  if (total === 0) return 0;
  return Math.min(Math.max(index + delta, 0), total - 1);
}

