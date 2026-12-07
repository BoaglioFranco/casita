import { useState } from 'react';
import { Modal } from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { EventForm } from './EventForm';

export function CreateEventModal({
  opened,
  initialStart,
  onClose,
  onExited,
  onCreated,
}: {
  opened: boolean;
  initialStart: Date | null;
  onClose: () => void;
  onExited: () => void;
  onCreated: (start: Date) => void;
}) {
  const mobile = useMediaQuery('(max-width: 47.99em)');
  const [pending, setPending] = useState(false);
  const [pickerOpened, setPickerOpened] = useState(false);

  return (
    <Modal
      opened={opened}
      onClose={() => {
        if (!pending) onClose();
      }}
      title="New event"
      onExitTransitionEnd={onExited}
      closeOnEscape={!pickerOpened}
      fullScreen={mobile}
      size="md"
      padding="lg"
      closeButtonProps={{ 'aria-label': 'Close new event' }}
      withCloseButton={!pending}
      transitionProps={{
        transition: mobile ? 'slide-up' : 'pop',
        duration: 220,
        exitDuration: 160,
      }}
    >
      <EventForm
        event={null}
        initialStart={initialStart}
        active={opened}
        onCancel={onClose}
        onSaved={onCreated}
        onPendingChange={setPending}
        onPickerOpenChange={setPickerOpened}
      />
    </Modal>
  );
}
