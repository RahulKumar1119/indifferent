import { Injectable, inject } from '@angular/core';
import { HttpContext } from '@angular/common/http';
import { Observable, map } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../core/interceptors/error.interceptor';

/** One release on What's New (#370): only what an admin approved. */
export interface ReleaseNote {
  version: string;
  title: string;
  summary: string;
  publishedAt: string;
  highlights: { title: string; text: string }[];
}

@Injectable({ providedIn: 'root' })
export class WhatsNewService {
  private readonly api = inject(ApiService);

  /** GET /whats-new: public, newest first. No cookies: it needs no sign-in. */
  list(): Observable<ReleaseNote[]> {
    return this.api
      .get<{ announcements: ReleaseNote[] }>('/whats-new', undefined, false, new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true))
      .pipe(map((r) => r.announcements ?? []));
  }
}
