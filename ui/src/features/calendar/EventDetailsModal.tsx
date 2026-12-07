import { useState } from 'react';
import {
  ActionIcon,
  Alert,
  Button,
  Group,
  Modal,
  Stack,
  Text,
  ThemeIcon,
  Tooltip,
} from '@mantine/core';
import { useMediaQuery } from '@mantine/hooks';
import { Bell, Clock3, Pencil, Repeat2, Trash2 } from 'lucide-react';
import { getErrorMessage } from '../../lib/api-client';
import { formatDuration, formatTime } from './calendar-utils';
import { EventForm } from './EventForm';
import { useDeleteEvent } from './queries';
import type { CalendarOccurrence } from './types';

/** Shows an occurrence; edits the event in place so only one modal is ever open. */
export function EventDetailsModal({
  occurrence,
  opened,
  onClose,
  onExited,
  onEdited,
  onDeleted,
}: {
  occurrence: CalendarOccurrence | null;
  opened: boolean;
  onClose: () => void;
  onExited: () => void;
  onEdited: (start: Date) => void;
  onDeleted: () => void;
}) {
  const mobile = useMediaQuery('(max-width: 47.99em)');
  const remove = useDeleteEvent();
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pickerOpened, setPickerOpened] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const busy = saving || remove.isPending;

  async function confirmDelete() {
    if (!occurrence || remove.isPending) return;
    try {
      await remove.mutateAsync(occurrence.event.id);
      onDeleted();
    } catch {
      // The error is shown in the modal; the user can retry or cancel.
    }
  }

  return (
    <Modal.Root
      opened={opened}
      onClose={() => {
        if (!busy) onClose();
      }}
      onExitTransitionEnd={() => {
        setEditing(false);
        setConfirming(false);
        remove.reset();
        onExited();
      }}
      closeOnEscape={!pickerOpened}
      fullScreen={mobile && editing}
      size={editing ? 'md' : 'sm'}
      padding="lg"
      transitionProps={{
        transition: mobile ? 'slide-up' : 'pop',
        duration: 220,
        exitDuration: 160,
      }}
    >
      <Modal.Overlay />
      <Modal.Content>
        <Modal.Header>
          <Modal.Title>{editing ? 'Edit event' : 'Event details'}</Modal.Title>
          <Group gap={4} wrap="nowrap">
            {occurrence && !editing && (
              <>
                <Tooltip label="Edit event">
                  <ActionIcon
                    aria-label="Edit event"
                    variant="subtle"
                    size="lg"
                    disabled={remove.isPending}
                    onClick={() => {
                      setConfirming(false);
                      remove.reset();
                      setEditing(true);
                    }}
                  >
                    <Pencil size={18} />
                  </ActionIcon>
                </Tooltip>
                <Tooltip label="Delete event">
                  <ActionIcon
                    aria-label="Delete event"
                    variant="subtle"
                    color="red"
                    size="lg"
                    disabled={remove.isPending}
                    onClick={() => setConfirming(true)}
                  >
                    <Trash2 size={18} />
                  </ActionIcon>
                </Tooltip>
              </>
            )}
            {!busy && (
              <Modal.CloseButton
                size="lg"
                ml={0}
                aria-label={editing ? 'Close edit event' : 'Close event details'}
              />
            )}
          </Group>
        </Modal.Header>
        <Modal.Body>
          {occurrence &&
            (editing ? (
              <EventForm
                event={occurrence.event}
                initialStart={null}
                active={opened}
                onCancel={() => setEditing(false)}
                onSaved={onEdited}
                onPendingChange={setSaving}
                onPickerOpenChange={setPickerOpened}
              />
            ) : (
              <Stack gap="lg">
                <EventDetailsContent occurrence={occurrence} />
                {remove.isError && (
                  <Alert color="red" variant="light" title="Could not delete event" role="alert">
                    {getErrorMessage(remove.error, 'Please try again.')}
                  </Alert>
                )}
                {confirming && (
                  <Stack gap="sm">
                    <Text size="sm" fw={500}>
                      {occurrence.event.recurrenceRule
                        ? 'Delete every occurrence of this event?'
                        : 'Delete this event?'}
                    </Text>
                    <Group justify="flex-end">
                      <Button
                        variant="default"
                        onClick={() => {
                          setConfirming(false);
                          remove.reset();
                        }}
                        disabled={remove.isPending}
                      >
                        Cancel
                      </Button>
                      <Button
                        color="red"
                        data-autofocus
                        onClick={confirmDelete}
                        loading={remove.isPending}
                      >
                        Delete
                      </Button>
                    </Group>
                  </Stack>
                )}
              </Stack>
            ))}
        </Modal.Body>
      </Modal.Content>
    </Modal.Root>
  );
}

function EventDetailsContent({ occurrence }: { occurrence: CalendarOccurrence }) {
  const { event } = occurrence;
  const start = new Date(occurrence.startsAt);
  const end = new Date(occurrence.endsAt);
  return (
    <Stack gap="md">
      <Text fz="xl" fw={700} style={{ overflowWrap: 'anywhere' }}>
        {event.name}
      </Text>
      <Group wrap="nowrap" align="flex-start">
        <ThemeIcon variant="light">
          <Clock3 size={18} />
        </ThemeIcon>
        <div>
          <Text fw={500}>
            {start.toLocaleDateString(undefined, {
              weekday: 'long',
              month: 'long',
              day: 'numeric',
              year: 'numeric',
            })}
          </Text>
          <Text size="sm" c="dimmed">
            {formatTime(start)} –{' '}
            {start.toDateString() !== end.toDateString() && `${end.toLocaleDateString()} `}
            {formatTime(end)}
          </Text>
          {event.durationMinutes != null && (
            <Text size="sm" c="dimmed">
              {formatDuration(event.durationMinutes)}
            </Text>
          )}
        </div>
      </Group>
      <Group wrap="nowrap">
        <ThemeIcon variant="light">
          <Bell size={18} />
        </ThemeIcon>
        <Text size="sm">
          Reminder:{' '}
          {event.notificationOffsetMinutes === 0
            ? 'at the start'
            : `${formatDuration(event.notificationOffsetMinutes)} before`}
        </Text>
      </Group>
      {event.recurrenceRule && (
        <Group wrap="nowrap" align="flex-start">
          <ThemeIcon variant="light">
            <Repeat2 size={18} />
          </ThemeIcon>
          <div>
            <Text size="sm" fw={500}>
              Repeating event
            </Text>
            <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
              {event.recurrenceRule}
            </Text>
          </div>
        </Group>
      )}
      {event.description && (
        <Text size="sm" style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
          {event.description}
        </Text>
      )}
    </Stack>
  );
}
