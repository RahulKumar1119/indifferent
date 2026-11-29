import { loadVerifiedCore } from '../watermark/ffmpeg-core';

// Runs the FFmpeg.wasm single-thread core (the same pinned, hash-checked file
// the watermark tool uses) in a Web Worker, for two reasons:
//  - the single-thread core runs FFmpeg on the thread that calls it, so on the
//    page it would freeze the tab, its progress bar and its Cancel button;
//  - the core can run one command per instance (the runtime exits after
//    main), and joining needs two: one that reads the clips, one that joins.
// So the worker compiles the wasm once and starts a fresh instance for every
// command, and Cancel terminates the worker. The core is downloaded on the
// first export, never on page load.

export class CancelledError extends Error {
  constructor() {
    super('cancelled');
    this.name = 'CancelledError';
  }
}

export interface EngineFile {
  name: string;
  data: Blob | Uint8Array;
}

export interface RunResult {
  /** FFmpeg's exit status: 0 when the command succeeded. */
  status: number;
  /** Everything FFmpeg printed. */
  log: string;
  /** The output file, when one was asked for and written. */
  output: Uint8Array | null;
}

/**
 * The worker's code. It is turned into a classic worker from a blob URL,
 * because the core is a classic script loaded with importScripts. It must not
 * reference anything outside itself.
 */
function workerMain(): void {
  const scope = self as unknown as {
    postMessage(message: unknown, transfer?: Transferable[]): void;
    onmessage: ((e: MessageEvent) => void) | null;
    importScripts(url: string): void;
    createFFmpegCore?: (options: Record<string, unknown>) => Promise<CoreModule>;
  };
  interface CoreModule {
    FS: { writeFile(name: string, data: Uint8Array): void; readFile(name: string): Uint8Array };
    cwrap(name: string, ret: string, args: string[]): (argc: number, argv: number) => number;
    _malloc(size: number): number;
    lengthBytesUTF8(s: string): number;
    stringToUTF8(s: string, ptr: number, max: number): void;
    setValue(ptr: number, value: number, type: string): void;
  }
  interface RunMessage {
    type: string;
    id: number;
    coreUrl?: string;
    wasmUrl?: string;
    files?: Array<{ name: string; data: Blob | Uint8Array }>;
    args?: string[];
    output?: string;
  }
  let wasmModule: WebAssembly.Module | null = null;

  // No async/await in here: the Angular build rewrites them into a helper that
  // lives outside this function, and the worker would not have it.
  const fail = (id: number, err: unknown): void => {
    scope.postMessage({ type: 'error', id, message: err instanceof Error ? err.message : String(err) });
  };

  const run = (msg: RunMessage): Promise<void> => {
    if (!wasmModule || !scope.createFFmpegCore) return Promise.reject(new Error('engine not ready'));
    const lines: string[] = [];
    const print = (message: string): void => {
      lines.push(message);
      scope.postMessage({ type: 'log', id: msg.id, message });
    };
    const compiled = wasmModule;
    return scope
      .createFFmpegCore({
        print,
        printErr: print,
        instantiateWasm(imports: WebAssembly.Imports, done: (instance: WebAssembly.Instance, module: WebAssembly.Module) => void) {
          WebAssembly.instantiate(compiled, imports).then((instance) => done(instance, compiled));
          return {};
        },
      })
      .then((core) =>
        Promise.all((msg.files ?? []).map((f) => (f.data instanceof Uint8Array ? Promise.resolve(f.data) : f.data.arrayBuffer().then((b) => new Uint8Array(b))))).then((datas) => {
          (msg.files ?? []).forEach((f, i) => core.FS.writeFile(f.name, datas[i]));
          const args = ['./ffmpeg', '-nostdin', '-y', ...(msg.args ?? [])];
          const argv = core._malloc(args.length * 4);
          args.forEach((s, i) => {
            const size = core.lengthBytesUTF8(s) + 1;
            const ptr = core._malloc(size);
            core.stringToUTF8(s, ptr, size);
            core.setValue(argv + 4 * i, ptr, 'i32');
          });
          let status = 0;
          try {
            status = core.cwrap('main', 'number', ['number', 'number'])(args.length, argv);
          } catch (err) {
            // The runtime ends main by throwing ExitStatus, which carries the status.
            const s = (err as { status?: unknown })?.status;
            if (typeof s !== 'number') throw err;
            status = s;
          }
          let output: Uint8Array | null = null;
          if (msg.output) {
            try {
              output = core.FS.readFile(msg.output);
            } catch {
              // No output file: the command failed, and the status and log say why.
            }
          }
          scope.postMessage({ type: 'done', id: msg.id, status, log: lines.join('\n'), output }, output ? [output.buffer] : []);
        }),
      );
  };

  scope.onmessage = (e: MessageEvent) => {
    const msg = e.data as RunMessage;
    if (msg.type === 'init') {
      try {
        scope.importScripts(msg.coreUrl!);
      } catch (err) {
        fail(msg.id, err);
        return;
      }
      fetch(msg.wasmUrl!)
        .then((r) => r.arrayBuffer())
        .then((bytes) => WebAssembly.compile(bytes))
        .then((m) => {
          wasmModule = m;
          scope.postMessage({ type: 'done', id: msg.id });
        })
        .catch((err) => fail(msg.id, err));
      return;
    }
    run(msg).catch((err) => fail(msg.id, err));
  };
}

interface Pending {
  resolve(value: RunResult): void;
  reject(err: Error): void;
  onLog?: (line: string) => void;
}

export class MergeEngine {
  private core: { corePath: string; wasmPath: string } | null = null;
  private worker: Worker | null = null;
  private ready: Promise<void> | null = null;
  private nextId = 1;
  private pending = new Map<number, Pending>();

  /** Downloads and checks the core (once), and starts a worker if none is running. */
  ensure(): Promise<void> {
    if (!this.ready) {
      this.ready = (async () => {
        if (!this.core) this.core = await loadVerifiedCore();
        const source = `(${workerMain.toString()})();`;
        const url = URL.createObjectURL(new Blob([source], { type: 'text/javascript' }));
        const worker = new Worker(url);
        URL.revokeObjectURL(url);
        worker.onmessage = (e: MessageEvent) => this.onMessage(e.data);
        worker.onerror = (e: ErrorEvent) => this.failAll(new Error(e.message || 'the video engine stopped'));
        this.worker = worker;
        await this.send({ type: 'init', coreUrl: this.core.corePath, wasmUrl: this.core.wasmPath });
      })().catch((err) => {
        this.stopWorker();
        throw err;
      });
    }
    return this.ready;
  }

  /** Runs one FFmpeg command on its own fresh instance with the given files. */
  async run(files: EngineFile[], args: string[], output?: string, onLog?: (line: string) => void): Promise<RunResult> {
    await this.ensure();
    return this.send({ type: 'run', files, args, output }, onLog);
  }

  /** Stops whatever is running. The next call starts a new worker; the core is not downloaded again. */
  cancel(): void {
    this.stopWorker();
    this.failAll(new CancelledError());
  }

  private send(message: Record<string, unknown>, onLog?: (line: string) => void): Promise<RunResult> {
    const worker = this.worker;
    if (!worker) return Promise.reject(new CancelledError());
    const id = this.nextId++;
    return new Promise<RunResult>((resolve, reject) => {
      this.pending.set(id, { resolve, reject, onLog });
      worker.postMessage({ ...message, id });
    });
  }

  private onMessage(data: { type: string; id: number; message?: string; status?: number; log?: string; output?: Uint8Array | null }): void {
    const p = this.pending.get(data.id);
    if (!p) return;
    if (data.type === 'log') {
      p.onLog?.(data.message ?? '');
      return;
    }
    this.pending.delete(data.id);
    if (data.type === 'error') p.reject(new Error(data.message || 'the video engine failed'));
    else p.resolve({ status: data.status ?? 0, log: data.log ?? '', output: data.output ?? null });
  }

  private failAll(err: Error): void {
    const all = [...this.pending.values()];
    this.pending.clear();
    for (const p of all) p.reject(err);
  }

  private stopWorker(): void {
    this.worker?.terminate();
    this.worker = null;
    this.ready = null;
  }
}
