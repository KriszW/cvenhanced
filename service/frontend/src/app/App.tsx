import { MantineProvider } from '@mantine/core';
import { Notifications } from '@mantine/notifications';
import { QueryClientProvider } from '@tanstack/react-query';
import { useState, type JSX } from 'react';
import { createBrowserRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { SlotProvider } from '@/shared/registry';
import { cssVariablesResolver, defaultColorScheme, theme } from '@/theme';
import { LocaleSync } from './LocaleSync';
import { createQueryClient } from './queryClient';
import { features } from './registry';
import { buildRoutes } from './routes';

// Every feature's contributions to other features' slots, in registry order.
const slotContributions = features.map((feature) => feature.slots ?? {});

export function App(): JSX.Element {
  const [queryClient] = useState(createQueryClient);
  const [router] = useState(() => createBrowserRouter(buildRoutes()));
  return (
    <MantineProvider theme={theme} defaultColorScheme={defaultColorScheme} cssVariablesResolver={cssVariablesResolver}>
      <Notifications position="top-right" />
      <QueryClientProvider client={queryClient}>
        <LocaleSync />
        <SlotProvider contributions={slotContributions}>
          <RouterProvider router={router} />
        </SlotProvider>
      </QueryClientProvider>
    </MantineProvider>
  );
}
