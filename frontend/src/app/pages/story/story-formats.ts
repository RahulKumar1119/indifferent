import { StoryFormat, StoryPlan } from './story-plan.models';

/**
 * The story formats (#332) as the page offers them. The API is the authority on
 * what it accepts; this is the copy and the light parsing the form needs to
 * explain each format and preview it while the person types.
 */
export interface FormatOption {
  value: StoryFormat;
  label: string;
  /** One line under the label in the picker. */
  blurb: string;
  /** The label and hint of the text box for this format. */
  textLabel: string;
  textHint: string;
  placeholder: string;
}

export const FORMAT_OPTIONS: readonly FormatOption[] = [
  {
    value: 'story',
    label: 'Story',
    blurb: 'Split into scenes, each with its own picture and narration.',
    textLabel: 'Your story',
    textHint: 'Write in English or Hindi. The narration stays in your language. The words used to search for pictures are made in English.',
    placeholder: '',
  },
  {
    value: 'reddit',
    label: 'Post read aloud',
    blurb: 'A title on a plain card, then the post read word for word over a background.',
    textLabel: 'The post',
    textHint: 'Write in English or Hindi. Every word is read as you wrote it, so check it before you go on.',
    placeholder: 'It started a month ago, when the first note appeared on my car...',
  },
  {
    value: 'dialogue',
    label: 'Dialogue',
    blurb: 'Two speakers, each with their own voice, and captions.',
    textLabel: 'The dialogue',
    textHint: 'One line each, starting with the speaker\'s name and a colon. Two speakers, in English.',
    placeholder: 'Sam: Are you awake?\nRiya: It is three in the morning. Go back to sleep.',
  },
  {
    value: 'chat',
    label: 'Chat story',
    blurb: 'A text-message conversation, message by message, with typing and sound.',
    textLabel: 'The conversation',
    textHint: 'One message each, starting with the sender\'s name and a colon. The first name is the other person; the second is you. In English.',
    placeholder: 'Mum: Where are you? It is almost midnight.\nMe: At the station. The last train is late again.',
  },
];

export function formatOption(format: StoryFormat): FormatOption {
  return FORMAT_OPTIONS.find((f) => f.value === format) ?? FORMAT_OPTIONS[0];
}

/** The plan's format; a plan without one is a story. */
export function formatOf(plan: Pick<StoryPlan, 'format'> | null | undefined): StoryFormat {
  return plan?.format ?? 'story';
}

/** Post, dialogue and chat read the person's words over one background. */
export function isVerbatim(format: StoryFormat): boolean {
  return format === 'reddit' || format === 'dialogue' || format === 'chat';
}

/** Dialogue and chat have two speakers. */
export function hasSpeakers(format: StoryFormat): boolean {
  return format === 'dialogue' || format === 'chat';
}

/** What the plan calls one of its scenes, for headings: "Line 3", "Message 3", "Part 3". */
export function lineWord(format: StoryFormat): string {
  switch (format) {
    case 'dialogue':
      return 'Line';
    case 'chat':
      return 'Message';
    case 'reddit':
      return 'Part';
  }
  return 'Scene';
}

export interface PreviewLine {
  speaker: number;
  text: string;
}

export interface ParsedConversation {
  speakers: string[];
  lines: PreviewLine[];
}

/**
 * Reads "Name: words" lines the way the API does, for the preview only: a
 * line without a name continues the one before, names match whatever their
 * case, and a third name is left out of the preview (the API refuses it).
 */
export function parseConversation(text: string): ParsedConversation {
  const speakers: string[] = [];
  const lines: PreviewLine[] = [];
  for (const raw of text.split('\n')) {
    const row = raw.trim();
    if (!row) continue;
    const m = /^([^:]{1,24}):\s*(.*)$/.exec(row);
    const name = m?.[1].trim() ?? '';
    const isName = !!m && name.split(/\s+/).length <= 3 && /\p{L}/u.test(name);
    if (!isName) {
      if (lines.length) lines[lines.length - 1].text += ' ' + row;
      continue;
    }
    let who = speakers.findIndex((s) => s.toLowerCase() === name.toLowerCase()) + 1;
    if (who === 0) {
      if (speakers.length === 2) continue;
      speakers.push(name);
      who = speakers.length;
    }
    lines.push({ speaker: who, text: m![2].trim() });
  }
  return { speakers, lines };
}
