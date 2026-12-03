// The video to GIF tool (#379): its limits and the FFmpeg commands it runs.
// Everything here is pure, so the spec can check it without a browser engine.
//
// A GIF has at most 256 colours, so it is made in two passes, as FFmpeg's own
// guide recommends: the first reads the clip and picks the best palette for
// it, the second draws every frame with that palette. Doing both in one
// command would hold every frame in memory until the palette is known (about
// 350 MB for 20 seconds at 720 px), which a browser tab cannot afford.

/** The longest GIF, in seconds of output (after the speed change). */
export const GIF_MAX_SECONDS = 20;
/** How much of the video is selected when a file is opened. */
export const GIF_DEFAULT_SECONDS = 5;
/** The widest GIF. */
export const GIF_MAX_WIDTH = 720;
/** The largest video accepted. The whole file is copied into the engine's memory. */
export const GIF_MAX_FILE_BYTES = 500 * 1024 * 1024;
/** The shortest selection worth a GIF. */
export const GIF_MIN_SECONDS = 0.2;

export const GIF_WIDTHS = [240, 320, 480, 720] as const;
export const GIF_DEFAULT_WIDTH = 480;
export const GIF_FPS = [5, 8, 10, 12, 15] as const;
export const GIF_DEFAULT_FPS = 15;
export const GIF_SPEEDS = [0.5, 1, 1.5, 2] as const;
export const GIF_DEFAULT_SPEED = 1;

/** The file name extensions the tool accepts, and the MIME types browsers give them. */
export const GIF_EXTENSIONS = ['mp4', 'mov', 'webm', 'mkv', 'm4v'] as const;
const GIF_TYPES = ['video/mp4', 'video/quicktime', 'video/webm', 'video/x-matroska', 'video/matroska', 'video/x-m4v'];

export interface GifOptions {
  /** Where the clip starts in the video, in seconds. */
  start: number;
  /** Where it ends, in seconds. */
  end: number;
  width: number;
  fps: number;
  speed: number;
}

/** The file's extension in lower case, or '' when it has none. */
export function extensionOf(name: string): string {
  return /\.([a-z0-9]{1,5})$/i.exec(name)?.[1]?.toLowerCase() ?? '';
}

/** True for a file this tool will try to read: by its extension, or its type when it has none. */
export function isAcceptedVideo(file: { name: string; type: string }): boolean {
  const ext = extensionOf(file.name);
  if (ext) return (GIF_EXTENSIONS as readonly string[]).includes(ext);
  return GIF_TYPES.includes(file.type);
}

/** The name the video is given inside the engine. Only the extension is kept, never the user's file name. */
export function engineInputName(file: { name: string; type: string }): string {
  const ext = extensionOf(file.name);
  if ((GIF_EXTENSIONS as readonly string[]).includes(ext)) return `input.${ext}`;
  if (file.type === 'video/webm') return 'input.webm';
  if (file.type === 'video/quicktime') return 'input.mov';
  if (file.type.includes('matroska')) return 'input.mkv';
  return 'input.mp4';
}

/** Seconds of GIF the selection makes at the chosen speed. */
export function outputSeconds(o: Pick<GifOptions, 'start' | 'end' | 'speed'>): number {
  return Math.max(0, o.end - o.start) / o.speed;
}

/** The longest selection, in seconds of video, that stays within the limit at this speed. */
export function maxSelection(speed: number): number {
  return GIF_MAX_SECONDS * speed;
}

/** The widths offered for a video: the standard ones no wider than the video, or the video's own width when it is narrower than all of them. */
export function widthsFor(videoWidth: number): number[] {
  const fit = GIF_WIDTHS.filter((w) => w <= videoWidth);
  if (fit.length) return [...fit];
  return videoWidth > 0 ? [Math.max(2, Math.floor(videoWidth))] : [GIF_WIDTHS[0]];
}

/** The width to start with: the default when the video allows it, else the widest it allows. */
export function defaultWidth(videoWidth: number): number {
  const options = widthsFor(videoWidth);
  return options.includes(GIF_DEFAULT_WIDTH) ? GIF_DEFAULT_WIDTH : options[options.length - 1];
}

/** The GIF's height for a width, keeping the video's shape. */
export function heightFor(width: number, videoWidth: number, videoHeight: number): number {
  if (!videoWidth || !videoHeight) return 0;
  return Math.max(1, Math.round((width * videoHeight) / videoWidth));
}

/** The first selection when a video is opened: from the start, the default length or the whole video if shorter. */
export function initialSelection(duration: number): { start: number; end: number } {
  return { start: 0, end: round2(Math.min(duration, GIF_DEFAULT_SECONDS)) };
}

/**
 * Why the selection cannot be made into a GIF, or '' when it can. The engine
 * checks nothing itself, so every limit is enforced here.
 */
export function selectionProblem(o: GifOptions, duration: number): string {
  if (!(duration > 0)) return 'The length of this video is not known, so it cannot be cut.';
  if (!isFinite(o.start) || !isFinite(o.end)) return 'Enter a start and an end time.';
  if (o.start < 0) return 'The start cannot be before the beginning of the video.';
  if (o.end > duration + 0.05) return `The end is after the video ends (${formatTime(duration)}).`;
  if (o.end - o.start < GIF_MIN_SECONDS) return 'The end must be after the start.';
  if (!(GIF_SPEEDS as readonly number[]).includes(o.speed)) return 'Choose a speed.';
  if (!(GIF_FPS as readonly number[]).includes(o.fps)) return 'Choose a frame rate.';
  if (!(o.width >= 2 && o.width <= GIF_MAX_WIDTH)) return `Choose a width up to ${GIF_MAX_WIDTH} pixels.`;
  if (outputSeconds(o) > GIF_MAX_SECONDS + 0.01) {
    return `A GIF can be up to ${GIF_MAX_SECONDS} seconds long. At ${speedLabel(o.speed)} speed, select up to ${formatTime(maxSelection(o.speed))} of the video.`;
  }
  return '';
}

/** Why a file cannot be opened, or '' when it can be tried. */
export function fileProblem(file: { name: string; type: string; size: number }): string {
  if (!isAcceptedVideo(file)) return `${file.name} is not a supported video. Use MP4, MOV, WebM, MKV or M4V.`;
  if (file.size > GIF_MAX_FILE_BYTES) return `${file.name} is larger than 500 MB. Trim it first, or use a smaller copy.`;
  if (file.size === 0) return `${file.name} is empty.`;
  return '';
}

const num = (n: number): string => String(Math.round(n * 1000) / 1000);
const round2 = (n: number): number => Math.round(n * 100) / 100;

/** The filters both passes share: speed, frame rate, then size. */
function frameChain(o: GifOptions): string {
  const speed = o.speed === 1 ? '' : `setpts=PTS/${num(o.speed)},`;
  return `${speed}fps=${o.fps},scale=${Math.round(o.width)}:-1:flags=lanczos`;
}

/** The seeking and input arguments both passes share. Seeking before -i is exact when re-encoding. */
function inputArgs(o: GifOptions, input: string): string[] {
  return ['-hide_banner', '-ss', num(o.start), '-t', num(o.end - o.start), '-i', input];
}

/**
 * Pass one: work out the palette. The frames are also sent to a null output,
 * which is what makes FFmpeg report progress while it reads.
 */
export function buildPaletteArgs(o: GifOptions, input: string): string[] {
  return [
    ...inputArgs(o, input),
    '-filter_complex', `[0:v]${frameChain(o)},split[a][b];[a]palettegen=stats_mode=diff[p]`,
    '-map', '[p]', '-frames:v', '1', 'palette.png',
    '-map', '[b]', '-f', 'null', '-',
  ];
}

/** Pass two: draw the GIF with that palette. It loops forever and has no sound. */
export function buildGifArgs(o: GifOptions, input: string): string[] {
  return [
    ...inputArgs(o, input),
    '-i', 'palette.png',
    '-filter_complex', `[0:v]${frameChain(o)}[x];[x][1:v]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle`,
    '-loop', '0', '-an', 'out.gif',
  ];
}

/** The time= of an FFmpeg progress line, in seconds, or null. */
export function parseProgressSeconds(line: string): number | null {
  const m = /time=(\d+):(\d{2}):(\d{2}(?:\.\d+)?)/.exec(line);
  if (!m) return null;
  return Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3]);
}

/**
 * What FFmpeg says about a video it was asked to open, for files the browser
 * cannot play: its length and its first video stream's size.
 */
export function parseVideoInfo(log: string): { duration: number; width: number; height: number } | null {
  const d = /Duration: (\d+):(\d{2}):(\d{2}(?:\.\d+)?)/.exec(log);
  const v = /Stream #\d+:\d+[^\n]*: Video: [^\n]*?, (\d{2,5})x(\d{2,5})/.exec(log);
  if (!d || !v) return null;
  const duration = Number(d[1]) * 3600 + Number(d[2]) * 60 + Number(d[3]);
  let width = Number(v[1]);
  let height = Number(v[2]);
  // A phone video stored sideways says so in its rotation; FFmpeg turns it upright when it converts.
  if (/rotate\s*:\s*-?(90|270)\b|rotation of -?(90|270)/.test(log)) [width, height] = [height, width];
  if (!(duration > 0) || !width || !height) return null;
  return { duration, width, height };
}

/** The last line of an FFmpeg log that looks like an error. */
export function lastError(log: string): string {
  const lines = log.split('\n').filter((l) => /error|invalid|failed|cannot|no such/i.test(l));
  return lines[lines.length - 1]?.trim() ?? '';
}

/** 0:05.2, 1:03.0: minutes, seconds and tenths. */
export function formatTime(seconds: number): string {
  const tenths = Math.max(0, Math.round(seconds * 10));
  const m = Math.floor(tenths / 600);
  const s = (tenths % 600) / 10;
  return `${m}:${s.toFixed(1).padStart(4, '0')}`;
}

/** Reads 5, 5.2, 0:05.2 or 1:03 as seconds; NaN when it is not a time. */
export function parseTime(text: string): number {
  const t = text.trim();
  const m = /^(?:(\d+):)?(\d+(?:\.\d+)?)$/.exec(t);
  if (!m) return NaN;
  const minutes = m[1] ? Number(m[1]) : 0;
  const secs = Number(m[2]);
  if (m[1] && secs >= 60) return NaN;
  return minutes * 60 + secs;
}

export function speedLabel(speed: number): string {
  return `${speed}\u00d7`;
}

/** 840 KB, 6.6 MB. */
export function formatBytes(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** The download's name: the video's name without its extension, plus where the clip starts. */
export function gifFileName(videoName: string, start: number): string {
  const base = videoName.replace(/\.[^.]*$/, '').replace(/[^\p{L}\p{M}\p{N}_-]+/gu, '-').replace(/^-+|-+$/g, '').slice(0, 60) || 'clip';
  return `${base}-${String(Math.round(start * 10) / 10).replace('.', '_')}s.gif`;
}
