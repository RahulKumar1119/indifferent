import { Injectable, inject } from '@angular/core';
import { HttpContext } from '@angular/common/http';
import { Observable } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../core/interceptors/error.interceptor';

/** GET/PUT /settings/marketing: promotional email (#370). */
export interface MarketingSettings {
  /** True when product tips, feature updates and offers may be emailed. */
  subscribed: boolean;
  /** False when nothing can reach the address yet; the choice is stored either way. */
  emailVerified: boolean;
}

// The Settings page reports failures inline, so skip the global error toast.
const LOCAL_ERRORS = () => new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true);

@Injectable({ providedIn: 'root' })
export class MarketingSettingsService {
  private readonly api = inject(ApiService);

  load(): Observable<MarketingSettings> {
    return this.api.get<MarketingSettings>('/settings/marketing', undefined, true, LOCAL_ERRORS());
  }

  save(subscribed: boolean): Observable<MarketingSettings> {
    return this.api.put<MarketingSettings>('/settings/marketing', { subscribed }, true, LOCAL_ERRORS());
  }
}
