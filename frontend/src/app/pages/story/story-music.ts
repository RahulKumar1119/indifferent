import { HttpErrorResponse } from '@angular/common/http';
import { formatWait, retryAfterSeconds } from './story-plan-problem';
import { MusicChoice, MusicLimits } from './story-video.models';

/** The extensions an upload may have, the same three the API accepts (backend/internal/music). */
export const MUSIC_EXTENSIONS: readonly string[] = ['mp3', 'm4a', 'wav'];

/** What the file input offers. Extensions first, because browsers type MP3 and M4A differently. */
export const MUSIC_ACCEPT = '.mp3,.m4a,.wav,audio/mpeg,audio/mp4,audio/x-m4a,audio/wav,audio/x-wav';

/** Shortest music that can sit under a video, as the worker checks it. */
export const MUSIC_MIN_SECONDS = 1;

/** "mp3", "m4a", "wav", or "" for anything else. Read from the name, never sent with it. */
export function musicExtension(name: string): string {
  const dot = name.lastIndexOf('.');
  const ext = dot >= 0 ? name.slice(dot + 1).toLowerCase() : '';
  return MUSIC_EXTENSIONS.includes(ext) ? ext : '';
}

/** "25 MB", "3.4 MB", "820 KB". */
export function formatBytes(bytes: number): string {
  const mb = bytes / (1024 * 1024);
  if (mb >= 10) return `${Math.round(mb)} MB`;
  if (mb >= 1) return `${Math.round(mb * 10) / 10} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

/**
 * Why a chosen file cannot be uploaded, before anything is sent; empty when it
 * can. The API and the worker check all of this again: this only saves the
 * person a wasted upload and one of the day's allowance.
 */
export function checkMusicFile(file: Pick<File, 'name' | 'size'>, limits: Pick<MusicLimits, 'maxUploadBytes'>): string {
  if (!musicExtension(file.name)) return 'Choose an MP3, M4A or WAV file.';
  if (file.size <= 0) return 'That file is empty. Choose another.';
  if (file.size > limits.maxUploadBytes) {
    return `That file is larger than ${formatBytes(limits.maxUploadBytes)}. Choose a smaller file.`;
  }
  return '';
}

/** "1:05". */
export function formatTrackLength(seconds: number): string {
  const total = Math.max(0, Math.round(seconds));
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, '0')}`;
}

/** The sentence for a failed upload: asking for the link, or sending the file. */
export function describeMusicUploadProblem(error: unknown, dailyUploads: number): string {
  if (!(error instanceof HttpErrorResponse)) return 'The upload did not finish. Try again.';
  if (error.status === 0) return 'The upload stopped. Check your connection, then try again.';
  const body = error.error as { code?: unknown; message?: unknown } | null;
  const code = typeof body?.code === 'string' ? body.code : '';
  const message = typeof body?.message === 'string' ? body.message.trim() : '';
  if (error.status === 429) {
    const wait = retryAfterSeconds(error);
    const after = wait === undefined ? 'tomorrow' : `in ${formatWait(wait)}`;
    return `You have uploaded ${dailyUploads} music files today, which is the limit. Try again ${after}.`;
  }
  if (code === 'MUSIC_FORMAT' || code === 'MUSIC_TOO_LARGE') return message || 'Choose an MP3, M4A or WAV file up to 25 MB.';
  if (error.status === 503) return 'Music uploads are not switched on yet.';
  // S3 answers a PUT it refuses (an expired link, a size that does not match) with 403.
  if (error.status === 403) return 'The upload link expired. Choose the file again.';
  return 'The upload did not finish. Try again.';
}

export type MusicMode = 'off' | 'upload' | 'library';

/** A file this person uploaded in this visit. The name and the file stay in the browser. */
export interface UploadedMusic {
  key: string;
  name: string;
  size: number;
  /** From the browser's own reading of the file; absent when it could not tell. */
  seconds?: number;
  file?: Blob;
}

/**
 * Everything the music picker shows, kept by the panel so it survives the form
 * being drawn again (after a failed video, or for another version).
 */
export interface MusicState {
  mode: MusicMode;
  /** 0 to 1. */
  volume: number;
  upload?: UploadedMusic;
  trackId?: string;
  trackTitle?: string;
  /** A file is being sent. */
  busy: boolean;
}

export function musicOff(volume: number): MusicState {
  return { mode: 'off', volume, busy: false };
}

/** The music to send with a start request, or null for none. */
export function musicChoiceOf(state: MusicState | null): MusicChoice | null {
  if (!state) return null;
  const volume = Math.min(1, Math.max(0.05, state.volume));
  if (state.mode === 'upload' && state.upload && !state.busy) return { source: 'upload', key: state.upload.key, volume };
  if (state.mode === 'library' && state.trackId) return { source: 'library', id: state.trackId, volume };
  return null;
}

/** Why the video cannot start yet because of the music; empty when it can. */
export function musicBlocker(state: MusicState | null): string {
  if (!state || state.mode === 'off') return '';
  if (state.busy) return 'Wait for the music to finish uploading.';
  if (!musicChoiceOf(state)) {
    return state.mode === 'upload' ? 'Choose a music file, or turn music off.' : 'Choose a track, or turn music off.';
  }
  return '';
}
