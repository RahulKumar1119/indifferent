import { ComponentFixture, TestBed, fakeAsync, flush, tick } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { environment } from '../../../../environments/environment';
import { AuthService } from '../../../core/services/auth.service';
import { FeedbackWidgetComponent } from './feedback-widget.component';
import { clientDetails } from './feedback.service';

describe('FeedbackWidgetComponent', () => {
  let fixture: ComponentFixture<FeedbackWidgetComponent>;
  let http: HttpTestingController;
  let auth: AuthService;
  const url = `${environment.apiUrl}/feedback`;

  const el = (sel: string) => fixture.nativeElement.querySelector(sel) as HTMLElement | null;
  const type = (sel: string, value: string) => {
    const input = el(sel) as HTMLInputElement | HTMLTextAreaElement;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };
  const settle = () => {
    fixture.detectChanges();
    tick();
    fixture.detectChanges();
  };

  function create(): void {
    fixture = TestBed.createComponent(FeedbackWidgetComponent);
    fixture.detectChanges();
    // Show the button: the component waits for the first browser render.
    (fixture.componentInstance as unknown as { ready: { set(v: boolean): void } }).ready.set(true);
    fixture.detectChanges();
  }

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    http = TestBed.inject(HttpTestingController);
    auth = TestBed.inject(AuthService);
  });

  afterEach(() => http.verify());

  it('shows a Feedback button and opens a form with the four kinds', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    const labels = Array.from(fixture.nativeElement.querySelectorAll('.chip')).map((c) => (c as HTMLElement).textContent!.trim());
    expect(labels).toEqual(['Bug Report', 'Feature Suggestion', 'New Tool Request', 'Other']);
    expect(el('label[for="fb-email"]')!.textContent).toContain('Email (optional, so we can reply)');
    expect(el('#fb-count')!.textContent!.trim()).toBe('0 / 4000');
    flush();
  }));

  it('does not promise a reply when handled', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    expect(fixture.nativeElement.textContent.toLowerCase()).not.toContain('when it');
    flush();
  }));

  it('needs a message before it sends anything', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    (el('button[type=submit]') as HTMLButtonElement).click();
    settle();
    expect(el('[role=alert]')!.textContent).toContain('write your message');
    http.expectNone(url);
    flush();
  }));

  it('refuses an email that is not an address', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    type('#fb-message', 'hello');
    type('#fb-email', 'nope');
    (el('button[type=submit]') as HTMLButtonElement).click();
    settle();
    expect(fixture.nativeElement.textContent).toContain('does not look right');
    http.expectNone(url);
    flush();
  }));

  it('sends type, message, optional email and the page path, and thanks only after the API answers', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    (fixture.nativeElement.querySelectorAll('.chip input')[1] as HTMLInputElement).click();
    type('#fb-message', '  Please add a trim tool  ');
    (el('button[type=submit]') as HTMLButtonElement).click();
    fixture.detectChanges();

    const req = http.expectOne(url);
    expect(req.request.method).toBe('POST');
    const { client, ...rest } = req.request.body;
    expect(rest).toEqual({ type: 'feature', message: 'Please add a trim tool', email: '', page: '/', website: '' });
    // What the browser says about itself, in the shapes the API accepts.
    expect(client.screen).toMatch(/^\d+x\d+$/);
    expect(client.viewport).toMatch(/^\d+x\d+$/);
    expect(client.language).toBe(navigator.language);
    expect(client.timeZone).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
    expect(['light', 'dark']).toContain(client.theme);
    expect(Object.keys(client).sort()).toEqual(['language', 'screen', 'theme', 'timeZone', 'viewport']);
    // Still not a success while the request is open.
    expect(fixture.nativeElement.textContent).not.toContain('Thank you');
    req.flush({ status: 'sent' });
    settle();
    expect(fixture.nativeElement.textContent).toContain('Thank you');
    flush();
  }));

  it('shows an error and lets the sender retry, keeping what they wrote', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    type('#fb-message', 'The merger froze');
    (el('button[type=submit]') as HTMLButtonElement).click();
    fixture.detectChanges();
    http.expectOne(url).flush({ code: 'SEND_FAILED', message: 'We could not send your feedback. Please try again.' }, { status: 502, statusText: 'Bad Gateway' });
    settle();

    expect(fixture.nativeElement.textContent).not.toContain('Thank you');
    expect(el('[role=alert]')!.textContent).toContain('could not send');
    expect((el('#fb-message') as HTMLTextAreaElement).value).toBe('The merger froze');
    const retry = el('button[type=submit]') as HTMLButtonElement;
    expect(retry.textContent).toContain('Try again');
    expect(retry.disabled).toBeFalse();

    retry.click();
    fixture.detectChanges();
    http.expectOne(url).flush({ status: 'sent' });
    settle();
    expect(fixture.nativeElement.textContent).toContain('Thank you');
    flush();
  }));

  it('prefills the email for a signed-in user and lets them change it', fakeAsync(() => {
    auth.setTokens({ accessToken: 't', expiresIn: 3600 });
    create();
    el('.fab')!.click();
    fixture.detectChanges();
    http.expectOne(`${environment.apiUrl}/auth/me`).flush({ email: 'me@example.com', name: 'Me' });
    settle();
    expect((el('#fb-email') as HTMLInputElement).value).toBe('me@example.com');

    type('#fb-email', 'other@example.com');
    type('#fb-message', 'hi');
    (el('button[type=submit]') as HTMLButtonElement).click();
    fixture.detectChanges();
    const req = http.expectOne(url);
    expect(req.request.body.email).toBe('other@example.com');
    req.flush({ status: 'sent' });
    flush();
  }));

  it('does not look the profile up when signed out', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    http.expectNone(`${environment.apiUrl}/auth/me`);
    expect(auth.isAuthenticated()).toBeFalse();
    flush();
  }));

  it('keeps the honeypot hidden from people and assistive tools', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    const trap = el('.trap')!;
    expect(trap.getAttribute('aria-hidden')).toBe('true');
    expect((trap.querySelector('input') as HTMLInputElement).tabIndex).toBe(-1);
    flush();
  }));

  it('stops the message at 4000 characters', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    expect((el('#fb-message') as HTMLTextAreaElement).maxLength).toBe(4000);
    flush();
  }));

  it('closes on Escape and gives focus back to the button', fakeAsync(() => {
    create();
    el('.fab')!.click();
    settle();
    el('.wrap')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    settle();
    expect(el('[role=dialog]')).toBeNull();
    expect(document.activeElement).toBe(el('.fab'));
    flush();
  }));
});

describe('clientDetails', () => {
  it('reads the theme from the page and the sizes from the window', () => {
    const fake = {
      screen: { width: 390, height: 844 },
      innerWidth: 390,
      innerHeight: 700,
      navigator: { language: 'hi-IN' },
      document: { documentElement: { classList: { contains: (c: string) => c === 'dark' } } },
    } as unknown as Window;
    expect(clientDetails(fake)).toEqual(jasmine.objectContaining({ screen: '390x844', viewport: '390x700', language: 'hi-IN', theme: 'dark' }));
    const light = { ...fake, document: { documentElement: { classList: { contains: () => false } } } } as unknown as Window;
    expect(clientDetails(light).theme).toBe('light');
  });
});
