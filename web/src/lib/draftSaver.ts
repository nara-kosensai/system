import { TEXTS } from './texts';
/**
 * 下書きの自動保存（11-FR-20）。画面の部品と切り離した、順番の決まりだけの処理。
 * - 入力が止まって delayMs のあとに送る。送っている間の変更は、送り終えてから、まとめて次に送る。
 * - 同時に送るのは1つだけ（If-Match の版が食い違わないように）。
 * - 412（版が違う）は黙って上書きしない。画面が「相手の内容を読む／自分の内容で上書き」を選ばせる。
 * - flush は、今ある変更をすべて送り終えるまで待つ（画面を離れる前）。失敗なら false。
 */

export class ConflictError extends Error {
  constructor() {
    super(TEXTS.draftSaver.versionMismatch);
  }
}

export type SaveStatus = 'idle' | 'dirty' | 'saving' | 'saved' | 'failed' | 'conflict';

export type SaverState<T> = {
  data: T;
  version: number;
  status: SaveStatus;
  savedAt: number | null;
};

export type DraftSaverOptions<T> = {
  initial: T;
  version: number;
  /** 送る。成功は新しい版を返す。版が違えば ConflictError を投げる */
  send: (data: T, version: number) => Promise<number>;
  delayMs?: number;
};

export class DraftSaver<T> {
  private state: SaverState<T>;
  private readonly listeners = new Set<() => void>();
  private timer: ReturnType<typeof setTimeout> | null = null;
  private sending = false;
  /** 変更のたびに +1。送った版と比べて、送っていない変更があるかを見る */
  private revision = 0;
  private sentRevision = 0;
  private waiters: Array<(ok: boolean) => void> = [];
  private readonly delayMs: number;
  /** サーバーと最後に揃えた内容（三方向のマージの base） */
  private base: T;

  constructor(private readonly opts: DraftSaverOptions<T>) {
    this.delayMs = opts.delayMs ?? 1000;
    this.base = opts.initial;
    this.state = { data: opts.initial, version: opts.version, status: 'idle', savedAt: null };
  }

  getState = (): SaverState<T> => this.state;

  /** サーバーと最後に揃えた内容（送って成功した内容・読み込んだ内容） */
  get serverBase(): T {
    return this.base;
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  /** 送っていない変更、送信中、失敗、版の食い違いのいずれか（画面を離れるときの確認に使う） */
  get unsaved(): boolean {
    return this.state.status !== 'idle' && this.state.status !== 'saved';
  }

  /** 入力が変わった。送信は入力が止まってから */
  change(data: T): void {
    this.revision++;
    const status = this.sending
      ? 'saving'
      : this.state.status === 'conflict'
        ? 'conflict'
        : 'dirty';
    this.set({ data, status });
    this.schedule();
  }

  /** 今ある変更をすべて送り終える。すべて保存できたら true */
  flush(): Promise<boolean> {
    return new Promise((resolve) => {
      this.waiters.push(resolve);
      this.pump();
    });
  }

  /** 失敗したあと、もう一度送る */
  retry(): void {
    if (this.state.status === 'failed') this.pump();
  }

  /** 版の食い違いの解決。相手の内容を読み込む（data と version を入れ、手元の変更は捨てる） */
  loadServer(data: T, version: number): void {
    this.sentRevision = this.revision;
    this.base = data;
    this.set({ data, version, status: 'saved' });
    this.settle();
  }

  /** 版の食い違いの解決。マージした内容を、サーバーの内容（base と版）の上に送り直す */
  resolve(data: T, server: T, version: number): void {
    this.base = server;
    this.revision++;
    this.set({ data, version, status: 'dirty' });
    this.pump();
  }

  /** 版の食い違いの解決。自分の内容で上書きする（今の版を使い直して送る） */
  overwriteWith(version: number): void {
    this.set({ version });
    this.revision++;
    this.set({ status: 'dirty' });
    this.pump();
  }

  /** 版だけ入れ直す（提出の取り下げのあと。手元の変更がないときに使う） */
  resetVersion(version: number): void {
    if (this.revision !== this.sentRevision) return;
    this.set({ version });
  }

  /** 送っていない変更があれば、そのまま捨てて、サーバーの内容を入れる（再読み込みのとき） */
  reset(data: T, version: number): void {
    if (this.unsaved) return;
    this.sentRevision = this.revision;
    this.base = data;
    this.set({ data, version, status: 'idle' });
  }

  /** 画面を離れるとき、予約の送信を止める（購読は残す。開発時の二重の後始末でも壊れないように） */
  dispose(): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
  }

  private set(patch: Partial<SaverState<T>>): void {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((l) => l());
  }

  private schedule(): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    if (this.state.status === 'conflict') return;
    this.timer = setTimeout(() => this.pump(), this.delayMs);
  }

  private pump(): void {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    if (this.sending || this.state.status === 'conflict' || this.revision === this.sentRevision) {
      this.settle();
      return;
    }
    this.sending = true;
    const rev = this.revision;
    const { data, version } = this.state;
    const sent = data;
    this.set({ status: 'saving' });
    this.opts.send(data, version).then(
      (next) => {
        this.sending = false;
        this.sentRevision = rev;
        if (this.revision !== rev) {
          // 送っている間に変更があった。次は、止まってから（待っている人がいれば、すぐ）
          this.base = sent;
          this.set({ version: next, status: 'dirty' });
          if (this.waiters.length > 0) this.pump();
          else this.schedule();
          return;
        }
        this.base = data;
        this.set({ version: next, status: 'saved', savedAt: Date.now() });
        this.settle();
      },
      (e: unknown) => {
        this.sending = false;
        this.set({ status: e instanceof ConflictError ? 'conflict' : 'failed' });
        this.settle();
      },
    );
  }

  /** 待っている flush に結果を返す。送信中や、送っていない変更が残っている（失敗・版の違いを除く）ときは待つ */
  private settle(): void {
    if (this.sending) return;
    const { status } = this.state;
    const blocked = status === 'failed' || status === 'conflict';
    if (!blocked && this.revision !== this.sentRevision) return;
    const ok = !blocked;
    const waiters = this.waiters;
    this.waiters = [];
    waiters.forEach((w) => w(ok));
  }
}
