import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { MarketingSettingsComponent } from './marketing-settings.component';
import { environment } from '../../../environments/environment';

const URL = `${environment.apiUrl}/settings/marketing`;

describe('MarketingSettingsComponent', () => {
  function setup() {
    TestBed.configureTestingModule({
      imports: [MarketingSettingsComponent],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    const fixture = TestBed.createComponent(MarketingSettingsComponent);
    const http = TestBed.inject(HttpTestingController);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const sw = () => el.querySelector('[data-testid="marketing-switch"]') as HTMLButtonElement;
    return { fixture, http, el, sw };
  }

  afterEach(() => TestBed.inject(HttpTestingController).verify());

  it('shows the stored choice as a labelled switch, off for someone who never opted in', () => {
    const { fixture, http, sw } = setup();
    http.expectOne((r) => r.method === 'GET' && r.url === URL).flush({ subscribed: false, emailVerified: true });
    fixture.detectChanges();
    expect(sw().getAttribute('role')).toBe('switch');
    expect(sw().getAttribute('aria-checked')).toBe('false');
    expect(sw().getAttribute('aria-labelledby')).toBe('marketing-label');
  });

  it('turns it on with PUT and shows what was stored', () => {
    const { fixture, http, el, sw } = setup();
    http.expectOne(URL).flush({ subscribed: false, emailVerified: true });
    fixture.detectChanges();
    sw().click();
    const put = http.expectOne((r) => r.method === 'PUT' && r.url === URL);
    expect(put.request.body).toEqual({ subscribed: true });
    put.flush({ subscribed: true, emailVerified: true });
    fixture.detectChanges();
    expect(sw().getAttribute('aria-checked')).toBe('true');
    expect(el.querySelector('[data-testid="marketing-save-status"]')!.textContent).toContain('Saved.');
  });

  it('turns it off', () => {
    const { fixture, http, sw } = setup();
    http.expectOne(URL).flush({ subscribed: true, emailVerified: true });
    fixture.detectChanges();
    sw().click();
    const put = http.expectOne((r) => r.method === 'PUT');
    expect(put.request.body).toEqual({ subscribed: false });
    put.flush({ subscribed: false, emailVerified: true });
    fixture.detectChanges();
    expect(sw().getAttribute('aria-checked')).toBe('false');
  });

  it('puts the switch back and says so when saving fails', () => {
    const { fixture, http, el, sw } = setup();
    http.expectOne(URL).flush({ subscribed: true, emailVerified: true });
    fixture.detectChanges();
    sw().click();
    http.expectOne((r) => r.method === 'PUT').flush('no', { status: 500, statusText: 'Server Error' });
    fixture.detectChanges();
    expect(sw().getAttribute('aria-checked')).toBe('true');
    expect(el.querySelector('[data-testid="marketing-save-error"]')).toBeTruthy();
  });

  it('ignores a second click while saving', () => {
    const { fixture, http, sw } = setup();
    http.expectOne(URL).flush({ subscribed: false, emailVerified: true });
    fixture.detectChanges();
    sw().click();
    sw().click();
    http.expectOne((r) => r.method === 'PUT').flush({ subscribed: true, emailVerified: true });
  });

  it('says email waits for a confirmed address', () => {
    const { fixture, http, el } = setup();
    http.expectOne(URL).flush({ subscribed: true, emailVerified: false });
    fixture.detectChanges();
    expect(el.querySelector('[data-testid="marketing-unverified"]')!.textContent).toContain('confirmed');
  });

  it('offers a retry when it cannot load', () => {
    const { fixture, http, el } = setup();
    http.expectOne(URL).flush('no', { status: 500, statusText: 'Server Error' });
    fixture.detectChanges();
    (el.querySelector('[role="alert"] button') as HTMLButtonElement).click();
    http.expectOne(URL).flush({ subscribed: false, emailVerified: true });
    fixture.detectChanges();
    expect(el.querySelector('[data-testid="marketing-switch"]')).toBeTruthy();
  });
});
