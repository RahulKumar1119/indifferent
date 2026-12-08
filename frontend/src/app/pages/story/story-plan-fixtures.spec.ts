// Shared test data for the Story2Shorts screens. A .spec.ts file so it stays out
// of the production build; it holds no tests of its own.
import { PostCopyService } from '../../shared/post-copy/post-copy.service';
import { Component } from '@angular/core';
import { HttpErrorResponse, HttpHeaders } from '@angular/common/http';
import { ActivatedRoute, convertToParamMap } from '@angular/router';
import {
  LucideCheck,
  LucideChevronDown,
  LucideChevronUp,
  LucideCircleX,
  LucideClock,
  LucideDownload,
  LucideFilm,
  LucideImage,
  LucideLoader2,
  LucideMerge,
  LucideScissors,
  LucideSearch,
  LucideSquare,
  LucideTrash2,
  LucideVolume2,
  LucideTriangleAlert,
  LucideSparkles,
  LucideWandSparkles,
  LucideX,
  LucideUpload,
  LucideArrowUpRight,
  provideLucideIcons,
} from '@lucide/angular';
import { of } from 'rxjs';
import { StoryPlanService } from './story-plan.service';
import {
  StockAsset,
  StockAttribution,
  StockSearchResponse,
  StoryPlanLimits,
  StoryPlanRecord,
} from './story-plan.models';

export const STORY_ICONS = provideLucideIcons(
  LucideCheck,
  LucideChevronDown,
  LucideChevronUp,
  LucideMerge,
  LucideScissors,
  LucideCircleX,
  LucideClock,
  LucideDownload,
  LucideFilm,
  LucideImage,
  LucideLoader2,
  LucideSearch,
  LucideSquare,
  LucideTrash2,
  LucideVolume2,
  LucideSquare,
  LucideTriangleAlert,
  LucideSparkles,
  LucideVolume2,
  LucideWandSparkles,
  LucideX,
  LucideUpload,
  LucideArrowUpRight,
);

/** planRecord with scene 1's picture chosen by the plan (#302) and scene 2's by the user. */
export function autoPickedRecord(over: Partial<StoryPlanRecord> = {}): StoryPlanRecord {
  const rec = planRecord(over);
  rec.plan!.scenes[0] = { ...rec.plan!.scenes[0], mediaSource: 'auto' };
  return rec;
}

/** Stands in for the navbar, which needs the whole auth stack. */
@Component({ selector: 'app-navbar', standalone: true, template: '' })
export class NavbarStub {}

export function asset(over: Partial<StockAsset> = {}): StockAsset {
  const id = over.id ?? '101';
  const provider = over.provider ?? 'pixabay';
  const type = over.type ?? 'photo';
  return {
    provider,
    type,
    id,
    previewUrl: `https://cdn.example/${provider}/${id}.jpg`,
    pageUrl: `https://${provider}.example/${id}`,
    width: 1280,
    height: 1920,
    orientation: 'portrait',
    alt: `A picture numbered ${id}`,
    author: 'Jo Doe',
    credit: `${type === 'video' ? 'Video' : 'Photo'} ${id} by Jo Doe on ${provider === 'pexels' ? 'Pexels' : 'Pixabay'}`,
    ...(type === 'video' ? { playUrl: `https://cdn.example/${provider}/${id}.mp4`, duration: 9 } : {}),
    ...over,
  };
}

export const PEXELS_CREDIT: StockAttribution = { provider: 'pexels', text: 'Photos provided by Pexels', url: 'https://www.pexels.com' };
export const PIXABAY_CREDIT: StockAttribution = { provider: 'pixabay', text: 'Photos provided by Pixabay', url: 'https://pixabay.com' };

/** A ready plan with three scenes: a saved photo, a saved clip, and no picture. */
export function planRecord(over: Partial<StoryPlanRecord> = {}): StoryPlanRecord {
  return {
    planId: 'plan-1',
    status: 'ready',
    model: 'kimi',
    revision: 1,
    createdAt: '2026-10-30T10:00:00Z',
    updatedAt: '2026-10-30T10:00:00Z',
    plan: {
      language: 'en',
      hook: 'The lighthouse stood alone.',
      totalSeconds: 15.7,
      scenes: [
        {
          narration: 'The lighthouse stood alone on the cliff.',
          description: 'A white lighthouse on a stormy cliff',
          keywords: ['lighthouse', 'cliff', 'storm', 'ignored fourth'],
          mediaType: 'photo',
          duration: 6.2,
          media: { provider: 'pixabay', type: 'photo', id: '101' },
        },
        {
          narration: 'Every night the keeper climbed the stairs.',
          description: 'A spiral staircase inside a lighthouse',
          keywords: ['spiral staircase', 'lamp'],
          mediaType: 'video',
          duration: 5.1,
          media: { provider: 'pexels', type: 'video', id: '202' },
        },
        {
          narration: 'One morning the sea was calm again.',
          description: 'A calm sea at sunrise',
          keywords: ['calm sea', 'sunrise'],
          mediaType: 'photo',
          duration: 4.4,
        },
      ],
    },
    media: [
      { provider: 'pixabay', type: 'photo', id: '101', asset: asset({ id: '101' }) },
      { provider: 'pexels', type: 'video', id: '202', asset: asset({ id: '202', provider: 'pexels', type: 'video' }) },
      null,
    ],
    mediaAttributions: [PEXELS_CREDIT, PIXABAY_CREDIT],
    ...over,
  };
}

export function searchResponse(over: Partial<StockSearchResponse> = {}): StockSearchResponse {
  return {
    assets: [asset({ id: '301' }), asset({ id: '302' }), asset({ id: '303', provider: 'pexels' })],
    attributions: [PEXELS_CREDIT, PIXABAY_CREDIT],
    page: 1,
    perPage: 12,
    hasMore: false,
    ...over,
  };
}

export const LIMITS: StoryPlanLimits = {
  enabled: true,
  minStoryChars: 30,
  maxStoryChars: 5000,
  minScenes: 2,
  maxScenes: 10,
  maxTotalSeconds: 90,
  perHour: 20,
};

/** What the API returns for a failure. `status` 0 is no response at all. */
export function httpError(status: number, code = '', message = '', details?: unknown): HttpErrorResponse {
  return new HttpErrorResponse({
    status,
    error: status === 0 ? new ProgressEvent('error') : { code, message, ...(details ? { details } : {}) },
    headers: new HttpHeaders(),
  });
}

/** One failure per status and code the backend can answer, for table tests. */
export const API_FAILURES: { name: string; error: HttpErrorResponse; title: string }[] = [
  { name: 'rate limited', error: httpError(429, 'RATE_LIMITED', '', { retryAfter: 1740 }), title: "You've used this hour's plans" },
  { name: 'planner busy', error: httpError(503, 'PLAN_UNAVAILABLE'), title: 'The planner is busy' },
  { name: 'planner too slow', error: httpError(504, 'PLAN_TIMEOUT'), title: 'The planner took too long' },
  { name: 'unusable plan', error: httpError(502, 'PLAN_FAILED'), title: "The planner didn't return a usable plan" },
  { name: 'offline', error: httpError(0), title: "You're offline" },
];

export type ServiceSpy = jasmine.SpyObj<StoryPlanService>;

export function serviceSpy(): ServiceSpy {
  const spy = jasmine.createSpyObj<StoryPlanService>('StoryPlanService', ['getLimits', 'create', 'get', 'save', 'search', 'previewVoice']);
  spy.getLimits.and.returnValue(of(LIMITS));
  return spy;
}

export function routeFor(id: string) {
  return {
    provide: ActivatedRoute,
    useValue: { paramMap: of(convertToParamMap({ id })), snapshot: { paramMap: convertToParamMap({ id }) } },
  };
}

/** Lets pending promises and signal effects settle, then renders. */
export async function settle(fixture: { detectChanges(): void; whenStable(): Promise<unknown> }): Promise<void> {
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
}

// ---------------------------------------------------------------------------
// The video made from a plan.

import { StoryVideoService } from './story-video.service';
import { MusicLimits, StoryVideo, StoryVideoLimits } from './story-video.models';

export const VIDEO_LIMITS: StoryVideoLimits = {
  enabled: true,
  maxActive: 2,
  perDay: 10,
  maxSeconds: 90,
  voices: { en: ['Joanna', 'Matthew', 'Amy', 'Brian', 'Aditi'], hi: ['Aditi'] },
};

/** The music limits while background music is on (#334), mirroring backend/internal/music. */
export const MUSIC_LIMITS: MusicLimits = {
  enabled: true,
  upload: true,
  formats: ['audio/mpeg', 'audio/mp4', 'audio/wav'],
  maxUploadBytes: 25 * 1024 * 1024,
  dailyUploads: 20,
  defaultVolume: 0.25,
  library: 'curated',
};

export function video(over: Partial<StoryVideo> = {}): StoryVideo {
  return {
    jobId: 'job-1',
    planId: 'plan-1',
    planRevision: 1,
    status: 'queued',
    progress: 0,
    language: 'en',
    voice: 'Joanna',
    caption: { preset: 'bold' },
    createdAt: '2026-10-31T10:00:00Z',
    updatedAt: '2026-10-31T10:00:00Z',
    ...over,
  };
}

export const rendering = (over: Partial<StoryVideo> = {}) => video({ status: 'rendering', progress: 62, totalSeconds: 41.2, ...over });

export const completed = (over: Partial<StoryVideo> = {}) =>
  video({ status: 'completed', progress: 100, totalSeconds: 41.2, completedAt: '2026-10-31T10:03:00Z', ...over });

export const failed = (over: Partial<StoryVideo> = {}) =>
  video({
    status: 'failed',
    progress: 25,
    failedStage: 'preparing',
    errorCode: 'INTERNAL',
    error: 'Something went wrong on our side while making the video. Try again.',
    ...over,
  });

export const cancelledVideo = (over: Partial<StoryVideo> = {}) =>
  failed({ errorCode: 'CANCELLED', error: 'You cancelled this video.', failedStage: 'rendering', ...over });

export type VideoServiceSpy = jasmine.SpyObj<StoryVideoService>;

/** A video service that knows no videos for the plan and has the limits. */
export function videoServiceSpy(): VideoServiceSpy {
  const spy = jasmine.createSpyObj<StoryVideoService>('StoryVideoService', [
    'getLimits',
    'create',
    'get',
    'listForPlan',
    'cancel',
    'remove',
    'download',
    'musicLibrary',
    'musicUploadLink',
    'putMusic',
  ]);
  spy.getLimits.and.returnValue(of(VIDEO_LIMITS));
  spy.listForPlan.and.returnValue(of({ videos: [], hasMore: false }));
  return spy;
}

/** Post copy off, the way a server without the switch answers (#330). */
export function postCopyOffSpy(): jasmine.SpyObj<PostCopyService> {
  const spy = jasmine.createSpyObj<PostCopyService>('PostCopyService', ['view', 'list', 'write', 'save']);
  spy.view.and.returnValue(of({ enabled: false, platforms: [], saved: null, dailyLimit: 20 }));
  spy.list.and.returnValue(of({ enabled: false, platforms: [], saved: {}, dailyLimit: 20 }));
  return spy;
}
