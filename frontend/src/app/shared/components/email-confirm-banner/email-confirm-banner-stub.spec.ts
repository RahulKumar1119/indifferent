import { Component } from '@angular/core';
import { EmailConfirmBannerComponent } from './email-confirm-banner.component';

/**
 * Stands in for the confirm-email banner in page specs: the real one asks the
 * API for the profile. Its own spec tests it. Use
 *   TestBed.overrideComponent(Page, { remove: { imports: [EmailConfirmBannerComponent] }, add: { imports: [EmailBannerStub] } })
 */
@Component({ selector: 'app-email-confirm-banner', standalone: true, template: '<div data-testid="email-banner"></div>' })
export class EmailBannerStub {}

export const WITHOUT_EMAIL_BANNER = { remove: { imports: [EmailConfirmBannerComponent] }, add: { imports: [EmailBannerStub] } };
