import { Modal, type ModalRootProps } from '@mantine/core';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

export interface AppModalProps extends Pick<ModalRootProps, 'opened' | 'onClose' | 'size' | 'closeOnClickOutside'> {
  title: ReactNode;
  children: ReactNode;
}

/**
 * The app's dialog: a titled modal whose close button is named in the interface language. Its
 * header is not a page banner (the shell's header is the only one).
 */
export function AppModal({ title, children, ...root }: AppModalProps) {
  const { t } = useTranslation();
  return (
    <Modal.Root {...root}>
      <Modal.Overlay />
      <Modal.Content>
        <Modal.Header role="none">
          <Modal.Title>{title}</Modal.Title>
          <Modal.CloseButton aria-label={t('actions.close')} />
        </Modal.Header>
        <Modal.Body>{children}</Modal.Body>
      </Modal.Content>
    </Modal.Root>
  );
}
