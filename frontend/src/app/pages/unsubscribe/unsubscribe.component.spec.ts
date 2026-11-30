import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { UnsubscribeComponent } from './unsubscribe.component';
import { environment } from '../../../environments/environment';

const URL = `${environment.apiUrl}/unsubscribe`;

describe('UnsubscribeComponent', () => {
  function setup(query: Record<string, string>) {
    TestBed.configureTestingModule({
      imports: [UnsubscribeComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap(query) } } },
      ],
    });
    const navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(UnsubscribeComponent);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const text = () => el.textContent ?? '';
    const press = () => {
      (el.querySelector('[data-testid="unsubscribe"]') as HTMLButtonElement).click();
      fixture.detectChanges();
    };
    return { fixture, http, navigate, text, press, el };
  }

  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('takes the token out of the address bar and does nothing until asked', () => {
    const { http, navigate, text } = setup({ t: 'u1.abc.def' });
    expect(navigate).toHaveBeenCalledWith([], { queryParams: {}, replaceUrl: true });
    http.expectNone(URL); // a link scanner opening the page unsubscribes nobody
    expect(text()).toContain('Stop product emails?');
    expect(text()).toContain('Emails about your own videos');
  });

  it('sends the token once when the button is pressed and confirms', () => {
    const { fixture, http, text, press } = setup({ t: 'u1.abc.def' });
    press();
    const req = http.expectOne(URL);
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ token: 'u1.abc.def' });
    expect(req.request.withCredentials).toBeFalse();
    req.flush({ unsubscribed: true });
    fixture.detectChanges();
    expect(text()).toContain('You are unsubscribed');
  });

  it("shows the server's reason for a link that is not valid, with no retry", () => {
    const { fixture, http, text, press, el } = setup({ t: 'forged' });
    press();
    http.expectOne(URL).flush({ code: 'INVALID_TOKEN', message: 'This unsubscribe link is not valid.' }, { status: 400, statusText: 'Bad Request' });
    fixture.detectChanges();
    expect(text()).toContain('This unsubscribe link is not valid.');
    expect(el.querySelector('button')).toBeNull();
    expect(text()).toContain('support@indifferent.fun');
  });

  it('offers a retry when the server fails', () => {
    const { fixture, http, text, el } = setup({ t: 'u1.abc.def' });
    (el.querySelector('[data-testid="unsubscribe"]') as HTMLButtonElement).click();
    fixture.detectChanges();
    http.expectOne(URL).flush('no', { status: 500, statusText: 'Server Error' });
    fixture.detectChanges();
    expect(text()).toContain('That did not work');
    (el.querySelector('button') as HTMLButtonElement).click();
    fixture.detectChanges();
    http.expectOne(URL).flush({ unsubscribed: true });
    fixture.detectChanges();
    expect(text()).toContain('You are unsubscribed');
  });

  it('says the link is incomplete when there is no token, and calls nothing', () => {
    const { http, text } = setup({});
    http.expectNone(URL);
    expect(text()).toContain('incomplete');
  });

  it('keeps search engines away', () => {
    setup({ t: 'x' });
    expect(document.querySelector('meta[name="robots"]')?.getAttribute('content')).toContain('noindex');
  });
});
