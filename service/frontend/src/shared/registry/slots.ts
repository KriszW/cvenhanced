import { createContext, useContext, type ComponentType } from 'react';

/**
 * Extension points. A feature renders a slot by name; other features contribute a component to it
 * through their manifest's `slots`, so neither imports the other. The app provides every
 * manifest's contributions (SlotProvider).
 */
export interface SlotProps {
  /** On a job listing's page, where actions for that listing go (the tailoring slice's "Tailor CV"). */
  'jobs.listing.actions': { listingId: string; listingTitle: string };
  /** In the shell's header, next to the colour-scheme switch (the inbox feature's bell). */
  'shell.header': object;
}

export type SlotName = keyof SlotProps;

/** What one feature contributes, by slot. */
export type SlotContributions = { [K in SlotName]?: ComponentType<SlotProps[K]> };

export const SlotContext = createContext<readonly SlotContributions[]>([]);

/** The components contributed to a slot, in registry order (empty when no feature fills it). */
export function useSlot<K extends SlotName>(name: K): ComponentType<SlotProps[K]>[] {
  const contributions = useContext(SlotContext);
  return contributions.flatMap((c) => {
    const component = c[name];
    return component ? [component] : [];
  });
}
