import { Injectable, inject } from '@angular/core';
import { HttpContext } from '@angular/common/http';
import { Observable } from 'rxjs';
import { ApiService } from '../../core/services/api.service';
import { SUPPRESS_GLOBAL_ERROR } from '../../core/interceptors/error.interceptor';
import { SceneEdit, StockSearchParams, StockSearchResponse, StoryPlanLimits, StoryPlanList, StoryPlanRecord, VoiceTake, StoryFormat, MediaRef } from './story-plan.models';
import { SceneOp } from './story-plan-structure';

// The page reports every failure inline (see describeProblem), so the global
// error toast would only say the same thing twice.
export const INLINE_ERRORS = () => new HttpContext().set(SUPPRESS_GLOBAL_ERROR, true);

/**
 * Story2Shorts API client: /story-plans and /stock-media. The browser talks
 * only to our API; the providers' keys and calls stay in the backend.
 */
/** A change to the background of a post, a dialogue or a chat (#332). */
export interface BackgroundEdit {
  media?: MediaRef;
  clear?: boolean;
}

@Injectable({ providedIn: 'root' })
export class StoryPlanService {
  private readonly api = inject(ApiService);

  /** What the planner accepts. Public, so it answers even when signed out. */
  getLimits(): Observable<StoryPlanLimits> {
    return this.api.get<StoryPlanLimits>('/story-plans/limits', undefined, true, INLINE_ERRORS());
  }

  /** Plans a video from a story. Synchronous on the server: typically 5 to 10 seconds. */
  create(story: string, format: StoryFormat = 'story', title = ''): Observable<StoryPlanRecord> {
    // A story is sent as it always was, so an older API never sees the new fields.
    const body = format === 'story' ? { story } : format === 'reddit' ? { story, format, title } : { story, format };
    return this.api.post<StoryPlanRecord>('/story-plans', body, true, INLINE_ERRORS());
  }

  /** The newest plans (at most 20), for the dashboard. */
  list(): Observable<StoryPlanList> {
    return this.api.get<StoryPlanList>('/story-plans', undefined, true, INLINE_ERRORS());
  }

  get(planId: string): Observable<StoryPlanRecord> {
    return this.api.get<StoryPlanRecord>(`/story-plans/${encodeURIComponent(planId)}`, undefined, true, INLINE_ERRORS());
  }

  /**
   * Saves edits. `scenes` needs exactly one entry per scene, in order, and
   * `revision` must be the one the edit was based on (409 otherwise).
   */
  save(planId: string, revision: number, scenes: SceneEdit[], ops: SceneOp[] = [], background?: BackgroundEdit): Observable<StoryPlanRecord> {
    // With `ops`, `scenes` lines up with the scenes they leave (#326); without, with the saved ones.
    const body: Record<string, unknown> = ops.length ? { revision, ops, scenes } : { revision, scenes };
    if (background?.media) body['background'] = background.media;
    if (background?.clear) body['clearBackground'] = true;
    return this.api.put<StoryPlanRecord>(
      `/story-plans/${encodeURIComponent(planId)}`,
      body,
      true,
      INLINE_ERRORS(),
    );
  }

  /**
   * One scene's narration as audio (#326). `narration` is the text as it is now,
   * saved or not; the API cleans it the way a save would, so what is heard is
   * what a save keeps. Omit `voice` for the language's default.
   */
  previewVoice(planId: string, body: { revision: number; scene: number; narration: string; voice?: string }): Observable<VoiceTake> {
    return this.api.post<VoiceTake>(
      `/story-plans/${encodeURIComponent(planId)}/voice-preview`,
      body,
      true,
      INLINE_ERRORS(),
    );
  }

  /** Photos or clips for one scene. Portrait unless `orientation` says otherwise. */
  search(params: StockSearchParams): Observable<StockSearchResponse> {
    const query: Record<string, string | number> = { q: params.q, type: params.type };
    if (params.provider) query['provider'] = params.provider;
    if (params.orientation) query['orientation'] = params.orientation;
    if (params.page) query['page'] = params.page;
    if (params.perPage) query['perPage'] = params.perPage;
    return this.api.get<StockSearchResponse>('/stock-media/search', query, true, INLINE_ERRORS());
  }
}
