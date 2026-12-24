// Turns the microphone into turns: all the time, or while a button is held.
import {TurnController} from "./earshot/controller.mjs";

const tail = 0.3; // seconds of sound to ignore after the app has spoken
const shortest = 0.3; // seconds; less is an accidental press
const segment = 0.6; // seconds of quiet after which a piece is transcribed

export class Listener {
  // open(onBlock) opens the microphone. transcribe(blocks, sampleRate) gives a
  // promise of a text; its errors have a code. onTurn(text, ended) takes a turn:
  // text() gives a promise of what was said, and can be called again after a
  // failure. ended is when the person stopped speaking, by now().
  // onHearing(state) says what goes on before that: "speaking", "transcribing",
  // "waiting" for more, or false. onPartial(text) has the words so far. deaf()
  // says whether the app is speaking and must not hear itself. wait() is how many
  // seconds someone has to go on once their words are written, and automatic()
  // whether that ends a turn, or only finish(). See tune().
  constructor({open, transcribe, onTurn, onHearing, onPartial = () => {}, deaf, wait = () => 0.25, automatic = () => true, queue = {}, now = () => performance.now()}) {
    Object.assign(this, {open, transcribe, onTurn, onHearing, onPartial, deaf, wait, automatic, queue, now});
    this.microphone = null;
    this.wanted = null; // the start() that counts
    this.ear = null; // what listens for turns while the microphone is open
  }

  // Listens until stop(). Resolves to whether it is listening.
  start() {
    let wait = 0;
    return this.#open((block, sampleRate) => {
      const ear = this.ear ??= this.#listen(sampleRate);
      if (this.deaf()) wait = tail;
      ear.controller.ignore(wait > 0);
      if (wait > 0) wait -= block.length / sampleRate;
      else ear.controller.push(block);
      this.#tell(ear);
    });
  }

  // Uses new values of wait() and automatic() at once.
  tune() {
    if (this.ear) Object.assign(this.ear.controller, {wait: this.wait(), automatic: this.automatic()});
  }

  // Ends the turn now, without waiting for quiet.
  finish() {
    const {ear} = this;
    if (!ear?.controller.turn || ear.failed) return;
    if (ear.speaking) ear.ended = this.now();
    this.#hand(ear, () => ear.controller.finish());
  }

  // Forgets what is being said, and what failed before it, and goes on listening.
  // Turns that were ended by hand are still sent.
  discard() {
    const {ear} = this;
    if (ear?.waiting.length) {
      ear.retired = true;
      ear.controller.ignore(true);
      this.ear = null; // the next sound gets a new one
    } else if (ear) {
      this.#forget(ear);
    }
    if (this.blocks) { // while a button is held
      this.blocks = null;
      this.#close();
    }
    this.onHearing(false);
  }

  #forget(ear) {
    ear.controller.cancel();
    ear.speaking = ear.failed = ear.held = false;
    for (const {resolve} of ear.waiting.splice(0)) resolve("");
  }

  #listen(sampleRate) {
    const ear = {
      speaking: false, ended: 0,
      failed: false, // everything waits until a piece is tried again
      held: false, // it failed, and there has been no turn since
      retired: false, // only the turns that were handed out still count
      lost: false, // sound was refused, because too much was waiting
      waiting: [], // promises of turns that were handed out before their text
    };
    // A turn goes to the promise that waits longest, so each arrives once and in order.
    const turn = (text, incomplete) => {
      const lost = incomplete && new Error("Earshot was too slow, and a part of what you said was lost. Please say it again.");
      ear.held = ear.lost = false;
      const waiting = ear.waiting.shift();
      if (waiting) return lost ? waiting.reject(lost) : waiting.resolve(text);
      if (!ear.retired && (text || lost)) this.onTurn(async () => { if (lost) throw lost; return text; }, ear.ended);
    };
    ear.controller = new TurnController({
      sampleRate, wait: this.wait(), automatic: this.automatic(), segmenter: {pause: segment}, queue: this.queue,
      transcribe: ({samples}) => this.transcribe([samples], sampleRate),
      onSpeechStart: () => {
        ear.speaking = true;
        // Someone who can't reach the button just says more.
        if (ear.failed) this.#retry(ear);
      },
      onSpeechEnd: () => {
        ear.speaking = false;
        ear.ended = this.now() - segment * 1000;
      },
      onPartial: (text) => {
        if (this.ear === ear && !ear.waiting.length) this.onPartial(text);
        this.#tell(ear);
      },
      onTurn: (text, {incomplete} = {}) => turn(text, incomplete),
      onFull: (full) => { ear.lost ||= full; },
      onEmpty: () => {
        turn("", ear.lost);
        this.#tell(ear);
      },
      onError: (error) => {
        ear.failed = ear.held = true;
        const waiting = ear.waiting.splice(0);
        for (const {reject} of waiting) reject(error);
        if (!waiting.length && !ear.retired) this.#hand(ear, () => { for (const {reject} of ear.waiting.splice(0)) reject(error); });
      },
    });
    return ear;
  }

  #retry(ear) {
    ear.failed = false;
    ear.controller.retry();
  }

  // Hands out a turn whose text is not known yet. begin() is done first, and
  // when the turn is asked for again, what failed is tried again.
  #hand(ear, begin) {
    let act = begin;
    const text = () => new Promise((resolve, reject) => {
      const waiting = {resolve, reject}, now = act;
      act = () => this.#retry(ear);
      ear.waiting.push(waiting);
      now();
      if (ear.controller.open || !ear.waiting.includes(waiting)) return;
      ear.waiting.splice(ear.waiting.indexOf(waiting), 1);
      resolve(""); // it was discarded, or has arrived already
    });
    text.gone = () => !ear.held;
    this.onTurn(text, ear.ended);
  }

  #tell(ear) {
    if (this.ear !== ear) return; // it has stopped
    const {controller} = ear;
    this.onHearing(!controller.open ? false : ear.speaking ? "speaking" : ear.failed || ear.waiting.length ? false :
      controller.transcribing ? "transcribing" : "waiting");
  }

  // Records until release().
  press() {
    this.blocks = [];
    return this.#open((block, sampleRate) => {
      this.blocks?.push(block);
      this.sampleRate = sampleRate;
    }).then((open) => {
      if (open) this.onHearing("speaking");
      return open;
    });
  }

  // Ends a press. Returns whether there was enough to send.
  release() {
    const blocks = this.blocks ?? [];
    this.blocks = null;
    this.#close();
    if (blocks.reduce((n, b) => n + b.length, 0) < shortest * this.sampleRate || !blocks.length) {
      this.onHearing(false);
      return false;
    }
    const {sampleRate} = this;
    this.onTurn(async () => this.transcribe(blocks, sampleRate), this.now());
    return true;
  }

  // Stops listening. A turn that only waited for more is complete; half a
  // sentence is forgotten.
  stop() {
    if (this.blocks) return void this.release(); // a button is held
    const {ear} = this;
    this.#close();
    if (ear?.controller.open) {
      const end = () => ear.controller.ignore(true); // drops what is only half heard
      if (ear.held || ear.waiting.length) end();
      else if (ear.speaking) this.#forget(ear);
      else this.#hand(ear, end);
    }
    this.onHearing(false);
  }

  #close() {
    this.wanted = null;
    this.microphone?.stop();
    this.microphone = null;
    this.ear = null;
  }

  async #open(onBlock) {
    this.#close();
    const wanted = this.wanted = {};
    let opened = null;
    opened = await this.open((block) => {
      if (opened && this.wanted === wanted) onBlock(block, opened.sampleRate);
    });
    if (this.wanted !== wanted) { // stopped while it was opening
      opened.stop();
      return false;
    }
    this.microphone = opened;
    return true;
  }
}
