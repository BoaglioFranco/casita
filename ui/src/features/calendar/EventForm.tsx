import { useEffect, useState, type FormEvent } from 'react';
import {
  Accordion,
  Alert,
  Button,
  Fieldset,
  Group,
  NativeSelect,
  Stack,
  Text,
  Textarea,
  TextInput,
} from '@mantine/core';
import { AlignLeft, Bell, Clock3 } from 'lucide-react';
import { getErrorMessage } from '../../lib/api-client';
import { dateKey, formatDuration, formatTime, timeKey } from './calendar-utils';
import { EventScheduleFields } from './EventScheduleFields';
import { reminderOptions, repeatOptions } from './event-options';
import { useCreateEvent, useUpdateEvent } from './queries';
import type { CalendarEvent, EventInput } from './types';

// Rules the Repeat select can represent directly; anything else is edited as custom.
const presetRules = new Set(repeatOptions.map((option) => option.value).filter(Boolean));

/**
 * Event editor body, shared by the create modal and the details modal's edit mode.
 * It mounts fresh each time it is shown, so its draft starts from the props.
 * Edits replace the whole event: for a recurring event they apply to every
 * occurrence, so the draft starts from the series anchor, not the selected occurrence.
 */
export function EventForm({
  event: editing,
  initialStart,
  active,
  onCancel,
  onSaved,
  onPendingChange,
  onPickerOpenChange,
}: {
  event: CalendarEvent | null;
  initialStart: Date | null;
  /** False while the surrounding modal is closing; closes nested pickers. */
  active: boolean;
  onCancel: () => void;
  onSaved: (start: Date) => void;
  onPendingChange: (pending: boolean) => void;
  onPickerOpenChange: (opened: boolean) => void;
}) {
  const create = useCreateEvent();
  const update = useUpdateEvent();
  const save = editing ? update : create;
  const [initialRule] = useState(() => editing?.recurrenceRule ?? '');
  const [initialDate] = useState(() =>
    editing ? new Date(editing.startsAt) : initialStart,
  );
  const [section, setSection] = useState<string | null>(null);
  const [name, setName] = useState(editing?.name ?? '');
  const [description, setDescription] = useState(editing?.description ?? '');
  const [date, setDate] = useState(initialDate ? dateKey(initialDate) : '');
  const [time, setTime] = useState(initialDate ? timeKey(initialDate) : '');
  // Events created outside this form may have no duration (backlog 007).
  const [duration, setDuration] = useState(editing?.durationMinutes ?? 60);
  const [offset, setOffset] = useState(editing?.notificationOffsetMinutes ?? 10);
  const [repeat, setRepeat] = useState(
    !initialRule || presetRules.has(initialRule) ? initialRule : 'custom',
  );
  const [customRule, setCustomRule] = useState(presetRules.has(initialRule) ? '' : initialRule);
  const [errors, setErrors] = useState<Record<string, string>>({});

  useEffect(() => {
    onPendingChange(save.isPending);
  }, [save.isPending, onPendingChange]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (save.isPending) return;
    const start = new Date(`${date}T${time}`);
    const nextErrors: Record<string, string> = {};
    if (!name.trim()) nextErrors.name = 'Give your event a name.';
    if (
      !date ||
      !time ||
      !Number.isFinite(start.getTime()) ||
      dateKey(start) !== date ||
      timeKey(start) !== time
    ) {
      nextErrors.start = 'Choose a valid local date and time.';
    }
    if (typeof duration !== 'number' || !Number.isSafeInteger(duration) || duration <= 0) {
      nextErrors.duration = 'Enter a positive whole number of minutes.';
    }
    if (typeof offset !== 'number' || !Number.isSafeInteger(offset) || offset < 0) {
      nextErrors.offset = 'Enter zero or a positive whole number of minutes.';
    }
    if (repeat === 'custom' && !customRule.trim()) nextErrors.rule = 'Enter a recurrence rule.';
    setErrors(nextErrors);
    if (nextErrors.start || nextErrors.duration || nextErrors.rule) setSection('schedule');
    else if (nextErrors.offset) setSection('reminder');
    if (Object.keys(nextErrors).length > 0) return;

    const input: EventInput = {
      name: name.trim(),
      description: description.trim() || null,
      startsAt: start.toISOString(),
      durationMinutes: Number(duration),
      notificationOffsetMinutes: Number(offset),
      recurrenceRule: repeat === 'custom' ? customRule.trim() : repeat || null,
    };
    try {
      if (editing) await update.mutateAsync({ eventId: editing.id, input });
      else await create.mutateAsync(input);
      onSaved(start);
    } catch (error) {
      if (getErrorMessage(error, '') === 'Invalid recurrence rule') setSection('schedule');
    }
  }

  const start = new Date(`${date}T${time}`);
  const validStart = Number.isFinite(start.getTime());
  const end = new Date(start.getTime() + duration * 60_000);
  const scheduleDate = validStart
    ? start.toLocaleDateString(undefined, {
        weekday: 'short',
        month: 'short',
        day: 'numeric',
        ...(start.getFullYear() !== new Date().getFullYear() ? { year: 'numeric' as const } : {}),
      })
    : 'Choose a date and time';
  const endDate =
    validStart && dateKey(start) !== dateKey(end)
      ? `${end.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })} `
      : '';
  const scheduleTime = validStart ? `${formatTime(start)} – ${endDate}${formatTime(end)}` : '';
  const scheduleDetail = `${formatDuration(duration)} · ${repeatOptions.find((option) => option.value === repeat)?.label ?? 'Does not repeat'}`;
  const reminderSummary =
    typeof offset !== 'number'
      ? 'Set reminder'
      : offset === 0
        ? 'At start of event'
        : `${formatDuration(offset)} before`;

  return (
    <form onSubmit={submit} noValidate>
      <Stack gap="md">
        <Fieldset disabled={save.isPending} variant="unstyled">
          <Stack gap="md">
            <TextInput
              aria-label="Event name"
              placeholder="Event name"
              required
              withAsterisk={false}
              size="md"
              radius="md"
              data-autofocus
              value={name}
              onChange={(e) => setName(e.currentTarget.value)}
              error={errors.name}
            />
            <Accordion value={section} onChange={setSection} transitionDuration={160}>
              <Accordion.Item value="schedule">
                <Accordion.Control
                  px="xs"
                  mih={48}
                  icon={<Clock3 size={19} aria-hidden />}
                  aria-label={`Edit schedule: ${scheduleDate}, ${scheduleTime}, ${scheduleDetail}`}
                >
                  <Group component="span" gap={8}>
                    <Text component="span" size="sm" fw={500} textWrap="nowrap">
                      {scheduleDate}
                    </Text>
                    {scheduleTime && (
                      <Text component="span" size="sm" textWrap="nowrap">
                        {scheduleTime}
                      </Text>
                    )}
                  </Group>
                  <Text component="span" display="block" size="xs" c="dimmed" mt={2}>
                    {scheduleDetail}
                  </Text>
                </Accordion.Control>
                <Accordion.Panel>
                  <EventScheduleFields
                    date={date}
                    time={time}
                    duration={duration}
                    repeat={repeat}
                    customRule={customRule}
                    errors={errors}
                    onDateChange={setDate}
                    onTimeChange={setTime}
                    onDurationChange={setDuration}
                    onRepeatChange={setRepeat}
                    onCustomRuleChange={setCustomRule}
                    active={active && section === 'schedule'}
                    onPickerOpenChange={onPickerOpenChange}
                  />
                </Accordion.Panel>
              </Accordion.Item>
              <Accordion.Item value="description">
                <Accordion.Control
                  px="xs"
                  mih={48}
                  icon={<AlignLeft size={19} aria-hidden />}
                  aria-label={
                    description.trim()
                      ? `Edit description: ${description.trim()}`
                      : 'Add description'
                  }
                >
                  <Text component="span" size="sm" lineClamp={2}>
                    {description.trim() || 'Add description'}
                  </Text>
                </Accordion.Control>
                <Accordion.Panel>
                  <Textarea
                    aria-label="Description"
                    placeholder="Description"
                    autosize
                    minRows={2}
                    maxRows={5}
                    size="md"
                    radius="md"
                    value={description}
                    onChange={(event) => setDescription(event.currentTarget.value)}
                  />
                </Accordion.Panel>
              </Accordion.Item>
              <Accordion.Item value="reminder">
                <Accordion.Control
                  px="xs"
                  mih={48}
                  icon={<Bell size={19} aria-hidden />}
                  aria-label={`Edit reminder: ${reminderSummary}`}
                >
                  <Text component="span" size="sm">
                    {reminderSummary}
                  </Text>
                </Accordion.Control>
                <Accordion.Panel>
                  <NativeSelect
                    label="Remind before"
                    size="md"
                    radius="md"
                    data={reminderOptions}
                    value={String(offset)}
                    onChange={(event) => setOffset(Number(event.currentTarget.value))}
                    error={errors.offset}
                  />
                </Accordion.Panel>
              </Accordion.Item>
            </Accordion>
          </Stack>
        </Fieldset>
        {editing?.recurrenceRule && (
          <Text size="sm" c="dimmed">
            Changes apply to every occurrence of this repeating event.
          </Text>
        )}
        {save.isError && (
          <Alert
            color="red"
            title={editing ? 'Could not save event' : 'Could not create event'}
            role="alert"
          >
            {getErrorMessage(save.error, 'Please try again. Your details have been kept.')}
          </Alert>
        )}
        <Group justify="flex-end" mt="xs">
          <Button variant="default" size="md" onClick={onCancel} disabled={save.isPending}>
            Cancel
          </Button>
          <Button type="submit" size="md" loading={save.isPending}>
            {editing ? 'Save changes' : 'Create event'}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}
