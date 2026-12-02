import type { ReactNode } from 'react';
import { SlotContext, type SlotContributions } from './slots';

/** Makes the features' slot contributions available to every page. */
export function SlotProvider({ contributions, children }: { contributions: readonly SlotContributions[]; children: ReactNode }) {
  return <SlotContext value={contributions}>{children}</SlotContext>;
}
