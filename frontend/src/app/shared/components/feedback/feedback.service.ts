import { Injectable, inject } from '@angular/core';
import { HttpContext } from '@angular/common/http';
import { Observable } from 'rxjs';
import { ApiService } from '../../../core/services/api.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../../core/interceptors/error.interceptor';

export type FeedbackType = 'bug' | 'feature' | 'tool' | 'other';

export const FEEDBACK_MAX_LENGTH = 4000;

export interface FeedbackPayload {
  type: FeedbackType;
  message: string;
  /** Optional reply address. */
  email: string;
  /** Path of the page the sender was on (no query string). */
  page: string;
  /** Honeypot: always empty for a person. */
  website: string;
  /** About the browser, to help with bug reports. Shown in the privacy policy. */
  client?: FeedbackClient;
}

export interface FeedbackClient {
  /** "390x844" */
  screen: string;
  /** "390x700" */
  viewport: string;
  /** "en-IN" */
  language: string;
  /** "Asia/Kolkata" */
  timeZone: string;
  theme: 'light' | 'dark';
}

/** What the browser says about itself. Every value is checked again by the API. */
export function clientDetails(win: Window = window): FeedbackClient {
  let timeZone = '';
  try {
    timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone ?? '';
  } catch {
    timeZone = '';
  }
  return {
    screen: `${win.screen.width}x${win.screen.height}`,
    viewport: `${win.innerWidth}x${win.innerHeight}`,
    language: win.navigator.language ?? '',
    timeZone,
    theme: win.document.documentElement.classList.contains('dark') ? 'dark' : 'light',
  };
}

/** POST /feedback. The API checks everything again; nothing here is trusted. */
@Injectable({ providedIn: 'root' })
export class FeedbackService {
  private readonly api = inject(ApiService);

  send(payload: FeedbackPayload): Observable<{ status: string }> {
    // The form shows its own error with a retry, so no global toast.
    return this.api.post<{ status: string }>('/feedback', payload, true, new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true));
  }
}
