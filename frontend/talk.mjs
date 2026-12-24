// Turns the microphone into turns: all the time, or while a button is held.
import {TurnController} from "./earshot/controller.mjs";

const tail = 0.3; // seconds of sound to ignore after the app has spoken
const shortest = 0.3; // seconds; less is an accidental press
const segment = 0.6; // seconds of quiet after which a piece is transcribed
const thinking = 1.3; // more seconds of quiet for a sentence that looks unfinished

export class Listener {
  // open(onBlock) opens the microphone. transcribe(blocks, sampleRate) gives a
  // promise of a text; its errors have a code. onTurn(text, ended) takes a turn:
  // text() gives a promise of what was said, and can be called again after a
  // failure. ended is when the person stopped speaking, by now().
  // onHearing(state) says what goes on before that: "speaking", "transcribing",
  // "waiting" for more, or false. onPartial(text) has the words so far. deaf()
  // says whether the app is speaking and must not hear itself. silence() is how
  // many quiet seconds end a turn.
  constructor({open, transcribe, onTurn, onHearing, onPartial = () => {}, deaf, silence = () => 1.2, queue = {}, now = () => performance.now()}) {
    Object.assign(this, {open, transcribe, onTurn, onHearing, onPartial, deaf, silence, queue, now});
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

  // Ends the turn now, without waiting for quiet.
  finish() {
    if (this.ear) this.#end(this.ear);
  }

  // Forgets what was said, and goes on listening.
  discard() {
    if (this.ear) {
      const {settle} = this.ear;
      this.ear.settle = this.ear.failed = null;
      this.ear.controller.cancel();
      this.ear.speaking = false;
      settle?.resolve("");
    }
    if (this.blocks) { // while a button is held
      this.blocks = null;
      this.#close();
    }
    this.onHearing(false);
  }

  #listen(sampleRate) {
    const silence = this.silence(), pause = Math.min(segment, silence);
    const ear = {speaking: false, ended: 0, failed: null, settle: null}; // settle: of the promise that waits for the turn
    const settle = (how, value) => {
      const waiting = ear.settle;
      ear.settle = null;
      waiting?.[how](value);
      return Boolean(waiting);
    };
    ear.controller = new TurnController({
      sampleRate, short: silence, long: silence + thinking, segmenter: {pause}, queue: this.queue,
      transcribe: ({samples}) => this.transcribe([samples], sampleRate),
      onSpeechStart: () => {
        ear.speaking = true;
        // Someone who can't reach the button just says more.
        if (ear.failed) { ear.failed = null; ear.controller.retry(); }
      },
      onSpeechEnd: () => {
        ear.speaking = false;
        ear.ended = this.now() - pause * 1000;
      },
      onPartial: (text) => {
        this.onPartial(text);
        this.#tell(ear);
      },
      onTurn: (text, turn) => {
        const lost = turn?.incomplete && new Error("Earshot was too slow, and a part of what you said was lost. Please say it again.");
        if (!settle(lost ? "reject" : "resolve", lost || text)) this.onTurn(async () => { if (lost) throw lost; return text; }, ear.ended);
      },
      onEmpty: () => {
        settle("resolve", "");
        this.#tell(ear);
      },
      onError: (error) => {
        ear.failed = error;
        if (!settle("reject", error)) this.#hand(ear, () => settle("reject", error));
      },
    });
    return ear;
  }

  // Ends the turn of an ear. Its text follows.
  #end(ear) {
    if (!ear.controller.open || ear.settle || ear.failed) return;
    if (ear.speaking) ear.ended = this.now();
    this.#hand(ear, () => ear.controller.finish());
  }

  // Hands out a turn whose text is not known yet. begin() is done first, and
  // after a failure it is tried again.
  #hand(ear, begin) {
    this.onTurn(() => new Promise((resolve, reject) => {
      ear.settle = {resolve, reject};
      begin();
      begin = () => {
        ear.failed = null;
        ear.controller.retry();
        if (this.ear !== ear) ear.controller.finish(); // no sound follows that could end it
      };
    }), ear.ended);
  }

  #tell(ear) {
    if (this.ear !== ear) return; // it has stopped
    const {controller} = ear;
    this.onHearing(!controller.open ? false : ear.speaking ? "speaking" : ear.failed || ear.settle ? false :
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
    const {ear} = this;
    this.#close();
    if (ear?.speaking) ear.controller.cancel();
    else if (ear) this.#end(ear);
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
