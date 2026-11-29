// Pure planning code for the merge video tool: limits, output sizes, reading
// what FFmpeg reports about a file, the choice between a fast join and a
// re-encode, and the FFmpeg arguments for both. Nothing here touches the DOM
// or FFmpeg itself, so every rule can be tested without a browser engine.

export const MAX_FILES = 20;
export const MAX_TOTAL_BYTES = 500 * 1024 * 1024;
export const MAX_OUTPUT_SECONDS = 10 * 60;
export const PHOTO_MIN_SECONDS = 1;
export const PHOTO_MAX_SECONDS = 10;
export const PHOTO_DEFAULT_SECONDS = 3;
export const OUTPUT_FPS = 30;
export const AUDIO_RATE = 44100;
export const MUSIC_FADE_SECONDS = 1;
export const CROSSFADE_SECONDS = 0.5;

export type Shape = 'original' | '9:16' | '1:1' | '16:9' | '4:5';
export type Fit = 'blur' | 'bars' | 'crop';
export type Resolution = 720 | 1080;

export const SHAPES: Shape[] = ['original', '9:16', '1:1', '16:9', '4:5'];

/** What the plan needs to know about one clip. */
export interface PlanClip {
  kind: 'video' | 'image';
  /** Name of the file inside FFmpeg's in-memory disk, for example in0.mp4. */
  inputName: string;
  /** Seconds. For a photo this is the chosen duration. */
  duration: number;
  width: number;
  height: number;
  /** Whether a video has an audio track. Photos have none. */
  hasAudio: boolean;
}

export interface MusicPlan {
  inputName: string;
  /** 0 to 1. */
  volume: number;
  /** True when the clips' own sound plays under the music. */
  keepClipSound: boolean;
}

export interface ConvertOptions {
  shape: Shape;
  fit: Fit;
  resolution: Resolution;
  crossfade: number;
  music: MusicPlan | null;
}

// ---------------------------------------------------------------- limits

/** Output length in seconds once crossfades overlap neighbouring clips. */
export function outputSeconds(durations: number[], crossfade: number): number {
  if (durations.length === 0) return 0;
  const sum = durations.reduce((a, b) => a + b, 0);
  return Math.max(0, sum - (durations.length - 1) * effectiveCrossfade(durations, crossfade));
}

/** A crossfade cannot be longer than half of the shortest clip. */
export function effectiveCrossfade(durations: number[], crossfade: number): number {
  if (crossfade <= 0 || durations.length < 2) return 0;
  const shortest = Math.min(...durations);
  return Math.max(0, Math.min(crossfade, shortest / 2));
}

export interface LimitInput {
  count: number;
  totalBytes: number;
  seconds: number;
}

/** A plain-language message for the first limit that is exceeded, or ''. */
export function limitMessage(input: LimitInput): string {
  if (input.count > MAX_FILES) {
    return `You can join at most ${MAX_FILES} files at a time. Remove some to continue.`;
  }
  if (input.totalBytes > MAX_TOTAL_BYTES) {
    return 'The files add up to more than 500 MB, which is more than a browser can join safely. Remove some to continue.';
  }
  if (input.seconds > MAX_OUTPUT_SECONDS + 0.001) {
    return 'The joined video would be longer than 10 minutes. Remove a clip or shorten a photo to continue.';
  }
  return '';
}

// ------------------------------------------------------------ output size

const even = (n: number): number => Math.max(2, Math.round(n / 2) * 2);

/**
 * Pixel size of the output. The resolution is the short side, so 1080p is
 * 1920x1080 for 16:9 and 1080x1920 for 9:16. "original" follows the first
 * clip's shape, capped to a short side of the chosen resolution.
 */
export function outputSize(shape: Shape, resolution: Resolution, first: { width: number; height: number } | null): { width: number; height: number } {
  let ratio: number;
  switch (shape) {
    case '9:16': ratio = 9 / 16; break;
    case '1:1': ratio = 1; break;
    case '16:9': ratio = 16 / 9; break;
    case '4:5': ratio = 4 / 5; break;
    default: ratio = first && first.width > 0 && first.height > 0 ? first.width / first.height : 16 / 9;
  }
  ratio = Math.min(Math.max(ratio, 0.2), 5);
  if (ratio >= 1) return { width: even(resolution * ratio), height: even(resolution) };
  return { width: even(resolution), height: even(resolution / ratio) };
}

// ----------------------------------------------------------------- probing

export interface Probe {
  video: { codec: string; width: number; height: number; fps: number } | null;
  audio: { codec: string; rate: number; channels: string } | null;
  /** True when the file carries a rotation, which a stream copy would not apply. */
  rotated: boolean;
}

/** Reads the stream lines that `ffmpeg -i file` prints. */
export function parseProbe(log: string): Probe {
  const probe: Probe = { video: null, audio: null, rotated: /displaymatrix|rotate\s*:/i.test(log) };
  for (const line of log.split(/\r?\n/)) {
    if (!probe.video) {
      const v = /Stream #\d+:\d+[^:]*: Video: ([a-z0-9_]+)/i.exec(line);
      // Skip cover art stored as a video stream.
      if (v && !/attached pic/i.test(line)) {
        const size = /,\s*(\d{2,5})x(\d{2,5})/.exec(line);
        const fps = /([\d.]+)\s*fps/.exec(line);
        probe.video = {
          codec: v[1].toLowerCase(),
          width: size ? Number(size[1]) : 0,
          height: size ? Number(size[2]) : 0,
          fps: fps ? Number(fps[1]) : 0,
        };
        continue;
      }
    }
    if (!probe.audio) {
      const a = /Stream #\d+:\d+[^:]*: Audio: ([a-z0-9_]+)/i.exec(line);
      if (a) {
        const rate = /(\d+)\s*Hz/.exec(line);
        const ch = /Hz,\s*([^,]+)/.exec(line);
        probe.audio = { codec: a[1].toLowerCase(), rate: rate ? Number(rate[1]) : 0, channels: ch ? ch[1].trim() : '' };
      }
    }
  }
  return probe;
}

/** Splits what `ffmpeg -i a -i b ...` prints into one probe per input, in order. */
export function parseProbes(log: string, count: number): Probe[] {
  const sections: string[] = Array(count).fill('');
  let current = -1;
  for (const line of log.split(/\r?\n/)) {
    const m = /^Input #(\d+),/.exec(line);
    if (m) current = Number(m[1]);
    else if (/^(Output #|Stream mapping:|At least one output)/.test(line)) current = -1;
    if (current >= 0 && current < count) sections[current] += line + '\n';
  }
  return sections.map(parseProbe);
}

/**
 * True when the clips can be joined by copying their streams: all videos with
 * the same H.264 video, the same frame rate and size, and the same AAC audio
 * (or none at all), and nothing that needs a new render.
 */
export function canFastJoin(probes: Probe[], clipKinds: Array<'video' | 'image'>, options: { shape: Shape; crossfade: number; music: boolean }): boolean {
  if (probes.length < 2 || probes.length !== clipKinds.length) return false;
  if (clipKinds.some((k) => k !== 'video')) return false;
  if (options.shape !== 'original' || options.crossfade > 0 || options.music) return false;
  const first = probes[0];
  if (!first.video || first.video.codec !== 'h264' || !first.video.width || !first.video.height) return false;
  if (first.audio && first.audio.codec !== 'aac') return false;
  return probes.every((p) => {
    if (!p.video || p.rotated) return false;
    if (p.video.codec !== first.video!.codec || p.video.width !== first.video!.width || p.video.height !== first.video!.height) return false;
    if (Math.abs(p.video.fps - first.video!.fps) > 0.01) return false;
    if (!!p.audio !== !!first.audio) return false;
    if (p.audio && first.audio && (p.audio.codec !== first.audio.codec || p.audio.rate !== first.audio.rate || p.audio.channels !== first.audio.channels)) return false;
    return true;
  });
}

/** The concat list and arguments for a join that copies the streams. */
export function buildFastJoin(inputNames: string[]): { list: string; args: string[] } {
  const list = inputNames.map((n) => `file '${n}'\n`).join('');
  return {
    list,
    args: ['-f', 'concat', '-safe', '0', '-i', 'list.txt', '-c', 'copy', '-movflags', '+faststart', 'out.mp4'],
  };
}

// ------------------------------------------------------------ re-encoding

const num = (n: number): string => String(Math.round(n * 1000) / 1000);

function videoChain(index: number, clip: PlanClip, w: number, h: number, fit: Fit): string {
  const src = `[${index}:v]`;
  const finish = `setsar=1,fps=${OUTPUT_FPS},format=yuv420p,trim=0:${num(clip.duration)},setpts=PTS-STARTPTS[v${index}]`;
  if (fit === 'crop') {
    return `${src}scale=${w}:${h}:force_original_aspect_ratio=increase,crop=${w}:${h},${finish}`;
  }
  if (fit === 'bars') {
    return `${src}scale=${w}:${h}:force_original_aspect_ratio=decrease,pad=${w}:${h}:(ow-iw)/2:(oh-ih)/2:black,${finish}`;
  }
  // The blurred background is blurred at a small size and scaled back up, which is far cheaper than blurring full frames.
  return (
    `${src}split=2[bg${index}][fg${index}];` +
    `[bg${index}]scale=${w}:${h}:force_original_aspect_ratio=increase,crop=${w}:${h},scale=trunc(iw/16)*2:trunc(ih/16)*2,boxblur=3:1,scale=${w}:${h}[bb${index}];` +
    `[fg${index}]scale=${w}:${h}:force_original_aspect_ratio=decrease[fs${index}];` +
    `[bb${index}][fs${index}]overlay=(W-w)/2:(H-h)/2,${finish}`
  );
}

function audioChain(index: number, clip: PlanClip): string {
  const d = num(clip.duration);
  if (clip.kind === 'video' && clip.hasAudio) {
    return `[${index}:a]aresample=${AUDIO_RATE},aformat=sample_fmts=fltp:channel_layouts=stereo,apad=whole_dur=${d},atrim=0:${d},asetpts=PTS-STARTPTS[a${index}]`;
  }
  return `anullsrc=r=${AUDIO_RATE}:cl=stereo,atrim=0:${d},asetpts=PTS-STARTPTS[a${index}]`;
}

/** FFmpeg arguments that render every clip to one common format and join them. */
export function buildConvert(clips: PlanClip[], options: ConvertOptions): { args: string[]; width: number; height: number; seconds: number } {
  if (clips.length === 0) throw new Error('Add at least one clip first.');
  const { width, height } = outputSize(options.shape, options.resolution, clips[0]);
  const durations = clips.map((c) => c.duration);
  const xf = effectiveCrossfade(durations, options.crossfade);
  const seconds = outputSeconds(durations, xf);

  const args: string[] = [];
  clips.forEach((clip) => {
    if (clip.kind === 'image') {
      args.push('-loop', '1', '-framerate', String(OUTPUT_FPS), '-t', num(clip.duration), '-i', clip.inputName);
    } else {
      args.push('-i', clip.inputName);
    }
  });
  const musicIndex = clips.length;
  if (options.music) args.push('-stream_loop', '-1', '-i', options.music.inputName);

  const parts: string[] = [];
  // Music that replaces the clips' sound makes their audio unnecessary, so it is left out of the graph.
  const clipSound = !options.music || options.music.keepClipSound;
  clips.forEach((clip, i) => {
    parts.push(videoChain(i, clip, width, height, options.fit));
    if (clipSound) parts.push(audioChain(i, clip));
  });

  let vLabel: string;
  let aLabel = '';
  if (clips.length === 1) {
    vLabel = '[v0]';
    aLabel = '[a0]';
  } else if (xf > 0) {
    let vPrev = '[v0]';
    let aPrev = '[a0]';
    let elapsed = 0;
    for (let i = 1; i < clips.length; i++) {
      elapsed += clips[i - 1].duration;
      const offset = elapsed - i * xf;
      const last = i === clips.length - 1;
      const vOut = last ? '[vj]' : `[vx${i}]`;
      const aOut = last ? '[aj]' : `[ax${i}]`;
      parts.push(`${vPrev}[v${i}]xfade=transition=fade:duration=${num(xf)}:offset=${num(offset)}${vOut}`);
      if (clipSound) parts.push(`${aPrev}[a${i}]acrossfade=d=${num(xf)}${aOut}`);
      vPrev = vOut;
      aPrev = aOut;
    }
    vLabel = '[vj]';
    aLabel = '[aj]';
  } else {
    const inputs = clips.map((_, i) => (clipSound ? `[v${i}][a${i}]` : `[v${i}]`)).join('');
    parts.push(`${inputs}concat=n=${clips.length}:v=1:a=${clipSound ? 1 : 0}[vj]${clipSound ? '[aj]' : ''}`);
    vLabel = '[vj]';
    aLabel = '[aj]';
  }

  if (options.music) {
    const fade = Math.min(MUSIC_FADE_SECONDS, seconds);
    const fadeStart = Math.max(0, seconds - fade);
    const vol = Math.min(1, Math.max(0, options.music.volume));
    parts.push(
      `[${musicIndex}:a]aresample=${AUDIO_RATE},aformat=sample_fmts=fltp:channel_layouts=stereo,volume=${num(vol)},afade=t=out:st=${num(fadeStart)}:d=${num(fade)}[mu]`,
    );
    if (options.music.keepClipSound) {
      // amix divides every input by the number of inputs; volume=2 puts the clips back to their own level.
      parts.push(`${aLabel}[mu]amix=inputs=2:duration=first:dropout_transition=0,volume=2,alimiter=limit=0.95[ao]`);
      aLabel = '[ao]';
    } else {
      aLabel = '[mu]';
    }
  }

  args.push(
    '-filter_complex', parts.join(';'),
    '-map', vLabel, '-map', aLabel,
    '-c:v', 'libx264', '-preset', 'veryfast', '-crf', '23', '-pix_fmt', 'yuv420p', '-r', String(OUTPUT_FPS),
    '-c:a', 'aac', '-b:a', '160k', '-ar', String(AUDIO_RATE),
    '-movflags', '+faststart',
    '-t', num(seconds),
    'out.mp4',
  );
  return { args, width, height, seconds };
}

// ------------------------------------------------------------ small helpers

/** Seconds read from an FFmpeg progress line such as `time=00:01:02.50`, or null. */
export function parseProgressSeconds(line: string): number | null {
  const m = /time=(\d+):(\d{2}):(\d{2}(?:\.\d+)?)/.exec(line);
  if (!m) return null;
  return Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3]);
}

export function formatClock(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/** Moves one item, returning a new list. Out-of-range moves return the list unchanged. */
export function moveItem<T>(list: T[], from: number, to: number): T[] {
  if (from < 0 || from >= list.length || to < 0 || to >= list.length || from === to) return list;
  const copy = list.slice();
  const [item] = copy.splice(from, 1);
  copy.splice(to, 0, item);
  return copy;
}

export function fileExtension(name: string, type: string): string {
  const fromName = /\.([a-z0-9]{1,5})$/i.exec(name)?.[1]?.toLowerCase();
  if (fromName) return fromName;
  if (type === 'video/webm') return 'webm';
  if (type === 'video/quicktime') return 'mov';
  if (type === 'image/png') return 'png';
  if (type === 'image/webp') return 'webp';
  if (type === 'image/jpeg') return 'jpg';
  if (type.startsWith('audio/')) return 'm4a';
  return 'mp4';
}
