import { infiniteQueryOptions, useMutation, useQueryClient } from '@tanstack/react-query';
import { useCurrentUser } from '../auth/queries';
import { createEvent, deleteEvent, getCalendar, updateEvent } from './api';
import { adjacentWindow } from './calendar-utils';
import type { CalendarWindow, EventInput } from './types';

export const calendarKeys = {
  user: (userId: string) => ['calendar', userId] as const,
};

export function calendarQuery(userId: string, window: CalendarWindow) {
  return infiniteQueryOptions({
    queryKey: [...calendarKeys.user(userId), window.from, window.to],
    initialPageParam: window,
    queryFn: async ({ pageParam, signal }) => ({
      ...(await getCalendar(pageParam, signal)),
      window: pageParam,
    }),
    getNextPageParam: (lastPage) => adjacentWindow(lastPage.window, 1),
    getPreviousPageParam: (firstPage) => adjacentWindow(firstPage.window, -1),
    // Navigating back must retain earlier occurrences, including multi-day events.
    gcTime: 30 * 60 * 1000,
  });
}

function useInvalidateCalendar() {
  const { id: userId } = useCurrentUser();
  const client = useQueryClient();
  // Writes return no body. Refetch the server-expanded timeline; a recurring
  // event's change can affect occurrences in every cached window.
  return () => client.invalidateQueries({ queryKey: calendarKeys.user(userId) });
}

export function useCreateEvent() {
  const invalidate = useInvalidateCalendar();
  return useMutation({
    mutationFn: (input: EventInput) => createEvent(input),
    onSuccess: () => void invalidate(),
  });
}

export function useUpdateEvent() {
  const invalidate = useInvalidateCalendar();
  return useMutation({
    mutationFn: ({ eventId, input }: { eventId: string; input: EventInput }) =>
      updateEvent(eventId, input),
    onSuccess: () => void invalidate(),
  });
}

export function useDeleteEvent() {
  const invalidate = useInvalidateCalendar();
  return useMutation({
    mutationFn: (eventId: string) => deleteEvent(eventId),
    // A 404 means the event is already gone (e.g. another household member
    // deleted it); refresh either way so the stale block disappears.
    onSettled: () => void invalidate(),
  });
}
