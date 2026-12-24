// Finds out when a person has finished speaking, and gives their words once. It
// joins the segmenter and the queue, and has no browser dependencies.
import {TranscriptionQueue} from "./queue.mjs";
import {Segmenter} from "./segmenter.mjs";

// Words at the end that usually have something after them.
const more = new Set(["and", "or", "but", "so", "because", "with", "the", "a", "an", "to", "of", "for", "in", "on", "at", "if", "that", "then",
  "um", "uh", "er", "hmm", "like", "그리고", "그런데", "근데", "그래서", "하지만", "그러면", "또", "음", "어", "그", "저", "저기"]);

// Whether a text looks complete. It is only a hint, because speech recognition
// often adds a period to half a sentence.
export function looksFinished(text) {
  text = text.trim();
  if (/(,|…|\.\.\.|-|–|—|:)$/.test(text)) return false;
  const last = text.toLowerCase().match(/([\p{L}\p{M}'’]+)[^\p{L}\p{M}]*$/u)?.[1];
  if (last && more.has(last)) return false;
  return /[.!?。！？]["'”’)]*$/.test(text);
}

export class TurnController {
  // The callbacks:
  //   onSpeechStart()       someone began to speak, or went on
  //   onSpeechEnd(reason)   "pause": the turn may go on; "noise": it was nothing;
  //                         "ignored": see ignore()
  //   onPartial(text)       the turn's text so far
  //   onTurn(text, turn)    the whole text, once for each turn; turn is {start, end}
  //                         in seconds
  //   onEmpty()             a turn without words
  //   onError(error)        a piece failed; the turn waits for retry() or cancel()
  //   onFull(full)          too much audio waits, and more is lost
  // finished(text) says whether a text looks complete, and may give a promise.
  constructor({sampleRate, transcribe, finished = looksFinished, short = 1.2, long = 2.5, longest = 600, segmenter = {}, queue = {},
    onSpeechStart = () => {}, onSpeechEnd = () => {}, onPartial = () => {}, onTurn = () => {}, onEmpty = () => {}, onError = () => {}, onFull = () => {}}) {
    Object.assign(this, {finished, short, long, longest, onSpeechStart, onSpeechEnd, onPartial, onTurn, onEmpty, onError, onFull});
    this.queue = new TranscriptionQueue({...queue, transcribe, onFull: (full) => this.onFull(full), onError: (e) => this.onError(e),
      onText: (text) => this.#text(text)});
    this.segmenter = new Segmenter(sampleRate, {...segmenter,
      onSpeechStart: (at) => {
        this.turn ??= {start: at, end: at, texts: []};
        this.onSpeechStart();
      },
      onSegment: (segment) => this.#segment(segment)});
    this.ignored = false;
    this.#forget();
  }

  // Whether there is speech that has not become a turn.
  get open() { return Boolean(this.turn); }
  get text() { return this.turn?.texts.join(" ") ?? ""; }
  get transcribing() { return this.queue.pending > 0; }

  push(block) {
    if (this.ignored) return;
    this.segmenter.push(block);
    this.#check();
  }

  // Ends the turn now. Its text follows once everything is transcribed.
  finish() {
    if (!this.turn) return;
    this.ending = true;
    this.segmenter.flush();
    this.#check();
  }

  // Forgets the turn.
  cancel() {
    this.queue.cancel();
    this.segmenter.reset();
    this.#forget();
  }

  retry() { this.queue.retry(); }

  // While on, all sound is ignored, because it is the client's own. Speech that
  // was only half heard is dropped; what came before it stays in the turn.
  ignore(on) {
    if (on === this.ignored) return;
    this.ignored = on;
    if (!on) return;
    const speaking = this.segmenter.speaking;
    this.segmenter.reset();
    if (!speaking) return;
    if (!this.turn.texts.length && !this.queue.pending) this.#forget();
    this.onSpeechEnd("ignored");
  }

  #forget() {
    this.turn = null;
    this.ending = false; // finish() was called
    this.wait = null; // seconds of quiet that end the turn, once that is known
    this.question = null; // the text that finished() is asked about
  }

  #segment(segment) {
    this.turn.end = segment.end;
    this.wait = this.question = null;
    if (!this.queue.add(segment)) this.onFull(true);
    if (!this.segmenter.speaking || this.segmenter.silence > 0) this.onSpeechEnd("pause");
    if (segment.end - this.turn.start >= this.longest) this.ending = true;
  }

  #text(text) {
    if (!this.turn) return;
    if (text) {
      this.turn.texts.push(text);
      this.onPartial(this.text);
    }
    this.#check();
  }

  // Ends the turn if everything is known and it has been quiet for long enough.
  #check() {
    const {turn} = this;
    if (!turn || this.queue.pending || (this.segmenter.speaking && !this.ending)) return;
    if (!this.text) { // only noise that sounded like speech
      this.#forget();
      this.onSpeechEnd("noise");
      return this.onEmpty();
    }
    if (!this.ending) {
      if (this.wait === null) return this.#ask();
      if (this.#quiet() < this.wait - 1e-9) return;
    }
    const text = this.text;
    this.#forget();
    this.onTurn(text, {start: turn.start, end: turn.end});
  }

  #quiet() { return this.ignored ? Infinity : this.segmenter.silence; }

  async #ask() {
    if (this.question) return;
    const mine = this.question = {};
    const answer = this.finished(this.text);
    let done = false;
    try {
      done = answer instanceof Promise ? await answer : answer;
    } catch { /* then it waits for longer */ }
    if (this.question !== mine) return; // there is more now
    this.wait = done ? this.short : this.long;
    this.#check();
  }
}
