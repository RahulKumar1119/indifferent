import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { LucideMoon, LucideSun, LucideUser, provideLucideIcons } from '@lucide/angular';
import { AnnouncementsComponent } from './announcements.component';
import { Announcement } from './announcements.service';
import { environment } from '../../../environments/environment';

const BASE = `${environment.apiUrl}/admin/announcements`;

function announcement(over: Partial<Announcement> = {}): Announcement {
  return {
    id: '452767571',
    version: 'v1.11.0',
    publishedAt: '2026-12-01T09:00:00Z',
    createdAt: '2026-12-01T09:00:05Z',
    status: 'draft',
    revision: 1,
    content: { title: 'Caption Studio', summary: 'Captions fit.', highlights: [{ title: 'Fit', text: 'They fit.' }] },
    delivery: { scheduled: 0, sent: 0, failed: 0, skipped: 0 },
    ...over,
  };
}

describe('AnnouncementsComponent', () => {
  let fixture: ComponentFixture<AnnouncementsComponent>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let confirmAnswer: boolean;

  function setup(list: Announcement[] | 'forbidden') {
    TestBed.configureTestingModule({
      imports: [AnnouncementsComponent],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([]), provideLucideIcons(LucideMoon, LucideSun, LucideUser)],
    });
    fixture = TestBed.createComponent(AnnouncementsComponent);
    confirmAnswer = true;
    spyOn(fixture.componentInstance as unknown as { confirm(t: string): boolean }, 'confirm').and.callFake(() => confirmAnswer);
    http = TestBed.inject(HttpTestingController);
    fixture.detectChanges();
    const req = http.expectOne((r) => r.method === 'GET' && r.url === BASE);
    if (list === 'forbidden') req.flush({ code: 'FORBIDDEN' }, { status: 403, statusText: 'Forbidden' });
    else req.flush({ announcements: list });
    fixture.detectChanges();
    el = fixture.nativeElement as HTMLElement;
  }

  const q = (id: string) => el.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;
  const click = async (id: string) => {
    q(id)!.click();
    fixture.detectChanges();
    await fixture.whenStable();
  };

  afterEach(() => http.verify());

  it('tells a non-admin the page is not for them', () => {
    setup('forbidden');
    expect(q('forbidden')).toBeTruthy();
  });

  it('says how drafts arrive when there are none', () => {
    setup([]);
    expect(q('empty')!.textContent).toContain('published on GitHub');
  });

  it('saves edits with the revision they were made from', async () => {
    setup([announcement()]);
    await fixture.whenStable();
    const title = el.querySelector('[data-testid="title"]') as HTMLInputElement;
    title.value = 'Captions that fit';
    title.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(q('unsaved')).toBeTruthy();
    expect((q('approve') as HTMLButtonElement).disabled).toBeTrue(); // approve only what was saved
    await click('save');
    const put = http.expectOne((r) => r.method === 'PUT' && r.url === `${BASE}/452767571`);
    expect(put.request.body).toEqual({
      revision: 1, title: 'Captions that fit', summary: 'Captions fit.', highlights: [{ title: 'Fit', text: 'They fit.' }],
    });
    put.flush(announcement({ revision: 2, content: { title: 'Captions that fit', summary: 'Captions fit.', highlights: [] } }));
    fixture.detectChanges();
    expect(q('unsaved')).toBeNull();
    expect(q('approve')!.textContent).toContain('Approve revision 2');
  });

  it('approves, then sends after a confirmation, naming the revision', async () => {
    setup([announcement({ revision: 3 })]);
    await click('approve');
    const approve = http.expectOne(`${BASE}/452767571/approve`);
    expect(approve.request.body).toEqual({ revision: 3 });
    approve.flush(announcement({ revision: 3, status: 'approved', approvedBy: 'admin-1', approvedAt: '2026-12-01T10:00:00Z' }));
    fixture.detectChanges();

    confirmAnswer = false;
    await click('send');
    http.expectNone(`${BASE}/452767571/send`);

    confirmAnswer = true;
    await click('send');
    const send = http.expectOne(`${BASE}/452767571/send`);
    expect(send.request.body).toEqual({ revision: 3 });
    send.flush(announcement({ revision: 3, status: 'sending', delivery: { scheduled: 40, sent: 12, failed: 0, skipped: 3 } }));
    fixture.detectChanges();
    expect(q('delivery')!.textContent).toContain('Scheduled: 40');
    expect(q('delivery')!.textContent).toContain('Sent: 12');
    expect(q('title')).toBeNull(); // no more edits once sending
    expect(q('locked')).toBeTruthy();
  });

  it('shows the preview of the email', async () => {
    setup([announcement()]);
    await click('preview');
    http.expectOne(`${BASE}/452767571/preview`).flush({ subject: 'New at Indifferent: Caption Studio', html: '<p>x</p>', text: 'Hi Rahul,\nUnsubscribe: x' });
    fixture.detectChanges();
    expect(el.textContent).toContain('Subject: New at Indifferent: Caption Studio');
    expect(q('preview-text')!.textContent).toContain('Hi Rahul,');
  });

  it('reloads and explains when the announcement changed underneath', async () => {
    setup([announcement()]);
    await click('approve');
    http.expectOne(`${BASE}/452767571/approve`).flush({ code: 'CONFLICT', message: 'The announcement changed.' }, { status: 409, statusText: 'Conflict' });
    fixture.detectChanges();
    expect(q('error')!.textContent).toContain('The announcement changed.');
    http.expectOne((r) => r.method === 'GET' && r.url === BASE).flush({ announcements: [announcement({ revision: 2 })] });
    fixture.detectChanges();
    expect(q('error')!.textContent).toContain('The announcement changed.');
    expect(q('approve')!.textContent).toContain('Approve revision 2');
  });

  it('skips a release only after a confirmation', async () => {
    setup([announcement()]);
    confirmAnswer = false;
    await click('skip');
    http.expectNone(`${BASE}/452767571/skip`);
    confirmAnswer = true;
    await click('skip');
    http.expectOne(`${BASE}/452767571/skip`).flush(announcement({ status: 'skipped' }));
  });
});
