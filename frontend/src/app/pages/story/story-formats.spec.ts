import { ComponentFixture, TestBed } from '@angular/core/testing';
import { HttpClient } from '@angular/common/http';
import { HttpErrorResponse } from '@angular/common/http';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { ApiService } from '../../core/services/api.service';
import { describeProblem } from './story-plan-problem';
import { FORMAT_OPTIONS, formatOf, isVerbatim, lineWord, parseConversation } from './story-formats';
import { StoryFormatPreviewComponent } from './story-format-preview.component';
import { StoryPlanPageComponent } from './story-plan-page.component';
import { StoryPlanService } from './story-plan.service';
import { videoBlocker } from './story-video-blockers';
import { StoryVideoOptionsComponent } from './story-video-options.component';
import { NEW_JOB_CAPTION_STYLE } from '../../shared/caption-style';
import { LIMITS, NavbarStub, STORY_ICONS, ServiceSpy, httpError, planRecord, serviceSpy, settle } from './story-plan-fixtures.spec';
import { WITHOUT_EMAIL_BANNER } from '../../shared/components/email-confirm-banner/email-confirm-banner-stub.spec';

const DIALOGUE = 'Sam: Are you awake? I heard something.\nRiya: It is three in the morning.\nSo go back to sleep.\nsam: I mean it.';

describe('story formats (#332)', () => {
  describe('parseConversation', () => {
    it('reads two speakers, joins wrapped lines and matches names whatever their case', () => {
      const p = parseConversation(DIALOGUE);
      expect(p.speakers).toEqual(['Sam', 'Riya']);
      expect(p.lines.map((l) => l.speaker)).toEqual([1, 2, 1]);
      expect(p.lines[1].text).toBe('It is three in the morning. So go back to sleep.');
    });

    it('does not take a time or a long phrase for a name, and leaves a third speaker out', () => {
      const p = parseConversation('Sam: the bus is at 10:30\nI told her this once: no\nRiya: fine\nAlex: hello');
      expect(p.speakers).toEqual(['Sam', 'Riya']);
      expect(p.lines[0].text).toContain('10:30');
      expect(p.lines[0].text).toContain('I told her this once: no');
    });
  });

  it('names lines by format and treats a plan without a format as a story', () => {
    expect(formatOf({})).toBe('story');
    expect(isVerbatim('story')).toBeFalse();
    expect(['reddit', 'dialogue', 'chat'].every((f) => isVerbatim(f as never))).toBeTrue();
    expect(lineWord('chat')).toBe('Message');
    expect(lineWord('dialogue')).toBe('Line');
    expect(lineWord('reddit')).toBe('Part');
  });

  it('copy uses no em dashes and names no other site', () => {
    const copy = JSON.stringify(FORMAT_OPTIONS.map(({ value: _value, ...words }) => words));
    expect(copy).not.toContain('\u2014');
    expect(copy.toLowerCase()).not.toContain('reddit');
  });

  describe('the service', () => {
    let api: jasmine.SpyObj<ApiService>;
    beforeEach(() => {
      api = jasmine.createSpyObj<ApiService>('ApiService', ['post', 'put', 'get']);
      api.post.and.returnValue(of({} as never));
      api.put.and.returnValue(of({} as never));
      TestBed.configureTestingModule({ providers: [{ provide: ApiService, useValue: api }, { provide: HttpClient, useValue: {} }] });
    });

    it('sends a story as before, and the format and title only when needed', () => {
      const s = TestBed.inject(StoryPlanService);
      s.create('a story').subscribe();
      s.create('Sam: hi\nRiya: yo', 'chat').subscribe();
      s.create('the body', 'reddit', 'The title').subscribe();
      expect(api.post.calls.argsFor(0)[1]).toEqual({ story: 'a story' });
      expect(api.post.calls.argsFor(1)[1]).toEqual({ story: 'Sam: hi\nRiya: yo', format: 'chat' });
      expect(api.post.calls.argsFor(2)[1]).toEqual({ story: 'the body', format: 'reddit', title: 'The title' });
    });

    it('sends a background change with a save', () => {
      const s = TestBed.inject(StoryPlanService);
      s.save('p', 2, [{}], [], { media: { provider: 'pexels', type: 'video', id: '9' } }).subscribe();
      s.save('p', 3, [{}], [], { clear: true }).subscribe();
      expect(api.put.calls.argsFor(0)[1]).toEqual({ revision: 2, scenes: [{}], background: { provider: 'pexels', type: 'video', id: '9' } });
      expect(api.put.calls.argsFor(1)[1]).toEqual({ revision: 3, scenes: [{}], clearBackground: true });
    });
  });

  it('shows a refusal of the content check in fixed words', () => {
    const p = describeProblem(httpError(422, 'CONTENT_REFUSED', 'This text cannot be made into a video because it seems to contain hateful content. Edit it and try again.'), 'create');
    expect(p.kind).toBe('refused');
    expect(p.retryable).toBeFalse();
    expect(p.message).toContain('hateful content');
    expect(describeProblem(new HttpErrorResponse({ status: 422 }), 'create').kind).toBe('failed');
  });

  describe('videoBlocker for a format plan', () => {
    const dialogue = (over: object = {}) =>
      planRecord({
        plan: { format: 'dialogue', language: 'en', hook: 'Hi', speakers: [{ name: 'Sam' }, { name: 'Riya' }], scenes: [{ narration: 'Hi', description: '', keywords: [], mediaType: 'video', duration: 2, speaker: 1 }], totalSeconds: 2, ...over },
      });
    it('asks for a background, not a picture per line', () => {
      expect(videoBlocker(dialogue(), false)).toBe('Choose a background for the video, then save.');
      expect(videoBlocker(dialogue({ background: { provider: 'pexels', type: 'video', id: '1' } }), false)).toBe('');
    });
    it('says when the background is gone', () => {
      const rec = dialogue({ background: { provider: 'pexels', type: 'video', id: '1' } });
      rec.backgroundMedia = { provider: 'pexels', type: 'video', id: '1', status: 'unavailable' };
      expect(videoBlocker(rec, false)).toContain('no longer has it');
    });
  });

  describe('the form', () => {
    let service: ServiceSpy;
    let fixture: ComponentFixture<StoryPlanPageComponent>;
    let el: HTMLElement;

    async function create(formats = ['story', 'reddit', 'dialogue', 'chat']): Promise<void> {
      service = serviceSpy();
      service.getLimits.and.returnValue(of({ ...LIMITS, formats: formats as never, maxLines: 40 }));
      service.create.and.returnValue(of(planRecord({ planId: 'p-1' })));
      TestBed.overrideComponent(StoryPlanPageComponent, { remove: { imports: [NavbarComponent] }, add: { imports: [NavbarStub] } });
    TestBed.overrideComponent(StoryPlanPageComponent, WITHOUT_EMAIL_BANNER);
      await TestBed.configureTestingModule({
        imports: [StoryPlanPageComponent],
        providers: [provideRouter([]), { provide: StoryPlanService, useValue: service }, STORY_ICONS],
      }).compileComponents();
      spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
      fixture = TestBed.createComponent(StoryPlanPageComponent);
      el = fixture.nativeElement;
      await settle(fixture);
    }

    afterEach(() => document.head.querySelectorAll('meta[name="robots"], link[rel="canonical"]').forEach((n) => n.remove()));

    const choose = async (value: string) => {
      el.querySelector<HTMLInputElement>(`input[name="format"][value="${value}"]`)!.click();
      await settle(fixture);
    };
    const write = async (value: string) => {
      const box = el.querySelector<HTMLTextAreaElement>('#story')!;
      box.value = value;
      box.dispatchEvent(new Event('input'));
      await settle(fixture);
    };
    const submit = async () => {
      el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
      await settle(fixture);
    };

    it('offers no choice when the API offers only stories', async () => {
      await create(['story']);
      expect(el.querySelector('[data-testid="formats"]')).toBeNull();
      expect(el.querySelector('app-story-format-preview')).toBeNull();
    });

    it('offers the formats as a labelled group of radio buttons', async () => {
      await create();
      const group = el.querySelector('fieldset[data-testid="formats"]')!;
      expect(group.querySelector('legend')!.textContent).toContain('Kind of video');
      expect(group.querySelectorAll('input[type="radio"]').length).toBe(4);
      expect(el.querySelector<HTMLInputElement>('input[value="story"]')!.checked).toBeTrue();
    });

    it('plans a dialogue with its format and shows a preview while typing', async () => {
      await create();
      await choose('dialogue');
      expect(el.querySelector('label[for="story"]')!.textContent).toContain('The dialogue');
      await write(DIALOGUE);
      expect(el.querySelector('[data-testid="preview-tag"]')!.textContent).toContain('Sam');
      await submit();
      expect(service.create).toHaveBeenCalledOnceWith(DIALOGUE, 'dialogue', '');
    });

    it('asks for two speakers before sending a chat', async () => {
      await create();
      await choose('chat');
      await write('Just a paragraph of text without any names at all in it, sorry.');
      await submit();
      expect(service.create).not.toHaveBeenCalled();
      expect(el.querySelector('#story-error')!.textContent).toContain('two different names');
    });

    it('needs a title for a post and sends it', async () => {
      await create();
      await choose('reddit');
      const body = 'It started a month ago, when the first note appeared on my car windscreen.';
      await write(body);
      await submit();
      expect(service.create).not.toHaveBeenCalled();
      expect(el.querySelector('#title-error')!.textContent).toContain('Add a title');
      const title = el.querySelector<HTMLInputElement>('#post-title')!;
      title.value = '  The notes on my car ';
      title.dispatchEvent(new Event('input'));
      await settle(fixture);
      expect(el.querySelector('[data-testid="preview-card"]')!.textContent).toContain('The notes on my car');
      await submit();
      expect(service.create).toHaveBeenCalledOnceWith(body, 'reddit', 'The notes on my car');
    });
  });

  describe('the preview', () => {
    it('draws a chat with its header, bubbles on both sides and the next sender typing', async () => {
      await TestBed.configureTestingModule({ imports: [StoryFormatPreviewComponent] }).compileComponents();
      const f = TestBed.createComponent(StoryFormatPreviewComponent);
      f.componentRef.setInput('format', 'chat');
      f.componentRef.setInput('speakers', ['Mum', 'Me']);
      f.componentRef.setInput('lines', [
        { speaker: 1, text: 'Where are you?' },
        { speaker: 2, text: 'At the station.' },
      ]);
      f.detectChanges();
      const el = f.nativeElement as HTMLElement;
      expect(el.querySelector('.head')!.textContent).toContain('Mum');
      expect(el.querySelectorAll('.b.l:not(.typing)').length).toBe(1);
      expect(el.querySelectorAll('.b.r:not(.typing)').length).toBe(1);
      expect(el.querySelector('.b.typing.l')).not.toBeNull();
      expect(el.querySelector('figure')!.getAttribute('aria-label')).toContain('chat bubbles');
      expect(el.querySelector('[data-testid="format-preview"]')!.getAttribute('aria-hidden')).toBe('true');
    });
  });

  describe('the video options for two speakers', () => {
    it('gives each speaker a voice, warns when they match, and drops captions for a chat', async () => {
      await TestBed.configureTestingModule({ imports: [StoryVideoOptionsComponent] }).compileComponents();
      const f = TestBed.createComponent(StoryVideoOptionsComponent);
      f.componentRef.setInput('language', 'en');
      f.componentRef.setInput('voices', ['Joanna', 'Matthew', 'Amy']);
      f.componentRef.setInput('speakers', ['Sam', 'Riya']);
      f.componentRef.setInput('captions', false);
      f.componentRef.setInput('value', { voice: 'Joanna', voices: ['Joanna', 'Matthew'], caption: NEW_JOB_CAPTION_STYLE });
      const emitted: unknown[] = [];
      f.componentInstance.valueChange.subscribe((v) => emitted.push(v));
      f.detectChanges();
      const el = f.nativeElement as HTMLElement;
      expect(el.querySelector('label[for="video-voice-1"]')!.textContent).toContain('Voice for Sam');
      expect(el.querySelector('label[for="video-voice-2"]')!.textContent).toContain('Voice for Riya');
      expect(el.querySelector('[data-testid="no-captions"]')).not.toBeNull();
      expect(el.querySelector('app-caption-studio')).toBeNull();
      const second = el.querySelector<HTMLSelectElement>('#video-voice-2')!;
      second.value = 'Joanna';
      second.dispatchEvent(new Event('change'));
      expect((emitted[0] as { voices: string[] }).voices).toEqual(['Joanna', 'Joanna']);
      f.componentRef.setInput('value', emitted[0]);
      f.detectChanges();
      expect(el.querySelector('[data-testid="same-voice"]')).not.toBeNull();
    });
  });
});
