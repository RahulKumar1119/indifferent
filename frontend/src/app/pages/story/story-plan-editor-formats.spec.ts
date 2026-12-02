import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { NavbarComponent } from '../../shared/components/navbar/navbar.component';
import { PostCopyService } from '../../shared/post-copy/post-copy.service';
import { StoryPlanEditorComponent } from './story-plan-editor.component';
import { StoryPlanRecord } from './story-plan.models';
import { StoryPlanService } from './story-plan.service';
import { StoryVideoService } from './story-video.service';
import {
  NavbarStub,
  STORY_ICONS,
  ServiceSpy,
  VideoServiceSpy,
  asset,
  planRecord,
  postCopyOffSpy,
  routeFor,
  searchResponse,
  serviceSpy,
  settle,
  videoServiceSpy,
} from './story-plan-fixtures.spec';

function dialogueRecord(over: Partial<StoryPlanRecord> = {}): StoryPlanRecord {
  return planRecord({
    plan: {
      format: 'dialogue',
      language: 'en',
      hook: 'Are you awake?',
      speakers: [{ name: 'Sam' }, { name: 'Riya' }],
      backgroundKeywords: ['dark kitchen', 'night'],
      backgroundType: 'video',
      scenes: [
        { narration: 'Are you awake?', description: '', keywords: [], mediaType: 'video', duration: 2, speaker: 1 },
        { narration: 'It is three in the morning.', description: '', keywords: [], mediaType: 'video', duration: 2.5, speaker: 2 },
      ],
      totalSeconds: 4.5,
    },
    ...over,
  });
}

describe('StoryPlanEditorComponent with a story format (#332)', () => {
  let service: ServiceSpy;
  let videoService: VideoServiceSpy;
  let fixture: ComponentFixture<StoryPlanEditorComponent>;
  let el: HTMLElement;

  async function create(record: StoryPlanRecord = dialogueRecord()): Promise<void> {
    service = serviceSpy();
    videoService = videoServiceSpy();
    service.get.and.returnValue(of(record));
    service.search.and.returnValue(of(searchResponse()));
    TestBed.overrideComponent(StoryPlanEditorComponent, { remove: { imports: [NavbarComponent] }, add: { imports: [NavbarStub] } });
    await TestBed.configureTestingModule({
      imports: [StoryPlanEditorComponent],
      providers: [
        provideRouter([]),
        routeFor('plan-1'),
        { provide: StoryPlanService, useValue: service },
        { provide: StoryVideoService, useValue: videoService },
        { provide: PostCopyService, useValue: postCopyOffSpy() },
        STORY_ICONS,
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(StoryPlanEditorComponent);
    el = fixture.nativeElement;
    await settle(fixture);
  }

  afterEach(() => {
    el?.querySelector('dialog')?.close();
    document.head.querySelectorAll('meta[name="robots"], link[rel="canonical"]').forEach((n) => n.remove());
  });

  const text = () => el.textContent!.replace(/\s+/g, ' ');
  const button = (label: RegExp, root: ParentNode = el) => Array.from(root.querySelectorAll('button')).find((b) => label.test(b.textContent!));

  it('shows lines with their speakers, and one background instead of a picture per line', async () => {
    await create();
    const cards = el.querySelectorAll('app-story-scene-card');
    expect(cards.length).toBe(2);
    expect(cards[0].querySelector('h3')!.textContent!.replace(/\s+/g, ' ')).toContain('Line 1, Sam');
    expect(cards[1].querySelector('h3')!.textContent).toContain('Riya');
    expect(button(/Choose picture/)).toBeUndefined();
    expect(el.querySelector('[data-testid="tools"]')).toBeNull();
    expect(text()).not.toContain('Search words');
    expect(el.querySelector('[data-testid="background-state"]')!.textContent).toContain('No background yet');
    expect(el.querySelector('[data-testid="speakers"]')!.textContent).toContain('Sam and Riya');
    expect(el.querySelector('app-story-format-preview')).not.toBeNull();
    expect(text()).toContain('Choose a background for the video, then save.');
  });

  it('chooses a background with the suggested search words, and saves it', async () => {
    await create();
    service.save.and.returnValue(of(dialogueRecord({ revision: 2 })));
    button(/Choose background/)!.click();
    await settle(fixture);
    const dialog = el.querySelector('dialog')!;
    expect(dialog.querySelector('#picker-title')!.textContent).toContain('for the background');
    expect(service.search.calls.mostRecent().args[0].q).toBe('dark kitchen night');
    dialog.querySelectorAll<HTMLButtonElement>('[data-testid="results"] > li button')[0].click();
    await settle(fixture);
    expect(el.querySelector('[data-testid="background-edited"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="save-status"]')!.textContent).toContain('The background has changes that are not saved');
    button(/Save changes/)!.click();
    await settle(fixture);
    const args = service.save.calls.mostRecent().args;
    const first = searchResponse().assets[0];
    expect(args[4]).toEqual({ media: { provider: first.provider, type: first.type, id: first.id } });
  });

  it('removes a saved background as a change to save', async () => {
    const rec = dialogueRecord();
    rec.plan!.background = { provider: 'pexels', type: 'video', id: '5' };
    rec.backgroundMedia = { provider: 'pexels', type: 'video', id: '5', asset: asset({ id: '5', type: 'video' }) };
    await create(rec);
    expect(el.querySelector('[data-testid="background-state"]')!.textContent).toContain('plays behind the whole video');
    expect(text()).not.toContain('Choose a background for the video, then save.');
    service.save.and.returnValue(of(dialogueRecord({ revision: 2 })));
    button(/Remove background/)!.click();
    await settle(fixture);
    button(/Save changes/)!.click();
    await settle(fixture);
    expect(service.save.calls.mostRecent().args[4]).toEqual({ clear: true });
  });

  it('calls a post\u2019s first part its title', async () => {
    const rec = dialogueRecord();
    rec.plan = { ...rec.plan!, format: 'reddit', title: 'The notes on my car', speakers: undefined };
    rec.plan.scenes = rec.plan.scenes.map((s) => ({ ...s, speaker: undefined }));
    await create(rec);
    expect(el.querySelector('#hook-label')!.textContent).toContain('Title');
    expect(el.querySelector('.hook')!.textContent).toContain('The notes on my car');
    expect(el.querySelectorAll('app-story-scene-card')[0].querySelector('h3')!.textContent).toContain('Part 1');
  });
});
