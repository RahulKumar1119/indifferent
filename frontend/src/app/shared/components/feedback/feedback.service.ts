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
