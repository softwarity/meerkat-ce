import { DateTime } from 'luxon';

// How long ago a moment was, for a tooltip beside the moment itself: the
// screen shows the time of the event, this only helps the eye.
export function relativeTime(seconds: number, locale: string): string {
  return seconds ? (DateTime.fromSeconds(seconds).reconfigure({ locale }).toRelative() ?? '') : '';
}
