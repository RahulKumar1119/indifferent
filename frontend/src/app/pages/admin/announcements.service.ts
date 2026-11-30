import { Injectable, inject } from '@angular/core';
import { HttpContext } from '@angular/common/http';
import { Observable, map } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../core/interceptors/error.interceptor';

/** /admin/announcements (#370): release announcements an admin reviews before they are emailed. */

export interface Highlight {
  title: string;
  text: string;
}

export interface AnnouncementContent {
  title: string;
  summary: string;
  highlights: Highlight[] | null;
}

export type AnnouncementStatus = 'draft' | 'approved' | 'sending' | 'sent' | 'skipped';

export interface Announcement {
  id: string;
  version: string;
  publishedAt: string;
  content: AnnouncementContent;
  status: AnnouncementStatus;
  revision: number;
  createdAt: string;
  editedBy?: string;
  approvedBy?: string;
  approvedAt?: string;
  sendRequestedBy?: string;
  sendRequestedAt?: string;
  sentAt?: string;
  delivery: { scheduled: number; sent: number; failed: number; skipped: number };
}

export interface AnnouncementPreview {
  subject: string;
  html: string;
  text: string;
}

const LOCAL_ERRORS = () => new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true);

@Injectable({ providedIn: 'root' })
export class AnnouncementsService {
  private readonly api = inject(ApiService);

  list(): Observable<Announcement[]> {
    return this.api
      .get<{ announcements: Announcement[] }>('/admin/announcements', undefined, true, LOCAL_ERRORS())
      .pipe(map((r) => r.announcements ?? []));
  }

  save(a: Announcement, content: AnnouncementContent): Observable<Announcement> {
    return this.api.put<Announcement>(
      `/admin/announcements/${a.id}`,
      { revision: a.revision, title: content.title, summary: content.summary, highlights: content.highlights ?? [] },
      true,
      LOCAL_ERRORS(),
    );
  }

  approve(a: Announcement): Observable<Announcement> {
    return this.api.post<Announcement>(`/admin/announcements/${a.id}/approve`, { revision: a.revision }, true, LOCAL_ERRORS());
  }

  send(a: Announcement): Observable<Announcement> {
    return this.api.post<Announcement>(`/admin/announcements/${a.id}/send`, { revision: a.revision }, true, LOCAL_ERRORS());
  }

  skip(a: Announcement): Observable<Announcement> {
    return this.api.post<Announcement>(`/admin/announcements/${a.id}/skip`, {}, true, LOCAL_ERRORS());
  }

  preview(a: Announcement): Observable<AnnouncementPreview> {
    return this.api.get<AnnouncementPreview>(`/admin/announcements/${a.id}/preview`, undefined, true, LOCAL_ERRORS());
  }
}
