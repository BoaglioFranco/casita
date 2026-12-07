import { apiRequest } from '../../lib/api-client';
import type { CalendarResponse, CalendarWindow, EventInput } from './types';

export function getCalendar(window: CalendarWindow, signal?: AbortSignal) {
  const search = new URLSearchParams(window);
  return apiRequest<CalendarResponse>(`/calendar?${search}`, { signal });
}

export function createEvent(input: EventInput): Promise<void> {
  return apiRequest(`/calendar/events`, {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateEvent(eventId: string, input: EventInput): Promise<void> {
  return apiRequest(`/calendar/events/${encodeURIComponent(eventId)}`, {
    method: 'PUT',
    body: JSON.stringify(input),
  });
}

export function deleteEvent(eventId: string): Promise<void> {
  return apiRequest(`/calendar/events/${encodeURIComponent(eventId)}`, {
    method: 'DELETE',
  });
}
