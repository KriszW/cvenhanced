import { ActionIcon, CopyButton, Tooltip } from '@mantine/core';
import { IconCheck, IconCopy } from '@tabler/icons-react';

export interface CopyIconButtonProps {
  value: string;
  /** Accessible name and tooltip before copying. */
  label: string;
  /** Accessible name and tooltip right after copying. */
  copiedLabel: string;
}

/** A small button that copies a value to the clipboard. */
export function CopyIconButton({ value, label, copiedLabel }: CopyIconButtonProps) {
  return (
    <CopyButton value={value} timeout={2000}>
      {({ copied, copy }) => (
        <Tooltip label={copied ? copiedLabel : label} withArrow position="top">
          <ActionIcon
            variant="subtle"
            color={copied ? 'brand' : 'gray'}
            onClick={copy}
            aria-label={copied ? copiedLabel : label}
          >
            {copied ? <IconCheck size={16} aria-hidden /> : <IconCopy size={16} aria-hidden />}
          </ActionIcon>
        </Tooltip>
      )}
    </CopyButton>
  );
}
